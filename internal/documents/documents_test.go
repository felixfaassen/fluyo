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
