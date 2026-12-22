package client

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/felixfaassen/fluyo/internal/drive"
)

// DriveList lists one folder of the drive.
func (c *Client) DriveList(ctx context.Context, path string) ([]drive.Item, []byte, error) {
	var out struct{ Items []drive.Item }
	raw, err := c.do(ctx, "list-drive", "", http.MethodGet, "/drive/list?"+url.Values{"path": {path}}.Encode(), nil, &out)
	return out.Items, raw, err
}

// DriveSearch finds paths in the drive whose name holds q.
func (c *Client) DriveSearch(ctx context.Context, q string, limit int) ([]string, []byte, error) {
	var out struct{ Items []string }
	v := url.Values{"q": {q}, "limit": {strconv.Itoa(limit)}}
	raw, err := c.do(ctx, "search-drive", "", http.MethodGet, "/drive/search?"+v.Encode(), nil, &out)
	return out.Items, raw, err
}

// DriveVersions lists the versions of a file in the drive.
func (c *Client) DriveVersions(ctx context.Context, path string) ([]drive.FileVersion, []byte, error) {
	var out struct{ Items []drive.FileVersion }
	raw, err := c.do(ctx, "list-drive-versions", "", http.MethodGet, "/drive/versions?"+url.Values{"path": {path}}.Encode(), nil, &out)
	return out.Items, raw, err
}

// DriveVersion writes one version of a file in the drive to w.
func (c *Client) DriveVersion(ctx context.Context, path, id string, w io.Writer) error {
	_, err := c.do(ctx, "read-drive-version", id, http.MethodGet, "/drive/versions/"+url.PathEscape(id)+"?"+url.Values{"path": {path}}.Encode(), nil, w)
	return err
}

// RestoreDriveVersion puts one version of a file back as its newest version, which it returns.
func (c *Client) RestoreDriveVersion(ctx context.Context, path, id string) (drive.FileVersion, []byte, error) {
	var out drive.FileVersion
	raw, err := c.do(ctx, "restore-drive-version", id, http.MethodPost, "/drive/versions/"+url.PathEscape(id)+"/restore?"+url.Values{"path": {path}}.Encode(), nil, &out)
	return out, raw, err
}

// DriveRetention returns how long the drive keeps versions; only an admin may.
func (c *Client) DriveRetention(ctx context.Context) (drive.Retention, []byte, error) {
	var out drive.Retention
	raw, err := c.do(ctx, "get-drive-retention", "", http.MethodGet, "/admin/drive/retention", nil, &out)
	return out, raw, err
}

// SetDriveRetention sets how long the drive keeps versions; only an admin may.
func (c *Client) SetDriveRetention(ctx context.Context, r drive.Retention) (drive.Retention, []byte, error) {
	var out drive.Retention
	raw, err := c.do(ctx, "set-drive-retention", "", http.MethodPut, "/admin/drive/retention", r, &out)
	return out, raw, err
}

// DriveFolders lists the drive's top-level folders and their groups; only an admin may.
func (c *Client) DriveFolders(ctx context.Context) ([]drive.TopFolder, []byte, error) {
	var out struct{ Items []drive.TopFolder }
	raw, err := c.do(ctx, "list-drive-folders", "", http.MethodGet, "/admin/drive/folders", nil, &out)
	return out.Items, raw, err
}

// PutDriveFolder creates a top-level folder or replaces its groups; only an admin may.
func (c *Client) PutDriveFolder(ctx context.Context, name string, groups []drive.GroupLink) (drive.TopFolder, []byte, error) {
	var out drive.TopFolder
	if groups == nil {
		groups = []drive.GroupLink{}
	}
	raw, err := c.do(ctx, "put-drive-folder", name, http.MethodPut, "/admin/drive/folders/"+url.PathEscape(name), map[string]any{"groups": groups}, &out)
	return out, raw, err
}

// DeleteDriveFolder removes an empty top-level folder; only an admin may.
func (c *Client) DeleteDriveFolder(ctx context.Context, name string) error {
	_, err := c.do(ctx, "delete-drive-folder", name, http.MethodDelete, "/admin/drive/folders/"+url.PathEscape(name), nil, nil)
	return err
}

// DriveLocks lists the drive's locks; only an admin may.
func (c *Client) DriveLocks(ctx context.Context) ([]drive.FileLock, []byte, error) {
	var out struct{ Items []drive.FileLock }
	raw, err := c.do(ctx, "list-drive-locks", "", http.MethodGet, "/admin/drive/locks", nil, &out)
	return out.Items, raw, err
}

// BreakDriveLock removes every lock on path; only an admin may.
func (c *Client) BreakDriveLock(ctx context.Context, path string) (int, []byte, error) {
	var out struct{ Broken int }
	raw, err := c.do(ctx, "break-drive-lock", "", http.MethodDelete, "/admin/drive/locks?"+url.Values{"path": {path}}.Encode(), nil, &out)
	return out.Broken, raw, err
}

// HandOverDriveFolder passes the own folder of a person who left to the caller; only an admin may.
// It returns the folder's path now.
func (c *Client) HandOverDriveFolder(ctx context.Context, person string) (string, []byte, error) {
	var out struct {
		Folder string `json:"folder"`
	}
	raw, err := c.do(ctx, "hand-over-drive-folder", person, http.MethodPost, "/admin/drive/people/"+url.PathEscape(person)+"/hand-over", nil, &out)
	return out.Folder, raw, err
}
