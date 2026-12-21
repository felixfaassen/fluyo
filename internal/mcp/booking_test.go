package mcp

import (
	"context"
	"encoding/json"
	"net/http"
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

// An agent offers a few times for a mail; an outside agent books one through the public API, with the
// same rules as the page; the user's agent then reads which time was booked.
func TestOfferTimesTool(t *testing.T) {
	dir := t.TempDir()
	log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	grants, _ := audit.OpenGrants(filepath.Join(dir, "grants.json"))
	set, _ := audit.OpenSettings(filepath.Join(dir, "settings.json"))
	if err := set.Put("bob@x.test", audit.Setting{MCP: true, Name: "Bob Jansen"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	bookings, err := server.OpenBookings(filepath.Join(dir, "bookings.json"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	// The booking key, as turning the booking page on in the web app makes it.
	if _, err := bookings.Ensure("bob@x.test", func() (string, error) { return "booking-key", nil }); err != nil {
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

	starts := []string{"2026-12-08T09:00:00Z", "2026-12-08T13:00:00Z", "2026-12-09T09:30:00Z"}
	r, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "offer_times", Arguments: map[string]any{
		"minutes": 45, "starts": starts, "subject": "Freight study", "guest": map[string]any{"name": "Jasper Okafor", "email": "jasper@okafor.example"}}})
	if err != nil || r.IsError {
		t.Fatalf("offer_times: %v %s", err, text(r))
	}
	var o calendar.OfferMade
	if err := json.Unmarshal([]byte(text(r)), &o); err != nil || len(o.URLs) != 3 || !strings.Contains(o.Text, "A 45-minute call with Bob") ||
		!strings.Contains(o.Text, o.URLs[1]) {
		t.Fatalf("offer: %v %s", err, text(r))
	}

	// An outside agent, without a Fluyo sign-in, reads the times and books the second.
	res, err := http.Get(srv.URL + "/api/v1/offer/" + o.Link)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("get-offer: %v %v", err, res)
	}
	var page calendar.OfferPage
	_ = json.NewDecoder(res.Body).Decode(&page)
	_ = res.Body.Close()
	if len(page.Options) != 3 || !page.Options[1].Free || page.Guest.Name != "Jasper Okafor" {
		t.Fatalf("page: %+v", page)
	}
	book := `{"start":"2026-12-08T13:00:00Z","name":"Jasper Okafor","email":"jasper@okafor.example","agent":"Assistant of Okafor Studio"}`
	res, err = http.Post(srv.URL+"/api/v1/offer/"+o.Link, "application/json", strings.NewReader(book))
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("book-offer: %v %v", err, res)
	}
	_ = res.Body.Close()
	if len(events) != 1 || events[0].End.Sub(events[0].Start) != 45*time.Minute {
		t.Fatalf("calendar: %+v", events)
	}
	all, _ := log.Entries(func(e audit.Entry) bool { return e.Operation == "book-offer" })
	if len(all) != 1 || all[0].Status != 201 || all[0].Agent != "Assistant of Okafor Studio" || all[0].Actor != "bob@x.test" {
		t.Fatalf("audit: %+v", all)
	}
	// The other times are released.
	res, _ = http.Post(srv.URL+"/api/v1/offer/"+o.Link, "application/json", strings.NewReader(strings.Replace(book, "08T13:00", "09T09:30", 1)))
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("a released time: %d", res.StatusCode)
	}
	_ = res.Body.Close()

	r, err = s.CallTool(ctx, &sdk.CallToolParams{Name: "read_offer", Arguments: map[string]any{"link": o.Link}})
	if err != nil || r.IsError || !strings.Contains(text(r), `"booked":"2026-12-08T13:00:00Z"`) {
		t.Fatalf("read_offer: %v %s", err, text(r))
	}
}

// An admin's agent reads and changes the booking policy; for anyone else both tools fail, and every
// call is audited.
func TestBookingPolicyTools(t *testing.T) {
	for _, admin := range []bool{true, false} {
		dir := t.TempDir()
		log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = log.Close() })
		grants, _ := audit.OpenGrants(filepath.Join(dir, "grants.json"))
		set, _ := audit.OpenSettings(filepath.Join(dir, "settings.json"))
		if err := set.Put("bob@x.test", audit.Setting{MCP: true}); err != nil {
			t.Fatal(err)
		}
		c := server.Config{
			Open: func(string) server.Mailer { return &fake{} },
			Who: func(context.Context, string) (server.Identity, error) {
				return server.Identity{User: "bob@x.test", ClientID: "cli-client"}, nil
			},
			Log: log, Grants: grants, Settings: set,
		}
		if admin {
			c.Admins = []string{"bob@x.test"}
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

		r, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "booking_policy"})
		if err != nil || r.IsError != !admin {
			t.Fatalf("booking_policy, admin %v: %v %s", admin, err, text(r))
		}
		r, err = s.CallTool(ctx, &sdk.CallToolParams{Name: "set_booking_policy", Arguments: map[string]any{
			"allowed": true, "maxAheadDays": 14, "minNoticeMinutes": 240, "outsideAgents": false}})
		if err != nil || r.IsError != !admin {
			t.Fatalf("set_booking_policy, admin %v: %v %s", admin, err, text(r))
		}
		p := set.Get(audit.Org).BookingPolicy
		if admin && (p == nil || *p != calendar.Policy{Allowed: true, Ahead: 14, Notice: 240}) || !admin && p != nil {
			t.Fatalf("stored policy, admin %v: %+v", admin, p)
		}
		all, _ := log.Entries(func(e audit.Entry) bool { return e.Operation == "set-admin-booking" })
		want := http.StatusOK
		if !admin {
			want = http.StatusForbidden
		}
		if len(all) != 1 || all[0].Status != want || all[0].Client != "mcp" {
			t.Fatalf("audit, admin %v: %+v", admin, all)
		}
	}
}
