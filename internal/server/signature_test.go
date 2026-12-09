package server

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/felixfaassen/fluyo/internal/audit"
)

// Stalwart's introspection names a person by their login name (felix), so --admins takes that name;
// an email address does not match it.
func TestIsAdminByLoginName(t *testing.T) {
	c := Config{Admins: []string{"felix", "Noor"}}
	for user, want := range map[string]bool{"felix": true, "Felix": true, "noor": true, "felix@fluyo.test": false, "bob": false, "": false} {
		if got := c.isAdmin(user); got != want {
			t.Errorf("isAdmin(%q) = %v, want %v", user, got, want)
		}
	}
}

func TestSignature(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(t.TempDir(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	c.Admins = []string{"Bob@x.test"}
	get := func(tok string) (s struct {
		Template, Name, AccountName, Role, Phone, Email, Signature string
		Admin                                                      bool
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

	// The name is stored as typed: empty stays empty, so a later rename of the identity reaches the
	// signature, and a typed name wins over it.
	if s := get("alice"); s.Name != "" || s.AccountName != "Noor Bakker" {
		t.Errorf("stored name: %+v", s)
	}
	f.name = "Noor de Vries"
	if s := get("alice"); s.Signature != "Noor de Vries\nConsultant · Bakker Advies" || s.Name != "" {
		t.Errorf("after the rename: %+v", s)
	}
	call(c, "POST", "/api/v1/mail/messages", "alice", `{"to":[{"email":"femke@x.test"}],"text":"Hi"}`, nil)
	if got := f.signed[len(f.signed)-1]; got != "Noor de Vries\nConsultant · Bakker Advies" {
		t.Errorf("sent after the rename: %q", got)
	}
	call(c, "PUT", "/api/v1/settings/signature", "alice", `{"name":"N. Bakker","role":"Consultant","phone":""}`, nil)
	if s := get("alice"); s.Name != "N. Bakker" || s.Signature != "N. Bakker\nConsultant · Bakker Advies" {
		t.Errorf("typed name: %+v", s)
	}

	// Both the refused and the accepted change are in the audit log.
	all, err := c.Log.Entries(func(e audit.Entry) bool { return e.Operation == "set-signature-template" })
	if err != nil || len(all) != 3 || all[0].Actor != "bob@x.test" || all[2].Actor != "alice@x.test" || all[2].Status != 403 {
		t.Errorf("audit: %+v %v", all, err)
	}
}

// TestSignatureWhen: each person sets whether new messages and replies get the signature, and one
// message can go without it, or with it, through signature.
func TestSignatureWhen(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(t.TempDir(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	c.Admins = []string{"Bob@x.test"}
	call(c, "PUT", "/api/v1/settings/signature/template", "tok", `{"template":"{name}"}`, nil)
	send := func(path, body string) string {
		if rec := call(c, "POST", path, "alice", body, nil); rec.Code != 201 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return f.signed[len(f.signed)-1]
	}
	const msg, reply = "/api/v1/mail/messages", "/api/v1/mail/messages/m1/reply"

	// Both on by default.
	var s struct{ AddToNew, AddToReplies bool }
	_ = json.Unmarshal(call(c, "GET", "/api/v1/settings/signature", "alice", "", nil).Body.Bytes(), &s)
	if !s.AddToNew || !s.AddToReplies || send(msg, `{"to":[{"email":"f@x.test"}]}`) == "" || send(reply, `{}`) == "" {
		t.Fatalf("defaults: %+v", s)
	}

	// Replies without it: a reply and a forward go unsigned, a new message keeps it; the fields stay.
	if rec := call(c, "PUT", "/api/v1/settings/signature", "alice", `{"name":"","role":"Consultant","phone":"","addToReplies":false}`, nil); rec.Code != 200 {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if send(reply, `{}`) != "" || send("/api/v1/mail/messages/m1/forward", `{"to":[{"email":"i@x.test"}]}`) != "" {
		t.Error("reply or forward signed with replies off")
	}
	if send(msg, `{"to":[{"email":"f@x.test"}]}`) == "" {
		t.Error("new message unsigned")
	}
	// The choice for one message wins over the setting, both ways.
	if send(reply, `{"signature":true}`) == "" {
		t.Error("signature:true on a reply was not signed")
	}
	if send(msg, `{"to":[{"email":"f@x.test"}],"signature":false}`) != "" {
		t.Error("signature:false on a new message was signed")
	}
	// A request without the two keeps them.
	call(c, "PUT", "/api/v1/settings/signature", "alice", `{"name":"","role":"","phone":""}`, nil)
	if !c.setting("alice@x.test").NoSignReplies {
		t.Error("addToReplies reset by a request without it")
	}
}
