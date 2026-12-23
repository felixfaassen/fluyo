package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	bolt "go.etcd.io/bbolt"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

var (
	foldersBucket = []byte("folders") // top-level folder name → its group links (JSON)
	ownersBucket  = []byte("owners")  // a person's folder under People/ → the account that now owns it
	linksBucket   = []byte("links")   // top-level folder name → "1" when links outside the organisation are allowed
)

// Errors of the folder table and the JSON operations.
var (
	ErrNotFound = errors.New("drive: not found")
	ErrInvalid  = errors.New("drive: invalid")
	ErrNotEmpty = errors.New("drive: the folder is not empty")
	ErrNotGroup = errors.New("drive: not a group")
)

// Access is what a group may do in a folder.
type Access string

// The two kinds of access.
const (
	Read  Access = "read"
	Write Access = "write"
)

// GroupLink gives the members of one Stalwart group access to a top-level folder.
type GroupLink struct {
	Group  string `json:"group" maxLength:"320" doc:"The group's mail address in Stalwart, as mail uses it, e.g. finance@example.com"`
	Access Access `json:"access" enum:"read,write" doc:"read: members open and download; write: they also add, change, move and remove what is inside"`
}

// TopFolder is a top-level folder and the groups that open it.
type TopFolder struct {
	Name   string      `json:"name" doc:"The folder's name, one path segment"`
	Groups []GroupLink `json:"groups" doc:"The groups whose members may open it; access inherits to everything inside"`
	// Links is the folder's setting for links to people outside the organisation.
	Links bool `json:"links" doc:"Whether people may share what is in the folder through a link to someone outside the organisation; a stored setting that the links to files and folders follow"`
}

// validName checks that name is one path segment a person can type and every system can store.
func validName(name string) error {
	switch {
	case name == "" || name == "." || name == "..":
		return fmt.Errorf("%w: a folder needs a name", ErrInvalid)
	case len(name) > maxName:
		return fmt.Errorf("%w: a name is at most 255 bytes", ErrInvalid)
	case strings.ContainsAny(name, `/\:*?"<>|`):
		return fmt.Errorf(`%w: a name holds none of / \ : * ? " < > |`, ErrInvalid)
	case strings.TrimSpace(name) != name || strings.HasSuffix(name, "."):
		return fmt.Errorf("%w: a name neither starts nor ends with a space, nor ends with a dot", ErrInvalid)
	case strings.ContainsFunc(name, unicode.IsControl):
		return fmt.Errorf("%w: a name holds no control characters", ErrInvalid)
	}
	return nil
}

// Folders lists the top-level folders by name, with their groups.
func (d *Drive) Folders() ([]TopFolder, error) {
	out := []TopFolder{}
	err := d.db.View(func(tx *bolt.Tx) error {
		links := tx.Bucket(linksBucket)
		return tx.Bucket(foldersBucket).ForEach(func(k, v []byte) error {
			f := TopFolder{Name: string(k), Links: links.Get(k) != nil}
			if err := json.Unmarshal(v, &f.Groups); err != nil {
				return err
			}
			out = append(out, f)
			return nil
		})
	})
	return out, err
}

// PutFolder creates the top-level folder f.Name, or replaces its groups; it reports whether the
// folder is new. Check each group with CheckGroup first.
func (d *Drive) PutFolder(f TopFolder) (bool, error) {
	if err := validName(f.Name); err != nil {
		return false, err
	}
	if strings.EqualFold(f.Name, People) {
		return false, fmt.Errorf("%w: %s holds each person's own folder", ErrInvalid, People)
	}
	seen := map[string]bool{}
	for i, l := range f.Groups {
		if l.Access != Read && l.Access != Write {
			return false, fmt.Errorf("%w: access is read or write", ErrInvalid)
		}
		f.Groups[i].Group = strings.ToLower(l.Group)
		if seen[f.Groups[i].Group] {
			return false, fmt.Errorf("%w: group %s is linked twice", ErrInvalid, l.Group)
		}
		seen[f.Groups[i].Group] = true
	}
	if f.Groups == nil {
		f.Groups = []GroupLink{}
	}
	v, err := json.Marshal(f.Groups)
	if err != nil {
		return false, err
	}
	dir := filepath.Join(d.files, f.Name)
	created := false
	err = d.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(foldersBucket)
		created = b.Get([]byte(f.Name)) == nil
		if created {
			// Folder names differ by more than case, so a folder opens the same on every system.
			if err := b.ForEach(func(k, _ []byte) error {
				if strings.EqualFold(string(k), f.Name) {
					return fmt.Errorf("%w: folder %s exists", ErrInvalid, k)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return b.Put([]byte(f.Name), v)
	})
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return created, err
	}
	return created, d.index.add("/" + f.Name)
}

// SetLinks stores whether links outside the organisation are allowed from the top-level folder name.
func (d *Drive) SetLinks(name string, allowed bool) error {
	return d.db.Update(func(tx *bolt.Tx) error {
		if tx.Bucket(foldersBucket).Get([]byte(name)) == nil {
			return ErrNotFound
		}
		if allowed {
			return tx.Bucket(linksBucket).Put([]byte(name), []byte("1"))
		}
		return tx.Bucket(linksBucket).Delete([]byte(name))
	})
}

// Handed is a folder under People/ that passed to another account when its person left.
type Handed struct {
	Folder string `json:"folder" doc:"The folder's name under People, as <user> (left <date>)"`
	Owner  string `json:"owner" doc:"The account that owns it now"`
	Items  int    `json:"items" doc:"The files and folders directly in it"`
}

// HandedOver lists the folders under People/ that passed to another account, by name.
func (d *Drive) HandedOver() ([]Handed, error) {
	owners, err := d.owners()
	if err != nil {
		return nil, err
	}
	out := []Handed{}
	for folder, owner := range owners {
		es, err := os.ReadDir(filepath.Join(d.files, People, folder))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, Handed{Folder: folder, Owner: owner, Items: len(es)})
	}
	slices.SortFunc(out, func(a, b Handed) int { return strings.Compare(a.Folder, b.Folder) })
	return out, nil
}

