//go:build contract

package contract

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// FLUYO_API is the Fluyo API that deploy/install.sh deploys; default http://127.0.0.1:31880.
var apiBase = env("FLUYO_API", "http://127.0.0.1:31880")

// TestAPIAudit proves, against the deployed `fluyo serve`, that actions land in the audit log
// with the right actor, that an agent's grant limits it, and that an agent with its own account
// acts as itself. It creates two throwaway accounts and removes them at the end.
func TestAPIAudit(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	resp, err := http.Get(apiBase + "/healthz")
	if err != nil {
		t.Fatalf("API on %s: %v", apiBase, err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("API on %s: HTTP %d", apiBase, resp.StatusCode)
	}
	t.Log("OK API answers on " + apiBase)

	tag := randHex(4)
	admin := adminAuth(t)
	bob := "apict-" + tag + "-bob"
	sales := "sales-agent-" + tag
	bobPW, salesPW := createAccount(t, hc, admin, bob), createAccount(t, hc, admin, sales)
	bobAddr, salesAddr := bob+"@"+domain, sales+"@"+domain
	bobTok, _ := login(t, hc, bob, bobPW, "")

	// Bob sends a mail; the entry names him, the client, the operation and the status.
	subject := "audit contract " + tag
	var sent struct{ ID string }
	call(t, bobTok, map[string]string{"Fluyo-Client": "cli"}, "POST", "/api/v1/mail/messages",
		map[string]any{"to": []any{map[string]string{"email": bobAddr}}, "subject": subject, "text": "x"}, 201, &sent)
	e := newest(t, bobTok, "operation=send-message")
	if e.Actor != bobAddr || e.Client != "cli" || e.Status != 201 || e.Agent != "" || !slices.Contains(e.Targets, sent.ID) ||
		strings.Contains(fmt.Sprint(e), subject) {
		t.Fatalf("send entry: %+v", e)
	}
	t.Log("OK Bob's send is logged with actor, client, operation and status")

	// Agent triager signs in as Bob through its own OIDC client; Bob grants it two operations.
	triagerTok, triagerClient := login(t, hc, bob, bobPW, "fluyo agent triager "+tag)
	call(t, bobTok, nil, "PUT", "/api/v1/agents/triager",
		map[string]any{"allow": []string{"list-stream", "read-message"}, "client": triagerClient}, 200, nil)
	asTriager := map[string]string{"Fluyo-Agent": "triager", "Fluyo-Client": "mcp", "Fluyo-Instruction": "sort my mail"}
	call(t, triagerTok, asTriager, "GET", "/api/v1/mail/streams/inbox", nil, 200, nil)
	call(t, triagerTok, asTriager, "POST", "/api/v1/mail/messages",
		map[string]any{"to": []any{map[string]string{"email": bobAddr}}, "subject": "no", "text": "no"}, 403, nil)
	e = newest(t, bobTok, "agent=triager&operation=send-message")
	if e.Actor != bobAddr || e.Agent != "triager" || e.OnBehalfOf != bobAddr || e.Status != 403 || e.ClientID != triagerClient ||
		e.Instruction != "sort my mail" || e.Client != "mcp" {
		t.Fatalf("refusal entry: %+v", e)
	}
	t.Log("OK triager may list but not send, and the refusal is logged")

	// An agent with its own account sends from its own address and is its own actor.
	salesTok, _ := login(t, hc, sales, salesPW, "")
	salesSubject := "from the sales agent " + tag
	call(t, salesTok, map[string]string{"Fluyo-Client": "mcp"}, "POST", "/api/v1/mail/messages",
		map[string]any{"to": []any{map[string]string{"email": bobAddr}}, "subject": salesSubject, "text": "hello"}, 201, nil)
	e = newest(t, salesTok, "operation=send-message")
	if e.Actor != salesAddr || e.Agent != "" || e.OnBehalfOf != "" || e.Status != 201 {
		t.Fatalf("sales-agent entry: %+v", e)
	}
	var from string
	err = retry(func() error {
		var res struct{ Items []struct{ ID string } }
		call(t, bobTok, nil, "GET", "/api/v1/mail/search?q="+strings.ReplaceAll(salesSubject, " ", "+"), nil, 200, &res)
		if len(res.Items) == 0 {
			return fmt.Errorf("not delivered")
		}
		var m struct{ From []struct{ Email string } }
		call(t, bobTok, nil, "GET", "/api/v1/mail/messages/"+res.Items[0].ID, nil, 200, &m)
		if len(m.From) > 0 {
			from = m.From[0].Email
		}
		return nil
	})
	if err != nil || from != salesAddr {
		t.Fatalf("Bob sees From %q, want %q: %v", from, salesAddr, err)
	}
	t.Log("OK sales-agent sends as itself; Bob sees its address in From")

	// Bob's log shows his own entries and his agent's, never the sales agent's.
	var all struct{ Items []audit.Entry }
	call(t, bobTok, nil, "GET", "/api/v1/audit?limit=1000", nil, 200, &all)
	for _, e := range all.Items {
		if e.Actor != bobAddr && e.OnBehalfOf != bobAddr {
			t.Fatalf("Bob sees %+v", e)
		}
	}
	call(t, bobTok, nil, "DELETE", "/api/v1/agents/triager", nil, 204, nil)
}

// call sends one API request and checks its status; out, when set, receives the JSON body.
func call(t *testing.T, tok string, hdr map[string]string, method, path string, in any, status int, out any) {
	t.Helper()
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, apiBase+path, body)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, resp.StatusCode, status, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
}

