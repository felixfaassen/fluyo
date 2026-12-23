package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Every save keeps a version: the content it wrote, hard-linked into versions/<path>/<unix
// nanoseconds>. Nothing ever opens a file for writing in place, so a link keeps the bytes of its
// save. Beside each version, <unix nanoseconds>.by names the account that saved it. A file's history belongs to its path and follows a rename or a move; it stays when the file
// is deleted, so a restore brings the file back. The admin's retention rule prunes it.

var (
	settingsBucket = []byte("settings") // the admin's drive settings
	retentionKey   = []byte("retention")
)

// ErrLocked: a program holds a lock on the file.
var ErrLocked = errors.New("drive: the file is locked")

// Retention is how long the drive keeps the versions of a file. The newest version of a file that
// exists is kept whatever its age: it is the file's content.
type Retention struct {
	Days int `json:"days" minimum:"1" maximum:"3650" doc:"Versions older than this many days are removed"`
	Max  int `json:"max" minimum:"1" maximum:"10000" doc:"At most this many versions per file are kept; the oldest go first"`
}

// DefaultRetention holds until the admin sets a rule: a year, and at most 100 versions per file.
var DefaultRetention = Retention{Days: 365, Max: 100}

// savedAgain is how soon after a file was renamed away its new name may be deleted for its history
// to go back to the old name, which a new file took meanwhile (an editor's save, see removed).
const savedAgain = time.Minute

// moved is a file renamed away from from at at.
type moved struct {
	from string
	at   time.Time
}

// FileVersion is one kept content of a file.
type FileVersion struct {
	ID   string    `json:"id" doc:"The version's id, for read-drive-version and restore-drive-version"`
	Size int64     `json:"size" doc:"Size in bytes"`
	Time time.Time `json:"time" doc:"When this content was saved"`
	By   string    `json:"by,omitempty" doc:"The account that saved it; absent when the drive does not know"`
}

// savedBy is the suffix of the note beside a version that names who saved it.
const savedBy = ".by"

// noteSaver writes the note that by saved the version at file; an empty by writes none.
func noteSaver(file, by string) error {
	if by == "" {
		return nil
	}
	return os.WriteFile(file+savedBy, []byte(by), 0o600)
}

// Retention returns the rule in force.
func (d *Drive) Retention() (Retention, error) {
	r := DefaultRetention
	err := d.db.View(func(tx *bolt.Tx) error {
		if v := tx.Bucket(settingsBucket).Get(retentionKey); v != nil {
			return json.Unmarshal(v, &r)
		}
		return nil
	})
	return r, err
}

// SetRetention stores the rule and prunes every file's versions by it.
func (d *Drive) SetRetention(r Retention) error {
	if r.Days < 1 || r.Days > 3650 || r.Max < 1 || r.Max > 10000 {
		return fmt.Errorf("%w: keep versions 1 to 3650 days, and 1 to 10000 per file", ErrInvalid)
	}
	v, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := d.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(settingsBucket).Put(retentionKey, v) }); err != nil {
		return err
	}
	return d.Prune()
}

// sweeper prunes every file's versions once a day, until Close; versions age without a save.
func (d *Drive) sweeper() {
	defer d.wg.Done()
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-d.stop:
			return
		case <-t.C:
			if err := d.Prune(); err != nil {
				slog.Error("drive: pruning versions", "err", err)
			}
		}
	}
}

