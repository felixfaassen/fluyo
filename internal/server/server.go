// Package server is the HTTP API of `fluyo serve`: a thin layer over internal/mail and internal/calendar that writes
// every operation to the audit log. Each request carries the caller's Stalwart access token, or
// the session cookie of the web login (Web), which stands for a token the server keeps.
package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/documents"
	"github.com/felixfaassen/fluyo/internal/drive"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// Mailer is what the API needs of one user's mail; *mail.Mail implements it.
type Mailer interface {
	List(ctx context.Context, s mail.Stream, p mail.Page) ([]mail.Summary, error)
	ListMessages(ctx context.Context, s mail.Stream, p mail.Page) ([]mail.Summary, error)
	Follow(ctx context.Context, now time.Time) ([]mail.Followed, error)
	Everyone(ctx context.Context, id string) (to, cc []jmap.Address, err error)
	Read(ctx context.Context, id string) (mail.Message, error)
	Thread(ctx context.Context, id string, trashed bool) ([]mail.Message, error)
	Manage(ctx context.Context, a mail.Action, ids []string, folder string) ([]mail.Outcome, []mail.Before, error)
	Undo(ctx context.Context, before []mail.Before) error
	DeleteMessage(ctx context.Context, id string) ([]mail.Before, error)
	UnreadFrom(ctx context.Context, id string) ([]mail.Before, error)
	Forward(ctx context.Context, id string, d mail.Draft) (string, error)
	Folders(ctx context.Context) ([]mail.Folder, error)
	ListFolder(ctx context.Context, id string, p mail.Page) ([]mail.Summary, error)
	EmptyTrash(ctx context.Context) (int, error)
	Seen(ctx context.Context, id string, on bool) error
	Search(ctx context.Context, q mail.Query, p mail.Page) ([]mail.Summary, error)
	SearchMessages(ctx context.Context, q mail.Query, p mail.Page) ([]mail.Summary, error)
	Send(ctx context.Context, d mail.Draft) (string, error)
	Reply(ctx context.Context, id string, d mail.Draft) (string, error)
	Decide(ctx context.Context, sender string, d mail.Decision) error
	MoveToStream(ctx context.Context, sender string, s mail.Stream) error
	Undecide(ctx context.Context, sender string) error
	Clear(ctx context.Context, s mail.Stream) ([]string, error)
	Restore(ctx context.Context, s mail.Stream, ids []string) ([]string, error)
	Pile(ctx context.Context, p mail.Stream, on bool, at time.Time, ids []string) ([]mail.Outcome, []mail.Before, error)
	SchedulerKey(ctx context.Context) (string, error)
	AppPasswords(ctx context.Context) ([]mail.AppPassword, error)
	CreateAppPassword(ctx context.Context, device string) (mail.AppPassword, string, error)
	DeleteAppPassword(ctx context.Context, id string) error
	SaveDraft(ctx context.Context, d mail.Draft) (string, error)
	ReadDraft(ctx context.Context, id string) (mail.SavedDraft, error)
	Drafts(ctx context.Context, p mail.Page) ([]mail.DraftSummary, error)
	DeleteDraft(ctx context.Context, id string) error
	People(ctx context.Context) ([]jmap.Address, error)
	Upload(ctx context.Context, name, typ string, body io.Reader) (mail.Attachment, error)
	MaxUpload(ctx context.Context) (int64, error)
	Files(ctx context.Context, q mail.FileQuery, cursor string, limit int) (mail.Files, error)
	Download(ctx context.Context, blobID, name, typ string) (io.ReadCloser, error)
	Me(ctx context.Context) (jmap.Address, error)
	ReadUpdates(ctx context.Context, p mail.Page) ([]mail.Reading, error)
	MarkRead(ctx context.Context, ids []string) ([]mail.Before, error)
	Hide(ctx context.Context, sender string, hidden bool) error
	Hidden(ctx context.Context) ([]string, error)
	Article(ctx context.Context, id, cidBase string) (mail.Article, error)
	Picture(ctx context.Context, id, cid string) ([]byte, string, error)
	ShowImages(ctx context.Context, sender string, show bool) error
	ImageSenders(ctx context.Context) ([]string, error)
	UpdateStories(ctx context.Context, p mail.Page, pictures string) ([]mail.Story, error)
	Stories(ctx context.Context, id, pictures string) ([]mail.Story, error)
}

