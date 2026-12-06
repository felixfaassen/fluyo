package mail

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

var t0 = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

func addr(s string) []jmap.Address { return []jmap.Address{{Email: s}} }

// workshop is a conversation of three: Ruben writes, the user answers, Marloes writes; and a
// message of its own from Ines.
func workshop() *fakeStore {
	return &fakeStore{emails: map[string]*email{
		"r1": {ID: "r1", BlobID: "br", ThreadID: "w", ReceivedAt: t0, From: addr("ruben@example.nl"), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{"$seen": true}},
		"s1": {ID: "s1", ThreadID: "w", ReceivedAt: t0.Add(time.Hour), From: addr("noor@example.nl"), MailboxIDs: map[string]bool{"se": true}, Keywords: map[string]bool{"$seen": true}},
		"m1": {ID: "m1", BlobID: "bm", ThreadID: "w", ReceivedAt: t0.Add(2 * time.Hour), From: addr("marloes@example.nl"), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}},
		"dr": {ID: "dr", ThreadID: "w", ReceivedAt: t0.Add(3 * time.Hour), From: addr("noor@example.nl"), MailboxIDs: map[string]bool{"dr": true}, Keywords: map[string]bool{"$draft": true}},
		"i1": {ID: "i1", ThreadID: "i", ReceivedAt: t0.Add(90 * time.Minute), From: addr("ines@example.nl"), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{"$seen": true}},
	}}
}

func TestListByConversation(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	m := f.serve(t)
	got, err := m.List(ctx, Inbox, Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "m1" || got[1].ID != "i1" {
		t.Fatalf("want one row per conversation, newest first (m1, i1): %+v", got)
	}
	w := got[0]
	if w.Count != 3 || !w.Unread {
		t.Errorf("count %d (want 3: the draft is left out, the user's reply counts), unread %v", w.Count, w.Unread)
	}
	var who []string
	for _, a := range w.Participants {
		who = append(who, a.Email)
	}
	if !slices.Equal(who, []string{"ruben@example.nl", "marloes@example.nl"}) {
		t.Errorf("participants %v, want the senders oldest first without the user", who)
	}
	if got[1].Count != 1 || got[1].Unread || len(got[1].Participants) != 1 {
		t.Errorf("a single message: %+v", got[1])
	}

	// A new message in the older conversation puts it on top.
	f.emails["i2"] = &email{ID: "i2", ThreadID: "i", ReceivedAt: t0.Add(4 * time.Hour), From: addr("ines@example.nl"),
		MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}}
	got, err = m.List(ctx, Inbox, Page{Limit: 10})
	if err != nil || len(got) != 2 || got[0].ID != "i2" || got[0].Count != 2 || !got[0].Unread {
		t.Fatalf("after a new message: %v %+v", err, got)
	}

	byMsg, err := m.ListMessages(ctx, Inbox, Page{Limit: 10})
	if err != nil || len(byMsg) != 4 {
		t.Fatalf("by message: %v %d items, want 4", err, len(byMsg))
	}
}

func TestTriagePerConversation(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	m := f.serve(t)
	if err := m.ToReply(ctx, "m1", true); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"r1": true, "m1": true, "s1": false, "dr": false, "i1": false} {
		if f.emails[id].MailboxIDs["rp"] != want {
			t.Errorf("To reply on %s: %v, want %v", id, !want, want)
		}
	}
	if err := m.ToReply(ctx, "r1", false); err != nil {
		t.Fatal(err)
	}
	if f.emails["r1"].MailboxIDs["rp"] || f.emails["m1"].MailboxIDs["rp"] {
		t.Error("To reply off leaves a message of the conversation in To reply")
	}

	if err := m.Seen(ctx, "m1", true); err != nil {
		t.Fatal(err)
	}
	if !f.emails["m1"].Keywords["$seen"] {
		t.Error("Seen leaves the conversation unread")
	}

	at := t0.Add(-time.Minute)
	if err := m.Remind(ctx, "m1", at); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "m1"} {
		if e := f.emails[id]; e.MailboxIDs["in"] || !e.MailboxIDs["rm"] || countRemind(e.Keywords) != 1 {
			t.Fatalf("Remind me on %s: %+v", id, e)
		}
	}
	if e := f.emails["s1"]; e.MailboxIDs["rm"] {
		t.Error("the user's own reply went to Remind me")
	}

	// Due: the newest comes back on top with a new id, the older one in place.
	got, err := m.ReturnDue(ctx, t0)
	if err != nil || len(got) != 2 {
		t.Fatalf("ReturnDue: %v %+v", err, got)
	}
	if r := f.emails["r1"]; !r.MailboxIDs["in"] || r.MailboxIDs["rm"] || countRemind(r.Keywords) != 0 || !r.ReceivedAt.Equal(t0) {
		t.Errorf("the older message is not back in place: %+v", r)
	}
	if _, ok := f.emails["m1"]; ok {
		t.Error("the newest message was not imported again")
	}
	var back *email
	for _, r := range got {
		if r.Old == "m1" {
			back = f.emails[r.New]
		}
	}
	if back == nil || !back.MailboxIDs["in"] || !back.ReceivedAt.Equal(t0) {
		t.Fatalf("the newest is not back on top: %+v", back)
	}
}

