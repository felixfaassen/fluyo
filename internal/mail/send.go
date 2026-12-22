package mail

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"net/mail"
	"strings"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// maxRecipients bounds To, Cc and Bcc together; a larger send is a mistake or abuse.
const maxRecipients = 100

// Send sends a new message from the user's first identity and returns its id.
func (m *Mail) Send(ctx context.Context, d Draft) (string, error) {
	if err := m.ensure(ctx); err != nil {
		return "", err
	}
	d.html = signHTML(d, "")
	d.Text = sign(d.Text, d.Signature)
	return m.submit(ctx, d, nil, nil, nil)
}

// Reply answers message id: To defaults to the original's Reply-To or From, Subject to "Re: …",
// and In-Reply-To and References point at the original. It returns the new message's id.
func (m *Mail) Reply(ctx context.Context, id string, d Draft) (string, error) {
	if err := m.ensure(ctx); err != nil {
		return "", err
	}
	o, err := m.get(ctx, id, []string{"from", "to", "cc", "replyTo", "subject", "messageId", "references"})
	if err != nil {
		return "", err
	}
	if len(d.To) == 0 && d.All {
		ids, err := m.identities(ctx)
		if err != nil {
			return "", err
		}
		to, cc := everyone(o, ids)
		d.To = to
		if len(d.Cc) == 0 {
			d.Cc = cc
		}
	}
	if len(d.To) == 0 {
		d.To = o.ReplyTo
		if len(d.To) == 0 {
			d.To = o.From
		}
	}
	if d.Subject == "" {
		d.Subject = o.Subject
		if !strings.HasPrefix(strings.ToLower(d.Subject), "re:") {
			d.Subject = "Re: " + d.Subject
		}
	}
	d.html = signHTML(d, "")
	d.Text = sign(d.Text, d.Signature)
	return m.submit(ctx, d, o.MessageID, append(o.References, o.MessageID...), nil)
}

// Everyone returns who a reply to everyone in the conversation of message id goes to: To is
// the sender (or Reply-To) and the recipients of message id, Cc its Cc, the user's own
// addresses left out.
func (m *Mail) Everyone(ctx context.Context, id string) (to, cc []jmap.Address, err error) {
	if err := m.ensure(ctx); err != nil {
		return nil, nil, err
	}
	o, err := m.get(ctx, id, []string{"from", "to", "cc", "replyTo"})
	if err != nil {
		return nil, nil, err
	}
	ids, err := m.identities(ctx)
	if err != nil {
		return nil, nil, err
	}
	to, cc = everyone(o, ids)
	return list(to), list(cc), nil
}

// everyone is the reply-to-all recipients of o: To its Reply-To or From and its To, Cc its Cc,
// without the addresses of ids and each address once.
func everyone(o email, ids []identity) (to, cc []jmap.Address) {
	seen := map[string]bool{}
	for _, i := range ids {
		seen[strings.ToLower(i.Email)] = true
	}
	pick := func(l []jmap.Address) (out []jmap.Address) {
		for _, a := range l {
			if k := strings.ToLower(a.Email); !seen[k] {
				seen[k] = true
				out = append(out, a)
			}
		}
		return out
	}
	first := o.ReplyTo
	if len(first) == 0 {
		first = o.From
	}
	to = pick(append(append([]jmap.Address{}, first...), o.To...))
	return to, pick(o.Cc)
}

type identity struct {
	ID, Name, Email string
}

// allIdentities returns every identity Identity/get lists: one per address the account may send
// from, in alphabetical order, the addresses of each group the user is in included.
func (m *Mail) allIdentities(ctx context.Context) ([]identity, error) {
	res, err := m.c.Call(ctx, jmap.Invocation{"Identity/get", map[string]any{"accountId": m.acct}, "0"})
	if err != nil {
		return nil, err
	}
	var ids struct {
		List []identity `json:"list"`
	}
	if err := decode(res[0], &ids); err != nil {
		return nil, err
	}
	return ids.List, nil
}

// identities returns the identities of the user's own addresses. Stalwart also gives a member of
// a group an identity for each of the group's addresses, its aliases included; those are left out
// (jmap.Client.OwnAddresses), so a reply to everyone keeps the group as a recipient.
func (m *Mail) identities(ctx context.Context) ([]identity, error) {
	all, err := m.allIdentities(ctx)
	if err != nil {
		return nil, err
	}
	addrs := make([]string, len(all))
	for i, id := range all {
		addrs[i] = id.Email
	}
	own, _, err := m.c.OwnAddresses(ctx, addrs)
	if err != nil {
		return nil, err
	}
	var out []identity
	for _, i := range all {
		if own[strings.ToLower(i.Email)] {
			out = append(out, i)
		}
	}
	return out, nil
}

