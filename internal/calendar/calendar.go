// Package calendar holds the calendar and contact functions every Fluyo surface calls: list
// calendars and events, create, change and delete events with their invitations, answer an
// invitation, find free time for several people, and read and write contacts. It works on one
// user's JMAP client (JMAP for Calendars and Contacts) and keeps no state of its own; CalDAV and
// CardDAV stay for third-party apps, which see the same data.
package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the API image has no zoneinfo; events need IANA time zones

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// ErrNotFound means the event, calendar or contact does not exist for this user.
var ErrNotFound = errors.New("not found")

// ErrInvalid is a mistake in the caller's input; its message is safe to show.
var ErrInvalid = errors.New("invalid input")

// ErrForbidden means the user may not do this, such as writing to a calendar shared read-only.
var ErrForbidden = errors.New("forbidden")

// ErrScope means the access token predates calendars and contacts: the user signs in again.
var ErrScope = errors.New("the sign-in does not cover calendars and contacts")

// ErrUnread means Create made the event, and sent its invitations, but could not read it back; the
// event Create returns with it holds what was sent.
var ErrUnread = errors.New("the event was made but could not be read back")

// DefaultTimeZone is the time zone of a new event and of find-free-time when the caller names none.
const DefaultTimeZone = "Europe/Amsterdam"

// Calendar is one user's calendars and contacts.
type Calendar struct {
	c      *jmap.Client
	me     []string        // the user's own calendar addresses, lower case; the first is the default
	others map[string]bool // calendar addresses of the user's that the directory gives another principal: a group's
	org    Org             // the organisation's groups, whose accounts the lists leave out (Hiding)
}

// New wraps a JMAP client bound to one user's access token.
func New(c *jmap.Client) *Calendar { return &Calendar{c: c} }

// Cal is one calendar: the user's own or one shared with them.
type Cal struct {
	ID       string `json:"id" doc:"Calendar id; a calendar someone shared with you has its account in front: account.id"`
	Name     string `json:"name" doc:"Name"`
	Color    string `json:"color,omitempty" doc:"Color as the calendar app set it, such as #3a87ad"`
	Owner    string `json:"owner" doc:"Whose calendar it is: the account's name, an address or a group"`
	Mine     bool   `json:"mine" doc:"True for your own calendars"`
	Default  bool   `json:"default,omitempty" doc:"True for the calendar a new event goes to"`
	ReadOnly bool   `json:"readOnly" doc:"True when you may read the calendar but not change its events"`
	Org      bool   `json:"org,omitempty" doc:"True for a calendar of the organisation, shared with everyone by the Fluyo admins"`
}

// Attendee is one participant of an event.
type Attendee struct {
	Email     string `json:"email" doc:"Mail address"`
	Name      string `json:"name,omitempty" doc:"Display name"`
	Status    string `json:"status" doc:"needs-action (no answer yet), accepted, declined, tentative or delegated"`
	Organizer bool   `json:"organizer,omitempty" doc:"True for the person who organizes the event"`
}

// Event is one event. An event a colleague marked private comes back as busy time only: start,
// end and privacy, without title, location, description or attendees.
type Event struct {
	ID          string     `json:"id" doc:"Event id; an event in a calendar someone shared with you has its account in front: account.id. In a list with recurring events, an occurrence has an id of its own"`
	CalendarIDs []string   `json:"calendarIds" doc:"The calendars it is in"`
	Title       string     `json:"title" doc:"Title; empty for a colleague's private event"`
	Start       time.Time  `json:"start" doc:"Start (RFC 3339)"`
	End         time.Time  `json:"end" doc:"End (RFC 3339)"`
	TimeZone    string     `json:"timeZone,omitempty" doc:"IANA time zone the event was planned in; empty for an all-day or floating event"`
	AllDay      bool       `json:"allDay,omitempty" doc:"True for an event without a time of day"`
	Location    string     `json:"location,omitempty" doc:"Where"`
	Description string     `json:"description,omitempty" doc:"Description, plain text"`
	Privacy     string     `json:"privacy" doc:"public, private (others see busy time only) or secret (written by another app; counts as free time)"`
	Recurring   bool       `json:"recurring,omitempty" doc:"True for an event that repeats"`
	Organizer   string     `json:"organizer,omitempty" doc:"Address of the organizer, for an event with attendees"`
	Attendees   []Attendee `json:"attendees,omitempty" doc:"Everyone invited, the organizer included"`
}

