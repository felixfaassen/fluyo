package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// bookCmd holds the flags of `fluyo booking`.
type bookCmd struct {
	on, lengths, email                *string
	before, after, notice, ahead, cap *int
	hours, ats                        []string
	subject                           *string
}

var bookingVerbs = []mailVerb{
	{name: "show", args: "", summary: "your booking page: its link, the hours and lengths it offers and its limits",
		example: "fluyo booking show", ops: []string{"get-settings-booking"}, run: (*app).bookingShow},
	{name: "set", args: "[--on=true|false] [--title T] [--lengths 30,60] [--hours mon=09:00-12:00,13:00-17:00 ...] [--tz Z] [--before N] [--after N] [--notice N] [--ahead N] [--max-per-day N]",
		summary: "change your booking page; flags left out keep their value. Turn the page on in the web app the first time",
		example: "fluyo booking set --lengths 30,60 --hours fri= --notice 240", ops: []string{"put-settings-booking"},
		flags: func(c *mailCmd) {
			c.cal.book.on = c.String("on", "", "true: the page takes bookings; false: it is off")
			c.cal.title = c.String("title", "", "name on the page, also the title of each booked event")
			c.cal.book.lengths = c.String("lengths", "", "meeting lengths a visitor can pick, in minutes, comma-separated")
			c.Func("hours", "the hours of one weekday, `day=HH:MM-HH:MM,...` (mon to sun); day= offers nothing that day; repeat for more days",
				func(v string) error { c.cal.book.hours = append(c.cal.book.hours, v); return nil })
			c.cal.tz = c.String("tz", "", "IANA time zone of the hours, such as Europe/Amsterdam")
			c.cal.book.before = c.Int("before", -1, "minutes kept free before a booking")
			c.cal.book.after = c.Int("after", -1, "minutes kept free after a booking")
			c.cal.book.notice = c.Int("notice", -1, "shortest notice in minutes")
			c.cal.book.ahead = c.Int("ahead", -1, "how far ahead, in days")
			c.cal.book.cap = c.Int("max-per-day", -1, "most bookings on one day; 0 is no limit")
		}, run: (*app).bookingSet},
	{name: "new-link", args: "[--yes]", summary: "give your booking page a new link; the old one stops working, also in mail already sent",
		example: "fluyo booking new-link --yes", ops: []string{"new-booking-link"},
		flags: func(c *mailCmd) {
			c.yes = c.Bool("yes", false, "yes, replace the link")
		}, run: (*app).bookingNewLink},
	{name: "slots", args: "[--minutes N] [--from T] [--to T]", summary: "the free times your booking page offers, as a visitor sees them",
		example: "fluyo booking slots --minutes 60", ops: []string{"list-booking-slots"},
		flags: func(c *mailCmd) {
			c.cal.minutes = c.Int("minutes", 0, "meeting length, one the page offers (default: its first)")
			c.cal.start = c.String("from", "", "first start: \"2026-12-14 09:00\", 2026-12-14 or RFC 3339 (default: now)")
			c.cal.end = c.String("to", "", "last start, like --from (default: as far ahead as the page reaches)")
			c.tzFlag()
		}, run: (*app).bookingSlots},
	{name: "book", args: "--start T --minutes N --name N --email <addr>", summary: "book a time on your booking page for someone, by its rules; they get an invitation by mail",
		example: `fluyo booking book --start "2026-12-14 10:30" --minutes 30 --name "Yara Haddad" --email yara@example.com`, ops: []string{"create-booking"},
		flags: func(c *mailCmd) {
			c.cal.start = c.String("start", "", "start: \"2026-12-14 10:30\" or RFC 3339")
			c.cal.minutes = c.Int("minutes", 0, "length in minutes, one the page offers")
			c.cal.name = c.String("name", "", "name of the person you book for")
			c.cal.book.email = c.String("email", "", "their mail `addr`; the invitation goes there")
			c.tzFlag()
		}, run: (*app).bookingBook},
	{name: "offer", args: "--minutes N --at T [--at T ...] [--title T] [--subject S] [--name N] [--email <addr>]",
		summary: "offer a few times in a mail: prints the text to put in it, one link per time; the first time booked releases the others",
		example: `fluyo booking offer --minutes 30 --at "2026-12-22 10:00" --at "2026-12-22 10:30" --subject "Freight study" --name "Tomás Ferreira" --email tomas@example.com`,
		ops:     []string{"offer-times"},
		flags: func(c *mailCmd) {
			c.cal.minutes = c.Int("minutes", 0, "length of each time: 15, 30, 45 or 60")
			c.Func("at", "a time to offer: \"2026-12-22 10:00\" or RFC 3339; repeat for each time, up to 12",
				func(v string) error { c.cal.book.ats = append(c.cal.book.ats, v); return nil })
			c.cal.title = c.String("title", "", "heading of the times (default: A 30-minute call with <your first name>)")
			c.cal.book.subject = c.String("subject", "", "subject of the mail; the booked event carries it")
			c.cal.name = c.String("name", "", "name of the person the times are for; the booking page fills it in")
			c.cal.book.email = c.String("email", "", "their mail `addr`; the booking page fills it in")
			c.tzFlag()
		}, run: (*app).bookingOffer},
	{name: "offer-show", args: "<link>", summary: "an offer of times you made: its text and, once booked, the time chosen", nargs: 1,
		example: "fluyo booking offer-show ya2yn6lqn7lwqvgmamuaoj7ya4", ops: []string{"read-offer"}, run: (*app).bookingOfferShow},
	{name: "list", args: "", summary: "what was booked through your booking page: coming bookings and those of the last 30 days",
		example: "fluyo booking list", ops: []string{"list-bookings"}, run: (*app).bookingList},
}

