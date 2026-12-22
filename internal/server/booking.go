package server

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Bookings holds what booking pages need while their hosts are away: a Stalwart API key per host,
// which the host's first booking setup in the web app creates and which may only read the host's
// calendars and busy time and create events with their invitations (calendar.BookingKey), and the bookings made
// through each page, for the daily cap, the cap on open bookings and the host's list. Both live in
// one file on the data volume (mode 0600, written atomically), so a restart keeps them. The key is
// apart from the scheduler's, so the scheduler's key stays unable to send.
type Bookings struct {
	Path string
	Now  func() time.Time

	mu       sync.Mutex
	keys     map[string]string          // host → key; never logged
	made     map[string][]calendar.Made // host → bookings, by start
	offers   map[string]calendar.Offer  // link → offer of times in a mail
	hosts    map[string]*sync.Mutex
	creating sync.Mutex // one key creation at a time, so two first saves make one key

	// One limiter per limit kind, so a full one never touches another. Only the per-address ones
	// need a cap: page keys are bounded by the pages (counted once the link is known), guest
	// addresses by the bookings that went through.
	viewIP, viewPage, bookIP, bookPage, bookMail *limiter
}

// keepMade is how long a past booking stays in the host's list.
const keepMade = 30 * 24 * time.Hour

type bookingsFile struct {
	Keys   map[string]string          `json:"keys"`
	Made   map[string][]calendar.Made `json:"made"`
	Offers map[string]calendar.Offer  `json:"offers,omitempty"`
}

// OpenBookings reads the bookings file; a missing file holds nothing.
func OpenBookings(path string, now func() time.Time) (*Bookings, error) {
	b := &Bookings{Path: path, Now: now, keys: map[string]string{}, made: map[string][]calendar.Made{}, offers: map[string]calendar.Offer{}, hosts: map[string]*sync.Mutex{},
		viewIP: addressLimiter(), bookIP: addressLimiter(), viewPage: &limiter{}, bookPage: &limiter{}, bookMail: &limiter{}}
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the operator's own data path
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	var f bookingsFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, errors.New("bookings file is not valid JSON") // the error would echo a key
	}
	if f.Keys != nil {
		b.keys = f.Keys
	}
	if f.Made != nil {
		b.made = f.Made
	}
	if f.Offers != nil {
		b.offers = f.Offers
	}
	return b, nil
}

// save writes the file to a temporary one and renames it over Path; mu is held.
func (b *Bookings) save() error {
	raw, _ := json.Marshal(bookingsFile{Keys: b.keys, Made: b.made, Offers: b.offers})
	if err := os.MkdirAll(filepath.Dir(b.Path), 0o700); err != nil {
		return err
	}
	tmp := b.Path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.Path)
}

// Key returns host's booking key, or "" without one.
func (b *Bookings) Key(host string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.keys[host]
}

// Ensure makes b hold a key for host, calling create when it has none; created reports whether it made one.
func (b *Bookings) Ensure(host string, create func() (string, error)) (created bool, err error) {
	b.creating.Lock()
	defer b.creating.Unlock()
	if b.Key(host) != "" {
		return false, nil
	}
	key, err := create()
	if err != nil {
		return false, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.keys[host] = key
	if err := b.save(); err != nil {
		delete(b.keys, host)
		return false, err
	}
	return true, nil
}

// drop forgets host's key after Stalwart refused it; the next save in the web app makes a new one.
func (b *Bookings) drop(host string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.keys, host)
	if err := b.save(); err != nil {
		slog.Error("bookings: dropping a key", "host", host, "err", err)
	}
}

// lock returns host's booking lock: one booking per host at a time, because Stalwart accepts
// overlapping events and the re-check before each booking must see the one before it.
func (b *Bookings) lock(host string) *sync.Mutex {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hosts[host] == nil {
		b.hosts[host] = &sync.Mutex{}
	}
	return b.hosts[host]
}

// List returns host's bookings that end after since, by start.
func (b *Bookings) List(host string, since time.Time) []calendar.Made {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []calendar.Made{}
	for _, m := range b.made[host] {
		if m.End.After(since) {
			out = append(out, m)
		}
	}
	return out
}

