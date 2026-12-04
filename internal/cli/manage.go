package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// manageVerb runs action a on the conversations of the arguments and reports done.
func manageVerb(a mail.Action, done string) func(*app, context.Context, *mailCmd) error {
	return func(x *app, ctx context.Context, c *mailCmd) error { return x.manage(ctx, c, a, "", done) }
}

func (a *app) manage(ctx context.Context, c *mailCmd, act mail.Action, folder, done string) error {
	return a.managed(ctx, c, func(cl *client.Client) (client.Managed, []byte, error) { return cl.Manage(ctx, act, c.args, folder) }, done)
}

// managed runs an action on conversations, keeps its undo list and reports it per id.
func (a *app) managed(ctx context.Context, c *mailCmd, run func(*client.Client) (client.Managed, []byte, error), done string) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	res, raw, err := run(cl)
	if err == nil {
		err = saveUndo(res.Undo)
	}
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	n := 0
	for _, r := range res.Results {
		if r.Error == "" {
			n++
		} else {
			_, _ = fmt.Fprintf(a.out, "Skipped %s: %s\n", r.ID, r.Error)
		}
	}
	_, err = fmt.Fprintf(a.out, "%s %d %s. Undo with: fluyo mail undo\n", done, n, plural(n, "conversation"))
	return err
}

func plural(n int, s string) string {
	if n == 1 {
		return s
	}
	return s + "s"
}

// undoFile keeps the undo list of the CLI's last action, beside the config file.
func undoFile() (string, error) {
	p, err := config.Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "undo.json"), nil
}

func saveUndo(before []mail.Before) error {
	p, err := undoFile()
	if err != nil {
		return err
	}
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

func (a *app) mailUndo(ctx context.Context, c *mailCmd) error {
	p, err := undoFile()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p) //nolint:gosec // G304: the CLI's own state file
	var before []mail.Before
	if errors.Is(err, os.ErrNotExist) || err == nil && (json.Unmarshal(b, &before) != nil || len(before) == 0) {
		return errors.New("nothing to undo")
	}
	if err != nil {
		return err
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	if err := cl.Undo(ctx, before); err != nil {
		return a.printDone(c, "", err)
	}
	_ = os.Remove(p)
	return a.printDone(c, fmt.Sprintf("Put %d %s back", len(before), plural(len(before), "message")), nil)
}

func (a *app) mailDelete(ctx context.Context, c *mailCmd) error {
	if !*c.message {
		return a.manage(ctx, c, mail.Delete, "", "Moved to the trash:")
	}
	return a.oneMessage(ctx, c, "message", "Moved "+c.args[0]+" to the trash", func(ctx context.Context, id string) ([]mail.Before, []byte, error) {
		cl, err := a.client(ctx, c)
		if err != nil {
			return nil, nil, err
		}
		return cl.DeleteMessage(ctx, id)
	})
}

func (a *app) mailUnread(ctx context.Context, c *mailCmd) error {
	if !*c.from {
		return a.manage(ctx, c, mail.Unread, "", "Marked unread:")
	}
	return a.oneMessage(ctx, c, "from", "Marked "+c.args[0]+" and every later message unread", func(ctx context.Context, id string) ([]mail.Before, []byte, error) {
		cl, err := a.client(ctx, c)
		if err != nil {
			return nil, nil, err
		}
		return cl.UnreadFrom(ctx, id)
	})
}

// oneMessage runs an action on the one message the arguments name and keeps its undo list.
func (a *app) oneMessage(ctx context.Context, c *mailCmd, flag, done string, run func(context.Context, string) ([]mail.Before, []byte, error)) error {
	if len(c.args) != 1 {
		_, _ = fmt.Fprintf(a.errOut, "fluyo mail %s: --%s takes one message id\n", c.verb.name, flag)
		return errUsage
	}
	before, raw, err := run(ctx, c.args[0])
	if err == nil {
		err = saveUndo(before)
	}
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintln(a.out, done+". Undo with: fluyo mail undo")
	return err
}

func (a *app) mailMove(ctx context.Context, c *mailCmd) error {
	if *c.folder == "" {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail move: --folder is required")
		return errUsage
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	folders, _, err := cl.Folders(ctx)
	if err != nil {
		return err
	}
	for _, f := range folders {
		if f.ID == *c.folder || strings.EqualFold(f.Name, *c.folder) {
			return a.manage(ctx, c, mail.Move, f.ID, "Moved to "+f.Name+":")
		}
	}
	return fmt.Errorf("no folder %q; see `fluyo mail folders`", *c.folder)
}

func (a *app) mailFolders(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	folders, raw, err := cl.Folders(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, f := range folders {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", f.ID, f.Name, f.Role)
	}
	return tw.Flush()
}

func (a *app) mailEmptyTrash(ctx context.Context, c *mailCmd) error {
	if !*c.yes {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail empty-trash: this deletes every message in the trash for good; add --yes to go ahead")
		return errUsage
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	n, raw, err := cl.EmptyTrash(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintf(a.out, "Deleted %d %s for good\n", n, plural(n, "message"))
	return err
}

func (a *app) mailForward(ctx context.Context, c *mailCmd) error {
	if len(c.to) == 0 {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail forward: --to is required")
		return errUsage
	}
	text, err := a.bodyText(c)
	if err != nil {
		return err
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	id, raw, err := cl.Forward(ctx, c.args[0], mail.Draft{To: c.to, Cc: c.cc, Bcc: c.bcc, Subject: *c.subject, Text: text})
	return a.printSent(c, id, raw, err)
}
