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
	if slices.Contains(f.calls, "Principal/query") {
		t.Errorf("sending and saving a draft asked the directory: %v; the own address needs no query", f.calls)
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

// withAliases is Identity/get for a member of team@ whose group has an alias the session does not
// show, beside the member's own alias.
var withAliases = []any{
	map[string]any{"id": "ga", "name": "Team", "email": "team.sales@example.nl"},
	map[string]any{"id": "g", "name": "Team", "email": "team@example.nl"},
	map[string]any{"id": "me", "name": "Noor", "email": "noor@example.nl"},
	map[string]any{"id": "ma", "name": "Noor", "email": "noor.b@example.nl"},
}

// TestOwnAddressesPositive: the directory says whose an address is, so a group's alias is no own
// address and a reply to everyone keeps it, while the user's own alias is left out. Without the
// directory the session decides, which keeps the group's address and counts its alias as own.
func TestOwnAddressesPositive(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name        string
		noDirectory bool
		want        []jmap.Address
	}{
		{"directory", false, []jmap.Address{{Email: "femke@example.nl"}, {Email: "team.sales@example.nl"}, {Email: "team@example.nl"}}},
		{"no directory", true, []jmap.Address{{Email: "femke@example.nl"}, {Email: "team@example.nl"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := workshop()
			f.identities, f.noDirectory = withAliases, tc.noDirectory
			f.emails["m1"].From = addr("femke@example.nl")
			f.emails["m1"].To = []jmap.Address{{Email: "team.sales@example.nl"}, {Email: "team@example.nl"}, {Email: "noor.b@example.nl"}, {Email: "noor@example.nl"}}
			f.emails["m1"].ReplyTo = nil
			m := f.serve(t)
			to, _, err := m.Everyone(ctx, "m1")
			if err != nil || !slices.Equal(to, tc.want) {
				t.Errorf("Everyone = %+v, %v; want %+v", to, err, tc.want)
			}
			if _, err := m.Send(ctx, Draft{To: addr("femke@example.nl"), Text: "Hi"}); err != nil || !slices.Equal(f.submitted, []string{"me"}) {
				t.Errorf("Send: %v, identity %v; want me", err, f.submitted)
			}
		})
	}
}