// sender returns the identity the user sends, drafts and signs from: the one whose address is
// the account's own (jmap.Client.OwnAddress). Identity/get lists every address the account may
// send from in alphabetical order, the address of each group the user is in included, so the
// first one may be a group's; without an identity for the own address sender fails. It matches
// the own address directly, with no directory query, because every send and draft save asks.
func (m *Mail) sender(ctx context.Context) (identity, error) {
	ids, err := m.allIdentities(ctx)
	if err != nil {
		return identity{}, err
	}
	own, err := m.c.OwnAddress(ctx)
	if err != nil {
		return identity{}, err
	}
	for _, i := range ids {
		if strings.EqualFold(i.Email, own) {
			return i, nil
		}
	}
	return identity{}, fmt.Errorf("%w: no sending identity has the account's own address %s; recreate the identity for %s in the mail client it was removed from, or ask an administrator to", jmap.ErrServer, own, own)
}

// submit sends d; atts are attachments already in the account (a forward's), by blob id, sent
// with d's own. A message from a saved draft (d.DraftID) leaves Drafts once it is sent.
func (m *Mail) submit(ctx context.Context, d Draft, inReplyTo, refs []string, atts []Attachment) (string, error) {
	if err := validDraft(d); err != nil {
		return "", err
	}
	if d.DraftID != "" {
		dr, err := m.draft(ctx, d.DraftID, []string{"inReplyTo", "references"})
		if err != nil {
			return "", err
		}
		if inReplyTo == nil && refs == nil { // a reply drafted in any mail app stays in its conversation
			inReplyTo, refs = dr.InReplyTo, dr.References
		}
	}
	me, err := m.sender(ctx)
	if err != nil {
		return "", err
	}
	d.blobs = nil
	for _, p := range d.Pictures {
		if d.html == "" {
			break
		}
		// shortcut: the pictures are uploaded again with every message; keep their blob ids per account when sending gets heavy.
		a, err := m.Upload(ctx, "picture", p.Type, bytes.NewReader(p.Data))
		if err != nil {
			return "", err
		}
		d.blobs = append(d.blobs, a.BlobID)
	}
	d.Attachments = append(append([]Attachment{}, atts...), d.Attachments...)
	e := m.compose(d, me, inReplyTo, refs)
	submission := map[string]any{"identityId": me.ID, "emailId": "#e"}
	if len(d.Bcc) > 0 {
		// Bcc goes in the SMTP envelope only, so no copy, the Sent one included, carries a Bcc header.
		// shortcut: the Sent copy does not show who was in Bcc; store it there when a client needs to show it.
		var rcpt []map[string]string
		for _, a := range recipients(d) {
			rcpt = append(rcpt, map[string]string{"email": a.Email})
		}
		submission["envelope"] = map[string]any{"mailFrom": map[string]string{"email": me.Email}, "rcptTo": rcpt}
	}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Email/set", map[string]any{"accountId": m.acct, "create": map[string]any{"e": e}}, "0"},
		jmap.Invocation{"EmailSubmission/set", map[string]any{
			"accountId": m.acct,
			"create":    map[string]any{"s": submission},
			"onSuccessUpdateEmail": map[string]any{"#s": map[string]any{
				"mailboxIds/" + m.boxes[roleDrafts]: nil, "mailboxIds/" + m.boxes[roleSent]: true, "keywords/$draft": nil,
			}},
		}, "1"})
	if err != nil {
		return "", err
	}
	var es, sub setResult
	if err := decode(res[0], &es); err != nil {
		return "", err
	}
	if err := decode(res[1], &sub); err != nil {
		return "", err
	}
	if err := es.err(); err != nil {
		return "", err
	}
	if err := sub.err(); err != nil {
		// The new copy stays in Drafts, and so does the saved draft: nothing the user wrote is lost.
		return "", err
	}
	if d.DraftID != "" {
		// The message is sent: failing here would make the person send it twice, so a draft left behind is the lesser harm.
		_ = m.destroy(ctx, d.DraftID)
	}
	return es.Created["e"].ID, nil
}

// compose is the JMAP Email of d from me, in Drafts as a draft, plain text, with its attachments.
func (m *Mail) compose(d Draft, me identity, inReplyTo, refs []string) map[string]any {
	e := map[string]any{
		"mailboxIds": map[string]bool{m.boxes[roleDrafts]: true},
		"keywords":   map[string]bool{"$draft": true, "$seen": true},
		"from":       addrs([]jmap.Address{{Name: me.Name, Email: me.Email}}),
		"to":         addrs(d.To),
		"subject":    d.Subject,
		"bodyValues": map[string]any{"t": map[string]string{"value": d.Text}},
		"textBody":   []any{map[string]string{"partId": "t", "type": "text/plain"}},
	}
	if len(d.Cc) > 0 {
		e["cc"] = addrs(d.Cc)
	}
	if len(d.Attachments) > 0 {
		var l []any
		for _, a := range d.Attachments {
			l = append(l, map[string]any{"blobId": a.BlobID, "type": a.Type, "name": a.Name, "disposition": "attachment"})
		}
		e["attachments"] = l
	}
	if len(inReplyTo) > 0 {
		e["inReplyTo"], e["references"] = inReplyTo, refs
	}
	if d.html != "" {
		delete(e, "attachments") // withHTML puts them in the body structure
		return withHTML(e, d)
	}
	return e
}

