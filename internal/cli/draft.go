package cli

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// upload sends the file at path to attach, its type taken from its extension.
func upload(ctx context.Context, cl *client.Client, path string) (mail.Attachment, error) {
	f, err := os.Open(filepath.Clean(path)) // the person names their own file to attach
	if err != nil {
		return mail.Attachment{}, err
	}
	defer func() { _ = f.Close() }()
	a, _, err := cl.Upload(ctx, filepath.Base(path), mime.TypeByExtension(filepath.Ext(path)), f)
	if err != nil {
		return mail.Attachment{}, fmt.Errorf("attach %s: %w", path, err)
	}
	return a, nil
}

func (a *app) mailDraft(ctx context.Context, c *mailCmd) error {
	sub, want := "", 1
	if len(c.args) > 0 {
		sub = c.args[0]
	}
	if sub == "show" || sub == "delete" {
		want = 2
	}
	if (sub != "list" && want == 1) || len(c.args) != want {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail draft: list, show <id> or delete <id>")
		return errUsage
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	switch sub {
	case "show":
		d, raw, err := cl.ReadDraft(ctx, c.args[1])
		if err != nil || *c.json {
			return a.printJSON(raw, err)
		}
		tw := tabwriter.NewWriter(a.out, 0, 4, 1, ' ', 0)
		for _, h := range [][2]string{
			{"To", addrList(d.To)}, {"Cc", addrList(d.Cc)}, {"Bcc", addrList(d.Bcc)}, {"Subject", d.Subject},
			{"Saved", d.SavedAt.Local().Format("2006-01-02 15:04")}, {"Id", d.ID},
		} {
			if h[1] != "" {
				_, _ = fmt.Fprintf(tw, "%s:\t%s\n", h[0], h[1])
			}
		}
		for _, at := range d.Attachments {
			_, _ = fmt.Fprintf(tw, "Attachment:\t%s (%s, %d bytes)\n", at.Name, at.Type, at.Size)
		}
		_ = tw.Flush()
		_, err = fmt.Fprintf(a.out, "\n%s\n", d.Text)
		return err
	case "delete":
		if err := cl.DeleteDraft(ctx, c.args[1]); err != nil {
			return err
		}
		_, err = fmt.Fprintf(a.out, "Discarded %s\n", c.args[1])
		return err
	}
	items, raw, err := cl.Drafts(ctx, mail.Page{Offset: *c.offset, Limit: *c.limit})
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, d := range items {
		subject := d.Subject
		if subject == "" {
			subject = "(no subject)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", d.ID, d.SavedAt.Local().Format("2006-01-02 15:04"), addrList(d.To), subject)
	}
	return tw.Flush()
}