// starts returns the starts of host's bookings that are still to come or today, for the daily cap.
func (b *Bookings) starts(host string, now time.Time) []time.Time {
	var out []time.Time
	for _, m := range b.List(host, now.Add(-24*time.Hour)) {
		out = append(out, m.Start)
	}
	return out
}

// add stores a booking and drops those past keepMade.
func (b *Bookings) add(host string, m calendar.Made) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cut := m.At.Add(-keepMade)
	kept := slices.DeleteFunc(slices.Clone(b.made[host]), func(x calendar.Made) bool { return x.End.Before(cut) })
	kept = append(kept, m)
	slices.SortFunc(kept, func(x, y calendar.Made) int { return x.Start.Compare(y.Start) })
	b.made[host] = kept
	if err := b.save(); err != nil {
		// The event is in the calendar and in the audit log; only the cap and the list miss it.
		slog.Error("bookings: storing a booking", "host", host, "err", err)
	}
}

// Abuse limits of the public booking page and API. A booking sends a DKIM-signed invitation to an
// address the visitor types, so bookings are scarce per visitor, per address and per page; the page
// itself shows free or taken and nothing else.
const (
	viewsPerIP      = 60 // slot lists per address per 10 minutes
	viewsPerPage    = 600
	bookingsPerIP   = 10 // booking attempts per address per hour
	bookingsPerMail = 3  // bookings per guest address per day
	bookingsPerPage = 20 // bookings per page per day
	maxOpen         = 100
)

// limiter counts events per key in fixed windows; it lives in memory, so a restart resets it. With
// max set it holds at most max keys, and with perBlock at most perBlock keys of one IPv6 /48, so
// one prefix cannot fill it. Past a cap, ended windows are swept at most once a minute, and while it
// is still full a key it does not hold yet is refused until the next sweep, so neither the map nor
// the work per request grows with the number of callers.
type limiter struct {
	mu       sync.Mutex
	at       map[string]window
	blocks   map[string]int // keys held per IPv6 /48
	swept    time.Time
	max      int // 0: no cap
	perBlock int // 0: no cap per /48
}

type window struct {
	n     int
	reset time.Time
}

// The caps of a per-address limiter: a /48 holds 65,536 /64 keys, so without its own cap two
// prefixes would fill the map.
const (
	maxKeys     = 100_000
	maxPerBlock = 1_000
)

func addressLimiter() *limiter { return &limiter{max: maxKeys, perBlock: maxPerBlock} }

// block is the IPv6 /48 a limit key falls in, or "" for any other key.
func block(key string) string {
	if p, err := netip.ParsePrefix(key); err == nil && p.Addr().Is6() {
		b, _ := p.Addr().Prefix(48)
		return b.String()
	}
	return ""
}

// full reports whether a new key fits under the caps. l.mu is held.
func (l *limiter) full(key string) bool {
	if l.max > 0 && len(l.at) >= l.max {
		return true
	}
	b := block(key)
	return l.perBlock > 0 && b != "" && l.blocks[b] >= l.perBlock
}

// window returns key's live window, or a fresh one; ok false means a cap is reached and key is new.
// l.mu is held.
func (l *limiter) window(key string, per time.Duration, now time.Time) (window, bool) {
	if l.at == nil {
		l.at, l.blocks = map[string]window{}, map[string]int{}
	}
	w, held := l.at[key]
	if held && now.Before(w.reset) {
		return w, true
	}
	if !held && l.full(key) {
		if now.Sub(l.swept) >= time.Minute {
			l.swept = now
			for k, x := range l.at {
				if !now.Before(x.reset) {
					l.drop(k)
				}
			}
		}
		if l.full(key) {
			return window{}, false
		}
	}
	return window{reset: now.Add(per)}, true
}

// put stores key's window. l.mu is held.
func (l *limiter) put(key string, w window) {
	if _, held := l.at[key]; !held {
		if b := block(key); b != "" {
			l.blocks[b]++
		}
	}
	l.at[key] = w
}

// drop forgets key. l.mu is held.
func (l *limiter) drop(key string) {
	delete(l.at, key)
	if b := block(key); b != "" {
		if l.blocks[b]--; l.blocks[b] <= 0 {
			delete(l.blocks, b)
		}
	}
}