func newest(t *testing.T, tok, query string) audit.Entry {
	t.Helper()
	var out struct{ Items []audit.Entry }
	call(t, tok, nil, "GET", "/api/v1/audit?limit=1&"+query, nil, 200, &out)
	if len(out.Items) != 1 {
		t.Fatalf("no audit entry for %s", query)
	}
	return out.Items[0]
}

// login signs user in with the device flow and returns the access token and the client id.
// Stalwart derives a client id from the registration, so an agent registers under its own
// client name (agent) to get a client id of its own; empty registers as the fluyo CLI.
func login(t *testing.T, hc *http.Client, user, password, agent string) (string, string) {
	t.Helper()
	return loginScope(t, hc, user, password, agent, "")
}

// loginScope is login with a client that registers and asks for scope (empty: oidc.Scopes).
func loginScope(t *testing.T, hc *http.Client, user, password, agent, scope string) (string, string) {
	t.Helper()
	ctx := context.Background()
	p, err := oidc.Discover(ctx, hc, base)
	if err != nil {
		t.Fatal(err)
	}
	oc := &oidc.Client{HTTP: hc, Provider: p, Sleep: oidc.SleepCtx, Now: time.Now, Scope: scope}
	if agent == "" {
		oc.ClientID, err = oc.Register(ctx)
	} else {
		oc.ClientID, err = registerAs(hc, p.RegistrationEndpoint, agent)
	}
	if err != nil {
		t.Fatal(err)
	}
	d, err := oc.StartDevice(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveDevice(hc, user, password, d.UserCode); err != nil {
		t.Fatalf("device approval: %v", err)
	}
	pollCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tok, err := oc.PollDevice(pollCtx, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = oc.Revoke(context.Background(), tok) })
	return tok.AccessToken, oc.ClientID
}

func registerAs(hc *http.Client, endpoint, name string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"client_name": name, "redirect_uris": []string{"http://127.0.0.1/callback"}, "response_types": []string{"code"},
		"grant_types":                []string{"authorization_code", "refresh_token", "urn:ietf:params:oauth:grant-type:device_code"},
		"token_endpoint_auth_method": "none", "scope": oidc.Scopes,
	})
	resp, err := hc.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.ClientID == "" {
		return "", fmt.Errorf("register %s: HTTP %d", name, resp.StatusCode)
	}
	return out.ClientID, nil
}

// createAccount creates a user account, removes it when the test ends, and returns its password.
func createAccount(t *testing.T, hc *http.Client, admin, name string) string {
	t.Helper()
	password := randHex(16)
	id := newAccount(t, hc, admin, name, password)
	t.Cleanup(func() { destroyAccount(t, hc, admin, name, id) })
	return password
}

// newAccount creates a user account with password and returns its id; it stays until destroyed.
func newAccount(t *testing.T, hc *http.Client, admin, name, password string) string {
	t.Helper()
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
	id := created.Created["u"].ID
	if id == "" {
		t.Fatalf("account %s not created", name)
	}
	return id
}

func destroyAccount(t *testing.T, hc *http.Client, admin, name, id string) {
	t.Helper()
	var out struct {
		Destroyed []string `json:"destroyed"`
	}
	adminCall(t, hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, id), &out)
	if len(out.Destroyed) != 1 {
		t.Errorf("account %s not removed", name)
	}
}

// adminAuth reads the administrator from Secret stalwart-admin as a Basic credential.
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

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