// NewEvent is an event to create. Every attendee gets an invitation by mail.
type NewEvent struct {
	Calendar    string         `json:"calendar,omitempty" maxLength:"255" doc:"Calendar id from list-calendars; default: your default calendar"`
	Title       string         `json:"title" minLength:"1" maxLength:"1000" doc:"Title"`
	Start       time.Time      `json:"start" doc:"Start (RFC 3339)"`
	End         time.Time      `json:"end" doc:"End (RFC 3339), after start"`
	TimeZone    string         `json:"timeZone,omitempty" maxLength:"64" doc:"IANA time zone the event is planned in, such as Europe/Amsterdam (the default)"`
	Location    string         `json:"location,omitempty" maxLength:"1000" doc:"Where"`
	Description string         `json:"description,omitempty" maxLength:"100000" doc:"Description, plain text"`
	Private     bool           `json:"private,omitempty" doc:"true: colleagues who see your calendar see busy time only"`
	Attendees   []jmap.Address `json:"attendees,omitempty" maxItems:"19" doc:"People to invite; each gets an invitation by mail and answers it"`
}

// EventChange changes an event; absent fields stay as they are. A new start without an end moves
// the event and keeps its length. When the time changes, every attendee is asked again.
type EventChange struct {
	Title           *string        `json:"title,omitempty" minLength:"1" maxLength:"1000" doc:"New title"`
	Start           *time.Time     `json:"start,omitempty" doc:"New start (RFC 3339); without end the event keeps its length"`
	End             *time.Time     `json:"end,omitempty" doc:"New end (RFC 3339)"`
	TimeZone        *string        `json:"timeZone,omitempty" maxLength:"64" doc:"New IANA time zone"`
	Location        *string        `json:"location,omitempty" maxLength:"1000" doc:"New location; empty removes it"`
	Description     *string        `json:"description,omitempty" maxLength:"100000" doc:"New description; empty removes it"`
	Private         *bool          `json:"private,omitempty" doc:"true: busy time only for colleagues; false: public"`
	AddAttendees    []jmap.Address `json:"addAttendees,omitempty" maxItems:"19" doc:"People to invite as well; each gets an invitation"`
	RemoveAttendees []string       `json:"removeAttendees,omitempty" maxItems:"20" doc:"Addresses to take off the event; each gets a cancellation"`
}

// Statuses are the answers to an invitation.
var Statuses = []string{"accepted", "declined", "tentative"}

// --- ids ---

// join gives an id in another account its account in front; ids in the user's own account stay bare.
func (c *Calendar) join(acct, id string) string {
	if acct == c.c.AccountID() {
		return id
	}
	return acct + "." + id
}

// split undoes join. JMAP ids cannot hold a dot, so the first one separates account and id.
func (c *Calendar) split(id string) (acct, local string) {
	if a, l, ok := strings.Cut(id, "."); ok {
		return a, l
	}
	return c.c.AccountID(), id
}

// --- calls ---

// call sends calls and maps JMAP failures to the package's errors.
func (c *Calendar) call(ctx context.Context, calls ...jmap.Invocation) ([]json.RawMessage, error) {
	res, err := c.c.Call(ctx, calls...)
	switch {
	case err == nil:
		return res, nil
	case strings.HasSuffix(err.Error(), ": unknownMethod"), strings.HasSuffix(err.Error(), ": unknownCapability"):
		return nil, ErrScope // the token's scopes leave calendars and contacts out of the session
	case strings.HasSuffix(err.Error(), ": accountNotFound"):
		return nil, ErrNotFound
	case strings.HasSuffix(err.Error(), ": forbidden"):
		return nil, ErrForbidden
	}
	return nil, err
}

// setError is a SetError of a /set answer.
type setError struct {
	Type       string   `json:"type"`
	Properties []string `json:"properties"`
}

func (e setError) err(what string) error {
	switch e.Type {
	case "notFound":
		return ErrNotFound
	case "forbidden", "accountReadOnly":
		return ErrForbidden
	case "invalidProperties":
		return fmt.Errorf("%w: the calendar server refused the %s (%s)", ErrInvalid, what, strings.Join(e.Properties, ", "))
	case "overQuota", "tooLarge", "rateLimit":
		return fmt.Errorf("%w: the calendar server refused the %s (%s)", ErrInvalid, what, e.Type)
	}
	return fmt.Errorf("%w: %s %s", jmap.ErrServer, what, e.Type)
}