// allow counts one event for key and reports whether it is within n per period; when not, how
// long until it may try again.
func (l *limiter) allow(key string, n int, per time.Duration, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.window(key, per, now)
	if !ok {
		return false, time.Minute
	}
	if w.n >= n {
		return false, w.reset.Sub(now)
	}
	w.n++
	l.put(key, w)
	return true, 0
}

// room reports whether key has room for one more event within n per period, without counting it;
// count counts it once the event happened. room adds no key, so a full map never refuses it.
func (l *limiter) room(key string, n int, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w, held := l.at[key]; held && now.Before(w.reset) && w.n >= n {
		return false, w.reset.Sub(now)
	}
	return true, 0
}

// count counts one event for key, as allow does, also past n.
func (l *limiter) count(key string, per time.Duration, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w, ok := l.window(key, per, now); ok {
		w.n++
		l.put(key, w)
	}
}

// newLink returns a fresh unguessable booking link: 128 random bits, lower-case base32.
func newLink() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// publicURL is the origin people reach fluyo serve on: --public-url, else the request's own.
func (c Config) publicURL(ctx context.Context) string {
	if c.Web != nil && c.Web.PublicURL != "" {
		return strings.TrimRight(c.Web.PublicURL, "/")
	}
	return origin(ctx)
}

// bookingURL is person's booking page, or "" while it is off or cannot take bookings yet.
func (c Config) bookingURL(ctx context.Context, person string) string {
	s := c.setting(person)
	if s.Booking == nil || !s.Booking.On || s.BookingLink == "" || c.Bookings == nil || c.Bookings.Key(person) == "" || !c.policy().Allowed {
		return ""
	}
	if o := c.publicURL(ctx); o != "" {
		return o + "/book/" + s.BookingLink
	}
	return ""
}

// slotRange reads the range of a slot list: after defaults to now, before to the page's reach, at
// most calendar.MaxRange per call, which holds the whole reach.
func slotRange(b calendar.Booking, after, before, now time.Time) (time.Time, time.Time, time.Time) {
	tz, _ := time.LoadLocation(b.TimeZone)
	if tz == nil {
		tz = time.UTC
	}
	until := now.In(tz).AddDate(0, 0, min(b.Ahead, calendar.MaxAhead))
	if after.IsZero() || after.Before(now) {
		after = now
	}
	if before.IsZero() || before.After(until) {
		before = until
	}
	if before.Sub(after) > calendar.MaxRange {
		before = after.Add(calendar.MaxRange)
	}
	return after, before, until
}

// errLinksOff answers offering times while the policy forbids booking links.
func errLinksOff() error {
	return huma.Error403Forbidden("Your organisation does not allow booking links; an admin can allow them on the Admin page.")
}

// errNoAgents answers a booking through the public API that names an agent while the policy forbids them.
func errNoAgents() error {
	return huma.Error403Forbidden("This organisation does not take bookings from outside agents. Ask the person to book on the page themselves.")
}

// errFull: the host has as many open bookings as a page may hold.
var errFull = errors.New("too many open bookings")

// book books r for host with cal, which acts as host (their token, or the booking key), under the
// host's lock, and stores it.
func (c Config) book(ctx context.Context, host string, b calendar.Booking, cal Calendar, r calendar.BookRequest, via, by string, page *pageLimits) (calendar.Event, error) {
	l := c.Bookings.lock(host)
	l.Lock()
	defer l.Unlock()
	now := c.Bookings.Now()
	if len(c.Bookings.List(host, now)) >= maxOpen {
		return calendar.Event{}, errFull
	}
	if page != nil {
		if err := page.room(c.Bookings, now); err != nil {
			return calendar.Event{}, err
		}
	}
	ev, err := cal.Book(ctx, b, r, c.Bookings.starts(host, now), now)
	if errors.Is(err, calendar.ErrUnread) {
		// The event is made and the invitation sent; only reading it back failed. It counts as booked.
		slog.Warn("bookings: booked, but the event could not be read back", "host", host, "err", err)
		err = nil
	}
	if err != nil {
		return ev, err
	}
	if page != nil {
		page.count(c.Bookings, now)
		if page.offer {
			c.Bookings.closeOffer(page.link, ev.Start, ev.ID)
		}
	}
	c.Bookings.add(host, calendar.Made{Event: ev.ID, Start: ev.Start, End: ev.End, Name: strings.TrimSpace(r.Name), Email: strings.ToLower(strings.TrimSpace(r.Email)), Via: via, By: by, At: now})
	return ev, nil
}

