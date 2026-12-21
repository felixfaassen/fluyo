package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// calCmd holds the flags of `fluyo calendar` and `fluyo contacts`.
type calCmd struct {
	title, start, end, location, desc, calID, tz, dayStart, dayEnd, name, org *string
	private, calendars, weekends                                              *bool
	minutes, days                                                             *int
	remove, emails, phones                                                    []string
	book                                                                      bookCmd // fluyo booking
}

func splitList(dst *[]string) func(string) error {
	return func(v string) error {
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				*dst = append(*dst, s)
			}
		}
		return nil
	}
}

func (c *mailCmd) tzFlag() {
	c.cal.tz = c.String("tz", "", "IANA time zone the times are in, such as Europe/Amsterdam (default: this machine's)")
}

func (c *mailCmd) timeFlags(startHelp string) {
	c.cal.start = c.String("start", "", startHelp)
	c.cal.end = c.String("end", "", "end, like --start")
	c.tzFlag()
}

func (c *mailCmd) eventFlags() {
	c.cal.title = c.String("title", "", "title")
	c.cal.location = c.String("location", "", "where")
	c.cal.desc = c.String("description", "", "description")
	c.cal.private = c.Bool("private", false, "colleagues who see your calendar see busy time only")
	c.Func("attendee", "invite `addr` or \"Name <addr>\"; repeat or separate with commas; each gets an invitation by mail", c.addrs(&c.to))
}

var calendarVerbs = []mailVerb{
	{name: "list", args: "[--from T] [--to T | --days N] [--calendar ID] | --calendars", summary: "your events and those in calendars shared with you, from today for 7 days by default; " +
		"a colleague's private event shows as busy only. --calendars lists the calendars instead",
		example: "fluyo calendar list --days 14", ops: []string{"list-events", "list-calendars"},
		flags: func(c *mailCmd) {
			c.cal.start = c.String("from", "", "start of the period: \"2026-12-14 09:00\", 2026-12-14 or RFC 3339 (default: today)")
			c.cal.end = c.String("to", "", "end of the period, like --from (default: --days after --from)")
			c.cal.days = c.Int("days", 7, "length of the period in days")
			c.cal.calID = c.String("calendar", "", "only this calendar `id`, as --calendars lists it")
			c.cal.calendars = c.Bool("calendars", false, "list the calendars, not the events")
			c.tzFlag()
		}, run: (*app).calendarList},
	{name: "show", args: "<id>", summary: "an event with its attendees and their answers", nargs: 1,
		example: "fluyo calendar show b", ops: []string{"read-event"}, run: (*app).calendarShow},
	{name: "create", args: "--title T --start T (--end T | --minutes N) [--attendee <addr>...] [--location L] [--description D] [--private] [--calendar ID]",
		summary: "create an event; every attendee gets an invitation by mail",
		example: `fluyo calendar create --title "Kickoff" --start "2026-12-15 10:00" --minutes 60 --attendee ines@fluyo.test`, ops: []string{"create-event"},
		flags: func(c *mailCmd) {
			c.timeFlags("start: \"2026-12-15 10:00\" or RFC 3339")
			c.eventFlags()
			c.cal.minutes = c.Int("minutes", 0, "length in minutes, in place of --end")
			c.cal.calID = c.String("calendar", "", "calendar `id` (default: your default calendar)")
		}, run: (*app).calendarCreate},
	{name: "move", args: "<id> [--start T] [--end T] [--title T] [--location L] [--description D] [--private=true|false] [--attendee <addr>...] [--remove <addr>...]",
		summary: "move or change an event; a new start without --end keeps its length, and the attendees get the update and are asked again", nargs: 1,
		example: `fluyo calendar move b --start "2026-12-15 14:00"`, ops: []string{"update-event"},
		flags: func(c *mailCmd) {
			c.timeFlags("new start: \"2026-12-15 14:00\" or RFC 3339")
			c.eventFlags()
			c.Func("remove", "take `addr` off the event; they get a cancellation", splitList(&c.cal.remove))
		}, run: (*app).calendarMove},
	{name: "delete", args: "<id>", summary: "delete an event; for one you organize, the attendees get a cancellation", nargs: 1,
		example: "fluyo calendar delete b", ops: []string{"delete-event"}, run: (*app).calendarDelete},
	{name: "respond", args: "<id> accepted|declined|tentative", summary: "answer an invitation; the organizer gets the answer", nargs: 2,
		example: "fluyo calendar respond b accepted", ops: []string{"respond-event"}, run: (*app).calendarRespond},
	{name: "invitations", summary: "how many invitations you have not answered yet, among your next 500 events; list shows them, respond answers one",
		example: "fluyo calendar invitations", ops: []string{"count-invitations"}, run: (*app).calendarInvitations},
	{name: "free", args: "<addr>... --from T --to T [--minutes N] [--day-start HH:MM] [--day-end HH:MM] [--weekends]",
		summary: "when you and these colleagues are all free, from everyone's busy time in one request", nargs: -1,
		example: "fluyo calendar free ines@fluyo.test ruben@fluyo.test --from 2026-12-14 --to 2026-12-19 --minutes 60", ops: []string{"find-free-time"},
		flags: func(c *mailCmd) {
			c.cal.start = c.String("from", "", "start of the period to search (default: now)")
			c.cal.end = c.String("to", "", "end of the period, like --from (default: 7 days after --from)")
			c.cal.minutes = c.Int("minutes", 30, "length of the meeting in minutes")
			c.cal.dayStart = c.String("day-start", "09:00", "start of the working day")
			c.cal.dayEnd = c.String("day-end", "17:00", "end of the working day")
			c.cal.weekends = c.Bool("weekends", false, "Saturday and Sunday count too")
			c.tzFlag()
		}, run: (*app).calendarFree},
}

