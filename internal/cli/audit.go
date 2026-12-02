package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
	apiserver "github.com/felixfaassen/fluyo/internal/server"
)

// serveConfig opens the audit log and the grants in data, the config directory when empty.
func (a *app) serveConfig(server, data string) (apiserver.Config, error) {
	if data == "" {
		p, err := config.Path()
		if err != nil {
			return apiserver.Config{}, err
		}
		data = filepath.Dir(p)
	}
	log, err := audit.Open(filepath.Join(data, "audit.jsonl"))
	if err != nil {
		return apiserver.Config{}, err
	}
	grants, err := audit.OpenGrants(filepath.Join(data, "grants.json"))
	if err != nil {
		return apiserver.Config{}, err
	}
	return apiserver.Config{
		Open: func(tok string) apiserver.Mailer {
			return mail.New(&jmap.Client{HTTP: a.http, Server: server, Token: tok})
		},
		Who: apiserver.Introspect(a.http, server, a.now), Log: log, Grants: grants,
	}, nil
}

// apiFlag adds --api to fs; apiBase resolves it.
func apiFlag(fs *flag.FlagSet) *string {
	return fs.String("api", "", "Fluyo API base URL, e.g. http://127.0.0.1:31880 (default: config key api)")
}

// shortcut: a minimal API helper for audit and agent; move these commands onto internal/client once it is on main.
func (a *app) api(ctx context.Context, flagAPI, method, path string, in, out any) error {
	base := strings.TrimRight(flagAPI, "/")
	if base == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		base = strings.TrimRight(cfg.API, "/")
	}
	if base == "" {
		return errors.New(`no Fluyo API: pass --api <url> or set "api" in the config file; run ` + "`fluyo serve`" + ` for a local one`)
	}
	_, tok, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set(apiserver.HeaderClient, "cli")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for env, h := range map[string]string{"FLUYO_AGENT": apiserver.HeaderAgent, "FLUYO_INSTRUCTION": apiserver.HeaderInstruction} {
		if v := os.Getenv(env); v != "" {
			req.Header.Set(h, v)
		}
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized {
		return errLogin
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Detail string `json:"detail"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&e)
		return fmt.Errorf("API: %s (HTTP %d)", e.Detail, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (a *app) printJSON(v any) error {
	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *app) audit(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	base := apiFlag(fs)
	since := fs.String("since", "", "only entries at or after this time (RFC 3339)")
	until := fs.String("until", "", "only entries before this time (RFC 3339)")
	agent := fs.String("agent", "", "only entries of this agent")
	op := fs.String("operation", "", "only entries of this operation id")
	limit := fs.Int("limit", 50, "number of entries")
	asJSON := fs.Bool("json", false, "print a JSON array")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	q := url.Values{"limit": {fmt.Sprint(*limit)}}
	for k, v := range map[string]string{"since": *since, "until": *until, "agent": *agent, "operation": *op} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var out struct {
		Items []audit.Entry `json:"items"`
	}
	if err := a.api(ctx, *base, http.MethodGet, "/api/v1/audit?"+q.Encode(), nil, &out); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(out.Items)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TIME\tACTOR\tAGENT\tFOR\tCLIENT\tOPERATION\tSTATUS\tTARGETS\tINSTRUCTION")
	for _, e := range out.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", e.Time.Local().Format("2006-01-02 15:04:05"),
			e.Actor, dash(e.Agent), dash(e.OnBehalfOf), e.Client, e.Operation, e.Status, dash(strings.Join(e.Targets, ",")), dash(e.Instruction))
	}
	return tw.Flush()
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

const agentUsage = `Usage:
  fluyo agent grant <name> --allow <op,...> --client <oidc client id>
  fluyo agent list [--json]
  fluyo agent revoke <name>
`

func (a *app) agent(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "list" && len(args) < 2) {
		_, _ = fmt.Fprint(a.errOut, agentUsage)
		return errUsage
	}
	fs := flag.NewFlagSet("agent "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	base := apiFlag(fs)
	rest := args[1:]
	name := ""
	if args[0] != "list" {
		name, rest = args[1], args[2:]
	}
	switch args[0] {
	case "grant":
		allow := fs.String("allow", "", "comma-separated operation ids the agent may call")
		client := fs.String("client", "", "OIDC client id the agent signs in with")
		if err := fs.Parse(rest); err != nil {
			return errUsage
		}
		if *client == "" {
			_, _ = fmt.Fprint(a.errOut, "fluyo agent grant: --client is required\n"+agentUsage)
			return errUsage
		}
		if cfg, err := config.Load(); err == nil && cfg.Clients[cfg.Server] == *client {
			_, _ = fmt.Fprintln(a.errOut, "fluyo agent grant: --client is the fluyo CLI's own client; every command you run would count as the agent's. "+
				"The agent needs a client registration of its own.")
			return errUsage
		}
		ops := []string{}
		for _, op := range strings.Split(*allow, ",") {
			if op = strings.TrimSpace(op); op != "" {
				ops = append(ops, op)
			}
		}
		var g audit.Grant
		if err := a.api(ctx, *base, http.MethodPut, "/api/v1/agents/"+url.PathEscape(name),
			map[string]any{"allow": ops, "client": *client}, &g); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.out, "Agent %s may: %s\n", g.Name, dash(strings.Join(g.Allow, ", ")))
		return nil
	case "list":
		asJSON := fs.Bool("json", false, "print a JSON array")
		if err := fs.Parse(rest); err != nil {
			return errUsage
		}
		var out struct {
			Items []audit.Grant `json:"items"`
		}
		if err := a.api(ctx, *base, http.MethodGet, "/api/v1/agents", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			return a.printJSON(out.Items)
		}
		tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "AGENT\tALLOW\tCLIENT")
		for _, g := range out.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", g.Name, dash(strings.Join(g.Allow, ",")), g.Client)
		}
		return tw.Flush()
	case "revoke":
		if err := fs.Parse(rest); err != nil {
			return errUsage
		}
		if err := a.api(ctx, *base, http.MethodDelete, "/api/v1/agents/"+url.PathEscape(name), nil, nil); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.out, "Revoked agent %s\n", name)
		return nil
	default:
		_, _ = fmt.Fprint(a.errOut, agentUsage)
		return errUsage
	}
}
