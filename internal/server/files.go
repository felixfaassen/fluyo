package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/mail"
)

// filesOutput is a page of Files.
type filesOutput struct{ Body mail.Files }

// registerFiles adds Files: every attachment, and a download of one.
func registerFiles(api huma.API, m func(context.Context) Mailer) {
	huma.Register(api, huma.Operation{
		OperationID: "list-files", Method: http.MethodGet, Path: prefix + "/files",
		Summary: "List the files people sent", Tags: []string{"Files"},
		Description: "Every attachment of your mail, newest first, each with its message, conversation, sender and date: every place " +
			"but the trash, Junk and Drafts. Pictures of an HTML layout or a signature (inline, with a Content-ID) are left out.\n\n" +
			"q finds files by a part of their name, by their sender, and by words inside the files of a message (PDF and Office " +
			"files); such a hit lists every file of that message, marked inside. The last word also matches the start of a word, " +
			"as in search. kind keeps one kind of file.\n\n" +
			"A page reads at most 500 messages with an attachment when it filters (q or kind), so it can hold fewer files than " +
			"limit, even none, and still have a next: call again with cursor set to next until next is absent.",
	}, func(ctx context.Context, in *struct {
		Q      string `query:"q" maxLength:"1000" doc:"Words in a file's name, its sender, or inside the files of its message"`
		Kind   string `query:"kind" enum:"image,pdf,sheet,doc,other" doc:"image, pdf, sheet (spreadsheets), doc (Office, OpenDocument and text documents) or other"`
		Cursor string `query:"cursor" maxLength:"20" doc:"Where the page starts: the next of the page before; empty for the first page"`
		Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"50" doc:"Most files to return"`
	}) (*filesOutput, error) {
		if in.Kind != "" { // the words stay out of the log, as in search
			target(ctx, in.Kind)
		}
		page, err := m(ctx).Files(ctx, mail.FileQuery{Text: in.Q, Kind: mail.Kind(in.Kind)}, in.Cursor, in.Limit)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &filesOutput{page}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "download-file", Method: http.MethodGet, Path: prefix + "/files/{blobId}",
		Summary: "Download a file", Tags: []string{"Files"},
		Description: "The content of an attachment of your mail, by the blobId list-files or read-message gives, sent as a download " +
			"with its name. Pass the file's name and type as list-files gives them.",
		Responses: map[string]*huma.Response{"200": {Description: "The file", Content: map[string]*huma.MediaType{
			"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
		}}},
	}, func(ctx context.Context, in *struct {
		BlobID string `path:"blobId" maxLength:"255" doc:"The file's blobId"`
		Name   string `query:"name" maxLength:"255" doc:"The file's name, for the download; file when empty"`
		Type   string `query:"type" maxLength:"255" doc:"The file's media type; application/octet-stream when empty"`
	}) (*huma.StreamResponse, error) {
		target(ctx, in.BlobID)
		name, typ := in.Name, in.Type
		if name == "" {
			name = "file"
		}
		if _, _, err := mime.ParseMediaType(typ); err != nil {
			typ = "application/octet-stream"
		}
		body, err := m(ctx).Download(ctx, in.BlobID, name, typ)
		if errors.Is(err, mail.ErrNotFound) {
			return nil, huma.Error404NotFound("file not found")
		}
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer func() { _ = body.Close() }()
			hc.SetHeader("Content-Type", typ)
			// FormatMediaType quotes or encodes the name (RFC 2231), so no name can break the header.
			disp := mime.FormatMediaType("attachment", map[string]string{"filename": name})
			if disp == "" { // a name no encoding takes
				disp = "attachment"
			}
			hc.SetHeader("Content-Disposition", disp)
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetStatus(http.StatusOK)
			if _, err := io.Copy(hc.BodyWriter(), body); err != nil {
				slog.Warn("download cut short", "err", err, "request_id", requestID(ctx))
			}
		}}, nil
	})
}