var contactVerbs = []mailVerb{
	{name: "list", args: "", summary: "your contacts, by name", nargs: 0,
		example: "fluyo contacts list", ops: []string{"list-contacts"}, run: func(a *app, ctx context.Context, c *mailCmd) error { return a.contactsList(ctx, c, "") }},
	{name: "search", args: "<text>", summary: "contacts whose name, address, phone or organization holds the text", nargs: 1,
		example: "fluyo contacts search ines", ops: []string{"list-contacts"}, run: func(a *app, ctx context.Context, c *mailCmd) error { return a.contactsList(ctx, c, c.args[0]) }},
	{name: "show", args: "<id>", summary: "one contact", nargs: 1, example: "fluyo contacts show b", ops: []string{"read-contact"}, run: (*app).contactsShow},
	{name: "add", args: "--name N [--email <addr>...] [--phone P...] [--org O]", summary: "add a contact to your address book", nargs: 0,
		example: `fluyo contacts add --name "Ines de Wit" --email ines@example.com`, ops: []string{"create-contact"},
		flags: (*mailCmd).contactFlags, run: (*app).contactsAdd},
	{name: "edit", args: "<id> [--name N] [--email <addr>...] [--phone P...] [--org O]", summary: "change a contact; --email and --phone replace the old ones", nargs: 1,
		example: `fluyo contacts edit b --org "Pakhuis BV"`, ops: []string{"update-contact"},
		flags: (*mailCmd).contactFlags, run: (*app).contactsEdit},
}

func (c *mailCmd) contactFlags() {
	c.cal.name = c.String("name", "", "full name")
	c.Func("email", "mail `addr`; repeat or separate with commas", splitList(&c.cal.emails))
	c.Func("phone", "phone `number`; repeat for more", func(v string) error { c.cal.phones = append(c.cal.phones, v); return nil })
	c.cal.org = c.String("org", "", "organization")
}

// isSet reports whether flag name was given on the command line.
func (c *mailCmd) isSet(name string) bool {
	set := false
	c.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// zoneName is the time zone to send with an event or a free-time query: tz, or else this
// machine's zone when Go knows it by its IANA name. Empty leaves the choice to the server
// (Europe/Amsterdam).
func zoneName(tz string) string {
	if tz != "" {
		return tz
	}
	if n := time.Local.String(); n != "Local" {
		if _, err := time.LoadLocation(n); err == nil {
			return n
		}
	}
	return ""
}

// when reads a time as people type it, in tz (empty: this machine's zone): 2026-12-15 10:00,
// 2026-12-15T10:00, 2026-12-15, or RFC 3339.
func when(s, tz string) (time.Time, error) {
	loc := time.Local
	if tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil {
			return time.Time{}, fmt.Errorf("unknown time zone %q", tz)
		}
		loc = l
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot read the time %q; write \"2026-12-15 10:00\", 2026-12-15 or RFC 3339", s)
}

func (a *app) usageErr(c *mailCmd, format string, v ...any) error {
	_, _ = fmt.Fprintf(a.errOut, "fluyo %s: %s\n", c.Name(), fmt.Sprintf(format, v...))
	return errUsage
}

