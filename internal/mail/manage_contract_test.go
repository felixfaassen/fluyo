//go:build contract

package mail_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestManageContract: a three-message conversation (two received, the user's reply in Sent) is
// archived and restored onto Keep again, deleted and undone, moved to a folder made over JMAP,
// and a forward of its first message arrives.
func TestManageContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, b := newUser(t, hc, admin, "managect-"+tag+"-a"), newUser(t, hc, admin, "managect-"+tag+"-b")
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if err := b.m.Decide(ctx, a.addr, mail.DecideIn); err != nil {
		t.Fatal(err)
	}

	subject := "workshop " + tag
	send(t, a, b, subject)
	id1 := waitIn(t, b, mail.Inbox, subject)
	first, err := b.m.Read(ctx, id1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.m.Reply(ctx, id1, mail.Draft{Text: "The 14th works."}); err != nil {
		t.Fatal(err)
	}
	inA := waitIn(t, a, mail.NewSenders, "Re: "+subject)
	if _, err := a.m.Reply(ctx, inA, mail.Draft{Text: "Room booked."}); err != nil {
		t.Fatal(err)
	}
	var id3 string
	retry(t, "the third message joins the conversation", func() error {
		msgs, err := b.m.Thread(ctx, first.ThreadID, false)
		if err != nil {
			return err
		}
		if len(msgs) != 3 {
			return fmt.Errorf("%d messages", len(msgs))
		}
		id3 = msgs[2].ID
		return nil
	})
	if err := b.m.Keep(ctx, id3, true); err != nil {
		t.Fatal(err)
	}
	mustIn(t, b, mail.Keep, id3, true)
	ok := func(res []mail.Outcome, err error) {
		t.Helper()
		if err != nil || len(res) != 1 || res[0].Error != "" {
			t.Fatalf("Manage: %+v, %v", res, err)
		}
	}

	// Archive: out of the Inbox and Keep, into the Archive; the thread keeps its three messages.
	res, _, err := b.m.Manage(ctx, mail.Archive, []string{id3}, "")
	ok(res, err)
	mustIn(t, b, mail.Inbox, id3, false)
	mustIn(t, b, mail.Keep, id3, false)
	mustIn(t, b, mail.ArchiveBox, id3, true)
	if msgs, err := b.m.Thread(ctx, first.ThreadID, false); err != nil || len(msgs) != 3 {
		t.Fatalf("Thread after archive: %d messages, %v", len(msgs), err)
	}

	// Restore: back in the Inbox, the sender's stream, and on Keep again.
	res, _, err = b.m.Manage(ctx, mail.Restore, []string{id3}, "")
	ok(res, err)
	mustIn(t, b, mail.ArchiveBox, id3, false)
	mustIn(t, b, mail.Inbox, id3, true)
	mustIn(t, b, mail.Keep, id3, true)

	// Delete, then undo: in the trash, then back where it was.
	res, before, err := b.m.Manage(ctx, mail.Delete, []string{id3}, "")
	ok(res, err)
	mustIn(t, b, mail.Inbox, id3, false)
	mustIn(t, b, mail.TrashBox, id3, true)
	if err := b.m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	mustIn(t, b, mail.TrashBox, id3, false)
	mustIn(t, b, mail.Inbox, id3, true)
	mustIn(t, b, mail.Keep, id3, true)

	// A folder made over JMAP, as another mail client would: listed, and Move puts the conversation in it.
	name := "Havenkwartier " + tag
	r, err := b.jc.Call(ctx, jmap.Invocation{"Mailbox/set", map[string]any{
		"accountId": b.jc.AccountID(), "create": map[string]any{"f": map[string]any{"name": name}},
	}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	var made struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	if err := json.Unmarshal(r[0], &made); err != nil || made.Created["f"].ID == "" {
		t.Fatalf("Mailbox/set: %v %s", err, r[0])
	}
	folder := made.Created["f"].ID
	folders, err := b.m.Folders(ctx)
	if err != nil || !slices.ContainsFunc(folders, func(f mail.Folder) bool { return f.ID == folder && f.Name == name }) {
		t.Fatalf("Folders: %+v, %v", folders, err)
	}
	res, _, err = b.m.Manage(ctx, mail.Move, []string{id3}, folder)
	ok(res, err)
	mustIn(t, b, mail.Inbox, id3, false)
	in, err := b.m.ListFolder(ctx, folder, mail.Page{Limit: 10})
	if err != nil || !has(in, id3) {
		t.Fatalf("ListFolder: %+v, %v", in, err)
	}

	// Forward the first message: it arrives with the original quoted under its header.
	if _, err := b.m.Forward(ctx, id1, mail.Draft{To: []jmap.Address{{Email: a.addr}}, Text: "For you."}); err != nil {
		t.Fatal(err)
	}
	fwd := waitIn(t, a, mail.NewSenders, "Fwd: "+subject)
	m, err := a.m.Read(ctx, fwd)
	if err != nil || !strings.Contains(m.Text, "For you.") || !strings.Contains(m.Text, "Forwarded message") || !strings.Contains(m.Text, "body of "+subject) {
		t.Fatalf("forward text %q, %v", m.Text, err)
	}
}
