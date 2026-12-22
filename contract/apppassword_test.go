//go:build contract

package contract

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// TestAppPasswordContract proves app passwords against the deployed `fluyo serve` and Stalwart:
// the CLI's token may not manage them, a sign-in with the security scope makes one, the drive
// takes the user name and password it answers with over Basic, a second one for the same device
// is refused, and a revoked one stops opening the drive.
func TestAppPasswordContract(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	name := "apct-" + randHex(3)
	pw := createAccount(t, hc, adminAuth(t), name)
	cliTok, _ := login(t, hc, name, pw, "")
	secTok, _ := loginScope(t, hc, name, pw, "", oidc.WebScopes)

	call(t, cliTok, nil, "GET", "/api/v1/app-passwords", nil, 403, nil)
	call(t, cliTok, nil, "POST", "/api/v1/app-passwords", map[string]string{"device": "Contract laptop"}, 403, nil)
	t.Log("OK the CLI's token may not manage app passwords")

	// The mail layer against Stalwart itself, so a refusal shows Stalwart's own error type.
	ctx := context.Background()
	jc := &jmap.Client{HTTP: hc, Server: base, Token: secTok}
	if raw, err := jc.Call(ctx, jmap.Invocation{"x:AppPassword/get", map[string]any{}, "0"}); err != nil {
		t.Fatalf("x:AppPassword/get: %v", err)
	} else {
		t.Logf("x:AppPassword/get answers %s", raw[0])
	}
	m := mail.New(jc)
	if _, err := m.AppPasswords(ctx); err != nil {
		t.Fatalf("list through the mail layer: %v", err)
	}
	p, secret, err := m.CreateAppPassword(ctx, "Contract probe")
	if err != nil {
		raw, _ := jc.Call(ctx, jmap.Invocation{"x:AppPassword/set", map[string]any{"create": map[string]any{"a": map[string]any{"description": "Contract raw"}}}, "0"})
		t.Fatalf("create through the mail layer: %v; a raw create answers %s", err, raw)
	}
	if secret == "" {
		t.Fatal("no secret")
	}
	if err := m.DeleteAppPassword(ctx, p.ID); err != nil {
		t.Fatalf("revoke through the mail layer: %v", err)
	}
	t.Log("OK the mail layer lists, makes and revokes app passwords on Stalwart")

	var made struct{ ID, Device, User, Secret string }
	call(t, secTok, nil, "POST", "/api/v1/app-passwords", map[string]string{"device": "Contract laptop"}, 201, &made)
	if made.ID == "" || made.Secret == "" || made.Device != "Contract laptop" {
		t.Fatalf("made %+v", made)
	}
	t.Logf("OK made app password %s for user name %s", made.ID, made.User)

	propfind := func() int {
		t.Helper()
		r, _ := http.NewRequest("PROPFIND", apiBase+"/dav/drive/", nil)
		r.SetBasicAuth(made.User, made.Secret)
		r.Header.Set("Depth", "1")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := propfind(); code != http.StatusMultiStatus {
		t.Fatalf("the drive with the app password over Basic: HTTP %d", code)
	}
	t.Log("OK the drive takes the user name and app password over Basic")

	call(t, secTok, nil, "POST", "/api/v1/app-passwords", map[string]string{"device": "contract LAPTOP"}, 409, nil)
	var list struct {
		Items []struct{ ID, Device string }
	}
	call(t, secTok, nil, "GET", "/api/v1/app-passwords", nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].ID != made.ID {
		t.Fatalf("list %+v", list.Items)
	}
	t.Log("OK one app password per device, and the list shows it")

	call(t, secTok, nil, "DELETE", "/api/v1/app-passwords/"+made.ID, nil, 204, nil)
	call(t, secTok, nil, "DELETE", "/api/v1/app-passwords/"+made.ID, nil, 404, nil)
	// The drive caches a sign-in for 30 seconds.
	deadline := time.Now().Add(45 * time.Second)
	for code := propfind(); code != http.StatusUnauthorized; code = propfind() {
		if time.Now().After(deadline) {
			t.Fatalf("the revoked app password still opens the drive: HTTP %d", code)
		}
		time.Sleep(time.Second)
	}
	call(t, secTok, nil, "GET", "/api/v1/app-passwords", nil, 200, &list)
	if len(list.Items) != 0 {
		t.Fatalf("list after revoking %+v", list.Items)
	}
	t.Log("OK a revoked app password no longer opens the drive")
}
