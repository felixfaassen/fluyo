package audit

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// Setting is one person's settings; the zero value is the default.
type Setting struct {
	MCP bool `json:"mcp,omitempty"` // AI tools may use the mail through /mcp
	// A person's own fields in the signature; an empty name falls back to their mail identity.
	Name  string `json:"name,omitempty"`
	Role  string `json:"role,omitempty"`
	Phone string `json:"phone,omitempty"`
	// NoSignNew and NoSignReplies turn the signature off for new messages, or replies and forwards.
	NoSignNew     bool `json:"noSignNew,omitempty"`
	NoSignReplies bool `json:"noSignReplies,omitempty"`
	// Signature is the organisation's template; only the Org entry holds it.
	Signature string `json:"signature,omitempty"`
	// HTML, Logo and LogoType are the organisation's HTML signature and its logo (#80); Pictures are
	// the copies of the pictures in its code, by id (a content hash). Only the Org entry holds them.
	// shortcut: the logo and pictures (up to 1 MB each) live in the settings file, which is rewritten on every save; move them to files of their own when saves get frequent.
	HTML     *mail.HTMLSignature `json:"html,omitempty"`
	Logo     []byte              `json:"logo,omitempty"`
	LogoType string              `json:"logoType,omitempty"`
	Pictures map[string]Picture  `json:"pictures,omitempty"`
	// Booking is the person's booking page (#97); BookingLink the unguessable part of its URL, made
	// once and kept, so the link under a signature stays valid; BookingName the name the page shows.
	Booking     *calendar.Booking `json:"booking,omitempty"`
	BookingLink string            `json:"bookingLink,omitempty"`
	BookingName string            `json:"bookingName,omitempty"`
	// BookingPolicy is the organisation's rule for booking links (#105); only the Org entry holds it,
	// and nil is calendar.DefaultPolicy.
	BookingPolicy *calendar.Policy `json:"bookingPolicy,omitempty"`
	// PageStyle is the organisation's look for the public booking and offer pages (#104); only the Org
	// entry holds it. PageCSS is a person's own style sheet on top, served only while PageStyle allows it.
	PageStyle *calendar.PageStyle `json:"pageStyle,omitempty"`
	PageCSS   string              `json:"pageCSS,omitempty"`
	// OrgCalendar is what colleagues see of each other's default calendar (#122); only the Org entry
	// holds it, and nil means no choice was made, so no one's calendar is changed.
	OrgCalendar *OrgCalendar `json:"orgCalendar,omitempty"`
	// OrgShare is the OrgCalendar version Fluyo last applied to this person's default calendar.
	OrgShare *OrgShare `json:"orgShare,omitempty"`
	// Open is where each kind of Office file opens (#153), by kind (word, excel, powerpoint): a
	// person's own choice, or in the Org entry the default for everyone.
	Open map[string]OpenChoice `json:"open,omitempty"`
	// OpenFixed, in the Org entry only: people may not choose for themselves, so everyone opens files
	// the way the default says.
	OpenFixed bool `json:"openFixed,omitempty"`
}

// OpenChoice is where one kind of Office file opens: ask (each time), browser (the editor in the
// browser) or desktop (the desktop program over WebDAV), with when it was chosen and by whom.
type OpenChoice struct {
	How string    `json:"how"`
	At  time.Time `json:"at"`
	By  string    `json:"by,omitempty"`
}

// OrgCalendar is the organisation's choice of what colleagues see by default.
type OrgCalendar struct {
	Details bool `json:"details"` // titles, times and places; false: only free and busy
	Version int  `json:"version"` // raised on every change, so each person's calendar follows it once
}

// OrgShare records the OrgCalendar version applied to one person's default calendar.
type OrgShare struct {
	Version int  `json:"version"`
	Limit   bool `json:"limit,omitempty"` // not applied: the calendar has the most shares Stalwart allows
}

// Picture is a stored picture of the HTML signature: PNG, JPEG or GIF.
type Picture struct {
	Data []byte `json:"data"`
	Type string `json:"type"`
}

// Org is the entry for the whole instance; no Stalwart account name starts with @.
const Org = "@org"

// Settings holds every person's settings in one JSON file next to the grants.
type Settings struct {
	mu   sync.Mutex
	path string
	all  map[string]Setting // person → settings
}

// OpenSettings reads the settings file; a missing file holds only defaults.
func OpenSettings(path string) (*Settings, error) {
	s := &Settings{path: path, all: map[string]Setting{}}
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator's own data path
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(b, &s.all)
}

// Get returns person's settings.
func (s *Settings) Get(person string) Setting {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all[person]
}

// Put stores person's settings; on a write failure the old ones stay.
func (s *Settings) Put(person string, v Setting) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.all[person]
	s.all[person] = v
	if err := writeAtomic(s.path, s.all); err != nil {
		if had {
			s.all[person] = old
		} else {
			delete(s.all, person)
		}
		return err
	}
	return nil
}

// Update changes person's settings with f under the settings lock, so two writers of one entry
// (the booking policy and the signature, both in Org) never write back each other's old value. On a
// write failure the old settings stay.
func (s *Settings) Update(person string, f func(*Setting)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.all[person]
	v := old
	f(&v)
	s.all[person] = v
	if err := writeAtomic(s.path, s.all); err != nil {
		if had {
			s.all[person] = old
		} else {
			delete(s.all, person)
		}
		return err
	}
	return nil
}

// ByBookingLink returns the person whose booking page has link, and their settings.
func (s *Settings) ByBookingLink(link string) (string, Setting, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if link == "" {
		return "", Setting{}, false
	}
	for p, v := range s.all {
		if p != Org && v.BookingLink == link {
			return p, v, true
		}
	}
	return "", Setting{}, false
}

// People returns the people who filled in a field of their signature, sorted.
func (s *Settings) People() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for p, v := range s.all {
		if p != Org && (v.Name != "" || v.Role != "" || v.Phone != "") {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// OpenChosen counts the people who chose for themselves where a kind of Office file opens.
func (s *Settings) OpenChosen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for p, v := range s.all {
		if p != Org && len(v.Open) > 0 {
			n++
		}
	}
	return n
}

// OrgShares counts the people whose default calendar has the OrgCalendar version applied, and those
// Fluyo could not apply it for because their calendar is at the share limit.
func (s *Settings) OrgShares(version int) (applied, limit int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p, v := range s.all {
		if p == Org || v.OrgShare == nil || v.OrgShare.Version != version {
			continue
		}
		if v.OrgShare.Limit {
			limit++
		} else {
			applied++
		}
	}
	return applied, limit
}
