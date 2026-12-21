package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
)

var ams, _ = time.LoadLocation("Europe/Amsterdam")

// offerOptions are 30 minutes at Tuesday 8 December 10:00 and 10:30 and Thursday 10 December 14:00, Amsterdam.
var offerOptions = []time.Time{
	time.Date(2026, 12, 8, 10, 0, 0, 0, ams), time.Date(2026, 12, 8, 10, 30, 0, 0, ams), time.Date(2026, 12, 10, 14, 0, 0, 0, ams),
}

func offerBody(starts ...time.Time) string {
	if len(starts) == 0 {
		starts = offerOptions
	}
	var s []string
	for _, t := range starts {
		s = append(s, fmt.Sprintf("%q", t.Format(time.RFC3339)))
	}
	return `{"minutes":30,"starts":[` + strings.Join(s, ",") + `],"subject":"Havenkwartier: next step","guest":{"name":"Tomás Ferreira","email":"Tomas@Havenkwartier.example"}}`
}

func bookOffer(c Config, link string, start time.Time, email string) *httptest.ResponseRecorder {
	return call(c, "POST", "/api/v1/offer/"+link, "", fmt.Sprintf(`{"start":%q,"name":"Tomás Ferreira","email":%q}`, start.Format(time.RFC3339), email), nil)
}

