package calendar

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// FreeQuery asks when several people are free together.
type FreeQuery struct {
	People   []string  `json:"people" minItems:"1" maxItems:"19" doc:"Addresses of colleagues on this instance; you are always included"`
	After    time.Time `json:"after" doc:"Start of the period to search (RFC 3339)"`
	Before   time.Time `json:"before" doc:"End of the period to search (RFC 3339), at most 8 weeks after after"`
	Minutes  int       `json:"minutes,omitempty" minimum:"5" maximum:"1440" doc:"Length of the meeting in minutes; default 30"`
	TimeZone string    `json:"timeZone,omitempty" maxLength:"64" doc:"IANA time zone of the working day; default Europe/Amsterdam"`
	DayStart string    `json:"dayStart,omitempty" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" doc:"Start of the working day, HH:MM; default 09:00"`
	DayEnd   string    `json:"dayEnd,omitempty" pattern:"^([01][0-9]|2[0-4]):[0-5][0-9]$" doc:"End of the working day, HH:MM; default 17:00"`
	Weekends bool      `json:"weekends,omitempty" doc:"true: Saturday and Sunday count as working days too"`
}

// Period is a stretch of time.
type Period struct {
	Start time.Time `json:"start" doc:"Start (RFC 3339)"`
	End   time.Time `json:"end" doc:"End (RFC 3339)"`
	Title string    `json:"title,omitempty" doc:"Busy time: the event's title, only where its calendar is shared with you and the event is not private"`
}

// Busy is one person's busy time.
type Busy struct {
	Email string   `json:"email" doc:"Mail address"`
	Busy  []Period `json:"busy" doc:"Busy periods, by start"`
}

// Free is when everyone is free, and each person's busy time.
type Free struct {
	Slots  []Period `json:"slots" doc:"Periods within the working day when everyone is free for at least minutes, earliest first, at most 50"`
	People []Busy   `json:"people" doc:"Each person's busy time, you first"`
}

const maxSlots = 50

// principals looks up the principal id of each address: directory queries are on for the
// instance (deploy/install.sh), so a colleague is found whether or not they ever opened Fluyo.
func (c *Calendar) principals(ctx context.Context, addrs []string) ([]string, error) {
	calls := make([]jmap.Invocation, len(addrs))
	for i, a := range addrs {
		calls[i] = jmap.Invocation{"Principal/query", map[string]any{"accountId": c.c.AccountID(), "filter": map[string]any{"email": a}}, fmt.Sprint(i)}
	}
	res, err := c.call(ctx, calls...)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(addrs))
	for i, a := range addrs {
		var q struct {
			IDs []string `json:"ids"`
		}
		if json.Unmarshal(res[i], &q) != nil || len(q.IDs) == 0 {
			return nil, fmt.Errorf("%w: no one on this instance has the address %s", ErrInvalid, a)
		}
		ids[i] = q.IDs[0]
	}
	return ids, nil
}