func TestFollow(t *testing.T) {
	ctx := context.Background()
	now := t0.Add(5 * time.Hour)
	due := remindPrefix + strconv.FormatInt(now.Add(time.Hour).Unix(), 10)
	f := &fakeStore{emails: map[string]*email{
		// Reminded, then Ruben answers: the reminder ends.
		"a1": {ID: "a1", ThreadID: "a", ReceivedAt: t0, MailboxIDs: map[string]bool{"rm": true}, Keywords: map[string]bool{due: true}},
		"a2": {ID: "a2", ThreadID: "a", ReceivedAt: now.Add(-time.Minute), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}},
		// On Keep, then an answer: it joins Keep; the user's own reply does not.
		"k1": {ID: "k1", ThreadID: "k", ReceivedAt: t0, MailboxIDs: map[string]bool{"in": true, "kp": true}, Keywords: map[string]bool{}},
		"k2": {ID: "k2", ThreadID: "k", ReceivedAt: t0.Add(time.Hour), MailboxIDs: map[string]bool{"se": true}, Keywords: map[string]bool{}},
		"k3": {ID: "k3", ThreadID: "k", ReceivedAt: now.Add(-time.Minute), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}},
		// Reminded and nothing new: it stays.
		"q1": {ID: "q1", ThreadID: "q", ReceivedAt: now.Add(-time.Hour), MailboxIDs: map[string]bool{"rm": true}, Keywords: map[string]bool{due: true}},
		// To reply, and the new message is older than the window: no change.
		"o1": {ID: "o1", ThreadID: "o", ReceivedAt: t0.Add(-72 * time.Hour), MailboxIDs: map[string]bool{"rp": true}, Keywords: map[string]bool{}},
		"o2": {ID: "o2", ThreadID: "o", ReceivedAt: now.Add(-followWindow - time.Minute), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}},
	}}
	m := f.serve(t)
	got, err := m.Follow(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []Followed{{Rule: "end-remind", IDs: []string{"a1"}}, {Rule: "follow-keep", IDs: []string{"k3"}}}
	if !slices.EqualFunc(got, want, func(a, b Followed) bool { return a.Rule == b.Rule && slices.Equal(a.IDs, b.IDs) }) {
		t.Fatalf("Follow: %+v, want %+v", got, want)
	}
	if a := f.emails["a1"]; !a.MailboxIDs["in"] || a.MailboxIDs["rm"] || countRemind(a.Keywords) != 0 {
		t.Errorf("the reminder did not end: %+v", a)
	}
	if !f.emails["k3"].MailboxIDs["kp"] || f.emails["k2"].MailboxIDs["kp"] {
		t.Error("Keep did not follow the new message, or took the user's reply")
	}
	if !f.emails["q1"].MailboxIDs["rm"] || f.emails["o2"].MailboxIDs["rp"] {
		t.Error("a conversation without a new message changed")
	}
	if again, err := m.Follow(ctx, now); err != nil || len(again) != 0 {
		t.Fatalf("a second run changes nothing: %+v %v", again, err)
	}
}