// Opener returns the mail of the user who owns the access token.
type Opener func(token string) Mailer

type (
	tokenKey  struct{}
	cookieKey struct{} // the request authenticated with the web session cookie; its value is the session id
)

const prefix = "/api/v1/mail"

// Config is what the API runs on. Only the OpenAPI document can be built from a zero Config.
type Config struct {
	Open Opener
	// Calendar opens a user's calendars and contacts; nil answers those operations with 501.
	Calendar CalendarOpener
	Who      Who
	Log      *audit.Log
	Grants   *audit.Grants
	// Settings holds each person's settings; nil serves the defaults and refuses changes.
	Settings *audit.Settings
	// Admins are the accounts that may change the settings for everyone: the signature and the booking policy.
	Admins []string
	// Web is the browser login; nil serves no /auth routes and accepts bearer tokens only.
	Web *Web
	// Scheduler returns Remind me messages; nil sets reminders without creating a scheduler key.
	Scheduler *Scheduler
	// Bookings holds the booking pages' keys and bookings; nil serves no booking pages.
	Bookings *Bookings
	// Drive is the drive (`fluyo serve --drive-dir`), served over WebDAV at /dav/drive/; nil answers its
	// operations with 501 and serves no WebDAV.
	Drive *drive.Drive
	// Documents is Collabora Online (`fluyo serve --documents-url`), which edits Office files in the
	// browser; nil is browser editing off, and /auth/me says so.
	Documents *documents.Collabora
	// Editor is the document editor in the browser (Collabora Online); nil answers open-drive-document
	// with 501. The WOPI host at /wopi/files/ is served whenever the drive is on.
	Editor Editor
	// WOPIURL is the origin the editor reaches fluyo serve on, for the WOPISrc of a file; empty uses
	// the web app's public URL.
	WOPIURL string
	// Org names the organisation's groups deploy/install.sh makes (`fluyo serve --everyone-group`,
	// --calendars-group); without them the calendar settings for everyone answer 409.
	Org calendar.Org

	follows  *followTimes // New sets it: when list-stream last applied Follow, per person
	orgTimes *followTimes // New sets it: when a list read last tried to apply the calendar setting for everyone
}

