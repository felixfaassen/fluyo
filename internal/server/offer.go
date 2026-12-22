package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// maxOffers is the most offers of times that have not ended one person holds; an offer ends with the day of its
// last option, so only a flood of offers reaches it.
const maxOffers = 200

// Offer returns the offer with link.
func (b *Bookings) Offer(link string) (calendar.Offer, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.offers[link]
	return o, ok
}

// addOffer stores o, dropping the offers that ended; false when its host holds maxOffers that have not ended.
func (b *Bookings) addOffer(o calendar.Offer) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for k, x := range b.offers {
		switch {
		case !x.Expires().After(o.Created):
			delete(b.offers, k)
		case x.Host == o.Host:
			n++
		}
	}
	if n >= maxOffers {
		return false, nil
	}
	b.offers[o.Link] = o
	if err := b.save(); err != nil {
		delete(b.offers, o.Link)
		return false, err
	}
	return true, nil
}

// closeOffer marks the offer with link booked at start, which releases its other options.
func (b *Bookings) closeOffer(link string, start time.Time, event string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.offers[link]
	if !ok {
		return
	}
	o.Booked, o.Event = start, event
	b.offers[link] = o
	if err := b.save(); err != nil {
		// The event is in the calendar and in the audit log; until a restart the offer reads closed.
		slog.Error("bookings: closing an offer", "host", o.Host, "err", err)
	}
}

// offerLink finds the offers in a mail's text: the link of each option URL.
var offerLink = regexp.MustCompile(`/t/([a-z2-7]{26})/[0-9]+`)

// withOffers gives d the HTML of each offer of times its text carries, of the sender's own: sent
// through Fluyo, the mail's HTML part shows the block as buttons where the text has it as written.
// A block the person edited stays as they wrote it. While the policy does not allow booking links
// the text stays as written, without buttons that would lead to a 404.
func withOffers(ctx context.Context, c Config, d mail.Draft) mail.Draft {
	if c.Bookings == nil || !c.policy().Allowed {
		return d
	}
	user := ctx.Value(identityKey{}).(Identity).User
	var seen []string
	for _, m := range offerLink.FindAllStringSubmatch(d.Text, -1) {
		if slices.Contains(seen, m[1]) {
			continue
		}
		seen = append(seen, m[1])
		o, ok := c.Bookings.Offer(m[1])
		if !ok || o.Host != user {
			continue
		}
		if text, htm := o.Block(); strings.Contains(strings.ReplaceAll(d.Text, "\r\n", "\n"), text) {
			d.Blocks = append(d.Blocks, mail.Block{Text: text, HTML: htm})
		}
	}
	return d
}

// bookingName is the name person's booking page and offers show: their signature's name, else their
// mail identity's, else the part of their address before the @.
func bookingName(ctx context.Context, c Config, person, token string) string {
	if n := c.setting(person).Name; n != "" {
		return n
	}
	if id, err := c.Open(token).Me(ctx); err == nil && id.Name != "" {
		return id.Name
	}
	n, _, _ := strings.Cut(person, "@")
	return n
}

