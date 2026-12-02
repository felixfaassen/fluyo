package mail

import (
	"context"
	"fmt"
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
	return m.submit(ctx, d, nil, nil)
}

// Reply answers message id: To defaults to the original's Reply-To or From, Subject to "Re: …",
// and In-Reply-To and References point at the original. It returns the new message's id.
func (m *Mail) Reply(ctx context.Context, id string, d Draft) (string, error) {
	if err := m.ensure(ctx); err != nil {
		return "", err
	}
	o, err := m.get(ctx, id, []string{"from", "replyTo", "subject", "messageId", "references"})
	if err != nil {
		return "", err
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
	return m.submit(ctx, d, o.MessageID, append(o.References, o.MessageID...))
}

func (m *Mail) submit(ctx context.Context, d Draft, inReplyTo, refs []string) (string, error) {
	if err := validDraft(d); err != nil {
		return "", err
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Identity/get", map[string]any{"accountId": m.acct}, "0"})
	if err != nil {
		return "", err
	}
	var ids struct {
		List []struct {
			ID, Name, Email string
		} `json:"list"`
	}
	if err := decode(res[0], &ids); err != nil {
		return "", err
	}
	if len(ids.List) == 0 {
		return "", fmt.Errorf("%w: account has no sending identity", jmap.ErrServer)
	}
	me := ids.List[0]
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
	if len(inReplyTo) > 0 {
		e["inReplyTo"], e["references"] = inReplyTo, refs
	}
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
	res, err = m.c.Call(ctx,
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
		// The draft stays in Drafts, so nothing the user wrote is lost.
		return "", err
	}
	return es.Created["e"].ID, nil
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
	return nil
}

// recipients is To, Cc and Bcc in one list.
func recipients(d Draft) []jmap.Address {
	return append(append(append([]jmap.Address{}, d.To...), d.Cc...), d.Bcc...)
}
