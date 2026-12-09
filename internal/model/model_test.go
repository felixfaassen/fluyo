package model

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const schema = `{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}`

var req = Request{Feature: "test", System: "be brief", Messages: []Message{{Role: "user", Content: "hi"}},
	Schema: json.RawMessage(schema), MaxTokens: 100}

// serve answers every request with status and answer and keeps what it got.
func serve(t *testing.T, status int, answer string) (*httptest.Server, *http.Request, map[string]any) {
	t.Helper()
	got := &http.Request{}
	body := map[string]any{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(context.Background())
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(s.Close)
	return s, got, body
}

func TestOpenAI(t *testing.T) {
	s, got, body := serve(t, 200, `{"choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":12,"completion_tokens":3}}`)
	c, err := New(Config{Provider: "openai", Endpoint: s.URL + "/v1", Name: "m1", Key: "sekrit"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Structured(context.Background(), req)
	if err != nil || string(res.JSON) != `{"ok":true}` || res.InputTokens != 12 || res.OutputTokens != 3 {
		t.Fatalf("%v %+v", err, res)
	}
	if got.URL.Path != "/v1/chat/completions" || got.Header.Get("Authorization") != "Bearer sekrit" {
		t.Fatalf("path %s auth %q", got.URL.Path, got.Header.Get("Authorization"))
	}
	rf, _ := json.Marshal(body["response_format"])
	if body["model"] != "m1" || !strings.Contains(string(rf), `"type":"json_schema"`) || !strings.Contains(string(rf), `"required":["ok"]`) {
		t.Fatalf("body %v", body)
	}
	if msgs, _ := body["messages"].([]any); len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "system" {
		t.Fatalf("messages %v", body["messages"])
	}
}

func TestAnthropic(t *testing.T) {
	s, got, body := serve(t, 200, `{"content":[{"type":"text","text":"x"},{"type":"tool_use","name":"output","input":{"ok":true}}],"usage":{"input_tokens":20,"output_tokens":5}}`)
	c, err := New(Config{Provider: "anthropic", Endpoint: s.URL, Name: "m2", Key: "sekrit"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Structured(context.Background(), req)
	if err != nil || string(res.JSON) != `{"ok":true}` || res.InputTokens != 20 || res.OutputTokens != 5 {
		t.Fatalf("%v %+v", err, res)
	}
	if got.URL.Path != "/v1/messages" || got.Header.Get("x-api-key") != "sekrit" || got.Header.Get("Authorization") != "" {
		t.Fatalf("path %s headers %v", got.URL.Path, got.Header)
	}
	tools, _ := json.Marshal(body["tools"])
	choice, _ := json.Marshal(body["tool_choice"])
	if body["system"] != "be brief" || !strings.Contains(string(tools), `"input_schema":{"properties"`) || string(choice) != `{"name":"output","type":"tool"}` {
		t.Fatalf("body %v", body)
	}
}

// TestErrors: an HTTP error names the provider and the status and never the key, also in the log.
func TestErrors(t *testing.T) {
	var logged bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	for _, p := range []string{"openai", "anthropic"} {
		s, _, _ := serve(t, 401, `{"error":"bad key sekrit"}`)
		c, _ := New(Config{Provider: p, Endpoint: s.URL, Name: "m", Key: "sekrit"})
		_, err := c.Structured(context.Background(), req)
		if err == nil || !strings.Contains(err.Error(), p) || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "sekrit") {
			t.Fatalf("%s: %v", p, err)
		}
		slog.Error("call failed", "err", err)
	}
	s, _, _ := serve(t, 200, `{"choices":[{"message":{"content":"not json"}}]}`)
	c, _ := New(Config{Provider: "openai", Endpoint: s.URL, Name: "m"})
	if _, err := c.Structured(context.Background(), req); err == nil {
		t.Fatal("output that is not JSON was taken")
	}
	big, _, _ := serve(t, 200, `{"choices":[{"message":{"content":"`+strings.Repeat("x", maxResponse)+`"}}]}`)
	c, _ = New(Config{Provider: "openai", Endpoint: big.URL, Name: "m"})
	if _, err := c.Structured(context.Background(), req); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("a huge answer: %v", err)
	}
	if strings.Contains(logged.String(), "sekrit") {
		t.Fatal("the key reached the log")
	}
	if _, err := New(Config{Provider: "other", Endpoint: "x", Name: "m"}); err == nil {
		t.Fatal("an unknown provider was taken")
	}
}
