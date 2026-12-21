package calendar

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var ams = mustZone("Europe/Amsterdam")

func mustZone(n string) *time.Location {
	tz, err := time.LoadLocation(n)
	if err != nil {
		panic(err)
	}
	return tz
}

// clocks renders slots as local start times, "Mon 14 09:00", for a readable comparison.
func clocks(ps []Period, tz *time.Location) string {
	var s []string
	for _, p := range ps {
		s = append(s, p.Start.In(tz).Format("Mon 2 15:04"))
	}
	return strings.Join(s, ", ")
}

// oneDay offers Monday 09:00 to 12:00 only, with the given buffers, no notice and no cap.
func oneDay(before, after int) Booking {
	return Booking{On: true, Lengths: []int{30}, TimeZone: "Europe/Amsterdam", Before: before, After: after, Ahead: 60,
		Hours: Week{Mon: []Window{{"09:00", "12:00"}}}}
}

func TestSlotsBuffers(t *testing.T) {
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, ams)
	from, before := time.Date(2026, 12, 14, 0, 0, 0, 0, ams), time.Date(2026, 12, 15, 0, 0, 0, 0, ams)

	// Without buffers: a slot every 30 minutes.
	got := clocks(oneDay(0, 0).Slots(nil, nil, 30*time.Minute, from, before, now), ams)
	if want := "Mon 14 09:00, Mon 14 09:30, Mon 14 10:00, Mon 14 10:30, Mon 14 11:00, Mon 14 11:30"; got != want {
		t.Errorf("no buffers: %s, want %s", got, want)
	}
	// 15 minutes before and after: one every 45 minutes, as on the canvas (09:00, 09:45, 10:30, 11:15).
	got = clocks(oneDay(15, 15).Slots(nil, nil, 30*time.Minute, from, before, now), ams)
	if want := "Mon 14 09:00, Mon 14 09:45, Mon 14 10:30, Mon 14 11:15"; got != want {
		t.Errorf("15/15: %s, want %s", got, want)
	}
	// A meeting 10:00–10:30 takes 09:45 (its buffer after reaches 10:00) and 10:30 (the buffer before
	// starts at 10:15); a meeting ending at 09:00 sharp leaves 09:00 only without a buffer before.
	busy := []Period{{Start: time.Date(2026, 12, 14, 10, 0, 0, 0, ams), End: time.Date(2026, 12, 14, 10, 30, 0, 0, ams)}}
	got = clocks(oneDay(15, 15).Slots(busy, nil, 30*time.Minute, from, before, now), ams)
	if want := "Mon 14 09:00, Mon 14 11:15"; got != want {
		t.Errorf("with a meeting: %s, want %s", got, want)
	}
	early := []Period{{Start: time.Date(2026, 12, 14, 8, 0, 0, 0, ams), End: time.Date(2026, 12, 14, 9, 0, 0, 0, ams)}}
	if got := clocks(oneDay(0, 0).Slots(early, nil, 30*time.Minute, from, before, now), ams); !strings.HasPrefix(got, "Mon 14 09:00") {
		t.Errorf("a meeting ending at the slot's start, no buffer: %s", got)
	}
	if got := clocks(oneDay(15, 0).Slots(early, nil, 30*time.Minute, from, before, now), ams); strings.Contains(got, "09:00") {
		t.Errorf("a meeting ending at the slot's start, 15 before: %s", got)
	}
	// A slot never runs past the window's end: a 60-minute meeting in 09:00–12:00 at 15/15.
	got = clocks(oneDay(15, 15).Slots(nil, nil, time.Hour, from, before, now), ams)
	if want := "Mon 14 09:00, Mon 14 10:15"; got != want {
		t.Errorf("an hour: %s, want %s", got, want)
	}
}

