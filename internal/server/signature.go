package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// SignatureFields are a person's own fields in the signature.
type SignatureFields struct {
	Name  string `json:"name" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Your name in the signature; empty: the name of your mail identity"`
	Role  string `json:"role" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Your role; empty leaves its line out"`
	Phone string `json:"phone" maxLength:"200" pattern:"^[^\\r\\n]*$" patternDescription:"one line" doc:"Your phone number; empty leaves its line out"`
	// When the signature is added; absent in a request keeps the setting.
	AddToNew     *bool `json:"addToNew,omitempty" doc:"Add the signature to new messages (default true); absent keeps the setting"`
	AddToReplies *bool `json:"addToReplies,omitempty" doc:"Add the signature to replies and forwards (default true); absent keeps the setting"`
}

type signatureOutput struct {
	Body struct {
		Template string `json:"template" doc:"The signature for everyone, plain text with {name}, {role}, {phone}, {email} and {booking}; empty: no signature"`
		SignatureFields
		AccountName string `json:"accountName" doc:"The name of your mail identity; the signature uses it while name is empty"`
		Email       string `json:"email" doc:"Your sending address, the {email} field"`
		Booking     string `json:"booking" doc:"Your booking page, the {booking} field; empty while the page is off (get-settings-booking)"`
		Signature   string `json:"signature" doc:"Your signature as Fluyo adds it under the \"-- \" line when you send; empty when there is none"`
		Admin       bool   `json:"admin" doc:"You may change the template (set-signature-template)"`
		// #80: the HTML signature next to the plain one.
		HTML          mail.HTMLSignature `json:"html" doc:"The HTML signature for everyone; mode empty: none, and mail carries the plain signature alone"`
		SignatureHTML string             `json:"signatureHtml" doc:"Your HTML signature as Fluyo adds it to the HTML part, the logo by its Fluyo URL (in sent mail it travels inside the message); empty when there is none"`
		Logo          *logoInfo          `json:"logo,omitempty" doc:"The logo of the signature; absent when there is none"`
		Removed       []string           `json:"removed,omitempty" doc:"set-signature-html only: what Fluyo took out of the HTML code"`
		People        []string           `json:"people,omitempty" doc:"Admins only: the accounts that filled in their own fields, for preview-signature-html"`
	}
}

type logoInfo struct {
	URL  string `json:"url" doc:"Where the logo is served, without signing in"`
	Type string `json:"type" doc:"image/png, image/jpeg or image/gif"`
	Size int    `json:"size" doc:"In bytes"`
}

func registerSignature(api huma.API, c Config) {
	m := func(ctx context.Context) Mailer { return c.Open(ctx.Value(tokenKey{}).(string)) }
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }
	show := func(ctx context.Context) (*signatureOutput, error) {
		out := &signatureOutput{}
		s := c.setting(me(ctx))
		out.Body.Template, out.Body.Admin = c.setting(audit.Org).Signature, c.isAdmin(me(ctx))
		out.Body.SignatureFields = SignatureFields{Name: s.Name, Role: s.Role, Phone: s.Phone, AddToNew: ptr(!s.NoSignNew), AddToReplies: ptr(!s.NoSignReplies)}
		id, err := m(ctx).Me(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		// The stored name stays as typed, so a later rename of the identity reaches the signature.
		out.Body.AccountName, out.Body.Email = id.Name, id.Email
		f := fields(out.Body.SignatureFields, id)
		out.Body.Booking = c.bookingURL(ctx, me(ctx))
		f["booking"] = out.Body.Booking
		out.Body.Signature = mail.Signature(out.Body.Template, f)
		org := c.setting(audit.Org)
		out.Body.Logo = logoOf(org, origin(ctx))
		if org.HTML != nil {
			out.Body.HTML = *org.HTML
			out.Body.SignatureHTML = mail.RenderHTMLSignature(*org.HTML, f, webSrc(org, origin(ctx)))
		}
		if out.Body.Admin && c.Settings != nil {
			out.Body.People = c.Settings.People()
		}
		return out, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "get-signature", Method: http.MethodGet, Path: "/api/v1/settings/signature", Middlewares: huma.Middlewares{withOrigin},
		Summary: "Your signature: the template for everyone, your own fields and the result", Tags: []string{"Settings"},
		Description: "Fluyo adds signature under a \"-- \" line to every message you send through it (new, reply, forward), once. " +
			"Mail from another mail app does not get it: paste signature into that app.",
	}, func(ctx context.Context, _ *struct{}) (*signatureOutput, error) { return show(ctx) })

	huma.Register(api, huma.Operation{
		OperationID: "put-signature-fields", Method: http.MethodPut, Path: "/api/v1/settings/signature", Middlewares: huma.Middlewares{withOrigin},
		Summary: "Fill in your own fields of the signature", Tags: []string{"Settings"},
		Description: "A line of the template with a field you leave empty is left out.",
	}, func(ctx context.Context, in *struct{ Body SignatureFields }) (*signatureOutput, error) {
		s := c.setting(me(ctx))
		s.Name, s.Role, s.Phone = strings.TrimSpace(in.Body.Name), strings.TrimSpace(in.Body.Role), strings.TrimSpace(in.Body.Phone)
		if in.Body.AddToNew != nil {
			s.NoSignNew = !*in.Body.AddToNew
		}
		if in.Body.AddToReplies != nil {
			s.NoSignReplies = !*in.Body.AddToReplies
		}
		if err := c.put(me(ctx), s); err != nil {
			return nil, err
		}
		return show(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-signature-template", Method: http.MethodPut, Path: "/api/v1/settings/signature/template", Middlewares: huma.Middlewares{withOrigin},
		Summary: "Set the signature for everyone (admins only)", Tags: []string{"Settings"},
		Description: "Plain text with the fields {name}, {role}, {phone}, {email} and {booking} (the person's booking page), filled from each person's own; " +
			"a line with an empty field is left out. Empty: no signature. Only the accounts fluyo serve names in --admins may set it; " +
			"anyone else gets 403.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Template string `json:"template" maxLength:"2000" doc:"The signature for everyone, plain text"`
		}
	}) (*signatureOutput, error) {
		if !c.isAdmin(me(ctx)) {
			return nil, huma.Error403Forbidden("only a Fluyo admin may change the signature for everyone")
		}
		if err := mail.ValidSignature(in.Body.Template); err != nil {
			return nil, apiErr(ctx, err)
		}
		tpl := strings.TrimSpace(strings.ReplaceAll(in.Body.Template, "\r\n", "\n"))
		if err := c.update(audit.Org, func(s *audit.Setting) { s.Signature = tpl }); err != nil {
			return nil, err
		}
		return show(ctx)
	})
	registerHTMLSignature(api, c, show)
}

