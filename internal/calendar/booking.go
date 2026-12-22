package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// ErrTaken means a time the caller asked to book is not free: the host's calendar has something
// there, or the booking rules leave it out. It says nothing more, so a visitor learns only free or taken.
var ErrTaken = errors.New("that time is not free")

// Window is a stretch of a day a booking page offers, as clock times in the booking's time zone.
type Window struct {
	Start string `json:"start" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" patternDescription:"HH:MM" doc:"From, HH:MM"`
	End   string `json:"end" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$|^24:00$" patternDescription:"HH:MM" doc:"Until, HH:MM, later than start; 24:00 is midnight"`
}

// Week holds the windows offered on each weekday; a day without windows offers nothing.
type Week struct {
	Mon []Window `json:"mon" maxItems:"4" doc:"Monday"`
	Tue []Window `json:"tue" maxItems:"4" doc:"Tuesday"`
	Wed []Window `json:"wed" maxItems:"4" doc:"Wednesday"`
	Thu []Window `json:"thu" maxItems:"4" doc:"Thursday"`
	Fri []Window `json:"fri" maxItems:"4" doc:"Friday"`
	Sat []Window `json:"sat" maxItems:"4" doc:"Saturday"`
	Sun []Window `json:"sun" maxItems:"4" doc:"Sunday"`
}

// Day returns the windows of weekday d.
func (w Week) Day(d time.Weekday) []Window {
	return [...][]Window{w.Sun, w.Mon, w.Tue, w.Wed, w.Thu, w.Fri, w.Sat}[d]
}

// Booking is how a person's booking page offers their time. The same rules hold for the page, the
// API and agents: a time is bookable when it lies inside a window, the host's calendar is free
// there with the buffers around it, it is at least the notice away and at most ahead days out, and
// the day has room under the cap.
type Booking struct {
	On       bool   `json:"on" doc:"The booking page takes bookings"`
	Title    string `json:"title" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Name on the page, such as Intro call with Noor; it is also the title of each booked event"`
	Lengths  []int  `json:"lengths" minItems:"1" maxItems:"4" doc:"Meeting lengths a visitor can pick, in minutes (5 to 480, steps of 5)"`
	Hours    Week   `json:"hours" doc:"The hours offered per weekday, in timeZone"`
	TimeZone string `json:"timeZone" maxLength:"64" doc:"IANA time zone of the hours, such as Europe/Amsterdam"`
	Before   int    `json:"bufferBefore" minimum:"0" maximum:"240" doc:"Minutes kept free before a booking"`
	After    int    `json:"bufferAfter" minimum:"0" maximum:"240" doc:"Minutes kept free after a booking"`
	Notice   int    `json:"noticeMinutes" minimum:"0" maximum:"43200" doc:"Shortest notice: a booking starts at least this many minutes from now"`
	Ahead    int    `json:"aheadDays" minimum:"1" maximum:"56" doc:"How far ahead: a booking starts within this many days from now, at most 8 weeks"`
	PerDay   int    `json:"maxPerDay" minimum:"0" maximum:"50" doc:"Most bookings through the link on one day; 0 is no limit"`

	note    string // how the booked event's description says it was booked; empty: through the booking link
	anyHour bool   // skip the hours: the host chose the times, as in an offer, so one may cross midnight
}

// DefaultBooking is a new booking page: weekdays 09:00 to 12:00 and 13:00 to 17:00, 30 minutes, 15
// minutes free around each booking, a day's notice, four weeks ahead, at most three a day.
func DefaultBooking() Booking {
	day := []Window{{"09:00", "12:00"}, {"13:00", "17:00"}}
	return Booking{
		Lengths: []int{30}, TimeZone: DefaultTimeZone, Before: 15, After: 15, Notice: 24 * 60, Ahead: 28, PerDay: 3,
		Hours: Week{Mon: day, Tue: day, Wed: day, Thu: day, Fri: day, Sat: []Window{}, Sun: []Window{}},
	}
}