// Prune applies the retention rule to the versions of every file, and removes the folders under
// versions/ it leaves empty. It holds verMu for one file at a time, so saves go on meanwhile.
func (d *Drive) Prune() error {
	r, err := d.Retention()
	if err != nil {
		return err
	}
	var dirs []string
	err = filepath.WalkDir(d.versions, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // moved or pruned by a save meanwhile
		}
		if err != nil || !e.IsDir() {
			return err
		}
		dirs = append(dirs, p)
		return nil
	})
	if err != nil {
		return err
	}
	// Deepest first, so a folder emptied by pruning its files goes too.
	for _, dir := range slices.Backward(dirs) {
		if dir == d.versions {
			continue
		}
		rel, err := filepath.Rel(d.versions, dir)
		if err != nil {
			return err
		}
		d.verMu.Lock()
		err = d.prune("/"+filepath.ToSlash(rel), r)
		d.verMu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// prune applies r to the versions of the file at name, and removes its folder under versions/ when
// nothing is left in it. Hold verMu.
func (d *Drive) prune(name string, r Retention) error {
	dir := filepath.Join(d.versions, filepath.FromSlash(clean(name)))
	vs, err := d.versionsOf(name)
	if err != nil {
		return err
	}
	fi, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(clean(name))))
	exists := err == nil && !fi.IsDir()
	cutoff := d.now().Add(-time.Duration(r.Days) * 24 * time.Hour)
	for i, v := range slices.Backward(vs) {
		k := len(vs) - 1 - i // 0 is the newest
		if k < r.Max && (!v.Time.Before(cutoff) || k == 0 && exists) {
			continue
		}
		for _, f := range []string{v.ID, v.ID + savedBy} {
			if err := os.Remove(filepath.Join(dir, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	if es, err := os.ReadDir(dir); err == nil && len(es) == 0 {
		return os.Remove(dir)
	}
	return nil
}

// saved keeps a version of the file now at name, saved by the account by, and prunes its history.
func (d *Drive) saved(name, by string) error {
	d.verMu.Lock()
	defer d.verMu.Unlock()
	_, err := d.keepVersion(name, by)
	return errors.Join(err, d.pruneByRule(name))
}

// renamed carries the history of what moved from oldName to newName along. A folder takes its files'
// histories. A file's history joins the one kept at its new path, so a save that moves a new file
// over the original (a temporary file renamed onto the document) adds one version to the
// document's history, saved by the account by.
func (d *Drive) renamed(oldName, newName string, dir bool, by string) error {
	d.verMu.Lock()
	defer d.verMu.Unlock()
	if err := d.moveVersions(oldName, newName); err != nil {
		return err
	}
	if dir {
		return nil
	}
	now := d.now()
	for k, m := range d.movedFrom {
		if now.Sub(m.at) > savedAgain {
			delete(d.movedFrom, k)
		}
	}
	// A file renamed on (A → B → C) leaves B behind: a new file B deleted later owes A nothing.
	delete(d.movedFrom, oldName)
	d.movedFrom[newName] = moved{oldName, now}
	if _, err := d.keepVersion(newName, by); err != nil {
		return err
	}
	return d.pruneByRule(newName)
}

// removed is called after the file or folder at name was deleted; its history stays at its path.
// One exception: an editor that saves by renaming the original away (doc → backup), its new file
// into place (temporary → doc) and then deleting the backup has moved the document's history and
// its id to the backup. When a file renamed away within savedAgain is deleted and a file now exists at the
// name it came from, its history and id go back there; by is the account that deleted it.
func (d *Drive) removed(name, by string) error {
	d.verMu.Lock()
	defer d.verMu.Unlock()
	m, ok := d.movedFrom[name]
	if !ok {
		return nil
	}
	delete(d.movedFrom, name)
	if d.now().Sub(m.at) > savedAgain {
		return nil
	}
	if fi, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(m.from))); err != nil || fi.IsDir() {
		return nil
	}
	if err := d.moveVersions(name, m.from); err != nil {
		return err
	}
	if err := d.index.moveID(name, m.from); err != nil {
		return err
	}
	// The rename away may have kept the old content as a version newer than the new file's; the
	// content now at m.from becomes the newest again, so the rule never prunes it.
	if _, err := d.keepVersion(m.from, by); err != nil {
		return err
	}
	return d.pruneByRule(m.from)
}

// pruneByRule prunes the file at name by the rule in force. Hold verMu.
func (d *Drive) pruneByRule(name string) error {
	r, err := d.Retention()
	if err != nil {
		return err
	}
	return d.prune(name, r)
}

// keepVersion links the file now at name into versions/<name>/<unix nanoseconds>, notes that by
// saved it, and returns the id; folders are skipped, and so is a content the newest version already
// holds (the same file moved in with its history). Hold verMu.
func (d *Drive) keepVersion(name, by string) (string, error) {
	src := filepath.Join(d.files, filepath.FromSlash(name))
	fi, err := os.Stat(src)
	if err != nil || fi.IsDir() {
		return "", err
	}
	dir := filepath.Join(d.versions, filepath.FromSlash(name))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	vs, err := d.versionsOf(name)
	if err != nil {
		return "", err
	}
	ns := d.now().UnixNano()
	if len(vs) > 0 {
		last := vs[len(vs)-1]
		if li, err := os.Stat(filepath.Join(dir, last.ID)); err == nil && os.SameFile(li, fi) {
			return last.ID, nil
		}
		// A new version is newer than every kept one, also when the clock stands still or went back.
		if n, _ := strconv.ParseInt(last.ID, 10, 64); n >= ns {
			ns = n + 1
		}
	}
	for ; ; ns++ {
		id := strconv.FormatInt(ns, 10)
		err := os.Link(src, filepath.Join(dir, id))
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return id, noteSaver(filepath.Join(dir, id), by)
	}
}

// moveVersions moves the versions of the file or of every file under the folder from to to,
// merging with versions already kept there. Hold verMu, or own the paths (HandOver).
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

// Versions lists the kept contents of the file at name, oldest first.
func (d *Drive) Versions(name string) ([]FileVersion, error) {
	d.verMu.Lock()
	defer d.verMu.Unlock()
	return d.versionsOf(name)
}

// versionsOf lists the kept contents of the file at name, oldest first. Hold verMu.
func (d *Drive) versionsOf(name string) ([]FileVersion, error) {
	es, err := os.ReadDir(filepath.Join(d.versions, filepath.FromSlash(clean(name))))
	if errors.Is(err, fs.ErrNotExist) {
		return []FileVersion{}, nil
	}
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(d.versions, filepath.FromSlash(clean(name)))
	out := []FileVersion{}
	for _, e := range es {
		ns, perr := strconv.ParseInt(e.Name(), 10, 64)
		fi, ierr := e.Info()
		if perr != nil || ierr != nil || fi.IsDir() {
			continue
		}
		by, _ := os.ReadFile(filepath.Join(dir, e.Name()+savedBy)) //nolint:gosec // G304: clean keeps name under versions/, the id is a number
		out = append(out, FileVersion{ID: e.Name(), Size: fi.Size(), Time: time.Unix(0, ns).UTC(), By: string(by)})
	}
	slices.SortFunc(out, func(a, b FileVersion) int { return a.Time.Compare(b.Time) })
	return out, nil
}

// openVersion opens one kept content of the file at name.
func (d *Drive) openVersion(name, id string) (*os.File, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(d.versions, filepath.FromSlash(clean(name)), id)) //nolint:gosec // G304: clean keeps name under versions/, id is a number
}

