//go:build contract

package calendar_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// TestBookingContract books the way a booking page does while its host is away: the host's web
// session creates the narrowed booking key, and with that key alone the page reads the host's busy
// time, books a free time as the host and sends the guest the invitation. The time is gone after,
// a second booking of it is refused, and a CLI token may not create a key.
func TestBookingContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	host := newScopedUser(t, hc, admin, "bookct-"+tag+"-h", true, oidc.WebScopes)
	guest := newUser(t, hc, admin, "bookct-"+tag+"-g", true)
	cli := newUser(t, hc, admin, "bookct-"+tag+"-c", true)

	key, err := host.cal.BookingKey(ctx)
	if err != nil || key == "" {
		t.Fatalf("BookingKey: %v", err)
	}
	if _, err := cli.cal.BookingKey(ctx); !errors.Is(err, calendar.ErrForbidden) {
		t.Errorf("BookingKey with the CLI scope: %v, want ErrForbidden", err)
	}
	page := calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: key})
	t.Log("OK the web session creates the booking key; a CLI token may not")

	b := calendar.DefaultBooking()
	b.On, b.Title = true, "Intro call "+tag
	now := time.Now()
	from, until := now, now.AddDate(0, 0, 14)
	busy, err := page.Busy(ctx, from, until)
	if err != nil {
		t.Fatalf("Busy with the key: %v", err)
	}
	slots := b.Slots(busy, nil, 30*time.Minute, from, until, now)
	if len(slots) == 0 {
		t.Fatal("an empty calendar offers no times")
	}
	pick := slots[0]
	r := calendar.BookRequest{Start: pick.Start, Minutes: 30, Name: "Guest " + tag, Email: guest.addr}
	ev, err := page.Book(ctx, b, r, nil, now)
	if err != nil {
		t.Fatalf("Book with the key: %v", err)
	}
	title := b.Title + ": " + r.Name
	if ev.Title != title || !ev.Start.Equal(pick.Start) || !ev.End.Equal(pick.End) || ev.Organizer != host.addr || status(ev, guest.addr) != "needs-action" {
		t.Fatalf("Book returned %+v", ev)
	}
	got, err := host.cal.Event(ctx, ev.ID)
	if err != nil || got.Title != title {
		t.Fatalf("the booking in the host's calendar: %v %+v", err, got)
	}
	t.Log("OK booked with the key: the event is in the host's calendar, the guest needs to answer")

	day := pick.Start.Truncate(24 * time.Hour)
	copyOf(t, guest, title, day.Add(-24*time.Hour), day.Add(48*time.Hour))
	t.Log("OK the guest receives the invitation")

	busy, err = page.Busy(ctx, from, until)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range b.Slots(busy, nil, 30*time.Minute, from, until, now) {
		if s.Start.Before(pick.End.Add(time.Duration(b.After)*time.Minute)) && pick.Start.Before(s.End.Add(time.Duration(b.Before)*time.Minute)) {
			t.Fatalf("the booked time is still offered: %v", s)
		}
	}
	if _, err := page.Book(ctx, b, r, nil, now); !errors.Is(err, calendar.ErrTaken) {
		t.Fatalf("booking the same time again: %v, want ErrTaken", err)
	}
	t.Log("OK the booked time and its buffers are no longer offered, and booking it again is refused")
}
