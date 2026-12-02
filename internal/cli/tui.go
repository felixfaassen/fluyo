package cli

import (
	"context"
	"errors"
	"flag"
	"net/url"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/tui"
)

// tui runs the terminal UI against the Fluyo API, like `fluyo mail`.
func (a *app) tui(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	api := fs.String("api", "", "Fluyo API `url` (default: config key \"api\")")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if !a.tty {
		return errors.New("fluyo tui needs a terminal; use `fluyo mail` in scripts")
	}
	cl, err := a.apiClient(ctx, *api)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	who := cfg.Server
	if u, err := url.Parse(cfg.Server); err == nil && u.Hostname() != "" {
		who = u.Hostname()
	}
	err = tui.Run(ctx, cl, who)
	if errors.Is(err, client.ErrUnauthorized) {
		return errLogin
	}
	return err
}
