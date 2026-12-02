package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

var entry = map[string]any{"command": "/usr/local/bin/fluyo", "args": []string{"mcp", "proxy", "--tool", "cursor"}}

func TestJSONRoundTrip(t *testing.T) {
	for name, orig := range map[string]string{
		"others":       "{\n  \"theme\": \"dark\",\n  \"mcpServers\": {\n    \"github\": {\"command\": \"gh\", \"args\": [\"a}\\\"b\"]}\n  },\n  \"n\": 1\n}\n",
		"empty object": `{"mcpServers": {}, "x": [1, {"y": null}]}`,
		"no servers":   "{\n\t\"numStartups\": 3\n}",
		"empty root":   "{}",
		"last member":  `{"mcpServers": {"a": {}, "z": {"command": "z"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := SetJSON([]byte(orig), "mcpServers", entry)
			if err != nil {
				t.Fatal(err)
			}
			var before, after map[string]any
			if err := json.Unmarshal([]byte(orig), &before); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(got, &after); err != nil {
				t.Fatalf("invalid JSON after set: %v\n%s", err, got)
			}
			servers, _ := after["mcpServers"].(map[string]any)
			if servers["fluyo"] == nil {
				t.Fatalf("no fluyo entry:\n%s", got)
			}
			delete(servers, "fluyo")
			if bs, ok := before["mcpServers"].(map[string]any); !ok || len(bs) == 0 {
				if len(servers) == 0 && before["mcpServers"] == nil {
					delete(after, "mcpServers")
				}
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("other content changed:\n%s", got)
			}
			again, err := SetJSON(got, "mcpServers", entry)
			if err != nil || string(again) != string(got) {
				t.Fatalf("set twice differs: %v\n%s", err, again)
			}
			back, had, err := RemoveJSON(got, "mcpServers")
			if err != nil || !had {
				t.Fatalf("remove: %v %v", err, had)
			}
			if name != "no servers" && name != "empty root" && string(back) != orig {
				t.Fatalf("remove did not restore the file:\n%q\n%q", back, orig)
			}
		})
	}
	if _, err := SetJSON([]byte("[1]"), "mcpServers", entry); err == nil {
		t.Fatal("array root accepted")
	}
	if got, _ := SetJSON(nil, "servers", entry); !json.Valid(got) || !strings.Contains(string(got), `"servers"`) {
		t.Fatalf("new file: %s", got)
	}
}

func TestTOMLRoundTrip(t *testing.T) {
	for _, orig := range []string{
		"model = \"o3\"\n",
		"model = \"o3\"",
		"[mcp_servers.github]\ncommand = \"gh\"\n",
		"",
	} {
		got := SetTOML([]byte(orig), "/usr/local/bin/fluyo", []string{"mcp", "proxy", "--tool", "codex-cli"})
		if !strings.Contains(string(got), "[mcp_servers.fluyo]\ncommand = \"/usr/local/bin/fluyo\"\nargs = [\"mcp\", \"proxy\", \"--tool\", \"codex-cli\"]\n") ||
			!strings.HasPrefix(string(got), orig) {
			t.Fatalf("set %q:\n%s", orig, got)
		}
		if again := SetTOML(got, "/usr/local/bin/fluyo", []string{"mcp", "proxy", "--tool", "codex-cli"}); string(again) != string(got) {
			t.Fatalf("set twice differs:\n%s", again)
		}
		back, had := RemoveTOML(got)
		if !had || (string(back) != orig && orig != "model = \"o3\"") {
			t.Fatalf("remove %q: %q", orig, back)
		}
	}
	// A table in the middle: the tables after it stay.
	mid := "[mcp_servers.fluyo]\ncommand = \"old\"\n\n[mcp_servers.github]\ncommand = \"gh\"\n"
	got := SetTOML([]byte(mid), "new", nil)
	if !strings.Contains(string(got), "command = \"new\"") || !strings.HasSuffix(string(got), "[mcp_servers.github]\ncommand = \"gh\"\n") {
		t.Fatalf("replace in the middle:\n%s", got)
	}
}
