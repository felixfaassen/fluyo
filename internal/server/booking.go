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
// busy time and create events with their invitations (calendar.BookingKey), and the bookings made
// through each page, for the daily cap, the cap on open bookings and the host's list. Both live in
// one file on the data volume (mode 0600, written atomically), so a restart keeps them. The key is
// apart from the scheduler's, so the scheduler's key stays unable to send.
type Bookings struct {
	Path string
	Now  func() time.Time

	mu       sync.Mutex
	keys     map[string]string          // host → key; never logged
	made     map[string][]calendar.Made // host → bookings, by start
	hosts    map[string]*sync.Mutex
	creating sync.Mutex // one key creation at a time, so two first saves make one key
	limits   limiter
}

// keepMade is how long a past booking stays in the host's list.
const keepMade = 30 * 24 * time.Hour

type bookingsFile struct {
	Keys map[string]string          `json:"keys"`
	Made map[string][]calendar.Made `json:"made"`
}

// OpenBookings reads the bookings file; a missing file holds nothing.
func OpenBookings(path string, now func() time.Time) (*Bookings, error) {
	b := &Bookings{Path: path, Now: now, keys: map[string]string{}, made: map[string][]calendar.Made{}, hosts: map[string]*sync.Mutex{}}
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
	return b, nil
}