type setResult struct {
	Created      map[string]struct{ ID string } `json:"created"`
	NotCreated   map[string]setError            `json:"notCreated"`
	NotUpdated   map[string]setError            `json:"notUpdated"`
	NotDestroyed map[string]setError            `json:"notDestroyed"`
}

// set sends one /set call and returns the server's id for a created item, the only id it trusts:
// a query right after a write may not see it yet, because the search index lags.
func (c *Calendar) set(ctx context.Context, method, what string, args map[string]any) (string, error) {
	res, err := c.call(ctx, jmap.Invocation{method, args, "0"})
	if err != nil {
		return "", err
	}
	var r setResult
	if err := json.Unmarshal(res[0], &r); err != nil {
		return "", fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	for _, m := range []map[string]setError{r.NotCreated, r.NotUpdated, r.NotDestroyed} {
		for _, e := range m {
			return "", e.err(what)
		}
	}
	for _, x := range r.Created {
		return x.ID, nil
	}
	return "", nil
}

// Me returns the user's own calendar addresses, the account's own address (jmap.Client.OwnAddress)
// first: the user organises from it, as they send mail from it. Stalwart lists a calendar address
// for each address the user may organise from, those of the groups they are in included; Me keeps
// the addresses that are the user's own (jmap.Client.OwnAddresses), so an invitation to a group is
// no invitation to the user.
//
// Stalwart stores the calendar addresses once, when they are first read, and never refreshes
// them: after an administrator renames the account, the stored default is the old address and the
// new one is missing, and Stalwart then sends no invitation for an event the user organises. When
// the stored default is not the account's own address, Me makes it so with the user's token
// (refreshIdentity); a token that may not, such as a booking key, leaves Stalwart's list as it is.
func (c *Calendar) Me(ctx context.Context) ([]string, error) {
	if c.me != nil {
		return c.me, nil
	}
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	res, err := c.call(ctx, jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": c.c.AccountID()}, "0"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []struct {
			ID              string `json:"id"`
			CalendarAddress string `json:"calendarAddress"`
			IsDefault       bool   `json:"isDefault"`
		} `json:"list"`
	}
	_ = json.Unmarshal(res[0], &g)
	var addrs []string
	var def, primaryID string
	primary, err := c.c.OwnAddress(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range g.List {
		a := strings.ToLower(strings.TrimPrefix(p.CalendarAddress, "mailto:"))
		addrs = append(addrs, a)
		if p.IsDefault {
			def = a
		}
		if a == primary {
			primaryID = p.ID
		}
	}
	own, others, err := c.c.OwnAddresses(ctx, addrs)
	if err != nil {
		return nil, err
	}
	if def != primary {
		c.refreshIdentity(ctx, primary, primaryID)
	}
	me := []string{primary}
	for _, a := range addrs {
		if own[a] && !slices.Contains(me, a) {
			me = append(me, a)
		}
	}
	c.others, c.me = others, me
	return me, nil
}

// refreshIdentity makes the account's own address the default calendar address: the one with id,
// or a new one when id is empty. A token that may not change calendar addresses, such as a booking
// key, leaves them as they are; any other failure is logged, and the next Me tries again. Two first
// calls at the same time after a rename can both create the address, which leaves Stalwart a
// duplicate calendar address; it organises and receives the same.
func (c *Calendar) refreshIdentity(ctx context.Context, addr, id string) {
	set := map[string]any{"accountId": c.c.AccountID(), "onSuccessSetIsDefault": id}
	if id == "" {
		set["create"] = map[string]any{"own": map[string]any{"calendarAddress": "mailto:" + addr}}
		set["onSuccessSetIsDefault"] = "#own"
	}
	if _, err := c.set(ctx, "ParticipantIdentity/set", "calendar address", set); err != nil && !errors.Is(err, ErrForbidden) {
		slog.Warn("calendar: making the own address the default calendar address", "err", err)
	}
}

// calAccounts lists the session's accounts with calendars: the user's own first. The everyone
// group's account is left out: every member holds it in their session, with full rights.
func (c *Calendar) calAccounts(ctx context.Context) ([]string, map[string]jmap.Account, error) {
	all, err := c.c.Accounts(ctx)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	for id, a := range all {
		if c.org.Everyone != "" && strings.EqualFold(a.Name, c.org.Everyone) {
			continue
		}
		if _, ok := a.Capabilities["urn:ietf:params:jmap:calendars"]; ok && id != c.c.AccountID() {
			ids = append(ids, id)
		}
	}
	if _, ok := all[c.c.AccountID()].Capabilities["urn:ietf:params:jmap:calendars"]; !ok {
		return nil, nil, ErrScope
	}
	slices.Sort(ids)
	return append([]string{c.c.AccountID()}, ids...), all, nil
}

// --- calendars ---

// Calendars lists the user's own calendars and those shared with them. In the calendars group's
// account only the organisation's calendars count: the group's own default calendar is left out.
func (c *Calendar) Calendars(ctx context.Context) ([]Cal, error) {
	ids, accts, err := c.calAccounts(ctx)
	if err != nil {
		return nil, err
	}
	calls := make([]jmap.Invocation, len(ids))
	for i, a := range ids {
		calls[i] = jmap.Invocation{"Calendar/get", map[string]any{"accountId": a}, fmt.Sprint(i)}
	}
	res, err := c.call(ctx, calls...)
	if err != nil {
		return nil, err
	}
	out := []Cal{}
	for i, a := range ids {
		var g struct {
			List []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Color     string `json:"color"`
				IsDefault bool   `json:"isDefault"`
				MyRights  struct {
					MayWriteAll bool `json:"mayWriteAll"`
				} `json:"myRights"`
			} `json:"list"`
		}
		_ = json.Unmarshal(res[i], &g)
		org := c.org.Calendars != "" && strings.EqualFold(accts[a].Name, c.org.Calendars)
		for _, x := range g.List {
			if org && x.IsDefault {
				continue
			}
			out = append(out, Cal{
				ID: c.join(a, x.ID), Name: x.Name, Color: x.Color, Owner: accts[a].Name, Mine: a == c.c.AccountID(),
				Default: x.IsDefault && a == c.c.AccountID(), ReadOnly: !x.MyRights.MayWriteAll, Org: org,
			})
		}
	}
	return out, nil
}