var weekdays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

func day(w *calendar.Week, name string) *[]calendar.Window {
	return map[string]*[]calendar.Window{"mon": &w.Mon, "tue": &w.Tue, "wed": &w.Wed, "thu": &w.Thu, "fri": &w.Fri, "sat": &w.Sat, "sun": &w.Sun}[name]
}

// hours reads day=HH:MM-HH:MM,HH:MM-HH:MM into the week.
func hours(w *calendar.Week, v string) error {
	name, spans, ok := strings.Cut(v, "=")
	d := day(w, strings.ToLower(strings.TrimSpace(name)))
	if !ok || d == nil {
		return fmt.Errorf("--hours %q: write day=HH:MM-HH:MM, with day one of %s", v, strings.Join(weekdays, ", "))
	}
	*d = []calendar.Window{}
	for _, s := range strings.Split(spans, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		from, to, ok := strings.Cut(s, "-")
		if !ok {
			return fmt.Errorf("--hours %q: write each span as HH:MM-HH:MM", v)
		}
		*d = append(*d, calendar.Window{Start: strings.TrimSpace(from), End: strings.TrimSpace(to)})
	}
	return nil
}

func (a *app) printBooking(c *mailCmd, p calendar.BookingPage, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	state := "off"
	if p.On {
		state = "on"
	}
	if p.On && !p.Ready {
		state = "on, waiting for the web app: turn it on there once"
	}
	_, _ = fmt.Fprintf(a.out, "Page:      %s\nLink:      %s\nTitle:     %s\nLengths:   %s minutes\nTime zone: %s\n", state, cmpOr(p.Link, "(none yet)"), cmpOr(p.Title, "(none)"), joinInts(p.Lengths), p.TimeZone)
	for _, d := range weekdays {
		var spans []string
		for _, w := range *day(&p.Hours, d) {
			spans = append(spans, w.Start+"–"+w.End)
		}
		_, _ = fmt.Fprintf(a.out, "%-10s %s\n", strings.ToUpper(d[:1])+d[1:]+":", cmpOr(strings.Join(spans, ", "), "not bookable"))
	}
	limit := "no limit"
	if p.PerDay > 0 {
		limit = strconv.Itoa(p.PerDay)
	}
	_, _ = fmt.Fprintf(a.out, "Free around a booking: %d min before, %d min after\nShortest notice: %d min\nHow far ahead: %d days\nMost a day: %s\n",
		p.Before, p.After, p.Notice, p.Ahead, limit)
	return nil
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func joinInts(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

func (a *app) bookingShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	p, raw, err := cl.Booking(ctx)
	return a.printBooking(c, p, raw, err)
}

func (a *app) bookingSet(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	cur, _, err := cl.Booking(ctx)
	if err != nil {
		return err
	}
	// Start from the person's own window and notice: the ones that apply may be cut by the policy.
	b := cur.Booking
	b.Ahead, b.Notice = cur.Own.Ahead, cur.Own.Notice
	f := c.cal.book
	switch *f.on {
	case "":
	case "true":
		b.On = true
	case "false":
		b.On = false
	default:
		return a.usageErr(c, "--on is true or false")
	}
	if c.isSet("title") {
		b.Title = *c.cal.title
	}
	if *f.lengths != "" {
		b.Lengths = nil
		for _, s := range strings.Split(*f.lengths, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil {
				return a.usageErr(c, "--lengths is minutes, comma-separated: 30,60")
			}
			b.Lengths = append(b.Lengths, n)
		}
	}
	for _, h := range f.hours {
		if err := hours(&b.Hours, h); err != nil {
			return a.usageErr(c, "%v", err)
		}
	}
	if *c.cal.tz != "" {
		b.TimeZone = *c.cal.tz
	}
	for _, x := range []struct {
		v   int
		dst *int
	}{{*f.before, &b.Before}, {*f.after, &b.After}, {*f.notice, &b.Notice}, {*f.ahead, &b.Ahead}, {*f.cap, &b.PerDay}} {
		if x.v >= 0 {
			*x.dst = x.v
		}
	}
	p, raw, err := cl.SetBooking(ctx, b)
	return a.printBooking(c, p, raw, err)
}

func (a *app) bookingNewLink(ctx context.Context, c *mailCmd) error {
	if !*c.yes {
		_, _ = fmt.Fprintln(a.errOut, "fluyo booking new-link: the old link stops working, also in mail already sent; add --yes to go ahead")
		return errUsage
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	p, raw, err := cl.NewBookingLink(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintf(a.out, "New link: %s\n", cmpOr(p.Link, "(shows once the page is on)"))
	return err
}

func (a *app) bookingSlots(ctx context.Context, c *mailCmd) error {
	var from, to time.Time
	var err error
	if *c.cal.start != "" {
		if from, err = when(*c.cal.start, *c.cal.tz); err != nil {
			return a.usageErr(c, "%v", err)
		}
	}
	if *c.cal.end != "" {
		if to, err = when(*c.cal.end, *c.cal.tz); err != nil {
			return a.usageErr(c, "%v", err)
		}
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	o, raw, err := cl.BookingSlots(ctx, *c.cal.minutes, from, to)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	if len(o.Slots) == 0 {
		_, _ = fmt.Fprintln(a.errOut, "No free times.")
	}
	for _, s := range o.Slots {
		_, _ = fmt.Fprintln(a.out, eventTime(calendar.Event{Start: s.Start, End: s.End}))
	}
	return nil
}

func (a *app) bookingBook(ctx context.Context, c *mailCmd) error {
	if *c.cal.start == "" || *c.cal.minutes == 0 || *c.cal.name == "" || *c.cal.book.email == "" {
		return a.usageErr(c, "give --start, --minutes, --name and --email")
	}
	start, err := when(*c.cal.start, *c.cal.tz)
	if err != nil {
		return a.usageErr(c, "%v", err)
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	b, raw, err := cl.Book(ctx, calendar.BookRequest{Start: start, Minutes: *c.cal.minutes, Name: *c.cal.name, Email: *c.cal.book.email})
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintf(a.out, "Booked %s: %s; the invitation went to %s (event %s)\n", eventTime(calendar.Event{Start: b.Start, End: b.End}), b.Title, b.Email, b.Event)
	return err
}

func (a *app) bookingList(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	l, raw, err := cl.Bookings(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, m := range l {
		who := m.Name + " <" + m.Email + ">"
		if m.Via != "" {
			who += " via " + m.Via
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", eventTime(calendar.Event{Start: m.Start, End: m.End}), who, m.By)
	}
	if len(l) == 0 {
		_, _ = fmt.Fprintln(a.errOut, "No bookings.")
	}
	return tw.Flush()
}

func (a *app) bookingOffer(ctx context.Context, c *mailCmd) error {
	if *c.cal.minutes == 0 || len(c.cal.book.ats) == 0 {
		return a.usageErr(c, "give --minutes and at least one --at")
	}
	r := calendar.OfferRequest{Minutes: *c.cal.minutes, TimeZone: *c.cal.tz, Title: *c.cal.title, Subject: *c.cal.book.subject,
		Guest: calendar.Guest{Name: *c.cal.name, Email: *c.cal.book.email}}
	for _, v := range c.cal.book.ats {
		t, err := when(v, *c.cal.tz)
		if err != nil {
			return a.usageErr(c, "%v", err)
		}
		r.Starts = append(r.Starts, t)
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	o, raw, err := cl.OfferTimes(ctx, r)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintln(a.out, o.Text)
	return err
}

func (a *app) bookingOfferShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	o, raw, err := cl.Offer(ctx, c.args[0])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	if !o.Booked.IsZero() {
		_, _ = fmt.Fprintf(a.out, "Booked: %s\n\n", eventTime(calendar.Event{Start: o.Booked, End: o.Booked.Add(time.Duration(o.Minutes) * time.Minute)}))
	}
	_, err = fmt.Fprintln(a.out, o.Text)
	return err
}
