package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
)

// OrgStylePath is where the organisation's style sheet for the public pages is served; a person's
// is at /api/v1/book/{link}/style.css and /api/v1/offer/{link}/style.css.
const OrgStylePath = "/api/v1/style/org.css"

// pageStyle is the organisation's look for the public pages: what an admin set, else none.
func (c Config) pageStyle() calendar.PageStyle {
	if p := c.setting(audit.Org).PageStyle; p != nil {
		return *p
	}
	return calendar.PageStyle{Domains: []string{}}
}

// StyleDomains are the outside domains the public pages may load pictures and fonts from; the web
// app's handler names them in those pages' Content-Security-Policy.
func (c Config) StyleDomains() []string {
	if c.Settings == nil {
		return nil
	}
	return c.pageStyle().Domains
}

// styles are the sheets person's public page loads, in order: the organisation's, then the
// person's own at own, each only when there is one to load.
func (c Config) styles(person, own string) []string {
	st := c.pageStyle()
	var out []string
	if strings.TrimSpace(st.CSS) != "" {
		out = append(out, OrgStylePath)
	}
	if st.People && strings.TrimSpace(c.setting(person).PageCSS) != "" {
		out = append(out, own)
	}
	return out
}

type cssOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	NoSniff      string `header:"X-Content-Type-Options"`
	Body         []byte
}

func css(s string) *cssOutput {
	return &cssOutput{ContentType: "text/css; charset=utf-8", CacheControl: "no-cache", NoSniff: "nosniff", Body: []byte(s)}
}

const styleRules = "No @import and no name fluyo-pin; url() only to a data: URL for a picture or font, an https address on an allowed domain, or #id. At most 64 KB."

