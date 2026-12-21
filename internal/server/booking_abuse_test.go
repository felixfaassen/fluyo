package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// callFrom is call from the remote address remote, without a token.
func callFrom(c Config, remote, method, path, body string) *httptest.ResponseRecorder {
	mux, _ := New(c)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = remote
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// pageOf saves page from the web app and returns the path of bob's public page.
func pageOf(t *testing.T, c Config, b *browser, page string) string {
	t.Helper()
	if rec := b.do("PUT", "/api/v1/settings/booking", map[string]string{HeaderClient: "web"}, page); rec.Code != 200 {
		t.Fatalf("web save: %d %s", rec.Code, rec.Body)
	}
	return "/api/v1/book/" + c.Settings.Get("bob@x.test").BookingLink
}

// Attempts that book nothing count only against the caller's address: twenty POSTs for a taken time
// from two addresses, three of them with a victim's mail address, leave the page and that address
// able to book.
func TestBookingTakenAttemptsKeepThePageOpen(t *testing.T) {
	c, _, b := webBooking(t)
	page := pageOf(t, c, b, strings.Replace(pageOn, `"maxPerDay":3`, `"maxPerDay":0`, 1))
	slots := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Slots
	body := func(i int, email string) string {
		return fmt.Sprintf(`{"start":%q,"minutes":30,"name":"G","email":%q}`, slots[i].Start.Format(time.RFC3339), email)
	}
	if rec := callFrom(c, "198.51.100.9:1", "POST", page, body(0, "first@example.com")); rec.Code != 201 {
		t.Fatalf("first booking: %d %s", rec.Code, rec.Body)
	}
	for i := range bookingsPerPage {
		email := fmt.Sprintf("probe%d@example.com", i)
		if i < bookingsPerMail {
			email = "victim@example.com"
		}
		remote := []string{"203.0.113.1:1", "203.0.113.2:1"}[i/bookingsPerIP]
		if rec := callFrom(c, remote, "POST", page, body(0, email)); rec.Code != http.StatusConflict {
			t.Fatalf("taken attempt %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := callFrom(c, "203.0.113.1:1", "POST", page, body(1, "x@example.com")); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("the prober's address past its attempts: %d", rec.Code)
	}
	if rec := callFrom(c, "198.51.100.7:1", "POST", page, body(2, "victim@example.com")); rec.Code != 201 {
		t.Fatalf("a free time after the taken attempts: %d %s", rec.Code, rec.Body)
	}
	// Every attempt at a known page is audited; the address limit refuses before the page is looked up.
	if es := ops(t, c, "book-slot"); len(es) != bookingsPerPage+2 {
		t.Fatalf("every attempt is audited: %d entries", len(es))
	}
}

// A visitor's mail address must be one address: no control characters, whitespace, list separators
// or second @, which would reach the invitation.
func TestBookingEmailPattern(t *testing.T) {
	c, h, b := webBooking(t)
	page := pageOf(t, c, b, pageOn)
	start := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Slots[0].Start.Format(time.RFC3339)
	for _, bad := range []string{`a@b.example\r\nBcc: c@d.example`, `a@b.example\tx`, "a b@c.example", "a@b@c.example", "a@b.example,c@d.example",
		"a@b.example;c@d.example", "<a@b.example>", "a.example", "a@"} {
		rec := callFrom(c, "198.51.100.1:1", "POST", page, fmt.Sprintf(`{"start":%q,"minutes":30,"name":"G","email":"%s"}`, start, bad))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%q: %d %s", bad, rec.Code, rec.Body)
		}
	}
	if len(h.events) != 0 {
		t.Fatalf("booked with a bad address: %+v", h.events)
	}
}

// A page reaches at most eight weeks, and one slot list holds all of them, however dense; a month
// asked for with after and before gets that month.
func TestBookingReachInOneAnswer(t *testing.T) {
	c, _, b := webBooking(t)
	day := `[{"start":"00:00","end":"24:00"}]`
	dense := `{"on":true,"title":"","lengths":[15],"timeZone":"Europe/Amsterdam","bufferBefore":0,"bufferAfter":0,"noticeMinutes":0,"aheadDays":56,"maxPerDay":0,` +
		`"hours":{"mon":` + day + `,"tue":` + day + `,"wed":` + day + `,"thu":` + day + `,"fri":` + day + `,"sat":` + day + `,"sun":` + day + `}}`
	if rec := b.do("PUT", "/api/v1/settings/booking", map[string]string{HeaderClient: "web"}, strings.Replace(dense, `"aheadDays":56`, `"aheadDays":57`, 1)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("more than eight weeks ahead: %d %s", rec.Code, rec.Body)
	}
	page := pageOf(t, c, b, dense)
	o := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes())
	if n := len(o.Slots); n != 56*96 || !o.Slots[n-1].End.Equal(o.Until) {
		t.Fatalf("%d slots up to %v, want %d up to %v", n, o.Slots[len(o.Slots)-1].End, 56*96, o.Until)
	}
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	from, to := time.Date(2027, 1, 1, 0, 0, 0, 0, ams), time.Date(2027, 2, 1, 0, 0, 0, 0, ams)
	q := "?after=" + url.QueryEscape(from.Format(time.RFC3339)) + "&before=" + url.QueryEscape(to.Format(time.RFC3339))
	m := decode[calendar.Offers](t, call(c, "GET", page+q, "", "", nil).Body.Bytes()).Slots
	if len(m) != int(o.Until.Sub(from)/(15*time.Minute)) || !m[0].Start.Equal(from) || !m[len(m)-1].End.Equal(o.Until) {
		t.Fatalf("January: %d slots, %v to %v", len(m), m[0].Start, m[len(m)-1].End)
	}
}

// A new link: the old one answers 404, the new one serves the page and fills the signature.
func TestNewBookingLink(t *testing.T) {
	c, _, b := webBooking(t)
	page := pageOf(t, c, b, pageOn)
	rec := call(c, "POST", "/api/v1/settings/booking/link", "tok", "", map[string]string{HeaderClient: "cli"})
	if rec.Code != 200 {
		t.Fatalf("new-booking-link: %d %s", rec.Code, rec.Body)
	}
	link := c.Settings.Get("bob@x.test").BookingLink
	if got := decode[calendar.BookingPage](t, rec.Body.Bytes()); page == "/api/v1/book/"+link || got.Link != "https://fluyo.test/book/"+link {
		t.Fatalf("new link %q (old %q), answer %+v", link, page, got)
	}
	if rec := call(c, "GET", page, "", "", nil); rec.Code != 404 {
		t.Fatalf("the old link: %d", rec.Code)
	}
	if rec := call(c, "GET", "/api/v1/book/"+link, "", "", nil); rec.Code != 200 {
		t.Fatalf("the new link: %d", rec.Code)
	}
	type sigBody struct{ Booking string }
	if sig := decode[sigBody](t, call(c, "GET", "/api/v1/settings/signature", "tok", "", nil).Body.Bytes()); sig.Booking != "https://fluyo.test/book/"+link {
		t.Fatalf("signature field: %q", sig.Booking)
	}
}

// Random links add no keys to the limiter; IPv6 addresses count by their /64.
func TestBookingLimitKeys(t *testing.T) {
	c, _, _ := webBooking(t)
	for i := range 50 {
		_ = callFrom(c, "198.51.100.1:1", "GET", fmt.Sprintf("/api/v1/book/nosuchlink%d", i), "")
	}
	if n, m := len(c.Bookings.viewIP.at), len(c.Bookings.viewPage.at); n != 1 || m != 0 {
		t.Fatalf("after 50 unknown links from one address: %d address keys, %d page keys; want 1 and 0", n, m)
	}
	for _, tc := range []struct{ remote, want string }{
		{"198.51.100.1:443", "198.51.100.1"},
		{"[2001:db8:1:2:aaaa::1]:443", "2001:db8:1:2::/64"},
		{"[2001:db8:1:2:ffff::9]:443", "2001:db8:1:2::/64"},
		{"[::ffff:198.51.100.1]:443", "198.51.100.1"},
		{"pipe", "pipe"},
	} {
		if got := clientKey(tc.remote); got != tc.want {
			t.Errorf("clientKey(%q) = %q, want %q", tc.remote, got, tc.want)
		}
	}
}

// A full limiter sweeps ended windows at most once a minute, and refuses a key it does not hold
// while it stays full; keys it holds keep counting.
func TestLimiterFull(t *testing.T) {
	l := limiter{max: 3}
	now := bookingNow
	l.allow("a", 5, time.Minute, now)
	l.allow("b", 5, time.Minute, now)
	l.allow("c", 5, time.Hour, now)
	if ok, after := l.allow("d", 5, time.Minute, now); ok || after != time.Minute {
		t.Fatalf("a new key while full: %v %v", ok, after)
	}
	if ok, _ := l.allow("a", 5, time.Minute, now); !ok {
		t.Fatal("a held key while full")
	}
	// The sweep that refused d ran at now; a and b end a minute later, and the next sweep makes room.
	if ok, _ := l.allow("d", 5, time.Minute, now.Add(time.Minute)); !ok {
		t.Fatal("after the windows ended")
	}
	// Full again (c, d, e); e ends at once, but the next sweep waits a minute.
	l.allow("e", 5, time.Second, now.Add(time.Minute))
	if ok, _ := l.allow("f", 5, time.Minute, now.Add(time.Minute+30*time.Second)); ok {
		t.Fatal("swept again within the minute")
	}
	if ok, _ := l.allow("f", 5, time.Minute, now.Add(2*time.Minute)); !ok {
		t.Fatal("the sweep a minute later")
	}
}

// A full address limiter refuses only new addresses: an address it holds still books, with a guest
// address never seen before, and page views keep their own limiter.
func TestBookingFullAddressLimiter(t *testing.T) {
	c, _, b := webBooking(t)
	page := pageOf(t, c, b, strings.Replace(pageOn, `"maxPerDay":3`, `"maxPerDay":0`, 1))
	slots := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Slots
	body := func(i int, email string) string {
		return fmt.Sprintf(`{"start":%q,"minutes":30,"name":"G","email":%q}`, slots[i].Start.Format(time.RFC3339), email)
	}
	c.Bookings.bookIP = &limiter{max: 2}
	if rec := callFrom(c, "198.51.100.1:1", "POST", page, body(0, "a@example.com")); rec.Code != 201 {
		t.Fatalf("first address: %d %s", rec.Code, rec.Body)
	}
	if rec := callFrom(c, "[2001:db8:1:2::9]:1", "POST", page, body(1, "b@example.com")); rec.Code != 201 {
		t.Fatalf("second address: %d %s", rec.Code, rec.Body)
	}
	if rec := callFrom(c, "198.51.100.3:1", "POST", page, body(2, "c@example.com")); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("a new address while full: %d", rec.Code)
	}
	if rec := callFrom(c, "198.51.100.1:1", "POST", page, body(3, "new-guest@example.com")); rec.Code != 201 {
		t.Fatalf("a held address with a new guest address: %d %s", rec.Code, rec.Body)
	}
	if rec := callFrom(c, "198.51.100.3:1", "GET", page, ""); rec.Code != 200 {
		t.Fatalf("a page view from the new address: %d", rec.Code)
	}
}