// --- events ---

// jsEvent is the part of a JSCalendar event Fluyo reads.
type jsEvent struct {
	ID                       string                           `json:"id"`
	CalendarIDs              map[string]bool                  `json:"calendarIds"`
	Title                    string                           `json:"title"`
	Description              string                           `json:"description"`
	Start                    string                           `json:"start"`
	Duration                 string                           `json:"duration"`
	TimeZone                 string                           `json:"timeZone"`
	ShowWithoutTime          bool                             `json:"showWithoutTime"`
	Privacy                  string                           `json:"privacy"`
	Locations                map[string]struct{ Name string } `json:"locations"`
	RecurrenceRule           json.RawMessage                  `json:"recurrenceRule"` // JSCalendar 2 as Stalwart speaks it: one rule
	RecurrenceID             string                           `json:"recurrenceId"`
	OrganizerCalendarAddress string                           `json:"organizerCalendarAddress"`
	Participants             map[string]participant           `json:"participants"`
}

type participant struct {
	CalendarAddress     string          `json:"calendarAddress"`
	Name                string          `json:"name"`
	Roles               map[string]bool `json:"roles"`
	ParticipationStatus string          `json:"participationStatus"`
}

func (p participant) email() string {
	return strings.ToLower(strings.TrimPrefix(p.CalendarAddress, "mailto:"))
}

var eventProps = []string{"id", "calendarIds", "title", "description", "start", "duration", "timeZone", "showWithoutTime",
	"privacy", "locations", "recurrenceRule", "recurrenceId", "organizerCalendarAddress", "participants"}