// DeleteFolder removes an empty top-level folder and its groups.
func (d *Drive) DeleteFolder(name string) error {
	found := false
	if err := d.db.View(func(tx *bolt.Tx) error {
		found = tx.Bucket(foldersBucket).Get([]byte(name)) != nil
		return nil
	}); err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	es, err := os.ReadDir(filepath.Join(d.files, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(es) > 0 {
		return ErrNotEmpty
	}
	if err := os.Remove(filepath.Join(d.files, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := d.index.remove("/" + name); err != nil {
		return err
	}
	// The versions and ids of files deleted from the folder go with it: a folder made later under the
	// same name, for other groups, starts without them.
	if err := d.index.dropIDs("/" + name); err != nil {
		return err
	}
	d.verMu.Lock()
	err = os.RemoveAll(filepath.Join(d.versions, name))
	d.verMu.Unlock()
	if err != nil {
		return err
	}
	return d.db.Update(func(tx *bolt.Tx) error {
		if err := tx.Bucket(linksBucket).Delete([]byte(name)); err != nil {
			return err
		}
		return tx.Bucket(foldersBucket).Delete([]byte(name))
	})
}

// owners are the folders under People/ that passed to someone else, by folder.
func (d *Drive) owners() (map[string]string, error) {
	out := map[string]string{}
	err := d.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(ownersBucket).ForEach(func(k, v []byte) error {
			out[string(k)] = string(v)
			return nil
		})
	})
	return out, err
}

// HandOver passes the folder People/<person> to the account named to, and returns its new path.
// The admin does this when a person leaves. The folder is renamed to `<person> (left <date>)`,
// with its versions, and the locks in it end, and from then on only to opens it; an account by the name person later gets
// a new folder of its own. Both are user names, as the session gives them, compared lower-cased.
func (d *Drive) HandOver(person, to string) (string, error) {
	person, to = strings.ToLower(person), strings.ToLower(to)
	if err := validName(person); err != nil {
		return "", err
	}
	if err := validName(to); err != nil {
		return "", err
	}
	owners, err := d.owners()
	if err != nil {
		return "", err
	}
	from := "/" + People + "/" + person
	if _, handed := owners[person]; handed {
		return "", ErrNotFound // a folder already handed over: hand it on by moving what it holds
	}
	if fi, err := os.Stat(filepath.Join(d.files, People, person)); err != nil || !fi.IsDir() {
		return "", ErrNotFound
	}
	d.handMu.Lock()
	defer d.handMu.Unlock()
	day := d.now().UTC().Format("2006-01-02")
	left := ""
	for n := 1; ; n++ {
		left = person + " (left " + day + ")"
		if n > 1 {
			left = person + " (left " + day + " " + strconv.Itoa(n) + ")"
		}
		_, err := os.Stat(filepath.Join(d.files, People, left))
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if err := validName(left); err != nil {
		return "", err
	}
	dst := "/" + People + "/" + left
	if err := os.Rename(filepath.Join(d.files, People, person), filepath.Join(d.files, People, left)); err != nil {
		return "", err
	}
	if err := d.index.rename(from, dst); err != nil {
		return "", err
	}
	d.verMu.Lock()
	err = d.moveVersions(from, dst)
	d.verMu.Unlock()
	if err != nil {
		return "", err
	}
	if err := d.locks.dropTree(from); err != nil {
		return "", err
	}
	return dst, d.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(ownersBucket).Put([]byte(left), []byte(to)) })
}

// CheckGroup looks the address up in Stalwart's directory with the caller's own token and checks
// that it names exactly one principal of type group; it returns the address lower-cased. A folder
// keeps the address and never an id: an id that ends up on another account would open the folder
// to it.
func (d *Drive) CheckGroup(ctx context.Context, token, address string) (string, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	if !strings.Contains(address, "@") {
		return "", fmt.Errorf("%w: %q is not a mail address", ErrNotGroup, address)
	}
	jc := &jmap.Client{HTTP: d.http, Server: d.server, Token: token}
	if err := jc.Session(ctx); err != nil {
		return "", err
	}
	res, err := jc.Call(ctx,
		jmap.Invocation{"Principal/query", map[string]any{"accountId": jc.AccountID(), "filter": map[string]any{"email": address}}, "q"},
		jmap.Invocation{"Principal/get", map[string]any{"accountId": jc.AccountID(), "properties": []string{"type", "email"},
			"#ids": map[string]any{"resultOf": "q", "name": "Principal/query", "path": "/ids"}}, "g"})
	if err != nil {
		return "", err
	}
	var got struct {
		List []struct{ Type, Email string } `json:"list"`
	}
	if err := json.Unmarshal(res[1], &got); err != nil {
		return "", err
	}
	if len(got.List) != 1 || got.List[0].Type != "group" || !strings.EqualFold(got.List[0].Email, address) {
		types := []string{}
		for _, p := range got.List {
			types = append(types, p.Type)
		}
		slices.Sort(types)
		return "", fmt.Errorf("%w: %s is no group in the directory (found %d: %s)", ErrNotGroup, address, len(got.List), strings.Join(types, ", "))
	}
	return address, nil
}
