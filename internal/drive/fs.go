package drive

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"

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
	if err := u.d.index.remove(clean(name)); err != nil {
		return err
	}
	return u.d.removed(clean(name), u.v.s.Name)
}

// Rename moves a file or folder, and its history along (Drive.renamed).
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
	return u.d.renamed(clean(oldName), clean(newName), fi.IsDir(), u.v.s.Name)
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
	return errors.Join(f.u.d.index.add(f.name), f.u.d.saved(f.name, f.u.v.s.Name))
}