func registerOffers(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }
	need := func() error {
		if c.Bookings == nil || c.Calendar == nil {
			return huma.Error501NotImplemented("offers of times are not served here")
		}
		return nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "offer-times", Method: http.MethodPost, Path: calPrefix + "/offers", DefaultStatus: http.StatusCreated, Middlewares: huma.Middlewares{withOrigin},
		Summary: "Offer a few times in a mail", Tags: []string{"Booking"},
		Description: "Makes an offer of up to " + strconv.Itoa(calendar.MaxOptions) + " fixed times of one length (15, 30, 45 or 60 " +
			"minutes) under an unguessable link of its own, for one mail, and returns the block to put in it: text with one link per " +
			"time, and the same as HTML. Put text in the mail's text as it is: sent through Fluyo the mail shows it as buttons. One " +
			"click on a time opens the booking page with that time chosen; the recipient confirms their name and address, the event " +
			"lands in your calendar and they get an invitation. The first time booked releases the others. The times hold nothing in " +
			"your calendar until then, and a time that is no longer free cannot be booked. The links work until the end of the day of " +
			"the last time. Needs your booking key, which turning your booking page on in the web app makes once (the web app makes " +
			"it here too); before that a token answers 409.",
	}, func(ctx context.Context, in *struct{ Body calendar.OfferRequest }) (*struct{ Body calendar.OfferMade }, error) {
		if err := need(); err != nil {
			return nil, err
		}
		pol := c.policy()
		if !pol.Allowed {
			return nil, errLinksOff()
		}
		user, tok := me(ctx), ctx.Value(tokenKey{}).(string)
		r := in.Body
		s := c.setting(user)
		if r.TimeZone == "" && s.Booking != nil {
			r.TimeZone = s.Booking.TimeZone
		}
		r.TimeZone = cmp.Or(r.TimeZone, calendar.DefaultTimeZone)
		now := c.Bookings.Now()
		if err := r.Check(now); err != nil {
			return nil, apiErr(ctx, err)
		}
		if err := pol.CheckStarts(r.Starts, now); err != nil {
			return nil, apiErr(ctx, err)
		}
		if err := bookingKey(ctx, c, user); err != nil {
			return nil, err
		}
		base := c.publicURL(ctx)
		if base == "" {
			return nil, huma.Error501NotImplemented("fluyo serve does not know its public address; start it with --public-url")
		}
		starts := slices.Clone(r.Starts)
		for i := range starts {
			starts[i] = starts[i].UTC()
		}
		slices.SortFunc(starts, time.Time.Compare)
		name := bookingName(ctx, c, user, tok)
		o := calendar.Offer{
			Link: newLink(), Host: user, Name: name, Base: base, Title: cmp.Or(strings.TrimSpace(r.Title), calendar.OfferTitle(r.Minutes, name)),
			Subject: strings.TrimSpace(r.Subject), TimeZone: r.TimeZone, Minutes: r.Minutes, Options: starts, Created: now,
			Guest: calendar.Guest{Name: strings.TrimSpace(r.Guest.Name), Email: strings.ToLower(strings.TrimSpace(r.Guest.Email))},
		}
		ok, err := c.Bookings.addOffer(o)
		if err != nil {
			slog.Error("bookings: storing an offer", "err", err)
			return nil, huma.Error500InternalServerError("offer not saved")
		}
		if !ok {
			return nil, huma.Error429TooManyRequests("You have " + strconv.Itoa(maxOffers) + " offers of times that have not ended yet. Wait until some have ended.")
		}
		target(ctx, o.Link)
		return &struct{ Body calendar.OfferMade }{o.Made()}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-offer", Method: http.MethodGet, Path: calPrefix + "/offers/{link}",
		Summary: "Read an offer of times you made", Tags: []string{"Booking"},
		Description: "The block of an offer you made, as offer-times gave it, and the time booked once someone booked one. An offer " +
			"of someone else, or one that ended, is not found.",
	}, func(ctx context.Context, in *struct {
		Link string `path:"link" maxLength:"64" doc:"The offer's link"`
	}) (*struct{ Body calendar.OfferMade }, error) {
		if err := need(); err != nil {
			return nil, err
		}
		o, ok := c.Bookings.Offer(in.Link)
		if !ok || o.Host != me(ctx) || !c.Bookings.Now().Before(o.Expires()) {
			return nil, huma.Error404NotFound("no such offer")
		}
		return &struct{ Body calendar.OfferMade }{o.Made()}, nil
	})

	// The public page of an offer and its API: no sign-in, so no auditor; book-offer writes its own entry.
	open := func(link string) (calendar.Offer, string, error) {
		if c.Bookings == nil || c.Calendar == nil {
			return calendar.Offer{}, "", huma.Error404NotFound("No such times here.")
		}
		o, ok := c.Bookings.Offer(link)
		key := c.Bookings.Key(o.Host)
		if !ok || key == "" || !c.policy().Allowed {
			return calendar.Offer{}, "", huma.Error404NotFound("No such times here.")
		}
		if !c.Bookings.Now().Before(o.Expires()) {
			return calendar.Offer{}, "", huma.NewError(http.StatusGone, "These times have passed.")
		}
		return o, key, nil
	}
	page := func(ctx context.Context, o calendar.Offer, cal Calendar) (calendar.OfferPage, error) {
		now := c.Bookings.Now()
		if !o.Booked.IsZero() {
			return o.Page(c.policy(), nil, now), nil
		}
		busy, err := cal.Busy(ctx, o.Options[0], o.Options[len(o.Options)-1].Add(o.Length()))
		if err != nil {
			return calendar.OfferPage{}, err
		}
		return o.Page(c.policy(), busy, now), nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "get-offer", Method: http.MethodGet, Path: "/api/v1/offer/{link}", Metadata: public,
		Security: []map[string][]string{}, Middlewares: huma.Middlewares{withClientIP},
		Summary: "The times offered in a mail, without signing in", Tags: []string{"Booking"},
		Description: "The times a person offered in one mail, each free or taken and nothing more of their calendar; booked is true once " +
			"one was booked, after which the others are taken. Anyone with the link may call it, a person's browser or an outside agent; " +
			"at most " + strconv.Itoa(viewsPerIP) + " calls per address per 10 minutes. An unknown link answers 404, one whose last day has passed 410.",
	}, func(ctx context.Context, in *struct {
		Link string `path:"link" maxLength:"64" doc:"The offer's link, the part after /t/ in each time's URL"`
	}) (*struct{ Body calendar.OfferPage }, error) {
		if c.Bookings == nil {
			return nil, huma.Error404NotFound("No such times here.")
		}
		now := c.Bookings.Now()
		ip, _ := ctx.Value(clientIPKey{}).(string)
		if ok, after := c.Bookings.viewIP.allow(ip, viewsPerIP, 10*time.Minute, now); !ok {
			return nil, tooMany("Too many requests from your address. Try again in a few minutes.", after)
		}
		o, key, err := open(in.Link)
		if err != nil {
			return nil, err
		}
		if ok, after := c.Bookings.viewPage.allow(in.Link, viewsPerPage, time.Hour, now); !ok {
			return nil, tooMany("This page is busy. Try again in a while.", after)
		}
		var out calendar.OfferPage
		err = withBookingKey(c, o.Host, func() (err error) {
			out, err = page(ctx, o, c.Calendar(key))
			return err
		})
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out.Styles = c.styles(o.Host, "/api/v1/offer/"+in.Link+"/style.css")
		return &struct{ Body calendar.OfferPage }{out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "book-offer", Method: http.MethodPost, Path: "/api/v1/offer/{link}", DefaultStatus: http.StatusCreated, Metadata: public,
		Security: []map[string][]string{}, Middlewares: huma.Middlewares{withClientIP},
		Summary: "Book one of the times offered in a mail, without signing in", Tags: []string{"Booking"},
		Description: "Books one of the offered times: it lands in the host's calendar, the address given gets an invitation by mail, and " +
			"the other times of the offer are released. An outside agent books here for its person with the same rules as the page, and " +
			"names itself in agent. A time that is no longer free, or an offer already booked, answers 409 and says nothing more; get-offer " +
			"then lists what is still free. The same limits as a booking page: " + strconv.Itoa(bookingsPerIP) + " attempts per address per " +
			"hour and " + strconv.Itoa(bookingsPerMail) + " bookings per guest address per day, beyond them 429 with Retry-After. Every " +
			"attempt is in the host's audit log as book-offer.",
	}, func(ctx context.Context, in *struct {
		Link string `path:"link" maxLength:"64" doc:"The offer's link, the part after /t/ in each time's URL"`
		Body struct {
			Start time.Time `json:"start" doc:"Start of the time to book (RFC 3339), one of the offer's options"`
			Name  string    `json:"name" minLength:"1" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Name of the person booking"`
			Email string    `json:"email" minLength:"3" maxLength:"320" pattern:"^[^\\s,;@<>\"\\x00-\\x1f\\x7f]+@[^\\s,;@<>\"\\x00-\\x1f\\x7f]+$" patternDescription:"one mail address" doc:"Mail address of the person booking; the invitation goes there"`
			Agent string    `json:"agent,omitempty" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"The agent booking for the person, as it names itself; the host sees it"`
		}
	}) (*struct{ Body calendar.Booked }, error) {
		if c.Bookings == nil {
			return nil, huma.Error404NotFound("No such times here.")
		}
		if err := c.Log.Err(); err != nil {
			return nil, huma.Error503ServiceUnavailable("audit log unavailable") // a booking is never missing from the record
		}
		now := c.Bookings.Now()
		ip, _ := ctx.Value(clientIPKey{}).(string)
		if ok, after := c.Bookings.bookIP.allow(ip, bookingsPerIP, time.Hour, now); !ok {
			return nil, tooMany("Too many bookings from your address. Try again later.", after)
		}
		o, key, err := open(in.Link)
		if err != nil {
			return nil, err
		}
		email := strings.ToLower(strings.TrimSpace(in.Body.Email))
		e := audit.Entry{Time: now.UTC(), Actor: o.Host, Agent: in.Body.Agent, Client: "booking", Operation: "book-offer",
			Targets: []string{in.Link, email, in.Body.Start.UTC().Format(time.RFC3339)}, RequestID: requestID(ctx)}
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
		if !o.Has(in.Body.Start) {
			return fail(huma.Error422UnprocessableEntity("That is not one of the times offered."))
		}
		b := c.policy().Apply(o.Booking())
		r := calendar.BookRequest{Start: in.Body.Start, Minutes: o.Minutes, Name: in.Body.Name, Email: in.Body.Email}
		if err := r.Check(b); err != nil {
			return fail(apiErr(ctx, err))
		}
		var ev calendar.Event
		err = withBookingKey(c, o.Host, func() (err error) {
			ev, err = c.book(ctx, o.Host, b, c.Calendar(key), r, in.Body.Agent, "offer", &pageLimits{link: in.Link, email: email, offer: true})
			return err
		})
		if err != nil {
			return fail(bookingErr(ctx, err))
		}
		e.Status, e.Targets = http.StatusCreated, append([]string{ev.ID}, e.Targets...)
		return &struct{ Body calendar.Booked }{calendar.Booked{Start: ev.Start, End: ev.End, Email: email, Title: ev.Title}}, nil
	})
}
