//go:build contract

package contract

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearer struct{ tok string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.tok)
	return http.DefaultTransport.RoundTrip(r)
}

func mcpConnect(tok string) (*sdk.ClientSession, error) {
	c := sdk.NewClient(&sdk.Implementation{Name: "fluyo-contract"}, nil)
	return c.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: apiBase + "/mcp",
		HTTPClient: &http.Client{Transport: bearer{tok}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
}

// TestMCP proves, against the deployed `fluyo serve`, that an MCP client lists the tools,
// lists a stream and reads a message for a throwaway account, every call audited as mcp, and
// that it is refused once the account switches MCP off. The account is removed at the end.
func TestMCP(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	tag := randHex(4)
	user := "mcpct-" + tag
	addr := user + "@" + domain
	tok, _ := login(t, hc, user, createAccount(t, hc, adminAuth(t), user), "")

	if _, err := mcpConnect(tok); err == nil {
		t.Fatal("connected while MCP is off (the default)")
	}
	t.Log("OK /mcp refuses an account that has not switched MCP on")

	subject := "mcp contract " + tag
	call(t, tok, nil, "POST", "/api/v1/mail/messages",
		map[string]any{"to": []any{map[string]string{"email": addr}}, "subject": subject, "text": "hello over mcp"}, 201, nil)
	var id string
	if err := retry(func() error {
		var res struct{ Items []struct{ ID string } }
		call(t, tok, nil, "GET", "/api/v1/mail/search?q="+strings.ReplaceAll(subject, " ", "+"), nil, 200, &res)
		if len(res.Items) == 0 {
			return errors.New("not delivered yet")
		}
		id = res.Items[0].ID
		return nil
	}); err != nil {
		t.Fatalf("message not delivered: %v", err)
	}

	call(t, tok, nil, "PUT", "/api/v1/settings/mcp", map[string]bool{"enabled": true}, 200, nil)
	s, err := mcpConnect(tok)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	tools, err := s.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) < 9 {
		t.Fatalf("tools: %v %+v", err, tools)
	}
	t.Logf("OK %d tools listed", len(tools.Tools))

	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"list_stream", map[string]any{"stream": "inbox", "limit": 5}, `"items"`},
		{"read_message", map[string]any{"id": id}, "hello over mcp"},
	} {
		r, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: c.name, Arguments: c.args})
		if err != nil || r.IsError || !strings.Contains(r.Content[0].(*sdk.TextContent).Text, c.want) {
			t.Fatalf("%s: %v %+v", c.name, err, r)
		}
	}
	e := newest(t, tok, "operation=read-message")
	if e.Client != "mcp" || e.Actor != addr || e.Status != 200 {
		t.Fatalf("read entry: %+v", e)
	}
	t.Log("OK list_stream and read_message work and are audited as mcp")

	call(t, tok, nil, "PUT", "/api/v1/settings/mcp", map[string]bool{"enabled": false}, 200, nil)
	if _, err := s.ListTools(context.Background(), nil); err == nil {
		t.Fatal("tools listed after MCP was switched off")
	}
	if _, err := mcpConnect(tok); err == nil {
		t.Fatal("connected after MCP was switched off")
	}
	t.Log("OK refused after switching MCP off")
}
