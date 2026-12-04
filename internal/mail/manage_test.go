package mail

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func boxesOf(e *email) []string { return slices.Sorted(maps.Keys(e.MailboxIDs)) }

func TestArchiveAndUndo(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	m := f.serve(t)
	out, before, err := m.Manage(ctx, Archive, []string{"m1"}, "")
	if err != nil || len(out) != 1 || out[0].Error != "" {
		t.Fatalf("archive: %v %+v", err, out)
	}
	for _, id := range []string{"r1", "m1"} {
		if got := boxesOf(f.emails[id]); !slices.Equal(got, []string{"box-a"}) {
			t.Errorf("%s in %v, want the new Archive alone", id, got)
		}
	}
	if !slices.Equal(boxesOf(f.emails["s1"]), []string{"se"}) || !f.emails["dr"].MailboxIDs["dr"] {
		t.Error("the user's reply stays in Sent and the draft in Drafts")
	}
	if len(before) != 2 {
		t.Fatalf("before %+v, want r1 and m1", before)
	}
	if got, _ := m.List(ctx, ArchiveBox, Page{Limit: 10}); len(got) != 1 || got[0].Count != 3 {
		t.Errorf("the Archive by conversation: %+v", got)
	}
	if err := m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if !f.emails["r1"].MailboxIDs["in"] || !f.emails["m1"].MailboxIDs["in"] || f.emails["m1"].Keywords["$seen"] || !f.emails["r1"].Keywords["$seen"] {
		t.Errorf("undo: r1 %+v m1 %+v", f.emails["r1"], f.emails["m1"])
	}
	if err := m.Undo(ctx, []Before{{ID: "r1", MailboxIDs: []string{"nope"}}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("undo into an unknown mailbox: %v", err)
	}
}

func TestDeleteRestoreKeepsPiles(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.emails["r1"].MailboxIDs["kp"] = true
	f.emails["r1"].Keywords[blocked] = true
	m := f.serve(t)
	if _, _, err := m.Manage(ctx, Delete, []string{"r1"}, ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(boxesOf(f.emails["r1"]), []string{"tr"}) || !f.emails["r1"].Keywords["$fluyo-keep"] {
		t.Fatalf("delete: %+v", f.emails["r1"])
	}
	trash, err := m.List(ctx, TrashBox, Page{Limit: 10})
	if err != nil || len(trash) != 1 || trash[0].Count != 2 {
		t.Fatalf("the trash counts the conversation's messages there: %v %+v", err, trash)
	}
	if th, _ := m.Thread(ctx, "w", true); len(th) != 2 {
		t.Errorf("the conversation in the trash: %d messages, want 2", len(th))
	}
	out, _, err := m.Manage(ctx, Restore, []string{"m1"}, "")
	if err != nil || out[0].Error != "" {
		t.Fatalf("restore: %v %+v", err, out)
	}
	r1 := f.emails["r1"]
	if !slices.Equal(boxesOf(r1), []string{"in", "kp"}) || r1.Keywords["$fluyo-keep"] || r1.Keywords[blocked] {
		t.Errorf("restored r1: %+v, want the Inbox and Keep again", r1)
	}
	if out, _, err := m.Manage(ctx, Restore, []string{"m1"}, ""); err != nil || out[0].Error == "" {
		t.Errorf("restoring a message in the Inbox: %v %+v, want an error on its outcome", err, out)
	}
}

// Undo puts the pile marks back, so a Restore after it still finds the piles: archive a Keep
// conversation, delete it from the Archive, undo, restore.
func TestUndoKeepsPileMarks(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.emails["r1"].MailboxIDs["kp"] = true
	m := f.serve(t)
	if _, _, err := m.Manage(ctx, Archive, []string{"r1"}, ""); err != nil {
		t.Fatal(err)
	}
	_, before, err := m.Manage(ctx, Delete, []string{"r1"}, "")
	if err != nil || !slices.ContainsFunc(before, func(b Before) bool { return b.ID == "r1" && slices.Contains(b.Marks, "$fluyo-keep") }) {
		t.Fatalf("delete from the Archive: %v %+v", err, before)
	}
	if err := m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if !f.emails["r1"].Keywords["$fluyo-keep"] {
		t.Fatalf("undo dropped the Keep mark: %+v", f.emails["r1"])
	}
	if out, _, err := m.Manage(ctx, Restore, []string{"r1"}, ""); err != nil || out[0].Error != "" {
		t.Fatalf("restore: %v %+v", err, out)
	}
	if !f.emails["r1"].MailboxIDs["kp"] {
		t.Errorf("restored r1 %+v, want Keep again", f.emails["r1"])
	}
	if err := m.Undo(ctx, []Before{{ID: "r1", MailboxIDs: []string{"in"}, Marks: []string{"$seen"}}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("undo with a keyword that is no pile mark: %v", err)
	}
}

// A server failure stays on its id: what changed before it keeps its undo list, the rest is not tried.
func TestManageServerFailure(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.failUpdate = "i1"
	m := f.serve(t)
	out, before, err := m.Manage(ctx, Archive, []string{"m1", "i1", "r1"}, "")
	if err != nil || len(out) != 3 || out[0].Error != "" || out[1].Error == "" || out[2].Error != "not tried" {
		t.Fatalf("archive with a failing server: %v %+v", err, out)
	}
	if len(before) != 3 {
		t.Errorf("before %+v, want the conversation of m1 and i1, which the server may have half changed", before)
	}

	// One message of a conversation fails: the others of that call may have moved, so they stay undoable.
	f = workshop()
	f.failUpdate = "r1"
	m = f.serve(t)
	out, before, err = m.Manage(ctx, Archive, []string{"m1"}, "")
	if err != nil || out[0].Error == "" || !slices.ContainsFunc(before, func(b Before) bool { return b.ID == "m1" }) {
		t.Fatalf("a half-changed conversation: %v %+v %+v", err, out, before)
	}
	if !f.emails["m1"].MailboxIDs["box-a"] {
		t.Fatalf("m1 %+v, want it archived", f.emails["m1"])
	}
	f.failUpdate = "" // the server is back
	if err := m.Undo(ctx, before); err != nil || !f.emails["m1"].MailboxIDs["in"] {
		t.Errorf("undo of the half-changed conversation: %v, m1 %+v", err, f.emails["m1"])
	}
}

func TestStreamOf(t *testing.T) {
	m := &Mail{}
	st := senders{Updates: []string{"@example.nl"}, Receipts: []string{"shop@example.nl"}}
	for from, want := range map[string]string{"news@example.nl": "Updates", "Shop@example.nl": "Receipts", "a@other.nl": roleInbox} {
		if got := m.streamOf(email{From: addr(from)}, st); got != want {
			t.Errorf("%s: %s, want %s", from, got, want)
		}
	}
}

func TestSelectionAndMove(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.extraBoxes = []map[string]any{{"id": "fo", "name": "Havenkwartier"}}
	m := f.serve(t)
	out, before, err := m.Manage(ctx, Move, []string{"m1", "gone", "i1"}, "fo")
	if err != nil || len(out) != 3 || out[0].Error != "" || out[1].Error != "not found" || out[2].Error != "" {
		t.Fatalf("move a selection: %v %+v", err, out)
	}
	if len(before) != 3 || !f.emails["i1"].MailboxIDs["fo"] || f.emails["i1"].MailboxIDs["in"] {
		t.Fatalf("before %d, i1 %+v", len(before), f.emails["i1"])
	}
	for _, box := range []string{"se", "kp"} {
		if _, _, err := m.Manage(ctx, Move, []string{"m1"}, box); !errors.Is(err, ErrInvalid) {
			t.Errorf("moving into %s: %v", box, err)
		}
	}
	if got, err := m.ListFolder(ctx, "fo", Page{Limit: 10}); err != nil || len(got) != 2 {
		t.Errorf("the folder lists both conversations: %v %+v", err, got)
	}
	if _, err := m.ListFolder(ctx, "nope", Page{Limit: 10}); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown folder: %v", err)
	}
	folders, err := m.Folders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range folders {
		names = append(names, x.Name)
	}
	if !slices.Equal(names, []string{"Havenkwartier", "Inbox", "Trash"}) {
		t.Errorf("folders %v: streams, Drafts and Sent are left out", names)
	}
}

func TestSpamAndUnread(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	m := f.serve(t)
	if _, before, err := m.Manage(ctx, Unread, []string{"r1"}, ""); err != nil || len(before) != 1 || f.emails["r1"].Keywords["$seen"] || !f.emails["s1"].Keywords["$seen"] {
		t.Fatalf("unread: %v %+v; the user's reply stays read", err, before)
	}
	if _, _, err := m.Manage(ctx, Spam, []string{"i1"}, ""); err != nil || !slices.Equal(boxesOf(f.emails["i1"]), []string{"box-a"}) {
		t.Fatalf("spam: %v %+v", err, f.emails["i1"])
	}
	if f.extraBoxes[0]["role"] != "junk" || f.extraBoxes[0]["name"] != "Junk" {
		t.Errorf("spam creates Junk: %+v", f.extraBoxes)
	}
}

func TestDeleteMessageAndUnreadFrom(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.emails["m1"].Keywords["$seen"] = true
	m := f.serve(t)
	before, err := m.UnreadFrom(ctx, "r1")
	if err != nil || len(before) != 2 || f.emails["r1"].Keywords["$seen"] || f.emails["m1"].Keywords["$seen"] || !f.emails["s1"].Keywords["$seen"] {
		t.Fatalf("unread from r1: %v %+v", err, before)
	}
	before, err = m.DeleteMessage(ctx, "s1")
	if err != nil || len(before) != 1 || !slices.Equal(before[0].MailboxIDs, []string{"se"}) || !slices.Equal(boxesOf(f.emails["s1"]), []string{"tr"}) {
		t.Fatalf("delete the user's own reply: %v %+v", err, before)
	}
	if !f.emails["r1"].MailboxIDs["in"] {
		t.Error("deleting one message leaves the others")
	}
	if _, err := m.DeleteMessage(ctx, "gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete a missing message: %v", err)
	}
}

func TestForward(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	var o email
	_ = json.Unmarshal([]byte(`{"id":"m1","threadId":"w","subject":"Room","from":[{"name":"Marloes","email":"marloes@example.nl"}],
		"to":[{"email":"noor@example.nl"}],"mailboxIds":{"in":true},"keywords":{},"textBody":[{"partId":"1"}],
		"bodyValues":{"1":{"value":"The room is booked."}},"attachments":[{"blobId":"b1","name":"plan.pdf","type":"application/pdf","size":10}]}`), &o)
	o.ReceivedAt = t0
	f.emails["m1"] = &o
	m := f.serve(t)
	if _, err := m.Forward(ctx, "m1", Draft{To: addr("ines@example.nl"), Text: "FYI"}); err != nil {
		t.Fatal(err)
	}
	e := f.sent[0]
	text := e["bodyValues"].(map[string]any)["t"].(map[string]any)["value"].(string)
	if e["subject"] != "Fwd: Room" || !strings.HasPrefix(text, "FYI\n\n---------- Forwarded message ----------\nFrom: Marloes <marloes@example.nl>") || !strings.HasSuffix(text, "The room is booked.") {
		t.Errorf("subject %v text %q", e["subject"], text)
	}
	if a := e["attachments"].([]any); len(a) != 1 || a[0].(map[string]any)["blobId"] != "b1" {
		t.Errorf("attachments %+v", e["attachments"])
	}
	if _, err := m.Forward(ctx, "m1", Draft{Text: "no one"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("forward without To: %v", err)
	}
}

func TestEmptyTrash(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.emails["r1"].MailboxIDs = map[string]bool{"tr": true}
	f.emails["m1"].MailboxIDs = map[string]bool{"tr": true, "in": true}
	m := f.serve(t)
	n, err := m.EmptyTrash(ctx)
	if err != nil || n != 1 || f.emails["r1"] != nil || !slices.Equal(boxesOf(f.emails["m1"]), []string{"in"}) {
		t.Fatalf("empty: %v %d %+v", err, n, f.emails["m1"])
	}
	f.emails["i1"].MailboxIDs = map[string]bool{"tr": true}
	f.failDestroy = true
	if _, err := m.EmptyTrash(ctx); err == nil {
		t.Error("a refused destroy is an error")
	}
}

// An action on a conversation of more messages than the server takes in one set call.
func TestArchiveBigConversation(t *testing.T) {
	ctx := context.Background()
	f := &fakeStore{emails: map[string]*email{}}
	n := maxObjectsInGet + 100
	for i := range n {
		id := "b" + strconv.Itoa(i)
		f.emails[id] = &email{ID: id, ThreadID: "big", ReceivedAt: t0.Add(time.Duration(i) * time.Minute),
			From: addr("list@example.nl"), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}}
	}
	m := f.serve(t)
	_, before, err := m.Manage(ctx, Archive, []string{"b0"}, "")
	if err != nil || len(before) != n {
		t.Fatalf("archive: %v %d", err, len(before))
	}
	if err := m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if !f.emails["b"+strconv.Itoa(i)].MailboxIDs["in"] {
			t.Fatalf("undo did not reach b%d", i)
		}
	}
}