func TestSlotsNoticeAheadAndCap(t *testing.T) {
	b := oneDay(0, 0)
	b.Notice, b.Ahead = 24*60, 8
	now := time.Date(2026, 12, 13, 10, 10, 0, 0, ams) // Sunday 10:10
	from, before := time.Date(2026, 12, 13, 0, 0, 0, 0, ams), time.Date(2026, 12, 29, 0, 0, 0, 0, ams)
	got := b.Slots(nil, nil, 30*time.Minute, from, before, now)
	// A day's notice leaves Monday from 10:30 on; eight days ahead ends before Monday the 21st 10:10.
	if c := clocks(got, ams); !strings.HasPrefix(c, "Mon 14 10:30, Mon 14 11:00, Mon 14 11:30, Mon 21 09:00, Mon 21 09:30, Mon 21 10:00") || strings.Contains(c, "Mon 21 10:30") || strings.Contains(c, "Mon 28") {
		t.Errorf("notice and ahead: %s", c)
	}
	// Two bookings on Monday the 14th with a cap of two: that day offers nothing more.
	b.PerDay = 2
	booked := []time.Time{time.Date(2026, 12, 14, 9, 0, 0, 0, ams), time.Date(2026, 12, 14, 9, 30, 0, 0, ams)}
	if c := clocks(b.Slots(nil, booked, 30*time.Minute, from, before, now), ams); strings.Contains(c, "Mon 14") || !strings.Contains(c, "Mon 21") {
		t.Errorf("cap: %s", c)
	}
}

func TestSlotsTimeZonesAndClockChange(t *testing.T) {
	// The host works 09:00–10:00 in New York; the slots are New York's 09:00 and 09:30, which is 15:00 in Amsterdam.
	b := Booking{Lengths: []int{30}, TimeZone: "America/New_York", Ahead: 365, Hours: Week{Mon: []Window{{"09:00", "10:00"}}}}
	ny := mustZone("America/New_York")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got := b.Slots(nil, nil, 30*time.Minute, time.Date(2026, 12, 14, 0, 0, 0, 0, ams), time.Date(2026, 12, 15, 12, 0, 0, 0, ams), now)
	if c := clocks(got, ny); c != "Mon 14 09:00, Mon 14 09:30" {
		t.Errorf("New York hours: %s", c)
	}
	if c := clocks(got, ams); c != "Mon 14 15:00, Mon 14 15:30" {
		t.Errorf("in Amsterdam: %s", c)
	}

	// Amsterdam goes from summer to winter time on Sunday 25 October 2026: 09:00 stays 09:00 local
	// on both sides, so the UTC offset of the first slot moves by an hour.
	b = Booking{Lengths: []int{60}, TimeZone: "Europe/Amsterdam", Ahead: 365, Hours: Week{Sat: []Window{{"09:00", "10:00"}}, Mon: []Window{{"09:00", "10:00"}}}}
	got = b.Slots(nil, nil, time.Hour, time.Date(2026, 10, 24, 0, 0, 0, 0, ams), time.Date(2026, 10, 27, 0, 0, 0, 0, ams), now)
	if c := clocks(got, ams); c != "Sat 24 09:00, Mon 26 09:00" {
		t.Fatalf("across the clock change: %s", c)
	}
	if got[0].Start.UTC().Hour() != 7 || got[1].Start.UTC().Hour() != 8 {
		t.Errorf("UTC hours %v, %v: want 07:00 in summer time and 08:00 in winter time", got[0].Start.UTC(), got[1].Start.UTC())
	}

	// On the night the clock springs forward (29 March 2026, 02:00 → 03:00) a window 01:00–04:00
	// holds two real hours: 01:00 and 03:00, never the missing 02:00.
	b = Booking{Lengths: []int{60}, TimeZone: "Europe/Amsterdam", Ahead: 365, Hours: Week{Sun: []Window{{"01:00", "04:00"}}}}
	got = b.Slots(nil, nil, time.Hour, time.Date(2026, 3, 29, 0, 0, 0, 0, ams), time.Date(2026, 3, 30, 0, 0, 0, 0, ams), now)
	if c := clocks(got, ams); c != "Sun 29 01:00, Sun 29 03:00" {
		t.Errorf("spring forward: %s", c)
	}
}