// Noor offers three times in a mail; a visitor without an account books the second; the event is in
// her calendar with the visitor invited, the other two no longer book, and every step is audited.
func TestOfferTimes(t *testing.T) {
	f := &fake{}
	c, h, b := webBookingWith(t, f)

	// Before the booking key exists a token cannot make an offer; the web app makes the key.
	if rec := call(c, "POST", "/api/v1/calendar/offers", "tok", offerBody(), map[string]string{HeaderClient: "cli"}); rec.Code != http.StatusConflict {
		t.Fatalf("offer from the CLI before the key: %d %s", rec.Code, rec.Body)
	}
	rec := b.do("POST", "/api/v1/calendar/offers", map[string]string{HeaderClient: "web"}, offerBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("offer-times: %d %s", rec.Code, rec.Body)
	}
	o := decode[calendar.OfferMade](t, rec.Body.Bytes())
	if !regexp.MustCompile(`^[a-z2-7]{26}$`).MatchString(o.Link) || len(o.URLs) != 3 || o.URLs[1] != "https://fluyo.test/t/"+o.Link+"/2" ||
		o.Title != "A 30-minute call with Noor" || !o.Expires.Equal(time.Date(2026, 12, 11, 0, 0, 0, 0, ams)) || h.keys != 1 {
		t.Fatalf("offer: %+v, keys %d", o, h.keys)
	}
	want := "A 30-minute call with Noor, Amsterdam time:\n\nTuesday 8 December\n10:00  " + o.URLs[0] + "\n10:30  " + o.URLs[1] +
		"\n\nThursday 10 December\n14:00  " + o.URLs[2] + "\n\nOne click books it. The links work until 10 December."
	if o.Text != want {
		t.Fatalf("text:\n%s\nwant:\n%s", o.Text, want)
	}
	if !strings.Contains(o.HTML, `href="`+o.URLs[2]+`"`) || !strings.Contains(o.HTML, ">14:00</a>") {
		t.Fatalf("html: %s", o.HTML)
	}
	if es := ops(t, c, "offer-times"); len(es) != 2 || es[0].Status != 201 || !slices.Contains(es[0].Targets, o.Link) || es[1].Status != 409 {
		t.Fatalf("audit of the offer: %+v", es)
	}

	// Sent through Fluyo, the mail's HTML part shows the block as buttons.
	mail := fmt.Sprintf(`{"to":[{"email":"tomas@havenkwartier.example"}],"subject":"Havenkwartier","text":%q}`, "Hi Tomás,\n\nPick a time:\n\n"+o.Text+"\n\nNoor")
	if rec := call(c, "POST", "/api/v1/mail/messages", "tok", mail, nil); rec.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	if len(f.blocks) != 1 || len(f.blocks[0]) != 1 || f.blocks[0][0].Text != o.Text || f.blocks[0][0].HTML != o.HTML {
		t.Fatalf("blocks sent: %+v", f.blocks)
	}

	// While the policy does not allow booking links, the same mail goes out without buttons that lead to a 404.
	if err := c.Settings.Put(audit.Org, audit.Setting{BookingPolicy: &calendar.Policy{Ahead: calendar.MaxAhead}}); err != nil {
		t.Fatal(err)
	}
	if rec := call(c, "POST", "/api/v1/mail/messages", "tok", mail, nil); rec.Code != http.StatusCreated {
		t.Fatalf("send while links are off: %d %s", rec.Code, rec.Body)
	}
	if len(f.blocks) != 2 || len(f.blocks[1]) != 0 {
		t.Fatalf("blocks sent while links are off: %+v", f.blocks)
	}
	if err := c.Settings.Put(audit.Org, audit.Setting{}); err != nil {
		t.Fatal(err)
	}

	// The public page: free or taken and nothing more, the guest filled in.
	page := decode[calendar.OfferPage](t, call(c, "GET", "/api/v1/offer/"+o.Link, "", "", nil).Body.Bytes())
	if page.Name != "Noor Bakker" || page.Minutes != 30 || page.Booked || len(page.Options) != 3 || page.Guest.Email != "tomas@havenkwartier.example" ||
		!page.Options[0].Free || !page.Options[2].Free {
		t.Fatalf("page: %+v", page)
	}
	raw := call(c, "GET", "/api/v1/offer/"+o.Link, "", "", nil).Body.String()
	if strings.Contains(raw, "bob@x.test") || strings.Contains(raw, "fluyo.test") {
		t.Fatalf("the page tells more than free or taken: %s", raw)
	}

	// The second time, booked by a visitor without an account.
	if rec := bookOffer(c, o.Link, offerOptions[1], "Tomas@Havenkwartier.example"); rec.Code != http.StatusCreated {
		t.Fatalf("book-offer: %d %s", rec.Code, rec.Body)
	}
	if len(h.events) != 1 || !h.events[0].Start.Equal(offerOptions[1]) || h.events[0].Attendees[0].Email != "Tomas@Havenkwartier.example" ||
		h.events[0].Title != "Havenkwartier: next step: Tomás Ferreira" {
		t.Fatalf("calendar: %+v", h.events)
	}
	page = decode[calendar.OfferPage](t, call(c, "GET", "/api/v1/offer/"+o.Link, "", "", nil).Body.Bytes())
	if !page.Booked || slices.ContainsFunc(page.Options, func(x calendar.Option) bool { return x.Free }) {
		t.Fatalf("after the booking: %+v", page)
	}
	// The other two are released: neither books any more.
	for _, s := range []time.Time{offerOptions[0], offerOptions[2]} {
		if rec := bookOffer(c, o.Link, s, "someone@example.com"); rec.Code != http.StatusConflict {
			t.Fatalf("another time of a booked offer: %d %s", rec.Code, rec.Body)
		}
	}
	es := ops(t, c, "book-offer")
	if len(es) != 3 || es[2].Status != 201 || es[2].Client != "booking" || es[2].Actor != "bob@x.test" ||
		!slices.Equal(es[2].Targets, []string{"ev1", o.Link, "tomas@havenkwartier.example", "2026-12-08T09:30:00Z"}) || es[0].Status != 409 {
		t.Fatalf("audit: %+v", es)
	}
	if m := c.Bookings.List("bob@x.test", bookingNow); len(m) != 1 || m[0].By != "offer" {
		t.Fatalf("stored: %+v", m)
	}
	mine := decode[calendar.OfferMade](t, call(c, "GET", "/api/v1/calendar/offers/"+o.Link, "tok", "", nil).Body.Bytes())
	if !mine.Booked.Equal(offerOptions[1]) || mine.Text != o.Text {
		t.Fatalf("read-offer: %+v", mine)
	}
}

