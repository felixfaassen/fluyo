package mail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Kind is the type of a file as Files groups it.
type Kind string

// The kinds of file.
const (
	Image    Kind = "image"
	PDF      Kind = "pdf"
	Sheet    Kind = "sheet"
	Document Kind = "doc"
	Other    Kind = "other"
)

// Kinds lists every kind, in the order Files shows them.
var Kinds = []Kind{PDF, Image, Sheet, Document, Other}

// File is one attachment of a message, as Files lists it.
type File struct {
	BlobID     string         `json:"blobId" doc:"Id of the file's content; download-file takes it"`
	Name       string         `json:"name" doc:"File name"`
	Type       string         `json:"type" doc:"Media type, e.g. application/pdf"`
	Kind       Kind           `json:"kind" enum:"image,pdf,sheet,doc,other" doc:"image, pdf, sheet (spreadsheets), doc (Office, OpenDocument and text documents) or other"`
	Size       int64          `json:"size" doc:"Size in bytes"`
	MessageID  string         `json:"messageId" doc:"Id of the message the file came with"`
	ThreadID   string         `json:"threadId" doc:"Id of that message's conversation"`
	From       []jmap.Address `json:"from" doc:"Sender of the message"`
	Subject    string         `json:"subject" doc:"Subject of the message"`
	ReceivedAt time.Time      `json:"receivedAt" doc:"When the message arrived"`
	Inside     bool           `json:"inside,omitempty" doc:"Search: true when the words were found inside the message's files, not in this file's name or sender; every file of that message is listed"`
}

// FileQuery selects files: words to find and a kind; both may be empty.
type FileQuery struct {
	Text string // words in a file's name, its sender, or inside the message's files; a trailing space marks the last word as finished
	Kind Kind
}

// Files is a page of files, newest first. Next continues the list; empty, the list is done.
type Files struct {
	Files []File `json:"files" doc:"Newest first; fewer than limit, even none, while next is set"`
	Next  string `json:"next,omitempty" doc:"Cursor of the next page; absent at the end of the list"`
}

// fileScan bounds the messages one call reads when it filters (a kind or words).
// shortcut: Stalwart can filter neither by attachment name nor by media type, so Fluyo reads the messages with an
// attachment itself, fileScan per call, and a rare name or kind takes several calls (the cursor); drop the scan
// once Stalwart filters attachments.
// 200 keeps each call small for the mail server: Stalwart runs close to its memory limit on large mailboxes (#74).
const fileScan = 200

// Files returns a page of the files people sent, newest first: every attachment of the mail in
// every place but the trash, Junk and Drafts, inline images of a layout or signature left out.
// cursor is empty for the first page, else a Next. A page holds at most limit files; it holds
// fewer when it read fileScan messages first, and Next then says where to go on.
func (m *Mail) Files(ctx context.Context, q FileQuery, cursor string, limit int) (Files, error) {
	pos := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return Files{}, fmt.Errorf("%w: cursor %q is not one Files returned", ErrInvalid, cursor)
		}
		pos = n
	}
	if limit < 1 {
		return Files{}, fmt.Errorf("%w: limit must be at least 1", ErrInvalid)
	}
	if q.Kind != "" && !slices.Contains(Kinds, q.Kind) {
		return Files{}, fmt.Errorf("%w: unknown kind %q", ErrInvalid, q.Kind)
	}
	if err := m.ensure(ctx); err != nil {
		return Files{}, err
	}
	text := strings.TrimSpace(q.Text)
	window := limit // without a filter every message gives a file or more
	if text != "" || q.Kind != "" {
		window = fileScan
	}
	base := []any{m.notFiled(), map[string]any{"hasAttachment": true}}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": map[string]any{"operator": "AND", "conditions": base},
			"position": pos, "limit": window, "sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
		}, "0"},
		jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "properties": []string{"id", "threadId", "receivedAt", "from", "subject", "attachments"},
			"bodyProperties": []string{"blobId", "name", "type", "size", "disposition", "cid"},
			"#ids":           map[string]any{"resultOf": "0", "name": "Email/query", "path": "/ids"},
		}, "1"})
	if err != nil {
		return Files{}, err
	}
	var ids struct {
		IDs []string `json:"ids"`
	}
	var got struct {
		List []fileEmail `json:"list"`
	}
	if err := decode(res[0], &ids); err != nil {
		return Files{}, err
	}
	if err := decode(res[1], &got); err != nil {
		return Files{}, err
	}
	byID := map[string]fileEmail{}
	for _, e := range got.List {
		byID[e.ID] = e
	}
	msgs := make([]fileEmail, 0, len(ids.IDs))
	for _, id := range ids.IDs {
		if e, ok := byID[id]; ok {
			msgs = append(msgs, e)
		}
	}

	var from, inside map[string]bool
	if text != "" && len(msgs) > 0 {
		if from, inside, err = m.fileHits(ctx, base, q.Text, msgs); err != nil {
			return Files{}, err
		}
	}
	out := Files{Files: []File{}}
	for i, e := range msgs {
		fs := e.files(q.Kind, words(text), from[e.ID], inside[e.ID])
		if len(out.Files) > 0 && len(out.Files)+len(fs) > limit {
			out.Next = strconv.Itoa(pos + i)
			return out, nil
		}
		out.Files = append(out.Files, fs...)
	}
	if len(ids.IDs) == window {
		out.Next = strconv.Itoa(pos + window)
	}
	return out, nil
}

