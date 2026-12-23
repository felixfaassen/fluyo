package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/documents"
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
	case errors.Is(err, drive.ErrLocked):
		return huma.NewError(http.StatusLocked, "a program has this file open and locked; close it there, or ask the admin to break the lock")
	case errors.Is(err, drive.ErrNotEmpty):
		return huma.Error409Conflict("the folder is not empty; move or remove what is in it first")
	case errors.Is(err, drive.ErrInvalid), errors.Is(err, drive.ErrNotGroup):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return apiErr(ctx, err)
}

// uploadClient is the client the write that finishes an upload is audited as, as the auditor names
// the operation's own entry.
func uploadClient(ctx context.Context, header string) string {
	switch {
	case ctx.Value(cookieKey{}) != nil:
		return "web"
	case slices.Contains(clients, header):
		return header
	}
	return "api"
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

// DriveUpload names an upload in parts; exported because huma reads only exported embeds.
type DriveUpload struct {
	Path string `query:"path" minLength:"1" maxLength:"4096" doc:"Where the file goes: /Clients/Acme/offer.docx"`
	Size int64  `query:"size" minimum:"0" maximum:"1099511627776" doc:"The whole file's size in bytes"`
	ID   string `query:"id" maxLength:"64" pattern:"^[A-Za-z0-9._-]*$" doc:"The client's id for this file, such as its last-modified time: another file by the same name and size then starts afresh instead of carrying on from this one's bytes"`
}

func (u DriveUpload) upload() drive.Upload { return drive.Upload{Path: u.Path, Size: u.Size, ID: u.ID} }

type driveEntries struct {
	Body struct {
		Items  []drive.Item       `json:"items" doc:"By name"`
		Access drive.FolderAccess `json:"access" doc:"What you may do in this folder, and the groups that open it"`
	}
}

type driveVersions struct {
	Body struct {
		Items []drive.FileVersion `json:"items" doc:"Oldest first"`
		Keep  drive.Retention     `json:"keep" doc:"The admin's retention rule, which decides how long these versions stay"`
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
		access, err := p.Access(in.Path)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &driveEntries{}
		out.Body.Items, out.Body.Access = items, access
		return out, nil
	})

	type uploadState struct {
		Body struct {
			Received int64      `json:"received" doc:"Bytes that have arrived; the next part starts here"`
			Done     *drive.Put `json:"done,omitempty" doc:"Set once the last part is in and the file is in place"`
		}
	}

	huma.Register(api, huma.Operation{
		OperationID: "get-drive-upload", Method: http.MethodGet, Path: drivePrefix + "/upload",
		Summary: "How far an upload to the drive is", Tags: []string{"Drive"},
		Description: "The bytes of an upload in parts (put-drive-upload) that have arrived, so a client whose connection dropped " +
			"carries on from there. An upload nobody adds to for a day is dropped. For ten minutes after an upload finished, done " +
			"says where the file landed, for a client whose answer to the last part got lost.",
	}, func(ctx context.Context, in *DriveUpload) (*uploadState, error) {
		target(ctx, in.Path)
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		n, done, err := p.Received(in.upload())
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &uploadState{}
		out.Body.Received, out.Body.Done = n, done
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "put-drive-upload", Method: http.MethodPut, Path: drivePrefix + "/upload",
		Summary: "Upload a file to the drive in parts", Tags: []string{"Drive"},
		MaxBodyBytes: drive.MaxPart + 1,
		Description: "Sends the bytes from offset on, at most 8 MiB per part; a file of any size goes in parts, one after the other " +
			"(an empty file has none: put it with a WebDAV PUT). " +
			"A part that does not start where the upload stands answers 409; ask get-drive-upload where it stands. Once every byte " +
			"is in and the file did not go in place (a server error), send the last part again: it may start earlier. When the last " +
			"byte is in, the file goes in place as a WebDAV PUT does: a file by that name gets a new version, and when someone has " +
			"it open (a lock) the file lands beside it as a conflict copy, which the answer names.",
	}, func(ctx context.Context, in *struct {
		DriveUpload
		Offset  int64  `query:"offset" minimum:"0" doc:"Where this part starts in the file"`
		Client  string `header:"Fluyo-Client" doc:"cli, mcp, web or api, as on every operation; the write that puts the file in place is audited under it too"`
		RawBody []byte `contentType:"application/octet-stream"`
	}) (*uploadState, error) {
		target(ctx, in.Path)
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		n, err := p.Part(in.upload(), in.Offset, bytes.NewReader(in.RawBody))
		if errors.Is(err, drive.ErrOffset) {
			return nil, huma.Error409Conflict(fmt.Sprintf("the upload stands at %d bytes, not %d", n, in.Offset))
		}
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &uploadState{}
		out.Body.Received = n
		if n < in.Size {
			return out, nil
		}
		put, err := p.Finish(drive.WithClient(ctx, uploadClient(ctx, in.Client)), "Bearer "+ctx.Value(tokenKey{}).(string), in.upload())
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out.Body.Done = &put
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
		Description: "Every save keeps the content it wrote, oldest first; read one with read-drive-version and put it back with " +
			"restore-drive-version. A file or folder that is renamed or moved takes its history along, and a deleted file's history " +
			"stays, so a restore brings it back. The admin's retention rule decides how long versions stay; keep gives it, so a person " +
			"who is no admin can read it too.",
	}, func(ctx context.Context, in *DrivePath) (*driveVersions, error) {
		target(ctx, in.Path)
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		items, err := p.Versions(in.Path)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		keep, err := c.Drive.Retention()
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &driveVersions{}
		out.Body.Items, out.Body.Keep = items, keep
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

	huma.Register(api, huma.Operation{
		OperationID: "restore-drive-version", Method: http.MethodPost, Path: drivePrefix + "/versions/{id}/restore",
		Summary: "Restore one version of a file in the drive", Tags: []string{"Drive"},
		Description: "Puts the content of the version back as the file's content. The restore is a new version, the newest: the " +
			"versions in between stay, so nothing is lost and a restore can itself be undone. A deleted file comes back, in its " +
			"folder if that still exists. Needs write access to the folder. A file a program holds a lock on (Word with the " +
			"document open) answers 423.",
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" pattern:"^[0-9]{1,20}$" doc:"The version's id from list-drive-versions"`
		DrivePath
	}) (*struct{ Body drive.FileVersion }, error) {
		target(ctx, in.Path)
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		v, err := p.Restore(in.Path, in.ID)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		return &struct{ Body drive.FileVersion }{v}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "open-drive-document", Method: http.MethodPost, Path: drivePrefix + "/open",
		Summary: "Open a file of the drive in the editor in the browser", Tags: []string{"Drive"},
		Description: "Gives you an access token for the editor in the browser (Collabora Online) on one file, and the editor's " +
			"address for it. The web app posts accessToken and accessTokenTtl as a form to url, in a frame. The token is yours " +
			"and the file's alone and lasts ten hours, or until you sign out; from a bearer token it ends when that token does. On every call the editor makes, Fluyo checks your " +
			"access to the folder again, so a person removed from its group loses the file at once. Every save is a new version " +
			"with an audit entry (client documents); a save larger than the instance allows (fluyo serve --wopi-max-mb, 256 MiB " +
			"by default) is refused. While a desktop program such as Word holds the file's lock, readOnly is " +
			"true and lockedBy names who has it open; you also read only in a folder you may not write to. An agent gets no " +
			"token (403): the editor is for people. Without an editor on this instance the answer is 501; a type it cannot " +
			"open is 422.",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Path string `json:"path" minLength:"1" maxLength:"4096" doc:"The file: /Clients/Acme/offer.docx"`
		}
	}) (*struct{ Body editorAccess }, error) {
		target(ctx, in.Body.Path)
		if e, _ := ctx.Value(entryKey{}).(audit.Entry); e.Agent != "" {
			return nil, huma.Error403Forbidden("an agent gets no token for the editor in the browser; a person opens the document in the web app")
		}
		p, err := c.person(ctx)
		if err != nil {
			return nil, err
		}
		if c.Editor == nil {
			return nil, huma.Error501NotImplemented("the editor in the browser is off on this instance; open the file in the desktop program")
		}
		ext := strings.TrimPrefix(strings.ToLower(path.Ext(in.Body.Path)), ".")
		src, ok, err := c.Editor.URL(ctx, ext)
		if err != nil {
			return nil, apiErr(ctx, err)
		}
		if !ok {
			return nil, huma.Error422UnprocessableEntity("the editor in the browser does not open ." + ext + " files; open the file in the desktop program")
		}
		tok := ctx.Value(tokenKey{}).(string)
		cred := func(context.Context) (string, bool) { return "Bearer " + tok, true }
		// A bearer token works until Stalwart's expiry for it, and so does the editor's token.
		until := ctx.Value(identityKey{}).(Identity).Expires
		if sid, _ := ctx.Value(cookieKey{}).(string); sid != "" && c.Web != nil {
			until = time.Time{}
			// The web session's token, refreshed as it ages; the editor stops saving once the person signs out.
			cred = func(ctx context.Context) (string, bool) {
				t, _, ok := c.Web.sessionToken(ctx, sid)
				return "Bearer " + t, ok
			}
		}
		ed, err := p.Edit(in.Body.Path, cred, until)
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		return &struct{ Body editorAccess }{editorAccess{
			FileID: ed.FileID, URL: editorURL(src, c.wopiURL()+"/wopi/files/"+ed.FileID),
			AccessToken: ed.Token, AccessTokenTTL: ed.Expires.UnixMilli(), Expires: ed.Expires.UTC(),
			ReadOnly: ed.ReadOnly, LockedBy: ed.LockedBy,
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
			Links  *bool             `json:"links,omitempty" doc:"Whether links outside the organisation are allowed from the folder; left out keeps the folder's setting (not allowed for a new folder)"`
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
		if in.Body.Links != nil {
			if err := c.Drive.SetLinks(f.Name, *in.Body.Links); err != nil {
				return nil, driveErr(ctx, err)
			}
		}
		all, err := c.Drive.Folders()
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		for _, x := range all {
			if x.Name == f.Name {
				f = x
			}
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
		OperationID: "get-drive-retention", Method: http.MethodGet, Path: adminPrefix + "/drive/retention",
		Summary: "How long the drive keeps versions (admins only)", Tags: []string{"Admin"},
		Description: "Every save of a file keeps a version. The rule removes versions older than days, and keeps at most max " +
			"per file. The newest version of a file that exists always stays: it is the file's content. Until an admin sets it, " +
			"the rule is 365 days and 100 versions.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body drive.Retention }, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		r, err := c.Drive.Retention()
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		return &struct{ Body drive.Retention }{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-drive-retention", Method: http.MethodPut, Path: adminPrefix + "/drive/retention",
		Summary: "Set how long the drive keeps versions (admins only)", Tags: []string{"Admin"},
		Description: "Replaces the rule and prunes every file's versions by it before it answers: what the new rule no longer " +
			"keeps is removed for good. Versions also age out once a day without a save.",
	}, func(ctx context.Context, in *struct{ Body drive.Retention }) (*struct{ Body drive.Retention }, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		if err := c.Drive.SetRetention(in.Body); err != nil {
			return nil, driveErr(ctx, err)
		}
		return &struct{ Body drive.Retention }{in.Body}, nil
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
		OperationID: "list-drive-handed-over", Method: http.MethodGet, Path: adminPrefix + "/drive/people",
		Summary: "The folders of people who left (admins only)", Tags: []string{"Admin"},
		Description: "The folders under People that passed to an admin with hand-over-drive-folder, by name, with who owns each now.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []drive.Handed `json:"items" doc:"By folder name"`
		}
	}, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		hs, err := c.Drive.HandedOver()
		if err != nil {
			return nil, driveErr(ctx, err)
		}
		out := &struct {
			Body struct {
				Items []drive.Handed `json:"items" doc:"By folder name"`
			}
		}{}
		out.Body.Items = hs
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

// dav serves the drive over WebDAV. A request with an Authorization header goes as it is; the web
// app's requests carry the session cookie instead, which stands for the person's token. A write with
// the cookie must send Fluyo-Client: web, the CSRF guard of the API. What the drive serves to the
// browser never runs as the web app: a file opens sandboxed (an HTML file runs no script and reaches
// no cookie) and is never sniffed into another type. A PDF is the one type left unsandboxed, since
// browsers show no PDF in a sandbox; nosniff keeps any other file from passing as one.
func (c Config) dav() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !strings.EqualFold(path.Ext(r.URL.Path), ".pdf") {
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; style-src 'unsafe-inline'")
		}
		if r.Header.Get("Authorization") == "" && c.Web != nil {
			if tok, _, ok := c.Web.token(r); ok {
				switch r.Method {
				case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND":
				default:
					if r.Header.Get(HeaderClient) != "web" {
						http.Error(w, HeaderClient+": web is required with the session cookie", http.StatusForbidden)
						return
					}
				}
				r = r.Clone(drive.WithClient(r.Context(), "web"))
				r.Header.Set("Authorization", "Bearer "+tok)
			}
		}
		c.Drive.ServeHTTP(w, r)
	})
}

// Editor is the document editor in the browser (Collabora Online), as its discovery
// (/hosting/discovery) describes it.
type Editor interface {
	// URL is the editor's address for a file with the extension ext (lower case, without the dot),
	// the urlsrc of its edit action; ok is false for a type it cannot open.
	URL(ctx context.Context, ext string) (u string, ok bool, err error)
}

// collabora is Collabora Online (fluyo serve --documents-url) as the editor in the browser.
type collabora struct{ c *documents.Collabora }

func (e collabora) URL(ctx context.Context, ext string) (string, bool, error) {
	return e.c.Editor(ctx, ext)
}

// editorAccess is what open-drive-document gives the web app.
type editorAccess struct {
	FileID         string    `json:"fileId" doc:"The file's id, which stays the same through a rename or a move"`
	URL            string    `json:"url" doc:"The editor's address for this file: post accessToken and accessTokenTtl to it as a form, in a frame"`
	AccessToken    string    `json:"accessToken" doc:"The access token for this file and this person; the form field access_token"`
	AccessTokenTTL int64     `json:"accessTokenTtl" doc:"When the token ends, in milliseconds since 1970 as WOPI counts it; the form field access_token_ttl"`
	Expires        time.Time `json:"expires" doc:"When the token ends"`
	ReadOnly       bool      `json:"readOnly" doc:"true when the editor opens the file to read: a desktop program holds its lock, or you may not write in its folder"`
	LockedBy       string    `json:"lockedBy,omitempty" doc:"The account whose desktop program (Word) has the file open; absent when none has"`
}

// wopiURL is the origin the editor reaches fluyo serve on.
func (c Config) wopiURL() string {
	u := c.WOPIURL
	if u == "" && c.Web != nil {
		u = c.Web.PublicURL
	}
	return strings.TrimRight(u, "/")
}

// editorURL adds the file's WOPISrc to the editor's urlsrc.
func editorURL(src, wopiSrc string) string {
	sep := "&"
	switch {
	case !strings.Contains(src, "?"):
		sep = "?"
	case strings.HasSuffix(src, "?"), strings.HasSuffix(src, "&"):
		sep = ""
	}
	return src + sep + "WOPISrc=" + url.QueryEscape(wopiSrc)
}
