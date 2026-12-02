package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/discover"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

const (
	defaultOllama   = "http://127.0.0.1:11434"
	defaultLMStudio = "http://127.0.0.1:1234"
	fixLogin        = "fluyo login <address>"
)

// machine is what discovery reads from this computer; tests swap every part.
type machine struct {
	home      string
	goos      string
	hasEnv    func(string) bool // presence only: no env value reaches discovery
	lookupSRV discover.LookupSRV
	lookPath  func(string) (string, error)
	kubectl   discover.Kubectl
	probe     *http.Client // short timeouts for local runners
}

func realMachine() machine {
	home, _ := os.UserHomeDir()
	return machine{
		home: home, goos: runtime.GOOS,
		hasEnv:    func(k string) bool { return os.Getenv(k) != "" },
		lookupSRV: net.DefaultResolver.LookupSRV,
		lookPath:  exec.LookPath,
		kubectl:   runKubectl,
		probe:     &http.Client{Timeout: 500 * time.Millisecond},
	}
}

// runKubectl keeps kubectl's discovery cache in a temporary directory, so doctor leaves
// ~/.kube untouched.
func runKubectl(ctx context.Context, args ...string) ([]byte, error) {
	cache, err := os.MkdirTemp("", "fluyo-kube-cache")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(cache) }()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "kubectl", append([]string{"--cache-dir", cache}, args...)...).Output() //nolint:gosec // G204: fixed program, fixed args
}

// find resolves a mail address to a server URL and prints every source it tried.
func (a *app) find(ctx context.Context, address string) (string, error) {
	domain, err := discover.Domain(address)
	if err != nil {
		return "", err
	}
	in, err := discover.Find(ctx, a.lookupSRV, a.http, domain)
	for _, at := range in.Attempts {
		_, _ = fmt.Fprintf(a.out, "%s: %s\n", at.Source, at.Result)
	}
	return in.Server, err
}

// check is one line of `fluyo doctor`; its JSON is the stable shape of `doctor --json`.
type check struct {
	Section string `json:"section"`
	Name    string `json:"name"`
	Status  string `json:"status"` // ok, missing or problem
	Detail  string `json:"detail"`
	Fix     string `json:"fix,omitempty"`
}

type checks []check

func (c *checks) add(section, name, status, detail, fix string) {
	*c = append(*c, check{section, name, status, detail, fix})
}

