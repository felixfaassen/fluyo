package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// logoPath serves the signature's logo without signing in: recipients of a pasted signature load it.
const logoPath = "/signature/logo"

// registerHTMLSignature adds the HTML signature for everyone (#80): its template, a preview, and the logo.
func registerHTMLSignature(api huma.API, c Config, show func(context.Context) (*signatureOutput, error)) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }
	admin := func(ctx context.Context) error {
		if !c.isAdmin(me(ctx)) {
			return huma.Error403Forbidden("only a Fluyo admin may change the signature for everyone")
		}
		return nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "set-signature-html", Method: http.MethodPut, Path: "/api/v1/settings/signature/html",
		Summary: "Set the HTML signature for everyone (admins only)", Tags: []string{"Settings"},
		Middlewares: huma.Middlewares{withOrigin},
		Description: "Mail goes out as HTML and plain text: mail apps that show HTML get this signature, text-only apps the plain one " +
			"(set-signature-template). Build it from blocks, or write HTML code: Fluyo takes out scripts, forms, style sheets, outside fonts " +
			"and pictures, and removed says what it took out. Mode empty removes the HTML signature. Anyone but an admin gets 403.",
	}, func(ctx context.Context, in *struct{ Body mail.HTMLSignature }) (*signatureOutput, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		t, removed, err := mail.CleanHTMLSignature(in.Body)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		s := c.setting(audit.Org)
		s.HTML = &t
		if t.Mode == "" {
			s.HTML = nil
		}
		if err := c.put(audit.Org, s); err != nil {
			return nil, err
		}
		out, err := show(ctx)
		if err == nil {
			out.Body.Removed = removed
		}
		return out, err
	})

	huma.Register(api, huma.Operation{
		OperationID: "preview-signature-html", Method: http.MethodPost, Path: "/api/v1/settings/signature/html/preview",
		Summary: "Preview an HTML signature for a person, without saving it (admins only)", Tags: []string{"Settings"},
		Middlewares: huma.Middlewares{withOrigin},
		Description: "Renders html with the fields of person (an account people lists; empty: you) as Fluyo would send it, and says " +
			"what saving it would take out of the code.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			HTML   mail.HTMLSignature `json:"html" doc:"The HTML signature to preview, as set-signature-html takes it"`
			Person string             `json:"person,omitempty" maxLength:"200" doc:"An account from people; empty: you"`
		}
	}) (*struct {
		Body struct {
			SignatureHTML string   `json:"signatureHtml" doc:"The signature as it would be sent, the logo by its Fluyo URL"`
			Removed       []string `json:"removed" doc:"What saving it would take out of the code"`
		}
	}, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		t, removed, err := mail.CleanHTMLSignature(in.Body.HTML)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		cur, err := show(ctx)
		if err != nil {
			return nil, err
		}
		f := fields(cur.Body.SignatureFields, jmap.Address{Name: cur.Body.AccountName, Email: cur.Body.Email})
		if p := in.Body.Person; p != "" && !strings.EqualFold(p, me(ctx)) {
			if c.Settings == nil || !slices.Contains(c.Settings.People(), p) {
				return nil, huma.Error404NotFound("no one by that account has filled in their fields")
			}
			s := c.setting(p)
			email := ""
			if strings.Contains(p, "@") {
				email = p
			}
			f = fields(SignatureFields{Name: cmp.Or(s.Name, p), Role: s.Role, Phone: s.Phone}, jmap.Address{Name: p, Email: email})
		}
		out := &struct {
			Body struct {
				SignatureHTML string   `json:"signatureHtml" doc:"The signature as it would be sent, the logo by its Fluyo URL"`
				Removed       []string `json:"removed" doc:"What saving it would take out of the code"`
			}
		}{}
		out.Body.SignatureHTML = mail.RenderHTMLSignature(t, f, logoURL(cur.Body.Logo))
		out.Body.Removed = removed
		if out.Body.Removed == nil {
			out.Body.Removed = []string{}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-signature-logo", Method: http.MethodPut, Path: "/api/v1/settings/signature/logo",
		Summary: "Upload the logo of the HTML signature (admins only)", Tags: []string{"Settings"},
		Middlewares: huma.Middlewares{withOrigin}, MaxBodyBytes: 4 * mail.MaxLogo,
		Description: fmt.Sprintf("The request body is the picture: PNG, JPEG or GIF, at most %d KB, its type read from its content. "+
			"SVG is refused, as Outlook and Gmail do not show it. Sent mail carries the logo inside the message.", mail.MaxLogo>>10),
	}, func(ctx context.Context, in *struct {
		RawBody []byte `contentType:"application/octet-stream"`
	}) (*signatureOutput, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		typ, err := checkLogo(in.RawBody)
		if err != nil {
			return nil, err
		}
		s := c.setting(audit.Org)
		s.Logo, s.LogoType = in.RawBody, typ
		if err := c.put(audit.Org, s); err != nil {
			return nil, err
		}
		return show(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-signature-logo", Method: http.MethodDelete, Path: "/api/v1/settings/signature/logo",
		Summary: "Remove the logo of the HTML signature (admins only)", Tags: []string{"Settings"},
		Middlewares: huma.Middlewares{withOrigin},
	}, func(ctx context.Context, _ *struct{}) (*signatureOutput, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		s := c.setting(audit.Org)
		s.Logo, s.LogoType = nil, ""
		if err := c.put(audit.Org, s); err != nil {
			return nil, err
		}
		return show(ctx)
	})
}

