package discover

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Tool is an AI tool found by its config file.
type Tool struct {
	Name       string
	Path       string // the config file looked for
	Present    bool
	Registered bool // a "fluyo" MCP server is registered
	// Where `fluyo mcp install` writes: the top-level JSON key holding the MCP servers, or
	// [mcp_servers] in TOML; Typed tools want "type": "stdio" in the entry.
	Servers string
	TOML    bool
	Typed   bool
}

// toolSpec says where a tool keeps its MCP servers: in JSON under one of keys (a path of object
// keys, "*" matching every key), or in TOML when toml is set. A tool whose config sits in its
// own directory is present when that directory exists, even before an MCP file is written.
type toolSpec struct {
	name  string
	path  func(home, goos string) string
	keys  [][]string
	toml  bool
	byDir bool
	typed bool
}

func appSupport(home, goos string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support")
	}
	return filepath.Join(home, ".config")
}

// shortcut: only macOS and Linux default paths; add Windows and XDG_CONFIG_HOME when someone needs them.
var tools = []toolSpec{
	{name: "Claude Code", path: func(h, _ string) string { return filepath.Join(h, ".claude.json") },
		keys: [][]string{{"mcpServers", "fluyo"}, {"projects", "*", "mcpServers", "fluyo"}}, typed: true},
	{name: "Claude Desktop", path: func(h, g string) string {
		return filepath.Join(appSupport(h, g), "Claude", "claude_desktop_config.json")
	},
		keys: [][]string{{"mcpServers", "fluyo"}}, byDir: true},
	{name: "Cursor", path: func(h, _ string) string { return filepath.Join(h, ".cursor", "mcp.json") },
		keys: [][]string{{"mcpServers", "fluyo"}}, byDir: true},
	{name: "Codex CLI", path: func(h, _ string) string { return filepath.Join(h, ".codex", "config.toml") }, toml: true, byDir: true},
	{name: "VS Code", path: func(h, g string) string { return filepath.Join(appSupport(h, g), "Code", "User", "mcp.json") },
		keys: [][]string{{"servers", "fluyo"}}, byDir: true, typed: true},
}

// AITools reports each known AI tool under home. It reads the config files and never writes.
func AITools(home, goos string) []Tool {
	out := make([]Tool, 0, len(tools))
	for _, s := range tools {
		t := Tool{Name: s.name, Path: s.path(home, goos), TOML: s.toml, Typed: s.typed}
		if !s.toml {
			t.Servers = s.keys[0][0]
		}
		if s.byDir {
			_, err := os.Stat(filepath.Dir(t.Path))
			t.Present = err == nil
		}
		b, err := os.ReadFile(t.Path)
		if err == nil {
			t.Present = true
			if s.toml {
				t.Registered = tomlHasTable(b, "mcp_servers.fluyo")
			} else {
				var v any
				if json.Unmarshal(b, &v) == nil {
					for _, k := range s.keys {
						t.Registered = t.Registered || hasPath(v, k)
					}
				}
			}
		}
		out = append(out, t)
	}
	return out
}

func hasPath(v any, keys []string) bool {
	if len(keys) == 0 {
		return true
	}
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if keys[0] == "*" {
		for _, c := range m {
			if hasPath(c, keys[1:]) {
				return true
			}
		}
		return false
	}
	c, ok := m[keys[0]]
	return ok && hasPath(c, keys[1:])
}

// shortcut: matches a [table] header line only, not inline or dotted-key forms; use a TOML parser if Codex users write those.
func tomlHasTable(b []byte, table string) bool {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		l := strings.ReplaceAll(strings.TrimSpace(sc.Text()), " ", "")
		if l == "["+table+"]" || l == `[mcp_servers."fluyo"]` {
			return true
		}
	}
	return false
}

// Runner is an OpenAI-compatible or Ollama endpoint probed for its models.
type Runner struct {
	Name   string
	URL    string
	Models int
	Err    error
}

// Ollama asks <base>/api/tags for the installed models.
func Ollama(ctx context.Context, hc *http.Client, base string) Runner {
	var v struct{ Models []json.RawMessage }
	err := getJSON(ctx, hc, base+"/api/tags", &v)
	return Runner{Name: "Ollama", URL: base, Models: len(v.Models), Err: err}
}

// LMStudio asks <base>/v1/models, the OpenAI-compatible list.
func LMStudio(ctx context.Context, hc *http.Client, base string) Runner {
	var v struct{ Data []json.RawMessage }
	err := getJSON(ctx, hc, base+"/v1/models", &v)
	return Runner{Name: "LM Studio", URL: base, Models: len(v.Data), Err: err}
}

func getJSON(ctx context.Context, hc *http.Client, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// APIKeys lists which of the known provider keys are set. has reports presence only, so a value
// never reaches this package.
func APIKeys(has func(string) bool) map[string]bool {
	return map[string]bool{"ANTHROPIC_API_KEY": has("ANTHROPIC_API_KEY"), "OPENAI_API_KEY": has("OPENAI_API_KEY")}
}
