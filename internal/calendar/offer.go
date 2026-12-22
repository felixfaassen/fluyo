package calendar

import (
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
	"time"
)

// OfferLengths are the meeting lengths an offer of times may have, in minutes.
var OfferLengths = []int{15, 30, 45, 60}

// MaxOptions is the most times one offer holds.
const MaxOptions = 12

// Guest is who an offer is for: the booking page fills in their name and address, and they may change them.
type Guest struct {
	Name  string `json:"name,omitempty" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Their name"`
	Email string `json:"email,omitempty" maxLength:"320" doc:"Their mail address"`
}

// OfferRequest asks for an offer of a few fixed times for one mail.
type OfferRequest struct {
	Minutes  int         `json:"minutes" enum:"15,30,45,60" doc:"Length of each time, in minutes"`
	Starts   []time.Time `json:"starts" minItems:"1" maxItems:"12" doc:"The times offered, as starts (RFC 3339) on a 5-minute mark, in the future and at most 8 weeks ahead"`
	TimeZone string      `json:"timeZone,omitempty" maxLength:"64" doc:"IANA time zone the mail shows the times in; default the time zone of your booking page, else Europe/Amsterdam"`
	Title    string      `json:"title,omitempty" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Heading of the times, such as A 30-minute call with Noor (the default)"`
	Subject  string      `json:"subject,omitempty" maxLength:"998" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Subject of the mail the times go in: the booking page names the mail, and the booked event carries it as its title"`
	Guest    Guest       `json:"guest,omitzero" doc:"Who the times are for: the booking page fills in their name and address"`
}

// Offer is a few fixed times offered in one mail, under a link of its own. The options hold no time
// in the calendar; the first one booked closes the offer, and the offer ends with the day of its
// last option.
type Offer struct {
	Link     string      `json:"link"`
	Host     string      `json:"host"`
	Name     string      `json:"name"`
	Base     string      `json:"base"` // the origin the links in the mail point at
	Title    string      `json:"title"`
	Subject  string      `json:"subject,omitempty"`
	TimeZone string      `json:"timeZone"`
	Minutes  int         `json:"minutes"`
	Options  []time.Time `json:"options"`
	Guest    Guest       `json:"guest,omitzero"`
	Created  time.Time   `json:"created"`
	Booked   time.Time   `json:"booked,omitzero"` // the option booked; zero while open
	Event    string      `json:"event,omitempty"`
}

// Check validates r at now: the length, the time zone and each start.
func (r OfferRequest) Check(now time.Time) error {
	if !slices.Contains(OfferLengths, r.Minutes) {
		return fmt.Errorf("%w: each time is 15, 30, 45 or 60 minutes", ErrInvalid)
	}
	if _, err := zone(r.TimeZone); err != nil {
		return err
	}
	if len(r.Starts) == 0 || len(r.Starts) > MaxOptions {
		return fmt.Errorf("%w: offer 1 to %d times", ErrInvalid, MaxOptions)
	}
	for i, s := range r.Starts {
		switch {
		case s.Unix()%300 != 0:
			return fmt.Errorf("%w: a time starts on a 5-minute mark", ErrInvalid)
		case !s.After(now):
			return fmt.Errorf("%w: %s has passed", ErrInvalid, s.Format(time.RFC3339))
		case s.After(now.AddDate(0, 0, MaxAhead)):
			return fmt.Errorf("%w: a time lies at most %d days ahead", ErrInvalid, MaxAhead)
		case slices.ContainsFunc(r.Starts[:i], s.Equal):
			return fmt.Errorf("%w: %s is offered twice", ErrInvalid, s.Format(time.RFC3339))
		}
	}
	return nil
}

// OfferTitle is the heading of an offer without one: A 30-minute call with Noor.
func OfferTitle(minutes int, name string) string {
	length := strconv.Itoa(minutes) + "-minute"
	if minutes == 60 {
		length = "1-hour"
	}
	first, _, _ := strings.Cut(strings.TrimSpace(name), " ")
	if first == "" {
		return "A " + length + " call"
	}
	return "A " + length + " call with " + first
}

