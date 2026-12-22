package drive

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func contextWith(ctx context.Context, b *bodyState) context.Context {
	return context.WithValue(ctx, bodyKey{}, b)
}

// Item is one entry of a folder listing.
type Item struct {
	Name     string    `json:"name" doc:"The file's or folder's name"`
	Dir      bool      `json:"dir" doc:"true for a folder"`
	Size     int64     `json:"size" doc:"Size in bytes; for a folder what the file system reports"`
	Modified time.Time `json:"modified" doc:"Last change"`
}

// Person is the drive as one signed-in person may open it; the JSON operations go through it.
type Person struct {
	d *Drive
	v view
}

// As is the drive as the person whose credentials authorization carries sees it.
func (d *Drive) As(ctx context.Context, authorization string) (*Person, error) {
	s, err := d.Session(ctx, authorization)
	if err != nil {
		return nil, err
	}
	v, err := d.view(s)
	if err != nil {
		return nil, err
	}
	return &Person{d, v}, nil
}

// Name is the person's account name.
func (p *Person) Name() string { return p.v.s.Name }

// checkPath refuses a path with a NUL, which no file system stores.
func checkPath(name string) error {
	if strings.ContainsRune(name, 0) {
		return fmt.Errorf("%w: a path holds no NUL", ErrInvalid)
	}
	return nil
}

// List lists the folder at name: the root shows the folders the person may open and People/,
// People/ the person's own folders.
func (p *Person) List(name string) ([]Item, error) {
	if err := checkPath(name); err != nil {
		return nil, err
	}
	name = clean(name)
	if !p.v.readable(name) {
		return nil, ErrForbidden
	}
	es, err := os.ReadDir(filepath.Join(p.d.files, filepath.FromSlash(name)))
	if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(es))
	for _, e := range es {
		if !p.v.lists(path.Join(name, e.Name())) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue // removed while listing
		}
		out = append(out, Item{Name: e.Name(), Dir: e.IsDir(), Size: fi.Size(), Modified: fi.ModTime().UTC()})
	}
	return out, nil
}

// Search returns up to limit paths the person may open whose name contains q, case ignored.
func (p *Person) Search(q string, limit int) ([]string, error) {
	return p.d.index.search(q, func(name string) bool { return root(name) != "" && p.v.readable(name) }, limit)
}

// Versions lists the kept contents of the file at name, oldest first.
func (p *Person) Versions(name string) ([]FileVersion, error) {
	if err := checkPath(name); err != nil {
		return nil, err
	}
	if !p.v.readable(clean(name)) || root(name) == "" {
		return nil, ErrForbidden
	}
	return p.d.Versions(name)
}

// OpenVersion opens one kept content of the file at name.
func (p *Person) OpenVersion(name, id string) (*os.File, error) {
	if err := checkPath(name); err != nil {
		return nil, err
	}
	if !p.v.readable(clean(name)) || root(name) == "" {
		return nil, ErrForbidden
	}
	f, err := p.d.openVersion(name, id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// Restore puts the content of version id back at name as a new version, which it returns; the
// person needs write access there. A file a program holds a lock on is refused with ErrLocked.
func (p *Person) Restore(name, id string) (FileVersion, error) {
	if err := checkPath(name); err != nil {
		return FileVersion{}, err
	}
	name = clean(name)
	if !p.v.readable(name) || root(name) == "" || name == root(name) {
		return FileVersion{}, ErrForbidden
	}
	if !p.v.may(http.MethodPut, name) {
		return FileVersion{}, ErrForbidden
	}
	locked, err := p.d.locks.Locked(name)
	if err != nil {
		return FileVersion{}, err
	}
	if locked {
		return FileVersion{}, ErrLocked
	}
	return p.d.restore(name, id)
}

// Locks is the lock table, for the admin's operations.
func (d *Drive) Locks() *Locks { return d.locks }
