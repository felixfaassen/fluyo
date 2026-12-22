package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// Request headers every client may send; they land in the audit entry.
const (
	HeaderClient      = "Fluyo-Client"      // cli, mcp, web or api (the default)
	HeaderAgent       = "Fluyo-Agent"       // the agent acting, which must match the token's OIDC client
	HeaderInstruction = "Fluyo-Instruction" // the instruction behind the action, at most 1000 characters
)

const maxInstruction = 1000

var clients = []string{"cli", "mcp", "web", "api"}

type (
	identityKey struct{}
	targetsKey  struct{}
	entryKey    struct{} // the operation's audit entry so far, for entries the operation adds
)

// target records what an operation acted on, for its audit entry.
func target(ctx context.Context, v ...string) {
	if p, ok := ctx.Value(targetsKey{}).(*[]string); ok {
		*p = append(*p, v...)
	}
}

// auditor writes exactly one entry per authenticated operation, after the handler, with its
// outcome. It also refuses what an agent was not granted, and logs that refusal.
//
// An entry that cannot be written after the action happened is printed whole to the error log,
// and the log then refuses every later operation with 503 (and /healthz fails, so the pod
// restarts): the action is never silently missing from the record.
func auditor(api huma.API, c Config) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if isPublic(ctx) {
			next(ctx)
			return
		}
		if err := c.Log.Err(); err != nil {
			_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "audit log unavailable")
			return
		}
		id, err := c.Who(ctx.Context(), ctx.Context().Value(tokenKey{}).(string))
		if err != nil {
			// No actor to name, so no entry: nothing happened.
			var se huma.StatusError
			_ = errors.As(apiErr(ctx.Context(), err), &se)
			_ = huma.WriteErr(api, ctx, se.GetStatus(), se.Error())
			return
		}
		op := ctx.Operation().OperationID
		e := audit.Entry{
			Time: time.Now().UTC(), Actor: id.User, ClientID: id.ClientID, Operation: op,
			Client: ctx.Header(HeaderClient), Instruction: ctx.Header(HeaderInstruction),
			RequestID: requestID(ctx.Context()),
		}
		for _, p := range []string{"id", "name"} {
			if v := ctx.Param(p); v != "" {
				e.Targets = append(e.Targets, v)
			}
		}
		status, msg := 0, ""
		if e.Client == "" {
			e.Client = "api"
		}
		if ctx.Context().Value(cookieKey{}) != nil {
			e.Client = "web" // only the web app holds the session cookie
		}
		if !slices.Contains(clients, e.Client) {
			status, msg, e.Client = http.StatusBadRequest, HeaderClient+" must be one of cli, mcp, web, api", "api"
		}
		if n := utf8.RuneCountInString(e.Instruction); n > maxInstruction {
			status, msg = http.StatusBadRequest, fmt.Sprintf("%s is %d characters, at most %d", HeaderInstruction, n, maxInstruction)
			e.Instruction = string([]rune(e.Instruction)[:maxInstruction])
		}
		// The token's OIDC client decides the agent; the header only has to agree with it.
		claimed := ctx.Header(HeaderAgent)
		if g, ok := c.Grants.ByClient(id.User, id.ClientID); ok {
			e.Agent, e.OnBehalfOf = g.Name, id.User
			switch {
			case status != 0:
			case claimed != "" && claimed != g.Name:
				status, msg = http.StatusForbidden, fmt.Sprintf("this token belongs to agent %s, not %s", g.Name, claimed)
			case !g.Allows(op):
				status, msg = http.StatusForbidden, fmt.Sprintf("agent %s may not %s", g.Name, op)
			}
		} else if claimed != "" {
			e.Agent, e.OnBehalfOf = claimed, id.User
			if status == 0 {
				status, msg = http.StatusForbidden, fmt.Sprintf("agent %s has no grant for this token's client", claimed)
			}
		}
		if status == 0 {
			ctx = huma.WithValue(ctx, identityKey{}, id)
			ctx = huma.WithValue(ctx, targetsKey{}, &e.Targets)
			ctx = huma.WithValue(ctx, entryKey{}, e)
			next(ctx)
			status = ctx.Status()
		} else {
			_ = huma.WriteErr(api, ctx, status, msg)
		}
		e.Status = status
		if err := c.Log.Append(e); err != nil {
			b, _ := json.Marshal(e)
			slog.Error("AUDIT ENTRY NOT WRITTEN; the API refuses every operation until it restarts", "err", err, "entry", string(b))
		}
	}
}

