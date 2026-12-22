package drive

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/net/webdav"
)

// clean returns name as an absolute slash path without dot segments.
func clean(name string) string { return path.Clean("/" + name) }

// bodyKey carries the request body's read error to the file that a PUT writes.
type bodyKey struct{}

type bodyState struct{ err error }

// userFS is the drive as one person sees it: a listing shows only what they may open. Every write
// goes to a temporary file that replaces the target by rename when it is complete, and the new
// content is linked into the versions directory; nothing ever opens an existing file for writing,
// so a link in versions/ keeps the old bytes and a broken upload leaves the old file.
type userFS struct {
	d *Drive
	v view
}

func (u userFS) real(name string) string {
	return filepath.Join(u.d.files, filepath.FromSlash(clean(name)))
}

func (u userFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	if err := validName(path.Base(clean(name))); err != nil {
		return os.ErrInvalid
	}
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
		if n := clean(name); n == "/" || n == "/"+People {
			return listDir{f, n, u.v}, nil
		}
		return f, nil
	}
	// x/net/webdav opens for writing only to replace a file (PUT, COPY), always with O_TRUNC.
	if err := validName(path.Base(clean(name))); err != nil {
		return nil, os.ErrInvalid
	}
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
	if root(name) == "" || clean(name) == root(name) {
		return os.ErrPermission
	}
	if err := os.RemoveAll(u.real(name)); err != nil {
		return err
	}
	return u.d.index.remove(clean(name))
}

// Rename moves a file or folder. A folder takes its files' versions along; a file keeps the
// versions of the path it lands on and adds one, so a save by rename (Office's temporary file moved
// over the original) keeps the document's history.
func (u userFS) Rename(ctx context.Context, oldName, newName string) error {
	if err := validName(path.Base(clean(newName))); err != nil {
		return os.ErrInvalid
	}
	fi, err := os.Stat(u.real(oldName))
	if err != nil {
		return err
	}
	if err := os.Rename(u.real(oldName), u.real(newName)); err != nil {
		return err
	}
	if err := u.d.index.rename(clean(oldName), clean(newName)); err != nil {
		return err
	}
	if fi.IsDir() {
		return u.d.moveVersions(clean(oldName), clean(newName))
	}
	return u.d.keepVersion(clean(newName))
}

func (u userFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	return os.Stat(u.real(name))
}

// listDir is the root or People/: it lists only the folders the person may open.
type listDir struct {
	*os.File
	name string
	v    view
}

func (l listDir) Readdir(n int) ([]fs.FileInfo, error) {
	all, err := l.File.Readdir(n)
	out := all[:0]
	for _, fi := range all {
		if l.v.lists(path.Join(l.name, fi.Name())) {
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

// moveVersions moves the versions of every file under the folder from to the folder to, merging
// with versions already kept there.
func (d *Drive) moveVersions(from, to string) error {
	src, dst := filepath.Join(d.versions, filepath.FromSlash(from)), filepath.Join(d.versions, filepath.FromSlash(to))
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(dst); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		return os.Rename(src, dst)
	}
	err := filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		t := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(t), 0o750); err != nil {
			return err
		}
		if _, err := os.Stat(t); err == nil {
			return nil // the same version id on both sides: keep the one there
		}
		return os.Rename(p, t) //nolint:gosec // G122: only the drive writes versions/, and it makes no symlinks there
	})
	if err != nil {
		return err
	}
	return os.RemoveAll(src)
}

// FileVersion is one kept content of a file.
type FileVersion struct {
	ID   string    `json:"id" doc:"The version's id, for read-drive-version"`
	Size int64     `json:"size" doc:"Size in bytes"`
	Time time.Time `json:"time" doc:"When this content was saved"`
}

// Versions lists the kept contents of the file at name, oldest first.
func (d *Drive) Versions(name string) ([]FileVersion, error) {
	es, err := os.ReadDir(filepath.Join(d.versions, filepath.FromSlash(clean(name))))
	if errors.Is(err, fs.ErrNotExist) {
		return []FileVersion{}, nil
	}
	out := []FileVersion{}
	for _, e := range es {
		ns, perr := strconv.ParseInt(e.Name(), 10, 64)
		fi, ierr := e.Info()
		if perr != nil || ierr != nil || fi.IsDir() {
			continue
		}
		out = append(out, FileVersion{ID: e.Name(), Size: fi.Size(), Time: time.Unix(0, ns).UTC()})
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
