//go:build contract

package mail_test

import (
	"context"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestPileContract: three conversations go on To reply in one call, and the undo list takes them off again.
func TestPileContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, b := newUser(t, hc, admin, "pilect-"+tag+"-a"), newUser(t, hc, admin, "pilect-"+tag+"-b")
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if err := b.m.Decide(ctx, a.addr, mail.DecideIn); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range []string{"agenda ", "quote ", "lunch "} {
		send(t, a, b, s+tag)
		ids = append(ids, waitIn(t, b, mail.Inbox, s+tag))
	}

	res, before, err := b.m.Pile(ctx, mail.ToReply, true, time.Time{}, ids)
	if err != nil || len(res) != 3 || len(before) != 3 {
		t.Fatalf("Pile: %+v, %d before, %v", res, len(before), err)
	}
	for _, r := range res {
		if r.Error != "" {
			t.Fatalf("Pile %s: %s", r.ID, r.Error)
		}
	}
	for _, id := range ids {
		mustIn(t, b, mail.ToReply, id, true)
		mustIn(t, b, mail.Inbox, id, true)
	}

	if err := b.m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		mustIn(t, b, mail.ToReply, id, false)
		mustIn(t, b, mail.Inbox, id, true)
	}
}
