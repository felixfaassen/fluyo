package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/drive"
)

const drivePrefix = "/api/v1/drive"

// driveErr maps the drive's errors to API errors; nil drive means the drive is off.
func driveErr(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, drive.ErrUnauthorized):
		return huma.Error401Unauthorized("access token rejected")
	case errors.Is(err, drive.ErrForbidden):
		return huma.Error403Forbidden("no access to this folder")
	case errors.Is(err, drive.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, drive.ErrNotEmpty):
		return huma.Error409Conflict("the folder is not empty; move or remove what is in it first")
	case errors.Is(err, drive.ErrInvalid), errors.Is(err, drive.ErrNotGroup):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return apiErr(ctx, err)
}

var errDriveOff = huma.Error501NotImplemented("the drive is off on this instance: fluyo serve runs without --drive-dir")

// person is the drive as the caller sees it.
func (c Config) person(ctx context.Context) (*drive.Person, error) {
	if c.Drive == nil {
		return nil, errDriveOff
	}
	p, err := c.Drive.As(ctx, "Bearer "+ctx.Value(tokenKey{}).(string))
	return p, driveErr(ctx, err)
}

// DrivePath is the path query parameter of the drive's operations.
type DrivePath struct {
	Path string `query:"path" maxLength:"4096" default:"/" doc:"A path in the drive, from its root: /Clients/Acme/offer.docx. / is the root, which lists the top-level folders you may open and People"`
}

type driveEntries struct {
	Body struct {
		Items []drive.Item `json:"items" doc:"By name"`
	}
}

