//go:build contract

// Contract tests for internal/mail against a running Stalwart that `fluyo upgrade` or
// deploy/install.sh installed. They create two throwaway accounts through the admin API, sign
// them in with the OIDC device flow, and remove them at the end. Run:
//
//	go test -tags contract ./internal/mail/...
//
// Environment, with the defaults of the local instance (docs/deploy.md):
//
//	FLUYO_URL      public URL                                  https://localhost:31443
//	FLUYO_CONNECT  address that URL's host:port is reached on  127.0.0.1:31443
//	FLUYO_DOMAIN   mail domain                                 fluyo.test
//	FLUYO_CONTEXT  kubectl context holding Secret fluyo/stalwart-admin   rancher-desktop
package mail_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var (
	base        = env("FLUYO_URL", "https://localhost:31443")
	connect     = env("FLUYO_CONNECT", "127.0.0.1:31443")
	domain      = env("FLUYO_DOMAIN", "fluyo.test")
	kubeContext = env("FLUYO_CONTEXT", "rancher-desktop")
)

type user struct {
	name, addr, password string
	m                    *mail.Mail
	jc                   *jmap.Client
}

func TestMailContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, b := newUser(t, hc, admin, "mailct-"+tag+"-a"), newUser(t, hc, admin, "mailct-"+tag+"-b")
	page := mail.Page{Limit: 50}

	// The first call creates the folders and the Sieve script, so b's next mail waits in New senders.
	if _, err := b.m.List(ctx, mail.Inbox, page); err != nil {
		t.Fatalf("first List: %v", err)
	}
	s1 := "new sender " + tag
	send(t, a, b, s1)
	id1 := waitIn(t, b, mail.NewSenders, s1)

	msg, err := b.m.Read(ctx, id1)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if msg.Subject != s1 || len(msg.From) == 0 || msg.From[0].Email != a.addr || !strings.Contains(msg.Text, "body of "+s1) ||
		!slices.Equal(msg.Streams, []mail.Stream{mail.NewSenders}) {
		t.Fatalf("Read: %+v", msg)
	}
	if _, err := b.m.Read(ctx, "nonexistent"); !errors.Is(err, mail.ErrNotFound) {
		t.Fatalf("Read of a missing id: %v, want ErrNotFound", err)
	}
	retry(t, "Search finds the message", func() error {
		res, err := b.m.Search(ctx, mail.Query{Text: "sender " + tag}, page)
		if err != nil {
			return err
		}
		if !has(res, id1) {
			return errors.New("not found")
		}
		return nil
	})

	// Decide(updates): the waiting message moves, the next one is filed on delivery.
	if err := b.m.Decide(ctx, strings.ToUpper(a.addr), mail.DecideUpdates); err != nil {
		t.Fatalf("Decide updates: %v", err)
	}
	mustIn(t, b, mail.Updates, id1, true)
	mustIn(t, b, mail.NewSenders, id1, false)
	s2 := "updates delivery " + tag
	send(t, a, b, s2)
	id2 := waitIn(t, b, mail.Updates, s2)

	// MoveToStream(inbox) moves the filed mail and changes delivery.
	if err := b.m.MoveToStream(ctx, a.addr, mail.Inbox); err != nil {
		t.Fatalf("MoveToStream: %v", err)
	}
	mustIn(t, b, mail.Inbox, id1, true)
	mustIn(t, b, mail.Inbox, id2, true)
	mustIn(t, b, mail.Updates, id2, false)
	s3 := "inbox delivery " + tag
	send(t, a, b, s3)
	id3 := waitIn(t, b, mail.Inbox, s3)

	// Pagination: two pages of one are two different, newest-first messages.
	p1, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1})
	if err != nil || len(p1) != 1 || p1[0].ID != id3 {
		t.Fatalf("page 1: %v %+v", err, p1)
	}
	p2, err := b.m.List(ctx, mail.Inbox, mail.Page{Offset: 1, Limit: 1})
	if err != nil || len(p2) != 1 || p2[0].ID == id3 {
		t.Fatalf("page 2: %v %+v", err, p2)
	}

	// To reply and Keep sit beside the stream.
	for _, c := range []struct {
		s  mail.Stream
		on func(context.Context, string, bool) error
	}{{mail.ToReply, b.m.ToReply}, {mail.Keep, b.m.Keep}} {
		if err := c.on(ctx, id3, true); err != nil {
			t.Fatalf("%s on: %v", c.s, err)
		}
		mustIn(t, b, c.s, id3, true)
		mustIn(t, b, mail.Inbox, id3, true)
		if err := c.on(ctx, id3, false); err != nil {
			t.Fatalf("%s off: %v", c.s, err)
		}
		mustIn(t, b, c.s, id3, false)
		mustIn(t, b, mail.Inbox, id3, true)
	}
	if err := b.m.ToReply(ctx, "nonexistent", true); !errors.Is(err, mail.ErrNotFound) {
		t.Fatalf("ToReply of a missing id: %v, want ErrNotFound", err)
	}

	// Reply threads: a sees In-Reply-To and References pointing at the original.
	orig, err := b.m.Read(ctx, id3)
	if err != nil {
		t.Fatal(err)
	}
	sentID, err := b.m.Reply(ctx, id3, mail.Draft{Text: "a reply"})
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	// Thread: b's conversation holds the original and b's own sent reply, oldest first.
	retry(t, "Thread shows the original and the sent reply", func() error {
		th, err := b.m.Thread(ctx, orig.ThreadID, false)
		if err != nil {
			return err
		}
		ids := make([]string, len(th))
		for i, x := range th {
			ids[i] = x.ID
		}
		if !slices.Equal(ids, []string{id3, sentID}) || th[1].Text != "a reply" {
			return fmt.Errorf("thread %v, want [%s %s]", ids, id3, sentID)
		}
		return nil
	})
	if _, err := b.m.Thread(ctx, "nonexistent", false); !errors.Is(err, mail.ErrNotFound) {
		t.Fatalf("Thread of a missing id: %v, want ErrNotFound", err)
	}
	// Seen sets and clears $seen.
	for _, on := range []bool{true, false} {
		if err := b.m.Seen(ctx, id3, on); err != nil {
			t.Fatalf("Seen %v: %v", on, err)
		}
		if m, err := b.m.Read(ctx, id3); err != nil || m.Unread == on {
			t.Fatalf("after Seen %v: unread %v, %v", on, m.Unread, err)
		}
	}
	// a never decided on b, so the reply waits in a's New senders.
	rid := waitIn(t, a, mail.NewSenders, "Re: "+s3)
	r, err := a.m.Read(ctx, rid)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.InReplyTo, orig.MessageID) || !slices.Contains(r.References, orig.MessageID[0]) || r.Text != "a reply" {
		t.Fatalf("reply headers: in-reply-to %v references %v text %q, original %v", r.InReplyTo, r.References, r.Text, orig.MessageID)
	}

	// Decide(receipts) and Decide(block) file the next deliveries.
	if err := b.m.Decide(ctx, a.addr, mail.DecideReceipts); err != nil {
		t.Fatal(err)
	}
	s4 := "receipt " + tag
	send(t, a, b, s4)
	waitIn(t, b, mail.Receipts, s4)
	if err := b.m.Decide(ctx, a.addr, mail.DecideBlock); err != nil {
		t.Fatal(err)
	}
	s5 := "unwanted " + tag
	send(t, a, b, s5)
	retry(t, "blocked mail lands outside every stream", func() error {
		res, err := b.m.Search(ctx, mail.Query{Text: "unwanted " + tag}, page)
		if err != nil {
			return err
		}
		if len(res) == 0 {
			return errors.New("not delivered yet")
		}
		m, err := b.m.Read(ctx, res[0].ID)
		if err != nil {
			return err
		}
		if len(m.Streams) != 0 {
			return fmt.Errorf("in streams %v", m.Streams)
		}
		return nil
	})

	// Repair: with the script deactivated (as a vacation response does), the next call reactivates it.
	if _, err := b.jc.Call(ctx, jmap.Invocation{"SieveScript/set", map[string]any{
		"accountId": b.jc.AccountID(), "onSuccessDeactivateScript": true,
	}, "0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.m.List(ctx, mail.Inbox, page); err != nil {
		t.Fatal(err)
	}
	if !scriptActive(t, b) {
		t.Fatal("fluyo script not reactivated")
	}

	// Input errors and a rejected token.
	if err := b.m.Decide(ctx, "not an address", mail.DecideIn); !errors.Is(err, mail.ErrInvalid) {
		t.Fatalf("Decide with a bad sender: %v", err)
	}
	if _, err := b.m.Send(ctx, mail.Draft{Text: "x"}); !errors.Is(err, mail.ErrInvalid) {
		t.Fatalf("Send without recipients: %v", err)
	}
	bad := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: "invalid"})
	if _, err := bad.List(ctx, mail.Inbox, page); !errors.Is(err, jmap.ErrUnauthorized) {
		t.Fatalf("List with a bad token: %v", err)
	}
}