// Validate checks what the schema cannot: the time zone, the lengths and that each day's windows
// run forward without overlapping.
func (b Booking) Validate() error {
	if _, err := zone(b.TimeZone); err != nil {
		return err
	}
	if len(b.Lengths) == 0 {
		return fmt.Errorf("%w: give at least one meeting length", ErrInvalid)
	}
	for i, n := range b.Lengths {
		if n < 5 || n > 480 || n%5 != 0 {
			return fmt.Errorf("%w: a meeting length is 5 to 480 minutes, in steps of 5", ErrInvalid)
		}
		if slices.Contains(b.Lengths[:i], n) {
			return fmt.Errorf("%w: %d minutes is listed twice", ErrInvalid, n)
		}
	}
	if b.Ahead < 1 || b.Ahead > MaxAhead || b.Before < 0 || b.After < 0 || b.Notice < 0 || b.PerDay < 0 {
		return fmt.Errorf("%w: buffers, notice and the daily cap are not negative, and ahead is 1 to %d days", ErrInvalid, MaxAhead)
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		ws := b.Hours.Day(d)
		for i, w := range ws {
			s, e := clock(w.Start), clock(w.End)
			if e <= s {
				return fmt.Errorf("%w: on %s, %s–%s ends before it starts", ErrInvalid, d, w.Start, w.End)
			}
			for _, o := range ws[:i] {
				if s < clock(o.End) && clock(o.Start) < e {
					return fmt.Errorf("%w: on %s, %s–%s overlaps %s–%s", ErrInvalid, d, w.Start, w.End, o.Start, o.End)
				}
			}
		}
	}
	return nil
}

// Offers reports whether minutes is one of the lengths the page offers.
func (b Booking) Offers(minutes int) bool { return slices.Contains(b.Lengths, minutes) }

// Free checks one time against the rules: inside a window, clear of busy with the buffers around
// it, far enough off and not too far, and under the day's cap. booked are the starts of the
// bookings already made through the link. It answers ErrTaken for every reason, so a caller that
// passes the answer on reveals nothing beyond free or taken.
func (b Booking) Free(start time.Time, length time.Duration, busy []Period, booked []time.Time, now time.Time) error {
	tz, err := zone(b.TimeZone)
	if err != nil {
		return err
	}
	end := start.Add(length)
	if start.Before(now.Add(time.Duration(b.Notice)*time.Minute)) || !start.Before(now.In(tz).AddDate(0, 0, b.Ahead)) {
		return ErrTaken
	}
	local := start.In(tz)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, tz)
	inside := b.anyHour
	for _, w := range b.Hours.Day(local.Weekday()) {
		if !start.Before(at(day, clock(w.Start))) && !end.After(at(day, clock(w.End))) {
			inside = true
		}
	}
	if !inside {
		return ErrTaken
	}
	from, to := start.Add(-time.Duration(b.Before)*time.Minute), end.Add(time.Duration(b.After)*time.Minute)
	for _, p := range busy {
		if p.Start.Before(to) && p.End.After(from) {
			return ErrTaken
		}
	}
	if b.PerDay > 0 {
		n := 0
		for _, s := range booked {
			if l := s.In(tz); l.Year() == local.Year() && l.YearDay() == local.YearDay() {
				n++
			}
		}
		if n >= b.PerDay {
			return ErrTaken
		}
	}
	return nil
}

// MaxAhead is how far ahead a page may reach, in days. One slot list covers up to MaxRange, so it
// always holds the whole reach.
const MaxAhead = 56

// MaxRange is the longest stretch one slot list covers.
const MaxRange = 62 * 24 * time.Hour

// maxOffers bounds the slots of one answer: a start every 5 minutes, day and night, for MaxRange,
// so a list over MaxRange is never cut short, whatever the hours and lengths.
const maxOffers = int(MaxRange / (5 * time.Minute))