func registerDrive(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }

	huma.Register(api, huma.Operation{
		OperationID: "list-drive", Method: http.MethodGet, Path: drivePrefix + "/list",
		Summary: "List a folder of the drive", Tags: []string{"Drive"},
		Description: "The files and folders in one folder of the drive. The root lists the top-level folders you may open, " +
			"through a group the admin linked to them, and People, which holds your own folder (and the folders of people who " +
			"left that the admin handed over to you). Access to a top-level folder holds for everything inside it.",
	}, func(ctx context.Context, in *DrivePath) (*driveEntries, error) {
		target(ctx, in.Path)
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		items, err := p.List(in.Path)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &driveEntries{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "search-drive", Method: http.MethodGet, Path: drivePrefix + "/search",
		Summary: "Find files and folders in the drive by name", Tags: []string{"Drive"},
		Description: "Paths whose name holds q, case ignored, in the folders you may open, in path order.",
	}, func(ctx context.Context, in *struct {
		Q     string `query:"q" minLength:"1" maxLength:"255" doc:"Part of a name"`
		Limit int    `query:"limit" minimum:"1" maximum:"500" default:"50" doc:"Number of paths to return"`
	}) (*struct {
		Body struct {
			Items []string `json:"items" doc:"Paths from the drive's root"`
		}
	}, error) {
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		items, err := p.Search(in.Q, in.Limit)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []string `json:"items" doc:"Paths from the drive's root"`
			}
		}{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-drive-versions", Method: http.MethodGet, Path: drivePrefix + "/versions",
		Summary: "List the versions of a file in the drive", Tags: []string{"Drive"},
		Description: "Every save keeps the content it wrote, oldest first; read one with read-drive-version. " +
			"A folder that is renamed or moved takes its files' versions along.",
	}, func(ctx context.Context, in *DrivePath) (*struct {
		Body struct {
			Items []drive.FileVersion `json:"items" doc:"Oldest first"`
		}
	}, error) {
		target(ctx, in.Path)
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		items, err := p.Versions(in.Path)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []drive.FileVersion `json:"items" doc:"Oldest first"`
			}
		}{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "read-drive-version", Method: http.MethodGet, Path: drivePrefix + "/versions/{id}",
		Summary: "Download one version of a file in the drive", Tags: []string{"Drive"},
		Responses: map[string]*huma.Response{"200": {Description: "The content", Content: map[string]*huma.MediaType{
			"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
		}}},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" pattern:"^[0-9]{1,20}$" doc:"The version's id from list-drive-versions"`
		DrivePath
	}) (*huma.StreamResponse, error) {
		target(ctx, in.Path)
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		f, err := p.OpenVersion(in.Path, in.ID)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer func() { _ = f.Close() }()
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetStatus(http.StatusOK)
			if _, err := io.Copy(hc.BodyWriter(), f); err != nil {
				slog.Warn("download cut short", "err", err, "request_id", requestID(ctx))
			}
		}}, nil
	})

	// The admin's operations: the folder table, locks and the folders of people who left.
	admin := func(ctx context.Context) error {
		if !c.isAdmin(me(ctx)) {
			return errNotAdmin()
		}
		if c.Drive == nil {
			return errDriveOff
		}
		return nil
	}
	type FolderName struct {
		Name string `path:"name" maxLength:"255" doc:"The top-level folder's name"`
	}
	type folders struct {
		Body struct {
			Items []drive.TopFolder `json:"items" doc:"By name"`
		}
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-drive-folders", Method: http.MethodGet, Path: adminPrefix + "/drive/folders",
		Summary: "The drive's top-level folders and their groups (admins only)", Tags: []string{"Admin"},
	}, func(ctx context.Context, _ *struct{}) (*folders, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		fs, err := c.Drive.Folders()
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &folders{}
		out.Body.Items = fs
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "put-drive-folder", Method: http.MethodPut, Path: adminPrefix + "/drive/folders/{name}",
		Summary: "Create a top-level folder of the drive, or change its groups (admins only)", Tags: []string{"Admin"},
		Description: "Links the Stalwart groups whose members may open the folder, replacing the groups it had. These are the " +
			"groups mail uses: create a group and its members in Stalwart; Fluyo does not change who is in a group. Each group is " +
			"looked up by its address in the directory and must be one group, or the answer is 422. A person removed from a group " +
			"loses the folder within a minute, on every path. People is reserved for each person's own folder. " +
			"One exception: Stalwart counts a superuser (the Impersonate permission, held by the admin role) as a member of every " +
			"shared account it sees, so when a member shares a calendar or mailbox of the group with one, it can open the folder too.",
	}, func(ctx context.Context, in *struct {
		FolderName
		Body struct {
			Groups []drive.GroupLink `json:"groups" maxItems:"50" doc:"The groups that open the folder; empty leaves it to no one but keeps it"`
		}
	}) (*struct{ Body drive.TopFolder }, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		f := drive.TopFolder{Name: in.Name, Groups: in.Body.Groups}
		tok := ctx.Value(tokenKey{}).(string)
		for i, l := range f.Groups {
			target(ctx, l.Group)
			g, err := c.Drive.CheckGroup(ctx, tok, l.Group)
			if err != nil {
				return nil, driveErr(ctx, err)
			}
			f.Groups[i].Group = g
		}
		if _, err := c.Drive.PutFolder(f); err != nil {
			return nil, driveErr(ctx, err)
		}
		if f.Groups == nil {
			f.Groups = []drive.GroupLink{}
		}
		return &struct{ Body drive.TopFolder }{f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-drive-folder", Method: http.MethodDelete, Path: adminPrefix + "/drive/folders/{name}",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Remove an empty top-level folder of the drive (admins only)", Tags: []string{"Admin"},
		Description: "Only an empty folder goes; a folder with files or folders in it answers 409.",
	}, func(ctx context.Context, in *FolderName) (*struct{}, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		return nil, driveErr(ctx, c.Drive.DeleteFolder(in.Name))
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-drive-locks", Method: http.MethodGet, Path: adminPrefix + "/drive/locks",
		Summary: "The drive's locks (admins only)", Tags: []string{"Admin"},
		Description: "The locks programs hold on files and folders, such as Word's on an open document. A lock lasts at most an hour " +
			"unless its program refreshes it. A write without the lock onto a locked file is kept beside it as a conflict copy.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []drive.FileLock `json:"items" doc:"By path"`
		}
	}, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		ls, err := c.Drive.Locks().List()
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []drive.FileLock `json:"items" doc:"By path"`
			}
		}{}
		out.Body.Items = ls
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "break-drive-lock", Method: http.MethodDelete, Path: adminPrefix + "/drive/locks",
		Summary: "Break the locks on a file or folder of the drive (admins only)", Tags: []string{"Admin"},
		Description: "Removes every lock on exactly this path, whoever holds it, for a lock its holder cannot release (a person who " +
			"left, a crashed program). The program that held it may still save: a save without the lock then writes the file, or a " +
			"conflict copy when someone else locked it since. No lock on the path answers 404.",
	}, func(ctx context.Context, in *struct {
		Path string `query:"path" minLength:"1" maxLength:"4096" doc:"The locked path, as list-drive-locks gives it"`
	}) (*struct {
		Body struct {
			Broken int `json:"broken" doc:"Number of locks removed"`
		}
	}, error) {
		target(ctx, in.Path)
		if err := admin(ctx); err != nil {
			return nil, err
		}
		n, err := c.Drive.Locks().Break(in.Path)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		if n == 0 {
			return nil, huma.Error404NotFound("no lock on " + in.Path)
		}
		out := &struct {
			Body struct {
				Broken int `json:"broken" doc:"Number of locks removed"`
			}
		}{}
		out.Body.Broken = n
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "hand-over-drive-folder", Method: http.MethodPost, Path: adminPrefix + "/drive/people/{name}/hand-over",
		Summary: "Take over the own folder of a person who left (admins only)", Tags: []string{"Admin"},
		Description: "The folder People/<name> passes to you, renamed to `<name> (left <date>)`: from then on only you open it, " +
			"under People in your own drive, and the person no longer does. Its files and versions stay as they are and its locks end; move " +
			"what the organisation keeps into a top-level folder. An account by that name later gets a new folder of its own. " +
			"A name without a folder, or a folder already handed over, answers 404.",
	}, func(ctx context.Context, in *struct {
		Name string `path:"name" maxLength:"255" doc:"The person's full user name (local part and domain), which names their folder"`
	}) (*struct {
		Body struct {
			Folder string `json:"folder" doc:"The folder's path now, under People"`
		}
	}, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		folder, err := c.Drive.HandOver(in.Name, me(ctx))
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Folder string `json:"folder" doc:"The folder's path now, under People"`
			}
		}{}
		out.Body.Folder = folder
		return out, nil
	})
}
