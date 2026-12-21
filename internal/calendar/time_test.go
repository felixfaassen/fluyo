package calendar

import (
	"testing"
	"time"
)

func TestDuration(t *testing.T) {
	for _, c := range []struct {
		in   string
		days int
		d    time.Duration
	}{{"PT1H", 0, time.Hour}, {"PT1H30M", 0, 90 * time.Minute}, {"P1D", 1, 0}, {"P1W", 7, 0}, {"P1DT2H5S", 1, 2*time.Hour + 5*time.Second}, {"PT0S", 0, 0}} {
		days, d, err := parseDuration(c.in)
		if err != nil || days != c.days || d != c.d {
			t.Errorf("parseDuration(%q) = %d %v %v", c.in, days, d, err)
		}
	}
	for _, bad := range []string{"", "P", "1H", "PH", "P1H", "PT1D"} {
		if _, _, err := parseDuration(bad); err == nil {
			t.Errorf("parseDuration(%q) accepted", bad)
		}
	}
	for d, want := range map[time.Duration]string{time.Hour: "PT1H", 90 * time.Minute: "PT1H30M", 0: "PT0S", 26 * time.Hour: "PT26H", 45 * time.Second: "PT45S"} {
		if got := isoDuration(d); got != want {
			t.Errorf("isoDuration(%v) = %s, want %s", d, got, want)
		}
	}
	// A day across the clock change stays a calendar day.
	s, e, err := span("2026-10-24T10:00:00", "P1D", "Europe/Amsterdam")
	if err != nil || e.Sub(s) != 25*time.Hour {
		t.Errorf("span over the clock change: %v %v %v", s, e, err)
	}
}

func TestSlots(t *testing.T) {
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, ams) }
	busy := []Period{{Start: at(14, 10, 0), End: at(14, 11, 0)}, {Start: at(14, 10, 30), End: at(14, 12, 0)}, {Start: at(14, 16, 45), End: at(14, 18, 0)}}
	// Monday 14 to Monday 21 December: Saturday and Sunday skipped, overlapping busy periods merged.
	got := slots(busy, at(14, 0, 0), at(15, 0, 0), ams, 9*time.Hour, 17*time.Hour, time.Hour, false)
	want := []Period{{Start: at(14, 9, 0), End: at(14, 10, 0)}, {Start: at(14, 12, 0), End: at(14, 16, 45)}}
	if len(got) != len(want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].Start.Equal(want[i].Start) || !got[i].End.Equal(want[i].End) {
			t.Fatalf("slots = %v, want %v", got, want)
		}
	}
	if got := slots(nil, at(19, 0, 0), at(21, 0, 0), ams, 9*time.Hour, 17*time.Hour, time.Hour, false); len(got) != 0 {
		t.Errorf("weekend slots: %v", got)
	}
	if got := slots(nil, at(19, 0, 0), at(21, 0, 0), ams, 9*time.Hour, 17*time.Hour, time.Hour, true); len(got) != 2 {
		t.Errorf("weekend slots with weekends: %v", got)
	}
	// The search window cuts the working day.
	got = slots(nil, at(15, 13, 0), at(15, 15, 0), ams, 9*time.Hour, 17*time.Hour, 30*time.Minute, false)
	if len(got) != 1 || !got[0].Start.Equal(at(15, 13, 0)) || !got[0].End.Equal(at(15, 15, 0)) {
		t.Errorf("cut window: %v", got)
	}
}