// Slots lists the times the page offers for a meeting of length that start between from and
// before, earliest first. Each window is cut into slots from its start, one every length plus the
// larger buffer, so two bookings in a row keep the buffers between them; a slot that Free refuses is
// left out. Clock times are read on each day itself, so a clock change keeps 09:00 at 09:00.
func (b Booking) Slots(busy []Period, booked []time.Time, length time.Duration, from, before, now time.Time) []Period {
	out := []Period{}
	tz, err := zone(b.TimeZone)
	if err != nil || length <= 0 {
		return out
	}
	step := length + time.Duration(max(b.Before, b.After))*time.Minute
	f := from.In(tz)
	for day := time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, tz); day.Before(before) && len(out) < maxOffers; day = day.AddDate(0, 0, 1) {
		ws := slices.Clone(b.Hours.Day(day.Weekday()))
		slices.SortFunc(ws, func(x, y Window) int { return int(clock(x.Start) - clock(y.Start)) })
		for _, w := range ws {
			end := at(day, clock(w.End))
			for s := at(day, clock(w.Start)); !s.Add(length).After(end) && len(out) < maxOffers; s = s.Add(step) {
				if s.Before(from) || !s.Before(before) {
					continue
				}
				if b.Free(s, length, busy, booked, now) == nil {
					out = append(out, Period{Start: s, End: s.Add(length)})
				}
			}
		}
	}
	return out
}

// BookingPage is a person's booking page as its settings show it.
type BookingPage struct {
	Booking
	Link  string `json:"link" doc:"Your booking page; the {booking} field of the signature. Empty until the page takes bookings"`
	Ready bool   `json:"ready" doc:"fluyo serve holds the key that books for visitors; it is made when you turn the page on in the web app"`
	Name  string `json:"name" doc:"Your name as the page shows it: the name of your signature, else of your mail identity"`
	// Policy is the organisation's rule the page keeps to; aheadDays and noticeMinutes above are already clamped to it.
	Policy Policy `json:"policy" doc:"Your organisation's booking policy: aheadDays and noticeMinutes above are already cut to it, and with allowed off the page stays off"`
	// Own holds the window and notice the person saved, which the policy may have cut; a save sends these back.
	Own Limits `json:"own" doc:"The window and notice you saved; aheadDays and noticeMinutes above are the ones that apply. Send these back in put-settings-booking unless you change them, so a looser policy later gives them back"`
}

// Limits are a booking page's window and notice as the person saved them.
type Limits struct {
	Ahead  int `json:"aheadDays" doc:"How far ahead, in days, as you saved it"`
	Notice int `json:"noticeMinutes" doc:"Shortest notice, in minutes, as you saved it"`
}

// Offers is what a booking page offers for one length.
type Offers struct {
	Name     string    `json:"name" doc:"Whose page it is"`
	Title    string    `json:"title" doc:"Name on the page; empty: none set"`
	TimeZone string    `json:"timeZone" doc:"IANA time zone of the host's hours"`
	Lengths  []int     `json:"lengths" doc:"Meeting lengths the page offers, in minutes"`
	Minutes  int       `json:"minutes" doc:"The length these slots are for"`
	Until    time.Time `json:"until" doc:"The last moment a booking can start: how far ahead the page reaches"`
	Slots    []Period  `json:"slots" doc:"Free times to book, earliest first: start and end only"`
	Styles   []string  `json:"styles,omitempty" doc:"The style sheets the page loads, in order: the organisation's, then the person's; paths on this server"`
}

// Booked is the answer to a booking.
type Booked struct {
	Start time.Time `json:"start" doc:"Start (RFC 3339)"`
	End   time.Time `json:"end" doc:"End (RFC 3339)"`
	Email string    `json:"email" doc:"The address the invitation went to"`
	Title string    `json:"title" doc:"Title of the event"`
	Event string    `json:"event,omitempty" doc:"Event id in your calendar; only in the answer to your own create-booking"`
}

// Made is one booking made through a booking page, the API or an agent.
type Made struct {
	Event string    `json:"event" doc:"Event id in your calendar"`
	Start time.Time `json:"start" doc:"Start (RFC 3339)"`
	End   time.Time `json:"end" doc:"End (RFC 3339)"`
	Name  string    `json:"name" doc:"Who booked"`
	Email string    `json:"email" doc:"Their address; the invitation went there"`
	Via   string    `json:"via,omitempty" doc:"The agent that booked for them, as it named itself; empty for a person on the page"`
	By    string    `json:"by" doc:"page: the public page or API; offer: a time offered in a mail; or the client of your own call: web, cli, mcp or api"`
	At    time.Time `json:"at" doc:"When it was booked"`
}

