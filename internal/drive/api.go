package drive

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func contextWith(ctx context.Context, b *bodyState) context.Context {
	return context.WithValue(ctx, bodyKey{}, b)
}

// Entry is one item of a folder listing.
type Entry struct {
	Name     string    `json:"name"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// api serves the prototype's JSON routes:
//
//	GET /api/v1/drive/list?path=/Team/a        the folder's entries
//	GET /api/v1/drive/search?q=report&limit=50 paths whose name contains q
//	GET /api/v1/drive/versions?path=/Team/a.docx
//	GET /api/v1/drive/version?path=/Team/a.docx&id=<id>  the content of one version
//
// shortcut: plain handlers outside the OpenAPI document; the drive feature moves them into huma.
func (d *Drive) api(w http.ResponseWriter, r *http.Request, allowed map[string]bool) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	if strings.ContainsRune(q.Get("path"), 0) {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	name := clean(q.Get("path"))
	route := r.URL.Path[len(apiPrefix):]
	rootList := route == "list" && name == "/" // lists only the folders the user may open
	if route != "search" && !allowed[top(name)] && !rootList {
		http.Error(w, "no access to this folder", http.StatusForbidden)
		return
	}
	switch route {
	case "list":
		es, err := os.ReadDir(filepath.Join(d.files, filepath.FromSlash(name)))
		if errors.Is(err, syscall.ENOTDIR) {
			http.Error(w, "not a folder", http.StatusNotFound)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		out := make([]Entry, 0, len(es))
		for _, e := range es {
			if name == "/" && !allowed[e.Name()] {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue // removed while listing
			}
			out = append(out, Entry{Name: e.Name(), Dir: e.IsDir(), Size: fi.Size(), Modified: fi.ModTime().UTC()})
		}
		writeJSON(w, out)
	case "search":
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 500 {
			limit = 50
		}
		if q.Get("q") == "" {
			http.Error(w, "q is required", http.StatusBadRequest)
			return
		}
		out, err := d.index.search(q.Get("q"), allowed, limit)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, out)
	case "versions":
		out, err := d.Versions(name)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, out)
	case "version":
		f, err := d.openVersion(name, q.Get("id"))
		if err != nil {
			fail(w, err)
			return
		}
		defer func() { _ = f.Close() }()
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.Copy(w, f)
	default:
		http.NotFound(w, r)
	}
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	slog.Error("drive: api", "err", err)
	http.Error(w, "drive error", http.StatusInternalServerError)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