// event turns a JSCalendar event into an Event.
func (c *Calendar) event(acct string, e jsEvent) (Event, error) {
	start, end, err := span(e.Start, e.Duration, e.TimeZone)
	if err != nil {
		return Event{}, err
	}
	out := Event{
		ID: c.join(acct, e.ID), Title: e.Title, Description: e.Description, Start: start, End: end, TimeZone: e.TimeZone,
		AllDay: e.ShowWithoutTime, Privacy: cmpOr(e.Privacy, "public"), Recurring: len(e.RecurrenceRule) > 0 && string(e.RecurrenceRule) != "null" || e.RecurrenceID != "",
		Organizer: strings.ToLower(strings.TrimPrefix(e.OrganizerCalendarAddress, "mailto:")), CalendarIDs: []string{},
	}
	for id := range e.CalendarIDs {
		out.CalendarIDs = append(out.CalendarIDs, c.join(acct, id))
	}
	slices.Sort(out.CalendarIDs)
	var locs []string
	for _, k := range slices.Sorted(maps.Keys(e.Locations)) {
		if n := e.Locations[k].Name; n != "" {
			locs = append(locs, n)
		}
	}
	out.Location = strings.Join(locs, "; ")
	for _, k := range slices.Sorted(maps.Keys(e.Participants)) {
		p := e.Participants[k]
		out.Attendees = append(out.Attendees, Attendee{Email: p.email(), Name: p.Name, Status: cmpOr(p.ParticipationStatus, "needs-action"),
			Organizer: p.Roles["owner"] || p.email() == out.Organizer && out.Organizer != ""})
	}
	return out, nil
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Events lists the events between after and before in every calendar the user can read, or in one
// calendar, by start. Recurring events come as their occurrences.
func (c *Calendar) Events(ctx context.Context, after, before time.Time, calendarID string) ([]Event, error) {
	if !before.After(after) {
		return nil, fmt.Errorf("%w: before must be later than after", ErrInvalid)
	}
	if before.Sub(after) > 366*24*time.Hour {
		return nil, fmt.Errorf("%w: at most a year at a time", ErrInvalid)
	}
	ids, _, err := c.calAccounts(ctx)
	if err != nil {
		return nil, err
	}
	filter := map[string]any{"after": after.UTC().Format("2006-01-02T15:04:05Z"), "before": before.UTC().Format("2006-01-02T15:04:05Z")}
	if calendarID != "" {
		a, local := c.split(calendarID)
		ids, filter["inCalendar"] = []string{a}, local
	}
	var calls []jmap.Invocation
	for i, a := range ids {
		q := fmt.Sprintf("q%d", i)
		calls = append(calls,
			jmap.Invocation{"CalendarEvent/query", map[string]any{"accountId": a, "filter": filter, "expandRecurrences": true,
				"sort": []any{map[string]any{"property": "start"}}}, q},
			jmap.Invocation{"CalendarEvent/get", map[string]any{"accountId": a, "properties": eventProps,
				"#ids": map[string]any{"resultOf": q, "name": "CalendarEvent/query", "path": "/ids"}}, fmt.Sprintf("g%d", i)})
	}
	res, err := c.call(ctx, calls...)
	if err != nil {
		return nil, err
	}
	out := []Event{}
	for i, a := range ids {
		var g struct {
			List []jsEvent `json:"list"`
		}
		_ = json.Unmarshal(res[2*i+1], &g)
		for _, e := range g.List {
			ev, err := c.event(a, e)
			if err != nil {
				return nil, err
			}
			out = append(out, ev)
		}
	}
	slices.SortStableFunc(out, func(x, y Event) int { return x.Start.Compare(y.Start) })
	return out, nil
}

// ready loads the session once, so AccountID, split and join work.
func (c *Calendar) ready(ctx context.Context) error {
	_, err := c.c.Accounts(ctx)
	return err
}

// get reads one event as JMAP holds it.
func (c *Calendar) get(ctx context.Context, id string) (string, jsEvent, error) {
	if err := c.ready(ctx); err != nil {
		return "", jsEvent{}, err
	}
	acct, local := c.split(id)
	res, err := c.call(ctx, jmap.Invocation{"CalendarEvent/get", map[string]any{"accountId": acct, "ids": []string{local}, "properties": eventProps}, "0"})
	if err != nil {
		return "", jsEvent{}, err
	}
	var g struct {
		List []jsEvent `json:"list"`
	}
	if json.Unmarshal(res[0], &g) != nil || len(g.List) == 0 {
		return "", jsEvent{}, ErrNotFound
	}
	return acct, g.List[0], nil
}

// Event reads one event.
func (c *Calendar) Event(ctx context.Context, id string) (Event, error) {
	acct, e, err := c.get(ctx, id)
	if err != nil {
		return Event{}, err
	}
	return c.event(acct, e)
}

// invitee is a participant Fluyo adds: needs-action with expectReply, or Stalwart sends no invitation.
func invitee(a jmap.Address) map[string]any {
	p := map[string]any{"@type": "Participant", "calendarAddress": "mailto:" + strings.ToLower(a.Email), "roles": map[string]bool{"attendee": true},
		"participationStatus": "needs-action", "expectReply": true}
	if a.Name != "" {
		p["name"] = a.Name
	}
	return p
}

// privacy maps Fluyo's private to JSCalendar's. Fluyo never writes secret: Stalwart counts a
// secret event as free time, so colleagues could plan over it.
func privacy(private bool) string {
	if private {
		return "private"
	}
	return "public"
}

func validAddress(a jmap.Address) error {
	if at := strings.IndexByte(a.Email, '@'); at < 1 || at == len(a.Email)-1 || strings.ContainsAny(a.Email, " <>\"") {
		return fmt.Errorf("%w: %q is not a mail address", ErrInvalid, a.Email)
	}
	return nil
}

// Create creates an event in the user's calendar and sends every attendee an invitation.
func (c *Calendar) Create(ctx context.Context, n NewEvent) (Event, error) {
	tz, err := zone(n.TimeZone)
	if err != nil {
		return Event{}, err
	}
	if !n.End.After(n.Start) {
		return Event{}, fmt.Errorf("%w: end must be later than start", ErrInvalid)
	}
	me, err := c.Me(ctx)
	if err != nil {
		return Event{}, err
	}
	calID := n.Calendar
	if calID == "" {
		cals, err := c.Calendars(ctx)
		if err != nil {
			return Event{}, err
		}
		for _, x := range cals {
			if x.Default || calID == "" && x.Mine {
				calID = x.ID
			}
		}
		if calID == "" {
			return Event{}, fmt.Errorf("%w: you have no calendar", ErrInvalid)
		}
	}
	acct, local := c.split(calID)
	ev := map[string]any{
		"@type": "Event", "calendarIds": map[string]bool{local: true}, "title": n.Title,
		"start": n.Start.In(tz).Format("2006-01-02T15:04:05"), "timeZone": tz.String(), "duration": isoDuration(n.End.Sub(n.Start)),
		"privacy": privacy(n.Private),
	}
	if n.Description != "" {
		ev["description"] = n.Description
	}
	if n.Location != "" {
		ev["locations"] = map[string]any{"l1": map[string]any{"@type": "Location", "name": n.Location}}
	}
	if len(n.Attendees) > 0 {
		ps := map[string]any{"p0": map[string]any{"@type": "Participant", "calendarAddress": "mailto:" + me[0],
			"roles": map[string]bool{"owner": true, "attendee": true}, "participationStatus": "accepted"}}
		for i, a := range n.Attendees {
			if err := validAddress(a); err != nil {
				return Event{}, err
			}
			if slices.Contains(me, strings.ToLower(a.Email)) {
				continue // the organizer is already in
			}
			ps[fmt.Sprintf("p%d", i+1)] = invitee(a)
		}
		ev["organizerCalendarAddress"] = "mailto:" + me[0]
		ev["participants"] = ps
	}
	id, err := c.set(ctx, "CalendarEvent/set", "event", map[string]any{"accountId": acct, "sendSchedulingMessages": true,
		"create": map[string]any{"e": ev}})
	if err != nil {
		return Event{}, err
	}
	out, err := c.Event(ctx, c.join(acct, id))
	if err != nil {
		sent := Event{ID: c.join(acct, id), CalendarIDs: []string{calID}, Title: n.Title, Start: n.Start, End: n.End, TimeZone: tz.String(),
			Description: n.Description, Location: n.Location, Privacy: privacy(n.Private), Organizer: me[0]}
		return sent, fmt.Errorf("%w: %w", ErrUnread, err)
	}
	return out, nil
}

// Update changes an event and sends the attendees the update. When start, end or time zone
// change, every attendee but the organizer goes back to needs-action, so they answer for the new
// time: Stalwart itself keeps their earlier answers.
func (c *Calendar) Update(ctx context.Context, id string, ch EventChange) (Event, error) {
	acct, e, err := c.get(ctx, id)
	if err != nil {
		return Event{}, err
	}
	start, end, err := span(e.Start, e.Duration, e.TimeZone)
	if err != nil {
		return Event{}, err
	}
	patch := map[string]any{}
	if ch.Title != nil {
		patch["title"] = *ch.Title
	}
	if ch.Description != nil {
		patch["description"] = *ch.Description
	}
	if ch.Location != nil {
		patch["locations"] = nil
		if *ch.Location != "" {
			patch["locations"] = map[string]any{"l1": map[string]any{"@type": "Location", "name": *ch.Location}}
		}
	}
	if ch.Private != nil {
		patch["privacy"] = privacy(*ch.Private)
	}
	moved := ch.Start != nil || ch.End != nil || ch.TimeZone != nil && *ch.TimeZone != e.TimeZone
	if moved {
		tzName := e.TimeZone
		if ch.TimeZone != nil {
			tzName = *ch.TimeZone
		}
		tz, err := zone(tzName)
		if err != nil {
			return Event{}, err
		}
		newStart, newEnd := start, end
		if ch.Start != nil {
			newStart, newEnd = *ch.Start, ch.Start.Add(end.Sub(start))
		}
		if ch.End != nil {
			newEnd = *ch.End
		}
		if !newEnd.After(newStart) {
			return Event{}, fmt.Errorf("%w: end must be later than start", ErrInvalid)
		}
		patch["start"], patch["timeZone"] = newStart.In(tz).Format("2006-01-02T15:04:05"), tz.String()
		patch["duration"], patch["showWithoutTime"] = isoDuration(newEnd.Sub(newStart)), false
	}
	organizer := strings.ToLower(strings.TrimPrefix(e.OrganizerCalendarAddress, "mailto:"))
	remove := map[string]bool{}
	for _, a := range ch.RemoveAttendees {
		remove[strings.ToLower(a)] = true
	}
	for k, p := range e.Participants {
		switch {
		case remove[p.email()]:
			if p.email() == organizer {
				return Event{}, fmt.Errorf("%w: the organizer cannot be taken off the event", ErrInvalid)
			}
			patch["participants/"+k] = nil
			delete(remove, p.email())
		case moved && p.email() != organizer && !p.Roles["owner"]:
			patch["participants/"+k+"/participationStatus"] = "needs-action"
			patch["participants/"+k+"/expectReply"] = true
		}
	}
	for a := range remove {
		return Event{}, fmt.Errorf("%w: %s is not on the event", ErrInvalid, a)
	}
	if len(ch.AddAttendees) > 0 {
		me, err := c.Me(ctx)
		if err != nil {
			return Event{}, err
		}
		var add []jmap.Address
		for _, a := range ch.AddAttendees {
			if err := validAddress(a); err != nil {
				return Event{}, err
			}
			if slices.Contains(me, strings.ToLower(a.Email)) {
				continue // the user is the organizer, or already on the event
			}
			if slices.ContainsFunc(slices.Collect(maps.Values(e.Participants)), func(p participant) bool { return p.email() == strings.ToLower(a.Email) }) {
				continue
			}
			add = append(add, a)
		}
		if len(add) > 0 && len(e.Participants) == 0 { // the first attendee makes the user the organizer
			patch["organizerCalendarAddress"] = "mailto:" + me[0]
			patch["participants/p0"] = map[string]any{"@type": "Participant", "calendarAddress": "mailto:" + me[0],
				"roles": map[string]bool{"owner": true, "attendee": true}, "participationStatus": "accepted"}
		}
		n := len(e.Participants) + 1
		for _, a := range add {
			for e.Participants[fmt.Sprintf("p%d", n)].CalendarAddress != "" {
				n++
			}
			patch[fmt.Sprintf("participants/p%d", n)] = invitee(a)
			n++
		}
	}
	if len(patch) > 0 {
		_, local := c.split(id)
		if _, err := c.set(ctx, "CalendarEvent/set", "event", map[string]any{"accountId": acct, "sendSchedulingMessages": true,
			"update": map[string]any{local: patch}}); err != nil {
			return Event{}, err
		}
	}
	return c.Event(ctx, id)
}

// Delete removes an event; for one the user organizes, every attendee gets a cancellation.
func (c *Calendar) Delete(ctx context.Context, id string) error {
	if _, _, err := c.get(ctx, id); err != nil {
		return err
	}
	acct, local := c.split(id)
	_, err := c.set(ctx, "CalendarEvent/set", "event", map[string]any{"accountId": acct, "sendSchedulingMessages": true,
		"destroy": []string{local}})
	return err
}

// InvitationWindow is how many coming events Invitations looks at: one CalendarEvent/get, which
// Stalwart caps at 500 ids.
const InvitationWindow = 500

// Invitations counts the invitations the user has not answered yet: events in their own account
// that have not ended by now and are not cancelled, organized by someone else, where the user's
// participation is needs-action. A recurring event counts once, as long as an occurrence is still
// to come. It looks at the first InvitationWindow events by start that the user takes part in
// (organizes or is invited to) and that end after now; an invitation past those is not counted.
// One JMAP request holds the CalendarEvent/query and a /get of only status, organizer and
// participants, since the query has no filter on an answer; before it come the session and the
// user's addresses, which a Calendar loads once.
func (c *Calendar) Invitations(ctx context.Context, now time.Time) (int, error) {
	me, err := c.Me(ctx)
	if err != nil {
		return 0, err
	}
	after := now.UTC().Format("2006-01-02T15:04:05Z")
	conds := make([]any, len(me))
	for i, a := range me {
		conds[i] = map[string]any{"after": after, "participant": a}
	}
	filter := conds[0]
	if len(conds) > 1 {
		filter = map[string]any{"operator": "OR", "conditions": conds}
	}
	acct := c.c.AccountID()
	res, err := c.call(ctx,
		jmap.Invocation{"CalendarEvent/query", map[string]any{"accountId": acct, "filter": filter,
			"sort": []any{map[string]any{"property": "start"}}, "limit": InvitationWindow}, "q"},
		jmap.Invocation{"CalendarEvent/get", map[string]any{"accountId": acct, "properties": []string{"status", "organizerCalendarAddress", "participants"},
			"#ids": map[string]any{"resultOf": "q", "name": "CalendarEvent/query", "path": "/ids"}}, "g"})
	if err != nil {
		return 0, err
	}
	var g struct {
		List []struct {
			jsEvent
			Status string `json:"status"`
		} `json:"list"`
	}
	if err := json.Unmarshal(res[1], &g); err != nil {
		return 0, fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	n := 0
	for _, e := range g.List {
		if e.Status != "cancelled" && unanswered(e.jsEvent, me) {
			n++
		}
	}
	return n, nil
}

// unanswered reports whether e is an invitation from someone else that the user, by one of the
// addresses me, has not answered.
func unanswered(e jsEvent, me []string) bool {
	if slices.Contains(me, strings.ToLower(strings.TrimPrefix(e.OrganizerCalendarAddress, "mailto:"))) {
		return false
	}
	for _, p := range e.Participants {
		if slices.Contains(me, p.email()) {
			return !p.Roles["owner"] && cmpOr(p.ParticipationStatus, "needs-action") == "needs-action"
		}
	}
	return false
}

// notInvited says why the user cannot answer e, which acct holds: when the invitation went to a
// group the user is in, it names the group, because a group's invitation is the group's to answer.
// A group's address is a calendar address of the user's that the directory gives another principal
// (Me), or the name of another account in the session; an address that is nobody's, such as the
// user's old address after a rename, gets the plain error. The organizer and the account that
// holds the event are left out: a colleague who shares a calendar is another account in the
// session too, and no group.
func (c *Calendar) notInvited(ctx context.Context, acct string, e jsEvent) error {
	accounts, err := c.c.Accounts(ctx)
	if err != nil {
		return err
	}
	if _, err := c.Me(ctx); err != nil {
		return err
	}
	groups := maps.Clone(c.others)
	for id, a := range accounts {
		if id != c.c.AccountID() {
			groups[strings.ToLower(a.Name)] = true
		}
	}
	holder := strings.ToLower(accounts[acct].Name)
	for _, p := range e.Participants {
		if p.Roles["owner"] || p.email() == holder {
			continue
		}
		if groups[p.email()] {
			return fmt.Errorf("%w: this invitation went to %s, a group you are in, so it is the group's to answer; ask the organizer to invite you by your own address", ErrInvalid, p.email())
		}
	}
	return fmt.Errorf("%w: you are not invited to this event", ErrInvalid)
}

// Respond answers an invitation in the user's own calendar; the organizer's copy follows.
func (c *Calendar) Respond(ctx context.Context, id, status string) (Event, error) {
	if !slices.Contains(Statuses, status) {
		return Event{}, fmt.Errorf("%w: status is accepted, declined or tentative", ErrInvalid)
	}
	acct, e, err := c.get(ctx, id)
	if err != nil {
		return Event{}, err
	}
	me, err := c.Me(ctx)
	if err != nil {
		return Event{}, err
	}
	key := ""
	for k, p := range e.Participants {
		if slices.Contains(me, p.email()) {
			key = k
		}
	}
	if key == "" {
		return Event{}, c.notInvited(ctx, acct, e)
	}
	_, local := c.split(id)
	if _, err := c.set(ctx, "CalendarEvent/set", "event", map[string]any{"accountId": acct, "sendSchedulingMessages": true,
		"update": map[string]any{local: map[string]any{"participants/" + key + "/participationStatus": status}}}); err != nil {
		return Event{}, err
	}
	return c.Event(ctx, id)
}
