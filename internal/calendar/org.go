package calendar

// The organisation-wide calendar settings (docs/architecture.md, "Calendars for everyone"): what
// colleagues see of each other's default calendar, calendars shared with everyone, and rooms. Each
// call acts with the person's own token; the groups are made and kept by deploy/install.sh.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Org names the organisation's two groups by address: Everyone holds every person, Calendars the
// Fluyo admins, whose account holds the calendars shared with everyone. Both are empty when the
// instance has no such groups.
type Org struct {
	Everyone  string
	Calendars string
}

// Ready reports whether both groups are named.
func (o Org) Ready() bool { return o.Everyone != "" && o.Calendars != "" }

// ErrNoGroup means an organisation group is missing or its address names something else than one
// group; deploy/install.sh (fluyo upgrade) makes it again.
var ErrNoGroup = errors.New("the organisation's group is missing")

// ErrShareLimit means the calendar is already shared with as many people and groups as Stalwart
// allows (maxShares), so the group's entry was not added.
var ErrShareLimit = errors.New("the calendar is shared with the most people the server allows")

// ErrNotEditor means the person is not in the group that edits the calendars shared with everyone.
var ErrNotEditor = errors.New("not in the group that edits the shared calendars")

// readRights is what a share gives a reader: busy time, titles, times and places; no writing.
var readRights = map[string]bool{"mayReadFreeBusy": true, "mayReadItems": true}

// Hiding sets the organisation's groups, so their accounts stay out of the calendar lists: the
// everyone group's account whole, and the default calendar of the calendars group's account. Both
// are accounts of every member, which Stalwart puts in each member's session.
func (c *Calendar) Hiding(o Org) *Calendar {
	c.org = o
	return c
}

// group returns the id of the group whose address is addr. It asks Principal/query by the address
// and checks with Principal/get that the answer is one principal of type group; an id from
// anywhere else may name another account, because domain and account ids look alike.
func (c *Calendar) group(ctx context.Context, addr string) (string, error) {
	if addr == "" {
		return "", fmt.Errorf("%w: no address set", ErrNoGroup)
	}
	if err := c.ready(ctx); err != nil {
		return "", err
	}
	res, err := c.call(ctx,
		jmap.Invocation{"Principal/query", map[string]any{"accountId": c.c.AccountID(), "filter": map[string]any{"email": addr}}, "q"},
		jmap.Invocation{"Principal/get", map[string]any{"accountId": c.c.AccountID(), "properties": []string{"type", "email"},
			"#ids": map[string]any{"resultOf": "q", "name": "Principal/query", "path": "/ids"}}, "g"})
	if err != nil {
		return "", err
	}
	var q struct {
		IDs []string `json:"ids"`
	}
	var g struct {
		List []struct{ ID, Type, Email string } `json:"list"`
	}
	_ = json.Unmarshal(res[0], &q)
	_ = json.Unmarshal(res[1], &g)
	// The address must be the group's own: a filter that matches more loosely than exact finds
	// nothing that passes.
	if len(q.IDs) != 1 || len(g.List) != 1 || g.List[0].ID != q.IDs[0] || g.List[0].Type != "group" ||
		!strings.EqualFold(g.List[0].Email, addr) {
		return "", fmt.Errorf("%w: %s is not one group on this instance", ErrNoGroup, addr)
	}
	return q.IDs[0], nil
}