// One IPv6 /48 holds at most perBlock keys of a limiter; other prefixes and IPv4 keep their room,
// and ended windows give the room back.
func TestLimiterPerBlock(t *testing.T) {
	l := limiter{max: 100, perBlock: 2}
	now := bookingNow
	for _, k := range []string{"2001:db8:1:1::/64", "2001:db8:1:2::/64"} {
		if ok, _ := l.allow(k, 5, time.Minute, now); !ok {
			t.Fatalf("%s within the /48's room", k)
		}
	}
	if ok, after := l.allow("2001:db8:1:3::/64", 5, time.Minute, now); ok || after != time.Minute {
		t.Fatalf("a third /64 of one /48: %v %v", ok, after)
	}
	for _, k := range []string{"2001:db8:2:1::/64", "198.51.100.1", "2001:db8:1:1::/64"} {
		if ok, _ := l.allow(k, 5, time.Minute, now); !ok {
			t.Fatalf("%s: another prefix, IPv4 or a held key", k)
		}
	}
	if ok, _ := l.allow("2001:db8:1:3::/64", 5, time.Minute, now.Add(time.Minute)); !ok {
		t.Fatal("after the /48's windows ended")
	}
	if l.blocks["2001:db8:1::/48"] != 1 {
		t.Fatalf("keys counted for the /48: %d, want 1", l.blocks["2001:db8:1::/48"])
	}
}