// TestUndoContract: Undecide brings a sender's mail back to New senders, a block's trash too,
// never what the person deleted; Clear archives a stream and Restore undoes it.
func TestUndoContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, b := newUser(t, hc, admin, "undoct-"+tag+"-a"), newUser(t, hc, admin, "undoct-"+tag+"-b")
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	inNoStream := func(id string) {
		t.Helper()
		if m, err := b.m.Read(ctx, id); err != nil || len(m.Streams) != 0 {
			t.Fatalf("%s: streams %v, %v; want none", id, m.Streams, err)
		}
	}

	// Block, then undo: the blocked mail comes back from the trash.
	s1 := "first " + tag
	send(t, a, b, s1)
	id1 := waitIn(t, b, mail.NewSenders, s1)
	if err := b.m.Decide(ctx, a.addr, mail.DecideBlock); err != nil {
		t.Fatal(err)
	}
	inNoStream(id1)
	if err := b.m.Undecide(ctx, a.addr); err != nil {
		t.Fatalf("Undecide after block: %v", err)
	}
	mustIn(t, b, mail.NewSenders, id1, true)

	// Let in, the person deletes a message, then undo: the deleted one stays in the trash.
	if err := b.m.Decide(ctx, a.addr, mail.DecideIn); err != nil {
		t.Fatal(err)
	}
	s2 := "second " + tag
	send(t, a, b, s2)
	id2 := waitIn(t, b, mail.Inbox, s2)
	trashMessage(t, b, id2)
	if err := b.m.Undecide(ctx, a.addr); err != nil {
		t.Fatalf("Undecide after let in: %v", err)
	}
	mustIn(t, b, mail.NewSenders, id1, true)
	mustIn(t, b, mail.Inbox, id1, false)
	inNoStream(id2)
	s3 := "third " + tag
	send(t, a, b, s3)
	id3 := waitIn(t, b, mail.NewSenders, s3)

	// Clear Updates: everything leaves the stream and stays readable; Restore puts back only archived ids.
	if err := b.m.Decide(ctx, a.addr, mail.DecideUpdates); err != nil {
		t.Fatal(err)
	}
	mustIn(t, b, mail.Updates, id3, true)
	ids, err := b.m.Clear(ctx, mail.Updates)
	if err != nil || !slices.Contains(ids, id1) || !slices.Contains(ids, id3) {
		t.Fatalf("Clear: %v %v", ids, err)
	}
	mustIn(t, b, mail.Updates, id1, false)
	inNoStream(id3)
	skipped, err := b.m.Restore(ctx, mail.Updates, []string{id1, id3, id2, "nonexistent"})
	if err != nil || !slices.Equal(skipped, []string{id2, "nonexistent"}) {
		t.Fatalf("Restore: skipped %v, %v", skipped, err)
	}
	mustIn(t, b, mail.Updates, id1, true)
	mustIn(t, b, mail.Updates, id3, true)
	inNoStream(id2)
	if _, err := b.m.Clear(ctx, mail.Inbox); !errors.Is(err, mail.ErrInvalid) {
		t.Fatalf("Clear inbox: %v, want ErrInvalid", err)
	}
}

