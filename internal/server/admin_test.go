package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
)

// Every admin operation answers 403 to someone not named in --admins, writes nothing, and is audited.
func TestAdminOperationsForbidden(t *testing.T) {
	c, _, _ := webBooking(t)
	c.Admins = []string{"Bob@x.test"}
	// The web app shows the Admin page to an admin; /auth/me says so.
	mux, _ := New(c)
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	signIn(t, b, "good")
	if rec := b.do("GET", "/auth/me", nil); !strings.Contains(rec.Body.String(), `"admin":true`) {
		t.Fatalf("me as an admin: %d %s", rec.Code, rec.Body)
	}
	for _, r := range []struct{ method, path, body string }{
		{"GET", "/api/v1/admin/booking", ""},
		{"PUT", "/api/v1/admin/booking", `{"allowed":false,"maxAheadDays":7,"minNoticeMinutes":0,"outsideAgents":false}`},
	} {
		if rec := call(c, r.method, r.path, "alice", r.body, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as alice: %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	if c.Settings.Get(audit.Org).BookingPolicy != nil {
		t.Fatal("a non-admin changed the policy")
	}
	for _, op := range []string{"get-admin-booking", "set-admin-booking"} {
		if es := ops(t, c, op); len(es) != 1 || es[0].Actor != "alice@x.test" || es[0].Status != http.StatusForbidden {
			t.Errorf("audit of %s: %+v", op, es)
		}
	}

	// The admin reads the default and sets a policy; out-of-range values are refused.
	if p := decode[calendar.Policy](t, call(c, "GET", "/api/v1/admin/booking", "tok", "", nil).Body.Bytes()); p != calendar.DefaultPolicy() {
		t.Fatalf("default policy: %+v", p)
	}
	if rec := call(c, "PUT", "/api/v1/admin/booking", "tok", `{"allowed":true,"maxAheadDays":57,"minNoticeMinutes":0,"outsideAgents":true}`, nil); rec.Code != 422 {
		t.Fatalf("a window past 8 weeks: %d", rec.Code)
	}
	if rec := call(c, "PUT", "/api/v1/admin/booking", "tok", `{"allowed":true,"maxAheadDays":14,"minNoticeMinutes":60,"outsideAgents":false}`, nil); rec.Code != 200 {
		t.Fatalf("admin sets the policy: %d %s", rec.Code, rec.Body)
	}
	want := calendar.Policy{Allowed: true, Ahead: 14, Notice: 60}
	if p := c.Settings.Get(audit.Org).BookingPolicy; p == nil || *p != want {
		t.Fatalf("stored policy: %+v", p)
	}
	if es := ops(t, c, "set-admin-booking"); len(es) != 3 || es[0].Actor != "bob@x.test" || es[0].Status != 200 { // newest first
		t.Fatalf("audit of the change: %+v", es)
	}
}

// The booking page and an offer follow the policy: the window and notice are clamped, outside agents
// are refused when off, and a page or offer the policy forbids answers 404.
func TestBookingPolicy(t *testing.T) {
	c, _, b := webBooking(t)
	c.Admins = []string{"bob@x.test"}
	web := map[string]string{HeaderClient: "web"}
	if rec := b.do("PUT", "/api/v1/settings/booking", web, pageOn); rec.Code != 200 {
		t.Fatalf("web save: %d %s", rec.Code, rec.Body)
	}
	rec := b.do("POST", "/api/v1/calendar/offers", web, offerBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("offer-times: %d %s", rec.Code, rec.Body)
	}
	offer := decode[calendar.OfferMade](t, rec.Body.Bytes()).Link
	page := "/api/v1/book/" + c.Settings.Get("bob@x.test").BookingLink
	if n := len(decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Slots); n != 16 {
		t.Fatalf("slots before the policy: %d", n)
	}

	// A week ahead at most, two days' notice, no outside agents.
	if rec := call(c, "PUT", "/api/v1/admin/booking", "tok", `{"allowed":true,"maxAheadDays":7,"minNoticeMinutes":2880,"outsideAgents":false}`, nil); rec.Code != 200 {
		t.Fatalf("set policy: %d %s", rec.Code, rec.Body)
	}
	got := decode[calendar.BookingPage](t, call(c, "GET", "/api/v1/settings/booking", "tok", "", nil).Body.Bytes())
	if got.Ahead != 7 || got.Notice != 2880 || got.Policy.Ahead != 7 || got.Policy.Agents {
		t.Fatalf("the person's page under the policy: %+v", got)
	}
	if s := c.Settings.Get("bob@x.test").Booking; s.Ahead != 28 || s.Notice != 1440 {
		t.Fatalf("the person's own settings changed: %+v", s)
	}
	if got.Own != (calendar.Limits{Ahead: 28, Notice: 1440}) {
		t.Fatalf("the person's own window and notice next to the ones that apply: %+v", got.Own)
	}
	slots := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes())
	if len(slots.Slots) != 4 || !slots.Until.Equal(bookingNow.AddDate(0, 0, 7)) {
		t.Fatalf("slots under the policy: %d until %v", len(slots.Slots), slots.Until)
	}
	for _, s := range slots.Slots {
		if s.Start.Before(bookingNow.Add(48*time.Hour)) || !s.Start.Before(bookingNow.AddDate(0, 0, 7)) {
			t.Fatalf("a slot outside the policy: %v", s.Start)
		}
	}
	first := slots.Slots[0].Start.Format(time.RFC3339)
	agent := fmt.Sprintf(`{"start":%q,"minutes":30,"name":"Yara","email":"yara@example.com","agent":"Assistant of Okafor Studio"}`, first)
	if rec := call(c, "POST", page, "", agent, nil); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "outside agents") {
		t.Fatalf("an outside agent while off: %d %s", rec.Code, rec.Body)
	}
	if es := ops(t, c, "book-slot"); len(es) != 1 || es[0].Status != http.StatusForbidden || es[0].Agent != "Assistant of Okafor Studio" {
		t.Fatalf("audit of the refused agent: %+v", es)
	}
	later := time.Date(2026, 12, 14, 9, 0, 0, 0, ams).Format(time.RFC3339) // inside the person's 28 days, past the policy's 7
	if rec := call(c, "POST", page, "", fmt.Sprintf(`{"start":%q,"minutes":30,"name":"Tom","email":"tom@example.com"}`, later), nil); rec.Code != http.StatusConflict {
		t.Fatalf("a time past the window: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "POST", page, "", strings.Replace(agent, `,"agent":"Assistant of Okafor Studio"`, "", 1), nil); rec.Code != http.StatusCreated {
		t.Fatalf("a person on the page: %d %s", rec.Code, rec.Body)
	}

	// The offer's times lie past the window now: none is free, a new offer there is refused, and agents are refused.
	op := decode[calendar.OfferPage](t, call(c, "GET", "/api/v1/offer/"+offer, "", "", nil).Body.Bytes())
	for _, o := range op.Options {
		if o.Free {
			t.Fatalf("an option past the window is free: %+v", o)
		}
	}
	if rec := call(c, "POST", "/api/v1/calendar/offers", "tok", offerBody(), nil); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "7 days ahead") {
		t.Fatalf("an offer past the window: %d %s", rec.Code, rec.Body)
	}
	agentOffer := fmt.Sprintf(`{"start":%q,"name":"Tomás","email":"tomas@example.com","agent":"Assistant"}`, offerOptions[0].Format(time.RFC3339))
	if rec := call(c, "POST", "/api/v1/offer/"+offer, "", agentOffer, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("an outside agent on an offer: %d %s", rec.Code, rec.Body)
	}
	if rec := bookOffer(c, offer, offerOptions[0], "tomas@example.com"); rec.Code != http.StatusConflict {
		t.Fatalf("an option past the window: %d %s", rec.Code, rec.Body)
	}

	// A save that changes a buffer sends the person's own window and notice back, as the web app and
	// fluyo booking set do, and keeps them.
	edit := got.Booking
	edit.Ahead, edit.Notice, edit.Before = got.Own.Ahead, got.Own.Notice, 30
	raw, _ := json.Marshal(edit)
	if rec := call(c, "PUT", "/api/v1/settings/booking", "tok", string(raw), nil); rec.Code != 200 {
		t.Fatalf("a buffer save under the policy: %d %s", rec.Code, rec.Body)
	}
	if s := c.Settings.Get("bob@x.test").Booking; s.Ahead != 28 || s.Notice != 1440 || s.Before != 30 {
		t.Fatalf("a buffer save under the policy lost the person's own values: %+v", s)
	}
	if got := decode[calendar.BookingPage](t, call(c, "GET", "/api/v1/settings/booking", "tok", "", nil).Body.Bytes()); got.Ahead != 7 || got.Before != 30 {
		t.Fatalf("after the buffer save: %+v", got)
	}
	// Links not allowed: the page and the offer are gone, and neither can be made again.
	if err := c.Settings.Put(audit.Org, audit.Setting{Signature: "{name}\nBook a time: {booking}"}); err != nil {
		t.Fatal(err)
	}
	if rec := call(c, "PUT", "/api/v1/admin/booking", "tok", `{"allowed":false,"maxAheadDays":56,"minNoticeMinutes":0,"outsideAgents":true}`, nil); rec.Code != 200 {
		t.Fatalf("links off: %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{page, "/api/v1/offer/" + offer} {
		if rec := call(c, "GET", path, "", "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s while links are off: %d", path, rec.Code)
		}
	}
	if rec := bookOffer(c, offer, offerOptions[0], "tomas@example.com"); rec.Code != http.StatusNotFound {
		t.Errorf("book-offer while links are off: %d", rec.Code)
	}
	// A person whose page is on still saves a buffer change: on stays stored, the page stays off by policy.
	keys := len(ops(t, c, "create-booking-key"))
	if rec := call(c, "PUT", "/api/v1/settings/booking", "tok", strings.Replace(pageOn, `"bufferBefore":15`, `"bufferBefore":20`, 1), nil); rec.Code != 200 {
		t.Fatalf("a buffer save while links are off: %d %s", rec.Code, rec.Body)
	}
	if s := c.Settings.Get("bob@x.test").Booking; !s.On || s.Before != 20 {
		t.Errorf("the save while links are off: %+v", s)
	}
	if got := decode[calendar.BookingPage](t, call(c, "GET", "/api/v1/settings/booking", "tok", "", nil).Body.Bytes()); !got.On || got.Link != "" {
		t.Errorf("the page while links are off: on %v, link %q", got.On, got.Link)
	}
	if rec := call(c, "GET", page, "", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("the page after a save while links are off: %d", rec.Code)
	}
	if n := len(ops(t, c, "create-booking-key")); n != keys {
		t.Errorf("the page already has its key; a save made another: %d entries, was %d", n, keys)
	}

	if rec := call(c, "PUT", "/api/v1/settings/booking", "tok", strings.Replace(pageOn, `"on":true`, `"on":false`, 1), nil); rec.Code != 200 {
		t.Errorf("saving the page off while links are off: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "POST", "/api/v1/calendar/offers", "tok", offerBody(), nil); rec.Code != http.StatusForbidden {
		t.Errorf("an offer while links are off: %d", rec.Code)
	}
	type sigBody struct{ Booking, Signature string }
	if s := decode[sigBody](t, call(c, "GET", "/api/v1/settings/signature", "tok", "", nil).Body.Bytes()); s.Booking != "" || s.Signature != "Noor Bakker" {
		t.Errorf("signature while links are off: %+v", s)
	}
}

// A page turned on while links are off gets its key from the web app as always, so it answers as
// soon as an admin allows links; a token turning a page on without its key answers 409, policy or not.
func TestBookingKeyWhileLinksOff(t *testing.T) {
	c, _, b := webBooking(t)
	c.Admins = []string{"bob@x.test"}
	if rec := call(c, "PUT", "/api/v1/admin/booking", "tok", `{"allowed":false,"maxAheadDays":56,"minNoticeMinutes":0,"outsideAgents":true}`, nil); rec.Code != 200 {
		t.Fatalf("links off: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "PUT", "/api/v1/settings/booking", "alice", pageOn, nil); rec.Code != http.StatusConflict {
		t.Errorf("a token turning a page on without its key: %d %s", rec.Code, rec.Body)
	}
	if c.Bookings.Key("alice@x.test") != "" {
		t.Error("a key made from a token")
	}
	if rec := b.do("PUT", "/api/v1/settings/booking", map[string]string{HeaderClient: "web"}, pageOn); rec.Code != 200 {
		t.Fatalf("web save with on while links are off: %d %s", rec.Code, rec.Body)
	}
	if es := ops(t, c, "create-booking-key"); len(es) != 1 || es[0].Status != http.StatusCreated || c.Bookings.Key("bob@x.test") == "" {
		t.Fatalf("the key while links are off: %+v", es)
	}
	page := "/api/v1/book/" + c.Settings.Get("bob@x.test").BookingLink
	if rec := call(c, "GET", page, "", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("the page while links are off: %d", rec.Code)
	}
	if got := decode[calendar.BookingPage](t, call(c, "GET", "/api/v1/settings/booking", "tok", "", nil).Body.Bytes()); !got.On || !got.Ready || got.Link != "" {
		t.Errorf("the settings while links are off: on %v ready %v link %q", got.On, got.Ready, got.Link)
	}
	if rec := call(c, "PUT", "/api/v1/admin/booking", "tok", `{"allowed":true,"maxAheadDays":56,"minNoticeMinutes":0,"outsideAgents":true}`, nil); rec.Code != 200 {
		t.Fatalf("links on: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "GET", page, "", "", nil); rec.Code != 200 {
		t.Errorf("the page once links are allowed: %d %s", rec.Code, rec.Body)
	}
	if got := decode[calendar.BookingPage](t, call(c, "GET", "/api/v1/settings/booking", "tok", "", nil).Body.Bytes()); got.Link == "" {
		t.Error("no link once links are allowed")
	}
}