// New builds the API. The OpenAPI document is served at /api/v1/openapi.json, liveness at /healthz.
func New(c Config) (*http.ServeMux, huma.API) {
	c.follows = &followTimes{at: map[string]time.Time{}}
	c.orgTimes = &followTimes{at: map[string]time.Time{}}
	if c.Editor == nil && c.Documents != nil {
		c.Editor = collabora{c.Documents}
	}
	cfg := huma.DefaultConfig("Fluyo API", "1.0.0")
	cfg.Info.Description = "Mail for the Fluyo CLI, TUI, MCP server and web UI. " +
		"Authenticate with a Stalwart OIDC access token, as `fluyo login` obtains. " +
		"The web app authenticates with the session cookie of its login (`/auth/login`) instead; " +
		"such a request counts as `Fluyo-Client: web`, and a write with it must send that header.\n\n" +
		"Every operation is written to the caller's audit log (`GET /api/v1/audit`). Clients may send:\n\n" +
		"- `Fluyo-Client`: `cli`, `mcp`, `web` or `api` (the default).\n" +
		"- `Fluyo-Agent`: the agent acting. An agent acts for a person with a token issued to its own OIDC client, " +
		"which the person bound to it with `PUT /api/v1/agents/{name}`; the header must name that agent.\n" +
		"- `Fluyo-Instruction`: the instruction behind the action, at most 1000 characters.\n\n" +
		"Every response carries a `Fluyo-Request-Id` header; an error body repeats it as `request_id`. " +
		"The server log and the audit entry name the same id."
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath = "/api/v1/openapi", "", ""
	cfg.CreateHooks = nil // no $schema links in responses
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearer": {Type: "http", Scheme: "bearer", Description: "Stalwart OIDC access token"},
	}
	cfg.Security = []map[string][]string{{"bearer": {}}}
	cfg.Transformers = append(cfg.Transformers, func(ctx huma.Context, _ string, v any) (any, error) {
		if e, ok := v.(*Error); ok {
			e.RequestID = requestID(ctx.Context())
		}
		return v, nil
	})
	mux := http.NewServeMux()
	api := humago.New(mux, cfg)
	api.UseMiddleware(withRequestID, func(ctx huma.Context, next func(huma.Context)) {
		if isPublic(ctx) {
			next(ctx) // the booking page: no sign-in, and its own audit entries
			return
		}
		tok, ok := strings.CutPrefix(ctx.Header("Authorization"), "Bearer ")
		if ok && strings.TrimSpace(tok) != "" {
			next(huma.WithValue(ctx, tokenKey{}, tok))
			return
		}
		if c.Web != nil {
			r, _ := humago.Unwrap(ctx)
			if tok, _, ok := c.Web.token(r); ok {
				// The custom header is the CSRF guard: a cross-site form cannot set it.
				if m := ctx.Method(); m != http.MethodGet && m != http.MethodHead && ctx.Header(HeaderClient) != "web" {
					_ = huma.WriteErr(api, ctx, http.StatusForbidden, HeaderClient+": web is required with the session cookie")
					return
				}
				next(huma.WithValue(huma.WithValue(ctx, tokenKey{}, tok), cookieKey{}, c.Web.sessionID(r)))
				return
			}
		}
		ctx.SetHeader("WWW-Authenticate", "Bearer")
		_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "missing bearer token")
	}, auditor(api, c))
	register(api, c)
	registerAudit(api, c)
	registerSettings(api, c)
	registerSignature(api, c)
	registerCalendar(api, c)
	registerBooking(api, c)
	registerOffers(api, c)
	registerAdmin(api, c)
	registerOpening(api, c)
	registerStyle(api, c)
	registerOrg(api, c)
	registerDrive(api, c)
	registerAppPasswords(api, c)
	if c.Web != nil {
		c.Web.Register(mux, c.isAdmin, c.Documents != nil, c.signedIn)
	}
	if c.Drive != nil {
		mux.Handle("/dav/drive/", c.dav())
		origin := ""
		if c.Web != nil {
			origin = c.Web.PublicURL
		}
		mux.Handle("/wopi/files/", c.Drive.WOPI(origin))
	}
	mux.HandleFunc("GET "+logoPath, c.serveLogo)
	mux.HandleFunc("GET "+picturePath+"{id}", c.serveLogo)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if err := c.Log.Err(); err != nil {
			http.Error(w, "audit log unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	return mux, api
}

// PageParams are the paging query parameters; exported because huma reads only exported embeds.
type PageParams struct {
	Offset int `query:"offset" minimum:"0" default:"0" doc:"Number of messages to skip"`
	Limit  int `query:"limit" minimum:"1" maximum:"100" default:"20" doc:"Number of messages to return"`
}

func (p PageParams) page() mail.Page { return mail.Page{Offset: p.Offset, Limit: p.Limit} }

type listOutput struct {
	Body struct {
		Items []mail.Summary `json:"items" doc:"Newest first"`
	}
}

func list(ctx context.Context, items []mail.Summary, err error) (*listOutput, error) {
	if err != nil {
		return nil, apiErr(ctx, err)
	}
	out := &listOutput{}
	out.Body.Items = items
	if out.Body.Items == nil {
		out.Body.Items = []mail.Summary{}
	}
	return out, nil
}

type threadOutput struct {
	Body struct {
		Items []mail.Message `json:"items" doc:"Oldest first"`
		To    []jmap.Address `json:"to" doc:"Who a reply to everyone at the end of the conversation goes to (reply with all): the newest message's sender and recipients, without you"`
		Cc    []jmap.Address `json:"cc" doc:"Who that reply copies: the newest message's Cc, without you"`
	}
}

type idOutput struct {
	Body struct {
		ID string `json:"id" doc:"Id of the sent message"`
	}
}

func sent(ctx context.Context, id string, err error) (*idOutput, error) {
	if err != nil {
		return nil, apiErr(ctx, err)
	}
	target(ctx, id)
	out := &idOutput{}
	out.Body.ID = id
	return out, nil
}

type idsOutput struct {
	Body struct {
		IDs []string `json:"ids" doc:"clear-stream: the ids of the cleared messages. restore-stream: the ids that were not in the Archive folder and stayed where they were."`
	}
}

func idsOut(ctx context.Context, ids []string, err error) (*idsOutput, error) {
	if err != nil {
		return nil, apiErr(ctx, err)
	}
	out := &idsOutput{}
	out.Body.IDs = ids
	if out.Body.IDs == nil {
		out.Body.IDs = []string{}
	}
	return out, nil
}

// MessageID is the message id path parameter.
type MessageID struct {
	ID string `path:"id" maxLength:"255" doc:"Message id"`
}

func register(api huma.API, c Config) {
	m := func(ctx context.Context) Mailer { return c.Open(ctx.Value(tokenKey{}).(string)) }

	huma.Register(api, huma.Operation{
		OperationID: "list-stream", Method: http.MethodGet, Path: prefix + "/streams/{stream}",
		Summary: "List a stream", Tags: []string{"Mail"},
		Description: "By conversation (the default): one item per conversation, the newest of its messages in the stream, " +
			"with count, participants and the unread state of the whole conversation; a new message puts the conversation on top. " +
			"by=message lists every message on its own. For an account without a scheduler key, listing by conversation " +
			"also applies the follow rules, at most once a minute: a new message ends a reminder and joins To reply or Keep.",
	}, func(ctx context.Context, in *struct {
		Stream string `path:"stream" enum:"inbox,newsenders,updates,receipts,toreply,keep,remind,archive,trash" doc:"Triage stream. inbox: the Inbox, mail from senders you let in. newsenders: New senders, first mail from a sender you have not decided on. updates: Updates, newsletters and notifications. receipts: Receipts, orders, invoices and confirmations. toreply: To reply, conversations you marked to answer. keep: Keep, conversations you keep at hand. remind: Remind me, conversations out of the Inbox until their remindAt. archive: the Archive folder. trash: the trash, each conversation with its messages there."`
		By     string `query:"by" enum:"conversation,message" default:"conversation" doc:"conversation: one item per conversation. message: one item per message."`
		PageParams
	}) (*listOutput, error) {
		x := m(ctx)
		if in.By == "message" {
			items, err := x.ListMessages(ctx, mail.Stream(in.Stream), in.page())
			return list(ctx, items, err)
		}
		if in.Stream == "updates" {
			updatesKey(ctx, c, x)
		}
		follow(ctx, c, x)
		c.orgShare(ctx, false)
		items, err := x.List(ctx, mail.Stream(in.Stream), in.page())
		return list(ctx, items, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "search", Method: http.MethodGet, Path: prefix + "/search",
		Summary: "Search all mail", Tags: []string{"Mail"},
		Description: "Finds mail by words in the subject, the text, attachment names and senders, in every stream, pile, " +
			"the Archive, the trash, Sent and the folders; Junk only with in=spam. q may carry the filters as typed operators: " +
			"from:ruben, has:attachment, in:archive (quote a value with spaces: from:\"ruben de wit\"); other words, an unknown " +
			"operator included, are searched as words. The last word also matches the start of a word (pak finds Pakhuis), so " +
			"results follow as it is typed; a space after it or quotes around it search it whole. A filter parameter overrides " +
			"its operator in q. Give q or a filter.\n\n" +
			"By conversation (the default): one item per conversation, its newest matching message, with count, participants " +
			"and unread as list-stream gives them. Every item says where it is (in, folder), its piles and the names of its " +
			"attachments that hold a searched word (matches). by=message lists every matching message on its own.",
	}, func(ctx context.Context, in *struct {
		Q             string `query:"q" maxLength:"1000" doc:"Words to find, and the typed operators from:, has:attachment and in:"`
		From          string `query:"from" maxLength:"255" doc:"Only mail from this sender: a name or an address, or part of one"`
		HasAttachment bool   `query:"hasAttachment" doc:"true: only mail with an attachment"`
		In            string `query:"in" maxLength:"255" doc:"Only mail in this place: a stream (inbox, newsenders, updates, receipts, remind), a pile (toreply, keep), archive, trash, spam, sent, or a folder's name or id"`
		By            string `query:"by" enum:"conversation,message" default:"conversation" doc:"conversation: one item per conversation. message: one item per message."`
		PageParams
	}) (*listOutput, error) {
		q := mail.ParseQuery(in.Q)
		q.From, q.In = cmp.Or(in.From, q.From), cmp.Or(in.In, q.In)
		q.HasAttachment = q.HasAttachment || in.HasAttachment
		if in.By == "message" {
			items, err := m(ctx).SearchMessages(ctx, q, in.page())
			return list(ctx, items, err)
		}
		items, err := m(ctx).Search(ctx, q, in.page())
		return list(ctx, items, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-message", Method: http.MethodGet, Path: prefix + "/messages/{id}",
		Summary: "Read a message: headers, text body and attachment metadata", Tags: []string{"Mail"},
	}, func(ctx context.Context, in *MessageID) (*struct{ Body mail.Message }, error) {
		msg, err := m(ctx).Read(ctx, in.ID)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &struct{ Body mail.Message }{msg}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-thread", Method: http.MethodGet, Path: prefix + "/threads/{id}",
		Summary: "Read a conversation: every message, oldest first", Tags: []string{"Mail"},
		Description: "Includes the user's own sent replies; drafts and messages in the trash are left out (with trash=true, only those). " +
			"To and Cc say who a reply to everyone goes to.",
	}, func(ctx context.Context, in *struct {
		ID    string `path:"id" maxLength:"255" doc:"Thread id, the threadId of any of its messages"`
		Trash bool   `query:"trash" doc:"true: the conversation's messages in the trash instead, as the trash lists them"`
	}) (*threadOutput, error) {
		items, err := m(ctx).Thread(ctx, in.ID, in.Trash)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &threadOutput{}
		out.Body.Items = items
		out.Body.To, out.Body.Cc = []jmap.Address{}, []jmap.Address{}
		if len(items) > 0 {
			if out.Body.To, out.Body.Cc, err = m(ctx).Everyone(ctx, items[len(items)-1].ID); err != nil {
				return nil, apiErr(ctx, err)
			}
		}
		return out, nil
	})

	for _, on := range []bool{true, false} {
		method, summary := http.MethodPut, "Mark the conversation of a message as seen"
		if !on {
			method, summary = http.MethodDelete, "Mark a message as unseen"
		}
		huma.Register(api, huma.Operation{
			OperationID: strings.ToLower(method) + "-seen", Method: method,
			Path: prefix + "/messages/{id}/seen", DefaultStatus: http.StatusNoContent,
			Summary: summary, Tags: []string{"Mail"},
		}, func(ctx context.Context, in *MessageID) (*struct{}, error) {
			return nil, apiErr(ctx, m(ctx).Seen(ctx, in.ID, on))
		})
	}

	huma.Register(api, huma.Operation{
		OperationID: "send-message", Method: http.MethodPost, Path: prefix + "/messages", DefaultStatus: http.StatusCreated,
		Summary: "Send a new message", Tags: []string{"Mail"},
		Description: "Bcc goes in the envelope only: no copy, the sent one included, carries a Bcc header. attachments sends files by blobId " +
			"(upload-attachment, or an attachment read-message lists). With draft, the saved draft leaves Drafts once the message is sent.",
	}, func(ctx context.Context, in *struct{ Body mail.Draft }) (*idOutput, error) {
		x := m(ctx)
		d, err := signed(ctx, c, x, in.Body, false)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		id, err := x.Send(ctx, d)
		return sent(ctx, id, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "reply", Method: http.MethodPost, Path: prefix + "/messages/{id}/reply", DefaultStatus: http.StatusCreated,
		Summary: "Reply to a message", Description: "To defaults to the original's Reply-To or From, Subject to Re: and the original subject. " +
			"With all, the reply goes to everyone in the conversation: the original's sender and recipients, its Cc in Cc, without you.",
		Tags: []string{"Mail"},
	}, func(ctx context.Context, in *struct {
		MessageID
		Body mail.Draft
	}) (*idOutput, error) {
		x := m(ctx)
		d, err := signed(ctx, c, x, in.Body, true)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		id, err := x.Reply(ctx, in.ID, d)
		return sent(ctx, id, err)
	})

	// The piles take a selection, as archive does: results per id and an undo list.
	pileOut := func(ctx context.Context, p mail.Stream, on bool, at time.Time, ids []string, x Mailer) (*manageOutput, error) {
		res, before, err := x.Pile(ctx, p, on, at, ids)
		return manageOut(ctx, res, before, err)
	}
	const pileCommon = " Each conversation succeeds or fails on its own; results say which. " +
		"undo lists every message that changed as it was: send it to undo to put them back."
	for _, mark := range []struct {
		path, name string
		pile       mail.Stream
	}{
		{"to-reply", "To reply", mail.ToReply},
		{"keep", "Keep", mail.Keep},
	} {
		for _, on := range []bool{true, false} {
			method, verb := http.MethodPut, "Add conversations to "
			if !on {
				method, verb = http.MethodDelete, "Take conversations out of "
			}
			huma.Register(api, huma.Operation{
				OperationID: strings.ToLower(method) + "-" + mark.path, Method: method,
				Path:    prefix + "/conversations/" + mark.path,
				Summary: verb + mark.name, Tags: []string{"Triage"},
				Description: "Acts on every message of the conversation of each id; your own replies stay in Sent. Each conversation stays in its stream. " +
					"A new message in a conversation on " + mark.name + " joins it." + pileCommon,
			}, func(ctx context.Context, in *struct{ Body Selection }) (*manageOutput, error) {
				target(ctx, in.Body.IDs...)
				return pileOut(ctx, mark.pile, on, time.Time{}, in.Body.IDs, m(ctx))
			})
		}
	}

	huma.Register(api, huma.Operation{
		OperationID: "put-remind", Method: http.MethodPut, Path: prefix + "/conversations/remind",
		Summary: "Remind me: take conversations out of their stream until a time", Tags: []string{"Triage"},
		Description: "Each conversation leaves the Inbox (or New senders, Updates, Receipts) for Remind me; To reply and Keep stay. " +
			"At the time it comes back to the top of the Inbox, unread: its newest message with a new id, the others in place. " +
			"A new message in the conversation ends the reminder early. A second call changes the time. " +
			"The first reminder of an account comes from the web app (session cookie): fluyo serve then creates a Stalwart API key " +
			"for it, limited to reading and moving mail, so the scheduler can return the message while you are away; that is its own " +
			"audit entry, create-scheduler-key. A first visit to Updates in the web app creates the same key, to split new newsletters. Before that key exists a token request answers 409; a web session from before " +
			"Remind me answers 403 and signs in again." + pileCommon,
	}, func(ctx context.Context, in *struct {
		Body struct {
			Selection
			At time.Time `json:"at" doc:"When the conversations come back (RFC 3339), in the future"`
		}
	}) (*manageOutput, error) {
		target(ctx, in.Body.IDs...) // refused reminders name their conversations too
		if !in.Body.At.After(time.Now()) {
			return nil, huma.Error400BadRequest("at must be in the future")
		}
		x := m(ctx)
		if err := schedulerKey(ctx, c, x); err != nil {
			return nil, err // already an API error
		}
		return pileOut(ctx, mail.Remind, true, in.Body.At, in.Body.IDs, x)
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-remind", Method: http.MethodDelete, Path: prefix + "/conversations/remind",
		Summary: "Cancel reminders: the conversations go back to the Inbox now", Tags: []string{"Triage"},
		Description: "Their messages keep their ids and their place by date. A conversation that is not in Remind me fails its id." + pileCommon,
	}, func(ctx context.Context, in *struct{ Body Selection }) (*manageOutput, error) {
		target(ctx, in.Body.IDs...)
		return pileOut(ctx, mail.Remind, false, time.Time{}, in.Body.IDs, m(ctx))
	})

	huma.Register(api, huma.Operation{
		OperationID: "decide-sender", Method: http.MethodPost, Path: prefix + "/senders/decide", DefaultStatus: http.StatusNoContent,
		Summary: "Decide on a sender waiting in New senders", Tags: []string{"Triage"},
		Description: "Files the sender's next mail on delivery and moves the mail waiting in New senders: " +
			"in to the Inbox, updates to Updates, receipts to Receipts, block to the trash.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Sender   string `json:"sender" maxLength:"320" pattern:"^(@[A-Za-z0-9.-]+|[^@ ]+@[^@ ]+)$" patternDescription:"a mail address or @domain" doc:"Sender address, or @ and a domain (@example.com) for anyone at that domain. A decision on an address wins over one on its domain."`
			Decision string `json:"decision" enum:"in,updates,receipts,block" doc:"in: the sender's mail goes to the Inbox. updates: to Updates. receipts: to Receipts. block: to the trash, now and from then on."`
		}
	}) (*struct{}, error) {
		target(ctx, in.Body.Sender, in.Body.Decision)
		return nil, apiErr(ctx, m(ctx).Decide(ctx, in.Body.Sender, mail.Decision(in.Body.Decision)))
	})

	huma.Register(api, huma.Operation{
		OperationID: "move-sender", Method: http.MethodPost, Path: prefix + "/senders/stream", DefaultStatus: http.StatusNoContent,
		Summary: "Change the stream a sender's mail goes to", Tags: []string{"Triage"},
		Description: "Applies to new mail and to the sender's mail already in a stream or New senders.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Sender string `json:"sender" maxLength:"320" pattern:"^(@[A-Za-z0-9.-]+|[^@ ]+@[^@ ]+)$" patternDescription:"a mail address or @domain" doc:"Sender address, or @ and a domain (@example.com) for anyone at that domain. A decision on an address wins over one on its domain."`
			Stream string `json:"stream" enum:"inbox,updates,receipts" doc:"Where the sender's mail goes from now on. inbox: the Inbox. updates: Updates, for newsletters and notifications. receipts: Receipts, for orders, invoices and confirmations."`
		}
	}) (*struct{}, error) {
		target(ctx, in.Body.Sender)
		return nil, apiErr(ctx, m(ctx).MoveToStream(ctx, in.Body.Sender, mail.Stream(in.Body.Stream)))
	})

	huma.Register(api, huma.Operation{
		OperationID: "undecide-sender", Method: http.MethodPost, Path: prefix + "/senders/undecide", DefaultStatus: http.StatusNoContent,
		Summary: "Undo the decision on a sender", Tags: []string{"Triage"},
		Description: "The sender's next mail waits in New senders again, and so does their mail in the Inbox, Updates and Receipts. " +
			"From the trash only the mail a block decision moved there comes back; messages the user deleted stay deleted.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Sender string `json:"sender" maxLength:"320" pattern:"^(@[A-Za-z0-9.-]+|[^@ ]+@[^@ ]+)$" patternDescription:"a mail address or @domain" doc:"Sender address, or @ and a domain (@example.com) for anyone at that domain. A decision on an address wins over one on its domain."`
		}
	}) (*struct{}, error) {
		target(ctx, in.Body.Sender)
		return nil, apiErr(ctx, m(ctx).Undecide(ctx, in.Body.Sender))
	})

	type ClearStream struct {
		Stream string `path:"stream" enum:"updates,receipts" doc:"updates: Updates. receipts: Receipts."`
	}
	huma.Register(api, huma.Operation{
		OperationID: "clear-stream", Method: http.MethodPost, Path: prefix + "/streams/{stream}/clear",
		Summary: "Clear Updates or Receipts", Tags: []string{"Triage"},
		Description: "Moves every message of the stream to the Archive folder, where search still finds it. " +
			"The ids in the response undo it with restore-stream.",
	}, func(ctx context.Context, in *ClearStream) (*idsOutput, error) {
		ids, err := m(ctx).Clear(ctx, mail.Stream(in.Stream))
		target(ctx, ids...)
		return idsOut(ctx, ids, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "restore-stream", Method: http.MethodPost, Path: prefix + "/streams/{stream}/restore",
		Summary: "Undo clearing Updates or Receipts", Tags: []string{"Triage"},
		Description: "Moves the given messages from the Archive folder back into the stream. " +
			"An id that is not in the Archive folder is not moved and comes back in the response.",
	}, func(ctx context.Context, in *struct {
		ClearStream
		Body struct {
			IDs []string `json:"ids" minItems:"1" maxItems:"10000" doc:"Message ids, as clear-stream returned them"`
		}
	}) (*idsOutput, error) {
		target(ctx, in.Body.IDs...)
		skipped, err := m(ctx).Restore(ctx, mail.Stream(in.Stream), in.Body.IDs)
		return idsOut(ctx, skipped, err)
	})
	registerManage(api, c, m)
	registerUpdates(api, c, m)
	registerArticles(api, m)
	registerCompose(api, c, m)
	registerFiles(api, m)
}