// pageLimits are the limits a booking through the page counts: the guest address and the page, per
// day. book checks and counts them under the host lock, so requests in flight for one page cannot
// pass them together, and counts only bookings that went through. For an offer of times (offer),
// link is the offer's: once one option is booked the others are taken, checked under the same lock.
type pageLimits struct {
	link, email string
	offer       bool
}

func (p *pageLimits) room(b *Bookings, now time.Time) error {
	if o, ok := b.Offer(p.link); p.offer && (!ok || !o.Booked.IsZero()) {
		return calendar.ErrTaken
	}
	if ok, after := b.bookMail.room(p.email, bookingsPerMail, now); !ok {
		return tooMany("This address has booked enough for today. Try again tomorrow.", after)
	}
	if ok, after := b.bookPage.room(p.link, bookingsPerPage, now); !ok {
		return tooMany("This page takes no more bookings today. Try again tomorrow.", after)
	}
	return nil
}

func (p *pageLimits) count(b *Bookings, now time.Time) {
	b.bookMail.count(p.email, 24*time.Hour, now)
	b.bookPage.count(p.link, 24*time.Hour, now)
}

// bookingErr maps a booking's failure; a taken time says only that it is taken.
func bookingErr(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, calendar.ErrTaken):
		return huma.Error409Conflict("That time is not free any more. Pick another one.")
	case errors.Is(err, errFull):
		return huma.Error429TooManyRequests("This page takes no more bookings for now.")
	}
	return apiErr(ctx, err)
}

type clientIPKey struct{}

// public marks an operation that answers without signing in: the booking page and its API.
var public = map[string]any{"public": true}

func isPublic(ctx huma.Context) bool { return ctx.Operation().Metadata["public"] == true }

// withClientIP keeps the caller for the abuse limits: the peer of the connection, an IPv6 address by
// its /64, the block one subscriber gets, so its addresses count as one. The install keeps the
// visitor's address up to fluyo serve (externalTrafficPolicy: Local, docs/deploy.md).
// shortcut: behind a proxy every visitor shares the proxy's address; read a forwarded header from a configured trusted proxy once the deployment puts one in front (#19).
func withClientIP(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	next(huma.WithValue(ctx, clientIPKey{}, clientKey(r.RemoteAddr)))
}