// FreeTime finds when the user and the people are free together, from their busy time in one
// request. Busy time counts every event but a secret one, which Stalwart leaves out (Fluyo never
// writes secret); a colleague's private event is busy without a title.
func (c *Calendar) FreeTime(ctx context.Context, q FreeQuery) (Free, error) {
	tz, err := zone(q.TimeZone)
	if err != nil {
		return Free{}, err
	}
	if !q.Before.After(q.After) {
		return Free{}, fmt.Errorf("%w: before must be later than after", ErrInvalid)
	}
	if q.Before.Sub(q.After) > 8*7*24*time.Hour {
		return Free{}, fmt.Errorf("%w: at most 8 weeks at a time", ErrInvalid)
	}
	minutes := q.Minutes
	if minutes == 0 {
		minutes = 30
	}
	dayStart, dayEnd := clock(cmpOr(q.DayStart, "09:00")), clock(cmpOr(q.DayEnd, "17:00"))
	if dayEnd <= dayStart {
		return Free{}, fmt.Errorf("%w: dayEnd must be later than dayStart", ErrInvalid)
	}
	me, err := c.Me(ctx)
	if err != nil {
		return Free{}, err
	}
	addrs := []string{me[0]}
	for _, p := range q.People {
		if p = strings.ToLower(strings.TrimSpace(p)); !slices.Contains(me, p) && !slices.Contains(addrs, p) {
			addrs = append(addrs, p)
		}
	}
	ids, err := c.principals(ctx, addrs[1:])
	if err != nil {
		return Free{}, err
	}
	ids = append([]string{c.c.AccountID()}, ids...)
	calls := make([]jmap.Invocation, len(ids))
	for i, id := range ids {
		calls[i] = jmap.Invocation{"Principal/getAvailability", map[string]any{"accountId": c.c.AccountID(), "id": id,
			"utcStart": q.After.UTC().Format("2006-01-02T15:04:05Z"), "utcEnd": q.Before.UTC().Format("2006-01-02T15:04:05Z"),
			"showDetails": true}, fmt.Sprint(i)}
	}
	res, err := c.call(ctx, calls...)
	if err != nil {
		return Free{}, err
	}
	out := Free{Slots: []Period{}}
	var all []Period
	for i, a := range addrs {
		var g struct {
			List []struct {
				UTCStart   time.Time `json:"utcStart"`
				UTCEnd     time.Time `json:"utcEnd"`
				BusyStatus string    `json:"busyStatus"`
				Event      *struct {
					Title string `json:"title"`
				} `json:"event"`
			} `json:"list"`
		}
		_ = json.Unmarshal(res[i], &g)
		b := Busy{Email: a, Busy: []Period{}}
		for _, x := range g.List {
			if x.BusyStatus == "free" {
				continue
			}
			p := Period{Start: x.UTCStart, End: x.UTCEnd}
			if x.Event != nil {
				p.Title = x.Event.Title
			}
			b.Busy = append(b.Busy, p)
		}
		slices.SortFunc(b.Busy, func(x, y Period) int { return x.Start.Compare(y.Start) })
		all = append(all, b.Busy...)
		out.People = append(out.People, b)
	}
	out.Slots = slots(all, q.After, q.Before, tz, dayStart, dayEnd, time.Duration(minutes)*time.Minute, q.Weekends)
	return out, nil
}

// clock reads HH:MM as time since midnight; the pattern on FreeQuery has checked it.
func clock(s string) time.Duration {
	var h, m int
	_, _ = fmt.Sscanf(s, "%d:%d", &h, &m)
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute
}

// at is the clock time c (since midnight) on day, in day's zone.
func at(day time.Time, c time.Duration) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), int(c/time.Hour), int(c%time.Hour/time.Minute), 0, 0, day.Location())
}

// slots returns the gaps of at least length between busy periods, inside the working day of each
// day between after and before, at most maxSlots.
func slots(busy []Period, after, before time.Time, tz *time.Location, dayStart, dayEnd, length time.Duration, weekends bool) []Period {
	slices.SortFunc(busy, func(x, y Period) int { return x.Start.Compare(y.Start) })
	out := []Period{}
	a := after.In(tz)
	for day := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, tz); day.Before(before) && len(out) < maxSlots; day = day.AddDate(0, 0, 1) {
		if !weekends && (day.Weekday() == time.Saturday || day.Weekday() == time.Sunday) {
			continue
		}
		// Clock times on the day itself, so a clock change keeps 09:00 at 09:00.
		from, to := at(day, dayStart), at(day, dayEnd)
		if from.Before(after) {
			from = after
		}
		if to.After(before) {
			to = before
		}
		for _, b := range busy {
			if !b.End.After(from) || !b.Start.Before(to) {
				continue
			}
			if b.Start.Sub(from) >= length {
				out = append(out, Period{Start: from.In(tz), End: b.Start.In(tz)})
			}
			if b.End.After(from) {
				from = b.End
			}
		}
		if to.Sub(from) >= length {
			out = append(out, Period{Start: from.In(tz), End: to.In(tz)})
		}
	}
	return out[:min(len(out), maxSlots)]
}
