package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/server"
)

// bookCal is bob's calendar: Book keeps the events and follows the page's rules.
type bookCal struct {
	server.Calendar
	mu     *sync.Mutex
	events *[]calendar.Period
}

func (c bookCal) Busy(context.Context, time.Time, time.Time) ([]calendar.Period, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]calendar.Period{}, *c.events...), nil
}

func (c bookCal) Book(ctx context.Context, b calendar.Booking, r calendar.BookRequest, booked []time.Time, now time.Time) (calendar.Event, error) {
	if err := r.Check(b); err != nil {
		return calendar.Event{}, err
	}
	busy, _ := c.Busy(ctx, time.Time{}, time.Time{})
	length := time.Duration(r.Minutes) * time.Minute
	if err := b.Free(r.Start, length, busy, booked, now); err != nil {
		return calendar.Event{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	*c.events = append(*c.events, calendar.Period{Start: r.Start, End: r.Start.Add(length)})
	return calendar.Event{ID: "ev1", Title: b.Title + ": " + r.Name, Start: r.Start, End: r.Start.Add(length)}, nil
}

// An agent lists the times bob's booking page offers and books the one a person picked; the same
// time again is refused with an instruction to offer another.
func TestBookingTools(t *testing.T) {
	dir := t.TempDir()
	log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	grants, _ := audit.OpenGrants(filepath.Join(dir, "grants.json"))
	set, _ := audit.OpenSettings(filepath.Join(dir, "settings.json"))
	page := calendar.DefaultBooking()
	page.On, page.Title = true, "Intro call with Bob"
	if err := set.Put("bob@x.test", audit.Setting{MCP: true, Booking: &page, BookingLink: "link", BookingName: "Bob"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	bookings, err := server.OpenBookings(filepath.Join(dir, "bookings.json"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	var events []calendar.Period
	cal := bookCal{mu: &sync.Mutex{}, events: &events}
	c := server.Config{
		Open:     func(string) server.Mailer { return &fake{} },
		Calendar: func(string) server.Calendar { return cal },
		Who: func(context.Context, string) (server.Identity, error) {
			return server.Identity{User: "bob@x.test", ClientID: "cli-client"}, nil
		},
		Log: log, Grants: grants, Settings: set, Bookings: bookings,
	}
	mux, api := server.New(c)
	h, err := Handler(Config{API: api, Handler: mux, Who: c.Who, Enabled: c.MCPEnabled, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/mcp", h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s := session(t, env{url: srv.URL + "/mcp"}, "tok")
	ctx := context.Background()

	r, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "list_booking_slots", Arguments: map[string]any{"minutes": 30}})
	if err != nil || r.IsError {
		t.Fatalf("list_booking_slots: %v %s", err, text(r))
	}
	var offers calendar.Offers
	if err := json.Unmarshal([]byte(text(r)), &offers); err != nil || len(offers.Slots) == 0 || offers.Title != "Intro call with Bob" {
		t.Fatalf("offers: %v %s", err, text(r))
	}
	pick := offers.Slots[2].Start.Format(time.RFC3339)
	args := map[string]any{"start": pick, "minutes": 30, "name": "Yara Haddad", "email": "yara@example.com"}
	r, err = s.CallTool(ctx, &sdk.CallToolParams{Name: "book_slot", Arguments: args})
	if err != nil || r.IsError || !strings.Contains(text(r), `"event":"ev1"`) {
		t.Fatalf("book_slot: %v %s", err, text(r))
	}
	r, err = s.CallTool(ctx, &sdk.CallToolParams{Name: "book_slot", Arguments: args})
	if err != nil || !r.IsError || !strings.Contains(text(r), "no longer free") || !strings.Contains(text(r), "list_booking_slots") {
		t.Fatalf("the same time again: %v %s", err, text(r))
	}
	all, _ := log.Entries(func(e audit.Entry) bool { return e.Operation == "create-booking" })
	if len(all) != 2 || all[1].Status != 201 || all[1].Client != "mcp" || all[0].Status != 409 {
		t.Fatalf("audit: %+v", all)
	}
	r, err = s.CallTool(ctx, &sdk.CallToolParams{Name: "list_bookings"})
	if err != nil || r.IsError || !strings.Contains(text(r), "Yara Haddad") {
		t.Fatalf("list_bookings: %v %s", err, text(r))
	}
}