// BookRequest is a booking: a start, a length the page offers, and who books.
type BookRequest struct {
	Start   time.Time `json:"start" doc:"Start (RFC 3339), on a 5-minute mark; a start the slot list gave is always one"`
	Minutes int       `json:"minutes" minimum:"5" maximum:"480" doc:"Length in minutes, one of the page's lengths"`
	Name    string    `json:"name" minLength:"1" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Name of the person booking"`
	Email   string    `json:"email" minLength:"3" maxLength:"320" pattern:"^[^\\s,;@<>\"\\x00-\\x1f\\x7f]+@[^\\s,;@<>\"\\x00-\\x1f\\x7f]+$" patternDescription:"one mail address" doc:"Mail address of the person booking; the invitation goes there"`
}

// Check validates the request against the page, without looking at the calendar.
func (r BookRequest) Check(b Booking) error {
	if !b.Offers(r.Minutes) {
		return fmt.Errorf("%w: the page offers %s minutes", ErrInvalid, joinInts(b.Lengths))
	}
	if r.Start.Unix()%300 != 0 {
		return fmt.Errorf("%w: a booking starts on a 5-minute mark", ErrInvalid)
	}
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("%w: give a name", ErrInvalid)
	}
	if !bookAddress.MatchString(strings.TrimSpace(r.Email)) {
		return fmt.Errorf("%w: give one mail address", ErrInvalid)
	}
	return nil
}

// bookAddress is a mail address a visitor may book with: one @, and no whitespace, control
// characters, commas, semicolons, angle brackets or quotes, so it goes into the invitation as one
// address and nothing more. The schema of BookRequest holds the same pattern.
var bookAddress = regexp.MustCompile(`^[^\s,;@<>"\x00-\x1f\x7f]+@[^\s,;@<>"\x00-\x1f\x7f]+$`)

// maxTitleName is the longest name a booked event's title holds.
const maxTitleName = 60

// webAddress matches what reads as a web address in a name: a scheme, www., or a dotted host name.
var webAddress = regexp.MustCompile(`(?i)\S*(?:://|www\.)\S*|\S+\.[a-z]{2,}\S*`)

// titleName is the visitor's name as the event's title and the invitation's subject carry it, both
// sent from the host's own address: web addresses taken out and at most maxTitleName characters, so
// the subject cannot carry a link or a long text.
func titleName(name string) string {
	n := strings.Join(strings.Fields(webAddress.ReplaceAllString(name, " ")), " ")
	if r := []rune(n); len(r) > maxTitleName {
		n = strings.TrimSpace(string(r[:maxTitleName-1])) + "…"
	}
	return cmpOr(n, "a visitor")
}

func joinInts(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = fmt.Sprint(n)
	}
	return strings.Join(s, ", ")
}

