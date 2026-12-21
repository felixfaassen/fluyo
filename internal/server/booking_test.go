package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
)

// fakeHost is one person's calendar as the fake Stalwart holds it, shared by every token of theirs.
type fakeHost struct {
	mu      sync.Mutex
	events  []calendar.Event
	tokens  []string // the tokens Busy and Book were called with
	keys    int      // booking keys made
	keyErr  error
	busyErr error
	refuse  int           // Busy refuses the key this many times, then works
	unread  bool          // Book makes the event, then the read-back is refused
	delay   time.Duration // Book takes this long, so parallel requests overlap
}

// bookCal is the host's calendar as one token sees it; Book follows calendar.Book's rules.
type bookCal struct {
	Calendar
	h   *fakeHost
	tok string
}

func (c bookCal) Busy(_ context.Context, after, before time.Time) ([]calendar.Period, error) {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	c.h.tokens = append(c.h.tokens, c.tok)
	if c.h.refuse > 0 {
		c.h.refuse--
		return nil, jmap.ErrUnauthorized
	}
	if c.h.busyErr != nil {
		return nil, c.h.busyErr
	}
	out := []calendar.Period{}
	for _, e := range c.h.events {
		if e.Start.Before(before) && e.End.After(after) {
			out = append(out, calendar.Period{Start: e.Start, End: e.End})
		}
	}
	return out, nil
}

func (c bookCal) Book(ctx context.Context, b calendar.Booking, r calendar.BookRequest, booked []time.Time, now time.Time) (calendar.Event, error) {
	time.Sleep(c.h.delay)
	if err := r.Check(b); err != nil {
		return calendar.Event{}, err
	}
	length := time.Duration(r.Minutes) * time.Minute
	busy, err := c.Busy(ctx, r.Start.Add(-time.Hour), r.Start.Add(length+time.Hour))
	if err != nil {
		return calendar.Event{}, err
	}
	if err := b.Free(r.Start, length, busy, booked, now); err != nil {
		return calendar.Event{}, err
	}
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	if c.h.unread {
		c.h.refuse = 1 // the next call with the key, the retry withKey must not make, is refused too
	}
	e := calendar.Event{ID: fmt.Sprintf("ev%d", len(c.h.events)+1), Title: b.Title + ": " + r.Name, Start: r.Start, End: r.Start.Add(length),
		Attendees: []calendar.Attendee{{Email: r.Email, Status: "needs-action"}}}
	c.h.events = append(c.h.events, e)
	if c.h.unread {
		return e, fmt.Errorf("%w: %w", calendar.ErrUnread, jmap.ErrUnauthorized)
	}
	return e, nil
}

func (c bookCal) BookingKey(context.Context) (string, error) {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	if c.h.keyErr != nil {
		return "", c.h.keyErr
	}
	c.h.keys++
	return "booking-key", nil
}

var bookingNow = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC) // Tuesday

// webBooking is an API with booking pages, settings, bob's calendar and bob signed in to the web app.
func webBooking(t *testing.T) (Config, *fakeHost, *browser) {
	t.Helper()
	return webBookingWith(t, &fake{})
}

// webBookingWith is webBooking with f as the mail server.
func webBookingWith(t *testing.T, f *fake) (Config, *fakeHost, *browser) {
	t.Helper()
	c := config(t, f)
	dir := t.TempDir()
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(dir, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if c.Bookings, err = OpenBookings(filepath.Join(dir, "bookings.json"), func() time.Time { return bookingNow }); err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{}
	c.Calendar = func(tok string) Calendar { return bookCal{h: h, tok: tok} }
	s := newStalwart(t)
	c.Web = &Web{HTTP: s.Client(), Server: s.URL, PublicURL: "https://fluyo.test", ClientFile: filepath.Join(dir, "web-client.json"), Who: c.Who, Now: time.Now}
	mux, _ := New(c)
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	signIn(t, b, "good")
	return c, h, b
}

const pageOn = `{"on":true,"title":"Intro call with Noor","lengths":[30,60],"timeZone":"Europe/Amsterdam","bufferBefore":15,"bufferAfter":15,` +
	`"noticeMinutes":1440,"aheadDays":28,"maxPerDay":3,"hours":{"mon":[{"start":"09:00","end":"12:00"}],"tue":[],"wed":[],"thu":[],"fri":[],"sat":[],"sun":[]}}`

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v
}

