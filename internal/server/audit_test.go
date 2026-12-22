package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
)

func entries(t *testing.T, c Config) []audit.Entry {
	t.Helper()
	all, err := c.Log.Entries(func(audit.Entry) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// TestEveryOperationWritesOneEntry walks the OpenAPI document, so a new endpoint that writes no
// entry, or more than one, fails here. The public booking page and offers of times answer without
// signing in and write their own entries, one per booking attempt (TestBookingPage, TestOfferTimes);
// viewing them, or loading their style sheets, writes none.
func TestEveryOperationWritesOneEntry(t *testing.T) {
	c := config(t, &fake{})
	_, api := New(c)
	n, skipped := 0, 0
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPut: item.Put, http.MethodPost: item.Post,
			http.MethodDelete: item.Delete, http.MethodPatch: item.Patch,
		} {
			if op == nil {
				continue
			}
			if op.Metadata["public"] == true {
				skipped++
				continue
			}
			url := strings.NewReplacer("{stream}", "inbox", "{id}", "m1", "{name}", "triager").Replace(path)
			body := ""
			if method == http.MethodPost || method == http.MethodPut {
				body = "{}" // an invalid body still passes the middleware, once
			}
			rec := call(c, method, url, "tok", body, nil)
			all := entries(t, c)
			if len(all) != n+1 || all[0].Operation != op.OperationID || all[0].Status != rec.Code || all[0].Actor != "bob@x.test" {
				t.Errorf("%s %s (%s): %d entries after %d, response %d", method, url, op.OperationID, len(all), n, rec.Code)
			}
			n = len(all)
		}
	}
	if n+skipped != len(operations(api)) || n < 15 || skipped != 7 {
		t.Fatalf("walked %d operations and skipped %d public ones, the API has %d", n, skipped, len(operations(api)))
	}
}

func TestEntryFields(t *testing.T) {
	c := config(t, &fake{})
	rec := call(c, "POST", "/api/v1/mail/senders/decide", "tok", `{"sender":"a@x.test","decision":"updates"}`,
		map[string]string{HeaderClient: "mcp", HeaderInstruction: "file the newsletter under updates"})
	if rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	call(c, "POST", "/api/v1/mail/messages", "tok", `{"to":[{"email":"a@x.test"}],"subject":"hi","text":"x"}`, nil)
	all := entries(t, c)
	decide, send := all[1], all[0]
	if decide.Client != "mcp" || decide.Instruction != "file the newsletter under updates" || decide.Operation != "decide-sender" ||
		decide.Status != 204 || decide.ClientID != "cli-client" || strings.Join(decide.Targets, ",") != "a@x.test,updates" ||
		decide.Agent != "" || decide.OnBehalfOf != "" {
		t.Errorf("decide entry: %+v", decide)
	}
	if send.Client != "api" || strings.Join(send.Targets, ",") != "new" || send.Status != 201 {
		t.Errorf("send entry: %+v", send)
	}
}

func TestHeaderLimits(t *testing.T) {
	c := config(t, &fake{})
	for _, hdr := range []map[string]string{
		{HeaderClient: "telnet"},
		{HeaderInstruction: strings.Repeat("é", 1001)},
	} {
		f := &fake{}
		c.Open = func(string) Mailer { return f }
		if rec := call(c, "GET", "/api/v1/mail/messages/m1", "tok", "", hdr); rec.Code != 400 || len(f.calls) != 0 {
			t.Errorf("%v: %d %v", hdr, rec.Code, f.calls)
		}
	}
	all := entries(t, c)
	if len(all) != 2 || all[0].Status != 400 || len([]rune(all[0].Instruction)) != 1000 || all[1].Client != "api" {
		t.Fatalf("refusals not logged: %+v", all)
	}
}

