package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rclone/rclone/fs"

	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/drive"
)

const driveUsage = `Usage: fluyo drive <verb> [flags]

The drive prototype (spike, off unless the instance runs serve --drive-dir).

Verbs:
  mount [flags] <mountpoint>  mount the drive with rclone: NFS on macOS, FUSE on Linux, WinFsp on Windows
  token                       print an access token for the drive (rclone runs it to sign in)
`

func (a *app) drive(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(a.out, driveUsage)
		if len(args) == 0 {
			return errUsage
		}
		return errHelp
	}
	switch args[0] {
	case "token":
		_, tok, err := a.accessToken(ctx)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(a.out, tok)
		return nil
	case "mount":
		return a.driveMount(ctx, args[1:])
	}
	_, _ = fmt.Fprintf(a.errOut, "fluyo drive: unknown verb %q\n\n%s", args[0], driveUsage)
	return errUsage
}

func (a *app) driveMount(ctx context.Context, args []string) error {
	fset := flag.NewFlagSet("drive mount", flag.ContinueOnError)
	fset.SetOutput(a.errOut)
	base := apiFlag(fset)
	user := fset.String("user", "", "sign in with Basic as this account, the password (an app password) from env FLUYO_DRIVE_PASSWORD; default: the token of fluyo login")
	cacheDir := fset.String("cache-dir", "", "directory of the file cache (default: rclone's cache directory)")
	cacheMax := fset.String("cache-max-size", "10G", "size the file cache may reach before the oldest unused files are evicted")
	dirCache := fset.Duration("dir-cache-time", 10*time.Second, "how long a folder listing is trusted before the server is asked again")
	if err := parseFlags(fset, args); err != nil {
		return err
	}
	if fset.NArg() != 1 {
		_, _ = fmt.Fprintln(a.errOut, "fluyo drive mount: give one mountpoint, e.g. fluyo drive mount ~/Fluyo")
		return errUsage
	}
	var size fs.SizeSuffix
	if err := size.Set(*cacheMax); err != nil {
		_, _ = fmt.Fprintln(a.errOut, "fluyo drive mount: --cache-max-size is a size such as 500M or 10G")
		return errUsage
	}
	api := *base
	if api == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		api = cfg.API
	}
	if !strings.HasPrefix(api, "https://") && !strings.HasPrefix(api, "http://") {
		return errors.New("no Fluyo API set: pass --api <url>")
	}
	c := drive.MountConfig{
		URL: strings.TrimRight(api, "/") + "/dav/drive/", Mountpoint: fset.Arg(0),
		CacheDir: *cacheDir, CacheMaxSize: int64(size), DirCacheTime: *dirCache,
	}
	if *user != "" {
		c.User, c.Password = *user, os.Getenv("FLUYO_DRIVE_PASSWORD")
		if c.Password == "" {
			return errors.New("--user needs the password in env FLUYO_DRIVE_PASSWORD")
		}
	} else {
		if _, _, err := a.accessToken(ctx); err != nil {
			return err
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		c.TokenCommand = []string{exe, "drive", "token"}
	}
	_, _ = fmt.Fprintf(a.out, "Mounting %s on %s; Ctrl-C unmounts\n", c.URL, c.Mountpoint)
	return drive.Mount(ctx, c)
}