// notFiled leaves out the trash, Junk and Drafts.
func (m *Mail) notFiled() map[string]any {
	not := []string{}
	for _, id := range []string{m.boxes[roleTrash], m.junkBox(), m.boxes[roleDrafts]} {
		if id != "" {
			not = append(not, id)
		}
	}
	return map[string]any{"inMailboxOtherThan": not}
}

// fileHits returns which of msgs match text by sender, and which only inside their files.
// Stalwart's text filter reads the contents of PDF and Office files, its body filter does not, so
// text that no header or body holds was found inside a file. JMAP filters cannot name ids, so the
// queries cover the dates msgs span, one request for both.
func (m *Mail) fileHits(ctx context.Context, base []any, text string, msgs []fileEmail) (from, inside map[string]bool, err error) {
	newest, oldest := msgs[0].ReceivedAt, msgs[len(msgs)-1].ReceivedAt
	span := slices.Concat(base, []any{
		map[string]any{"after": oldest.Add(-time.Second).UTC().Format(time.RFC3339)}, // after is inclusive, but not in every server
		map[string]any{"before": newest.Add(time.Second).UTC().Format(time.RFC3339)},
	})
	var elsewhere []any
	for _, k := range []string{"subject", "body", "from", "to", "cc", "bcc"} {
		elsewhere = append(elsewhere, fieldFilter(k, text))
	}
	query := func(cond any, id string) jmap.Invocation {
		return jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": map[string]any{"operator": "AND", "conditions": slices.Concat(span, []any{cond})},
			"limit": len(msgs) + 50, // the span can hold messages of the same second just outside the window
		}, id}
	}
	res, err := m.c.Call(ctx,
		query(fieldFilter("from", text), "0"),
		query(map[string]any{"operator": "AND", "conditions": []any{
			fieldFilter("text", text), map[string]any{"operator": "NOT", "conditions": elsewhere},
		}}, "1"))
	if err != nil {
		return nil, nil, err
	}
	sets := [2]map[string]bool{{}, {}}
	for i := range sets {
		var r struct {
			IDs []string `json:"ids"`
		}
		if err := decode(res[i], &r); err != nil {
			return nil, nil, err
		}
		for _, id := range r.IDs {
			sets[i][id] = true
		}
	}
	return sets[0], sets[1], nil
}

// fieldFilter is textFilter on another property: the words as typed, or with the last as a prefix.
func fieldFilter(key, text string) map[string]any {
	f := textFilter(text)
	if _, ok := f["text"]; ok {
		return map[string]any{key: f["text"]}
	}
	conds := f["conditions"].([]any)
	return map[string]any{"operator": "OR", "conditions": []any{
		map[string]any{key: conds[0].(map[string]any)["text"]}, map[string]any{key: conds[1].(map[string]any)["text"]},
	}}
}