// A pile action and its undo on a conversation of more messages than the server takes in one call.
func TestPileBigConversation(t *testing.T) {
	ctx := context.Background()
	f := &fakeStore{emails: map[string]*email{}}
	n := maxObjectsInGet + 100
	for i := range n {
		id := "b" + strconv.Itoa(i)
		f.emails[id] = &email{ID: id, ThreadID: "big", ReceivedAt: t0.Add(time.Duration(i) * time.Minute),
			From: addr("list@example.nl"), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}}
	}
	m := f.serve(t)
	res, before, err := m.Pile(ctx, ToReply, true, time.Time{}, []string{"b0"})
	if err != nil || res[0].Error != "" || len(before) != n {
		t.Fatalf("to reply: %v %+v %d", err, res, len(before))
	}
	if !f.emails["b"+strconv.Itoa(n-1)].MailboxIDs["rp"] {
		t.Fatal("the last message is not on To reply")
	}
	if err := m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if e := f.emails["b"+strconv.Itoa(i)]; e.MailboxIDs["rp"] || !e.MailboxIDs["in"] {
			t.Fatalf("undo did not reach b%d: %v", i, e.MailboxIDs)
		}
	}
}

// Each pile action on a selection puts every conversation on the pile or takes it off, reports per
// id, and its undo list puts the messages back as they were.
func TestPileSelectionAndUndo(t *testing.T) {
	ctx := context.Background()
	at := t0.Add(48 * time.Hour)
	for _, c := range []struct {
		pile Stream
		on   bool
		prep func(f *fakeStore)
		is   func(e *email) bool // the conversation's received messages after the action
	}{
		{ToReply, true, nil, func(e *email) bool { return e.MailboxIDs["rp"] && e.MailboxIDs["in"] }},
		{Keep, true, nil, func(e *email) bool { return e.MailboxIDs["kp"] && e.MailboxIDs["in"] }},
		{Remind, true, nil, func(e *email) bool { return e.MailboxIDs["rm"] && !e.MailboxIDs["in"] && countRemind(e.Keywords) == 1 }},
		{ToReply, false, func(f *fakeStore) { onBox(f, "rp") }, func(e *email) bool { return !e.MailboxIDs["rp"] }},
		{Keep, false, func(f *fakeStore) { onBox(f, "kp") }, func(e *email) bool { return !e.MailboxIDs["kp"] }},
		{Remind, false, func(f *fakeStore) { reminded(f, at) }, func(e *email) bool { return e.MailboxIDs["in"] && !e.MailboxIDs["rm"] && countRemind(e.Keywords) == 0 }},
	} {
		name := string(c.pile) + map[bool]string{true: " on", false: " off"}[c.on]
		f := workshop()
		if c.prep != nil {
			c.prep(f)
		}
		was := map[string]email{}
		for id, e := range f.emails {
			was[id] = email{MailboxIDs: maps.Clone(e.MailboxIDs), Keywords: maps.Clone(e.Keywords)}
		}
		m := f.serve(t)
		out, before, err := m.Pile(ctx, c.pile, c.on, at, []string{"m1", "i1", "gone"})
		if err != nil || len(out) != 3 || out[0].Error != "" || out[1].Error != "" || out[2].Error != "not found" {
			t.Fatalf("%s: %v %+v", name, err, out)
		}
		for _, id := range []string{"r1", "m1", "i1"} {
			if !c.is(f.emails[id]) {
				t.Errorf("%s: %s is %+v", name, id, f.emails[id])
			}
		}
		if !slices.Equal(boxesOf(f.emails["s1"]), []string{"se"}) {
			t.Errorf("%s: the user's reply left Sent", name)
		}
		if err := m.Undo(ctx, before); err != nil {
			t.Fatalf("%s: undo: %v", name, err)
		}
		for id, w := range was {
			if e := f.emails[id]; !maps.Equal(e.MailboxIDs, w.MailboxIDs) || !maps.Equal(e.Keywords, w.Keywords) {
				t.Errorf("%s: undo left %s as %+v, want %+v", name, id, e, w)
			}
		}
	}
}

