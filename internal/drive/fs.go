package drive

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/webdav"
)

// clean returns name as an absolute slash path without dot segments.
func clean(name string) string { return path.Clean("/" + name) }

// top is the first segment of a clean path: the top-level folder; "" for the root.
func top(name string) string {
	t, _, _ := strings.Cut(strings.TrimPrefix(clean(name), "/"), "/")
	return t
}

// bodyKey carries the request body's read error to the file that a PUT writes.
type bodyKey struct{}

type bodyState struct{ err error }

// userFS is the drive as one user sees it: the root lists only the folders they may open. Every
// write goes to a temporary file that replaces the target by rename when it is complete, and the
// new content is linked into the versions directory; nothing ever opens an existing file for
// writing, so a link in versions/ keeps the old bytes and a broken upload leaves the old file.
type userFS struct {
	d       *Drive
	allowed map[string]bool
}

func (u userFS) real(name string) string {
	return filepath.Join(u.d.files, filepath.FromSlash(clean(name)))
}

func (u userFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	if err := os.Mkdir(u.real(name), perm); err != nil {
		return err
	}
	return u.d.index.add(clean(name))
}

func (u userFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		f, err := os.Open(u.real(name))
		if err != nil {
			return nil, err
		}
		if clean(name) == "/" {
			return rootDir{f, u.allowed}, nil
		}
		return f, nil
	}
	// x/net/webdav opens for writing only to replace a file (PUT, COPY), always with O_TRUNC.
	if fi, err := os.Stat(filepath.Dir(u.real(name))); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, os.ErrNotExist
	}
	if fi, err := os.Stat(u.real(name)); err == nil && fi.IsDir() {
		return nil, os.ErrPermission
	}
	tmp, err := os.CreateTemp(u.d.tmp, "put-*")
	if err != nil {
		return nil, err
	}
	b, _ := ctx.Value(bodyKey{}).(*bodyState)
	return &newFile{File: tmp, u: u, name: clean(name), body: b}, nil
}

func (u userFS) RemoveAll(ctx context.Context, name string) error {
	if clean(name) == "/" {
		return os.ErrPermission
	}
	if err := os.RemoveAll(u.real(name)); err != nil {
		return err
	}
	return u.d.index.remove(clean(name))
}

func (u userFS) Rename(ctx context.Context, oldName, newName string) error {
	if err := os.Rename(u.real(oldName), u.real(newName)); err != nil {
		return err
	}
	if err := u.d.index.rename(clean(oldName), clean(newName)); err != nil {
		return err
	}
	return u.d.keepVersion(clean(newName))
}

func (u userFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	return os.Stat(u.real(name))
}

// rootDir lists only the top-level folders the user may open.
type rootDir struct {
	*os.File
	allowed map[string]bool
}

func (r rootDir) Readdir(n int) ([]fs.FileInfo, error) {
	all, err := r.File.Readdir(n)
	out := all[:0]
	for _, fi := range all {
		if r.allowed[fi.Name()] {
			out = append(out, fi)
		}
	}
	return out, err
}

// newFile is a write in progress; Close puts it in place unless the upload broke off.
type newFile struct {
	*os.File
	u    userFS
	name string
	body *bodyState
}

func (f *newFile) Close() error {
	tmp := f.Name()
	err := f.Sync()
	if f.body != nil && f.body.err != nil {
		err = f.body.err
	}
	err = errors.Join(err, f.File.Close())
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, f.u.real(f.name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return errors.Join(f.u.d.index.add(f.name), f.u.d.keepVersion(f.name))
}

// keepVersion links the file now at name into versions/<name>/<unix nanoseconds>; folders are skipped.
func (d *Drive) keepVersion(name string) error {
	src := filepath.Join(d.files, filepath.FromSlash(name))
	if fi, err := os.Stat(src); err != nil || fi.IsDir() {
		return err
	}
	dir := filepath.Join(d.versions, filepath.FromSlash(name))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	// Two saves in the same nanosecond (or a clock that stands still) take the next free id.
	for ns := d.now().UnixNano(); ; ns++ {
		err := os.Link(src, filepath.Join(dir, strconv.FormatInt(ns, 10)))
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
}

// Version is one kept content of a file.
type Version struct {
	ID   string    `json:"id"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

// Versions lists the kept contents of the file at name, oldest first.
func (d *Drive) Versions(name string) ([]Version, error) {
	es, err := os.ReadDir(filepath.Join(d.versions, filepath.FromSlash(clean(name))))
	if errors.Is(err, fs.ErrNotExist) {
		return []Version{}, nil
	}
	out := []Version{}
	for _, e := range es {
		ns, perr := strconv.ParseInt(e.Name(), 10, 64)
		fi, ierr := e.Info()
		if perr != nil || ierr != nil || fi.IsDir() {
			continue
		}
		out = append(out, Version{ID: e.Name(), Size: fi.Size(), Time: time.Unix(0, ns).UTC()})
	}
	return out, err
}

// openVersion opens one kept content of the file at name.
func (d *Drive) openVersion(name, id string) (*os.File, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(d.versions, filepath.FromSlash(clean(name)), id)) //nolint:gosec // G304: clean keeps name under versions/, id is a number
}
