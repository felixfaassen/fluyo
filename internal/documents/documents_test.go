package documents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The shape of Collabora's /hosting/discovery: one net zone, an app per MIME type or editor, and
// actions with ext and urlsrc. The contract test reads the real one.
const discovery = `<?xml version="1.0" encoding="utf-8"?>
<wopi-discovery>
  <net-zone name="external-http">
    <app favIconUrl="http://127.0.0.1:31980/browser/abc/images/x-office-document.svg" name="writer">
      <action default="true" ext="docx" name="edit" urlsrc="http://127.0.0.1:31980/browser/abc/cool.html?"/>
      <action ext="docx" name="view_comment" urlsrc="http://127.0.0.1:31980/browser/abc/cool.html?"/>
    </app>
    <app name="calc">
      <action default="true" ext="XLSX" name="edit" urlsrc="http://127.0.0.1:31980/browser/abc/cool.html?"/>
    </app>
    <app name="application/vnd.openxmlformats-officedocument.presentationml.presentation">
      <action default="true" ext="" name="edit" urlsrc="http://127.0.0.1:31980/browser/abc/cool.html?"/>
    </app>
    <app name="impress">
      <action default="true" ext="pptx" name="edit" urlsrc="http://127.0.0.1:31980/browser/abc/cool.html?"/>
    </app>
  </net-zone>
  <proof-key exponent="AQAB" modulus="xyz" value="abc"/>
</wopi-discovery>`

func TestDiscovery(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(discovery))
	}))
	defer srv.Close()
	d, err := New(srv.URL+"/", srv.Client()).Discovery(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if path != "/hosting/discovery" {
		t.Errorf("fetched %s", path)
	}
	for _, ext := range []string{"docx", "xlsx", "PPTX"} {
		if u, ok := d.URL(ext, "edit"); !ok || !strings.HasPrefix(u, "http://127.0.0.1:31980/browser/") {
			t.Errorf("edit %s: %q %v", ext, u, ok)
		}
	}
	if _, ok := d.URL("docx", "view_comment"); !ok {
		t.Error("view_comment for docx missing")
	}
	if _, ok := d.URL("pdf", "edit"); ok {
		t.Error("pdf edit found")
	}
}

func TestDiscoveryFails(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"status":     func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusBadGateway) },
		"not xml":    func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html")) },
		"no actions": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<wopi-discovery/>")) },
	} {
		srv := httptest.NewServer(h)
		if _, err := New(srv.URL, srv.Client()).Discovery(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
		srv.Close()
	}
}

// An empty URL is browser editing off.
func TestNewEmpty(t *testing.T) {
	if New(" ", nil) != nil {
		t.Error("empty URL gave a Collabora")
	}
}

// TestEditor: the edit address per type from one discovery kept for an hour, the origin the
// browser frames, and a Collabora that is down asked again only after a while.
func TestEditor(t *testing.T) {
	calls, down := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if down {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(discovery))
	}))
	defer srv.Close()
	c := New(srv.URL, srv.Client())
	ctx := context.Background()
	if u, ok, err := c.Editor(ctx, "docx"); err != nil || !ok || u != "http://127.0.0.1:31980/browser/abc/cool.html?" {
		t.Fatalf("docx: %q %v %v", u, ok, err)
	}
	if _, ok, err := c.Editor(ctx, "mpp"); err != nil || ok {
		t.Fatalf("mpp: %v %v", ok, err)
	}
	if o := c.Origin(ctx); o != "http://127.0.0.1:31980" {
		t.Fatalf("origin %q", o)
	}
	if calls != 1 {
		t.Fatalf("%d discovery reads, want 1", calls)
	}

	d := New(srv.URL, srv.Client())
	down = true
	if _, _, err := d.Editor(ctx, "docx"); err == nil {
		t.Fatal("no error from a Collabora that is down")
	}
	if o := d.Origin(ctx); o != "" {
		t.Fatalf("origin while down: %q", o)
	}
	if calls != 2 {
		t.Fatalf("%d discovery reads, want the failure kept", calls)
	}
}