// checkLogo returns the picture's type, read from its bytes, or the error the editor shows.
func checkLogo(b []byte) (string, error) {
	if len(b) > mail.MaxLogo {
		return "", huma.Error413RequestEntityTooLarge(fmt.Sprintf("It is %d KB, and a logo can be %d KB at most. Fluyo shows it at 56 px, so a PNG of 112 to 240 px is plenty.",
			(len(b)+1023)>>10, mail.MaxLogo>>10))
	}
	typ, _, _ := strings.Cut(http.DetectContentType(b), ";")
	if slices.Contains(mail.LogoTypes, typ) {
		return typ, nil
	}
	if bytes.Contains(bytes.ToLower(b[:min(len(b), 1024)]), []byte("<svg")) {
		return "", huma.Error415UnsupportedMediaType("Outlook and Gmail do not show SVG pictures. Save it as PNG, JPG or GIF and upload that.")
	}
	return "", huma.Error415UnsupportedMediaType("A logo is a PNG, JPG or GIF picture.")
}

// logoOf describes the organisation's logo, served from origin; nil without one.
func logoOf(org audit.Setting, origin string) *logoInfo {
	if len(org.Logo) == 0 {
		return nil
	}
	sum := sha256.Sum256(org.Logo)
	// The hash in the query makes a new logo a new URL, so a cached old one is never shown.
	return &logoInfo{URL: origin + logoPath + "?v=" + hex.EncodeToString(sum[:6]), Type: org.LogoType, Size: len(org.Logo)}
}

func logoURL(l *logoInfo) string {
	if l == nil {
		return ""
	}
	return l.URL
}

// withHTMLSignature adds the HTML signature to d, the logo as cid:, when the organisation has one.
func withHTMLSignature(c Config, d mail.Draft, f map[string]string) mail.Draft {
	org := c.setting(audit.Org)
	if org.HTML == nil {
		return d
	}
	src := ""
	if len(org.Logo) > 0 {
		src = "cid:" + mail.LogoCID
	}
	d.SignatureHTML = mail.RenderHTMLSignature(*org.HTML, f, src)
	if d.SignatureHTML != "" && src != "" && strings.Contains(d.SignatureHTML, src) {
		d.Logo = &mail.Logo{Data: org.Logo, Type: org.LogoType}
	}
	return d
}

// serveLogo answers logoPath: the logo, to anyone, as recipients of a pasted signature load it.
func (c Config) serveLogo(w http.ResponseWriter, r *http.Request) {
	org := c.setting(audit.Org)
	if len(org.Logo) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", org.LogoType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(org.Logo)
}
