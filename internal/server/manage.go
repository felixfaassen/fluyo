package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/mail"
)

type manageOutput struct {
	Body struct {
		Results []mail.Outcome `json:"results" doc:"One per id, in order"`
		Undo    []mail.Before  `json:"undo" doc:"Every message that changed as it was before; send it to undo to put them back"`
	}
}

type foldersOutput struct {
	Body struct {
		Items []mail.Folder `json:"items" doc:"By name"`
	}
}

type emptyOutput struct {
	Body struct {
		Deleted int `json:"deleted" doc:"Number of messages deleted for good"`
	}
}

type undoOutput struct {
	Body struct {
		Undo []mail.Before `json:"undo" doc:"Every message that changed as it was before; send it to undo to put them back"`
	}
}

func manageOut(ctx context.Context, res []mail.Outcome, before []mail.Before, err error) (*manageOutput, error) {
	if err != nil {
		return nil, apiErr(ctx, err)
	}
	out := &manageOutput{}
	out.Body.Results, out.Body.Undo = res, before
	if out.Body.Undo == nil {
		out.Body.Undo = []mail.Before{}
	}
	return out, nil
}

func undoOut(ctx context.Context, before []mail.Before, err error) (*undoOutput, error) {
	if err != nil {
		return nil, apiErr(ctx, err)
	}
	out := &undoOutput{}
	out.Body.Undo = before
	if out.Body.Undo == nil {
		out.Body.Undo = []mail.Before{}
	}
	return out, nil
}

// Selection is the conversations an action takes, by any message of each.
type Selection struct {
	IDs []string `json:"ids" minItems:"1" maxItems:"100" doc:"Message ids, one per conversation: the id list-stream gives"`
}

// actionDoc describes each action on conversations.
var actionDoc = []struct {
	action      mail.Action
	op, summary string
	desc        string
}{
	{mail.Archive, "archive", "Archive conversations", "Every message of each conversation moves to the Archive folder (created if missing), out of every stream and pile; search still finds it."},
	{mail.Delete, "delete", "Delete conversations", "Every message of each conversation moves to the trash, out of every stream and pile."},
	{mail.Spam, "spam", "Mark conversations as spam", "Every message of each conversation moves to the Junk folder (created if missing). The decision on the sender stays as it is."},
	{mail.Unread, "mark-unread", "Mark conversations unread", "Every received message of each conversation becomes unread."},
	{mail.Restore, "restore", "Restore conversations from the Archive, the trash or Junk", "Each id names a message in the Archive, the trash or Junk; the messages of its conversation there go back to the sender's stream " +
		"(Updates or Receipts when the sender has that decision, else the Inbox), and back onto To reply and Keep if they were on them."},
}