// period reads --from and --to, with --to defaulting to days after --from.
func (a *app) period(c *mailCmd, from time.Time, days int) (time.Time, time.Time, error) {
	var err error
	if *c.cal.start != "" {
		if from, err = when(*c.cal.start, *c.cal.tz); err != nil {
			return from, from, a.usageErr(c, "%v", err)
		}
	}
	to := from.AddDate(0, 0, days)
	if *c.cal.end != "" {
		if to, err = when(*c.cal.end, *c.cal.tz); err != nil {
			return from, to, a.usageErr(c, "%v", err)
		}
	}
	return from, to, nil
}

func (a *app) calendarList(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	if *c.cal.calendars {
		cals, raw, err := cl.Calendars(ctx)
		if err != nil || *c.json {
			return a.printJSON(raw, err)
		}
		tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
		for _, x := range cals {
			mark := ""
			if x.ReadOnly {
				mark = "  (read-only)"
			}
			if x.Default {
				mark = "  (default)"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s%s\n", x.ID, x.Name, x.Owner, mark)
		}
		return tw.Flush()
	}
	now := a.now()
	from, to, err := a.period(c, time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()), *c.cal.days)
	if err != nil {
		return err
	}
	events, raw, err := cl.Events(ctx, from, to, *c.cal.calID)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, e := range events {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", e.ID, eventTime(e), eventTitle(e))
	}
	if len(events) == 0 {
		_, _ = fmt.Fprintln(a.errOut, "No events.")
	}
	return tw.Flush()
}

// eventTime is an event's time for people: Tue 15 Dec 10:00–11:00, or the day for an all-day event.
func eventTime(e calendar.Event) string {
	s, en := e.Start.Local(), e.End.Local()
	if e.AllDay {
		return s.Format("Mon 02 Jan") + " (all day)"
	}
	if s.YearDay() == en.YearDay() && s.Year() == en.Year() {
		return s.Format("Mon 02 Jan 15:04") + "–" + en.Format("15:04")
	}
	return s.Format("Mon 02 Jan 15:04") + " – " + en.Format("Mon 02 Jan 15:04")
}

func eventTitle(e calendar.Event) string {
	t := e.Title
	if t == "" && e.Privacy != "public" {
		t = "(busy)"
	}
	if e.Privacy == "private" && e.Title != "" {
		t += "  [private]"
	}
	if n := len(e.Attendees); n > 0 {
		t += fmt.Sprintf("  (%d attendees)", n)
	}
	return t
}

func (a *app) printEvent(c *mailCmd, e calendar.Event, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, _ = fmt.Fprintf(a.out, "Id:        %s\nTitle:     %s\nWhen:      %s\n", e.ID, eventTitle(e), eventTime(e))
	if e.Location != "" {
		_, _ = fmt.Fprintf(a.out, "Where:     %s\n", e.Location)
	}
	if e.Organizer != "" {
		_, _ = fmt.Fprintf(a.out, "Organizer: %s\n", e.Organizer)
	}
	for _, p := range e.Attendees {
		_, _ = fmt.Fprintf(a.out, "Attendee:  %s  %s\n", p.Email, p.Status)
	}
	if e.Description != "" {
		_, _ = fmt.Fprintf(a.out, "\n%s\n", e.Description)
	}
	return nil
}

func (a *app) calendarShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	e, raw, err := cl.Event(ctx, c.args[0])
	return a.printEvent(c, e, raw, err)
}

