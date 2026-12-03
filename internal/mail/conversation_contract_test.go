//go:build contract

package mail_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestConversationContract: three messages in one thread list as one item with count 3, a new
// reply puts the conversation on top, triage acts on the whole conversation, and the follow
// rules and Remind me keep it one conversation.
func TestConversationContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, b := newUser(t, hc, admin, "convct-"+tag+"-a"), newUser(t, hc, admin, "convct-"+tag+"-b")
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatalf("first List: %v", err)
	}
	if err := b.m.Decide(ctx, a.addr, mail.DecideIn); err != nil {
		t.Fatalf("Decide: %v", err)
	}

	subject := "workshop " + tag
	first := send(t, a, b, subject)
	waitIn(t, b, mail.Inbox, subject)
	answer := func(n int) {
		t.Helper()
		if _, err := a.m.Reply(ctx, first, mail.Draft{To: []jmap.Address{{Email: b.addr}}, Text: fmt.Sprintf("answer %d of %s", n, subject)}); err != nil {
			t.Fatalf("Reply %d: %v", n, err)
		}
	}
	answer(1)
	answer(2)
	top := waitTop(t, b, mail.Inbox, func(s mail.Summary) bool { return s.Count == 3 })
	if top.Subject != "Re: "+subject || len(top.Participants) != 1 || top.Participants[0].Email != a.addr || !top.Unread {
		t.Fatalf("the conversation: %+v", top)
	}
	if n := countThread(t, b, top.ThreadID); n != 1 {
		t.Fatalf("the conversation lists %d times, want once", n)
	}

	// Another conversation goes on top, then a new reply brings the first one back up.
	other := "other " + tag
	send(t, a, b, other)
	waitTop(t, b, mail.Inbox, func(s mail.Summary) bool { return s.Subject == other })
	answer(3)
	top = waitTop(t, b, mail.Inbox, func(s mail.Summary) bool { return s.ThreadID == top.ThreadID && s.Count == 4 })

	// To reply on the conversation and off again.
	if err := b.m.ToReply(ctx, top.ID, true); err != nil {
		t.Fatal(err)
	}
	l, err := b.m.List(ctx, mail.ToReply, mail.Page{Limit: 10})
	if err != nil || len(l) != 1 || l[0].Count != 4 {
		t.Fatalf("To reply holds the conversation once: %v %+v", err, l)
	}
	if byMsg, err := b.m.ListMessages(ctx, mail.ToReply, mail.Page{Limit: 10}); err != nil || len(byMsg) != 4 {
		t.Fatalf("every message of it is in To reply: %v %d", err, len(byMsg))
	}
	// A new message joins To reply.
	answer(4)
	waitTop(t, b, mail.Inbox, func(s mail.Summary) bool { return s.ThreadID == top.ThreadID && s.Count == 5 })
	if _, err := b.m.Follow(ctx, time.Now()); err != nil {
		t.Fatalf("Follow: %v", err)
	}
	if byMsg, err := b.m.ListMessages(ctx, mail.ToReply, mail.Page{Limit: 10}); err != nil || len(byMsg) != 5 {
		t.Fatalf("the new message did not join To reply: %v %d", err, len(byMsg))
	}
	if err := b.m.ToReply(ctx, top.ID, false); err != nil {
		t.Fatal(err)
	}
	if l, err := b.m.List(ctx, mail.ToReply, mail.Page{Limit: 10}); err != nil || len(l) != 0 {
		t.Fatalf("To reply off leaves %v %+v", err, l)
	}

	// Remind me takes the whole conversation; a due reminder brings it back as one conversation on top.
	if err := b.m.Remind(ctx, top.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := countThread(t, b, top.ThreadID); n != 0 {
		t.Fatal("the conversation is still in the Inbox after Remind me")
	}
	if _, err := b.m.ReturnDue(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatalf("ReturnDue: %v", err)
	}
	back := waitTop(t, b, mail.Inbox, func(s mail.Summary) bool { return s.Count == 5 })
	if !back.Back || countThread(t, b, back.ThreadID) != 1 {
		t.Fatalf("the conversation did not come back whole: %+v", back)
	}

	// A new message ends a reminder.
	if err := b.m.Remind(ctx, back.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	answer(5)
	waitTop(t, b, mail.Inbox, func(s mail.Summary) bool { return s.Subject == "Re: "+subject })
	got, err := b.m.Follow(ctx, time.Now())
	if err != nil || len(got) != 1 || got[0].Rule != "end-remind" {
		t.Fatalf("Follow: %v %+v", err, got)
	}
	if l, err := b.m.List(ctx, mail.Remind, mail.Page{Limit: 10}); err != nil || len(l) != 0 {
		t.Fatalf("Remind me still holds %v %+v", err, l)
	}

	// Reply to everyone goes to a, never to b itself.
	to, cc, err := b.m.Everyone(ctx, back.ID)
	if err != nil || len(to) != 1 || to[0].Email != a.addr || len(cc) != 0 {
		t.Fatalf("Everyone: %v to %v cc %v", err, to, cc)
	}
}

// waitTop waits until the newest item of stream s matches ok and returns it.
func waitTop(t *testing.T, u user, s mail.Stream, ok func(mail.Summary) bool) mail.Summary {
	t.Helper()
	var top mail.Summary
	retry(t, "the expected conversation on top of "+string(s), func() error {
		l, err := u.m.List(context.Background(), s, mail.Page{Limit: 10})
		if err != nil {
			return err
		}
		if len(l) == 0 || !ok(l[0]) {
			return errors.New("not yet")
		}
		top = l[0]
		return nil
	})
	return top
}

// countThread counts the Inbox items of thread id.
func countThread(t *testing.T, u user, id string) int {
	t.Helper()
	l, err := u.m.List(context.Background(), mail.Inbox, mail.Page{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range l {
		if s.ThreadID == id {
			n++
		}
	}
	return n
}