func ops(t *testing.T, c Config, op string) []audit.Entry {
	t.Helper()
	es, err := c.Log.Entries(func(e audit.Entry) bool { return e.Operation == op })
	if err != nil {
		t.Fatal(err)
	}
	return es
}

// The first save that turns the page on comes from the web app and makes the key; a visitor without
// an account then books a slot, the event lands in the host's calendar with the guest invited, the
// slot is gone from the page, and the booking is in the audit log.
func TestBookingPage(t *testing.T) {
	c, h, b := webBooking(t)
	web := map[string]string{HeaderClient: "web"}

	got := decode[calendar.BookingPage](t, call(c, "GET", "/api/v1/settings/booking", "tok", "", nil).Body.Bytes())
	if got.On || got.Ready || got.Link != "" || !slices.Equal(got.Lengths, []int{30}) || len(got.Hours.Mon) != 2 {
		t.Fatalf("defaults: %+v", got)
	}
	if rec := call(c, "PUT", "/api/v1/settings/booking", "tok", pageOn, map[string]string{HeaderClient: "cli"}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "in the web app first") {
		t.Fatalf("turning it on from the CLI before the key: %d %s", rec.Code, rec.Body)
	}
	rec := b.do("PUT", "/api/v1/settings/booking", web, pageOn)
	if rec.Code != http.StatusOK {
		t.Fatalf("web save: %d %s", rec.Code, rec.Body)
	}
	got = decode[calendar.BookingPage](t, rec.Body.Bytes())
	link := regexp.MustCompile(`^https://fluyo\.test/book/([a-z2-7]{26})$`).FindStringSubmatch(got.Link)
	if !got.Ready || link == nil || got.Name != "Noor Bakker" {
		t.Fatalf("after the web save: %+v", got)
	}
	// A later save from the CLI keeps the key and the link.
	if rec := call(c, "PUT", "/api/v1/settings/booking", "tok", strings.Replace(pageOn, "Intro call", "First call", 1), map[string]string{HeaderClient: "cli"}); rec.Code != 200 ||
		decode[calendar.BookingPage](t, rec.Body.Bytes()).Link != got.Link {
		t.Fatalf("CLI save after the key: %d %s", rec.Code, rec.Body)
	}
	if es := ops(t, c, "create-booking-key"); h.keys != 1 || len(es) != 1 || es[0].Status != http.StatusCreated || es[0].Actor != "bob@x.test" {
		t.Fatalf("keys made %d, audit %+v", h.keys, es)
	}
	if st, err := os.Stat(c.Bookings.Path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("bookings file: %v %v", st, err)
	}

	// The signature's {booking} field is the link; a line with it drops out while the page is off.
	if err := c.Settings.Put(audit.Org, audit.Setting{Signature: "{name}\nBook a time: {booking}"}); err != nil {
		t.Fatal(err)
	}
	type sigBody struct{ Booking, Signature string }
	sig := decode[sigBody](t, call(c, "GET", "/api/v1/settings/signature", "tok", "", nil).Body.Bytes())
	if sig.Booking != got.Link || sig.Signature != "Noor Bakker\nBook a time: "+got.Link {
		t.Fatalf("signature: %+v", sig)
	}

	// The public page needs no sign-in and books with the key. The first Monday past a day's notice is 7 December.
	page := "/api/v1/book/" + link[1]
	rec = call(c, "GET", page+"?minutes=30", "", "", nil)
	if rec.Code != 200 {
		t.Fatalf("public page: %d %s", rec.Code, rec.Body)
	}
	slots := decode[calendar.Offers](t, rec.Body.Bytes())
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	first := time.Date(2026, 12, 7, 9, 0, 0, 0, ams)
	if slots.Name != "Noor Bakker" || slots.Title != "First call with Noor" || len(slots.Slots) != 16 || !slots.Slots[0].Start.Equal(first) || slots.Slots[0].Title != "" {
		t.Fatalf("slots: %+v", slots)
	}
	if !slices.Contains(h.tokens, "booking-key") || slices.Contains(h.tokens, "") {
		t.Fatalf("the page read the calendar with %q, want the booking key", h.tokens)
	}
	book := fmt.Sprintf(`{"start":%q,"minutes":30,"name":"Yara Haddad","email":"Yara@Example.com"}`, first.Format(time.RFC3339))
	rec = call(c, "POST", page, "", book, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("book-slot: %d %s", rec.Code, rec.Body)
	}
	if r := decode[calendar.Booked](t, rec.Body.Bytes()); r.Email != "yara@example.com" || r.Event != "" || !r.Start.Equal(first) {
		t.Fatalf("booked: %+v", r)
	}
	if len(h.events) != 1 || h.events[0].Attendees[0].Email != "Yara@Example.com" || h.events[0].Title != "First call with Noor: Yara Haddad" {
		t.Fatalf("calendar: %+v", h.events)
	}
	es := ops(t, c, "book-slot")
	if len(es) != 1 || es[0].Actor != "bob@x.test" || es[0].Client != "booking" || es[0].Status != 201 ||
		!slices.Equal(es[0].Targets, []string{"ev1", "yara@example.com", "2026-12-07T08:00:00Z"}) {
		t.Fatalf("audit: %+v", es)
	}
	again := decode[calendar.Offers](t, call(c, "GET", page+"?minutes=30", "", "", nil).Body.Bytes())
	if len(again.Slots) != 15 || again.Slots[0].Start.Equal(first) {
		t.Fatalf("the booked slot still shows: %+v", again.Slots[:2])
	}

	// The same time again: taken, and nothing more; that attempt is in the audit log too.
	rec = call(c, "POST", page, "", strings.Replace(book, "Yara", "Tom", 2), nil)
	if rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), "ev1") {
		t.Fatalf("a taken slot: %d %s", rec.Code, rec.Body)
	}
	if es := ops(t, c, "book-slot"); len(es) != 2 || es[0].Status != 409 {
		t.Fatalf("audit of the refusal: %+v", es)
	}

	// The host's list, and an unknown link.
	list := decode[struct{ Items []calendar.Made }](t, call(c, "GET", "/api/v1/calendar/bookings", "tok", "", nil).Body.Bytes())
	if len(list.Items) != 1 || list.Items[0].Name != "Yara Haddad" || list.Items[0].By != "page" {
		t.Fatalf("bookings: %+v", list)
	}
	if rec := call(c, "GET", "/api/v1/book/nosuchlink", "", "", nil); rec.Code != 404 {
		t.Fatalf("unknown link: %d", rec.Code)
	}

	// Off: the page is gone and the signature line drops out.
	if rec := call(c, "PUT", "/api/v1/settings/booking", "tok", strings.Replace(pageOn, `"on":true`, `"on":false`, 1), nil); rec.Code != 200 {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "GET", page, "", "", nil); rec.Code != 404 {
		t.Fatalf("page while off: %d", rec.Code)
	}
	if sig := decode[sigBody](t, call(c, "GET", "/api/v1/settings/signature", "tok", "", nil).Body.Bytes()); sig.Signature != "Noor Bakker" {
		t.Fatalf("signature while off: %q", sig.Signature)
	}
}