// operations returns every operation id of the API, from its OpenAPI document.
func operations(api huma.API) []string {
	var out []string
	for _, p := range api.OpenAPI().Paths {
		for _, o := range []*huma.Operation{p.Get, p.Put, p.Post, p.Delete, p.Patch} {
			if o != nil {
				out = append(out, o.OperationID)
			}
		}
	}
	slices.Sort(out)
	return out
}

type grantsOutput struct {
	Body struct {
		Items []audit.Grant `json:"items" doc:"By agent name"`
	}
}

// AgentName is the agent name path parameter; exported because huma reads only exported embeds.
type AgentName struct {
	Name string `path:"name" pattern:"^[a-z0-9][a-z0-9-]{0,62}$" doc:"Agent name"`
}

func registerAudit(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }

	huma.Register(api, huma.Operation{
		OperationID: "list-audit", Method: http.MethodGet, Path: "/api/v1/audit",
		Summary: "Read the audit log", Tags: []string{"Audit"},
		Description: "Entries where you are the actor or the person an agent acted for, newest first.",
	}, func(ctx context.Context, in *struct {
		Since     time.Time `query:"since" doc:"Only entries at or after this time (RFC 3339)"`
		Until     time.Time `query:"until" doc:"Only entries before this time (RFC 3339)"`
		Agent     string    `query:"agent" maxLength:"63" doc:"Only entries of this agent"`
		Operation string    `query:"operation" maxLength:"63" doc:"Only entries of this operation id"`
		Offset    int       `query:"offset" minimum:"0" default:"0" doc:"Number of entries to skip"`
		Limit     int       `query:"limit" minimum:"1" maximum:"1000" default:"50" doc:"Number of entries to return"`
	}) (*struct {
		Body struct {
			Items []audit.Entry `json:"items" doc:"Newest first"`
		}
	}, error) {
		user := me(ctx)
		all, err := c.Log.Entries(func(e audit.Entry) bool {
			return (e.Actor == user || e.OnBehalfOf == user) &&
				(in.Since.IsZero() || !e.Time.Before(in.Since)) && (in.Until.IsZero() || e.Time.Before(in.Until)) &&
				(in.Agent == "" || e.Agent == in.Agent) && (in.Operation == "" || e.Operation == in.Operation)
		})
		if err != nil {
			slog.Error("reading the audit log", "err", err)
			return nil, huma.Error500InternalServerError("audit log unreadable")
		}
		out := &struct {
			Body struct {
				Items []audit.Entry `json:"items" doc:"Newest first"`
			}
		}{}
		out.Body.Items = all[min(in.Offset, len(all)):min(in.Offset+in.Limit, len(all))]
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-agents", Method: http.MethodGet, Path: "/api/v1/agents",
		Summary: "List the agents you granted operations", Tags: []string{"Agents"},
	}, func(ctx context.Context, _ *struct{}) (*grantsOutput, error) {
		out := &grantsOutput{}
		out.Body.Items = c.Grants.List(me(ctx))
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "put-agent", Method: http.MethodPut, Path: "/api/v1/agents/{name}",
		Summary: "Grant an agent operations", Tags: []string{"Agents"},
		Description: "The agent acts for you with a token issued to its own OIDC client, and may call only the operations listed. " +
			"Replaces an earlier grant of the same name.",
	}, func(ctx context.Context, in *struct {
		AgentName
		Body struct {
			Allow  []string `json:"allow" maxItems:"100" doc:"Operation ids the agent may call"`
			Client string   `json:"client" minLength:"1" maxLength:"255" doc:"OIDC client id the agent signs in with"`
		}
	}) (*struct{ Body audit.Grant }, error) {
		known := operations(api)
		for _, op := range in.Body.Allow {
			if !slices.Contains(known, op) {
				return nil, huma.Error422UnprocessableEntity("unknown operation " + op)
			}
		}
		who := ctx.Value(identityKey{}).(Identity)
		user := who.User
		if in.Body.Client == who.ClientID {
			// Every call you make through this client would then count as the agent's.
			return nil, huma.Error422UnprocessableEntity("client is the one you are signed in with; an agent needs a client registration of its own")
		}
		if g, ok := c.Grants.ByClient(user, in.Body.Client); ok && g.Name != in.Name {
			return nil, huma.Error409Conflict("client already belongs to agent " + g.Name)
		}
		g := audit.Grant{Name: in.Name, Allow: in.Body.Allow, Client: in.Body.Client}
		if g.Allow == nil {
			g.Allow = []string{}
		}
		if err := c.Grants.Put(user, g); err != nil {
			slog.Error("saving a grant", "err", err)
			return nil, huma.Error500InternalServerError("grant not saved")
		}
		return &struct{ Body audit.Grant }{g}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-agent", Method: http.MethodDelete, Path: "/api/v1/agents/{name}", DefaultStatus: http.StatusNoContent,
		Summary: "Revoke an agent's grant", Tags: []string{"Agents"},
	}, func(ctx context.Context, in *AgentName) (*struct{}, error) {
		ok, err := c.Grants.Delete(me(ctx), in.Name)
		if err != nil {
			slog.Error("deleting a grant", "err", err)
			return nil, huma.Error500InternalServerError("grant not deleted")
		}
		if !ok {
			return nil, huma.Error404NotFound("no agent " + in.Name)
		}
		return nil, nil
	})
}

