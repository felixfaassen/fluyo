package drive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Uploads in parts: the web app sends a file in parts of at most MaxPart bytes, so a dropped
// connection costs at most one part and the upload carries on from what arrived. The parts collect
// in tmp/ under a name made from the person, the path, the size and the client's id for the file
// (the web app sends its last-modified time), so another file by the same name and size starts
// afresh. When the last part is in, the file goes in place as a WebDAV PUT of it would, through
// ServeHTTP: locks, conflict copies, versions and the audit log treat it the same. A finished upload
// leaves a note for doneTTL, so a client whose answer to the last part got lost learns it is in place.

// MaxPart is the most bytes one part of an upload carries.
const MaxPart = 8 << 20

// partTTL is how long the parts of an upload nobody finishes stay in tmp/.
const partTTL = 24 * time.Hour

// doneTTL is how long the note of a finished upload stays.
const doneTTL = 10 * time.Minute

// ErrOffset means a part starts somewhere other than where the upload stands.
var ErrOffset = errors.New("drive: the part does not start where the upload stands")

// Put is what finishing an upload did.
type Put struct {
	// Path is where the file landed: the path asked for, or its conflict copy.
	Path string `json:"path" doc:"Where the file is now: the path asked for, or a conflict copy beside it when someone had the file open"`
	// ConflictOf is the file a conflict copy stands beside; empty when the file landed where it was sent.
	ConflictOf string `json:"conflictOf,omitempty" doc:"Set when the file was locked: the original, which stays as it was"`
}

// clientKey carries the client a write through ServeHTTP is audited as.
type clientKey struct{}

// WithClient names the client the audit entries of a WebDAV request carry ("webdav" without it).
func WithClient(ctx context.Context, client string) context.Context {
	return context.WithValue(ctx, clientKey{}, client)
}

// operationKey carries the operation a write through ServeHTTP is audited as ("dav-<method>"
// without it): the WOPI host's saves are wopi-put-file.
type operationKey struct{}

func clientOf(ctx context.Context) string {
	if c, ok := ctx.Value(clientKey{}).(string); ok && c != "" {
		return c
	}
	return "webdav"
}

// partLocks keeps two requests from writing to the same upload at once. An entry stays until
// dropStaleParts removes its part file, so every request for one upload shares one mutex.
var partLocks sync.Map // part file → *sync.Mutex

// Upload names one upload in parts: where the file goes, its size, and the client's id for the file.
type Upload struct {
	Path string
	Size int64
	ID   string
}

func (p *Person) partFile(u Upload) string {
	h := sha256.Sum256([]byte(p.v.s.Name + "\x00" + clean(u.Path) + "\x00" + strconv.FormatInt(u.Size, 10) + "\x00" + u.ID))
	return filepath.Join(p.d.tmp, "upload-"+hex.EncodeToString(h[:16]))
}

func lockPart(file string) *sync.Mutex {
	m, _ := partLocks.LoadOrStore(file, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu
}

// checkUpload reports whether the person may write the file of u.
func (p *Person) checkUpload(u Upload) error {
	name, size := u.Path, u.Size
	if err := checkPath(name); err != nil {
		return err
	}
	if size < 0 {
		return fmt.Errorf("%w: a size is not negative", ErrInvalid)
	}
	if len(u.ID) > 64 || strings.ContainsFunc(u.ID, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.'
	}) {
		return fmt.Errorf("%w: an upload id is at most 64 letters, digits, dots, dashes and underscores", ErrInvalid)
	}
	if err := validName(path.Base(clean(name))); err != nil {
		return err
	}
	if !p.v.may(http.MethodPut, name) {
		return ErrForbidden
	}
	return nil
}

// Received is how many bytes of the upload have arrived, and where the file landed when the upload
// finished in the last doneTTL.
func (p *Person) Received(u Upload) (int64, *Put, error) {
	if err := p.checkUpload(u); err != nil {
		return 0, nil, err
	}
	file := p.partFile(u)
	if b, err := os.ReadFile(file + ".done"); err == nil { //nolint:gosec // G304: the name is a hash under tmp/
		var n doneNote
		if json.Unmarshal(b, &n) == nil && p.d.now().Sub(n.At) <= doneTTL {
			return u.Size, &n.Put, nil
		}
	}
	fi, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	return fi.Size(), nil, nil
}