type requestIDKey struct{}

// HeaderRequestID is the response header that carries the request id.
const HeaderRequestID = "Fluyo-Request-Id"

// WithRequestID tags ctx with a request id. The API uses it for the request instead of a new one,
// so an in-process caller (MCP) and the response, error body, server log and audit entry share it.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

func requestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// newRequestID returns a fresh request id.
func newRequestID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// withRequestID gives every request an id and sends it back in the Fluyo-Request-Id header.
func withRequestID(ctx huma.Context, next func(huma.Context)) {
	id := requestID(ctx.Context())
	if id == "" {
		id = newRequestID()
		ctx = huma.WithValue(ctx, requestIDKey{}, id)
	}
	ctx.SetHeader(HeaderRequestID, id)
	next(ctx)
}

// Error is the API's error body: huma's problem details plus the request id.
type Error struct {
	huma.ErrorModel
	RequestID string `json:"request_id,omitempty" doc:"Id of the request, as in the Fluyo-Request-Id header; name it when reporting a problem, it finds the request in the server log and the audit log"`
}

func init() {
	base := huma.NewError
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		e := base(status, msg, errs...).(*huma.ErrorModel)
		return &Error{ErrorModel: *e}
	}
}

// apiErr maps errors to short typed API errors; a mail server's own message never reaches the caller.
func apiErr(ctx context.Context, err error) error {
	var busy *jmap.RateLimited
	var se huma.StatusError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se):
		return err // already an API error
	case errors.Is(err, jmap.ErrUnauthorized):
		return huma.Error401Unauthorized("access token rejected")
	case errors.Is(err, mail.ErrNotFound):
		return huma.Error404NotFound("message not found")
	case errors.Is(err, mail.ErrInvalid), errors.Is(err, calendar.ErrInvalid):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, calendar.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, calendar.ErrForbidden):
		return huma.Error403Forbidden("not allowed: the calendar or address book is shared with you read-only")
	case errors.Is(err, calendar.ErrNoGroup):
		return huma.Error409Conflict("The organisation's groups are missing on the mail server. Run fluyo upgrade to make them again.")
	case errors.Is(err, calendar.ErrNotEditor):
		return huma.Error409Conflict("You are not in the group that edits the shared calendars. It follows the admins at the next fluyo upgrade.")
	case errors.Is(err, calendar.ErrShareLimit):
		return huma.Error409Conflict("The calendar is already shared with as many people as the mail server allows.")
	case errors.Is(err, calendar.ErrScope):
		// The token predates calendars and contacts; a new sign-in asks for them.
		return huma.Error401Unauthorized("sign in again to use calendars and contacts")
	case errors.Is(err, jmap.ErrTooLarge):
		return huma.NewError(http.StatusRequestEntityTooLarge, "The file is larger than the mail server takes.")
	case errors.As(err, &busy):
		// The mail server's own limit: the client waits as long as it asked, at least a second.
		after := strconv.Itoa(max(1, int(busy.After.Seconds())))
		return huma.ErrorWithHeaders(huma.Error429TooManyRequests("The mail server is busy. Try again in a moment."), http.Header{"Retry-After": {after}})
	default:
		slog.Error("mail request failed", "err", err, "request_id", requestID(ctx))
		return huma.Error502BadGateway("mail server error")
	}
}
