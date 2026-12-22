// Package config stores the CLI's non-secret settings in the user config directory.
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Config is the content of <user config dir>/fluyo/config.json. Tokens live in the keychain.
type Config struct {
	// Server is the server the last `fluyo login` signed in to.
	Server string `json:"server,omitempty"`
	// Clients maps a server URL to the client id registered there.
	Clients map[string]string `json:"clients,omitempty"`
	// SecurityClients maps a server URL to the client id `fluyo app-password` registered there: a
	// client of its own that may ask for Stalwart's security scope, which the token of Clients never holds.
	SecurityClients map[string]string `json:"security_clients,omitempty"`
	// API is the origin of the Fluyo API (`fluyo serve`) the mail commands call.
	API string `json:"api,omitempty"`
	// MCPClients maps a server URL to the client id `fluyo mcp proxy` registered there per AI tool.
	MCPClients map[string]map[string]string `json:"mcp_clients,omitempty"`

	// Overrides for what `fluyo doctor` discovers; empty means discover.
	KubeContext string `json:"kube_context,omitempty"`
	OllamaURL   string `json:"ollama_url,omitempty"`
	LMStudioURL string `json:"lmstudio_url,omitempty"`
}

// Path returns the config file path; FLUYO_CONFIG overrides it.
func Path() (string, error) {
	if p := os.Getenv("FLUYO_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fluyo", "config.json"), nil
}

// CAFile returns where the CLI keeps the extra CA it trusts for hostport (HOST:PORT) only:
// ca/<host>_<port>.pem next to the config file.
func CAFile(hostport string) (string, error) {
	p, err := Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "ca", strings.ReplaceAll(hostport, ":", "_")+".pem"), nil
}

// Load reads the config; a missing file is an empty config.
func Load() (Config, error) {
	var c Config
	p, err := Path()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(p) //nolint:gosec // G304: the path is the user's own config file
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// Save writes the config.
func Save(c Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(b, '\n'), 0o600)
}