func (a *app) calendarCreate(ctx context.Context, c *mailCmd) error {
	if *c.cal.title == "" || *c.cal.start == "" || (*c.cal.end == "") == (*c.cal.minutes == 0) {
		return a.usageErr(c, "give --title, --start and one of --end or --minutes")
	}
	start, err := when(*c.cal.start, *c.cal.tz)
	if err != nil {
		return a.usageErr(c, "%v", err)
	}
	end := start.Add(time.Duration(*c.cal.minutes) * time.Minute)
	if *c.cal.end != "" {
		if end, err = when(*c.cal.end, *c.cal.tz); err != nil {
			return a.usageErr(c, "%v", err)
		}
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	e, raw, err := cl.CreateEvent(ctx, calendar.NewEvent{Calendar: *c.cal.calID, Title: *c.cal.title, Start: start, End: end,
		TimeZone: zoneName(*c.cal.tz), Location: *c.cal.location, Description: *c.cal.desc, Private: *c.cal.private, Attendees: c.to})
	return a.printEvent(c, e, raw, err)
}

func (a *app) calendarMove(ctx context.Context, c *mailCmd) error {
	ch := calendar.EventChange{AddAttendees: c.to, RemoveAttendees: c.cal.remove}
	if c.isSet("start") {
		v, err := when(*c.cal.start, *c.cal.tz)
		if err != nil {
			return a.usageErr(c, "%v", err)
		}
		ch.Start = &v
	}
	if c.isSet("end") {
		v, err := when(*c.cal.end, *c.cal.tz)
		if err != nil {
			return a.usageErr(c, "%v", err)
		}
		ch.End = &v
	}
	if c.isSet("tz") && (ch.Start != nil || ch.End != nil) {
		ch.TimeZone = c.cal.tz
	}
	if c.isSet("title") {
		ch.Title = c.cal.title
	}
	if c.isSet("location") {
		ch.Location = c.cal.location
	}
	if c.isSet("description") {
		ch.Description = c.cal.desc
	}
	if c.isSet("private") {
		ch.Private = c.cal.private
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	e, raw, err := cl.UpdateEvent(ctx, c.args[0], ch)
	return a.printEvent(c, e, raw, err)
}

func (a *app) calendarDelete(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	return a.printDone(c, "Deleted "+c.args[0], cl.DeleteEvent(ctx, c.args[0]))
}

func (a *app) calendarRespond(ctx context.Context, c *mailCmd) error {
	status := c.args[1]
	if status != "accepted" && status != "declined" && status != "tentative" {
		return a.usageErr(c, "the answer is accepted, declined or tentative")
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	e, raw, err := cl.Respond(ctx, c.args[0], status)
	return a.printEvent(c, e, raw, err)
}

func (a *app) calendarInvitations(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	n, raw, err := cl.Invitations(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, _ = fmt.Fprintln(a.out, n)
	return nil
}

func (a *app) calendarFree(ctx context.Context, c *mailCmd) error {
	from, to, err := a.period(c, a.now(), 7)
	if err != nil {
		return err
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	f, raw, err := cl.FreeTime(ctx, calendar.FreeQuery{People: c.args, After: from, Before: to, Minutes: *c.cal.minutes,
		TimeZone: zoneName(*c.cal.tz), DayStart: *c.cal.dayStart, DayEnd: *c.cal.dayEnd, Weekends: *c.cal.weekends})
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	if len(f.Slots) == 0 {
		_, _ = fmt.Fprintln(a.errOut, "No time when everyone is free.")
	}
	for _, s := range f.Slots {
		_, _ = fmt.Fprintln(a.out, eventTime(calendar.Event{Start: s.Start, End: s.End}))
	}
	for _, p := range f.People {
		_, _ = fmt.Fprintf(a.errOut, "%s: %d busy\n", p.Email, len(p.Busy))
	}
	return nil
}

func (a *app) contactsList(ctx context.Context, c *mailCmd, text string) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	l, raw, err := cl.Contacts(ctx, text)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, k := range l {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", k.ID, k.Name, strings.Join(k.Emails, ", "), k.Organization)
	}
	if len(l) == 0 {
		_, _ = fmt.Fprintln(a.errOut, "No contacts.")
	}
	return tw.Flush()
}

func (a *app) printContact(c *mailCmd, k calendar.Contact, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, _ = fmt.Fprintf(a.out, "Id:           %s\nName:         %s\n", k.ID, k.Name)
	for _, e := range k.Emails {
		_, _ = fmt.Fprintf(a.out, "Email:        %s\n", e)
	}
	for _, p := range k.Phones {
		_, _ = fmt.Fprintf(a.out, "Phone:        %s\n", p)
	}
	if k.Organization != "" {
		_, _ = fmt.Fprintf(a.out, "Organization: %s\n", k.Organization)
	}
	return nil
}

func (a *app) contactsShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	k, raw, err := cl.Contact(ctx, c.args[0])
	return a.printContact(c, k, raw, err)
}

func (a *app) contactsAdd(ctx context.Context, c *mailCmd) error {
	if *c.cal.name == "" {
		return a.usageErr(c, "give --name")
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	k, raw, err := cl.AddContact(ctx, calendar.NewContact{Name: *c.cal.name, Emails: c.cal.emails, Phones: c.cal.phones, Organization: *c.cal.org})
	return a.printContact(c, k, raw, err)
}

func (a *app) contactsEdit(ctx context.Context, c *mailCmd) error {
	var ch calendar.ContactChange
	if c.isSet("name") {
		ch.Name = c.cal.name
	}
	if c.isSet("org") {
		ch.Organization = c.cal.org
	}
	if c.isSet("email") {
		ch.Emails = c.cal.emails
	}
	if c.isSet("phone") {
		ch.Phones = c.cal.phones
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	k, raw, err := cl.EditContact(ctx, c.args[0], ch)
	return a.printContact(c, k, raw, err)
}
