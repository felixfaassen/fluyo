package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
)

// adminPrefix holds the settings that apply to the whole organisation; only admins reach them.
const adminPrefix = "/api/v1/admin"

// policy is the organisation's booking policy: what an admin set, else the default.
func (c Config) policy() calendar.Policy {
	if p := c.setting(audit.Org).BookingPolicy; p != nil {
		return *p
	}
	return calendar.DefaultPolicy()
}

// errNotAdmin is the answer of every admin operation to anyone not named in --admins.
func errNotAdmin() error {
	return huma.Error403Forbidden("only a Fluyo admin may read or change the settings for everyone")
}

func registerAdmin(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }
	out := func() *struct{ Body calendar.Policy } { return &struct{ Body calendar.Policy }{c.policy()} }

	huma.Register(api, huma.Operation{
		OperationID: "get-admin-booking", Method: http.MethodGet, Path: adminPrefix + "/booking",
		Summary: "The booking policy for everyone (admins only)", Tags: []string{"Admin"},
		Description: "Whether people may make a booking link and offer times in a mail, the longest window and the shortest notice " +
			"every link keeps to, and whether outside agents may book through the API. Without a saved policy: links allowed, " +
			"8 weeks, no notice of its own, outside agents allowed. Only the accounts fluyo serve names in --admins may read it; " +
			"anyone else gets 403. Each person reads the policy that applies to them in get-settings-booking.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body calendar.Policy }, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, errNotAdmin()
		}
		return out(), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-admin-booking", Method: http.MethodPut, Path: adminPrefix + "/booking",
		Summary: "Set the booking policy for everyone (admins only)", Tags: []string{"Admin"},
		Description: "Replaces the policy; it applies at once to every booking page and offer of times. A person's own window is cut " +
			"to maxAheadDays and their notice raised to minNoticeMinutes; their own settings stay as they saved them (own in get-settings-booking), " +
			"so a looser policy later gives them back. With allowed off, every booking page and offer answers 404, the {booking} line drops " +
			"out of signatures, and offering times answers 403; a person can still save their page, which stays off. With outsideAgents off, a booking through " +
			"book-slot or book-offer that names an agent answers 403. Only the accounts fluyo serve names in --admins may set it; " +
			"anyone else gets 403.",
	}, func(ctx context.Context, in *struct{ Body calendar.Policy }) (*struct{ Body calendar.Policy }, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, errNotAdmin()
		}
		if err := in.Body.Validate(); err != nil {
			return nil, apiErr(ctx, err)
		}
		p := in.Body
		if err := c.update(audit.Org, func(s *audit.Setting) { s.BookingPolicy = &p }); err != nil {
			return nil, err
		}
		return out(), nil
	})
}