// clientKey is the limit key of a remote address: an IPv4 address, or an IPv6 address's /64.
func clientKey(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

func tooMany(msg string, after time.Duration) error {
	return huma.ErrorWithHeaders(huma.Error429TooManyRequests(msg), http.Header{"Retry-After": {strconv.Itoa(max(1, int(after.Seconds()+0.5)))}})
}

func registerBooking(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }
	tok := func(ctx context.Context) string { return ctx.Value(tokenKey{}).(string) }
	// own is the page as the person saved it; settingsOf as it applies, cut to the policy.
	own := func(s audit.Setting) calendar.Booking {
		if s.Booking == nil {
			return calendar.DefaultBooking()
		}
		return *s.Booking
	}
	settingsOf := func(person string) (calendar.Booking, audit.Setting) {
		s := c.setting(person)
		return c.policy().Apply(own(s)), s
	}
	show := func(ctx context.Context) *struct{ Body calendar.BookingPage } {
		b, s := settingsOf(me(ctx))
		o := own(s)
		out := &struct{ Body calendar.BookingPage }{}
		out.Body.Booking, out.Body.Name, out.Body.Policy = b, s.BookingName, c.policy()
		out.Body.Own = calendar.Limits{Ahead: o.Ahead, Notice: o.Notice}
		out.Body.Ready = c.Bookings != nil && c.Bookings.Key(me(ctx)) != ""
		out.Body.Link = c.bookingURL(ctx, me(ctx))
		return out
	}
	need := func() error {
		if c.Bookings == nil || c.Calendar == nil {
			return huma.Error501NotImplemented("booking pages are not served here")
		}
		return nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "get-settings-booking", Method: http.MethodGet, Path: "/api/v1/settings/booking", Middlewares: huma.Middlewares{withOrigin},
		Summary: "Your booking page: the hours, lengths and limits it offers, and its link", Tags: []string{"Booking"},
		Description: "Without a saved page: the defaults (weekdays 09:00 to 12:00 and 13:00 to 17:00, 30 minutes, off).",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body calendar.BookingPage }, error) {
		return show(ctx), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "put-settings-booking", Method: http.MethodPut, Path: "/api/v1/settings/booking", Middlewares: huma.Middlewares{withOrigin},
		Summary: "Set up your booking page", Tags: []string{"Booking"},
		Description: "Replaces the page's settings. Visitors book inside the hours, where your calendar is free with the buffers around " +
			"it, at least noticeMinutes from now and within aheadDays; each booking lands in your calendar and the visitor gets an " +
			"invitation. The first time the page is turned on, that save comes from the web app (session cookie): fluyo serve then " +
			"creates a Stalwart API key for your account that may only read your calendars and busy time and create events with their invitations, " +
			"so it books while you are away; that is its own audit entry, create-booking-key. Before that key exists, turning the page " +
			"on with a token answers 409; a web session from before booking pages answers 403 and signs in again. The link stays the " +
			"same across saves; new-booking-link gives the page a new one. Send aheadDays and noticeMinutes from own back unless you change " +
			"them: the values that apply may be cut by your organisation's policy. While the policy does not allow booking links the " +
			"page can still be saved, on or off, and turning it on makes its key as always; it stays off until links are allowed.",
	}, func(ctx context.Context, in *struct{ Body calendar.Booking }) (*struct{ Body calendar.BookingPage }, error) {
		if err := need(); err != nil {
			return nil, err
		}
		b := in.Body
		b.Title = strings.TrimSpace(b.Title)
		if err := b.Validate(); err != nil {
			return nil, apiErr(ctx, err)
		}
		user := me(ctx)
		// The key is made whatever the policy says: only this web session can make it, and the policy
		// alone decides whether the page answers (bookingURL and the public lookup).
		if b.On {
			if err := bookingKey(ctx, c, user); err != nil {
				return nil, err
			}
		}
		s := c.setting(user)
		s.Booking = &b
		if s.BookingLink == "" {
			s.BookingLink = newLink()
		}
		s.BookingName = bookingName(ctx, c, user, tok(ctx))
		if err := c.put(user, s); err != nil {
			return nil, err
		}
		return show(ctx), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "new-booking-link", Method: http.MethodPost, Path: "/api/v1/settings/booking/link", Middlewares: huma.Middlewares{withOrigin},
		Summary: "Give your booking page a new link", Tags: []string{"Booking"},
		Description: "Replaces the page's link with a new unguessable one, for a link that draws abuse. The old link answers 404 from " +
			"then on, also in mail already sent; the {booking} field of your signature carries the new one. Bookings made stay.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body calendar.BookingPage }, error) {
		if err := need(); err != nil {
			return nil, err
		}
		user := me(ctx)
		s := c.setting(user)
		s.BookingLink = newLink()
		if err := c.put(user, s); err != nil {
			return nil, err
		}
		return show(ctx), nil
	})

	slotsOut := func(ctx context.Context, host string, cal Calendar, minutes int, after, before time.Time) (*struct{ Body calendar.Offers }, error) {
		b, s := settingsOf(host)
		if minutes == 0 {
			minutes = b.Lengths[0]
		}
		if !b.Offers(minutes) {
			return nil, huma.Error400BadRequest("the page offers " + lengths(b.Lengths) + " minutes")
		}
		now := c.Bookings.Now()
		from, to, until := slotRange(b, after, before, now)
		out := &struct{ Body calendar.Offers }{Body: calendar.Offers{Name: s.BookingName, Title: b.Title, TimeZone: b.TimeZone, Lengths: b.Lengths, Minutes: minutes, Until: until, Slots: []calendar.Period{}}}
		if !to.After(from) {
			return out, nil
		}
		length := time.Duration(minutes) * time.Minute
		busy, err := cal.Busy(ctx, from.Add(-time.Duration(b.Before)*time.Minute), to.Add(length+time.Duration(b.After)*time.Minute))
		if err != nil {
			return nil, err
		}
		out.Body.Slots = b.Slots(busy, c.Bookings.starts(host, now), length, from, to, now)
		return out, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-booking-slots", Method: http.MethodGet, Path: calPrefix + "/booking/slots",
		Summary: "List the times your booking page offers", Tags: []string{"Booking"},
		Description: "The free times your booking page offers now, by its rules, as a visitor sees them; your agent can offer these to " +
			"someone. Works while the page is off too. Changes nothing.",
	}, func(ctx context.Context, in *SlotQuery) (*struct{ Body calendar.Offers }, error) {
		if err := need(); err != nil {
			return nil, err
		}
		out, err := slotsOut(ctx, me(ctx), c.Calendar(tok(ctx)), in.Minutes, in.After, in.Before)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-booking", Method: http.MethodPost, Path: calPrefix + "/booking", DefaultStatus: http.StatusCreated,
		Summary: "Book a time on your booking page for someone", Tags: []string{"Booking"},
		Description: "Books a time for the person named, by the same rules as your booking page: they get an invitation by mail. " +
			"For your agent accepting a time someone picked. Works while the page is off too. A time that is not free answers 409.",
	}, func(ctx context.Context, in *struct{ Body calendar.BookRequest }) (*struct{ Body calendar.Booked }, error) {
		if err := need(); err != nil {
			return nil, err
		}
		target(ctx, strings.ToLower(strings.TrimSpace(in.Body.Email)), in.Body.Start.UTC().Format(time.RFC3339))
		b, _ := settingsOf(me(ctx))
		e, _ := ctx.Value(entryKey{}).(audit.Entry)
		by := e.Client
		if ctx.Value(cookieKey{}) != nil {
			by = "web"
		}
		ev, err := c.book(ctx, me(ctx), b, c.Calendar(tok(ctx)), in.Body, e.Agent, by, nil)
		if err != nil {
			return nil, bookingErr(ctx, err)
		}
		target(ctx, ev.ID)
		return &struct{ Body calendar.Booked }{calendar.Booked{Start: ev.Start, End: ev.End, Email: strings.ToLower(strings.TrimSpace(in.Body.Email)), Title: ev.Title, Event: ev.ID}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-bookings", Method: http.MethodGet, Path: calPrefix + "/bookings",
		Summary: "List what was booked through your booking page", Tags: []string{"Booking"},
		Description: "Bookings from the page, the API and agents, coming ones and those of the last 30 days, by start.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []calendar.Made `json:"items" doc:"By start"`
		}
	}, error) {
		if err := need(); err != nil {
			return nil, err
		}
		out := &struct {
			Body struct {
				Items []calendar.Made `json:"items" doc:"By start"`
			}
		}{}
		out.Body.Items = c.Bookings.List(me(ctx), c.Bookings.Now().Add(-keepMade))
		return out, nil
	})

	// The public page and its API: no sign-in, so no auditor; book-slot writes its own entry.
	host := func(link string) (string, calendar.Booking, string, error) {
		if c.Bookings == nil || c.Calendar == nil || c.Settings == nil {
			return "", calendar.Booking{}, "", huma.Error404NotFound("No booking page here.")
		}
		person, s, ok := c.Settings.ByBookingLink(link)
		key := c.Bookings.Key(person)
		if !ok || s.Booking == nil || !s.Booking.On || key == "" || !c.policy().Allowed {
			return "", calendar.Booking{}, "", huma.Error404NotFound("No booking page here.")
		}
		return person, c.policy().Apply(*s.Booking), key, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "get-booking-page", Method: http.MethodGet, Path: "/api/v1/book/{link}", Metadata: public,
		Security: []map[string][]string{}, Middlewares: huma.Middlewares{withClientIP},
		Summary: "A booking page's free times, without signing in", Tags: []string{"Booking"},
		Description: "The free times a person's booking page offers, for one of its lengths, start and end only: the page shows free or " +
			"taken and nothing of the calendar. Anyone with the link may call it, a person's browser or an outside agent; at most " +
			strconv.Itoa(viewsPerIP) + " calls per address per 10 minutes. An unknown link, or a page that is off, answers 404.",
	}, func(ctx context.Context, in *struct {
		Link string `path:"link" maxLength:"64" doc:"The page's link, the last part of its URL"`
		SlotQuery
	}) (*struct{ Body calendar.Offers }, error) {
		if c.Bookings == nil {
			return nil, huma.Error404NotFound("No booking page here.")
		}
		now := c.Bookings.Now()
		ip, _ := ctx.Value(clientIPKey{}).(string)
		if ok, after := c.Bookings.viewIP.allow(ip, viewsPerIP, 10*time.Minute, now); !ok {
			return nil, tooMany("Too many requests from your address. Try again in a few minutes.", after)
		}
		person, _, key, err := host(in.Link)
		if err != nil {
			return nil, err
		}
		// Counted once the page is known, so random links add no keys.
		if ok, after := c.Bookings.viewPage.allow(in.Link, viewsPerPage, time.Hour, now); !ok {
			return nil, tooMany("This page is busy. Try again in a while.", after)
		}
		var out *struct{ Body calendar.Offers }
		err = withBookingKey(c, person, func() (err error) {
			out, err = slotsOut(ctx, person, c.Calendar(key), in.Minutes, in.After, in.Before)
			return err
		})
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out.Body.Styles = c.styles(person, "/api/v1/book/"+in.Link+"/style.css")
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "book-slot", Method: http.MethodPost, Path: "/api/v1/book/{link}", DefaultStatus: http.StatusCreated, Metadata: public,
		Security: []map[string][]string{}, Middlewares: huma.Middlewares{withClientIP},
		Summary: "Book a time on a booking page, without signing in", Tags: []string{"Booking"},
		Description: "Books one of the page's free times: it lands in the host's calendar and the address given gets an invitation by mail. " +
			"An outside agent books here for its person with the same rules as the page, and names itself in agent. A time that is no longer " +
			"free answers 409, and says nothing more. Limits: " + strconv.Itoa(bookingsPerIP) + " attempts per address per hour, " +
			strconv.Itoa(bookingsPerMail) + " bookings per guest address and " + strconv.Itoa(bookingsPerPage) + " per page per day, " +
			"counting only bookings that went through; " +
			"beyond them 429 with Retry-After. Every attempt is in the host's audit log as book-slot.",
	}, func(ctx context.Context, in *struct {
		Link string `path:"link" maxLength:"64" doc:"The page's link, the last part of its URL"`
		Body struct {
			calendar.BookRequest
			Agent string `json:"agent,omitempty" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"The agent booking for the person, as it names itself, such as Assistant of Okafor Studio; the host sees it"`
		}
	}) (*struct{ Body calendar.Booked }, error) {
		if c.Bookings == nil {
			return nil, huma.Error404NotFound("No booking page here.")
		}
		if err := c.Log.Err(); err != nil {
			return nil, huma.Error503ServiceUnavailable("audit log unavailable") // a booking is never missing from the record
		}
		now := c.Bookings.Now()
		ip, _ := ctx.Value(clientIPKey{}).(string)
		if ok, after := c.Bookings.bookIP.allow(ip, bookingsPerIP, time.Hour, now); !ok {
			return nil, tooMany("Too many bookings from your address. Try again later.", after)
		}
		person, b, key, err := host(in.Link)
		if err != nil {
			return nil, err
		}
		email := strings.ToLower(strings.TrimSpace(in.Body.Email))
		e := audit.Entry{Time: now.UTC(), Actor: person, Agent: in.Body.Agent, Client: "booking", Operation: "book-slot",
			Targets: []string{email, in.Body.Start.UTC().Format(time.RFC3339)}, RequestID: requestID(ctx)}
		defer func() {
			if err := c.Log.Append(e); err != nil {
				raw, _ := json.Marshal(e)
				slog.Error("AUDIT ENTRY NOT WRITTEN", "err", err, "entry", string(raw))
			}
		}()
		fail := func(err error) (*struct{ Body calendar.Booked }, error) {
			var se huma.StatusError
			e.Status = http.StatusBadGateway
			if errors.As(err, &se) {
				e.Status = se.GetStatus()
			}
			return nil, err
		}
		if in.Body.Agent != "" && !c.policy().Agents {
			return fail(errNoAgents())
		}
		if err := in.Body.Check(b); err != nil {
			return fail(apiErr(ctx, err))
		}
		// The guest address and page limits guard the invitations, so book counts them for bookings
		// that went through; a refused or taken attempt counts only against the caller's address above.
		// withKey tries again only on a refusal before the event is made: once made, it is booked.
		var ev calendar.Event
		err = withBookingKey(c, person, func() (err error) {
			ev, err = c.book(ctx, person, b, c.Calendar(key), in.Body.BookRequest, in.Body.Agent, "page", &pageLimits{link: in.Link, email: email})
			return err
		})
		if err != nil {
			return fail(bookingErr(ctx, err))
		}
		e.Status, e.Targets = http.StatusCreated, append([]string{ev.ID}, e.Targets...)
		return &struct{ Body calendar.Booked }{calendar.Booked{Start: ev.Start, End: ev.End, Email: email, Title: ev.Title}}, nil
	})
}