// Two ids of one conversation record its messages twice, the second time already in Remind me:
// undo keeps the first record, so the conversation comes back to the Inbox without a reminder.
func TestPileUndoFirstRecordWins(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	m := f.serve(t)
	out, before, err := m.Pile(ctx, Remind, true, t0.Add(48*time.Hour), []string{"m1", "r1"})
	if err != nil || out[0].Error != "" || out[1].Error != "" {
		t.Fatalf("remind: %v %+v", err, out)
	}
	if err := m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "m1"} {
		if e := f.emails[id]; !e.MailboxIDs["in"] || e.MailboxIDs["rm"] || countRemind(e.Keywords) != 0 {
			t.Errorf("undo left %s as %+v", id, e)
		}
	}
}

// Taking a conversation off a pile it is not on fails that id alone; a reminder needs a time.
func TestPileErrors(t *testing.T) {
	ctx := context.Background()
	m := workshop().serve(t)
	out, _, err := m.Pile(ctx, Remind, false, time.Time{}, []string{"m1"})
	if err != nil || out[0].Error != "the conversation is not in Remind me" {
		t.Errorf("off Remind me while not on it: %v %+v", err, out)
	}
	if _, _, err := m.Pile(ctx, Remind, true, time.Time{}, []string{"m1"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a reminder without a time: %v", err)
	}
	if _, _, err := m.Pile(ctx, Inbox, true, time.Time{}, []string{"m1"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("the Inbox is no pile: %v", err)
	}
}

func onBox(f *fakeStore, box string) {
	for _, id := range []string{"r1", "m1", "i1"} {
		f.emails[id].MailboxIDs[box] = true
	}
}

func reminded(f *fakeStore, at time.Time) {
	for _, id := range []string{"r1", "m1", "i1"} {
		e := f.emails[id]
		e.MailboxIDs = map[string]bool{"rm": true}
		e.Keywords[remindPrefix+strconv.FormatInt(at.Add(time.Hour).Unix(), 10)] = true
	}
}