// An option whose time filled up since the mail cannot be booked; the others still can.
func TestOfferTaken(t *testing.T) {
	c, h, b := webBooking(t)
	o := decode[calendar.OfferMade](t, b.do("POST", "/api/v1/calendar/offers", map[string]string{HeaderClient: "web"}, offerBody()).Body.Bytes())
	h.events = append(h.events, calendar.Event{ID: "port", Start: offerOptions[0].Add(-30 * time.Minute), End: offerOptions[0].Add(15 * time.Minute)})
	page := decode[calendar.OfferPage](t, call(c, "GET", "/api/v1/offer/"+o.Link, "", "", nil).Body.Bytes())
	if page.Options[0].Free || !page.Options[1].Free || !page.Options[2].Free {
		t.Fatalf("page with the first time taken: %+v", page.Options)
	}
	if rec := bookOffer(c, o.Link, offerOptions[0], "t@example.com"); rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), "port") {
		t.Fatalf("a taken time: %d %s", rec.Code, rec.Body)
	}
	if rec := bookOffer(c, o.Link, offerOptions[0].Add(5*time.Minute), "t@example.com"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a time not offered: %d %s", rec.Code, rec.Body)
	}
	if rec := bookOffer(c, o.Link, offerOptions[2], "t@example.com"); rec.Code != http.StatusCreated {
		t.Fatalf("a free time after a taken one: %d %s", rec.Code, rec.Body)
	}
}