// calSet sends one Calendar/set and returns its answer for the one item it names.
func (c *Calendar) calSet(ctx context.Context, args map[string]any) (created string, err error) {
	res, err := c.call(ctx, jmap.Invocation{"Calendar/set", args, "0"})
	if err != nil {
		return "", err
	}
	var r struct {
		Created    map[string]struct{ ID string } `json:"created"`
		NotCreated map[string]setDetail           `json:"notCreated"`
		NotUpdated map[string]setDetail           `json:"notUpdated"`
	}
	if err := json.Unmarshal(res[0], &r); err != nil {
		return "", fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	for _, m := range []map[string]setDetail{r.NotCreated, r.NotUpdated} {
		for _, e := range m {
			if strings.Contains(e.Description, "Maximum number of shares") {
				return "", ErrShareLimit
			}
			return "", e.err("calendar")
		}
	}
	for _, x := range r.Created {
		return x.ID, nil
	}
	return "", nil
}

// setDetail is a SetError with its description, which tells the share limit apart.
type setDetail struct {
	setError
	Description string `json:"description"`
}

// orgCal is a calendar as Calendar/get gives it with its shares.
type orgCal struct {
	ID        string                     `json:"id"`
	Name      string                     `json:"name"`
	IsDefault bool                       `json:"isDefault"`
	ShareWith map[string]json.RawMessage `json:"shareWith"`
}

func (c *Calendar) orgCals(ctx context.Context, acct string) ([]orgCal, error) {
	res, err := c.call(ctx, jmap.Invocation{"Calendar/get", map[string]any{"accountId": acct,
		"properties": []string{"name", "isDefault", "shareWith"}}, "0"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []orgCal `json:"list"`
	}
	if err := json.Unmarshal(res[0], &g); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	return g.List, nil
}

// shared reports whether the share entry of a calendar lets its sharee read the events.
func shared(entry json.RawMessage) bool {
	var r struct {
		MayReadItems bool `json:"mayReadItems"`
	}
	return len(entry) > 0 && json.Unmarshal(entry, &r) == nil && r.MayReadItems
}

// ShareDefault sets what the everyone group sees of the person's default calendar: with details,
// titles, times and places (a share that reads items); without, no share at all, because busy
// time is open to every user on the instance anyway. It patches only the group's entry, so the
// person's other shares stay; a calendar that already has the group's entry as wanted is left as
// it is. ErrShareLimit: the calendar has the most sharees Stalwart allows.
func (c *Calendar) ShareDefault(ctx context.Context, details bool) error {
	group, err := c.group(ctx, c.org.Everyone)
	if err != nil {
		return err
	}
	cals, err := c.orgCals(ctx, c.c.AccountID())
	if err != nil {
		return err
	}
	i := slices.IndexFunc(cals, func(x orgCal) bool { return x.IsDefault })
	if i < 0 {
		return fmt.Errorf("%w: no default calendar", ErrNotFound)
	}
	if entry, ok := cals[i].ShareWith[group]; ok == details && shared(entry) == details {
		return nil
	}
	var rights any // null takes the group's entry away
	if details {
		rights = readRights
	}
	_, err = c.calSet(ctx, map[string]any{"accountId": c.c.AccountID(),
		"update": map[string]any{cals[i].ID: map[string]any{"shareWith/" + group: rights}}})
	return err
}

// OrgSettings are the calendar settings for everyone, as the Admin page shows them.
type OrgSettings struct {
	Colleagues string      `json:"colleagues" enum:"details,busy" doc:"What colleagues see of each other's default calendar. details: titles, times and places. busy: only free and busy, which every user on the instance sees anyway"`
	Applied    int         `json:"applied" doc:"People whose default calendar has the current setting. Fluyo applies it with each person's own sign-in, when they next sign in to or open the web app"`
	AtLimit    int         `json:"atLimit" doc:"People whose calendar could not take it: it is already shared with as many people as the mail server allows (10)"`
	Calendars  []SharedCal `json:"calendars" doc:"The organisation's calendars, by name"`
	Rooms      []Room      `json:"rooms" doc:"The rooms, made in Stalwart; everyone books one by inviting its address"`
}

// Room is a room people book by inviting its address; Stalwart accepts a free time and declines a
// clash by itself. Rooms are made in Stalwart as resources of kind room.
type Room struct {
	ID          string `json:"id" doc:"The room's principal id"`
	Name        string `json:"name" doc:"Name"`
	Email       string `json:"email" doc:"Address to invite the room by"`
	Description string `json:"description,omitempty" doc:"Description, as the admin set it in Stalwart"`
}

// Rooms lists the rooms on the instance, by name.
func (c *Calendar) Rooms(ctx context.Context) ([]Room, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	res, err := c.call(ctx,
		jmap.Invocation{"Principal/query", map[string]any{"accountId": c.c.AccountID(), "filter": map[string]any{"type": "location"}}, "q"},
		jmap.Invocation{"Principal/get", map[string]any{"accountId": c.c.AccountID(), "properties": []string{"name", "email", "description"},
			"#ids": map[string]any{"resultOf": "q", "name": "Principal/query", "path": "/ids"}}, "g"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []Room `json:"list"`
	}
	if err := json.Unmarshal(res[1], &g); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	out := []Room{}
	for _, r := range g.List {
		if r.Email != "" {
			r.Email = strings.ToLower(r.Email)
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Room) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// SharedCal is a calendar of the organisation, in the calendars group's account.
type SharedCal struct {
	ID     string `json:"id" doc:"Calendar id, as list-calendars gives it"`
	Name   string `json:"name" doc:"Name"`
	Shared bool   `json:"shared" doc:"true: everyone reads it; false: only the editors, the Fluyo admins"`
}

// orgAccount is the calendars group's account in the session: the person's own when they are an
// editor, else one shared with them.
func (c *Calendar) orgAccount(ctx context.Context) (string, error) {
	all, err := c.c.Accounts(ctx)
	if err != nil {
		return "", err
	}
	for id, a := range all {
		if c.org.Calendars != "" && strings.EqualFold(a.Name, c.org.Calendars) {
			return id, nil
		}
	}
	return "", ErrNotEditor
}

// SharedCalendars lists the organisation's calendars, those everyone reads and those only the
// editors see, by name. The group's own default calendar is left out.
func (c *Calendar) SharedCalendars(ctx context.Context) ([]SharedCal, error) {
	group, err := c.group(ctx, c.org.Everyone)
	if err != nil {
		return nil, err
	}
	acct, err := c.orgAccount(ctx)
	if err != nil {
		return nil, err
	}
	cals, err := c.orgCals(ctx, acct)
	if err != nil {
		return nil, err
	}
	out := []SharedCal{}
	for _, x := range cals {
		if !x.IsDefault {
			out = append(out, SharedCal{ID: c.join(acct, x.ID), Name: x.Name, Shared: shared(x.ShareWith[group])})
		}
	}
	slices.SortFunc(out, func(a, b SharedCal) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// CreateShared makes a calendar in the calendars group's account that everyone reads and only
// its members (the Fluyo admins) change.
func (c *Calendar) CreateShared(ctx context.Context, name string) (SharedCal, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 255 {
		return SharedCal{}, fmt.Errorf("%w: a name of 1 to 255 characters", ErrInvalid)
	}
	group, err := c.group(ctx, c.org.Everyone)
	if err != nil {
		return SharedCal{}, err
	}
	acct, err := c.orgAccount(ctx)
	if err != nil {
		return SharedCal{}, err
	}
	id, err := c.calSet(ctx, map[string]any{"accountId": acct, "create": map[string]any{"s": map[string]any{
		"name": name, "shareWith": map[string]any{group: readRights}}}})
	if errors.Is(err, ErrForbidden) {
		return SharedCal{}, ErrNotEditor // the account is shared with them read-only
	}
	if err != nil {
		return SharedCal{}, err
	}
	return SharedCal{ID: c.join(acct, id), Name: name, Shared: true}, nil
}

// SetShared shares one of the organisation's calendars with everyone, or takes that share away so
// only the editors see it.
func (c *Calendar) SetShared(ctx context.Context, id string, on bool) (SharedCal, error) {
	group, err := c.group(ctx, c.org.Everyone)
	if err != nil {
		return SharedCal{}, err
	}
	acct, err := c.orgAccount(ctx)
	if err != nil {
		return SharedCal{}, err
	}
	a, local := c.split(id)
	if a != acct {
		return SharedCal{}, ErrNotFound
	}
	cals, err := c.orgCals(ctx, acct)
	if err != nil {
		return SharedCal{}, err
	}
	i := slices.IndexFunc(cals, func(x orgCal) bool { return x.ID == local && !x.IsDefault })
	if i < 0 {
		return SharedCal{}, ErrNotFound
	}
	out := SharedCal{ID: id, Name: cals[i].Name, Shared: on}
	if _, has := cals[i].ShareWith[group]; has == on && shared(cals[i].ShareWith[group]) == on {
		return out, nil
	}
	var rights any
	if on {
		rights = readRights
	}
	_, err = c.calSet(ctx, map[string]any{"accountId": acct, "update": map[string]any{local: map[string]any{"shareWith/" + group: rights}}})
	if errors.Is(err, ErrForbidden) {
		return SharedCal{}, ErrNotEditor
	}
	return out, err
}