func registerStyle(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }

	huma.Register(api, huma.Operation{
		OperationID: "get-admin-booking-style", Method: http.MethodGet, Path: adminPrefix + "/booking/style",
		Summary: "The look of the public booking pages for everyone (admins only)", Tags: []string{"Admin"},
		Description: "The organisation's style sheet for the public booking and offer pages, whether people may add their own on top, and the " +
			"outside domains pictures and fonts may come from. Without a saved style: none, people may not, no domains. Only the accounts " +
			"fluyo serve names in --admins may read it; anyone else gets 403.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body calendar.PageStyle }, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, errNotAdmin()
		}
		return &struct{ Body calendar.PageStyle }{c.pageStyle()}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-admin-booking-style", Method: http.MethodPut, Path: adminPrefix + "/booking/style",
		Summary: "Set the look of the public booking pages for everyone (admins only)", Tags: []string{"Admin"},
		Description: "Replaces the style; it applies at once to every booking page and offer of times, never to the app itself. " + styleRules +
			" A sheet that breaks a rule answers 400 and says which. The pages' Content-Security-Policy lets pictures and fonts load only " +
			"from Fluyo, data: URLs and these domains. The properties that hide or disable the booking controls and the privacy notice are pinned (docs/booking-style.md). " +
			"With peopleMayAdd off, people's own sheets are kept but not served. Only the accounts fluyo serve names in --admins may set it; " +
			"anyone else gets 403.",
	}, func(ctx context.Context, in *struct{ Body calendar.PageStyle }) (*struct{ Body calendar.PageStyle }, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, errNotAdmin()
		}
		p := in.Body
		if err := p.Clean(); err != nil {
			return nil, apiErr(ctx, err)
		}
		if err := c.update(audit.Org, func(s *audit.Setting) { s.PageStyle = &p }); err != nil {
			return nil, err
		}
		return &struct{ Body calendar.PageStyle }{c.pageStyle()}, nil
	})

	own := func(ctx context.Context) *struct{ Body calendar.OwnStyle } {
		st := c.pageStyle()
		return &struct{ Body calendar.OwnStyle }{calendar.OwnStyle{CSS: c.setting(me(ctx)).PageCSS, Allowed: st.People, Org: st.CSS, Domains: st.Domains}}
	}

	huma.Register(api, huma.Operation{
		OperationID: "get-settings-booking-style", Method: http.MethodGet, Path: "/api/v1/settings/booking/style",
		Summary: "Your own look for your booking page", Tags: []string{"Booking"},
		Description: "Your style sheet for your booking page and your offers of times, on top of the organisation's, whether your " +
			"organisation lets you add one, its sheet and the outside domains pictures and fonts may come from.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body calendar.OwnStyle }, error) {
		return own(ctx), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "put-settings-booking-style", Method: http.MethodPut, Path: "/api/v1/settings/booking/style",
		Summary: "Set your own look for your booking page", Tags: []string{"Booking"},
		Description: "Replaces your style sheet; it loads after the organisation's on your booking page and your offers of times. " + styleRules +
			" A sheet that breaks a rule answers 400 and says which. While your organisation does not let people add their own, a sheet answers 403; " +
			"an empty one always saves.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			CSS string `json:"css" doc:"Your style sheet; empty removes it"`
		}
	}) (*struct{ Body calendar.OwnStyle }, error) {
		st := c.pageStyle()
		sheet := in.Body.CSS
		if strings.TrimSpace(sheet) == "" {
			sheet = ""
		} else if !st.People {
			return nil, huma.Error403Forbidden("Your organisation does not let people add their own style; an admin can allow it on the Admin page.")
		}
		if err := calendar.CheckCSS(sheet, st.Domains); err != nil {
			return nil, apiErr(ctx, err)
		}
		if err := c.update(me(ctx), func(s *audit.Setting) { s.PageCSS = sheet }); err != nil {
			return nil, err
		}
		return own(ctx), nil
	})

	// The sheets themselves, for the public pages: no sign-in, so no auditor.
	huma.Register(api, huma.Operation{
		OperationID: "get-style-org", Method: http.MethodGet, Path: OrgStylePath, Metadata: public,
		Security: []map[string][]string{},
		Summary:  "The organisation's style sheet for the public pages, without signing in", Tags: []string{"Booking"},
		Description: "text/css; empty without one. The booking and offer pages name it in styles when there is one.",
		Responses:   map[string]*huma.Response{"200": {Description: "The style sheet", Content: map[string]*huma.MediaType{"text/css": {}}}},
	}, func(context.Context, *struct{}) (*cssOutput, error) {
		return css(c.pageStyle().CSS), nil
	})

	person := func(host string, ok bool) (*cssOutput, error) {
		if !ok {
			return nil, huma.Error404NotFound("No such page here.")
		}
		if !c.pageStyle().People {
			return css(""), nil
		}
		return css(c.setting(host).PageCSS), nil
	}
	huma.Register(api, huma.Operation{
		OperationID: "get-booking-style", Method: http.MethodGet, Path: "/api/v1/book/{link}/style.css", Metadata: public,
		Security: []map[string][]string{},
		Summary:  "A person's own style sheet for their booking page, without signing in", Tags: []string{"Booking"},
		Description: "text/css; empty while they have none or their organisation does not allow one. An unknown link answers 404.",
		Responses:   map[string]*huma.Response{"200": {Description: "The style sheet", Content: map[string]*huma.MediaType{"text/css": {}}}},
	}, func(_ context.Context, in *struct {
		Link string `path:"link" maxLength:"64" doc:"The page's link"`
	}) (*cssOutput, error) {
		if c.Settings == nil {
			return nil, huma.Error404NotFound("No such page here.")
		}
		host, _, ok := c.Settings.ByBookingLink(in.Link)
		return person(host, ok)
	})
	huma.Register(api, huma.Operation{
		OperationID: "get-offer-style", Method: http.MethodGet, Path: "/api/v1/offer/{link}/style.css", Metadata: public,
		Security: []map[string][]string{},
		Summary:  "The style sheet of an offer's person, without signing in", Tags: []string{"Booking"},
		Description: "text/css; empty while they have none or their organisation does not allow one. An unknown link answers 404.",
		Responses:   map[string]*huma.Response{"200": {Description: "The style sheet", Content: map[string]*huma.MediaType{"text/css": {}}}},
	}, func(_ context.Context, in *struct {
		Link string `path:"link" maxLength:"64" doc:"The offer's link"`
	}) (*cssOutput, error) {
		if c.Bookings == nil {
			return nil, huma.Error404NotFound("No such page here.")
		}
		o, ok := c.Bookings.Offer(in.Link)
		return person(o.Host, ok)
	})
}