// Part adds body, which starts at offset, to the upload, and returns how many bytes have arrived.
// A part cut off keeps what came; a part that does not start where the upload stands answers
// ErrOffset with where it does. Once every byte is in, a part may start earlier: the client sends
// the last part again when the file did not go in place, and it replaces the bytes from offset on.
func (p *Person) Part(u Upload, offset int64, body io.Reader) (int64, error) {
	if err := p.checkUpload(u); err != nil {
		return 0, err
	}
	size := u.Size
	if offset < 0 || offset > size {
		return 0, fmt.Errorf("%w: the offset is outside the file", ErrInvalid)
	}
	file := p.partFile(u)
	defer lockPart(file).Unlock()
	if offset == 0 {
		_ = os.Remove(file + ".done")
		p.d.dropStaleParts()
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: the name is a hash under tmp/
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if fi.Size() != offset && (fi.Size() != size || offset > size) {
		return fi.Size(), ErrOffset
	}
	if err := f.Truncate(offset); err != nil {
		return offset, err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	n, err := io.Copy(f, io.LimitReader(body, size-offset+1))
	if offset+n > size {
		return offset, errors.Join(fmt.Errorf("%w: more bytes than the size", ErrInvalid), f.Truncate(offset))
	}
	if err != nil {
		return offset + n, err
	}
	return offset + n, f.Sync()
}

// doneNote is what a finished upload leaves for doneTTL.
type doneNote struct {
	Put Put       `json:"put"`
	At  time.Time `json:"at"`
}

// Finish puts the upload in place, once every byte has arrived, as a WebDAV PUT with authorization
// (the person's own credentials) would. The parts stay when the write fails (a lock without a
// conflict copy, a full disk, a server error), so the client can try again with the last part;
// dropStaleParts removes them after partTTL.
func (p *Person) Finish(ctx context.Context, authorization string, u Upload) (put Put, err error) {
	if err := p.checkUpload(u); err != nil {
		return Put{}, err
	}
	name, size := u.Path, u.Size
	file := p.partFile(u)
	defer lockPart(file).Unlock()
	f, err := os.Open(file) //nolint:gosec // G304: the name is a hash under tmp/
	if errors.Is(err, fs.ErrNotExist) && size > 0 {
		return Put{}, fmt.Errorf("%w: nothing of this upload arrived", ErrInvalid)
	}
	var body io.Reader = strings.NewReader("")
	if err == nil {
		defer func() {
			_ = f.Close()
			if err == nil {
				_ = os.Remove(file)
				if b, merr := json.Marshal(doneNote{Put: put, At: p.d.now()}); merr == nil {
					_ = os.WriteFile(file+".done", b, 0o600)
				}
			}
		}()
		fi, err := f.Stat()
		if err != nil {
			return Put{}, err
		}
		if fi.Size() != size {
			return Put{}, fmt.Errorf("%w: %d of %d bytes arrived", ErrInvalid, fi.Size(), size)
		}
		body = f
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Put{}, err
	}
	target := clean(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, davPrefix+(&url.URL{Path: target}).EscapedPath(), body)
	if err != nil {
		return Put{}, err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", authorization)
	w := &captured{header: http.Header{}}
	p.d.ServeHTTP(w, req)
	switch w.status {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
	case http.StatusForbidden:
		return Put{}, ErrForbidden
	case http.StatusNotFound, http.StatusConflict:
		return Put{}, ErrNotFound
	case http.StatusLocked:
		return Put{}, ErrLocked
	default:
		return Put{}, fmt.Errorf("drive: the upload answered HTTP %d", w.status)
	}
	if cp := w.header.Get("Fluyo-Conflict-Copy"); cp != "" {
		return Put{Path: cp, ConflictOf: target}, nil
	}
	return Put{Path: target}, nil
}

// dropStaleParts removes the parts of uploads nobody touched for partTTL.
func (d *Drive) dropStaleParts() {
	es, err := os.ReadDir(d.tmp)
	if err != nil {
		return
	}
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), "upload-") {
			continue
		}
		fi, err := e.Info()
		if err != nil || d.now().Sub(fi.ModTime()) <= partTTL {
			continue
		}
		file := filepath.Join(d.tmp, e.Name())
		// An upload busy right now (a resume after a day's pause) keeps its file and its mutex: removing
		// them under it would send its next part into an unlinked file. The next sweep gets it.
		m, ok := partLocks.Load(strings.TrimSuffix(file, ".done"))
		if !ok {
			_ = os.Remove(file)
			continue
		}
		mu := m.(*sync.Mutex)
		if !mu.TryLock() {
			continue
		}
		_ = os.Remove(file)
		if !strings.HasSuffix(file, ".done") {
			partLocks.Delete(file)
		}
		mu.Unlock()
	}
}

// captured is the answer of a request ServeHTTP served for the drive itself.
type captured struct {
	header http.Header
	status int
}

func (c *captured) Header() http.Header { return c.header }

func (c *captured) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
}

func (c *captured) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return len(b), nil
}