// The person's own agent offers the page's times and books one for someone, with the same rules.
func TestBookingByAgent(t *testing.T) {
	c, h, b := webBooking(t)
	if rec := b.do("PUT", "/api/v1/settings/booking", map[string]string{HeaderClient: "web"}, pageOn); rec.Code != 200 {
		t.Fatalf("web save: %d %s", rec.Code, rec.Body)
	}
	mcp := map[string]string{HeaderClient: "mcp"}
	slots := decode[calendar.Offers](t, call(c, "GET", "/api/v1/calendar/booking/slots?minutes=60", "tok", "", mcp).Body.Bytes())
	if slots.Minutes != 60 || len(slots.Slots) != 8 {
		t.Fatalf("slots for an hour: %+v", slots)
	}
	if rec := call(c, "GET", "/api/v1/calendar/booking/slots?minutes=45", "tok", "", mcp); rec.Code != 400 {
		t.Fatalf("a length the page does not offer: %d", rec.Code)
	}
	body := fmt.Sprintf(`{"start":%q,"minutes":60,"name":"Jasper Okafor","email":"jasper@okafor.example"}`, slots.Slots[1].Start.Format(time.RFC3339))
	rec := call(c, "POST", "/api/v1/calendar/booking", "tok", body, mcp)
	if rec.Code != http.StatusCreated || decode[calendar.Booked](t, rec.Body.Bytes()).Event != "ev1" {
		t.Fatalf("create-booking: %d %s", rec.Code, rec.Body)
	}
	if h.tokens[len(h.tokens)-1] != "tok" {
		t.Fatalf("the agent booked with %q, want its own token", h.tokens)
	}
	if rec := call(c, "POST", "/api/v1/calendar/booking", "tok", body, mcp); rec.Code != http.StatusConflict {
		t.Fatalf("the same time again: %d", rec.Code)
	}
	es := ops(t, c, "create-booking")
	if len(es) != 2 || es[1].Client != "mcp" || !slices.Equal(es[1].Targets, []string{"jasper@okafor.example", slots.Slots[1].Start.UTC().Format(time.RFC3339), "ev1"}) {
		t.Fatalf("audit: %+v", es)
	}
	if m := c.Bookings.List("bob@x.test", bookingNow); len(m) != 1 || m[0].By != "mcp" {
		t.Fatalf("stored: %+v", m)
	}
}

