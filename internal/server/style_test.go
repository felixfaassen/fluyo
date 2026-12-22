package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
)

// The look of the public pages: only an admin sets the organisation's sheet, which is checked for
// outside loads and size; a person's own goes on top only while the admin allows it; both are served
// as text/css and named on the booking page and the offer, in order.
func TestPageStyle(t *testing.T) {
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
	link := c.Settings.Get("bob@x.test").BookingLink
	page, offerPage := "/api/v1/book/"+link, "/api/v1/offer/"+offer
	body := func(p calendar.PageStyle) string { raw, _ := json.Marshal(p); return string(raw) }

	// Without a style the pages load none, and the sheets are empty.
	if s := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Styles; s != nil {
		t.Fatalf("styles without a style: %q", s)
	}

	// A non-admin may neither read nor set the organisation's sheet; that is audited.
	org := calendar.PageStyle{CSS: ".fluyo-title { color: #b3261e }", People: false, Domains: []string{"cdn.example.com"}}
	for _, r := range []struct{ method, body string }{{"GET", ""}, {"PUT", body(org)}} {
		if rec := call(c, r.method, "/api/v1/admin/booking/style", "alice", r.body, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s as alice: %d %s", r.method, rec.Code, rec.Body)
		}
	}
	if c.Settings.Get(audit.Org).PageStyle != nil {
		t.Fatal("a non-admin changed the style")
	}
	for _, op := range []string{"get-admin-booking-style", "set-admin-booking-style"} {
		if es := ops(t, c, op); len(es) != 1 || es[0].Actor != "alice@x.test" || es[0].Status != http.StatusForbidden {
			t.Errorf("audit of %s: %+v", op, es)
		}
	}

	// Outside loads and an oversized sheet are refused with what is wrong; nothing is stored.
	for _, tc := range []struct{ css, want string }{
		{`@import url("https://evil.test/x.css");`, "@import is not allowed"},
		{`.fluyo-logo { background: url(https://evil.test/logo.png) }`, "evil.test, which is not an allowed domain"},
		{strings.Repeat("a", calendar.MaxCSS+1), "at most 64 KB"},
	} {
		rec := call(c, "PUT", "/api/v1/admin/booking/style", "tok", body(calendar.PageStyle{CSS: tc.css, Domains: []string{"cdn.example.com"}}), nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%.40q: %d %s", tc.css, rec.Code, rec.Body)
		}
	}
	if rec := call(c, "PUT", "/api/v1/admin/booking/style", "tok", body(calendar.PageStyle{Domains: []string{"https://cdn.example.com/"}}), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a URL for a domain: %d %s", rec.Code, rec.Body)
	}
	if c.Settings.Get(audit.Org).PageStyle != nil {
		t.Fatal("a refused style was stored")
	}

	// The admin sets it; a person's own is refused while people may not add one.
	if rec := call(c, "PUT", "/api/v1/admin/booking/style", "tok", body(org), nil); rec.Code != 200 {
		t.Fatalf("admin sets the style: %d %s", rec.Code, rec.Body)
	}
	if got := c.StyleDomains(); len(got) != 1 || got[0] != "cdn.example.com" {
		t.Errorf("domains for the CSP: %q", got)
	}
	mine := `{"css":".fluyo-page { --accent: #0b6e4f }"}`
	if rec := call(c, "PUT", "/api/v1/settings/booking/style", "tok", mine, nil); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "does not let people add their own") {
		t.Fatalf("own sheet while not allowed: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "PUT", "/api/v1/settings/booking/style", "tok", `{"css":""}`, nil); rec.Code != 200 {
		t.Fatalf("an empty sheet always saves: %d %s", rec.Code, rec.Body)
	}
	if s := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Styles; len(s) != 1 || s[0] != OrgStylePath {
		t.Fatalf("styles with the organisation's: %q", s)
	}
	rec = call(c, "GET", OrgStylePath, "", "", nil)
	if rec.Code != 200 || rec.Body.String() != org.CSS || rec.Header().Get("Content-Type") != "text/css; charset=utf-8" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("org sheet: %d %q %v", rec.Code, rec.Body, rec.Header())
	}

	// Allowed: the person's sheet goes on top, checked against the same domains, on both pages.
	org.People = true
	if rec := call(c, "PUT", "/api/v1/admin/booking/style", "tok", body(org), nil); rec.Code != 200 {
		t.Fatalf("allow people: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "PUT", "/api/v1/settings/booking/style", "tok", `{"css":".a { background: url(https://evil.test/x.png) }"}`, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("own sheet with an outside url: %d %s", rec.Code, rec.Body)
	}
	rec = call(c, "PUT", "/api/v1/settings/booking/style", "tok", mine, nil)
	if own := decode[calendar.OwnStyle](t, rec.Body.Bytes()); rec.Code != 200 || !own.Allowed || own.Org != org.CSS || own.CSS != ".fluyo-page { --accent: #0b6e4f }" {
		t.Fatalf("own sheet: %d %+v", rec.Code, own)
	}
	if s := decode[calendar.Offers](t, call(c, "GET", page, "", "", nil).Body.Bytes()).Styles; len(s) != 2 || s[0] != OrgStylePath || s[1] != page+"/style.css" {
		t.Fatalf("booking page styles: %q", s)
	}
	if s := decode[calendar.OfferPage](t, call(c, "GET", offerPage, "", "", nil).Body.Bytes()).Styles; len(s) != 2 || s[1] != offerPage+"/style.css" {
		t.Fatalf("offer styles: %q", s)
	}
	for _, p := range []string{page + "/style.css", offerPage + "/style.css"} {
		if rec := call(c, "GET", p, "", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "#0b6e4f") {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Body)
		}
	}
	if rec := call(c, "GET", "/api/v1/book/nosuchlink/style.css", "", "", nil); rec.Code != 404 {
		t.Errorf("unknown link: %d", rec.Code)
	}

	// Taken back: the person's sheet stays stored but is no longer served.
	org.People = false
	if rec := call(c, "PUT", "/api/v1/admin/booking/style", "tok", body(org), nil); rec.Code != 200 {
		t.Fatalf("disallow people: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "GET", page+"/style.css", "", "", nil); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("own sheet while not allowed: %d %q", rec.Code, rec.Body)
	}
	if c.Settings.Get("bob@x.test").PageCSS == "" {
		t.Error("the person's sheet was dropped")
	}
}
