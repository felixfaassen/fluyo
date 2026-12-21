package calendar

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// zone loads an IANA time zone; empty is DefaultTimeZone.
func zone(name string) (*time.Location, error) {
	if name == "" {
		name = DefaultTimeZone
	}
	tz, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		return nil, fmt.Errorf("%w: unknown time zone %q", ErrInvalid, name)
	}
	return tz, nil
}

// span turns JSCalendar's local start, duration and time zone into instants. An event without a
// time zone (all-day or floating) is read in UTC.
// shortcut: a floating event shows at its UTC time; read it in the viewer's zone once a client sends one.
func span(start, duration, tzName string) (time.Time, time.Time, error) {
	tz := time.UTC
	if tzName != "" {
		if l, err := time.LoadLocation(tzName); err == nil {
			tz = l
		}
	}
	s, err := time.ParseInLocation("2006-01-02T15:04:05", start, tz)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("event start %q: %w", start, err)
	}
	days, d, err := parseDuration(cmpOr(duration, "PT0S"))
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return s, s.AddDate(0, 0, days).Add(d), nil
}

// parseDuration reads an ISO 8601 duration as JSCalendar writes it (P1W, P1DT2H, PT30M): weeks and
// days as calendar days, so a day across a clock change stays a day, and the rest as a duration.
func parseDuration(s string) (days int, d time.Duration, err error) {
	rest, ok := strings.CutPrefix(s, "P")
	if !ok || rest == "" {
		return 0, 0, fmt.Errorf("duration %q: want P…", s)
	}
	inTime := false
	for rest != "" {
		if rest[0] == 'T' {
			inTime, rest = true, rest[1:]
			continue
		}
		i := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
		if i <= 0 {
			return 0, 0, fmt.Errorf("duration %q", s)
		}
		n, _ := strconv.Atoi(rest[:i])
		switch unit := rest[i]; {
		case !inTime && unit == 'W':
			days += 7 * n
		case !inTime && unit == 'D':
			days += n
		case inTime && unit == 'H':
			d += time.Duration(n) * time.Hour
		case inTime && unit == 'M':
			d += time.Duration(n) * time.Minute
		case inTime && unit == 'S':
			d += time.Duration(n) * time.Second
		default:
			return 0, 0, fmt.Errorf("duration %q", s)
		}
		rest = rest[i+1:]
	}
	return days, d, nil
}

// isoDuration writes d as an ISO 8601 duration of hours, minutes and seconds: PT1H30M.
func isoDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	out := "PT"
	if h > 0 {
		out += strconv.Itoa(h) + "H"
	}
	if m > 0 {
		out += strconv.Itoa(m) + "M"
	}
	if s > 0 || out == "PT" {
		out += strconv.Itoa(s) + "S"
	}
	return out
}
