package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/mail"
)

type readingOutput struct {
	Body struct {
		Items []mail.Reading `json:"items" doc:"Newest first"`
	}
}

type hiddenOutput struct {
	Body struct {
		Senders []string `json:"senders" doc:"Addresses, and @ and a domain for anyone at it, sorted"`
	}
}

// senderBody is a sender address or @domain, as decide-sender takes it.
type senderBody struct {
	Sender string `json:"sender" maxLength:"320" pattern:"^(@[A-Za-z0-9.-]+|[^@ ]+@[^@ ]+)$" patternDescription:"a mail address or @domain" doc:"Sender address, or @ and a domain (@example.com) for anyone at that domain"`
}

func registerUpdates(api huma.API, m func(context.Context) Mailer) {
	huma.Register(api, huma.Operation{
		OperationID: "read-updates", Method: http.MethodGet, Path: prefix + "/updates",
		Summary: "Read Updates as text", Tags: []string{"Mail"},
		Description: "The Updates stream message by message, newest first, each with its whole body as text: an HTML-only " +
			"newsletter is turned into text, paragraphs, headings and links kept, pictures left out (pictures counts them). " +
			"Senders hidden from the reading view are left out; their mail stays in Updates and in list-stream. Page with offset and limit: " +
			"a page can hold fewer than limit while more follow, so only an empty page means the end, and a message can come again on " +
			"the next page; skip ids you already have.",
	}, func(ctx context.Context, in *struct {
		Offset int `query:"offset" minimum:"0" default:"0" doc:"Number of messages to skip"`
		Limit  int `query:"limit" minimum:"1" maximum:"50" default:"10" doc:"Number of messages to return"`
	}) (*readingOutput, error) {
		items, err := m(ctx).ReadUpdates(ctx, mail.Page{Offset: in.Offset, Limit: in.Limit})
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &readingOutput{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "mark-read", Method: http.MethodPost, Path: prefix + "/updates/read",
		Summary: "Mark updates read", Tags: []string{"Mail"},
		Description: "Marks each message read, the message alone and not its conversation, in one change. " +
			"undo lists the messages that were unread; send it to undo to make them unread again.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			IDs []string `json:"ids" minItems:"1" maxItems:"100" doc:"Message ids, as read-updates gives them"`
		}
	}) (*undoOutput, error) {
		target(ctx, in.Body.IDs...)
		before, err := m(ctx).MarkRead(ctx, in.Body.IDs)
		return undoOut(ctx, before, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-hidden", Method: http.MethodGet, Path: prefix + "/updates/hidden",
		Summary: "List the senders hidden from the reading view", Tags: []string{"Triage"},
	}, func(ctx context.Context, _ *struct{}) (*hiddenOutput, error) {
		senders, err := m(ctx).Hidden(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &hiddenOutput{}
		out.Body.Senders = senders
		return out, nil
	})

	for _, h := range []struct {
		op, method, summary string
		hide                bool
	}{
		{"hide-sender", http.MethodPut, "Hide a sender from the reading view of Updates", true},
		{"show-sender", http.MethodDelete, "Show a hidden sender in the reading view again", false},
	} {
		huma.Register(api, huma.Operation{
			OperationID: h.op, Method: h.method, Path: prefix + "/updates/hidden", DefaultStatus: http.StatusNoContent,
			Summary: h.summary, Tags: []string{"Triage"},
			Description: "Only the reading view changes: the sender's mail stays in Updates, in list-stream and in search, " +
				"and new mail from them still arrives there.",
		}, func(ctx context.Context, in *struct{ Body senderBody }) (*struct{}, error) {
			target(ctx, in.Body.Sender)
			return nil, apiErr(ctx, m(ctx).Hide(ctx, in.Body.Sender, h.hide))
		})
	}
}