// TestDomainContract: a decision on a domain files mail from a new address at it, an address
// decision at that domain wins, undoing that address falls back to the domain, and undoing the
// domain leaves addresses with their own decision alone.
func TestDomainContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, c, b := newUser(t, hc, admin, "domct-"+tag+"-a"), newUser(t, hc, admin, "domct-"+tag+"-c"),
		newUser(t, hc, admin, "domct-"+tag+"-b")
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	at := "@" + strings.ToUpper(domain)

	s1 := "from a " + tag
	send(t, a, b, s1)
	id1 := waitIn(t, b, mail.NewSenders, s1)
	if err := b.m.Decide(ctx, at, mail.DecideUpdates); err != nil {
		t.Fatalf("Decide domain: %v", err)
	}
	mustIn(t, b, mail.Updates, id1, true)
	mustIn(t, b, mail.NewSenders, id1, false)

	// c never wrote before: their first mail skips New senders.
	s2 := "from c " + tag
	send(t, c, b, s2)
	id2 := waitIn(t, b, mail.Updates, s2)

	// An address decision at the domain wins, for the mail there and the next delivery.
	if err := b.m.MoveToStream(ctx, c.addr, mail.Inbox); err != nil {
		t.Fatal(err)
	}
	mustIn(t, b, mail.Inbox, id2, true)
	mustIn(t, b, mail.Updates, id1, true)
	s3 := "c again " + tag
	send(t, c, b, s3)
	id3 := waitIn(t, b, mail.Inbox, s3)

	// Undo the address: c's mail follows the domain's decision again.
	if err := b.m.Undecide(ctx, c.addr); err != nil {
		t.Fatalf("Undecide address under a domain: %v", err)
	}
	mustIn(t, b, mail.Updates, id2, true)
	mustIn(t, b, mail.Updates, id3, true)
	mustIn(t, b, mail.Inbox, id2, false)

	// Undo the domain: a's mail waits in New senders again, c keeps their own decision.
	if err := b.m.MoveToStream(ctx, c.addr, mail.Inbox); err != nil {
		t.Fatal(err)
	}
	if err := b.m.Undecide(ctx, at); err != nil {
		t.Fatalf("Undecide domain: %v", err)
	}
	mustIn(t, b, mail.NewSenders, id1, true)
	mustIn(t, b, mail.Updates, id1, false)
	mustIn(t, b, mail.Inbox, id3, true)
	s4 := "a after undo " + tag
	send(t, a, b, s4)
	waitIn(t, b, mail.NewSenders, s4)

	// Block the domain, the person deletes one of c's messages, then c's decision is undone: c's
	// mail goes to the trash marked as blocked, and the deleted message stays unmarked.
	if err := b.m.Decide(ctx, at, mail.DecideBlock); err != nil {
		t.Fatal(err)
	}
	mustIn(t, b, mail.Inbox, id2, true)
	trashMessage(t, b, id3)
	if err := b.m.Undecide(ctx, c.addr); err != nil {
		t.Fatalf("Undecide address under a blocked domain: %v", err)
	}
	if k := keywords(t, b, id2); !k["$fluyo-blocked"] || inStream(t, b, id2) {
		t.Fatalf("%s after undo under a block: keywords %v, still in a stream", id2, k)
	}
	if k := keywords(t, b, id3); k["$fluyo-blocked"] {
		t.Fatalf("the message the person deleted got marked as blocked: %v", k)
	}

	if err := b.m.Decide(ctx, "@localhost", mail.DecideIn); !errors.Is(err, mail.ErrInvalid) {
		t.Fatalf("Decide with a bad domain: %v", err)
	}
}