func TestFreeAndCheck(t *testing.T) {
	b := oneDay(15, 15)
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, ams)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 14, h, m, 0, 0, ams) }
	// Any start inside the hours that the calendar leaves free, not only the slot grid.
	if err := b.Free(at(10, 5), 30*time.Minute, nil, nil, now); err != nil {
		t.Errorf("10:05: %v", err)
	}
	for name, start := range map[string]time.Time{"before the window": at(8, 45), "past its end": at(11, 45), "Tuesday": at(10, 0).AddDate(0, 0, 1), "in the past": now.Add(-time.Hour)} {
		if err := b.Free(start, 30*time.Minute, nil, nil, now); !errors.Is(err, ErrTaken) {
			t.Errorf("%s: %v, want ErrTaken", name, err)
		}
	}
	busy := []Period{{Start: at(11, 0), End: at(12, 0)}}
	if err := b.Free(at(10, 20), 30*time.Minute, busy, nil, now); !errors.Is(err, ErrTaken) {
		t.Errorf("10:20 with 11:00 busy and 15 after: %v", err)
	}

	r := BookRequest{Start: at(10, 0), Minutes: 30, Name: "Yara Haddad", Email: "yara@example.com"}
	if err := r.Check(b); err != nil {
		t.Errorf("a good request: %v", err)
	}
	for name, bad := range map[string]BookRequest{
		"length not offered": {Start: at(10, 0), Minutes: 45, Name: "Y", Email: "y@example.com"},
		"off the 5 minutes":  {Start: at(10, 1), Minutes: 30, Name: "Y", Email: "y@example.com"},
		"blank name":         {Start: at(10, 0), Minutes: 30, Name: "  ", Email: "y@example.com"},
		"bad address":        {Start: at(10, 0), Minutes: 30, Name: "Y", Email: "yara"},
		"line break":         {Start: at(10, 0), Minutes: 30, Name: "Y", Email: "y@example.com\r\nBcc: z@example.com"},
		"tab":                {Start: at(10, 0), Minutes: 30, Name: "Y", Email: "y@exa\tmple.com"},
		"two addresses":      {Start: at(10, 0), Minutes: 30, Name: "Y", Email: "y@example.com,z@example.com"},
		"semicolon":          {Start: at(10, 0), Minutes: 30, Name: "Y", Email: "y@example.com;z@example.com"},
		"second @":           {Start: at(10, 0), Minutes: 30, Name: "Y", Email: "y@z@example.com"},
		"control character":  {Start: at(10, 0), Minutes: 30, Name: "Y", Email: "y\x00@example.com"},
	} {
		if err := bad.Check(b); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}

func TestValidateBooking(t *testing.T) {
	if err := DefaultBooking().Validate(); err != nil {
		t.Fatalf("default: %v", err)
	}
	for name, change := range map[string]func(*Booking){
		"unknown zone":    func(b *Booking) { b.TimeZone = "Mars/Olympus" },
		"no lengths":      func(b *Booking) { b.Lengths = nil },
		"odd length":      func(b *Booking) { b.Lengths = []int{7} },
		"length twice":    func(b *Booking) { b.Lengths = []int{30, 30} },
		"backwards":       func(b *Booking) { b.Hours.Mon = []Window{{"12:00", "09:00"}} },
		"overlapping":     func(b *Booking) { b.Hours.Tue = []Window{{"09:00", "12:00"}, {"11:00", "13:00"}} },
		"ahead too short": func(b *Booking) { b.Ahead = 0 },
		"ahead too far":   func(b *Booking) { b.Ahead = MaxAhead + 1 },
	} {
		b := DefaultBooking()
		change(&b)
		if err := b.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	far := DefaultBooking()
	far.Ahead = MaxAhead + 1
	if err := far.Validate(); err == nil || !strings.Contains(err.Error(), "1 to 56 days") {
		t.Errorf("the reach message names MaxAhead: %v", err)
	}
	b := DefaultBooking()
	b.Hours.Sun = []Window{{"20:00", "24:00"}}
	if err := b.Validate(); err != nil {
		t.Errorf("until midnight: %v", err)
	}
	got := b.Slots(nil, nil, time.Hour, time.Date(2026, 12, 13, 0, 0, 0, 0, ams), time.Date(2026, 12, 14, 0, 0, 0, 0, ams), time.Date(2026, 12, 1, 0, 0, 0, 0, ams))
	if c := clocks(got, ams); c != "Sun 13 20:00, Sun 13 21:15, Sun 13 22:30" {
		t.Errorf("until midnight: %s", c)
	}
}

// The visitor's name in the title and subject of the invitation carries no web address and no long text.
func TestTitleName(t *testing.T) {
	for in, want := range map[string]string{
		"Yara Haddad":                       "Yara Haddad",
		"  Yara   Haddad ":                  "Yara Haddad",
		"Claim your refund at evil.example": "Claim your refund at",
		"Win https://evil.example/x now":    "Win now",
		"www.evil.example":                  "a visitor",
		"J. de Wit":                         "J. de Wit",
		strings.Repeat("a", 80):             strings.Repeat("a", maxTitleName-1) + "…",
	} {
		if got := titleName(in); got != want {
			t.Errorf("titleName(%q) = %q, want %q", in, got, want)
		}
	}
}