// A conversation of more messages than the server takes in one get call still lists, and
// triage still reaches all of it.
func TestBigConversation(t *testing.T) {
	ctx := context.Background()
	f := &fakeStore{emails: map[string]*email{}}
	n := maxObjectsInGet + 100
	for i := range n {
		id := "b" + strconv.Itoa(i)
		f.emails[id] = &email{ID: id, ThreadID: "big", ReceivedAt: t0.Add(time.Duration(i) * time.Minute),
			From: addr("list@example.nl"), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{"$seen": i < n-1}}
	}
	m := f.serve(t)
	got, err := m.List(ctx, Inbox, Page{Limit: 50})
	if err != nil || len(got) != 1 || got[0].Count != n || !got[0].Unread {
		t.Fatalf("List: %v %+v", err, got)
	}
	if err := m.Keep(ctx, "b0", true); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if !f.emails["b"+strconv.Itoa(i)].MailboxIDs["kp"] {
			t.Fatalf("Keep did not reach b%d", i)
		}
	}
	for i := range n {
		f.emails["b"+strconv.Itoa(i)].Keywords = map[string]bool{}
	}
	if err := m.Seen(ctx, "b0", true); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if !f.emails["b"+strconv.Itoa(i)].Keywords["$seen"] {
			t.Fatalf("Seen did not reach b%d", i)
		}
	}
}

// Follow pages through more conversations than one batch.
func TestFollowManyConversations(t *testing.T) {
	ctx := context.Background()
	now := t0.Add(5 * time.Hour)
	f := &fakeStore{emails: map[string]*email{}}
	n := batch + 10
	for i := range n {
		k := strconv.Itoa(i)
		f.emails["k"+k] = &email{ID: "k" + k, ThreadID: "t" + k, ReceivedAt: t0, MailboxIDs: map[string]bool{"in": true, "kp": true}, Keywords: map[string]bool{}}
		f.emails["n"+k] = &email{ID: "n" + k, ThreadID: "t" + k, ReceivedAt: now.Add(-time.Duration(i) * time.Second),
			MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}}
	}
	m := f.serve(t)
	got, err := m.Follow(ctx, now)
	if err != nil || len(got) != n {
		t.Fatalf("Follow: %v, %d changes, want %d", err, len(got), n)
	}
	for i := range n {
		if !f.emails["n"+strconv.Itoa(i)].MailboxIDs["kp"] {
			t.Fatalf("n%d did not join Keep", i)
		}
	}
}

func TestEveryone(t *testing.T) {
	o := email{From: addr("ruben@example.nl"), To: []jmap.Address{{Email: "Noor@example.nl"}, {Email: "marloes@example.nl"}},
		Cc: []jmap.Address{{Email: "ruben@example.nl"}, {Email: "ines@example.nl"}}}
	to, cc := everyone(o, []identity{{Email: "noor@example.nl"}})
	if len(to) != 2 || to[0].Email != "ruben@example.nl" || to[1].Email != "marloes@example.nl" || len(cc) != 1 || cc[0].Email != "ines@example.nl" {
		t.Fatalf("to %v cc %v", to, cc)
	}
	o.ReplyTo = addr("list@example.nl")
	if to, _ := everyone(o, nil); to[0].Email != "list@example.nl" {
		t.Fatalf("Reply-To wins over From: %v", to)
	}
}

// A row shows a file when its message has one; a conversation row when any message in it has one,
// the user's own replies included.
func TestHasAttachment(t *testing.T) {
	if !slices.Contains(summaryProps, "hasAttachment") || !slices.Contains(threadProps, "hasAttachment") {
		t.Fatal("the lists do not ask JMAP for hasAttachment")
	}
	ctx := context.Background()
	f := workshop()
	f.emails["s1"].HasAttachment = true // the user's own reply in Ruben's conversation
	m := f.serve(t)
	got, err := m.List(ctx, Inbox, Page{Limit: 10})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if !got[0].HasAttachment || got[1].HasAttachment {
		t.Errorf("by conversation: workshop %v (want true), Ines %v (want false)", got[0].HasAttachment, got[1].HasAttachment)
	}
	byMsg, err := m.ListMessages(ctx, Inbox, Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range byMsg {
		if s.HasAttachment {
			t.Errorf("by message: %s has a file, only the reply in Sent does", s.ID)
		}
	}
}
