package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/mail"
)

var gif = append([]byte("GIF89a\x01\x00\x01\x00"), make([]byte, 40)...)

// pictureHost serves a picture, one too large, an SVG and a missing one over TLS on 127.0.0.1.
func pictureHost(t *testing.T) *httptest.Server {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/light.gif":
			_, _ = w.Write(gif)
		case "/huge.gif":
			big := append(append([]byte{}, gif...), make([]byte, 2<<20)...)
			w.Header().Set("Content-Length", strconv.Itoa(len(big)))
			_, _ = w.Write(big)
		case "/logo.svg":
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

// trusting lets pictureClient reach ts, as the public picture hosts of a real signature.
func trusting(t *testing.T, ts *httptest.Server) {
	old := pictureClient
	pictureClient = ts.Client()
	t.Cleanup(func() { pictureClient = old })
}

func TestFetchPicture(t *testing.T) {
	ts := pictureHost(t)
	trusting(t, ts)
	ctx := context.Background()
	if data, typ, problem := fetchPicture(ctx, ts.URL+"/light.gif"); problem != "" || typ != "image/gif" || !bytes.Equal(data, gif) {
		t.Errorf("light: %q %q", typ, problem)
	}
	for path, want := range map[string]string{
		"/huge.gif": "it is 2.0 MB, and a picture can be 1 MB at most",
		"/logo.svg": "it is not a PNG, JPG or GIF picture",
		"/gone.gif": "it did not load (HTTP 404)",
	} {
		if _, _, problem := fetchPicture(ctx, ts.URL+path); problem != want {
			t.Errorf("%s: %q", path, problem)
		}
	}
	if _, _, problem := fetchPicture(ctx, strings.Replace(ts.URL, "https:", "http:", 1)+"/light.gif"); !strings.Contains(problem, "only pictures on https") {
		t.Errorf("http: %q", problem)
	}
}

// The real client refuses an address inside the network: 127.0.0.1 here, Stalwart in a cluster.
func TestFetchPictureRefusesInside(t *testing.T) {
	ts := pictureHost(t)
	if _, _, problem := fetchPicture(context.Background(), ts.URL+"/light.gif"); problem != "its address is inside the network" {
		t.Errorf("loopback: %q", problem)
	}
	for _, a := range []string{"10.43.0.10:443", "192.168.1.1:443", "169.254.169.254:443", "100.64.0.1:443", "[::1]:443", "[fd00::1]:443"} {
		if publicOnly("tcp", a, nil) == nil {
			t.Errorf("%s allowed", a)
		}
	}
	if err := publicOnly("tcp", "93.184.216.34:443", nil); err != nil {
		t.Errorf("public address refused: %v", err)
	}
}

// Saving code keeps a copy of each picture, serves it, and sends it inside the mail.
func TestHTMLSignaturePictures(t *testing.T) {
	ts := pictureHost(t)
	trusting(t, ts)
	f := &fake{}
	c := config(t, f)
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(t.TempDir(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	c.Admins = []string{"Bob@x.test"}
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	code := `<img class="light" src="` + ts.URL + `/light.gif" width="240" alt="Bakker"><img src="` + png + `" alt="badge">` +
		`<img src="` + ts.URL + `/huge.gif"><b>{name}</b>`
	body, _ := json.Marshal(mail.HTMLSignature{Mode: "code", Code: code})
	rec := call(c, "PUT", "/api/v1/settings/signature/html", "tok", string(body), nil)
	var o struct {
		HTML          mail.HTMLSignature
		SignatureHTML string
		Removed       []string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &o)
	ids := mail.PictureIDs(o.HTML.Code)
	if rec.Code != 200 || len(ids) != 2 || strings.Contains(o.HTML.Code, ts.URL) || strings.Contains(o.HTML.Code, "data:") {
		t.Fatalf("saved: %d %s", rec.Code, rec.Body)
	}
	if len(o.Removed) != 1 || !strings.HasPrefix(o.Removed[0], "a picture from 127.0.0.1: it is 2.0 MB") {
		t.Errorf("removed: %q", o.Removed)
	}
	if !strings.Contains(o.SignatureHTML, `src="http://example.com/signature/picture/`+ids[0]+`"`) || !strings.Contains(o.SignatureHTML, `class="light"`) {
		t.Errorf("web html: %s", o.SignatureHTML)
	}
	if r := call(c, "GET", "/signature/picture/"+ids[0], "", "", nil); r.Code != 200 || r.Header().Get("Content-Type") != "image/gif" || !bytes.Equal(r.Body.Bytes(), gif) {
		t.Errorf("served: %d %v", r.Code, r.Header())
	}
	if r := call(c, "GET", "/signature/picture/000000000000000000000000", "", "", nil); r.Code != 404 {
		t.Errorf("unknown picture: %d", r.Code)
	}

	if rec := call(c, "POST", "/api/v1/mail/messages", "alice", `{"to":[{"email":"femke@x.test"}],"text":"Hi"}`, nil); rec.Code != 201 {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	h := f.html[len(f.html)-1]
	if !strings.Contains(h, `src="cid:`+ids[0]+`@fluyo"`) || !strings.Contains(h, `src="cid:`+ids[1]+`@fluyo"`) || !f.logos[len(f.logos)-1] {
		t.Errorf("sent: %s", h)
	}

	// Saving again without a picture drops its copy.
	body, _ = json.Marshal(mail.HTMLSignature{Mode: "code", Code: `<b>{name}</b>`})
	call(c, "PUT", "/api/v1/settings/signature/html", "tok", string(body), nil)
	if len(c.setting(audit.Org).Pictures) != 0 {
		t.Errorf("pictures kept: %d", len(c.setting(audit.Org).Pictures))
	}
}
