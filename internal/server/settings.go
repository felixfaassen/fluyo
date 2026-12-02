package server

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

type mcpSetting struct {
	Body struct {
		Enabled bool `json:"enabled" doc:"AI tools may use your mail through /mcp"`
	}
}

func registerSettings(api huma.API, c Config) {
	me := func(ctx context.Context) string { return ctx.Value(identityKey{}).(Identity).User }

	huma.Register(api, huma.Operation{
		OperationID: "get-settings-mcp", Method: http.MethodGet, Path: "/api/v1/settings/mcp",
		Summary: "Whether AI tools may use your mail through MCP", Tags: []string{"Settings"},
		Description: "Off until you switch it on. The instance's administrator can also switch MCP off for everyone.",
	}, func(ctx context.Context, _ *struct{}) (*mcpSetting, error) {
		out := &mcpSetting{}
		if c.Settings != nil {
			out.Body.Enabled = c.Settings.Get(me(ctx)).MCP
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "put-settings-mcp", Method: http.MethodPut, Path: "/api/v1/settings/mcp",
		Summary: "Let AI tools use your mail through MCP, or stop them", Tags: []string{"Settings"},
	}, func(ctx context.Context, in *mcpSetting) (*mcpSetting, error) {
		if c.Settings == nil {
			return nil, huma.Error500InternalServerError("setting not saved")
		}
		s := c.Settings.Get(me(ctx))
		s.MCP = in.Body.Enabled
		if err := c.Settings.Put(me(ctx), s); err != nil {
			slog.Error("saving a setting", "err", err)
			return nil, huma.Error500InternalServerError("setting not saved")
		}
		return in, nil
	})
}

// MCPEnabled reports whether person switched MCP on; false without settings.
func (c Config) MCPEnabled(person string) bool {
	return c.Settings != nil && c.Settings.Get(person).MCP
}