// save writes the file to a temporary one and renames it over Path; mu is held.
func (b *Bookings) save() error {
	raw, _ := json.Marshal(bookingsFile{Keys: b.keys, Made: b.made})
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

// limiter counts events per key in fixed windows; it lives in memory, so a restart resets it.
type limiter struct {
	mu sync.Mutex
	at map[string]window
}

type window struct {
	n     int
	reset time.Time
}

// allow counts one event for key and reports whether it is within n per period; when not, how
// long until the window resets.
func (l *limiter) allow(key string, n int, per time.Duration, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.at == nil {
		l.at = map[string]window{}
	}
	if len(l.at) > 100_000 {
		for k, w := range l.at {
			if !now.Before(w.reset) {
				delete(l.at, k)
			}
		}
	}
	w := l.at[key]
	if !now.Before(w.reset) {
		w = window{reset: now.Add(per)}
	}
	if w.n >= n {
		return false, w.reset.Sub(now)
	}
	w.n++
	l.at[key] = w
	return true, 0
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
	if s.Booking == nil || !s.Booking.On || s.BookingLink == "" || c.Bookings == nil || c.Bookings.Key(person) == "" {
		return ""
	}
	if o := c.publicURL(ctx); o != "" {
		return o + "/book/" + s.BookingLink
	}
	return ""
}

// slotRange reads the range of a slot list: after defaults to now, before to the page's reach, at
// most 62 days per call.
func slotRange(b calendar.Booking, after, before, now time.Time) (time.Time, time.Time, time.Time) {
	tz, _ := time.LoadLocation(b.TimeZone)
	if tz == nil {
		tz = time.UTC
	}
	until := now.In(tz).AddDate(0, 0, b.Ahead)
	if after.IsZero() || after.Before(now) {
		after = now
	}
	if before.IsZero() || before.After(until) {
		before = until
	}
	if before.Sub(after) > 62*24*time.Hour {
		before = after.Add(62 * 24 * time.Hour)
	}
	return after, before, until
}

// errFull: the host has as many open bookings as a page may hold.
var errFull = errors.New("too many open bookings")

// book books r for host with cal, which acts as host (their token, or the booking key), under the
// host's lock, and stores it.
func (c Config) book(ctx context.Context, host string, b calendar.Booking, cal Calendar, r calendar.BookRequest, via, by string) (calendar.Event, error) {
	l := c.Bookings.lock(host)
	l.Lock()
	defer l.Unlock()
	now := c.Bookings.Now()
	if len(c.Bookings.List(host, now)) >= maxOpen {
		return calendar.Event{}, errFull
	}
	ev, err := cal.Book(ctx, b, r, c.Bookings.starts(host, now), now)
	if err != nil {
		return ev, err
	}
	c.Bookings.add(host, calendar.Made{Event: ev.ID, Start: ev.Start, End: ev.End, Name: strings.TrimSpace(r.Name), Email: strings.ToLower(strings.TrimSpace(r.Email)), Via: via, By: by, At: now})
	return ev, nil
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

// withClientIP keeps the caller's address for the abuse limits: the peer of the connection.
// shortcut: behind a proxy every visitor shares its address, and the per-page limits carry the load; trust X-Forwarded-For once the deployment puts a known proxy in front.
func withClientIP(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	next(huma.WithValue(ctx, clientIPKey{}, ip))
}

func tooMany(msg string, after time.Duration) error {
	return huma.ErrorWithHeaders(huma.Error429TooManyRequests(msg), http.Header{"Retry-After": {strconv.Itoa(max(1, int(after.Seconds()+0.5)))}})
}

func registerBooking(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }
	tok := func(ctx context.Context) string { return ctx.Value(tokenKey{}).(string) }
	settingsOf := func(person string) (calendar.Booking, audit.Setting) {
		s := c.setting(person)
		if s.Booking == nil {
			return calendar.DefaultBooking(), s
		}
		return *s.Booking, s
	}
	show := func(ctx context.Context) *struct{ Body calendar.BookingPage } {
		b, s := settingsOf(me(ctx))
		out := &struct{ Body calendar.BookingPage }{}
		out.Body.Booking, out.Body.Name = b, s.BookingName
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
			"creates a Stalwart API key for your account that may only read your busy time and create events with their invitations, " +
			"so it books while you are away; that is its own audit entry, create-booking-key. Before that key exists, turning the page " +
			"on with a token answers 409; a web session from before booking pages answers 403 and signs in again. The link stays the " +
			"same across saves.",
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
		s.BookingName = s.Name
		if s.BookingName == "" {
			if id, err := c.Open(tok(ctx)).Me(ctx); err == nil {
				s.BookingName = id.Name
			}
		}
		if s.BookingName == "" {
			s.BookingName, _, _ = strings.Cut(user, "@")
		}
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
	}, func(ctx context.Context, in *slotQuery) (*struct{ Body calendar.Offers }, error) {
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
		ev, err := c.book(ctx, me(ctx), b, c.Calendar(tok(ctx)), in.Body, e.Agent, by)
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
		if !ok || s.Booking == nil || !s.Booking.On || key == "" {
			return "", calendar.Booking{}, "", huma.Error404NotFound("No booking page here.")
		}
		return person, *s.Booking, key, nil
	}
	// refused turns a key Stalwart no longer accepts into a page that is off, and drops the key.
	refused := func(person string, err error) error {
		if errors.Is(err, jmap.ErrUnauthorized) {
			slog.Warn("bookings: Stalwart refused the booking key; the page is off until its host turns it on in the web app again", "host", person)
			c.Bookings.drop(person)
			return huma.Error404NotFound("No booking page here.")
		}
		return err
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
		slotQuery
	}) (*struct{ Body calendar.Offers }, error) {
		if c.Bookings != nil {
			now := c.Bookings.Now()
			ip, _ := ctx.Value(clientIPKey{}).(string)
			if ok, after := c.Bookings.limits.allow("view-ip:"+ip, viewsPerIP, 10*time.Minute, now); !ok {
				return nil, tooMany("Too many requests from your address. Try again in a few minutes.", after)
			}
			if ok, after := c.Bookings.limits.allow("view-page:"+in.Link, viewsPerPage, time.Hour, now); !ok {
				return nil, tooMany("This page is busy. Try again in a while.", after)
			}
		}
		person, _, key, err := host(in.Link)
		if err != nil {
			return nil, err
		}
		out, err := slotsOut(ctx, person, c.Calendar(key), in.Minutes, in.After, in.Before)
		if err != nil {
			return nil, apiErr(ctx, refused(person, err))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "book-slot", Method: http.MethodPost, Path: "/api/v1/book/{link}", DefaultStatus: http.StatusCreated, Metadata: public,
		Security: []map[string][]string{}, Middlewares: huma.Middlewares{withClientIP},
		Summary: "Book a time on a booking page, without signing in", Tags: []string{"Booking"},
		Description: "Books one of the page's free times: it lands in the host's calendar and the address given gets an invitation by mail. " +
			"An outside agent books here for its person with the same rules as the page, and names itself in agent. A time that is no longer " +
			"free answers 409, and says nothing more. Limits: " + strconv.Itoa(bookingsPerIP) + " attempts per address per hour, " +
			strconv.Itoa(bookingsPerMail) + " bookings per guest address and " + strconv.Itoa(bookingsPerPage) + " per page per day; " +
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
		if ok, after := c.Bookings.limits.allow("book-ip:"+ip, bookingsPerIP, time.Hour, now); !ok {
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
		if err := in.Body.Check(b); err != nil {
			return fail(apiErr(ctx, err))
		}
		if ok, after := c.Bookings.limits.allow("book-mail:"+email, bookingsPerMail, 24*time.Hour, now); !ok {
			return fail(tooMany("This address has booked enough for today. Try again tomorrow.", after))
		}
		if ok, after := c.Bookings.limits.allow("book-page:"+in.Link, bookingsPerPage, 24*time.Hour, now); !ok {
			return fail(tooMany("This page takes no more bookings today. Try again tomorrow.", after))
		}
		ev, err := c.book(ctx, person, b, c.Calendar(key), in.Body.BookRequest, in.Body.Agent, "page")
		if err != nil {
			return fail(bookingErr(ctx, refused(person, err)))
		}
		e.Status, e.Targets = http.StatusCreated, append([]string{ev.ID}, e.Targets...)
		return &struct{ Body calendar.Booked }{calendar.Booked{Start: ev.Start, End: ev.End, Email: email, Title: ev.Title}}, nil
	})
}

// slotQuery is the query of a slot list; exported fields because huma reads them.
type slotQuery struct {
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
