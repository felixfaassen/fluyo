package server

import (
	"context"
	"net/http"
	"net/url"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/felixfaassen/fluyo/internal/mail"
)

type originKey struct{}

// withOrigin puts the origin the request was sent to in its context: an article's own pictures
// are named by absolute URL in its Content-Security-Policy.
func withOrigin(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	next(huma.WithValue(ctx, originKey{}, scheme+"://"+r.Host))
}

type articleOutput struct {
	Body mail.Article
}

type pictureOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	CSP          string `header:"Content-Security-Policy"`
	NoSniff      string `header:"X-Content-Type-Options"` // a part that claims to be a picture may carry HTML
	Body         []byte
}

type imageSendersOutput struct {
	Body struct {
		Senders []string `json:"senders" doc:"Addresses, and @ and a domain for anyone at it, sorted"`
	}
}

func registerArticles(api huma.API, m func(context.Context) Mailer) {
	huma.Register(api, huma.Operation{
		OperationID: "read-article", Method: http.MethodGet, Path: prefix + "/messages/{id}/article",
		Summary: "Read a message in its own layout", Tags: []string{"Display"}, Middlewares: huma.Middlewares{withOrigin},
		Description: "The message's HTML made safe for a sandboxed iframe (srcdoc, sandbox=\"allow-same-origin\" and nothing more): " +
			"scripts, event handlers, forms, base and meta refresh are removed, links keep http, https and mailto only, and URLs " +
			"to Fluyo itself are dropped. Pictures on the web load only for a sender in list-image-senders; tracking pixels " +
			"are removed. The message's own pictures (cid:) are served by read-picture. html is empty for a message without HTML.",
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" doc:"Message id"`
	}) (*articleOutput, error) {
		origin, _ := ctx.Value(originKey{}).(string)
		a, err := m(ctx).Article(ctx, in.ID, origin+prefix+"/messages/"+url.PathEscape(in.ID)+"/pictures/")
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &articleOutput{Body: a}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-picture", Method: http.MethodGet, Path: prefix + "/messages/{id}/pictures/{cid}",
		Summary: "Get a picture inside a message", Tags: []string{"Display"},
		Description: "A PNG, GIF, JPEG or WebP picture the message carries, by its Content-ID, as read-article links to it.",
		Responses: map[string]*huma.Response{"200": {Description: "The picture", Content: map[string]*huma.MediaType{
			"image/png": {}, "image/gif": {}, "image/jpeg": {}, "image/webp": {}}}},
	}, func(ctx context.Context, in *struct {
		ID  string `path:"id" doc:"Message id"`
		CID string `path:"cid" doc:"Content-ID of the picture, without angle brackets"`
	}) (*pictureOutput, error) {
		b, typ, err := m(ctx).Picture(ctx, in.ID, in.CID)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &pictureOutput{ContentType: typ, CacheControl: "private, max-age=86400", CSP: "default-src 'none'; sandbox", NoSniff: "nosniff", Body: b}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-image-senders", Method: http.MethodGet, Path: prefix + "/senders/images",
		Summary: "List the senders whose pictures load", Tags: []string{"Triage"},
	}, func(ctx context.Context, _ *struct{}) (*imageSendersOutput, error) {
		senders, err := m(ctx).ImageSenders(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &imageSendersOutput{}
		out.Body.Senders = senders
		return out, nil
	})

	for _, h := range []struct {
		op, method, summary string
		show                bool
	}{
		{"show-images", http.MethodPut, "Load a sender's pictures from the web", true},
		{"block-images", http.MethodDelete, "Block a sender's pictures from the web again", false},
	} {
		huma.Register(api, huma.Operation{
			OperationID: h.op, Method: h.method, Path: prefix + "/senders/images", DefaultStatus: http.StatusNoContent,
			Summary: h.summary, Tags: []string{"Triage"},
			Description: "Pictures on the web load in read-article for the senders in this list; loading them tells the sender " +
				"the message was opened. Pictures of the message itself always show.",
		}, func(ctx context.Context, in *struct{ Body senderBody }) (*struct{}, error) {
			target(ctx, in.Body.Sender)
			return nil, apiErr(ctx, m(ctx).ShowImages(ctx, in.Body.Sender, h.show))
		})
	}
}
