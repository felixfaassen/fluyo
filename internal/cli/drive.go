package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/rclone/rclone/fs"

	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/drive"
)

// driveVerbs are the verbs of `fluyo drive`; mount and token have flags of their own and run
// before these are parsed (drive).
var driveVerbs = []mailVerb{
	{name: "list", args: "[path]", summary: "the files and folders in a folder of the drive; without a path the top-level folders you may open and People, your own folder's home",
		nargs: anyArgs, example: "fluyo drive list /Clients/Acme", ops: []string{"list-drive"}, run: (*app).driveList},
	{name: "search", args: "<text> [--limit N]", summary: "paths in the folders you may open whose name holds the text, case ignored", nargs: 1,
		example: "fluyo drive search offer", ops: []string{"search-drive"},
		flags: func(c *mailCmd) { c.limit = c.Int("limit", 50, "number of paths, 1 to 500") }, run: (*app).driveSearch},
	{name: "versions", args: "<path>", summary: "the saved versions of a file, oldest first", nargs: 1,
		example: "fluyo drive versions /Clients/Acme/offer.docx", ops: []string{"list-drive-versions"}, run: (*app).driveVersions},
	{name: "version", args: "<path> <id> [-o path]", summary: "download one version of a file by the id `fluyo drive versions` shows; to stdout without -o", nargs: 2,
		example: "fluyo drive version /Clients/Acme/offer.docx 1765314240000000000 -o offer-old.docx", ops: []string{"read-drive-version"},
		flags: func(c *mailCmd) { c.output = c.String("o", "", "write the version to `path`") }, run: (*app).driveVersion},
	{name: "restore", args: "<path> <id>", nargs: 2,
		summary: "put one version of a file back by the id `fluyo drive versions` shows; the restore is a new version and every version stays; a deleted file comes back",
		example: "fluyo drive restore /Clients/Acme/offer.docx 1765314240000000000", ops: []string{"restore-drive-version"}, run: (*app).driveRestore},
	{name: "mount", args: "[flags] <mountpoint>", summary: "mount the drive with rclone: NFS on macOS, FUSE on Linux, WinFsp on Windows; see fluyo drive mount --help"},
	{name: "token", summary: "print an access token for the drive (rclone runs it to sign in)"},
}

func (a *app) drive(ctx context.Context, args []string) error {
	if len(args) > 0 {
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
	}
	return a.verbs(ctx, "drive", driveVerbs, args)
}

func (a *app) driveList(ctx context.Context, c *mailCmd) error {
	if len(c.args) > 1 {
		return a.usageErr(c, "give one path")
	}
	path := "/"
	if len(c.args) == 1 {
		path = c.args[0]
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	items, raw, err := cl.DriveList(ctx, path)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, it := range items {
		name, size := it.Name, strconv.FormatInt(it.Size, 10)
		if it.Dir {
			name, size = name+"/", "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", it.Modified.Local().Format("2006-01-02 15:04"), size, name)
	}
	return tw.Flush()
}

func (a *app) driveSearch(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	items, raw, err := cl.DriveSearch(ctx, c.args[0], *c.limit)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	for _, p := range items {
		_, _ = fmt.Fprintln(a.out, p)
	}
	return nil
}

func (a *app) driveVersions(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	items, raw, err := cl.DriveVersions(ctx, c.args[0])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, v := range items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", v.ID, v.Time.Local().Format("2006-01-02 15:04:05"), v.Size, v.By)
	}
	return tw.Flush()
}

func (a *app) driveVersion(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	if *c.output == "" || *c.output == "-" {
		return cl.DriveVersion(ctx, c.args[0], c.args[1], a.out)
	}
	f, err := os.Create(*c.output)
	if err != nil {
		return err
	}
	if err := cl.DriveVersion(ctx, c.args[0], c.args[1], f); err != nil {
		_ = f.Close()
		_ = os.Remove(*c.output) // no half file left behind
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.errOut, "Saved %s\n", *c.output)
	return nil
}

func (a *app) driveRestore(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	v, raw, err := cl.RestoreDriveVersion(ctx, c.args[0], c.args[1])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintf(a.out, "Restored %s from version %s as version %s\n", c.args[0], c.args[1], v.ID)
	return err
}

