package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// fakeAppPasswords answers x:AppPassword/get and /set as Stalwart does: the secret only in the
// created answer, a destroy of an unknown id as notDestroyed notFound, and "forbidden" for a token
// without the security scope.
type fakeAppPasswords struct {
	list      []map[string]any
	forbidden bool
	calls     []string
	created   map[string]any // the last object created
}

func (f *fakeAppPasswords) serve(t *testing.T) *Mail {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"apiUrl": srv.URL + "/api",
				"primaryAccounts": map[string]string{"urn:ietf:params:jmap:mail": "a"},
				"accounts":        map[string]any{"a": map[string]any{"name": "noor@example.nl", "isPersonal": true}}})
			return
		}
		var req struct{ MethodCalls [][3]json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		var name string
		var args map[string]any
		_ = json.Unmarshal(req.MethodCalls[0][0], &name)
		_ = json.Unmarshal(req.MethodCalls[0][1], &args)
		f.calls = append(f.calls, name)
		var res any
		switch {
		case f.forbidden:
			name, res = "error", map[string]any{"type": "forbidden"}
		case name == "x:AppPassword/get":
			res = map[string]any{"list": f.list}
		case name == "x:AppPassword/set" && args["create"] != nil:
			f.created = args["create"].(map[string]any)["a"].(map[string]any)
			d := f.created["description"]
			f.list = append(f.list, map[string]any{"id": "new", "description": d, "createdAt": "2026-12-22T10:00:00Z"})
			res = map[string]any{"created": map[string]any{"a": map[string]any{"id": "new", "secret": "app_s3cret", "createdAt": "2026-12-22T10:00:00Z"}}}
		case name == "x:AppPassword/set":
			id := args["destroy"].([]any)[0].(string)
			for i, p := range f.list {
				if p["id"] == id {
					f.list = append(f.list[:i], f.list[i+1:]...)
					res = map[string]any{"destroyed": []string{id}}
				}
			}
			if res == nil {
				res = map[string]any{"notDestroyed": map[string]any{id: map[string]any{"type": "notFound"}}}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": []any{[]any{name, res, "0"}}})
	}))
	t.Cleanup(srv.Close)
	return New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"})
}

func TestAppPasswords(t *testing.T) {
	ctx := context.Background()
	f := &fakeAppPasswords{list: []map[string]any{
		{"id": "b", "description": "Office on the laptop", "createdAt": "2026-12-20T09:00:00Z"},
		{"id": "a", "description": "Phone (DAVx5)", "createdAt": "2026-12-01T09:00:00Z", "expiresAt": "2027-12-01T09:00:00Z"},
	}}
	m := f.serve(t)
	ps, err := m.AppPasswords(ctx)
	if err != nil || len(ps) != 2 || ps[0].ID != "a" || ps[0].Device != "Phone (DAVx5)" || ps[0].Expires == nil || ps[1].Expires != nil {
		t.Fatalf("list, oldest first: %+v %v", ps, err)
	}

	// One per device: the same name again, case and spaces ignored, is refused without a create.
	f.calls = nil
	if _, _, err := m.CreateAppPassword(ctx, "  office ON the laptop "); !errors.Is(err, ErrDeviceTaken) || strings.Join(f.calls, ",") != "x:AppPassword/get" {
		t.Fatalf("second app password for a device: %v, calls %v", err, f.calls)
	}
	for _, bad := range []string{"", "  ", "two\nlines", strings.Repeat("x", MaxDeviceName+1)} {
		if _, _, err := m.CreateAppPassword(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("device %q: %v", bad, err)
		}
	}
	p, secret, err := m.CreateAppPassword(ctx, " Windows desktop ")
	if err != nil || secret != "app_s3cret" || p.ID != "new" || p.Device != "Windows desktop" || p.Created.IsZero() {
		t.Fatalf("create: %+v %q %v", p, secret, err)
	}

	// Only what the token's scopes cover: Stalwart refuses to grant the account's every permission.
	perms, _ := f.created["permissions"].(map[string]any)
	set, _ := perms["permissions"].(map[string]any)
	if perms["@type"] != "Replace" || set["authenticate"] != true || set["imapAuthenticate"] != true || set["jmapFileNodeCreate"] != nil {
		t.Errorf("permissions of the app password: %v", perms)
	}

	if err := m.DeleteAppPassword(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteAppPassword(ctx, "b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoke twice: %v", err)
	}

	// A token without Stalwart's security scope (the CLI's stored token, an agent's) is refused.
	f.forbidden = true
	if _, err := m.AppPasswords(ctx); !errors.Is(err, ErrForbidden) {
		t.Errorf("list without the scope: %v", err)
	}
	if _, _, err := m.CreateAppPassword(ctx, "x"); !errors.Is(err, ErrForbidden) {
		t.Errorf("create without the scope: %v", err)
	}
	if err := m.DeleteAppPassword(ctx, "a"); !errors.Is(err, ErrForbidden) {
		t.Errorf("revoke without the scope: %v", err)
	}
}

// TestAppPasswordPermissionsInScope: every right an app password gets is sign-in, mail, calendars or
// contacts. A permission of Stalwart's file storage, settings, credentials or AI fails here.
func TestAppPasswordPermissionsInScope(t *testing.T) {
	exact := []string{"authenticate", "emailSend", "emailReceive", "jmapCoreEcho"}
	prefixes := []string{"imap", "pop3", "sieve", "davCal", "davCard", "davPrincipal", "davSyncCollection", "davExpandProperty",
		"calendarScheduling", "jmapEmail", "jmapMailbox", "jmapThread", "jmapSearchSnippet", "jmapIdentity", "jmapVacationResponse",
		"jmapSieveScript", "jmapCalendar", "jmapParticipantIdentity", "jmapContactCard", "jmapAddressBook", "jmapPrincipal",
		"jmapBlob", "jmapQuota", "jmapPushSubscription"}
	seen := map[string]bool{}
	for _, p := range appPasswordPermissions {
		if seen[p] {
			t.Errorf("%s twice", p)
		}
		seen[p] = true
		if slices.Contains(exact, p) || slices.ContainsFunc(prefixes, func(x string) bool { return strings.HasPrefix(p, x) }) {
			continue
		}
		t.Errorf("app passwords get %s, outside sign-in, mail, calendars and contacts", p)
	}
	if !seen["authenticate"] {
		t.Error("an app password that cannot sign in")
	}
}