// errWebFirst: only the web session's token may create the key (oidc.WebScopes).
var errWebFirst = errors.New("no scheduler key yet")

// schedulerKey creates the account's scheduler key on its first reminder, with the web session's
// token, and writes that as an audit entry of its own (create-scheduler-key). Before that key
// exists, a reminder from the CLI or an agent is a 409; a web session from before the security
// scope is a 403, and the web app asks the person to sign in again.
func schedulerKey(ctx context.Context, c Config, x Mailer) error {
	if c.Scheduler == nil {
		return nil
	}
	web := ctx.Value(cookieKey{}) != nil
	e, _ := ctx.Value(entryKey{}).(audit.Entry)
	created, err := c.Scheduler.Ensure(ctx.Value(identityKey{}).(Identity).User, func() (string, error) {
		if !web {
			return "", errWebFirst
		}
		return x.SchedulerKey(ctx)
	})
	if errors.Is(err, errWebFirst) {
		return huma.Error409Conflict("Set your first reminder in the web app; after that Remind me works here too.")
	}
	if !created && err == nil {
		return nil
	}
	e.Time, e.Operation, e.Targets, e.Status = time.Now().UTC(), "create-scheduler-key", nil, http.StatusCreated
	switch {
	case errors.Is(err, mail.ErrForbidden):
		c.Scheduler.refuse(ctx.Value(identityKey{}).(Identity).User)
		e.Status, err = http.StatusForbidden, huma.Error403Forbidden("Sign in again to let Fluyo bring messages back.")
	case err != nil:
		e.Status = http.StatusBadGateway
	}
	if aerr := c.Log.Append(e); aerr != nil {
		b, _ := json.Marshal(e)
		slog.Error("AUDIT ENTRY NOT WRITTEN", "err", aerr, "entry", string(b))
	}
	if e.Status == http.StatusBadGateway {
		return apiErr(ctx, err)
	}
	return err
}

// updatesKey creates the account's scheduler key on a visit to Updates in the web app, so the
// scheduler splits new newsletters into their stories as they arrive. Best effort: without the key
// a newsletter is split when it is first read, so a failure is logged (and audited by
// schedulerKey) and the page loads anyway. After a refusal the visits stop asking, so Updates
// adds no audit entry per page.
func updatesKey(ctx context.Context, c Config, x Mailer) {
	if c.Scheduler == nil || ctx.Value(cookieKey{}) == nil {
		return
	}
	if user := ctx.Value(identityKey{}).(Identity).User; c.Scheduler.Has(user) || c.Scheduler.Refused(user) {
		return
	}
	if err := schedulerKey(ctx, c, x); err != nil {
		slog.Info("scheduler key on a visit to Updates: new newsletters are split when read", "err", err)
	}
}

// follow applies mail.Follow on list-stream for an account the scheduler does not tick, so a new
// message ends a reminder and joins To reply and Keep there too, each change a scheduler entry.
// shortcut: without a scheduler key this runs only when a list is read, so the change waits for
// the next look at a list; the first reminder in the web app creates the key and the tick.
func follow(ctx context.Context, c Config, x Mailer) {
	user := ctx.Value(identityKey{}).(Identity).User
	if c.Scheduler != nil && c.Scheduler.Has(user) || !c.follows.due(user, time.Now()) {
		return
	}
	if err := followed(ctx, c.Log, time.Now, user, x); err != nil {
		slog.Warn("following new messages on list", "err", err, "request_id", requestID(ctx)) // the list still loads
	}
}

// followTimes keeps the lazy follow check to once a minute per person, the scheduler's cadence:
// a page load lists every stream, and two clients listing at once would apply the same changes.
type followTimes struct {
	mu sync.Mutex
	at map[string]time.Time
}

// claim counts user's check as run now, whatever ran before.
func (f *followTimes) claim(user string, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at[user] = now
}

// due reports whether user's check may run now, and if so counts it as run.
func (f *followTimes) due(user string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if now.Sub(f.at[user]) < time.Minute {
		return false
	}
	f.at[user] = now
	return true
}