// fields fills the template's fields; an empty name falls back to the identity's name.
func fields(f SignatureFields, id jmap.Address) map[string]string {
	name := f.Name
	if name == "" {
		name = id.Name
	}
	return map[string]string{"name": name, "role": f.Role, "phone": f.Phone, "email": id.Email}
}

func (c Config) setting(person string) audit.Setting {
	if c.Settings == nil {
		return audit.Setting{}
	}
	return c.Settings.Get(person)
}

// update changes person's settings with f under the settings lock; see audit.Settings.Update.
func (c Config) update(person string, f func(*audit.Setting)) error {
	if c.Settings == nil {
		return huma.Error500InternalServerError("setting not saved")
	}
	if err := c.Settings.Update(person, f); err != nil {
		slog.Error("saving a setting", "err", err)
		return huma.Error500InternalServerError("setting not saved")
	}
	return nil
}

func (c Config) put(person string, s audit.Setting) error {
	if c.Settings == nil {
		return huma.Error500InternalServerError("setting not saved")
	}
	if err := c.Settings.Put(person, s); err != nil {
		slog.Error("saving a setting", "err", err)
		return huma.Error500InternalServerError("setting not saved")
	}
	return nil
}

func (c Config) isAdmin(user string) bool {
	return user != "" && slices.ContainsFunc(c.Admins, func(a string) bool { return strings.EqualFold(a, user) })
}

// signed sets d's signature: the template for everyone, filled with the sender's fields, and the HTML
// of the offers of times its text carries. Every client sends through here, so web, CLI and MCP mail
// carry the same signature and blocks. d.Sign decides for
// this message; without it, the person's setting for new messages or for replies and forwards (reply).
func signed(ctx context.Context, c Config, x Mailer, d mail.Draft, reply bool) (mail.Draft, error) {
	d = withOffers(ctx, c, d)
	org := c.setting(audit.Org)
	t := org.Signature
	if t == "" && (org.HTML == nil || org.HTML.Mode == "") {
		return d, nil
	}
	s := c.setting(ctx.Value(identityKey{}).(Identity).User)
	want := !s.NoSignNew
	if reply {
		want = !s.NoSignReplies
	}
	if d.Sign != nil {
		want = *d.Sign
	}
	if !want {
		return d, nil
	}
	id, err := x.Me(ctx)
	if err != nil {
		return d, err
	}
	f := fields(SignatureFields{Name: s.Name, Role: s.Role, Phone: s.Phone}, id)
	f["booking"] = c.bookingURL(ctx, ctx.Value(identityKey{}).(Identity).User)
	d.Signature = mail.Signature(t, f)
	return withHTMLSignature(c, d, f), nil
}

func ptr[T any](v T) *T { return &v }