// restore puts the content of version id back at name, as a new version; the versions in between
// stay. A file deleted since comes back, in its folder if that still exists. The new version is
// noted as saved by the account by.
func (d *Drive) restore(name, id, by string) (FileVersion, error) {
	name = clean(name)
	src, err := d.openVersion(name, id)
	if errors.Is(err, fs.ErrNotExist) {
		return FileVersion{}, ErrNotFound
	}
	if err != nil {
		return FileVersion{}, err
	}
	defer func() { _ = src.Close() }()
	dst := filepath.Join(d.files, filepath.FromSlash(name))
	if fi, err := os.Stat(filepath.Dir(dst)); err != nil || !fi.IsDir() {
		return FileVersion{}, fmt.Errorf("%w: the folder this file was in is gone; restore the folder first", ErrNotFound)
	}
	if fi, err := os.Stat(dst); err == nil && fi.IsDir() {
		return FileVersion{}, fmt.Errorf("%w: a folder has this name now", ErrInvalid)
	}
	// A copy, never a link: the restored file is a new version, and a later save leaves the old one as it was.
	tmp, err := os.CreateTemp(d.tmp, "restore-*")
	if err != nil {
		return FileVersion{}, err
	}
	_, err = io.Copy(tmp, src)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err != nil {
		_ = os.Remove(tmp.Name())
		return FileVersion{}, err
	}
	d.verMu.Lock()
	defer d.verMu.Unlock()
	if err := os.Rename(tmp.Name(), dst); err != nil {
		_ = os.Remove(tmp.Name())
		return FileVersion{}, err
	}
	if err := d.index.add(name); err != nil {
		return FileVersion{}, err
	}
	nid, err := d.keepVersion(name, by)
	if err != nil {
		return FileVersion{}, err
	}
	if err := d.pruneByRule(name); err != nil {
		return FileVersion{}, err
	}
	fi, err := os.Stat(filepath.Join(d.versions, filepath.FromSlash(name), nid))
	if err != nil {
		return FileVersion{}, err
	}
	ns, _ := strconv.ParseInt(nid, 10, 64)
	return FileVersion{ID: nid, Size: fi.Size(), Time: time.Unix(0, ns).UTC(), By: by}, nil
}
