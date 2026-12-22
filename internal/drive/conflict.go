package drive

import (
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// conflictCopy keeps a write that would land on a locked file without the lock's token: a PUT of
// the file, or a MOVE onto it. Such a write comes from a client that ignores locks (rclone's mount
// retries until the lock is gone and would then overwrite the file). The request is redirected to
// a new file beside the original, `name (conflict <person> <date time>).ext`, and answers 201 as a
// write of a new file does; nothing is overwritten. It returns the original's and the copy's paths.
func (d *Drive) conflictCopy(r *http.Request, s Session, name, dst string) (orig, cp string, ok bool) {
	if r.Header.Get("If") != "" {
		return "", "", false // the client names its lock: the lock system decides
	}
	var target string
	switch r.Method {
	case http.MethodPut:
		target = clean(name)
	case "MOVE":
		target = dst
	default:
		return "", "", false
	}
	if fi, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(target))); err != nil || fi.IsDir() { //nolint:gosec // G703: target is clean, so it stays under files/
		return "", "", false
	}
	locked, err := d.locks.Locked(target)
	if err != nil {
		slog.Error("drive: reading the locks", "err", err)
		return "", "", false
	}
	if !locked {
		return "", "", false
	}
	cp = d.conflictName(target, s.Name)
	if locked, err := d.locks.Locked(cp); err != nil || locked {
		return "", "", false // its folder is locked too: the write is refused as usual
	}
	u := davPrefix + (&url.URL{Path: cp}).EscapedPath()
	if r.Method == http.MethodPut {
		r.URL.Path, r.URL.RawPath = davPrefix+cp, ""
	} else {
		r.Header.Set("Destination", u)
	}
	return target, cp, true
}

// conflictName is a free name beside target for person's write: `deck (conflict ben 2026-12-09
// 21.04).pptx`, with a number added when that name is taken.
func (d *Drive) conflictName(target, person string) string {
	dir, base := path.Split(target)
	ext := path.Ext(base)
	if ext == base {
		ext = "" // a dotfile has no extension
	}
	stem := strings.TrimSuffix(base, ext)
	at := d.now().UTC().Format("2006-01-02 15.04")
	for n := 1; ; n++ {
		suffix := ""
		if n > 1 {
			suffix = " " + strconv.Itoa(n)
		}
		cp := dir + stem + " (conflict " + person + " " + at + suffix + ")" + ext
		if _, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(cp))); os.IsNotExist(err) { //nolint:gosec // G703: cp is beside a clean path, under files/
			return cp
		}
	}
}