// TestDomainFilterContract: a domain decision on a real multi-label domain moves every waiting
// message from that domain, older ones too, and leaves a subdomain's mail where it is.
func TestDomainFilterContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	b := newUser(t, hc, adminAuth(t), "domfct-"+randHex(4))
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, from := range []string{"Eva Lindgren <eva.lindgren@mobilitydays.eu>", "tickets@MobilityDays.eu",
		"Programme <programme@mobilitydays.eu>", "news@news.mobilitydays.eu"} {
		ids[from] = importMail(t, hc, b, from, time.Hour)
	}
	// More recent mail than move's unfiltered look at the newest messages, so only the from filter
	// can find the older ones.
	for i := range 260 {
		importMail(t, hc, b, fmt.Sprintf("filler%d@other.test", i), 0)
	}
	retry(t, "the full-text index has the imports", func() error {
		res, err := b.m.Search(ctx, mail.Query{Text: "mobilitydays"}, mail.Page{Limit: 10})
		if err != nil || len(res) < 4 {
			return fmt.Errorf("found %d (%w)", len(res), err)
		}
		return nil
	})
	if err := b.m.Decide(ctx, "@mobilitydays.eu", mail.DecideUpdates); err != nil {
		t.Fatal(err)
	}
	for from, id := range ids {
		mustIn(t, b, mail.Updates, id, !strings.Contains(from, "news."))
	}
}

// importMail puts a message from from, received age ago, into the user's New senders folder.
func importMail(t *testing.T, hc *http.Client, u user, from string, age time.Duration) string {
	t.Helper()
	ctx := context.Background()
	acct := u.jc.AccountID()
	raw := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: imported %s\r\nMessage-ID: <%s@import.test>\r\n"+
		"Content-Type: text/plain\r\n\r\nimported\r\n", from, u.addr, randHex(4), randHex(8))
	req, _ := http.NewRequest(http.MethodPost, base+"/jmap/upload/"+acct+"/", strings.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+u.jc.Token)
	req.Header.Set("Content-Type", "message/rfc822")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up struct {
		BlobID string `json:"blobId"`
	}
	err = json.NewDecoder(resp.Body).Decode(&up)
	_ = resp.Body.Close()
	if err != nil || up.BlobID == "" {
		t.Fatalf("upload: HTTP %d %v", resp.StatusCode, err)
	}
	res, err := u.jc.Call(ctx,
		jmap.Invocation{"Mailbox/query", map[string]any{"accountId": acct, "filter": map[string]any{"name": "New senders"}}, "0"},
		jmap.Invocation{"Email/import", map[string]any{"accountId": acct, "emails": map[string]any{"e": map[string]any{
			"blobId": up.BlobID, "#mailboxIds": map[string]any{"resultOf": "0", "name": "Mailbox/query", "path": "/ids"},
			"receivedAt": time.Now().Add(-age).UTC().Format(time.RFC3339),
		}}}, "1"})
	if err != nil {
		t.Fatal(err)
	}
	var im struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	if err := json.Unmarshal(res[1], &im); err != nil || im.Created["e"].ID == "" {
		t.Fatalf("Email/import: %v %s", err, res[1])
	}
	return im.Created["e"].ID
}

