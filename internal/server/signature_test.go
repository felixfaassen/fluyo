package server

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/felixfaassen/fluyo/internal/audit"
)

func TestSignature(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(t.TempDir(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	c.Admins = []string{"Bob@x.test"}
	get := func(tok string) (s struct {
		Template, Name, Role, Phone, Email, Signature string
		Admin                                         bool
	}) {
		rec := call(c, "GET", "/api/v1/settings/signature", tok, "", nil)
		if rec.Code != 200 {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &s)
		return s
	}

	// Without a template nothing is signed.
	call(c, "POST", "/api/v1/mail/messages", "alice", `{"to":[{"email":"femke@x.test"}],"text":"Hi"}`, nil)
	if f.signed[0] != "" {
		t.Errorf("signed without a template: %q", f.signed[0])
	}

	// A person who is not an admin may not set the template, and nothing changes.
	body := `{"template":"{name}\n{role} · Bakker Advies\n{phone}"}`
	if rec := call(c, "PUT", "/api/v1/settings/signature/template", "alice", body, nil); rec.Code != 403 {
		t.Fatalf("non-admin: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "PUT", "/api/v1/settings/signature/template", "tok", `{"template":"{fax}"}`, nil); rec.Code != 400 {
		t.Errorf("unknown field: %d", rec.Code)
	}
	if rec := call(c, "PUT", "/api/v1/settings/signature/template", "tok", body, nil); rec.Code != 200 {
		t.Fatalf("admin: %d %s", rec.Code, rec.Body)
	}
	if s := get("alice"); s.Admin || s.Signature != "Noor Bakker" || s.Email != "noor@example.nl" {
		t.Errorf("alice before filling in: %+v", s)
	}

	// Alice fills in her role; her phone stays empty, so its line drops out.
	if rec := call(c, "PUT", "/api/v1/settings/signature", "alice", `{"name":"","role":"Consultant","phone":""}`, nil); rec.Code != 200 {
		t.Fatalf("fields: %d %s", rec.Code, rec.Body)
	}
	want := "Noor Bakker\nConsultant · Bakker Advies"
	if s := get("alice"); s.Signature != want || !get("tok").Admin {
		t.Errorf("alice after: %+v", s)
	}
	for _, r := range []struct{ path, body string }{
		{"/api/v1/mail/messages", `{"to":[{"email":"femke@x.test"}],"text":"Hi"}`},
		{"/api/v1/mail/messages/m1/reply", `{"text":"Thanks"}`},
		{"/api/v1/mail/messages/m1/forward", `{"to":[{"email":"ines@x.test"}]}`},
	} {
		if rec := call(c, "POST", r.path, "alice", r.body, nil); rec.Code != 201 {
			t.Fatalf("%s: %d %s", r.path, rec.Code, rec.Body)
		}
	}
	if got := f.signed[1:]; !slices.Equal(got, []string{want, want, want}) {
		t.Errorf("signed %q", got)
	}

	// Both the refused and the accepted change are in the audit log.
	all, err := c.Log.Entries(func(e audit.Entry) bool { return e.Operation == "set-signature-template" })
	if err != nil || len(all) != 3 || all[0].Actor != "bob@x.test" || all[2].Actor != "alice@x.test" || all[2].Status != 403 {
		t.Errorf("audit: %+v %v", all, err)
	}
}
