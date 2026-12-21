//go:build contract

// Contract tests for internal/calendar against a running Stalwart that `fluyo upgrade` or
// deploy/install.sh installed. They create throwaway accounts through the admin API, sign them in
// with the OIDC device flow, and remove them at the end. Run:
//
//	go test -tags contract ./internal/calendar/...
//
// Environment, with the defaults of the local instance (docs/deploy.md):
//
//	FLUYO_URL      public URL                                  https://localhost:31443
//	FLUYO_CONNECT  address that URL's host:port is reached on  127.0.0.1:31443
//	FLUYO_DOMAIN   mail domain                                 fluyo.test
//	FLUYO_CONTEXT  kubectl context holding Secret fluyo/stalwart-admin   rancher-desktop
package calendar_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var (
	base        = env("FLUYO_URL", "https://localhost:31443")
	connect     = env("FLUYO_CONNECT", "127.0.0.1:31443")
	domain      = env("FLUYO_DOMAIN", "fluyo.test")
	kubeContext = env("FLUYO_CONTEXT", "rancher-desktop")
)

type user struct {
	name, addr string
	cal        *calendar.Calendar
	jc         *jmap.Client
}

// newUser creates an account, removes it when the test ends, and signs it in with the device flow.
// signIn false leaves it an account that never opened Fluyo.
func newUser(t *testing.T, hc *http.Client, admin, name string, signIn bool) user {
	t.Helper()
	return newScopedUser(t, hc, admin, name, signIn, "")
}

// newScopedUser is newUser with the token's scope; empty is the CLI's (oidc.Scopes).
func newScopedUser(t *testing.T, hc *http.Client, admin, name string, signIn bool, scope string) user {
	t.Helper()
	ctx := context.Background()
	password := randHex(16)
	var dom struct {
		List []struct{ ID, Name string } `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Domain/get",{"properties":["name"]},"0"]`, &dom)
	domainID := ""
	for _, d := range dom.List {
		if d.Name == domain {
			domainID = d.ID
		}
	}
	if domainID == "" {
		t.Fatalf("domain %s not found; install the instance first", domain)
	}
	create, _ := json.Marshal([]any{"x:Account/set", map[string]any{"create": map[string]any{"u": map[string]any{
		"@type": "User", "name": name, "domainId": domainID, "roles": map[string]any{"@type": "User"},
		"credentials": map[string]any{"0": map[string]any{"@type": "Password", "secret": password}},
	}}}, "0"})
	var created struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	adminCall(t, hc, admin, string(create), &created)
	accountID := created.Created["u"].ID
	if accountID == "" {
		t.Fatalf("account %s not created", name)
	}
	t.Cleanup(func() {
		var out struct {
			Destroyed []string `json:"destroyed"`
		}
		adminCall(t, hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, accountID), &out)
		if len(out.Destroyed) != 1 {
			t.Errorf("account %s not removed", name)
		}
	})
	u := user{name: name, addr: name + "@" + domain}
	if !signIn {
		return u
	}
	p, err := oidc.Discover(ctx, hc, base)
	if err != nil {
		t.Fatal(err)
	}
	oc := &oidc.Client{HTTP: hc, Provider: p, Sleep: oidc.SleepCtx, Now: time.Now, Scope: scope}
	if oc.ClientID, err = oc.Register(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := oc.StartDevice(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveDevice(hc, name, password, d.UserCode); err != nil {
		t.Fatalf("device approval: %v", err)
	}
	pollCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tok, err := oc.PollDevice(pollCtx, d)
	if err != nil {
		t.Fatal(err)
	}
	u.jc = &jmap.Client{HTTP: hc, Server: base, Token: tok.AccessToken}
	u.cal = calendar.New(u.jc)
	return u
}

// adminAuth reads the administrator from Secret stalwart-admin as a Basic credential; it never prints it.
func adminAuth(t *testing.T) string {
	t.Helper()
	get := func(key string) string {
		out, err := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "get", "secret", "stalwart-admin",
			"-o", "jsonpath={.data."+key+"}").Output()
		if err != nil {
			t.Fatalf("reading Secret stalwart-admin: %v", err)
		}
		b, err := base64.StdEncoding.DecodeString(string(out))
		if err != nil || len(b) == 0 {
			t.Fatalf("Secret stalwart-admin has no %s", key)
		}
		return string(b)
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(get("username")+":"+get("password")))
}

// adminCall sends one admin method call and decodes its arguments; it reports error types only.
func adminCall(t *testing.T, hc *http.Client, auth, call string, out any) {
	t.Helper()
	body := `{"using":["urn:ietf:params:jmap:core","urn:stalwart:jmap"],"methodCalls":[` + call + `]}`
	req, _ := http.NewRequest(http.MethodPost, base+"/jmap/", strings.NewReader(body))
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r struct {
		MethodResponses [][3]json.RawMessage `json:"methodResponses"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || len(r.MethodResponses) == 0 {
		t.Fatalf("admin call: HTTP %d", resp.StatusCode)
	}
	var name string
	_ = json.Unmarshal(r.MethodResponses[0][0], &name)
	if name == "error" {
		var e struct{ Type string }
		_ = json.Unmarshal(r.MethodResponses[0][1], &e)
		t.Fatalf("admin call: %s", e.Type)
	}
	if err := json.Unmarshal(r.MethodResponses[0][1], out); err != nil {
		t.Fatal(err)
	}
}

// httpClient sends the public URL's host:port to the connect address and keeps the URL intact.
func httpClient(t *testing.T) *http.Client {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// shortcut: the test instance has a self-signed certificate; verify it once instances get real TLS.
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // test instance only
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == u.Host {
			addr = connect
		}
		return dial(ctx, network, addr)
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}
}

// approveDevice sends what Stalwart's /device page sends when the user approves the code.
func approveDevice(hc *http.Client, user, password, code string) error {
	body, _ := json.Marshal(map[string]any{
		"type": "authDevice", "accountName": user, "accountSecret": password, "code": code, "consent": true,
	})
	resp, err := hc.Post(base+"/api/auth", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// retry gives asynchronous delivery up to 30 seconds.
func retry(t *testing.T, what string, f func() error) {
	t.Helper()
	var err error
	for range 15 {
		if err = f(); err == nil {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("%s: %v", what, err)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