// Bookings are scarce per guest address, per visitor and per page; a key Stalwart refuses turns the page off.
func TestBookingLimits(t *testing.T) {
	c, h, b := webBooking(t)
	week := strings.Replace(pageOn, `"tue":[]`, `"tue":[{"start":"09:00","end":"17:00"}]`, 1)
	week = strings.Replace(week, `"maxPerDay":3`, `"maxPerDay":0`, 1)
	if rec := b.do("PUT", "/api/v1/settings/booking", map[string]string{HeaderClient: "web"}, week); rec.Code != 200 {
		t.Fatalf("web save: %d %s", rec.Code, rec.Body)
	}
	page := "/api/v1/book/" + c.Settings.Get("bob@x.test").BookingLink
	slots := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Slots
	book := func(i int, email string) int {
		return call(c, "POST", page, "", fmt.Sprintf(`{"start":%q,"minutes":30,"name":"G","email":%q}`, slots[i].Start.Format(time.RFC3339), email), nil).Code
	}
	for i := range bookingsPerMail {
		if code := book(i, "g@example.com"); code != 201 {
			t.Fatalf("booking %d: %d", i, code)
		}
	}
	rec := call(c, "POST", page, "", fmt.Sprintf(`{"start":%q,"minutes":30,"name":"G","email":"G@example.com"}`, slots[5].Start.Format(time.RFC3339)), nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("a fourth booking for the address: %d %v", rec.Code, rec.Header())
	}
	// The visitor's address (one test client) runs out after bookingsPerIP attempts in an hour.
	for i := bookingsPerMail + 1; i < bookingsPerIP; i++ {
		_ = book(6+i, fmt.Sprintf("other%d@example.com", i))
	}
	if code := book(30, "last@example.com"); code != http.StatusTooManyRequests {
		t.Fatalf("past the attempts per address: %d", code)
	}

	// Stalwart refuses the key once: the page tries again and keeps it.
	h.refuse = 1
	if rec := call(c, "GET", page, "", "", nil); rec.Code != 200 || c.Bookings.Key("bob@x.test") == "" {
		t.Fatalf("one refusal: %d, key kept %v", rec.Code, c.Bookings.Key("bob@x.test") != "")
	}
	// Refused twice: the page answers 404 and the key is dropped.
	h.busyErr = jmap.ErrUnauthorized
	if rec := call(c, "GET", page, "", "", nil); rec.Code != 404 || c.Bookings.Key("bob@x.test") != "" {
		t.Fatalf("refused key: %d, key kept %v", rec.Code, c.Bookings.Key("bob@x.test") != "")
	}
}

func TestLimiter(t *testing.T) {
	var l limiter
	now := bookingNow
	for range 2 {
		if ok, _ := l.allow("k", 2, time.Minute, now); !ok {
			t.Fatal("within the limit")
		}
	}
	if ok, after := l.allow("k", 2, time.Minute, now.Add(10*time.Second)); ok || after != 50*time.Second {
		t.Fatalf("over the limit: %v %v", ok, after)
	}
	if ok, _ := l.allow("k", 2, time.Minute, now.Add(time.Minute)); !ok {
		t.Fatal("a new window")
	}

	// room looks without counting; count counts.
	if ok, _ := l.room("r", 1, now); !ok {
		t.Fatal("room in a new window")
	}
	if ok, _ := l.room("r", 1, now); !ok {
		t.Fatal("room counted the look")
	}
	l.count("r", time.Hour, now)
	if ok, _ := l.room("r", 1, now); ok {
		t.Fatal("no room after count")
	}
}
