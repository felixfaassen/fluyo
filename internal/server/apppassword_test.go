package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/mail"
)

func (f *fake) AppPasswords(context.Context) ([]mail.AppPassword, error) {
	f.calls = append(f.calls, "AppPasswords")
	return []mail.AppPassword{{ID: "p1", Device: "Phone", Created: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}}, f.err
}

func (f *fake) CreateAppPassword(_ context.Context, device string) (mail.AppPassword, string, error) {
	f.calls = append(f.calls, "CreateAppPassword "+device)
	if f.err != nil {
		return mail.AppPassword{}, "", f.err
	}
	if device == "Phone" {
		return mail.AppPassword{}, "", mail.ErrDeviceTaken
	}
	return mail.AppPassword{ID: "p2", Device: device, Created: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)}, "app_s3cret", nil
}

func (f *fake) DeleteAppPassword(_ context.Context, id string) error {
	f.calls = append(f.calls, "DeleteAppPassword "+id)
	if f.err == nil && id != "p1" {
		return mail.ErrNotFound
	}
	return f.err
}

func TestAppPasswordOperations(t *testing.T) {
	f := &fake{}
	c := config(t, f)

	rec := call(c, "GET", "/api/v1/app-passwords", "tok", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"device":"Phone"`) || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	rec = call(c, "POST", "/api/v1/app-passwords", "tok", `{"device":"Office on the laptop"}`, nil)
	var made NewAppPassword
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &made) != nil || made.Secret != "app_s3cret" || made.User != "bob@x.test" ||
		made.ID != "p2" || made.Device != "Office on the laptop" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	e := entries(t, c)[0]
	if e.Operation != "create-app-password" || strings.Join(e.Targets, ",") != "Office on the laptop" || e.Status != 201 {
		t.Errorf("audit entry: %+v", e)
	}
	// The password is in the answer only: never in the audit log.
	if b, err := json.Marshal(entries(t, c)); err != nil || strings.Contains(string(b), "app_s3cret") {
		t.Fatalf("the audit log holds the secret: %s %v", b, err)
	}

	for _, x := range []struct {
		name, method, path, body string
		err                      error
		status                   int
	}{
		{"one per device", "POST", "/api/v1/app-passwords", `{"device":"Phone"}`, nil, 409},
		{"no device", "POST", "/api/v1/app-passwords", `{"device":""}`, nil, 422},
		{"revoke", "DELETE", "/api/v1/app-passwords/p1", "", nil, 204},
		{"revoke an unknown id", "DELETE", "/api/v1/app-passwords/nope", "", nil, 404},
		{"a token without the security scope lists", "GET", "/api/v1/app-passwords", "", mail.ErrForbidden, 403},
		{"… makes", "POST", "/api/v1/app-passwords", `{"device":"Tablet"}`, mail.ErrForbidden, 403},
		{"… revokes", "DELETE", "/api/v1/app-passwords/p1", "", mail.ErrForbidden, 403},
	} {
		f.err = x.err
		if rec := call(c, x.method, x.path, "tok", x.body, nil); rec.Code != x.status {
			t.Errorf("%s: %d %s", x.name, rec.Code, rec.Body)
		}
	}
}
