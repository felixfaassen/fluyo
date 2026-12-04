package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// defaultMaxUpload is Stalwart's default maxSizeUpload, for a session that names none.
const defaultMaxUpload = 50_000_000

// DraftID is the draft id path parameter.
type DraftID struct {
	ID string `path:"id" maxLength:"255" doc:"Draft id, as list-drafts or save-draft gives it"`
}

// registerCompose adds New message: drafts, the people to suggest, and attachments.
func registerCompose(api huma.API, c Config, m func(context.Context) Mailer) {
	huma.Register(api, huma.Operation{
		OperationID: "compose-info", Method: http.MethodGet, Path: prefix + "/compose",
		Summary: "What New message needs: people to suggest and the upload limit", Tags: []string{"Drafts"},
		Description: "people: who you mailed with, newest first, from the senders, recipients and copies of your newest 500 messages, " +
			"without your own addresses. maxUpload: the largest file upload-attachment takes, in bytes, the mail server's own limit.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			People    []jmap.Address `json:"people" doc:"Who you mailed with, newest first, each address once"`
			MaxUpload int64          `json:"maxUpload" doc:"The largest file upload-attachment takes, in bytes"`
		}
	}, error) {
		x := m(ctx)
		people, err := x.People(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &struct {
			Body struct {
				People    []jmap.Address `json:"people" doc:"Who you mailed with, newest first, each address once"`
				MaxUpload int64          `json:"maxUpload" doc:"The largest file upload-attachment takes, in bytes"`
			}
		}{}
		out.Body.People = people
		if out.Body.MaxUpload, err = maxUpload(ctx, x); err != nil {
			return nil, apiErr(ctx, err)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-drafts", Method: http.MethodGet, Path: prefix + "/drafts",
		Summary: "List your drafts", Tags: []string{"Drafts"},
		Description: "The Drafts mailbox, newest first: drafts saved in Fluyo and in any other mail app.",
	}, func(ctx context.Context, in *struct{ PageParams }) (*struct {
		Body struct {
			Items []mail.DraftSummary `json:"items" doc:"Newest first"`
		}
	}, error) {
		items, err := m(ctx).Drafts(ctx, in.page())
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []mail.DraftSummary `json:"items" doc:"Newest first"`
			}
		}{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "save-draft", Method: http.MethodPost, Path: prefix + "/drafts", DefaultStatus: http.StatusCreated,
		Summary: "Save a draft", Tags: []string{"Drafts"},
		Description: "Stores the message in Drafts, where every mail app sees it, and returns its new id. With draft, that earlier version " +
			"goes in the same step, so Drafts holds the newest one only. A draft may be unfinished: recipients and subject can be empty. " +
			"Send it with send-message and draft set to its id.",
	}, func(ctx context.Context, in *struct{ Body mail.Draft }) (*idOutput, error) {
		target(ctx, in.Body.DraftID)
		id, err := m(ctx).SaveDraft(ctx, in.Body)
		return sent(ctx, id, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-draft", Method: http.MethodGet, Path: prefix + "/drafts/{id}",
		Summary: "Open a draft", Tags: []string{"Drafts"},
	}, func(ctx context.Context, in *DraftID) (*struct{ Body mail.SavedDraft }, error) {
		d, err := m(ctx).ReadDraft(ctx, in.ID)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &struct{ Body mail.SavedDraft }{d}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-draft", Method: http.MethodDelete, Path: prefix + "/drafts/{id}", DefaultStatus: http.StatusNoContent,
		Summary: "Discard a draft", Tags: []string{"Drafts"},
		Description: "Deletes the draft for good, in every mail app. Only a draft in Drafts: any other id is not found.",
	}, func(ctx context.Context, in *DraftID) (*struct{}, error) {
		return nil, apiErr(ctx, m(ctx).DeleteDraft(ctx, in.ID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "upload-attachment", Method: http.MethodPost, Path: prefix + "/attachments", DefaultStatus: http.StatusCreated,
		Summary: "Upload a file to attach", Tags: []string{"Drafts"},
		Description: "The request body is the file itself, its media type in Content-Type. Returns the attachment to put in the attachments " +
			"of save-draft or send-message. A file over the mail server's upload limit (maxUpload of compose-info) answers 413.",
		MaxBodyBytes: -1, // limitUpload sets the limit per request, from the mail server's
		Middlewares:  huma.Middlewares{limitUpload(api, c)},
	}, func(ctx context.Context, in *struct {
		Name    string `query:"name" required:"true" minLength:"1" maxLength:"255" doc:"File name"`
		Type    string `header:"Content-Type" doc:"Media type of the file; application/octet-stream when empty"`
		RawBody []byte `contentType:"application/octet-stream"`
	}) (*struct{ Body mail.Attachment }, error) {
		target(ctx, in.Name)
		typ, _, _ := strings.Cut(in.Type, ";")
		a, err := m(ctx).Upload(ctx, in.Name, strings.TrimSpace(typ), bytes.NewReader(in.RawBody))
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &struct{ Body mail.Attachment }{a}, nil
	})
}

// maxUpload is the mail server's upload limit, or Stalwart's default when it names none.
func maxUpload(ctx context.Context, x Mailer) (int64, error) {
	n, err := x.MaxUpload(ctx)
	if err != nil || n <= 0 {
		return defaultMaxUpload, err
	}
	return n, nil
}

// limitUpload refuses a file over the mail server's upload limit before reading it: by its
// Content-Length, and by counting the bytes of a body without one.
// shortcut: the API holds the file in memory while it passes it on (up to the limit); stream it when files grow past that.
func limitUpload(api huma.API, c Config) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humago.Unwrap(ctx)
		token, _ := ctx.Context().Value(tokenKey{}).(string)
		// On an error the default stands: the upload meets the same error and answers it with its
		// headers intact, a 429's Retry-After included.
		limit, _ := maxUpload(ctx.Context(), c.Open(token))
		if r.ContentLength > limit {
			_ = huma.WriteErr(api, ctx, http.StatusRequestEntityTooLarge, tooLarge(limit))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next(ctx)
	}
}

func tooLarge(limit int64) string {
	return fmt.Sprintf("The file is larger than the %d MB the mail server takes.", limit/1_000_000)
}