// keywords returns the keywords of a message.
func keywords(t *testing.T, u user, id string) map[string]bool {
	t.Helper()
	res, err := u.jc.Call(context.Background(), jmap.Invocation{"Email/get", map[string]any{
		"accountId": u.jc.AccountID(), "ids": []string{id}, "properties": []string{"keywords"},
	}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		List []struct {
			Keywords map[string]bool `json:"keywords"`
		} `json:"list"`
	}
	if err := json.Unmarshal(res[0], &g); err != nil || len(g.List) != 1 {
		t.Fatalf("Email/get keywords: %v %s", err, res[0])
	}
	return g.List[0].Keywords
}

// inStream reports whether a message sits in any stream.
func inStream(t *testing.T, u user, id string) bool {
	t.Helper()
	m, err := u.m.Read(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return len(m.Streams) > 0
}

// trashMessage moves a message to the trash the way a mail client's delete does.
func trashMessage(t *testing.T, u user, id string) {
	t.Helper()
	ctx := context.Background()
	acct := u.jc.AccountID()
	res, err := u.jc.Call(ctx, jmap.Invocation{"Mailbox/query", map[string]any{
		"accountId": acct, "filter": map[string]any{"role": "trash"},
	}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	var q struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(res[0], &q); err != nil || len(q.IDs) != 1 {
		t.Fatalf("trash mailbox: %v %s", err, res[0])
	}
	if _, err := u.jc.Call(ctx, jmap.Invocation{"Email/set", map[string]any{
		"accountId": acct, "update": map[string]any{id: map[string]any{"mailboxIds": map[string]bool{q.IDs[0]: true}}},
	}, "0"}); err != nil {
		t.Fatal(err)
	}
}

// TestBcc: a Bcc recipient gets the message, and the To and Cc copies carry no Bcc header and
// no trace of the Bcc address.
func TestBcc(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, to, cc, bcc := newUser(t, hc, admin, "bccct-"+tag+"-a"), newUser(t, hc, admin, "bccct-"+tag+"-to"),
		newUser(t, hc, admin, "bccct-"+tag+"-cc"), newUser(t, hc, admin, "bccct-"+tag+"-bcc")
	subject := "bcc check " + tag
	if _, err := a.m.Send(ctx, mail.Draft{
		To: []jmap.Address{{Email: to.addr}}, Cc: []jmap.Address{{Email: cc.addr}}, Bcc: []jmap.Address{{Email: bcc.addr}},
		Subject: subject, Text: "body of " + subject,
	}); err != nil {
		t.Fatalf("Send with Bcc: %v", err)
	}
	for _, u := range []user{to, cc, bcc} {
		var id string
		retry(t, u.name+" receives the message", func() error {
			res, err := u.m.Search(ctx, mail.Query{Text: "check " + tag}, mail.Page{Limit: 10})
			if err != nil || len(res) == 0 {
				return fmt.Errorf("not there (%w)", err)
			}
			id = res[0].ID
			return nil
		})
		if u.addr == bcc.addr {
			continue
		}
		res, err := u.jc.Call(ctx, jmap.Invocation{"Email/get", map[string]any{
			"accountId": u.jc.AccountID(), "ids": []string{id}, "properties": []string{"headers"},
		}, "0"})
		if err != nil {
			t.Fatal(err)
		}
		var g struct {
			List []struct {
				Headers []struct{ Name, Value string } `json:"headers"`
			} `json:"list"`
		}
		if err := json.Unmarshal(res[0], &g); err != nil || len(g.List) != 1 {
			t.Fatalf("Email/get headers: %v %s", err, res[0])
		}
		sawCc := false
		for _, h := range g.List[0].Headers {
			if strings.EqualFold(h.Name, "bcc") || strings.Contains(strings.ToLower(h.Value), bcc.addr) {
				t.Errorf("%s's copy leaks the Bcc: %s: %s", u.name, h.Name, h.Value)
			}
			sawCc = sawCc || strings.EqualFold(h.Name, "cc") && strings.Contains(strings.ToLower(h.Value), cc.addr)
		}
		if !sawCc { // proves the headers were read at all
			t.Errorf("%s's copy has no Cc header naming %s", u.name, cc.addr)
		}
	}
}

func send(t *testing.T, from, to user, subject string) string {
	t.Helper()
	id, err := from.m.Send(context.Background(), mail.Draft{
		To: []jmap.Address{{Email: to.addr}}, Subject: subject, Text: "body of " + subject,
	})
	if err != nil {
		t.Fatalf("Send %q: %v", subject, err)
	}
	return id
}

// waitIn waits for a message with the subject in stream s and returns its id.
func waitIn(t *testing.T, u user, s mail.Stream, subject string) string {
	t.Helper()
	var id string
	retry(t, fmt.Sprintf("%q arrives in %s", subject, s), func() error {
		res, err := u.m.List(context.Background(), s, mail.Page{Limit: 50})
		if err != nil {
			return err
		}
		for _, m := range res {
			if m.Subject == subject {
				id = m.ID
				return nil
			}
		}
		return errors.New("not there")
	})
	return id
}

func mustIn(t *testing.T, u user, s mail.Stream, id string, want bool) {
	t.Helper()
	res, err := u.m.List(context.Background(), s, mail.Page{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if has(res, id) != want {
		t.Fatalf("%s holds %s: %v, want %v", s, id, !want, want)
	}
}

func has(l []mail.Summary, id string) bool {
	return slices.ContainsFunc(l, func(s mail.Summary) bool { return s.ID == id })
}

func scriptActive(t *testing.T, u user) bool {
	t.Helper()
	res, err := u.jc.Call(context.Background(), jmap.Invocation{"SieveScript/get", map[string]any{"accountId": u.jc.AccountID()}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		List []struct {
			Name     string
			IsActive bool `json:"isActive"`
		}
	}
	_ = json.Unmarshal(res[0], &g)
	for _, s := range g.List {
		if s.Name == "fluyo" && s.IsActive {
			return true
		}
	}
	return false
}

// retry gives asynchronous delivery up to 30 seconds.
func retry(t *testing.T, what string, f func() error) {
	t.Helper()
	var err error
	for range 15 {
		if err = f(); err == nil {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("%s: %v", what, err)
}

// newUser creates an account, removes it when the test ends, and signs it in with the device flow.
func newUser(t *testing.T, hc *http.Client, admin, name string) user {
	t.Helper()
	return newScopedUser(t, hc, admin, name, "")
}

// newScopedUser signs in with scope (empty: the CLI's); oidc.WebScopes stands in for the web session.
func newScopedUser(t *testing.T, hc *http.Client, admin, name, scope string) user {
	t.Helper()
	ctx := context.Background()
	password := randHex(16)
	var dom struct {
		List []struct{ ID, Name string } `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Domain/get",{"properties":["name"]},"0"]`, &dom)
	domainID := ""
	for _, d := range dom.List {
		if d.Name == domain {
			domainID = d.ID
		}
	}
	if domainID == "" {
		t.Fatalf("domain %s not found; install the instance first", domain)
	}
	create, _ := json.Marshal([]any{"x:Account/set", map[string]any{"create": map[string]any{"u": map[string]any{
		"@type": "User", "name": name, "domainId": domainID, "roles": map[string]any{"@type": "User"},
		"credentials": map[string]any{"0": map[string]any{"@type": "Password", "secret": password}},
	}}}, "0"})
	var created struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	adminCall(t, hc, admin, string(create), &created)
	accountID := created.Created["u"].ID
	if accountID == "" {
		t.Fatalf("account %s not created", name)
	}
	t.Cleanup(func() {
		var out struct {
			Destroyed []string `json:"destroyed"`
		}
		adminCall(t, hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, accountID), &out)
		if len(out.Destroyed) != 1 {
			t.Errorf("account %s not removed", name)
		}
	})

	p, err := oidc.Discover(ctx, hc, base)
	if err != nil {
		t.Fatal(err)
	}
	oc := &oidc.Client{HTTP: hc, Provider: p, Sleep: oidc.SleepCtx, Now: time.Now, Scope: scope}
	if oc.ClientID, err = oc.Register(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := oc.StartDevice(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveDevice(hc, name, password, d.UserCode); err != nil {
		t.Fatalf("device approval: %v", err)
	}
	pollCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tok, err := oc.PollDevice(pollCtx, d)
	if err != nil {
		t.Fatal(err)
	}
	jc := &jmap.Client{HTTP: hc, Server: base, Token: tok.AccessToken}
	return user{name: name, addr: name + "@" + domain, password: password, m: mail.New(jc), jc: jc}
}

// adminAuth reads the administrator from Secret stalwart-admin as a Basic credential.
func adminAuth(t *testing.T) string {
	t.Helper()
	get := func(key string) string {
		out, err := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "get", "secret", "stalwart-admin",
			"-o", "jsonpath={.data."+key+"}").Output()
		if err != nil {
			t.Fatalf("reading Secret stalwart-admin: %v", err)
		}
		b, err := base64.StdEncoding.DecodeString(string(out))
		if err != nil || len(b) == 0 {
			t.Fatalf("Secret stalwart-admin has no %s", key)
		}
		return string(b)
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(get("username")+":"+get("password")))
}

// adminCall sends one admin method call and decodes its arguments; it reports error types only.
func adminCall(t *testing.T, hc *http.Client, auth, call string, out any) {
	t.Helper()
	body := `{"using":["urn:ietf:params:jmap:core","urn:stalwart:jmap"],"methodCalls":[` + call + `]}`
	req, _ := http.NewRequest(http.MethodPost, base+"/jmap/", strings.NewReader(body))
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r struct {
		MethodResponses [][3]json.RawMessage `json:"methodResponses"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || len(r.MethodResponses) == 0 {
		t.Fatalf("admin call: HTTP %d", resp.StatusCode)
	}
	var name string
	_ = json.Unmarshal(r.MethodResponses[0][0], &name)
	if name == "error" {
		var e struct{ Type string }
		_ = json.Unmarshal(r.MethodResponses[0][1], &e)
		t.Fatalf("admin call: %s", e.Type)
	}
	if err := json.Unmarshal(r.MethodResponses[0][1], out); err != nil {
		t.Fatal(err)
	}
}

// httpClient sends the public URL's host:port to the connect address and keeps the URL intact.
func httpClient(t *testing.T) *http.Client {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// shortcut: the test instance has a self-signed certificate; verify it once instances get real TLS.
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // test instance only
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == u.Host {
			addr = connect
		}
		return dial(ctx, network, addr)
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}
}

// approveDevice sends what Stalwart's /device page sends when the user approves the code.
func approveDevice(hc *http.Client, user, password, code string) error {
	body, _ := json.Marshal(map[string]any{
		"type": "authDevice", "accountName": user, "accountSecret": password, "code": code, "consent": true,
	})
	resp, err := hc.Post(base+"/api/auth", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// TestSchedulerKey proves the narrowed scheduler key does what ReturnDue needs, including the
// Sieve repair after another client activated a different script, and cannot send.
func TestSchedulerKey(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	tag := randHex(4)
	a, b := newUser(t, hc, adminAuth(t), "keyct-"+tag+"-a"), newScopedUser(t, hc, adminAuth(t), "keyct-"+tag+"-b", oidc.WebScopes)
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	key, err := b.m.SchedulerKey(ctx)
	if err != nil {
		t.Fatalf("SchedulerKey: %v", err)
	}
	km := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: key})

	subject := "remind " + tag
	send(t, a, b, subject)
	id := waitIn(t, b, mail.NewSenders, subject)
	if err := b.m.Remind(ctx, id, time.Now().Add(2*time.Second)); err != nil {
		t.Fatalf("Remind: %v", err)
	}
	mustIn(t, b, mail.Remind, id, true)
	mustIn(t, b, mail.NewSenders, id, false)
	// Another client turns its own script on; the scheduler's run makes Fluyo's active again.
	if _, err := b.jc.Call(ctx, jmap.Invocation{"SieveScript/set", map[string]any{
		"accountId": b.jc.AccountID(), "onSuccessDeactivateScript": true}, "0"}); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	time.Sleep(3 * time.Second)
	got, err := km.ReturnDue(ctx, time.Now())
	if err != nil || len(got) != 1 || got[0].Old != id {
		t.Fatalf("ReturnDue with the key: %v %v", got, err)
	}
	if !scriptActive(t, b) {
		t.Error("the scheduler run did not reactivate the Sieve script")
	}
	inbox, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1})
	if err != nil || len(inbox) != 1 || inbox[0].ID != got[0].New || !inbox[0].Unread || !inbox[0].Back {
		t.Fatalf("top of the Inbox: %+v %v", inbox, err)
	}
	mustIn(t, b, mail.Remind, got[0].New, false)
	if err := b.m.Seen(ctx, got[0].New, true); err != nil {
		t.Fatal(err)
	}
	if l, _ := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); len(l) != 1 || l[0].Back {
		t.Errorf("opening it ends Back for you: %+v", l)
	}
	if _, err := km.Send(ctx, mail.Draft{To: []jmap.Address{{Email: a.addr}}, Subject: "no", Text: "no"}); err == nil {
		t.Error("the scheduler key could send mail")
	}

	// A CLI-scope token may not create a key: Stalwart's answer maps to ErrForbidden.
	if _, err := a.m.SchedulerKey(ctx); !errors.Is(err, mail.ErrForbidden) {
		t.Errorf("SchedulerKey with the CLI scope: %v, want ErrForbidden", err)
	}

	// A revoked key: the scheduler's next run gets ErrUnauthorized, which drops the key.
	res, err := b.jc.Call(ctx, jmap.Invocation{"x:ApiKey/get", map[string]any{}, "0"})
	if err != nil {
		t.Fatalf("listing keys: %v", err)
	}
	var keys struct {
		List []struct{ ID string } `json:"list"`
	}
	if err := json.Unmarshal(res[0], &keys); err != nil || len(keys.List) != 1 {
		t.Fatalf("keys: %v %s", err, res[0])
	}
	if _, err := b.jc.Call(ctx, jmap.Invocation{"x:ApiKey/set", map[string]any{"destroy": []string{keys.List[0].ID}}, "0"}); err != nil {
		t.Fatalf("revoking the key: %v", err)
	}
	if _, err := km.ReturnDue(ctx, time.Now()); !errors.Is(err, jmap.ErrUnauthorized) {
		t.Errorf("ReturnDue with a revoked key: %v, want ErrUnauthorized", err)
	}
}

// TestReturnDueDestroyRefused forces a failed destroy with a key that lacks jmapEmailDestroy: the
// copy is in the Inbox, the original moves to the trash without its reminder, and the next run
// imports nothing again.
func TestReturnDueDestroyRefused(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	tag := randHex(4)
	a, b := newUser(t, hc, adminAuth(t), "destct-"+tag+"-a"), newScopedUser(t, hc, adminAuth(t), "destct-"+tag+"-b", oidc.WebScopes)
	perms := map[string]bool{}
	for _, p := range []string{"authenticate", "jmapMailboxGet", "jmapMailboxCreate", "jmapEmailGet", "jmapEmailQuery",
		"jmapEmailUpdate", "jmapEmailImport", "jmapBlobGet", "jmapBlobUpload", "jmapThreadGet", "jmapSieveScriptGet",
		"jmapSieveScriptCreate", "jmapSieveScriptUpdate", "jmapSieveScriptValidate"} {
		perms[p] = true
	}
	res, err := b.jc.Call(ctx, jmap.Invocation{"x:ApiKey/set", map[string]any{"create": map[string]any{"k": map[string]any{
		"description": "Fluyo contract test: no destroy",
		"permissions": map[string]any{"@type": "Replace", "permissions": perms},
	}}}, "0"})
	if err != nil {
		t.Fatalf("key without destroy: %v", err)
	}
	var created struct {
		Created map[string]struct{ Secret string } `json:"created"`
	}
	if err := json.Unmarshal(res[0], &created); err != nil || created.Created["k"].Secret == "" {
		t.Fatalf("key without destroy: %v %s", err, res[0])
	}
	km := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: created.Created["k"].Secret})
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil { // sets up the streams before mail arrives
		t.Fatal(err)
	}

	subject := "destroy refused " + tag
	send(t, a, b, subject)
	id := waitIn(t, b, mail.NewSenders, subject)
	if err := b.m.Remind(ctx, id, time.Now().Add(time.Second)); err != nil {
		t.Fatalf("Remind: %v", err)
	}
	time.Sleep(2 * time.Second)
	if _, err := km.ReturnDue(ctx, time.Now()); err == nil {
		t.Fatal("a refused destroy must report an error")
	}
	inbox, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 5})
	if err != nil || len(inbox) != 1 || inbox[0].Subject != subject || inbox[0].ID == id {
		t.Fatalf("the copy in the Inbox: %+v %v", inbox, err)
	}
	mustIn(t, b, mail.Remind, id, false)
	got, err := km.ReturnDue(ctx, time.Now())
	if err != nil || len(got) != 0 {
		t.Fatalf("second run: %v %v", got, err)
	}
	if l, _ := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 5}); len(l) != 1 {
		t.Fatalf("a second copy in the Inbox: %+v", l)
	}
}
