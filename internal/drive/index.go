package drive

import (
	"bytes"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

var namesBucket = []byte("names")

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
		return nil
	})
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

// search returns up to limit paths whose base name contains q (case ignored), in the allowed
// top-level folders.
func (x index) search(q string, allowed map[string]bool, limit int) ([]string, error) {
	q = strings.ToLower(q)
	out := []string{}
	err := x.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(namesBucket).Cursor()
		for k, v := c.First(); k != nil && len(out) < limit; k, v = c.Next() {
			if bytes.Contains(v, []byte(q)) && allowed[top(string(k))] {
				out = append(out, string(k))
			}
		}
		return nil
	})
	return out, err
}
