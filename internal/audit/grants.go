package audit

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
)

// Grant is what a person lets one agent do.
type Grant struct {
	Name   string   `json:"name" doc:"Agent name"`
	Allow  []string `json:"allow" doc:"Operation ids the agent may call"`
	Client string   `json:"client,omitempty" doc:"OIDC client id the agent signs in with"`
}

// Allows reports whether the grant covers the operation.
func (g Grant) Allows(op string) bool { return slices.Contains(g.Allow, op) }

// Grants holds every person's grants in one JSON file, rewritten whole on each change.
type Grants struct {
	mu   sync.Mutex
	path string
	all  map[string]map[string]Grant // person → agent → grant
}

// OpenGrants reads the grants file; a missing file holds no grants.
func OpenGrants(path string) (*Grants, error) {
	g := &Grants{path: path, all: map[string]map[string]Grant{}}
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator's own data path
	if errors.Is(err, fs.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	return g, json.Unmarshal(b, &g.all)
}

// Get returns the grant person gave agent.
func (g *Grants) Get(person, agent string) (Grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	gr, ok := g.all[person][agent]
	return gr, ok
}

// ByClient returns the grant of person's agent that signs in with the OIDC client id.
func (g *Grants) ByClient(person, client string) (Grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, gr := range g.all[person] {
		if client != "" && gr.Client == client {
			return gr, true
		}
	}
	return Grant{}, false
}

// List returns person's grants by agent name.
func (g *Grants) List(person string) []Grant {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []Grant{}
	for _, gr := range g.all[person] {
		out = append(out, gr)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Put sets person's grant for gr.Name.
func (g *Grants) Put(person string, gr Grant) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.all[person] == nil {
		g.all[person] = map[string]Grant{}
	}
	old, had := g.all[person][gr.Name]
	g.all[person][gr.Name] = gr
	if err := g.save(); err != nil {
		if had {
			g.all[person][gr.Name] = old
		} else {
			delete(g.all[person], gr.Name)
		}
		return err
	}
	return nil
}

// Delete removes person's grant for agent; false when there was none.
func (g *Grants) Delete(person, agent string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	old, ok := g.all[person][agent]
	if !ok {
		return false, nil
	}
	delete(g.all[person], agent)
	if err := g.save(); err != nil {
		g.all[person][agent] = old
		return false, err
	}
	return true, nil
}

// save writes the grants with writeAtomic.
func (g *Grants) save() error { return writeAtomic(g.path, g.all) }

// writeAtomic writes v as JSON to a temporary file, syncs it and renames it over path, so a
// crash leaves either the old or the new content.
func writeAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // G304: the operator's own data path
	if err != nil {
		return err
	}
	if _, err = f.Write(append(b, '\n')); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
