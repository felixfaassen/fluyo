// Package documents is Fluyo's side of Collabora Online, the engine that edits Office files in the
// browser: where it runs, and what it opens, read from its WOPI discovery. `fluyo serve
// --documents-url` names it; without one, browser editing is off. See docs/architecture.md.
package documents

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Collabora is the Collabora Online that `fluyo serve` reaches, by its base URL inside the cluster.
type Collabora struct {
	// URL is the base address, without a trailing slash (http://collabora:9980).
	URL  string
	HTTP *http.Client
}

// New returns the Collabora at url; nil when url is empty, which means browser editing is off.
func New(url string, hc *http.Client) *Collabora {
	url = strings.TrimRight(strings.TrimSpace(url), "/")
	if url == "" {
		return nil
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Collabora{URL: url, HTTP: hc}
}

// Discovery is what Collabora's /hosting/discovery offers: per file extension, per action (edit,
// view, view_comment, ...), the editor's address in the browser. The addresses carry the host
// Collabora is reached on from the browser (its server_name), which differs from URL.
type Discovery struct {
	Actions map[string]map[string]string
}

// URL returns the editor's address for action on files with extension ext (without the dot).
func (d Discovery) URL(ext, action string) (string, bool) {
	u, ok := d.Actions[strings.ToLower(ext)][action]
	return u, ok
}

// discoveryXML is the WOPI discovery document: net zones, apps, actions.
type discoveryXML struct {
	Zones []struct {
		Apps []struct {
			Actions []struct {
				Name string `xml:"name,attr"`
				Ext  string `xml:"ext,attr"`
				URL  string `xml:"urlsrc,attr"`
			} `xml:"action"`
		} `xml:"app"`
	} `xml:"net-zone"`
}

// maxDiscovery bounds the discovery document; Collabora's is about 50 KB.
const maxDiscovery = 4 << 20

// Discovery fetches and parses Collabora's WOPI discovery.
func (c *Collabora) Discovery(ctx context.Context) (Discovery, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/hosting/discovery", nil)
	if err != nil {
		return Discovery{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Discovery{}, fmt.Errorf("collabora discovery: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Discovery{}, fmt.Errorf("collabora discovery: HTTP %d", resp.StatusCode)
	}
	return parse(io.LimitReader(resp.Body, maxDiscovery))
}

func parse(r io.Reader) (Discovery, error) {
	var x discoveryXML
	if err := xml.NewDecoder(r).Decode(&x); err != nil {
		return Discovery{}, fmt.Errorf("collabora discovery: %w", err)
	}
	d := Discovery{Actions: map[string]map[string]string{}}
	for _, z := range x.Zones {
		for _, a := range z.Apps {
			for _, act := range a.Actions {
				if act.Ext == "" || act.Name == "" || act.URL == "" {
					continue
				}
				ext := strings.ToLower(act.Ext)
				if d.Actions[ext] == nil {
					d.Actions[ext] = map[string]string{}
				}
				if _, seen := d.Actions[ext][act.Name]; !seen {
					d.Actions[ext][act.Name] = act.URL
				}
			}
		}
	}
	if len(d.Actions) == 0 {
		return Discovery{}, errors.New("collabora discovery: no actions")
	}
	return d, nil
}
