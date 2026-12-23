package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/felixfaassen/fluyo/deploy"
)

// Version is the Fluyo release, set at build time with
// -ldflags "-X github.com/felixfaassen/fluyo/internal/cli.Version=v0.1.0".
var Version = "dev"

// devImage is the API image in deploy/fluyo/fluyo.yaml; each build pins it to its own Version, so
// `fluyo upgrade` raises the API together with the engines.
const devImage = "ghcr.io/felixfaassen/fluyo:dev"

func pin(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte(devImage), []byte("ghcr.io/felixfaassen/fluyo:"+Version))
}

// engine is one image an embedded manifest pins; Name is its directory in deploy/.
type engine struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

// engines reads the image references from the manifests embedded in this binary.
func engines() ([]engine, error) {
	var out []engine
	err := fs.WalkDir(deploy.Files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".yaml" {
			return err
		}
		b, err := deploy.Files.ReadFile(p)
		if err != nil {
			return err
		}
		for _, l := range strings.Split(string(pin(b)), "\n") {
			if img, ok := strings.CutPrefix(strings.TrimSpace(l), "image: "); ok {
				out = append(out, engine{Name: path.Dir(p), Image: strings.TrimSpace(img)})
			}
		}
		return nil
	})
	return out, err
}

func (a *app) version(args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	es, err := engines()
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Version string   `json:"version"`
			Engines []engine `json:"engines"`
		}{Version, es})
	}
	if a.tty {
		banner(a.out, true) // the banner's line names the version
	} else {
		_, _ = fmt.Fprintf(a.out, "fluyo %s\n", Version)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, e := range es {
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", e.Name, e.Image)
	}
	return tw.Flush()
}

// upgrade installs or upgrades the instance to the manifests embedded in this binary: it writes
// them to a temporary directory and runs their install.sh, then smoke-test.sh.
func (a *app) upgrade(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	kctx := fs.String("context", envOr("FLUYO_CONTEXT", "rancher-desktop"), "kubectl context of the cluster")
	yes := fs.Bool("yes", false, "apply without asking")
	withDrive := fs.Bool("drive", false, "switch the drive on, with its volume fluyo-drive; it stays on once the volume exists")
	withDocs := fs.Bool("documents", false, "switch browser editing on: Collabora Online in the instance; it stays on until --no-documents")
	noDocs := fs.Bool("no-documents", false, "switch browser editing off: remove Collabora Online (it keeps no files)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *withDocs && *noDocs {
		_, _ = fmt.Fprintln(a.errOut, "fluyo upgrade: --documents and --no-documents exclude each other")
		return errUsage
	}
	targets, err := engines()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "kubectl", "--context", *kctx, "-n", "fluyo", "get", "deploy", "-o", //nolint:gosec // G204: fixed program, the context is the user's own flag
		`jsonpath={range .items[*]}{.metadata.name}{" "}{.spec.template.spec.containers[0].image}{"\n"}{end}`)
	cmd.Stderr = a.errOut
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("reading the running engines on context %s: %w", *kctx, err)
	}
	// shortcut: matches a Deployment to its engine by name and reads its first container; fine while each engine is one Deployment named after its directory.
	current := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if name, img, ok := strings.Cut(l, " "); ok {
			current[name] = img
		}
	}
	_, _ = fmt.Fprintf(a.out, "Context %s, target fluyo %s\n", *kctx, Version)
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ENGINE\tCURRENT\tTARGET")
	for _, e := range targets {
		cur := current[e.Name]
		if cur == "" {
			cur = "(not installed)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", e.Name, cur, e.Image)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if !*yes {
		_, _ = fmt.Fprint(a.out, "Continue? [y/N] ")
		answer, _ := bufio.NewReader(a.in).ReadString('\n')
		if ans := strings.ToLower(strings.TrimSpace(answer)); ans != "y" && ans != "yes" {
			return errors.New("upgrade cancelled; nothing changed")
		}
	}
	dir, err := os.MkdirTemp("", "fluyo-deploy-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.CopyFS(dir, deploy.Files); err != nil {
		return err
	}
	const api = "fluyo/fluyo.yaml"
	b, err := deploy.Files.ReadFile(api)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, api), pin(b), 0o600); err != nil {
		return err
	}
	for _, script := range []string{"install.sh", "smoke-test.sh"} {
		args := []string{filepath.Join(dir, script), "--context", *kctx}
		if *withDrive {
			args = append(args, "--drive")
		}
		switch {
		case *withDocs:
			args = append(args, "--documents")
		case *noDocs:
			args = append(args, "--no-documents")
		}
		cmd := exec.CommandContext(ctx, "sh", args...) //nolint:gosec // G204: fixed scripts from this binary
		cmd.Stdout, cmd.Stderr = a.out, a.errOut
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", script, err)
		}
	}
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