func (a *app) doctor(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	asJSON := fs.Bool("json", false, "print a JSON array")
	server := fs.String("server", "", "server URL instead of the configured one")
	api := apiFlag(fs)
	kubeCtx := fs.String("context", "", "kubectl context instead of the current one")
	ollama := fs.String("ollama-url", "", "Ollama base URL (default "+defaultOllama+")")
	lmstudio := fs.String("lmstudio-url", "", "LM Studio base URL (default "+defaultLMStudio+")")
	if err := parseFlags(fs, args); errors.Is(err, errHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	cfg, cfgErr := config.Load()
	pick := func(vals ...string) string {
		for _, v := range vals {
			if v != "" {
				return strings.TrimRight(v, "/")
			}
		}
		return ""
	}
	var sections [4]checks
	var wg sync.WaitGroup
	for i, f := range []func(*checks){
		func(c *checks) { a.instanceChecks(ctx, c, cfgErr, pick(*server, cfg.Server), pick(*api, cfg.API)) },
		func(c *checks) { a.clusterChecks(ctx, c, pick(*kubeCtx, cfg.KubeContext)) },
		a.toolChecks,
		func(c *checks) {
			a.runnerChecks(ctx, c, pick(*ollama, cfg.OllamaURL, defaultOllama), pick(*lmstudio, cfg.LMStudioURL, defaultLMStudio))
		},
	} {
		wg.Go(func() { f(&sections[i]) })
	}
	wg.Wait()
	all := checks{}
	code := 0
	for _, s := range sections {
		all = append(all, s...)
	}
	for _, c := range sections[0] {
		if c.Status != "ok" {
			code = 1
		}
	}
	if *asJSON {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(all)
		return code
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	last := ""
	for _, c := range all {
		if c.Section != last {
			if last != "" {
				_, _ = fmt.Fprintln(tw)
			}
			_, _ = fmt.Fprintln(tw, c.Section)
			last = c.Section
		}
		fix := ""
		if c.Fix != "" {
			fix = "  → " + c.Fix
		}
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s%s\n", c.Status, c.Name, c.Detail, fix)
	}
	_ = tw.Flush()
	return code
}

func (a *app) instanceChecks(ctx context.Context, c *checks, cfgErr error, server, api string) {
	const s = "Instance"
	path, err := config.Path()
	if err == nil {
		_, err = os.Stat(path)
	}
	switch {
	case cfgErr != nil:
		c.add(s, "config file", "problem", cfgErr.Error(), "")
	case errors.Is(err, os.ErrNotExist):
		c.add(s, "config file", "missing", a.tilde(path)+" does not exist", fixLogin)
	case err != nil:
		c.add(s, "config file", "problem", err.Error(), "")
	default:
		c.add(s, "config file", "ok", a.tilde(path), "")
	}
	switch err := discover.API(ctx, a.probe, api); {
	case api == "":
		c.add(s, "API reachable", "missing", "no Fluyo API configured", `set "api" in the config file, e.g. http://127.0.0.1:31880`)
	case err != nil:
		c.add(s, "API reachable", "problem", api+": "+err.Error(), "kubectl -n fluyo logs deploy/fluyo, or fluyo serve")
	default:
		c.add(s, "API reachable", "ok", api, "")
	}
	if server == "" {
		c.add(s, "server reachable", "missing", "no server configured", fixLogin)
		c.add(s, "logged in", "missing", "no server to log in to", fixLogin)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := discover.WellKnown(ctx, a.http, server); err != nil {
		c.add(s, "server reachable", "problem", server+": "+err.Error(), "check the network, or pass --server <url>")
	} else {
		c.add(s, "server reachable", "ok", server, "")
	}
	if p, err := oidc.Discover(ctx, a.http, server); err != nil {
		c.add(s, "OIDC discovery", "problem", err.Error(), "")
	} else {
		c.add(s, "OIDC discovery", "ok", "issuer "+p.Issuer, "")
	}
	tok, err := loadToken(server)
	switch {
	case errors.Is(err, errLogin):
		c.add(s, "logged in", "missing", "no token for "+server, fixLogin)
	case err != nil:
		c.add(s, "logged in", "problem", "keychain: "+err.Error(), "")
	case !tok.Expired(a.now()):
		c.add(s, "logged in", "ok", "token in keychain, expires "+tok.Expiry.Local().Format(time.DateTime), "")
	case tok.RefreshToken != "":
		c.add(s, "logged in", "ok", "access token expired "+tok.Expiry.Local().Format(time.DateTime)+"; refreshed on the next command", "")
	default:
		c.add(s, "logged in", "missing", "token expired", fixLogin)
	}
}

func (a *app) clusterChecks(ctx context.Context, c *checks, kubeCtx string) {
	const s = "Cluster"
	path, err := a.lookPath("kubectl")
	if err != nil {
		c.add(s, "kubectl", "missing", "not on PATH", "install kubectl (Rancher Desktop ships it)")
		return
	}
	c.add(s, "kubectl", "ok", a.tilde(path), "")
	cl, err := discover.ClusterInfo(ctx, a.kubectl, kubeCtx)
	if err != nil {
		c.add(s, "context", "missing", err.Error(), "kubectl config use-context <name>, or doctor --context <name>")
		return
	}
	c.add(s, "context", "ok", cl.Context, "")
	dist := cl.Distribution
	if cl.Kubelet != "" {
		dist += " (kubelet " + cl.Kubelet + ")"
	}
	if cl.NodesErr != nil {
		c.add(s, "distribution", "problem", dist+"; the API server did not answer", "start the cluster")
		c.add(s, "namespace fluyo", "problem", "unknown: the cluster did not answer", "")
		return
	}
	c.add(s, "distribution", "ok", dist, "")
	if cl.Namespace {
		c.add(s, "namespace fluyo", "ok", "present", "")
	} else {
		c.add(s, "namespace fluyo", "missing", "not found", "sh deploy/install.sh")
	}
}

func (a *app) toolChecks(c *checks) {
	const s = "AI tools"
	for _, t := range discover.AITools(a.home, a.goos) {
		p := a.tilde(t.Path)
		switch {
		case !t.Present:
			c.add(s, t.Name, "missing", "not found ("+p+")", "")
		case t.Registered:
			c.add(s, t.Name, "ok", p+", fluyo MCP server registered", "")
		default:
			c.add(s, t.Name, "missing", p+", no fluyo MCP server", "fluyo mcp install (arrives with issue #9)")
		}
	}
}

func (a *app) runnerChecks(ctx context.Context, c *checks, ollama, lmstudio string) {
	const s = "Model runners"
	for _, r := range []discover.Runner{
		discover.Ollama(ctx, a.probe, ollama),
		discover.LMStudio(ctx, a.probe, lmstudio),
	} {
		if r.Err != nil {
			fix := "ollama serve"
			if r.Name == "LM Studio" {
				fix = "lms server start"
			}
			c.add(s, r.Name, "missing", "not reachable at "+r.URL, fix)
		} else {
			c.add(s, r.Name, "ok", fmt.Sprintf("%s, %d models", r.URL, r.Models), "")
		}
	}
	keys := discover.APIKeys(a.hasEnv)
	for _, k := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"} {
		if keys[k] {
			c.add(s, k, "ok", "set", "")
		} else {
			c.add(s, k, "missing", "not set (optional)", "")
		}
	}
}

func (a *app) tilde(p string) string {
	if a.home != "" && strings.HasPrefix(p, a.home+string(os.PathSeparator)) {
		return "~" + p[len(a.home):]
	}
	return p
}