func TestAgentGrants(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	put := func(name, body string) int { return call(c, "PUT", "/api/v1/agents/"+name, "tok", body, nil).Code }
	if code := put("triager", `{"allow":["list-stream","teleport"],"client":"agent-client"}`); code != 422 {
		t.Fatalf("unknown operation: %d", code)
	}
	if code := put("triager", `{"allow":["list-stream"],"client":"cli-client"}`); code != 422 {
		t.Fatalf("grant on the client the person signs in with: %d", code)
	}
	if code := put("triager", `{"allow":["list-stream","read-message"],"client":"agent-client"}`); code != 200 {
		t.Fatalf("grant: %d", code)
	}
	if code := put("other", `{"allow":[],"client":"agent-client"}`); code != 409 {
		t.Fatalf("second agent on one client: %d", code)
	}
	agent := map[string]string{HeaderAgent: "triager"}
	for _, x := range []struct {
		name, method, path, token, body string
		hdr                             map[string]string
		status                          int
		agent                           string
	}{
		{"allowed", "GET", "/api/v1/mail/streams/inbox", "agent", "", agent, 200, "triager"},
		{"no header: the client still makes it the agent", "GET", "/api/v1/mail/messages/m1", "agent", "", nil, 200, "triager"},
		{"not granted", "POST", "/api/v1/mail/messages", "agent", `{"to":[{"email":"a@x.test"}],"subject":"s","text":"t"}`, agent, 403, "triager"},
		{"header names another agent", "GET", "/api/v1/mail/streams/inbox", "agent", "", map[string]string{HeaderAgent: "other"}, 403, "triager"},
		{"header on a token of another client", "GET", "/api/v1/mail/streams/inbox", "tok", "", agent, 403, "triager"},
		{"the agent cannot widen its grant", "PUT", "/api/v1/agents/triager", "agent", `{"allow":["send-message"],"client":"agent-client"}`, nil, 403, "triager"},
		{"the person acts without limits", "POST", "/api/v1/mail/messages", "tok", `{"to":[{"email":"a@x.test"}],"subject":"s","text":"t"}`, nil, 201, ""},
	} {
		f.calls = nil
		rec := call(c, x.method, x.path, x.token, x.body, x.hdr)
		e := entries(t, c)[0]
		if rec.Code != x.status || (x.status == 403) != (len(f.calls) == 0) || e.Status != x.status || e.Agent != x.agent ||
			(x.agent != "" && e.OnBehalfOf != "bob@x.test") || (x.agent == "" && e.OnBehalfOf != "") {
			t.Errorf("%s: %d %s calls %v entry %+v", x.name, rec.Code, rec.Body, f.calls, e)
		}
	}
	// A grant belongs to the person who made it.
	var out struct{ Items []audit.Grant }
	_ = json.Unmarshal(call(c, "GET", "/api/v1/agents", "alice", "", nil).Body.Bytes(), &out)
	if len(out.Items) != 0 {
		t.Fatalf("alice sees bob's grants: %+v", out.Items)
	}
	if code := call(c, "DELETE", "/api/v1/agents/triager", "alice", "", nil).Code; code != 404 {
		t.Fatalf("alice revokes bob's grant: %d", code)
	}
	if code := call(c, "DELETE", "/api/v1/agents/triager", "tok", "", nil).Code; code != 204 {
		t.Fatalf("revoke: %d", code)
	}
	if code := call(c, "GET", "/api/v1/mail/streams/inbox", "agent", "", agent).Code; code != 403 {
		t.Fatalf("after revoke: %d", code)
	}
}

func TestReadAudit(t *testing.T) {
	c := config(t, &fake{})
	call(c, "GET", "/api/v1/mail/streams/inbox", "tok", "", nil)
	call(c, "GET", "/api/v1/mail/messages/m1", "tok", "", nil)
	call(c, "GET", "/api/v1/mail/messages/m1", "alice", "", nil)
	read := func(token, query string) []audit.Entry {
		rec := call(c, "GET", "/api/v1/audit"+query, token, "", nil)
		var out struct{ Items []audit.Entry }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body)
		}
		return out.Items
	}
	// Each read is itself an entry, so bob's count grows by one per call.
	if got := read("tok", ""); len(got) != 2 || got[0].Operation != "read-message" {
		t.Fatalf("bob: %+v", got)
	}
	if got := read("tok", "?operation=list-stream"); len(got) != 1 {
		t.Fatalf("operation filter: %+v", got)
	}
	if got := read("tok", "?limit=1&offset=1"); len(got) != 1 || got[0].Operation != "list-audit" {
		t.Fatalf("paging: %+v", got)
	}
	if got := read("tok", "?since=2999-01-01T00:00:00Z"); len(got) != 0 {
		t.Fatalf("since: %+v", got)
	}
	for _, e := range read("alice", "") {
		if e.Actor != "alice@x.test" {
			t.Fatalf("alice sees %+v", e)
		}
	}
}

// TestNoSecretsInTheLog sends a message and checks the file holds no body, subject or token.
func TestNoSecretsInTheLog(t *testing.T) {
	dir := t.TempDir()
	c := config(t, &fake{})
	log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	c.Log = log
	call(c, "POST", "/api/v1/mail/messages", "token-SECRET", `{"to":[{"email":"a@x.test"}],"subject":"subject-SECRET","text":"body-SECRET"}`, nil)
	call(c, "POST", "/api/v1/mail/messages/m1/reply", "token-SECRET", `{"text":"reply-SECRET"}`, nil)
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if strings.Count(string(b), "\n") != 2 || strings.Contains(string(b), "SECRET") {
		t.Fatalf("log: %s", b)
	}
}

func TestAppendFailure(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	_ = c.Log.Close() // the next append fails
	if rec := call(c, "GET", "/api/v1/mail/streams/inbox", "tok", "", nil); rec.Code != 200 {
		t.Fatalf("first request: %d", rec.Code)
	}
	if c.Log.Err() == nil {
		t.Fatal("the failed append was not noticed")
	}
	f.calls = nil
	if rec := call(c, "GET", "/api/v1/mail/streams/inbox", "tok", "", nil); rec.Code != 503 || len(f.calls) != 0 {
		t.Fatalf("after the failure: %d %v", rec.Code, f.calls)
	}
	mux, _ := New(c)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 503 {
		t.Fatalf("healthz: %d", rec.Code)
	}
}