// addrs leaves out empty names, which the server would otherwise write as `"" <addr>`.
func addrs(l []jmap.Address) []map[string]string {
	out := make([]map[string]string, len(l))
	for i, a := range l {
		out[i] = map[string]string{"email": a.Email}
		if a.Name != "" {
			out[i]["name"] = a.Name
		}
	}
	return out
}

func validDraft(d Draft) error {
	rcpt := recipients(d)
	if len(d.To) == 0 || len(rcpt) > maxRecipients {
		return fmt.Errorf("%w: a message needs 1 to %d recipients, at least one in to", ErrInvalid, maxRecipients)
	}
	for _, a := range rcpt {
		if p, err := mail.ParseAddress(a.Email); err != nil || p.Address != a.Email {
			return fmt.Errorf("%w: %q is not a mail address", ErrInvalid, a.Email)
		}
	}
	if strings.ContainsAny(d.Subject, "\r\n") {
		return fmt.Errorf("%w: subject must be one line", ErrInvalid)
	}
	return validAttachments(d.Attachments)
}

// recipients is To, Cc and Bcc in one list.
func recipients(d Draft) []jmap.Address {
	return append(append(append([]jmap.Address{}, d.To...), d.Cc...), d.Bcc...)
}

// signHTML is the HTML part of d: its text as written, each of its Blocks as its HTML, the
// signature under "-- " (the HTML one, else the plain one), then tail (a forward's quoted message).
// Empty when there is neither an HTML signature nor a block. A text that already ends with the plain
// signature (a draft held it) does not show it twice.
func signHTML(d Draft, tail string) string {
	if d.SignatureHTML == "" && len(d.Blocks) == 0 {
		return ""
	}
	text := strings.TrimRight(strings.ReplaceAll(d.Text, "\r\n", "\n"), "\n ")
	if d.Signature != "" {
		text = strings.TrimRight(strings.TrimSuffix(text, "-- \n"+d.Signature), "\n ")
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"></head><body>`)
	if text != "" {
		b.WriteString(blocksHTML(text, d.Blocks) + `<br>`)
	}
	switch {
	case d.SignatureHTML != "":
		b.WriteString(`<div>-- </div>` + d.SignatureHTML)
	case d.Signature != "":
		b.WriteString(`<div style="white-space:pre-wrap">-- ` + "\n" + html.EscapeString(d.Signature) + `</div>`)
	}
	if tail != "" {
		b.WriteString(`<br><div style="white-space:pre-wrap">` + html.EscapeString(tail) + `</div>`)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}

// blocksHTML is text as HTML, with each block's text in it replaced by the block's HTML.
func blocksHTML(text string, blocks []Block) string {
	var b strings.Builder
	para := func(s string) {
		if s = strings.Trim(s, "\n"); s != "" {
			b.WriteString(`<div style="white-space:pre-wrap">` + html.EscapeString(s) + `</div>`)
		}
	}
	for {
		at, next := -1, Block{}
		for _, k := range blocks {
			if i := strings.Index(text, k.Text); k.Text != "" && i >= 0 && (at < 0 || i < at) {
				at, next = i, k
			}
		}
		if at < 0 {
			para(text)
			return b.String()
		}
		para(text[:at])
		b.WriteString(next.HTML)
		text = text[at+len(next.Text):]
	}
}

// withHTML gives e a body structure for HTML and plain text: multipart/alternative of the text
// and the HTML, the HTML in multipart/related with each picture as an inline cid: part, and the
// attachments around it all in multipart/mixed.
func withHTML(e map[string]any, d Draft) map[string]any {
	var h any = map[string]string{"partId": "h", "type": "text/html"}
	if len(d.blobs) > 0 {
		parts := []any{h}
		for i, p := range d.Pictures {
			name := strings.TrimSuffix(p.CID, "@fluyo")
			parts = append(parts, map[string]any{
				"blobId": d.blobs[i], "type": p.Type, "cid": p.CID, "disposition": "inline", "name": name + logoExt(p.Type),
			})
		}
		h = map[string]any{"type": "multipart/related", "subParts": parts}
	}
	body := map[string]any{"type": "multipart/alternative", "subParts": []any{map[string]string{"partId": "t", "type": "text/plain"}, h}}
	if len(d.Attachments) > 0 {
		parts := []any{body}
		for _, a := range d.Attachments {
			parts = append(parts, map[string]any{"blobId": a.BlobID, "type": a.Type, "name": a.Name, "disposition": "attachment"})
		}
		body = map[string]any{"type": "multipart/mixed", "subParts": parts}
	}
	delete(e, "textBody")
	e["bodyValues"].(map[string]any)["h"] = map[string]string{"value": d.html}
	e["bodyStructure"] = body
	return e
}

func logoExt(typ string) string {
	return map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif"}[typ]
}
