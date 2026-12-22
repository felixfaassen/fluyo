package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
)

// The calendar settings for everyone (docs/architecture.md, "Calendars for everyone"): what
// colleagues see of each other's default calendar, the calendars shared with everyone, and rooms.
// fluyo serve holds no admin key: each change is made with the token of the person it concerns.

func (c Config) orgReady() error {
	if !c.Org.Ready() {
		return huma.Error409Conflict("This instance has no groups for everyone yet. Run fluyo upgrade to make them.")
	}
	return nil
}

// orgVersion is the organisation's choice; nil when an admin never made one.
func (c Config) orgVersion() *audit.OrgCalendar { return c.setting(audit.Org).OrgCalendar }

// orgShare applies the calendar setting for everyone to the caller's default calendar on a list read
// in the web app, when the version Fluyo applied for them differs; at most once a minute per person.
func (c Config) orgShare(ctx context.Context, signIn bool) {
	if ctx.Value(cookieKey{}) == nil || c.Calendar == nil {
		return
	}
	user := ctx.Value(identityKey{}).(Identity).User
	e, _ := ctx.Value(entryKey{}).(audit.Entry)
	c.applyOrg(ctx, user, c.Calendar(ctx.Value(tokenKey{}).(string)), signIn, e)
}

// signedIn applies the calendar setting for everyone after a web sign-in, with the new token; a
// person whose calendar was at the share limit is tried again then.
func (c Config) signedIn(ctx context.Context, token, user string) {
	if c.Calendar == nil {
		return
	}
	// The first list read after the redirect would find the person due as well; the sign-in claims
	// the minute, so one change makes one patch and one audit entry.
	c.orgTimes.claim(user, c.now())
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c.applyOrg(ctx, user, c.Calendar(token), true, audit.Entry{Actor: user, Client: "web"})
}

// now is the web sign-in's clock, which tests set; time.Now without the web app.
func (c Config) now() time.Time {
	if c.Web != nil && c.Web.Now != nil {
		return c.Web.Now()
	}
	return time.Now()
}

// applyOrg shares or unshares user's default calendar with the everyone group as the organisation
// chose, and records the version applied; each change is an audit entry of its own,
// share-calendar-org. A failure other than the share limit is logged and tried again later.
func (c Config) applyOrg(ctx context.Context, user string, x Calendar, signIn bool, e audit.Entry) {
	org := c.orgVersion()
	if !c.Org.Ready() || c.Settings == nil || org == nil || org.Version == 0 {
		return
	}
	mine := c.setting(user).OrgShare
	if mine != nil && mine.Version == org.Version && (!mine.Limit || !signIn) {
		return
	}
	if !signIn && !c.orgTimes.due(user, c.now()) {
		return
	}
	err := x.ShareDefault(ctx, org.Details)
	want := map[bool]string{true: "details", false: "busy"}[org.Details]
	e.Time, e.Operation, e.Targets, e.Status = time.Now().UTC(), "share-calendar-org", []string{want}, http.StatusOK
	switch {
	case err == nil, errors.Is(err, calendar.ErrShareLimit):
		limit := err != nil
		if limit {
			e.Status = http.StatusConflict
		}
		if err := c.Settings.Update(user, func(s *audit.Setting) { s.OrgShare = &audit.OrgShare{Version: org.Version, Limit: limit} }); err != nil {
			slog.Error("saving the applied calendar setting", "err", err)
		}
	default:
		slog.Warn("applying the calendar setting for everyone", "user", user, "err", err, "request_id", e.RequestID)
		return // nothing changed; the next list read tries again
	}
	if aerr := c.Log.Append(e); aerr != nil {
		b, _ := json.Marshal(e)
		slog.Error("AUDIT ENTRY NOT WRITTEN", "err", aerr, "entry", string(b))
	}
}

