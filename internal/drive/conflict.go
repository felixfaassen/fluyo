package drive

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// conflictCopy keeps a write that would land on a locked file without the lock's token: a PUT of
// the file, or a MOVE onto it. Such a write comes from a client that ignores locks (rclone's mount
// retries until the lock is gone and would then overwrite the file). The request is redirected to
// a new file beside the original, `name (conflict <person> <date time> UTC).ext`, and answers 201 as a
// write of a new file does; nothing is overwritten. It returns the original's and the copy's paths.
// A file the editor in the browser holds gets no copy: the write is refused with 423, so Word and
// the browser never write the same document at once.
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
	x, locked, err := d.locks.holder(target)
	if err != nil {
		slog.Error("drive: reading the locks", "err", err)
		return "", "", false
	}
	if !locked || x.WOPI != "" {
		return "", "", false // the editor in the browser holds it: the write is refused with 423
	}
	cp, ok = d.conflictName(target, s.Name)
	if !ok {
		return "", "", false // the write is refused as usual
	}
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

// maxConflicts bounds the numbers conflictName tries beside one file in one minute.
const maxConflicts = 100

// conflictName is a free name beside target for person's write: `deck (conflict ben@example.com
// 2026-12-09 21.04 UTC).pptx`, with a number added when that name is taken. The stem is shortened so
// the name fits in 255 bytes. It reports false when no name is free, or when the file system
// cannot say whether one is: the write is then refused as any write onto a locked file is.
func (d *Drive) conflictName(target, person string) (string, bool) {
	dir, base := path.Split(target)
	ext := path.Ext(base)
	if ext == base {
		ext = "" // a dotfile has no extension
	}
	stem := strings.TrimSuffix(base, ext)
	at := d.now().UTC().Format("2006-01-02 15.04") + " UTC"
	for n := 1; n <= maxConflicts; n++ {
		tail := " (conflict " + person + " " + at
		if n > 1 {
			tail += " " + strconv.Itoa(n)
		}
		tail += ")" + ext
		if len(tail) >= maxName {
			return "", false
		}
		cp := dir + cut(stem, maxName-len(tail)) + tail
		_, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(cp))) //nolint:gosec // G703: cp is beside a clean path, under files/
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return cp, true
		case err != nil:
			slog.Error("drive: a name for the conflict copy", "err", err)
			return "", false
		}
	}
	return "", false
}

// maxName is the longest file name, in bytes, that the drive's file systems store.
const maxName = 255

// cut shortens s to at most n bytes without splitting a character.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
