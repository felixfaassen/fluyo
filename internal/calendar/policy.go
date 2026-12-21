package calendar

import (
	"fmt"
	"time"
)

// Policy is the organisation's rule for booking links, set by an admin: whether people may hand out a
// booking link, the longest window and the shortest notice every link keeps to, and whether outside
// agents may book through the API. A person's own page and their offers of times are clamped to it.
type Policy struct {
	Allowed bool `json:"allowed" doc:"People may make a booking link and offer times in a mail; off: every booking page and offer answers 404"`
	Ahead   int  `json:"maxAheadDays" minimum:"1" maximum:"56" doc:"Longest booking window: no booking starts more than this many days from now, at most 8 weeks"`
	Notice  int  `json:"minNoticeMinutes" minimum:"0" maximum:"43200" doc:"Shortest notice: no booking starts sooner than this many minutes from now"`
	Agents  bool `json:"outsideAgents" doc:"Outside agents may book through the API (book-slot and book-offer with agent); off: such a booking answers 403"`
}

// DefaultPolicy is the policy of an organisation whose admin set none: links allowed, the full 8
// weeks, no notice beyond each person's own, and outside agents welcome.
func DefaultPolicy() Policy { return Policy{Allowed: true, Ahead: MaxAhead, Agents: true} }

// Validate checks the ranges the schema holds too, for callers that skip the schema.
func (p Policy) Validate() error {
	if p.Ahead < 1 || p.Ahead > MaxAhead || p.Notice < 0 || p.Notice > 43200 {
		return fmt.Errorf("%w: the window is 1 to %d days and the notice 0 to 43200 minutes", ErrInvalid, MaxAhead)
	}
	return nil
}

// Apply clamps b to the policy: a window no longer and a notice no shorter than the policy's.
func (p Policy) Apply(b Booking) Booking {
	b.Ahead = min(b.Ahead, p.Ahead)
	b.Notice = max(b.Notice, p.Notice)
	return b
}

// CheckStarts checks the starts of an offer of times against the policy at now: none sooner than
// the notice, none past the window.
func (p Policy) CheckStarts(starts []time.Time, now time.Time) error {
	for _, s := range starts {
		switch {
		case s.Before(now.Add(time.Duration(p.Notice) * time.Minute)):
			return fmt.Errorf("%w: your organisation asks at least %d minutes' notice; %s is sooner", ErrInvalid, p.Notice, s.Format(time.RFC3339))
		case s.After(now.AddDate(0, 0, p.Ahead)):
			return fmt.Errorf("%w: your organisation allows times at most %d days ahead; %s is later", ErrInvalid, p.Ahead, s.Format(time.RFC3339))
		}
	}
	return nil
}