// Parallel bookings with one guest address pass its limit exactly: book checks and counts it under
// the host lock.
func TestBookingParallelGuestLimit(t *testing.T) {
	c, h, b := webBooking(t)
	page := pageOf(t, c, b, strings.Replace(pageOn, `"maxPerDay":3`, `"maxPerDay":0`, 1))
	slots := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Slots
	h.delay = 20 * time.Millisecond
	codes := make(chan int, 6)
	var wg sync.WaitGroup
	for i := range cap(codes) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := fmt.Sprintf(`{"start":%q,"minutes":30,"name":"G","email":"same@example.com"}`, slots[i].Start.Format(time.RFC3339))
			codes <- callFrom(c, fmt.Sprintf("198.51.100.%d:1", i+1), "POST", page, body).Code
		}()
	}
	wg.Wait()
	close(codes)
	n := map[int]int{}
	for code := range codes {
		n[code]++
	}
	if n[201] != bookingsPerMail || n[http.StatusTooManyRequests] != cap(codes)-bookingsPerMail {
		t.Fatalf("answers %v, want %d booked and the rest 429", n, bookingsPerMail)
	}
}

// A refusal after the event was made, when it is read back, counts as booked: the visitor hears it
// went through, the host's list holds it, and no retry books it twice.
func TestBookingUnreadCountsAsBooked(t *testing.T) {
	c, h, b := webBooking(t)
	page := pageOf(t, c, b, pageOn)
	start := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Slots[0].Start
	h.unread = true
	rec := callFrom(c, "198.51.100.1:1", "POST", page, fmt.Sprintf(`{"start":%q,"minutes":30,"name":"G","email":"g@example.com"}`, start.Format(time.RFC3339)))
	if rec.Code != 201 {
		t.Fatalf("booked, read-back refused: %d %s", rec.Code, rec.Body)
	}
	if len(h.events) != 1 || c.Bookings.Key("bob@x.test") == "" {
		t.Fatalf("%d events, key kept %v; want 1 and kept", len(h.events), c.Bookings.Key("bob@x.test") != "")
	}
	if made := c.Bookings.List("bob@x.test", bookingNow); len(made) != 1 || !made[0].Start.Equal(start) {
		t.Fatalf("the host's list: %+v", made)
	}
}
