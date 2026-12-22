package drive

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

var (
	namesBucket = []byte("names")
	// File ids, which the editor in the browser names a file by: idsBucket maps a path to its id,
	// pathsBucket an id to its path. An id is made the first time a file is opened in the editor and
	// follows the file through a rename or a move, as its history does. It stays with its path when
	// the file is deleted, so a file brought back by a restore has its id again.
	idsBucket   = []byte("fileids")
	pathsBucket = []byte("filepaths")
)

// index is the name index in the index database: key the clean path, value its lower-case base name.
// shortcut: names only; full-text search over content (D10) needs its own index, built with the search feature.
type index struct{ db *bolt.DB }

func (x index) add(name string) error {
	return x.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(namesBucket).Put([]byte(name), []byte(strings.ToLower(path.Base(name))))
	})
}

// remove drops name and everything below it.
func (x index) remove(name string) error {
	return x.db.Update(func(tx *bolt.Tx) error { return removeTree(tx.Bucket(namesBucket), name) })
}

func removeTree(b *bolt.Bucket, name string) error {
	if err := b.Delete([]byte(name)); err != nil {
		return err
	}
	prefix := []byte(name + "/")
	c := b.Cursor()
	for k, _ := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, _ = c.Seek(prefix) {
		if err := b.Delete(k); err != nil {
			return err
		}
	}
	return nil
}

// rename moves name and everything below it to to.
func (x index) rename(name, to string) error {
	return x.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(namesBucket)
		prefix := []byte(name + "/")
		moved := map[string]string{to: strings.ToLower(path.Base(to))}
		c := b.Cursor()
		for k, v := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = c.Next() {
			moved[to+"/"+string(k[len(prefix):])] = string(v)
		}
		if err := removeTree(b, name); err != nil {
			return err
		}
		if err := removeTree(b, to); err != nil {
			return err
		}
		for k, v := range moved {
			if err := b.Put([]byte(k), []byte(v)); err != nil {
				return err
			}
		}
		return moveIDs(tx, name, to)
	})
}

// moveIDs gives the ids of name and of everything below it to the same paths under to. A path
// under to that has an id keeps it, as its history does: a save that moves a new file over a
// document keeps the document's id.
func moveIDs(tx *bolt.Tx, name, to string) error {
	ids, paths := tx.Bucket(idsBucket), tx.Bucket(pathsBucket)
	moved := map[string][]byte{}
	if v := ids.Get([]byte(name)); v != nil {
		moved[to] = bytes.Clone(v)
	}
	prefix := []byte(name + "/")
	c := ids.Cursor()
	for k, v := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = c.Next() {
		moved[to+"/"+string(k[len(prefix):])] = bytes.Clone(v)
	}
	if err := removeTree(ids, name); err != nil {
		return err
	}
	for k, id := range moved {
		if ids.Get([]byte(k)) != nil {
			if err := paths.Delete(id); err != nil {
				return err
			}
			continue
		}
		if err := ids.Put([]byte(k), id); err != nil {
			return err
		}
		if err := paths.Put(id, []byte(k)); err != nil {
			return err
		}
	}
	return nil
}

// moveID gives the id of the file name to the file to, as moveIDs does.
func (x index) moveID(name, to string) error {
	return x.db.Update(func(tx *bolt.Tx) error { return moveIDs(tx, name, to) })
}

// dropIDs forgets the ids of name and of everything below it.
func (x index) dropIDs(name string) error {
	return x.db.Update(func(tx *bolt.Tx) error {
		ids, paths := tx.Bucket(idsBucket), tx.Bucket(pathsBucket)
		prefix := []byte(name + "/")
		c := ids.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			if string(k) == name || bytes.HasPrefix(k, prefix) {
				if err := paths.Delete(v); err != nil {
					return err
				}
			}
		}
		return removeTree(ids, name)
	})
}

// fileID is the id of the file at name, made on first use.
func (x index) fileID(name string) (string, error) {
	var id string
	err := x.db.Update(func(tx *bolt.Tx) error {
		ids, paths := tx.Bucket(idsBucket), tx.Bucket(pathsBucket)
		if v := ids.Get([]byte(name)); v != nil {
			id = string(v)
			return nil
		}
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		id = hex.EncodeToString(b)
		if err := ids.Put([]byte(name), []byte(id)); err != nil {
			return err
		}
		return paths.Put([]byte(id), []byte(name))
	})
	return id, err
}

// pathOf is the path of the file with id; ok is false for an id the drive never made.
func (x index) pathOf(id string) (name string, ok bool, err error) {
	err = x.db.View(func(tx *bolt.Tx) error {
		if v := tx.Bucket(pathsBucket).Get([]byte(id)); v != nil {
			name, ok = string(v), true
		}
		return nil
	})
	return name, ok, err
}

// rebuild indexes every file and folder under root, replacing what the index held.
func (x index) rebuild(root string) error {
	return x.db.Update(func(tx *bolt.Tx) error {
		if err := tx.DeleteBucket(namesBucket); err != nil && !errors.Is(err, berrors.ErrBucketNotFound) {
			return err
		}
		b, err := tx.CreateBucket(namesBucket)
		if err != nil {
			return err
		}
		return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || p == root {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			return b.Put([]byte("/"+filepath.ToSlash(rel)), []byte(strings.ToLower(d.Name())))
		})
	})
}

// search returns up to limit paths whose base name contains q (case ignored) and that ok accepts.
func (x index) search(q string, ok func(string) bool, limit int) ([]string, error) {
	q = strings.ToLower(q)
	out := []string{}
	err := x.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(namesBucket).Cursor()
		for k, v := c.First(); k != nil && len(out) < limit; k, v = c.Next() {
			if bytes.Contains(v, []byte(q)) && ok(string(k)) {
				out = append(out, string(k))
			}
		}
		return nil
	})
	return out, err
}