// Busy returns the user's own busy time between after and before, from Principal/getAvailability:
// every event but a secret one (Fluyo never writes secret). It shows an event written a moment ago.
func (c *Calendar) Busy(ctx context.Context, after, before time.Time) ([]Period, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	res, err := c.call(ctx, jmap.Invocation{"Principal/getAvailability", map[string]any{"accountId": c.c.AccountID(), "id": c.c.AccountID(),
		"utcStart": after.UTC().Format("2006-01-02T15:04:05Z"), "utcEnd": before.UTC().Format("2006-01-02T15:04:05Z")}, "0"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []struct {
			UTCStart   time.Time `json:"utcStart"`
			UTCEnd     time.Time `json:"utcEnd"`
			BusyStatus string    `json:"busyStatus"`
		} `json:"list"`
	}
	if err := json.Unmarshal(res[0], &g); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	out := []Period{}
	for _, x := range g.List {
		if x.BusyStatus != "free" {
			out = append(out, Period{Start: x.UTCStart, End: x.UTCEnd})
		}
	}
	return out, nil
}

// Book books a time in the user's calendar for the person in r: it checks the request and the rules,
// reads the user's busy time around the slot, and creates the event with the guest invited
// (needs-action, so Stalwart sends the invitation). booked are the starts already booked through the
// link. The caller serializes bookings per host: Stalwart accepts overlapping events, and the busy
// time read here shows the previous booking at once.
func (c *Calendar) Book(ctx context.Context, b Booking, r BookRequest, booked []time.Time, now time.Time) (Event, error) {
	if err := r.Check(b); err != nil {
		return Event{}, err
	}
	length := time.Duration(r.Minutes) * time.Minute
	if err := b.Free(r.Start, length, nil, booked, now); err != nil {
		return Event{}, err
	}
	busy, err := c.Busy(ctx, r.Start.Add(-time.Duration(b.Before)*time.Minute), r.Start.Add(length+time.Duration(b.After)*time.Minute))
	if err != nil {
		return Event{}, err
	}
	if err := b.Free(r.Start, length, busy, booked, now); err != nil {
		return Event{}, err
	}
	name, email := titleName(r.Name), strings.TrimSpace(r.Email)
	return c.Create(ctx, NewEvent{
		Title: cmpOr(b.Title, "Meeting") + ": " + name, Start: r.Start, End: r.Start.Add(length), TimeZone: b.TimeZone,
		Description: cmpOr(b.note, "Booked through your Fluyo booking link") + " by " + name + " <" + email + ">.",
		Attendees:   []jmap.Address{{Name: name, Email: email}},
	})
}

// bookingKeyName is the description of every booking key in Stalwart, by which BookingKey finds
// the old ones.
const bookingKeyName = "Fluyo booking link: reads your calendars and busy time and books the times visitors pick"

// bookingKeys returns the ids of the account's booking keys; a failure to list them returns none,
// and the new key is made all the same.
func (c *Calendar) bookingKeys(ctx context.Context) []string {
	res, err := c.call(ctx, jmap.Invocation{"x:ApiKey/get", map[string]any{"properties": []string{"id", "description"}}, "0"})
	if err != nil {
		return nil
	}
	var g struct {
		List []struct{ ID, Description string } `json:"list"`
	}
	if json.Unmarshal(res[0], &g) != nil {
		return nil
	}
	var out []string
	for _, k := range g.List {
		if strings.HasPrefix(k.Description, "Fluyo booking link") {
			out = append(out, k.ID)
		}
	}
	return out
}

// bookingPermissions are all a booking key may do: read the host's own calendars and busy time,
// create events, and send their invitations. Stalwart grants sending scheduling messages apart from
// sending mail (calendarSchedulingSend, not emailSend), so the key cannot send mail, read mail,
// change or delete events, or change settings.
var bookingPermissions = []string{
	"authenticate", "jmapCalendarGet", "jmapCalendarEventGet", "jmapCalendarEventCreate",
	"jmapPrincipalGetAvailability", "jmapParticipantIdentityGet", "calendarSchedulingSend",
}

// BookingKey creates a Stalwart API key for this account, limited to bookingPermissions, and returns
// its secret. fluyo serve books with it for visitors of the booking page, who have no token of their
// own, also while the host is signed out. It is a key of its own, apart from the scheduler's.
// Stalwart-specific: x:ApiKey is Stalwart's own object, and a token needs the scope in
// oidc.WebScopes for it; without it BookingKey returns ErrForbidden.
//
// A booking key made before, which fluyo serve dropped or never stored, is destroyed in the same
// request, so no key of an old page stays usable in Stalwart.
func (c *Calendar) BookingKey(ctx context.Context) (string, error) {
	perms := map[string]bool{}
	for _, p := range bookingPermissions {
		perms[p] = true
	}
	set := map[string]any{"create": map[string]any{"k": map[string]any{
		"description": bookingKeyName,
		"permissions": map[string]any{"@type": "Replace", "permissions": perms},
	}}}
	if old := c.bookingKeys(ctx); len(old) > 0 {
		set["destroy"] = old
	}
	res, err := c.call(ctx, jmap.Invocation{"x:ApiKey/set", set, "0"})
	if err != nil {
		return "", err
	}
	var s struct {
		Created map[string]struct {
			Secret string `json:"secret"`
		} `json:"created"`
		NotCreated map[string]setError `json:"notCreated"`
	}
	if err := json.Unmarshal(res[0], &s); err != nil {
		return "", fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	for _, e := range s.NotCreated {
		return "", e.err("booking key")
	}
	if s.Created["k"].Secret == "" {
		return "", fmt.Errorf("%w: no API key secret", jmap.ErrServer)
	}
	return s.Created["k"].Secret, nil
}
