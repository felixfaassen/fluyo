package server

import (
	"net/http"
	"testing"
)

// Opening documents: each kind asks until an admin sets a default; a person's own choice wins over
// the default until the admin stops people choosing, and comes back when choosing is on again.
func TestOpening(t *testing.T) {
	c, _, _ := webBooking(t)
	c.Admins = []string{"Bob@x.test"}

	o := decode[Opening](t, call(c, "GET", "/api/v1/settings/opening", "alice", "", nil).Body.Bytes())
	if o.Word.How != "ask" || o.Excel.How != "ask" || o.PowerPoint.How != "ask" || !o.Choose || o.Editor || o.Word.At != nil {
		t.Fatalf("before any choice: %+v", o)
	}

	// Only an admin reads or sets the default.
	for _, r := range []struct{ method, body string }{{"GET", ""}, {"PUT", `{"word":"browser","excel":"desktop","powerpoint":"browser","choose":true}`}} {
		if rec := call(c, r.method, "/api/v1/admin/documents", "alice", r.body, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s as alice: %d %s", r.method, rec.Code, rec.Body)
		}
	}
	rec := call(c, "PUT", "/api/v1/admin/documents", "tok", `{"word":"browser","excel":"desktop","powerpoint":"browser","choose":true}`, nil)
	if rec.Code != 200 {
		t.Fatalf("admin sets the default: %d %s", rec.Code, rec.Body)
	}
	if a := decode[OrgOpening](t, rec.Body.Bytes()); a.Word != "browser" || a.Excel != "desktop" || !a.Choose || a.SetBy != "bob@x.test" || a.Chosen != 0 {
		t.Fatalf("the default as set: %+v", a)
	}
	if rec := call(c, "PUT", "/api/v1/admin/documents", "tok", `{"word":"somewhere","excel":"desktop","powerpoint":"browser","choose":true}`, nil); rec.Code != 422 {
		t.Fatalf("an unknown way to open: %d", rec.Code)
	}

	// Alice picks her own for Word; Excel stays the default.
	rec = call(c, "PUT", "/api/v1/settings/opening", "alice", `{"kind":"word","how":"desktop"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("alice chooses: %d %s", rec.Code, rec.Body)
	}
	o = decode[Opening](t, rec.Body.Bytes())
	if o.Word.How != "desktop" || !o.Word.Own || o.Word.Default != "browser" || o.Excel.How != "desktop" || o.Excel.Own || o.Word.At == nil || o.SetBy != "bob@x.test" {
		t.Fatalf("alice's choice: %+v", o)
	}
	if a := decode[OrgOpening](t, call(c, "GET", "/api/v1/admin/documents", "tok", "", nil).Body.Bytes()); a.Chosen != 1 {
		t.Fatalf("people who chose: %+v", a)
	}

	// The admin stops people choosing: everyone follows the default, and alice may not choose.
	if rec := call(c, "PUT", "/api/v1/admin/documents", "tok", `{"word":"browser","excel":"desktop","powerpoint":"browser","choose":false}`, nil); rec.Code != 200 {
		t.Fatalf("choose off: %d %s", rec.Code, rec.Body)
	}
	if o := decode[Opening](t, call(c, "GET", "/api/v1/settings/opening", "alice", "", nil).Body.Bytes()); o.Choose || o.Word.How != "browser" || o.Word.Own {
		t.Fatalf("with choose off: %+v", o)
	}
	if rec := call(c, "PUT", "/api/v1/settings/opening", "alice", `{"kind":"excel","how":"browser"}`, nil); rec.Code != http.StatusConflict {
		t.Fatalf("a choice while choose is off: %d", rec.Code)
	}

	// Choosing on again gives alice her choice back; an empty how goes back to the default.
	if rec := call(c, "PUT", "/api/v1/admin/documents", "tok", `{"word":"browser","excel":"desktop","powerpoint":"browser","choose":true}`, nil); rec.Code != 200 {
		t.Fatalf("choose on: %d", rec.Code)
	}
	if o := decode[Opening](t, call(c, "GET", "/api/v1/settings/opening", "alice", "", nil).Body.Bytes()); o.Word.How != "desktop" || !o.Word.Own {
		t.Fatalf("alice's choice back: %+v", o)
	}
	o = decode[Opening](t, call(c, "PUT", "/api/v1/settings/opening", "alice", `{"kind":"word","how":""}`, nil).Body.Bytes())
	if o.Word.How != "browser" || o.Word.Own {
		t.Fatalf("back to the default: %+v", o)
	}
	if rec := call(c, "PUT", "/api/v1/settings/opening", "alice", `{"kind":"visio","how":"browser"}`, nil); rec.Code != 422 {
		t.Fatalf("an unknown kind: %d", rec.Code)
	}
}