// Length is the length of each option.
func (o Offer) Length() time.Duration { return time.Duration(o.Minutes) * time.Minute }

// Expires is when the offer ends: the end of the day of its last option, in its time zone.
func (o Offer) Expires() time.Time {
	tz, _ := zone(o.TimeZone)
	if tz == nil || len(o.Options) == 0 {
		return o.Created
	}
	l := slices.MaxFunc(o.Options, time.Time.Compare).In(tz)
	return time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, tz)
}

// Has reports whether start is one of the options.
func (o Offer) Has(start time.Time) bool { return slices.ContainsFunc(o.Options, start.Equal) }

// Booking is the booking rules an option is checked and booked by: any time of day, also across
// midnight, no buffers, notice or daily cap, the offer's one length, so Free answers whether the
// calendar is free then.
// Book also checks the start is an option. The booked event carries the mail's subject.
func (o Offer) Booking() Booking {
	return Booking{
		On: true, Title: cmpOr(o.Subject, "Meeting"), Lengths: []int{o.Minutes}, TimeZone: o.TimeZone, Ahead: MaxAhead,
		note: "Booked from the times you offered in your mail", anyHour: true,
	}
}

// Option is one time of an offer as the public page shows it: free or taken, nothing more.
type Option struct {
	Start time.Time `json:"start" doc:"Start (RFC 3339)"`
	End   time.Time `json:"end" doc:"End (RFC 3339)"`
	Free  bool      `json:"free" doc:"It can be booked now"`
}

// OfferPage is an offer as the public booking page shows it.
type OfferPage struct {
	Name     string    `json:"name" doc:"Who offers the times"`
	Title    string    `json:"title" doc:"Heading of the times"`
	Subject  string    `json:"subject,omitempty" doc:"Subject of the mail the times came in"`
	Sent     time.Time `json:"sent" doc:"When the times were offered"`
	TimeZone string    `json:"timeZone" doc:"IANA time zone of the host"`
	Minutes  int       `json:"minutes" doc:"Length of each time, in minutes"`
	Expires  time.Time `json:"expires" doc:"When the link stops working: the end of the day of the last time"`
	Booked   bool      `json:"booked" doc:"One of the times is booked, and the others are released"`
	Guest    Guest     `json:"guest,omitzero" doc:"Who the times are for, to fill in the form"`
	Options  []Option  `json:"options" doc:"The times, earliest first"`
	Styles   []string  `json:"styles,omitempty" doc:"The style sheets the page loads, in order: the organisation's, then the person's; paths on this server"`
}

// Page is o as the public page shows it at now, with busy the host's busy time over the options and
// pol the organisation's booking policy, whose notice and window an option keeps to.
func (o Offer) Page(pol Policy, busy []Period, now time.Time) OfferPage {
	p := OfferPage{Name: o.Name, Title: o.Title, Subject: o.Subject, Sent: o.Created, TimeZone: o.TimeZone, Minutes: o.Minutes,
		Expires: o.Expires(), Booked: !o.Booked.IsZero(), Guest: o.Guest, Options: []Option{}}
	b := pol.Apply(o.Booking())
	for _, s := range o.Options {
		free := !p.Booked && b.Free(s, o.Length(), busy, nil, now) == nil
		p.Options = append(p.Options, Option{Start: s, End: s.Add(o.Length()), Free: free})
	}
	return p
}

// OptionURL is the link of option n (counted from 1) in the mail: one click opens the booking page
// with that time chosen.
func (o Offer) OptionURL(n int) string { return o.Base + "/t/" + o.Link + "/" + strconv.Itoa(n) }

