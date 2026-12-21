package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// logoPath serves the signature's logo, and picturePath its other pictures, without signing in:
// recipients of a pasted signature load them.
const (
	logoPath    = "/signature/logo"
	picturePath = "/signature/picture/"
)

// maxCode is the largest request with HTML code: pictures in data: URIs make it large.
const maxCode = 8 << 20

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
		Middlewares: huma.Middlewares{withOrigin}, MaxBodyBytes: maxCode,
		Description: "Mail goes out as HTML and plain text: mail apps that show HTML get this signature, text-only apps the plain one " +
			"(set-signature-template). Build it from blocks, or write HTML code: Fluyo takes out scripts, forms, style sheets and outside fonts. " +
			"Pictures on https or in a data: URI stay: Fluyo fetches each once, keeps a copy (PNG, JPEG or GIF, at most 1 MB) and sends it " +
			"inside every mail; the code then holds {picture:<id>} for it. removed says what it took out, with the reason for each picture. " +
			"Mode empty removes the HTML signature. Anyone but an admin gets 403.",
	}, func(ctx context.Context, in *struct{ Body mail.HTMLSignature }) (*signatureOutput, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		t, removed, err := mail.CleanHTMLSignature(in.Body)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		// The pictures are fetched outside the settings lock; the entry is written under it.
		var pics map[string]audit.Picture
		t, pics, removed = storePictures(ctx, t, c.setting(audit.Org).Pictures, removed)
		if err := c.update(audit.Org, func(s *audit.Setting) {
			s.Pictures, s.HTML = pics, &t
			if t.Mode == "" {
				s.HTML = nil
			}
		}); err != nil {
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
		Middlewares: huma.Middlewares{withOrigin}, MaxBodyBytes: maxCode,
		Description: "Renders html with the fields of person (an account people lists; empty: you) as Fluyo would send it, and says " +
			"what saving it would take out of the code. Pictures not stored yet show from where they are; saving fetches them.",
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
		f["booking"] = cur.Body.Booking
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
			f["booking"] = c.bookingURL(ctx, p)
		}
		out := &struct {
			Body struct {
				SignatureHTML string   `json:"signatureHtml" doc:"The signature as it would be sent, the logo by its Fluyo URL"`
				Removed       []string `json:"removed" doc:"What saving it would take out of the code"`
			}
		}{}
		out.Body.SignatureHTML = mail.RenderHTMLSignature(t, f, webSrc(c.setting(audit.Org), origin(ctx)))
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
		Description: "The request body is the picture: PNG, JPEG or GIF, at most 1 MB, its type read from its content. " +
			"SVG is refused, as Outlook and Gmail do not show it. Sent mail carries the logo inside the message.",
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
		logo := bytes.Clone(in.RawBody) // huma reuses RawBody's buffer for later requests
		if err := c.update(audit.Org, func(s *audit.Setting) { s.Logo, s.LogoType = logo, typ }); err != nil {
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
		if err := c.update(audit.Org, func(s *audit.Setting) { s.Logo, s.LogoType = nil, "" }); err != nil {
			return nil, err
		}
		return show(ctx)
	})
}

func origin(ctx context.Context) string {
	o, _ := ctx.Value(originKey{}).(string)
	return o
}

// checkLogo returns the picture's type, read from its bytes, or the error the editor shows.
func checkLogo(b []byte) (string, error) {
	if len(b) > mail.MaxLogo {
		return "", huma.Error413RequestEntityTooLarge(fmt.Sprintf("It is %s, and a logo can be 1 MB at most. Fluyo shows it at 56 px, so a PNG of 112 to 240 px is plenty.", size(len(b))))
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

// webSrc gives the src of the logo and each stored picture on the web: its Fluyo URL on origin.
func webSrc(org audit.Setting, origin string) func(id string) string {
	return func(id string) string {
		if id == "logo" {
			if l := logoOf(org, origin); l != nil {
				return l.URL
			}
			return ""
		}
		if _, ok := org.Pictures[id]; ok {
			return origin + picturePath + id
		}
		return ""
	}
}

// withHTMLSignature adds the HTML signature to d, its pictures as cid: parts, when the organisation has one.
func withHTMLSignature(c Config, d mail.Draft, f map[string]string) mail.Draft {
	org := c.setting(audit.Org)
	if org.HTML == nil {
		return d
	}
	pics := map[string]mail.Picture{}
	d.SignatureHTML = mail.RenderHTMLSignature(*org.HTML, f, func(id string) string {
		p := mail.Picture{CID: id + "@fluyo", Data: org.Pictures[id].Data, Type: org.Pictures[id].Type}
		if id == "logo" {
			p = mail.Picture{CID: mail.LogoCID, Data: org.Logo, Type: org.LogoType}
		}
		if len(p.Data) == 0 {
			return ""
		}
		pics[id] = p
		return "cid:" + p.CID
	})
	if d.SignatureHTML == "" {
		return d
	}
	for _, id := range slices.Sorted(maps.Keys(pics)) {
		d.Pictures = append(d.Pictures, pics[id])
	}
	return d
}

// serveLogo answers logoPath and picturePath: the logo or a stored picture, to anyone, as recipients
// of a pasted signature load them.
func (c Config) serveLogo(w http.ResponseWriter, r *http.Request) {
	org := c.setting(audit.Org)
	data, typ := org.Logo, org.LogoType
	if id := r.PathValue("id"); id != "" {
		data, typ = org.Pictures[id].Data, org.Pictures[id].Type
	}
	if len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}
