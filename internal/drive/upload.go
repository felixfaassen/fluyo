package drive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
// in tmp/ under a name made from the person, the path and the size. When the last part is in, the
// file goes in place as a WebDAV PUT of it would, through ServeHTTP: locks, conflict copies,
// versions and the audit log treat it the same.

// MaxPart is the most bytes one part of an upload carries.
const MaxPart = 8 << 20

// partTTL is how long the parts of an upload nobody finishes stay in tmp/.
const partTTL = 24 * time.Hour

// ErrOffset means a part starts somewhere other than where the upload stands.
var ErrOffset = errors.New("drive: the part does not start where the upload stands")

// ErrLocked means a lock refused the write and no conflict copy could take it.
var ErrLocked = errors.New("drive: locked")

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

func clientOf(ctx context.Context) string {
	if c, ok := ctx.Value(clientKey{}).(string); ok && c != "" {
		return c
	}
	return "webdav"
}

// partLocks keeps two requests from writing to the same upload at once.
var partLocks sync.Map // part file → *sync.Mutex

func (p *Person) partFile(name string, size int64) string {
	h := sha256.Sum256([]byte(p.v.s.Name + "\x00" + clean(name) + "\x00" + strconv.FormatInt(size, 10)))
	return filepath.Join(p.d.tmp, "upload-"+hex.EncodeToString(h[:16]))
}

// checkUpload reports whether the person may write a file at name.
func (p *Person) checkUpload(name string, size int64) error {
	if err := checkPath(name); err != nil {
		return err
	}
	if size < 0 {
		return fmt.Errorf("%w: a size is not negative", ErrInvalid)
	}
	if err := validName(path.Base(clean(name))); err != nil {
		return err
	}
	if !p.v.may(http.MethodPut, name) {
		return ErrForbidden
	}
	return nil
}

// Received is how many bytes of the upload of size bytes to name have arrived.
func (p *Person) Received(name string, size int64) (int64, error) {
	if err := p.checkUpload(name, size); err != nil {
		return 0, err
	}
	fi, err := os.Stat(p.partFile(name, size))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// Part adds body, which starts at offset, to the upload of size bytes to name, and returns how many
// bytes have arrived. A part cut off keeps what came; a part that does not start where the upload
// stands answers ErrOffset with where it does.
func (p *Person) Part(name string, size, offset int64, body io.Reader) (int64, error) {
	if err := p.checkUpload(name, size); err != nil {
		return 0, err
	}
	if offset < 0 || offset > size {
		return 0, fmt.Errorf("%w: the offset is outside the file", ErrInvalid)
	}
	file := p.partFile(name, size)
	m, _ := partLocks.LoadOrStore(file, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	if offset == 0 {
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
	if fi.Size() != offset {
		return fi.Size(), ErrOffset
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

// Finish puts the upload of size bytes to name in place, once every byte has arrived, as a WebDAV
// PUT with authorization (the person's own credentials) would.
func (p *Person) Finish(ctx context.Context, authorization, name string, size int64) (Put, error) {
	if err := p.checkUpload(name, size); err != nil {
		return Put{}, err
	}
	file := p.partFile(name, size)
	m, _ := partLocks.LoadOrStore(file, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer func() {
		mu.Unlock()
		partLocks.Delete(file)
	}()
	f, err := os.Open(file) //nolint:gosec // G304: the name is a hash under tmp/
	if errors.Is(err, fs.ErrNotExist) && size > 0 {
		return Put{}, fmt.Errorf("%w: nothing of this upload arrived", ErrInvalid)
	}
	var body io.Reader = strings.NewReader("")
	if err == nil {
		defer func() {
			_ = f.Close()
			_ = os.Remove(file)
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
		if fi, err := e.Info(); err == nil && d.now().Sub(fi.ModTime()) > partTTL {
			_ = os.Remove(filepath.Join(d.tmp, e.Name()))
		}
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