type fileEmail struct {
	ID          string         `json:"id"`
	ThreadID    string         `json:"threadId"`
	ReceivedAt  time.Time      `json:"receivedAt"`
	From        []jmap.Address `json:"from"`
	Subject     string         `json:"subject"`
	Attachments []struct {
		BlobID      string `json:"blobId"`
		Name        string `json:"name"`
		Type        string `json:"type"`
		Size        int64  `json:"size"`
		Disposition string `json:"disposition"`
		CID         string `json:"cid"`
	} `json:"attachments"`
}

// files are the message's files of kind k (empty: any). With words, a file is kept when its
// name holds every word, or the message matched by sender (from) or inside its files (inside).
func (e fileEmail) files(k Kind, words []string, from, inside bool) []File {
	var out []File
	for _, a := range e.Attachments {
		if a.Disposition == "inline" && a.CID != "" { // a picture of the HTML layout or a signature
			continue
		}
		f := File{BlobID: a.BlobID, Name: a.Name, Type: a.Type, Kind: KindOf(a.Type, a.Name), Size: a.Size,
			MessageID: e.ID, ThreadID: e.ThreadID, From: list(e.From), Subject: e.Subject, ReceivedAt: e.ReceivedAt}
		if f.Name == "" {
			f.Name = "file"
		}
		if k != "" && f.Kind != k {
			continue
		}
		if len(words) > 0 {
			named := nameHolds(a.Name, words)
			if !named && !from && !inside {
				continue
			}
			f.Inside = inside && !named && !from
		}
		out = append(out, f)
	}
	return out
}

// nameHolds reports whether name holds every word.
func nameHolds(name string, words []string) bool {
	name = strings.ToLower(name)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) })
}

// KindOf groups a file by its media type, or by its name's extension when the type says nothing.
func KindOf(typ, name string) Kind {
	typ = strings.ToLower(strings.TrimSpace(strings.SplitN(typ, ";", 2)[0]))
	if typ == "" || typ == "application/octet-stream" {
		if k, ok := byExt[strings.ToLower(path.Ext(name))]; ok {
			return k
		}
		return Other
	}
	switch {
	case strings.HasPrefix(typ, "image/"):
		return Image
	case typ == "application/pdf":
		return PDF
	case typ == "text/csv", typ == "application/vnd.ms-excel", typ == "application/vnd.oasis.opendocument.spreadsheet",
		strings.HasPrefix(typ, "application/vnd.openxmlformats-officedocument.spreadsheetml"):
		return Sheet
	case strings.HasPrefix(typ, "text/"), typ == "application/msword", typ == "application/rtf", typ == "application/vnd.ms-powerpoint",
		typ == "application/vnd.oasis.opendocument.text", typ == "application/vnd.oasis.opendocument.presentation",
		strings.HasPrefix(typ, "application/vnd.openxmlformats-officedocument.wordprocessingml"),
		strings.HasPrefix(typ, "application/vnd.openxmlformats-officedocument.presentationml"):
		return Document
	}
	return Other
}

var byExt = map[string]Kind{
	".png": Image, ".jpg": Image, ".jpeg": Image, ".gif": Image, ".webp": Image, ".heic": Image, ".svg": Image,
	".pdf":  PDF,
	".xlsx": Sheet, ".xls": Sheet, ".ods": Sheet, ".csv": Sheet,
	".docx": Document, ".doc": Document, ".odt": Document, ".rtf": Document, ".txt": Document, ".md": Document,
	".pptx": Document, ".ppt": Document, ".odp": Document,
}

// Download streams a file the user can read, by its blobId; the caller closes it. name and typ
// are the file's, as Files lists them.
func (m *Mail) Download(ctx context.Context, blobID, name, typ string) (io.ReadCloser, error) {
	if blobID == "" || strings.ContainsFunc(blobID, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' }) {
		return nil, fmt.Errorf("%w: blobId %q", ErrInvalid, blobID)
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	r, err := m.c.Download(ctx, blobID, name, typ)
	if errors.Is(err, jmap.ErrNotFound) {
		return nil, ErrNotFound
	}
	return r, err
}