// withBookingKey runs f with person's booking key; when Stalwart refuses the key it tries once more,
// so a short outage of Stalwart's sign-in does not turn the page off. Refused twice, the key is
// dropped and the page and offers answer 404 until the host turns the page on in the web app again,
// which destroys the old key.
func withBookingKey(c Config, person string, f func() error) error {
	err := f()
	if !errors.Is(err, jmap.ErrUnauthorized) {
		return err
	}
	if err = f(); !errors.Is(err, jmap.ErrUnauthorized) {
		return err
	}
	slog.Warn("bookings: Stalwart refused the booking key twice; the page is off until its host turns it on in the web app again", "host", person)
	c.Bookings.drop(person)
	return huma.Error404NotFound("No booking page here.")
}

// SlotQuery is the query of a slot list. Exported, because huma reads the query parameters of an
// embedded struct only when the struct type itself is exported.
type SlotQuery struct {
	Minutes int       `query:"minutes" minimum:"0" maximum:"480" doc:"Meeting length in minutes, one the page offers; default its first"`
	After   time.Time `query:"after" doc:"Only slots starting at or after this time (RFC 3339); default now"`
	Before  time.Time `query:"before" doc:"Only slots starting before this time (RFC 3339); default the page's reach, at most 62 days after after"`
}