func registerManage(api huma.API, c Config, m func(context.Context) Mailer) {
	const common = " Your own replies stay in Sent. Each conversation succeeds or fails on its own; results say which. " +
		"undo lists every message that changed as it was: send it to undo to put them back."
	manage := func(ctx context.Context, a mail.Action, ids []string, folder string) (*manageOutput, error) {
		target(ctx, ids...)
		res, before, err := m(ctx).Manage(ctx, a, ids, folder)
		return manageOut(ctx, res, before, err)
	}
	for _, d := range actionDoc {
		huma.Register(api, huma.Operation{
			OperationID: d.op, Method: http.MethodPost, Path: prefix + "/conversations/" + string(d.action),
			Summary: d.summary, Description: d.desc + common, Tags: []string{"Manage"},
		}, func(ctx context.Context, in *struct{ Body Selection }) (*manageOutput, error) {
			return manage(ctx, d.action, in.Body.IDs, "")
		})
	}
	huma.Register(api, huma.Operation{
		OperationID: "move", Method: http.MethodPost, Path: prefix + "/conversations/move",
		Summary: "Move conversations to a folder", Tags: []string{"Manage"},
		Description: "Every message of each conversation moves to the folder, out of every stream and pile. list-folders gives the folders." + common,
	}, func(ctx context.Context, in *struct {
		Body struct {
			Selection
			Folder string `json:"folder" minLength:"1" maxLength:"255" doc:"Mailbox id from list-folders; not Drafts or Sent"`
		}
	}) (*manageOutput, error) {
		target(ctx, in.Body.Folder)
		return manage(ctx, mail.Move, in.Body.IDs, in.Body.Folder)
	})

	huma.Register(api, huma.Operation{
		OperationID: "undo", Method: http.MethodPost, Path: prefix + "/undo", DefaultStatus: http.StatusNoContent,
		Summary: "Undo an action", Tags: []string{"Manage"},
		Description: "Puts messages back as an action's undo list says they were: in those mailboxes, read or unread, on those piles, with that reminder.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Undo []mail.Before `json:"undo" minItems:"1" maxItems:"10000" doc:"The undo list an action returned"`
		}
	}) (*struct{}, error) {
		for _, b := range in.Body.Undo {
			target(ctx, b.ID)
		}
		return nil, apiErr(ctx, m(ctx).Undo(ctx, in.Body.Undo))
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-message", Method: http.MethodDelete, Path: prefix + "/messages/{id}",
		Summary: "Delete one message", Tags: []string{"Manage"},
		Description: "Moves this message alone to the trash, your own reply too; the rest of the conversation stays. undo puts it back.",
	}, func(ctx context.Context, in *MessageID) (*undoOutput, error) {
		before, err := m(ctx).DeleteMessage(ctx, in.ID)
		return undoOut(ctx, before, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "unread-from", Method: http.MethodPost, Path: prefix + "/messages/{id}/unread-from",
		Summary: "Mark unread from a message", Tags: []string{"Manage"},
		Description: "This message and every later message of its conversation become unread; your own replies stay read. undo puts them back.",
	}, func(ctx context.Context, in *MessageID) (*undoOutput, error) {
		before, err := m(ctx).UnreadFrom(ctx, in.ID)
		return undoOut(ctx, before, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "forward", Method: http.MethodPost, Path: prefix + "/messages/{id}/forward", DefaultStatus: http.StatusCreated,
		Summary: "Forward a message", Tags: []string{"Mail"},
		Description: "Sends the message on to To, Cc and Bcc: your text, then the original quoted under its From, Date, Subject and To, " +
			"with its attachments attached. Subject defaults to Fwd: and the original subject.",
	}, func(ctx context.Context, in *struct {
		MessageID
		Body mail.Draft
	}) (*idOutput, error) {
		x := m(ctx)
		d, err := signed(ctx, c, x, in.Body, true)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		id, err := x.Forward(ctx, in.ID, d)
		return sent(ctx, id, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-folders", Method: http.MethodGet, Path: prefix + "/folders",
		Summary: "List the folders", Tags: []string{"Manage"},
		Description: "The Inbox, the Archive, the trash, Junk and every folder made in any mail client, by name; Fluyo's streams, Drafts and Sent are left out.",
	}, func(ctx context.Context, _ *struct{}) (*foldersOutput, error) {
		items, err := m(ctx).Folders(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &foldersOutput{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-folder", Method: http.MethodGet, Path: prefix + "/folders/{id}",
		Summary: "List a folder by conversation", Tags: []string{"Manage"},
		Description: "Like list-stream by conversation, for any folder from list-folders.",
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" maxLength:"255" doc:"Mailbox id from list-folders"`
		PageParams
	}) (*listOutput, error) {
		items, err := m(ctx).ListFolder(ctx, in.ID, in.page())
		return list(ctx, items, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "empty-trash", Method: http.MethodPost, Path: prefix + "/trash/empty",
		Summary: "Empty the trash", Tags: []string{"Manage"},
		Description: "Deletes every message in the trash for good; there is no undo. A message that is in another folder too only leaves the trash.",
	}, func(ctx context.Context, _ *struct{}) (*emptyOutput, error) {
		n, err := m(ctx).EmptyTrash(ctx)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		out := &emptyOutput{}
		out.Body.Deleted = n
		return out, nil
	})
}
