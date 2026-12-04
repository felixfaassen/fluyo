//go:build contract

package mail_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/mail"
)

var imaps = env("FLUYO_IMAPS", "127.0.0.1:31993")

// TestReadingContract: three updates come back as text, newest first; marking them read in one
// batch shows as \Seen to an IMAP client, undo makes them unseen again, and a hidden sender leaves
// the reading view until shown again.
func TestReadingContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, b := newUser(t, hc, admin, "readct-"+tag+"-a"), newUser(t, hc, admin, "readct-"+tag+"-b")
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if err := b.m.Decide(ctx, a.addr, mail.DecideUpdates); err != nil {
		t.Fatal(err)
	}
	subjects := []string{"first " + tag, "second " + tag, "third " + tag}
	for _, s := range subjects {
		send(t, a, b, s)
		waitIn(t, b, mail.Updates, s)
		time.Sleep(1100 * time.Millisecond) // receivedAt has whole seconds: one apart keeps the order certain
	}

	items, err := b.m.ReadUpdates(ctx, mail.Page{Limit: 10})
	if err != nil || len(items) != 3 {
		t.Fatalf("ReadUpdates: %d items, %v", len(items), err)
	}
	var ids []string
	for i, r := range items {
		want := subjects[2-i]
		if r.Subject != want || strings.TrimSpace(r.Text) != "body of "+want || !r.Unread {
			t.Errorf("item %d: %q %q unread %v; want %q as text, unread", i, r.Subject, r.Text, r.Unread, want)
		}
		ids = append(ids, r.ID)
	}
	if page, err := b.m.ReadUpdates(ctx, mail.Page{Offset: 2, Limit: 10}); err != nil || len(page) != 1 || page[0].ID != ids[2] {
		t.Fatalf("second page: %v %v", page, err)
	}

	before, err := b.m.MarkRead(ctx, ids)
	if err != nil || len(before) != 3 {
		t.Fatalf("MarkRead: %d undo entries, %v", len(before), err)
	}
	if n := imapCount(t, b, "SEEN SUBJECT "+tag); n != 3 {
		t.Fatalf("IMAP sees %d of 3 seen after MarkRead", n)
	}
	if err := b.m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if n := imapCount(t, b, "UNSEEN SUBJECT "+tag); n != 3 {
		t.Fatalf("IMAP sees %d of 3 unseen after undo", n)
	}

	if err := b.m.Hide(ctx, a.addr, true); err != nil {
		t.Fatal(err)
	}
	if items, err := b.m.ReadUpdates(ctx, mail.Page{Limit: 10}); err != nil || len(items) != 0 {
		t.Fatalf("hidden sender still read: %d, %v", len(items), err)
	}
	mustIn(t, b, mail.Updates, ids[0], true)
	if err := b.m.Hide(ctx, a.addr, false); err != nil {
		t.Fatal(err)
	}
	if items, err := b.m.ReadUpdates(ctx, mail.Page{Limit: 10}); err != nil || len(items) != 3 {
		t.Fatalf("shown again: %d, %v", len(items), err)
	}
}

// imapCount logs in over IMAP, selects Updates and counts the messages a SEARCH finds; just enough IMAP for the contract.
func imapCount(t *testing.T, u user, search string) int {
	t.Helper()
	// shortcut: the test instance has a self-signed certificate; verify it once instances get real TLS.
	conn, err := tls.Dial("tcp", imaps, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // test instance only
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	r := bufio.NewReader(conn)
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	n := 0
	for i, c := range []string{fmt.Sprintf("LOGIN %q %q", u.name, u.password), "SELECT Updates", "SEARCH " + search, "LOGOUT"} {
		tag := fmt.Sprintf("a%d", i)
		if _, err := fmt.Fprintf(conn, "%s %s\r\n", tag, c); err != nil {
			t.Fatal(err)
		}
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				t.Fatalf("IMAP %s: %v", c, err)
			}
			l = strings.TrimRight(l, "\r\n")
			if f := strings.Fields(l); len(f) > 1 && f[0] == "*" && f[1] == "SEARCH" {
				n = len(f) - 2
			}
			if strings.HasPrefix(l, tag+" ") {
				if !strings.HasPrefix(l, tag+" OK") {
					t.Fatalf("IMAP %s: %s", c, l)
				}
				break
			}
		}
	}
	return n
}