func lengths(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

// bookingKey creates host's booking key when the page is first turned on, with the web session's
// token, and writes that as an audit entry of its own (create-booking-key). Before the key exists,
// turning the page on with a token from the CLI or an agent is a 409; a web session from before
// booking pages is a 403, and the web app asks the person to sign in again.
func bookingKey(ctx context.Context, c Config, host string) error {
	web := ctx.Value(cookieKey{}) != nil
	e, _ := ctx.Value(entryKey{}).(audit.Entry)
	created, err := c.Bookings.Ensure(host, func() (string, error) {
		if !web {
			return "", errWebFirst
		}
		return c.Calendar(ctx.Value(tokenKey{}).(string)).BookingKey(ctx)
	})
	if errors.Is(err, errWebFirst) {
		return huma.Error409Conflict("Turn your booking page on in the web app first; after that it can be changed here too.")
	}
	if !created && err == nil {
		return nil
	}
	e.Time, e.Operation, e.Targets, e.Status = time.Now().UTC(), "create-booking-key", nil, http.StatusCreated
	switch {
	case errors.Is(err, calendar.ErrForbidden):
		e.Status, err = http.StatusForbidden, huma.Error403Forbidden("Sign in again to turn on your booking page.")
	case err != nil:
		e.Status = http.StatusBadGateway
	}
	if aerr := c.Log.Append(e); aerr != nil {
		raw, _ := json.Marshal(e)
		slog.Error("AUDIT ENTRY NOT WRITTEN", "err", aerr, "entry", string(raw))
	}
	if e.Status == http.StatusBadGateway {
		return apiErr(ctx, err)
	}
	return err
}