// adminDriveVerbs are the verbs of `fluyo admin drive`.
var adminDriveVerbs = []mailVerb{
	{name: "folders", summary: "the drive's top-level folders and the groups that open each", example: "fluyo admin drive folders",
		ops: []string{"list-drive-folders"}, run: (*app).adminDriveFolders},
	{name: "folder", args: "<name> [--write <group>]... [--read <group>]...", nargs: 1,
		summary: "create a top-level folder, or replace the groups that open it: each group by its mail address in Stalwart; none leaves it to no one",
		example: "fluyo admin drive folder Clients --write sales@example.com --read board@example.com", ops: []string{"put-drive-folder"},
		flags: func(c *mailCmd) {
			add := func(acc drive.Access) func(string) error {
				return func(v string) error {
					c.groups = append(c.groups, drive.GroupLink{Group: v, Access: acc})
					return nil
				}
			}
			c.Func("write", "a group whose members open the folder and change what is in it, by its `address`; repeat for more", add(drive.Write))
			c.Func("read", "a group whose members open the folder and download from it, by its `address`; repeat for more", add(drive.Read))
		}, run: (*app).adminDriveFolder},
	{name: "remove", args: "<name>", nargs: 1, summary: "remove an empty top-level folder", example: "fluyo admin drive remove Old",
		ops: []string{"delete-drive-folder"}, run: func(a *app, ctx context.Context, c *mailCmd) error {
			cl, err := a.client(ctx, c)
			if err != nil {
				return err
			}
			return a.printDone(c, "Removed "+c.args[0], cl.DeleteDriveFolder(ctx, c.args[0]))
		}},
	{name: "locks", summary: "the locks programs hold on files and folders, with who holds each and until when", example: "fluyo admin drive locks",
		ops: []string{"list-drive-locks"}, run: (*app).adminDriveLocks},
	{name: "unlock", args: "<path>", nargs: 1, summary: "break every lock on exactly this path, whoever holds it",
		example: "fluyo admin drive unlock /Clients/Acme/offer.docx", ops: []string{"break-drive-lock"},
		run: func(a *app, ctx context.Context, c *mailCmd) error {
			cl, err := a.client(ctx, c)
			if err != nil {
				return err
			}
			n, raw, err := cl.BreakDriveLock(ctx, c.args[0])
			if err != nil || *c.json {
				return a.printJSON(raw, err)
			}
			_, err = fmt.Fprintf(a.out, "Broke %d lock(s) on %s\n", n, c.args[0])
			return err
		}},
	{name: "retention", summary: "how long the drive keeps versions: the days and the most per file", example: "fluyo admin drive retention",
		ops: []string{"get-drive-retention"}, run: func(a *app, ctx context.Context, c *mailCmd) error {
			cl, err := a.client(ctx, c)
			if err != nil {
				return err
			}
			r, raw, err := cl.DriveRetention(ctx)
			return a.printRetention(c, r, raw, err)
		}},
	{name: "set-retention", args: "[--days N] [--max N]",
		summary: "set how long the drive keeps versions; what the new rule no longer keeps is removed at once. A flag left out keeps its value",
		example: "fluyo admin drive set-retention --days 730 --max 200", ops: []string{"get-drive-retention", "set-drive-retention"},
		flags: func(c *mailCmd) {
			c.days = c.Int("days", 0, "remove versions older than this many days, 1 to 3650")
			c.keep = c.Int("max", 0, "keep at most this many versions per file, 1 to 10000")
		}, run: (*app).adminDriveSetRetention},
	{name: "hand-over", args: "<user>", nargs: 1, summary: "take over the own folder of a person who left: People/<user>, renamed to <user> (left <date>), passes to you",
		example: "fluyo admin drive hand-over anna@example.com", ops: []string{"hand-over-drive-folder"},
		run: func(a *app, ctx context.Context, c *mailCmd) error {
			cl, err := a.client(ctx, c)
			if err != nil {
				return err
			}
			folder, raw, err := cl.HandOverDriveFolder(ctx, c.args[0])
			if err != nil || *c.json {
				return a.printJSON(raw, err)
			}
			_, err = fmt.Fprintln(a.out, folder+" is yours now")
			return err
		}},
}

func (a *app) printRetention(c *mailCmd, r drive.Retention, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintf(a.out, "Versions are kept %d days, at most %d per file; the newest version of a file always stays\n", r.Days, r.Max)
	return err
}

func (a *app) adminDriveSetRetention(ctx context.Context, c *mailCmd) error {
	if *c.days == 0 && *c.keep == 0 {
		return a.usageErr(c, "give --days, --max or both")
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	r, raw, err := cl.DriveRetention(ctx)
	if err != nil {
		return a.printJSON(raw, err)
	}
	if *c.days != 0 {
		r.Days = *c.days
	}
	if *c.keep != 0 {
		r.Max = *c.keep
	}
	r, raw, err = cl.SetDriveRetention(ctx, r)
	return a.printRetention(c, r, raw, err)
}

func (a *app) printFolders(c *mailCmd, fs []drive.TopFolder, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, f := range fs {
		var gs []string
		for _, g := range f.Groups {
			gs = append(gs, g.Group+" ("+string(g.Access)+")")
		}
		if len(gs) == 0 {
			gs = []string{"no groups"}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", f.Name, strings.Join(gs, ", "))
	}
	return tw.Flush()
}

func (a *app) adminDriveFolders(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	fs, raw, err := cl.DriveFolders(ctx)
	return a.printFolders(c, fs, raw, err)
}

func (a *app) adminDriveFolder(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	f, raw, err := cl.PutDriveFolder(ctx, c.args[0], c.groups)
	return a.printFolders(c, []drive.TopFolder{f}, raw, err)
}

func (a *app) adminDriveLocks(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	ls, raw, err := cl.DriveLocks(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, l := range ls {
		_, _ = fmt.Fprintf(tw, "%s\t%s\tuntil %s\tdepth %s\n", l.Path, l.User, l.Expires.Local().Format("2006-01-02 15:04"), l.Depth)
	}
	return tw.Flush()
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