// Block is the offer as it goes in the mail: plain text, one link per time, grouped by day, and
// the same as HTML, a table of buttons with inline styles and plain links that every mail app shows.
func (o Offer) Block() (text, htm string) {
	tz, _ := zone(o.TimeZone)
	if tz == nil {
		tz = time.UTC
	}
	type day struct {
		name  string
		times []int // option numbers
	}
	var days []day
	for i, s := range o.Options {
		name := s.In(tz).Format("Monday 2 January")
		if len(days) == 0 || days[len(days)-1].name != name {
			days = append(days, day{name: name})
		}
		days[len(days)-1].times = append(days[len(days)-1].times, i+1)
	}
	city := strings.ReplaceAll(o.TimeZone[strings.LastIndex(o.TimeZone, "/")+1:], "_", " ")
	until := o.Expires().Add(-time.Minute).In(tz).Format("2 January")
	clock := func(n int) string { return o.Options[n-1].In(tz).Format("15:04") }

	var t strings.Builder
	t.WriteString(o.Title + ", " + city + " time:\n")
	for _, d := range days {
		t.WriteString("\n" + d.name + "\n")
		for _, n := range d.times {
			t.WriteString(clock(n) + "  " + o.OptionURL(n) + "\n")
		}
	}
	t.WriteString("\nOne click books it. The links work until " + until + ".")

	var h strings.Builder
	h.WriteString(`<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="border-collapse:separate;border:1px solid #d4d9d6;border-radius:12px;margin:8px 0"><tr><td style="padding:16px;font-family:Arial,Helvetica,sans-serif;font-size:15px;line-height:1.5;color:#1f2421">`)
	h.WriteString(`<div style="font-weight:bold;margin-bottom:12px">` + html.EscapeString(o.Title) + `</div>`)
	for _, d := range days {
		h.WriteString(`<div style="font-size:13px;font-weight:bold;color:#5d6661;margin-bottom:6px">` + d.name + `</div><div style="margin-bottom:12px">`)
		for _, n := range d.times {
			h.WriteString(`<a href="` + html.EscapeString(o.OptionURL(n)) + `" style="display:inline-block;min-width:72px;padding:9px 14px;margin:0 8px 8px 0;text-align:center;border:1px solid #2c6a89;border-radius:10px;background:#2c6a89;color:#ffffff;text-decoration:none;font-weight:bold">` + clock(n) + `</a>`)
		}
		h.WriteString(`</div>`)
	}
	h.WriteString(`<div style="font-size:13px;color:#5d6661">` + html.EscapeString(city) + ` time. The link works until ` + until + `.</div></td></tr></table>`)
	return t.String(), h.String()
}

// OfferMade is an offer of times as its sender gets it: the block to put in the mail.
type OfferMade struct {
	Link    string      `json:"link" doc:"The offer's link, the last part of each option's URL"`
	URLs    []string    `json:"urls" doc:"One URL per time, in the order of options: one click opens the booking page with that time chosen"`
	Options []time.Time `json:"options" doc:"The times offered, earliest first"`
	Minutes int         `json:"minutes" doc:"Length of each time"`
	Title   string      `json:"title" doc:"Heading of the times"`
	Expires time.Time   `json:"expires" doc:"When the links stop working: the end of the day of the last time"`
	Booked  time.Time   `json:"booked,omitzero" doc:"The time that was booked; absent while none is"`
	Text    string      `json:"text" doc:"The times as plain text, one link per time: put it in the mail's text as it is. Sent through Fluyo, the HTML part shows it as buttons"`
	HTML    string      `json:"html" doc:"The same as an HTML block, a table with inline styles and plain links, for a mail written elsewhere"`
}

// Made is o as its sender gets it.
func (o Offer) Made() OfferMade {
	text, htm := o.Block()
	m := OfferMade{Link: o.Link, Options: o.Options, Minutes: o.Minutes, Title: o.Title, Expires: o.Expires(), Booked: o.Booked, Text: text, HTML: htm}
	for i := range o.Options {
		m.URLs = append(m.URLs, o.OptionURL(i+1))
	}
	return m
}
