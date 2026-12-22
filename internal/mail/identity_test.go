package mail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// groupFirst is Identity/get as Stalwart answers it for a member of group team@ whose own address
// sorts after the group's: one identity per address, in alphabetical order, the group's first.
var groupFirst = []any{
	map[string]any{"id": "g", "name": "Team", "email": "team@example.nl"},
	map[string]any{"id": "me", "name": "Noor", "email": "Noor@example.nl"},
}

// TestOwnIdentity: sending, a draft and the signature's identity use the identity of the account's
// own address, never the group's that Identity/get lists first; a reply to everyone keeps the group.
func TestOwnIdentity(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.identities = groupFirst
	f.emails["m1"].To = addr("team@example.nl")
	m := f.serve(t)

	if _, err := m.Send(ctx, Draft{To: addr("femke@example.nl"), Subject: "Travel", Text: "Hi"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.submitted, []string{"me"}) || fmt.Sprint(f.sent[0]["from"]) != "[map[email:Noor@example.nl name:Noor]]" {
		t.Errorf("sent with identity %v, from %v; want me, Noor@example.nl", f.submitted, f.sent[0]["from"])
	}
	if _, err := m.SaveDraft(ctx, Draft{To: addr("femke@example.nl"), Text: "Later"}); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(f.sent[1]["from"]); got != "[map[email:Noor@example.nl name:Noor]]" {
		t.Errorf("draft from %v, want Noor@example.nl", got)
	}
	if me, err := m.Me(ctx); err != nil || me != (jmap.Address{Name: "Noor", Email: "Noor@example.nl"}) {
		t.Errorf("Me = %+v, %v; want Noor@example.nl", me, err)
	}
	to, _, err := m.Everyone(ctx, "m1")
	if err != nil || !slices.Contains(to, jmap.Address{Email: "team@example.nl"}) {
		t.Errorf("Everyone = %+v, %v; want the group kept as a recipient", to, err)
	}
}

// TestNoOwnIdentity: with no identity for the account's own address, sending, a draft and Me fail
// with an error and nothing is sent from the group's address.
func TestNoOwnIdentity(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.identities = groupFirst[:1]
	m := f.serve(t)
	if _, err := m.Send(ctx, Draft{To: addr("femke@example.nl"), Text: "Hi"}); !errors.Is(err, jmap.ErrServer) {
		t.Errorf("Send: %v, want ErrServer", err)
	}
	if _, err := m.SaveDraft(ctx, Draft{Text: "Later"}); !errors.Is(err, jmap.ErrServer) {
		t.Errorf("SaveDraft: %v, want ErrServer", err)
	}
	if _, err := m.Me(ctx); !errors.Is(err, jmap.ErrServer) {
		t.Errorf("Me: %v, want ErrServer", err)
	}
	if len(f.sent) != 0 || len(f.submitted) != 0 {
		t.Errorf("sent %d, submitted %v; want nothing", len(f.sent), f.submitted)
	}
}