// An offer ends with the day of its last time; it checks its times and an unknown link is not found.
func TestOfferExpiry(t *testing.T) {
	c, _, b := webBooking(t)
	web := map[string]string{HeaderClient: "web"}
	for _, bad := range []string{
		strings.Replace(offerBody(), `"minutes":30`, `"minutes":20`, 1),
		offerBody(bookingNow.Add(-time.Hour)),
		offerBody(bookingNow.AddDate(0, 0, 60)),
		offerBody(offerOptions[0], offerOptions[0]),
		offerBody(offerOptions[0].Add(time.Minute)),
	} {
		if rec := b.do("POST", "/api/v1/calendar/offers", web, bad); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}
	o := decode[calendar.OfferMade](t, b.do("POST", "/api/v1/calendar/offers", web, offerBody()).Body.Bytes())
	c.Bookings.Now = func() time.Time { return time.Date(2026, 12, 10, 23, 59, 0, 0, ams) }
	if rec := call(c, "GET", "/api/v1/offer/"+o.Link, "", "", nil); rec.Code != 200 {
		t.Fatalf("on the last day: %d", rec.Code)
	}
	c.Bookings.Now = func() time.Time { return time.Date(2026, 12, 11, 0, 0, 0, 0, ams) }
	if rec := call(c, "GET", "/api/v1/offer/"+o.Link, "", "", nil); rec.Code != http.StatusGone {
		t.Fatalf("after the last day: %d %s", rec.Code, rec.Body)
	}
	if rec := bookOffer(c, o.Link, offerOptions[2], "t@example.com"); rec.Code != http.StatusGone {
		t.Fatalf("booking after the last day: %d", rec.Code)
	}
	if rec := call(c, "GET", "/api/v1/calendar/offers/"+o.Link, "tok", "", nil); rec.Code != 404 {
		t.Fatalf("read-offer after the last day: %d", rec.Code)
	}
	if rec := call(c, "GET", "/api/v1/offer/aaaaaaaaaaaaaaaaaaaaaaaaaa", "", "", nil); rec.Code != 404 {
		t.Fatalf("unknown link: %d", rec.Code)
	}
	// The bookings file keeps the offer across a restart.
	again, err := OpenBookings(c.Bookings.Path, c.Bookings.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Offer(o.Link); !ok {
		t.Fatal("the offer was not kept")
	}
}

// Offers count against the same limits as a booking page: per guest address and per visitor.
func TestOfferLimits(t *testing.T) {
	c, _, b := webBooking(t)
	web := map[string]string{HeaderClient: "web"}
	var links []string
	for i := range bookingsPerMail + 1 {
		start := time.Date(2026, 12, 14+i, 10, 0, 0, 0, ams)
		links = append(links, decode[calendar.OfferMade](t, b.do("POST", "/api/v1/calendar/offers", web, offerBody(start)).Body.Bytes()).Link)
	}
	for i := range bookingsPerMail {
		if rec := bookOffer(c, links[i], time.Date(2026, 12, 14+i, 10, 0, 0, 0, ams), "g@example.com"); rec.Code != 201 {
			t.Fatalf("booking %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	rec := bookOffer(c, links[bookingsPerMail], time.Date(2026, 12, 14+bookingsPerMail, 10, 0, 0, 0, ams), "G@example.com")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("a fourth booking for the address: %d %v", rec.Code, rec.Header())
	}
	for range bookingsPerIP {
		_ = bookOffer(c, links[0], offerOptions[0], "x@example.com")
	}
	if rec := bookOffer(c, links[0], offerOptions[0], "y@example.com"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("past the attempts per address: %d", rec.Code)
	}

	// One person holds at most maxOffers offers that have not ended; ended ones are dropped.
	first, _ := c.Bookings.Offer(links[0])
	c.Bookings.mu.Lock()
	for i := range maxOffers {
		o := first
		o.Link, o.Options = fmt.Sprintf("full%022d", i), offerOptions[:1]
		c.Bookings.offers[o.Link] = o
	}
	c.Bookings.mu.Unlock()
	rec = b.do("POST", "/api/v1/calendar/offers", web, offerBody(time.Date(2026, 12, 28, 10, 0, 0, 0, ams)))
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "not ended yet") {
		t.Fatalf("past the cap: %d %s", rec.Code, rec.Body)
	}
	c.Bookings.Now = func() time.Time { return time.Date(2026, 12, 9, 0, 0, 0, 0, ams) }
	if rec := b.do("POST", "/api/v1/calendar/offers", web, offerBody(time.Date(2026, 12, 28, 10, 0, 0, 0, ams))); rec.Code != http.StatusCreated {
		t.Fatalf("after the filled offers ended: %d %s", rec.Code, rec.Body)
	}
	c.Bookings.mu.Lock()
	n := len(c.Bookings.offers)
	c.Bookings.mu.Unlock()
	if n != len(links)+1 {
		t.Fatalf("ended offers kept: %d offers", n)
	}
}

// The host chose the times, so an option may cross midnight in the offer's time zone and still books.
func TestOfferMidnight(t *testing.T) {
	c, _, b := webBooking(t)
	late := time.Date(2026, 12, 8, 23, 45, 0, 0, ams)
	rec := b.do("POST", "/api/v1/calendar/offers", map[string]string{HeaderClient: "web"}, offerBody(late))
	if rec.Code != http.StatusCreated {
		t.Fatalf("offer at 23:45: %d %s", rec.Code, rec.Body)
	}
	o := decode[calendar.OfferMade](t, rec.Body.Bytes())
	page := decode[calendar.OfferPage](t, call(c, "GET", "/api/v1/offer/"+o.Link, "", "", nil).Body.Bytes())
	if len(page.Options) != 1 || !page.Options[0].Free {
		t.Fatalf("page: %+v", page.Options)
	}
	if rec := bookOffer(c, o.Link, late, "t@example.com"); rec.Code != http.StatusCreated {
		t.Fatalf("booking 23:45: %d %s", rec.Code, rec.Body)
	}
}
