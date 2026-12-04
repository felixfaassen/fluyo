//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestRemindAcrossRestart proves, against the deployed `fluyo serve`, that the first reminder must
// come from the web app (it creates the scheduler key), that a reminder set a minute ahead comes
// back to the top of the Inbox, unread, also when fluyo serve restarts in between, and that
// cancelling one puts the message back at once. It restarts deploy/fluyo, which
// signs every web session out, and removes its throwaway account at the end.
func TestRemindAcrossRestart(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	tag := randHex(4)
	user := "remindct-" + tag
	pw := createAccount(t, hc, adminAuth(t), user)
	addr := user + "@" + domain
	tok, _ := login(t, hc, user, pw, "")
	cli := map[string]string{"Fluyo-Client": "cli"}

	type item struct {
		ID       string
		Subject  string
		Unread   bool
		Back     bool
		RemindAt *time.Time
	}
	list := func(stream string) []item {
		var out struct{ Items []item }
		call(t, tok, nil, "GET", "/api/v1/mail/streams/"+stream+"?limit=100", nil, 200, &out)
		return out.Items
	}
	// Mail to oneself waits in New senders: a reminder takes it from any stream.
	deliver := func(subject string) string {
		call(t, tok, cli, "POST", "/api/v1/mail/messages",
			map[string]any{"to": []any{map[string]string{"email": addr}}, "subject": subject, "text": "x"}, 201, nil)
		var id string
		if err := retry(func() error {
			for _, m := range list("newsenders") {
				if m.Subject == subject {
					id = m.ID
					return nil
				}
			}
			return fmt.Errorf("%s not delivered", subject)
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// The CLI cannot set the first reminder; the web app can, and creates the key.
	cancel := deliver("remind cancel " + tag)
	in := map[string]any{"ids": []string{cancel}, "at": time.Now().Add(time.Hour)}
	if code, body := webPut(t, hc, nil, "/api/v1/mail/conversations/remind", in, map[string]string{"Authorization": "Bearer " + tok, "Fluyo-Client": "cli"}); code != 409 ||
		!strings.Contains(body, "Set your first reminder in the web app") {
		t.Fatalf("first reminder from the CLI: %d %s", code, body)
	}
	session := webLogin(t, hc, user, pw)
	if code, body := webPut(t, hc, session, "/api/v1/mail/conversations/remind", in, map[string]string{"Fluyo-Client": "web"}); code != 200 {
		t.Fatalf("first reminder from the web app: %d %s", code, body)
	}
	key := newest(t, tok, "operation=create-scheduler-key")
	if key.Actor != addr || key.Status != 201 || key.Client != "web" {
		t.Fatalf("key entry: %+v", key)
	}
	t.Log("OK the first reminder needs the web app, and it creates the scheduler key")

	// Cancel: the message is in Remind me, then back in the Inbox with the same id.
	if !slices.ContainsFunc(list("remind"), func(m item) bool { return m.ID == cancel && m.RemindAt != nil }) {
		t.Fatal("reminded message not in Remind me with its time")
	}
	call(t, tok, cli, "DELETE", "/api/v1/mail/conversations/remind", map[string]any{"ids": []string{cancel}}, 200, nil)
	if !slices.ContainsFunc(list("inbox"), func(m item) bool { return m.ID == cancel }) || len(list("remind")) != 0 {
		t.Fatal("cancelled reminder not back in the Inbox")
	}
	t.Log("OK a cancelled reminder is back in the Inbox with its id")

	subject := "remind restart " + tag
	id := deliver(subject)
	call(t, tok, cli, "PUT", "/api/v1/mail/messages/"+id+"/seen", nil, 204, nil)
	call(t, tok, cli, "PUT", "/api/v1/mail/conversations/remind", map[string]any{"ids": []string{id}, "at": time.Now().Add(time.Minute)}, 200, nil)
	if slices.ContainsFunc(list("newsenders"), func(m item) bool { return m.ID == id }) {
		t.Fatal("reminded message still in New senders")
	}
	restart := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "rollout", "restart", "deploy/fluyo")
	if out, err := restart.CombinedOutput(); err != nil {
		t.Fatalf("restart: %v %s", err, out)
	}
	wait := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "rollout", "status", "deploy/fluyo", "--timeout=180s")
	if out, err := wait.CombinedOutput(); err != nil {
		t.Fatalf("rollout: %v %s", err, out)
	}
	t.Log("OK fluyo serve restarted with the reminder pending")

	var top item
	deadline := time.Now().Add(4 * time.Minute)
	for {
		if l, err := listSafe(t, tok); err == nil && len(l) > 0 && l[0].Subject == subject {
			top = item{ID: l[0].ID, Subject: l[0].Subject, Unread: l[0].Unread, Back: l[0].Back}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the reminder did not come back to the top of the Inbox within 4 minutes")
		}
		time.Sleep(5 * time.Second)
	}
	if !top.Unread || !top.Back || top.ID == id || len(list("remind")) != 0 {
		t.Fatalf("returned message: %+v (old id %s)", top, id)
	}
	ret := newest(t, tok, "operation=return-remind")
	if ret.Actor != addr || ret.Client != "scheduler" || strings.Join(ret.Targets, ",") != id+","+top.ID {
		t.Fatalf("return entry: %+v", ret)
	}
	t.Log("OK the reminder came back to the top of the Inbox, unread, across a restart, and is logged")
}

// webLogin signs user in through fluyo's web login, as the browser and Stalwart's login page do,
// and returns the session cookie. The session token carries oidc.WebScopes.
func webLogin(t *testing.T, hc *http.Client, user, pw string) *http.Cookie {
	t.Helper()
	nc := *hc
	nc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := nc.Get(apiBase + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	login, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("web login: HTTP %d", resp.StatusCode)
	}
	var state *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "fluyo_login" {
			state = c
		}
	}
	var out struct{ Type, Location, Token string }
	auth := func(in map[string]any) {
		body, _ := json.Marshal(in)
		resp, err := nc.Post(login.Scheme+"://"+login.Host+"/api/auth", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		out.Type = ""
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("Stalwart sign-in: HTTP %d", resp.StatusCode)
		}
	}
	auth(map[string]any{"type": "authCode", "accountName": user, "accountSecret": pw, "query": login.RawQuery})
	if out.Type == "consentRequired" { // the person allows Fluyo web the scopes, as on the consent screen
		auth(map[string]any{"type": "authConsent", "token": out.Token, "query": login.RawQuery, "consent": true})
	}
	if out.Type != "authenticated" && out.Type != "redirect" {
		t.Fatalf("Stalwart sign-in: type %q", out.Type)
	}
	req, _ := http.NewRequest(http.MethodGet, out.Location, nil)
	if state != nil {
		req.AddCookie(state)
	}
	resp, err = nc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == "fluyo_session" && c.Value != "" {
			return c
		}
	}
	t.Fatalf("web callback: HTTP %d, no session cookie", resp.StatusCode)
	return nil
}

// webPut sends a JSON PUT to the API with the session cookie (if any) and headers, and returns the
// status and body.
func webPut(t *testing.T, hc *http.Client, session *http.Cookie, path string, in any, hdr map[string]string) (int, string) {
	t.Helper()
	b, _ := json.Marshal(in)
	req, _ := http.NewRequest(http.MethodPut, apiBase+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if session != nil {
		req.AddCookie(session)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

// get reads one API path into out; any failure is an error, for polling across a restart.
func get(tok, path string, out any) error {
	req, _ := http.NewRequest(http.MethodGet, apiBase+path, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// listSafe reads the Inbox without failing the test: right after a restart the API may not answer yet.
func listSafe(t *testing.T, tok string) ([]struct {
	ID, Subject  string
	Unread, Back bool
}, error) {
	t.Helper()
	var out struct {
		Items []struct {
			ID, Subject  string
			Unread, Back bool
		}
	}
	err := get(tok, "/api/v1/mail/streams/inbox?limit=5", &out)
	return out.Items, err
}