func registerOrg(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }
	// admin opens the admin's own calendar after the checks every organisation operation makes.
	admin := func(ctx context.Context) (Calendar, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, errNotAdmin()
		}
		if err := c.orgReady(); err != nil {
			return nil, err
		}
		if c.Calendar == nil {
			return nil, huma.Error501NotImplemented("calendars are not served here")
		}
		return c.Calendar(ctx.Value(tokenKey{}).(string)), nil
	}
	out := func(ctx context.Context, x Calendar) (*struct{ Body calendar.OrgSettings }, error) {
		o := calendar.OrgSettings{Colleagues: "busy"}
		if v := c.orgVersion(); v != nil {
			if v.Details {
				o.Colleagues = "details"
			}
			if c.Settings != nil && v.Version > 0 {
				o.Applied, o.AtLimit = c.Settings.OrgShares(v.Version)
			}
		}
		var err error
		if o.Calendars, err = x.SharedCalendars(ctx); errors.Is(err, calendar.ErrNotEditor) {
			o.Calendars, err = []calendar.SharedCal{}, nil // an admin added since the last fluyo upgrade
		}
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		if o.Rooms, err = x.Rooms(ctx); err != nil {
			return nil, apiErr(ctx, err)
		}
		return &struct{ Body calendar.OrgSettings }{o}, nil
	}
	const who = " Only the accounts fluyo serve names in --admins may; anyone else gets 403. Without the groups deploy/install.sh " +
		"makes (fluyo upgrade), 409."

	huma.Register(api, huma.Operation{
		OperationID: "get-admin-calendar", Method: http.MethodGet, Path: adminPrefix + "/calendar",
		Summary: "The calendar settings for everyone (admins only)", Tags: []string{"Admin"},
		Description: "What colleagues see of each other's default calendar, how many people have that setting, the organisation's " +
			"calendars and the rooms. Without a choice made, colleagues see only free and busy." + who,
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body calendar.OrgSettings }, error) {
		x, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		return out(ctx, x)
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-admin-calendar", Method: http.MethodPut, Path: adminPrefix + "/calendar",
		Summary: "Set what colleagues see of each other's calendars (admins only)", Tags: []string{"Admin"},
		Description: "details shares each person's default calendar with the group of everyone: colleagues see titles, times and " +
			"places. busy takes that share away: colleagues see only free and busy. Fluyo changes each calendar with the person's own " +
			"sign-in, when they next sign in to or open the web app (an audit entry share-calendar-org in their log); a person's other " +
			"shares stay, and anyone can still mark one event private. Yours changes at once." + who,
	}, func(ctx context.Context, in *struct {
		Body struct {
			Colleagues string `json:"colleagues" enum:"details,busy" doc:"details: titles, times and places. busy: only free and busy"`
		}
	}) (*struct{ Body calendar.OrgSettings }, error) {
		target(ctx, in.Body.Colleagues)
		x, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		details := in.Body.Colleagues == "details"
		if err := c.update(audit.Org, func(s *audit.Setting) {
			if s.OrgCalendar == nil || s.OrgCalendar.Details != details || s.OrgCalendar.Version == 0 {
				v := 1
				if s.OrgCalendar != nil {
					v = s.OrgCalendar.Version + 1
				}
				s.OrgCalendar = &audit.OrgCalendar{Details: details, Version: v}
			}
		}); err != nil {
			return nil, err
		}
		e, _ := ctx.Value(entryKey{}).(audit.Entry)
		c.applyOrg(ctx, me(ctx), x, true, e)
		return out(ctx, x)
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-shared-calendar", Method: http.MethodPost, Path: adminPrefix + "/calendar/shared", DefaultStatus: http.StatusCreated,
		Summary: "Make a calendar everyone reads (admins only)", Tags: []string{"Admin"},
		Description: "Makes a calendar of the organisation, such as office closures or team holidays, in the account of the group " +
			"calendars: everyone reads it in their calendar, only the Fluyo admins change it. Add its events like any other, with its id " +
			"as the calendar of create-event." + who,
	}, func(ctx context.Context, in *struct {
		Body struct {
			Name string `json:"name" minLength:"1" maxLength:"255" doc:"Name, such as Office closures"`
		}
	}) (*struct{ Body calendar.SharedCal }, error) {
		target(ctx, in.Body.Name)
		x, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		s, err := x.CreateShared(ctx, in.Body.Name)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		target(ctx, s.ID)
		return &struct{ Body calendar.SharedCal }{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-shared-calendar", Method: http.MethodPatch, Path: adminPrefix + "/calendar/shared/{id}",
		Summary: "Share an organisation calendar with everyone, or stop (admins only)", Tags: []string{"Admin"},
		Description: "shared false keeps the calendar for the Fluyo admins only, such as board meetings; true lets everyone read it again." + who,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" maxLength:"512" doc:"Calendar id, as get-admin-calendar gives it"`
		Body struct {
			Shared bool `json:"shared" doc:"true: everyone reads it; false: only the admins"`
		}
	}) (*struct{ Body calendar.SharedCal }, error) {
		x, err := admin(ctx)
		if err != nil {
			return nil, err
		}
		s, err := x.SetShared(ctx, in.ID, in.Body.Shared)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &struct{ Body calendar.SharedCal }{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-rooms", Method: http.MethodGet, Path: calPrefix + "/rooms",
		Summary: "List the rooms you can book", Tags: []string{"Calendar"},
		Description: "Every room on this instance, by name. Book one by inviting its address to an event (create-event or update-event " +
			"addAttendees): the room accepts a free time and declines a clash by itself, and the answer shows on the event. Its busy time " +
			"comes from find-free-time with its address. Rooms are made by the administrator in Stalwart.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []calendar.Room `json:"items" doc:"By name"`
		}
	}, error) {
		if c.Calendar == nil {
			return nil, huma.Error501NotImplemented("calendars are not served here")
		}
		items, err := c.Calendar(ctx.Value(tokenKey{}).(string)).Rooms(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []calendar.Room `json:"items" doc:"By name"`
			}
		}{}
		out.Body.Items = items
		return out, nil
	})
}
