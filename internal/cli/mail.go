package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	netmail "net/mail"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/drive"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// anyArgs is the nargs of a verb that checks its own arguments.
const anyArgs = -1 << 30

// errHelp means help was asked for and printed.
var errHelp = errors.New("help")

// mailVerb is one `fluyo mail` subcommand; ops are the API operations it calls.
type mailVerb struct {
	name, args, summary, example string
	nargs                        int // a negative nargs is a minimum: -2 means two or more; anyArgs takes any number
	ops                          []string
	run                          func(a *app, ctx context.Context, c *mailCmd) error
	flags                        func(c *mailCmd)
}

var mailVerbs = []mailVerb{
	{name: "list", args: "[--stream S | --folder ID] [--limit N] [--offset N]", summary: "newest conversations in a stream (default inbox) or a folder, with the number of messages in each",
		example: "fluyo mail list --stream newsenders --limit 5", ops: []string{"list-stream", "list-folder"},
		flags: func(c *mailCmd) {
			c.stream = c.String("stream", string(mail.Inbox), "inbox, newsenders, updates, receipts, toreply, keep, remind, archive or trash")
			c.folder = c.String("folder", "", "a folder `id` from `fluyo mail folders`, in place of --stream")
			c.pageFlags()
		}, run: (*app).mailList},
	{name: "read", args: "<id>", summary: "headers, text body and attachments of a message", nargs: 1,
		example: "fluyo mail read eaaaaab", ops: []string{"read-message"}, run: (*app).mailRead},
	{name: "thread", args: "<thread-id>", summary: "every message of a conversation, oldest first, your sent replies included", nargs: 1,
		example: "fluyo mail thread taaaaab", ops: []string{"read-thread"}, run: (*app).mailThread},
	{name: "seen", args: "<id> [--off]", summary: "mark the conversation of a message as seen, or the message as unseen with --off", nargs: 1,
		example: "fluyo mail seen eaaaaab --off", ops: []string{"put-seen", "delete-seen"},
		flags: (*mailCmd).offFlag, run: func(a *app, ctx context.Context, c *mailCmd) error {
			cl, err := a.client(ctx, c)
			if err != nil {
				return err
			}
			done := "Marked " + c.args[0] + " as seen"
			if *c.off {
				done = "Marked " + c.args[0] + " as unseen"
			}
			return a.printDone(c, done, cl.Seen(ctx, c.args[0], !*c.off))
		}},
	{name: "search", args: "<text> [--from S] [--has-attachment] [--in PLACE] [--limit N] [--offset N]",
		summary: "find conversations by words in the subject, text, attachment names and senders, in every stream, pile, the Archive and the trash; " +
			"the text may carry from:, has:attachment and in:, and its last word also matches the start of a word", nargs: 1,
		example: `fluyo mail search "pakhuis from:ruben in:archive"`, ops: []string{"search"},
		flags: func(c *mailCmd) {
			c.sender = c.String("from", "", "only mail from this sender: a name or an address, or part of one")
			c.attached = c.Bool("has-attachment", false, "only mail with an attachment")
			c.in = c.String("in", "", "only mail in this place: inbox, newsenders, updates, receipts, remind, toreply, keep, archive, trash, spam, sent or a folder name")
			c.pageFlags()
		}, run: (*app).mailSearch},
	{name: "send", args: "--to <addr>... [--cc <addr>...] [--bcc <addr>...] --subject <s> [--attach <file>...] [--body <text> | --body-file <path>]",
		summary: "send a new message; the body comes from stdin without --body or --body-file",
		example: `fluyo mail send --to alice@example.com --subject "Lunch" --body "Noon?"`, ops: []string{"send-message", "upload-attachment"},
		flags: func(c *mailCmd) {
			c.Func("to", "recipient, `addr` or \"Name <addr>\"; repeat or separate with commas", c.addrs(&c.to))
			c.Func("cc", "cc recipient, like --to", c.addrs(&c.cc))
			c.bccFlag()
			c.subject = c.String("subject", "", "subject")
			c.Func("attach", "attach the file at `path`; repeat for more files, up to the mail server's upload limit each", func(v string) error {
				c.attach = append(c.attach, v)
				return nil
			})
			c.bodyFlags()
		}, run: (*app).mailSend},
	{name: "files", args: "[--query <text>] [--type pdf|image|sheet|doc|other] [--limit N] [--cursor C]",
		summary: "the files people sent you, newest first, with sender, date and message; --query finds a part of a name, a sender, or words inside the files",
		example: "fluyo mail files --type pdf --query invoice", ops: []string{"list-files"},
		flags: func(c *mailCmd) {
			c.query = c.String("query", "", "words in a file's name, its sender, or inside its message's files")
			c.kind = c.String("type", "", "only pdf, image, sheet (spreadsheets), doc (documents) or other")
			c.cursor = c.String("cursor", "", "continue where a listing said More: ended")
			c.limit = c.Int("limit", 20, "number of files, 1 to 100")
		}, run: (*app).mailFiles},
	{name: "download", args: "<blobId> [-o path] [--name N] [--type T]", summary: "download a file by the blobId `fluyo mail files` or `fluyo mail read` shows; to stdout without -o", nargs: 1,
		example: "fluyo mail download Bxyz -o invoice.pdf", ops: []string{"download-file"},
		flags: func(c *mailCmd) {
			c.output = c.String("o", "", "write the file to `path`")
			c.query = c.String("name", "", "the file's name, for the mail server")
			c.kind = c.String("type", "", "the file's media type, for the mail server")
		}, run: (*app).mailDownload},
	{name: "draft", args: "list | show <id> | delete <id>", summary: "your drafts, saved in Fluyo or any other mail app: list them, show one whole, or discard one for good",
		nargs: -1, example: "fluyo mail draft show eaaaaab", ops: []string{"list-drafts", "read-draft", "delete-draft"},
		flags: (*mailCmd).pageFlags, run: (*app).mailDraft},
	{name: "updates", args: "[--limit N] [--offset N] | stories [--limit N] [--offset N] | stories <message-id> | read <id>... | hide <sender|@domain> | show <sender|@domain> | hidden | images [sender|@domain] | block-images <sender|@domain>",
		summary: "Updates newest first, each message in full as text; stories lists each newsletter's stories with their title, lead and link, or reads one newsletter's stories whole; read marks updates read (undo with fluyo mail undo); " +
			"hide and show take a sender out of the reading view or put them back, their mail stays in Updates; hidden lists them; " +
			"images lets a sender's pictures on the web load in the web app (or lists those senders), block-images blocks them again",
		nargs: anyArgs, example: "fluyo mail updates --limit 5", ops: []string{"read-updates", "list-stories", "read-stories", "mark-read", "hide-sender", "show-sender", "list-hidden", "show-images", "block-images", "list-image-senders"},
		flags: func(c *mailCmd) {
			// read-updates takes at most 50: whole messages are larger than list lines.
			c.limit = c.Int("limit", 10, "number of updates or stories, 1 to 50")
			c.offset = c.Int("offset", 0, "number of updates or stories to skip")
		}, run: (*app).mailUpdates},
	{name: "reply", args: "<id> [--bcc <addr>...] [--body <text> | --body-file <path>]", summary: "reply to the sender; the body comes from stdin without a flag", nargs: 1,
		example: `fluyo mail reply eaaaaab --body "Thanks!"`, ops: []string{"reply"}, flags: func(c *mailCmd) {
			c.bccFlag()
			c.bodyFlags()
		}, run: (*app).mailReply},
	{name: "decide", args: "<sender|@domain> in|updates|receipts|block", summary: "decide on a sender waiting in New senders, or on anyone at a domain", nargs: 2,
		example: "fluyo mail decide news@example.com updates", ops: []string{"decide-sender"}, run: (*app).mailDecide},
	{name: "stream", args: "<sender|@domain> inbox|updates|receipts", summary: "change the stream a sender's mail goes to", nargs: 2,
		example: "fluyo mail stream news@example.com receipts", ops: []string{"move-sender"}, run: (*app).mailStream},
	{name: "undecide", args: "<sender|@domain>", summary: "undo the decision on a sender: their mail waits in New senders again", nargs: 1,
		example: "fluyo mail undecide news@example.com", ops: []string{"undecide-sender"}, run: (*app).mailUndecide},
	{name: "clear", args: "updates|receipts", summary: "move every message of Updates or Receipts to the Archive folder; prints their ids", nargs: 1,
		example: "fluyo mail clear updates", ops: []string{"clear-stream"}, run: (*app).mailClear},
	{name: "restore", args: "<id>... | updates|receipts <id>...", summary: "bring conversations back from the Archive, the trash or Junk to their stream; " +
		"with updates or receipts first, undo a clear", nargs: -1,
		example: "fluyo mail restore eaaaaab", ops: []string{"restore", "restore-stream"}, run: (*app).mailRestore},
	{name: "archive", args: "<id>...", summary: "archive the conversations of these messages: out of every stream and pile, into the Archive folder", nargs: -1,
		example: "fluyo mail archive eaaaaab eaaaaac", ops: []string{"archive"}, run: manageVerb(mail.Archive, "Archived")},
	{name: "delete", args: "<id>... | --message <id>", summary: "move the conversations of these messages to the trash; --message deletes that one message only", nargs: -1,
		example: "fluyo mail delete eaaaaab", ops: []string{"delete", "delete-message"},
		flags: func(c *mailCmd) {
			c.message = c.Bool("message", false, "delete this one message, not its conversation")
		}, run: (*app).mailDelete},
	{name: "spam", args: "<id>...", summary: "mark the conversations of these messages as spam: they move to the Junk folder", nargs: -1,
		example: "fluyo mail spam eaaaaab", ops: []string{"spam"}, run: manageVerb(mail.Spam, "Marked as spam")},
	{name: "unread", args: "<id>... | --from <id>", summary: "mark the conversations of these messages unread; --from marks that message and every later one", nargs: -1,
		example: "fluyo mail unread --from eaaaaab", ops: []string{"mark-unread", "unread-from"},
		flags: func(c *mailCmd) { c.from = c.Bool("from", false, "from this message on, not the whole conversation") }, run: (*app).mailUnread},
	{name: "move", args: "<id>... --folder <name|id>", summary: "move the conversations of these messages to a folder", nargs: -1,
		example: `fluyo mail move eaaaaab --folder "Belastingen 2026"`, ops: []string{"move", "list-folders"},
		flags: func(c *mailCmd) {
			c.folder = c.String("folder", "", "folder `name` or id, as `fluyo mail folders` lists it")
		}, run: (*app).mailMove},
	{name: "undo", args: "", summary: "undo the last archive, delete, spam, unread, move, restore, to-reply, keep or remind made with this CLI", nargs: 0,
		example: "fluyo mail undo", ops: []string{"undo"}, run: (*app).mailUndo},
	{name: "folders", args: "", summary: "the folders: the Inbox, the Archive, the trash, Junk and the folders made in any mail app", nargs: 0,
		example: "fluyo mail folders", ops: []string{"list-folders"}, run: (*app).mailFolders},
	{name: "empty-trash", args: "--yes", summary: "delete every message in the trash for good; there is no undo", nargs: 0,
		example: "fluyo mail empty-trash --yes", ops: []string{"empty-trash"},
		flags: func(c *mailCmd) { c.yes = c.Bool("yes", false, "yes, delete them for good") }, run: (*app).mailEmptyTrash},
	{name: "forward", args: "<id> --to <addr>... [--cc <addr>...] [--bcc <addr>...] [--subject <s>] [--body <text> | --body-file <path>]",
		summary: "forward a message with its attachments; your text comes from --body, --body-file or stdin", nargs: 1,
		example: `fluyo mail forward eaaaaab --to ines@example.com --body "FYI"`, ops: []string{"forward"},
		flags: func(c *mailCmd) {
			c.Func("to", "recipient, `addr` or \"Name <addr>\"; repeat or separate with commas", c.addrs(&c.to))
			c.Func("cc", "cc recipient, like --to", c.addrs(&c.cc))
			c.bccFlag()
			c.subject = c.String("subject", "", "subject (default: Fwd: and the original subject)")
			c.bodyFlags()
		}, run: (*app).mailForward},
	{name: "to-reply", args: "<id>... [--off]", summary: "add the conversations of these messages to To reply, or take them out with --off", nargs: -1,
		example: "fluyo mail to-reply eaaaaab eaaaaac", ops: []string{"put-to-reply", "delete-to-reply"},
		flags: (*mailCmd).offFlag, run: func(a *app, ctx context.Context, c *mailCmd) error {
			return a.mailPile(ctx, c, mail.ToReply, time.Time{})
		}},
	{name: "keep", args: "<id>... [--off]", summary: "add the conversations of these messages to Keep, or take them out with --off", nargs: -1,
		example: "fluyo mail keep eaaaaab --off", ops: []string{"put-keep", "delete-keep"},
		flags: (*mailCmd).offFlag, run: func(a *app, ctx context.Context, c *mailCmd) error {
			return a.mailPile(ctx, c, mail.Keep, time.Time{})
		}},
	{name: "remind", args: "<id>... <when> | <id>... --off", summary: "take the conversations of these messages out of the Inbox until <when>: later, tomorrow, next-week, " +
		"a duration such as 2h, or a time such as \"2026-12-14 08:00\"; --off brings them back now", nargs: -1,
		example: "fluyo mail remind eaaaaab eaaaaac tomorrow", ops: []string{"put-remind", "delete-remind"},
		flags: (*mailCmd).offFlag, run: (*app).mailRemind},
}

// mailCmd is one parsed `fluyo mail <verb>` command line.
type mailCmd struct {
	*flag.FlagSet
	verb           mailVerb
	args           []string
	json           *bool
	api            *string
	stream         *string
	limit, offset  *int
	to, cc, bcc    []jmap.Address
	subject        *string
	body, bodyFile *string
	off            *bool
	folder         *string
	message, from  *bool
	yes            *bool
	sender, in     *string // search filters
	attached       *bool
	attach         []string // files for send
	kind, query    *string  // files filters
	cursor, output *string
	cal            calCmd            // fluyo calendar and fluyo contacts
	policy         policyCmd         // fluyo admin booking
	style          styleCmd          // fluyo booking set-style and fluyo admin booking set-style
	groups         []drive.GroupLink // fluyo admin drive folder
	days, keep     *int              // fluyo admin drive set-retention
}

func (c *mailCmd) pageFlags() {
	c.limit = c.Int("limit", 20, "number of messages, 1 to 100")
	c.offset = c.Int("offset", 0, "number of messages to skip")
}

func (c *mailCmd) bodyFlags() {
	c.body = c.String("body", "", "message text")
	c.bodyFile = c.String("body-file", "", "read the message text from `path`")
}

func (c *mailCmd) bccFlag() {
	c.Func("bcc", "blind copy recipient, like --to; no recipient sees the address", c.addrs(&c.bcc))
}

func (c *mailCmd) offFlag() { c.off = c.Bool("off", false, "take the message out instead") }

func (c *mailCmd) addrs(dst *[]jmap.Address) func(string) error {
	return func(v string) error {
		l, err := netmail.ParseAddressList(v)
		if err != nil {
			return err
		}
		for _, x := range l {
			*dst = append(*dst, jmap.Address{Name: x.Name, Email: x.Address})
		}
		return nil
	}
}

func (a *app) mail(ctx context.Context, args []string) error {
	return a.verbs(ctx, "mail", mailVerbs, args)
}

// verbs runs `fluyo <group> <verb>`, one of verbs; mail, calendar and contacts share it.
func (a *app) verbs(ctx context.Context, group string, verbs []mailVerb, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		w := a.out
		if len(args) == 0 {
			w = a.errOut
		}
		_, _ = fmt.Fprintf(w, "Usage: fluyo %s <verb> [flags]\n\nVerbs:\n", group)
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		for _, v := range verbs {
			_, _ = fmt.Fprintf(tw, "  %s\t%s\n", v.name, v.summary)
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintf(w, "\nEvery verb takes --json and --api <url>. `fluyo %s <verb> --help` shows its flags.\n", group)
		if len(args) == 0 {
			return errUsage
		}
		return nil
	}
	for _, v := range verbs {
		if v.name == args[0] {
			c, err := a.parseVerb(group, v, args[1:])
			if err != nil {
				return err
			}
			err = v.run(a, ctx, c)
			if errors.Is(err, client.ErrUnauthorized) {
				return errLogin
			}
			return err
		}
	}
	_, _ = fmt.Fprintf(a.errOut, "fluyo %s: unknown verb %q; see `fluyo %s --help`\n", group, args[0], group)
	return errUsage
}

// parseVerb parses the flags of verb v, which may come before, between or after its arguments.
func (a *app) parseVerb(group string, v mailVerb, args []string) (*mailCmd, error) {
	c := &mailCmd{FlagSet: flag.NewFlagSet(group+" "+v.name, flag.ContinueOnError), verb: v}
	c.SetOutput(a.errOut)
	c.Usage = func() {
		_, _ = fmt.Fprintf(c.Output(), "Usage: fluyo %s %s %s\n\n%s.\n\nExample:\n  %s\n\nFlags:\n", group, v.name, v.args, v.summary, v.example)
		c.PrintDefaults()
	}
	c.json = c.Bool("json", false, "print the API's JSON")
	c.api = c.String("api", "", "Fluyo API `url` (default: config key \"api\")")
	if v.flags != nil {
		v.flags(c)
	}
	for {
		if err := c.Parse(args); errors.Is(err, flag.ErrHelp) {
			return nil, errHelp
		} else if err != nil {
			return nil, errUsage
		}
		if c.NArg() == 0 {
			break
		}
		c.args = append(c.args, c.Arg(0))
		args = c.Args()[1:]
	}
	if n := len(c.args); v.nargs != anyArgs && (v.nargs >= 0 && n != v.nargs || v.nargs < 0 && n < -v.nargs) {
		_, _ = fmt.Fprintf(a.errOut, "Usage: fluyo %s %s %s\n", group, v.name, v.args)
		return nil, errUsage
	}
	if c.limit != nil && (*c.limit < 1 || *c.limit > 100) {
		_, _ = fmt.Fprintf(a.errOut, "fluyo %s %s: --limit must be 1 to 100\n", group, v.name)
		return nil, errUsage
	}
	return c, nil
}

// client returns an API client for the logged-in user.
func (a *app) client(ctx context.Context, c *mailCmd) (*client.Client, error) {
	return a.apiClient(ctx, *c.api)
}

// apiClient returns an API client for the logged-in user; api is the --api flag, empty for config key api.
func (a *app) apiClient(ctx context.Context, api string) (*client.Client, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if api == "" {
		api = cfg.API
	}
	if !strings.HasPrefix(api, "https://") && !strings.HasPrefix(api, "http://") {
		p, _ := config.Path()
		return nil, fmt.Errorf("no Fluyo API set: pass --api <url> or set \"api\" in %s; "+
			"for a local API run `fluyo serve` and pass --api http://127.0.0.1:8080", p)
	}
	_, tok, err := a.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	return client.New(a.http, api, tok, "cli"), nil
}

func (a *app) page(c *mailCmd) mail.Page { return mail.Page{Limit: *c.limit, Offset: *c.offset} }

func (a *app) mailList(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	if *c.folder != "" {
		items, raw, err := cl.ListFolder(ctx, *c.folder, a.page(c))
		return a.printList(c, items, raw, err)
	}
	items, raw, err := cl.List(ctx, mail.Stream(*c.stream), a.page(c))
	return a.printList(c, items, raw, err)
}

func (a *app) mailSearch(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	q := mail.Query{Text: c.args[0], From: *c.sender, HasAttachment: *c.attached, In: *c.in}
	items, raw, err := cl.Search(ctx, q, a.page(c))
	return a.printList(c, items, raw, err)
}

// mailFiles lists files; it calls again while a filtered page comes back short, so --limit holds.
func (a *app) mailFiles(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	q, cursor := mail.FileQuery{Text: *c.query, Kind: mail.Kind(*c.kind)}, *c.cursor
	var all mail.Files
	for {
		page, raw, err := cl.Files(ctx, q, cursor, *c.limit-len(all.Files))
		if err != nil {
			return a.printJSON(raw, err)
		}
		all.Files, all.Next, cursor = append(all.Files, page.Files...), page.Next, page.Next
		if cursor == "" || len(all.Files) >= *c.limit {
			break
		}
	}
	if *c.json { // the pages as one
		raw, _ := json.Marshal(all)
		return a.printJSON(raw, nil)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, f := range all.Files {
		mark := ""
		if f.Inside {
			mark = "  (words found inside this mail's files)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s%s\n", f.BlobID, f.ReceivedAt.Local().Format("2006-01-02"), f.Kind, size(f.Size), names(f.From), f.Name, mark)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(all.Files) == 0 && all.Next == "" {
		_, _ = fmt.Fprintln(a.errOut, "No files.")
	}
	if all.Next != "" {
		_, _ = fmt.Fprintf(a.errOut, "More: fluyo mail files --cursor %s\n", all.Next)
	}
	return nil
}

// size is a byte count for people: 840 KB, 2.4 MB.
func size(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1f MB", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%d KB", n/1_000)
	}
	return fmt.Sprintf("%d B", n)
}

func (a *app) mailDownload(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	if *c.output == "" || *c.output == "-" {
		return cl.Download(ctx, c.args[0], *c.query, *c.kind, a.out)
	}
	f, err := os.Create(*c.output)
	if err != nil {
		return err
	}
	if err := cl.Download(ctx, c.args[0], *c.query, *c.kind, f); err != nil {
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

func (a *app) printList(c *mailCmd, items []mail.Summary, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, it := range items {
		mark, subject := " ", it.Subject
		if it.Unread {
			mark = "*"
		}
		who := it.From
		if len(it.Participants) > 0 { // a conversation: everyone who wrote in it
			who = it.Participants
		}
		if it.Count > 1 {
			subject = fmt.Sprintf("%s (%d)", subject, it.Count)
		}
		if it.In != "" { // a search result: where it is
			where := []string{cmp.Or(it.Folder, it.In)}
			for _, p := range it.Piles {
				where = append(where, string(p))
			}
			subject += "  [" + strings.Join(where, ", ") + "]"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", mark, it.ID, it.ReceivedAt.Local().Format("2006-01-02 15:04"), names(who), subject)
	}
	return tw.Flush()
}

func (a *app) mailRead(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	m, raw, err := cl.Read(ctx, c.args[0])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	a.printMessage(m)
	return nil
}

func (a *app) mailThread(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	items, raw, err := cl.Thread(ctx, c.args[0])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	for i, m := range items {
		if i > 0 {
			_, _ = fmt.Fprintln(a.out, "\n"+strings.Repeat("─", 40)+"\n")
		}
		a.printMessage(m)
	}
	return nil
}

func (a *app) printMessage(m mail.Message) {
	tw := tabwriter.NewWriter(a.out, 0, 4, 1, ' ', 0)
	for _, h := range [][2]string{
		{"From", addrList(m.From)}, {"To", addrList(m.To)}, {"Cc", addrList(m.Cc)}, {"Reply-To", addrList(m.ReplyTo)},
		{"Date", m.ReceivedAt.Local().Format("2006-01-02 15:04")}, {"Subject", m.Subject}, {"Id", m.ID},
		{"Streams", strings.Join(streamNames(m.Streams), ", ")},
	} {
		if h[1] != "" {
			_, _ = fmt.Fprintf(tw, "%s:\t%s\n", h[0], h[1])
		}
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(a.out, "\n%s\n", strings.TrimRight(m.Text, "\n"))
	if len(m.Attachments) > 0 {
		_, _ = fmt.Fprintln(a.out, "\nAttachments:")
		for _, at := range m.Attachments {
			_, _ = fmt.Fprintf(a.out, "  %s (%s, %d bytes)\n", at.Name, at.Type, at.Size)
		}
	}
}

// names is the names of l, or the address where a name is missing, comma-separated.
func names(l []jmap.Address) string {
	s := make([]string, len(l))
	for i, x := range l {
		s[i] = x.Name
		if s[i] == "" {
			s[i] = x.Email
		}
	}
	return strings.Join(s, ", ")
}

func addrList(l []jmap.Address) string {
	s := make([]string, len(l))
	for i, x := range l {
		s[i] = x.Email
		if x.Name != "" {
			s[i] = x.Name + " <" + x.Email + ">"
		}
	}
	return strings.Join(s, ", ")
}

func streamNames(l []mail.Stream) []string {
	s := make([]string, len(l))
	for i, x := range l {
		s[i] = string(x)
	}
	return s
}

func (a *app) mailSend(ctx context.Context, c *mailCmd) error {
	if len(c.to) == 0 || *c.subject == "" {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail send: --to and --subject are required")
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
	var atts []mail.Attachment
	for _, path := range c.attach {
		at, err := upload(ctx, cl, path)
		if err != nil {
			return err
		}
		atts = append(atts, at)
	}
	id, raw, err := cl.Send(ctx, mail.Draft{To: c.to, Cc: c.cc, Bcc: c.bcc, Subject: *c.subject, Text: text, Attachments: atts})
	return a.printSent(c, id, raw, err)
}

func (a *app) mailReply(ctx context.Context, c *mailCmd) error {
	text, err := a.bodyText(c)
	if err != nil {
		return err
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	id, raw, err := cl.Reply(ctx, c.args[0], mail.Draft{Bcc: c.bcc, Text: text})
	return a.printSent(c, id, raw, err)
}

func (a *app) printSent(c *mailCmd, id string, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintf(a.out, "Sent %s\n", id)
	return err
}

// bodyText takes the message text from --body, --body-file or stdin, in that order.
func (a *app) bodyText(c *mailCmd) (string, error) {
	switch {
	case *c.body != "" && *c.bodyFile != "":
		_, _ = fmt.Fprintf(a.errOut, "fluyo mail %s: give --body or --body-file, not both\n", c.verb.name)
		return "", errUsage
	case *c.body != "":
		return *c.body, nil
	case *c.bodyFile != "":
		b, err := os.ReadFile(*c.bodyFile)
		return string(b), err
	}
	if f, ok := a.in.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			_, _ = fmt.Fprintln(a.errOut, "Type the message, then Ctrl-D on a new line:")
		}
	}
	if a.in == nil {
		return "", errors.New("no message text: give --body or --body-file")
	}
	b, err := io.ReadAll(a.in)
	return string(b), err
}

func (a *app) mailDecide(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	return a.printDone(c, fmt.Sprintf("Decided on %s: %s", c.args[0], c.args[1]),
		cl.Decide(ctx, c.args[0], mail.Decision(c.args[1])))
}

func (a *app) mailStream(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	return a.printDone(c, fmt.Sprintf("Mail from %s now goes to %s", c.args[0], c.args[1]),
		cl.MoveToStream(ctx, c.args[0], mail.Stream(c.args[1])))
}

func (a *app) mailUndecide(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	return a.printDone(c, "Mail from "+c.args[0]+" waits in New senders again", cl.Undecide(ctx, c.args[0]))
}

func (a *app) mailClear(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	ids, raw, err := cl.Clear(ctx, mail.Stream(c.args[0]))
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, _ = fmt.Fprintf(a.out, "Cleared %d messages from %s. Undo with: fluyo mail restore %s <id>...\n", len(ids), c.args[0], c.args[0])
	for _, id := range ids {
		_, _ = fmt.Fprintln(a.out, id)
	}
	return nil
}

func (a *app) mailRestore(ctx context.Context, c *mailCmd) error {
	if s := c.args[0]; s != string(mail.Updates) && s != string(mail.Receipts) {
		return manageVerb(mail.Restore, "Restored")(a, ctx, c)
	}
	if len(c.args) < 2 {
		_, _ = fmt.Fprintf(a.errOut, "Usage: fluyo mail restore %s\n", c.verb.args)
		return errUsage
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	skipped, raw, err := cl.Restore(ctx, mail.Stream(c.args[0]), c.args[1:])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, _ = fmt.Fprintf(a.out, "Restored %d messages to %s\n", len(c.args)-1-len(skipped), c.args[0])
	for _, id := range skipped {
		_, _ = fmt.Fprintf(a.out, "Skipped %s: not in the Archive folder\n", id)
	}
	return nil
}

// mailPile puts the conversations of the arguments on pile p, or takes them off with --off.
func (a *app) mailPile(ctx context.Context, c *mailCmd, p mail.Stream, at time.Time) error {
	name := map[mail.Stream]string{mail.ToReply: "To reply", mail.Keep: "Keep", mail.Remind: "Remind me"}[p]
	done := "Added to " + name + ":"
	switch {
	case *c.off && p == mail.Remind:
		done = "Brought back to the Inbox:"
	case *c.off:
		done = "Took out of " + name + ":"
	case p == mail.Remind:
		done = "Reminding you at " + at.Format("Mon 2 Jan 15:04") + ":"
	}
	return a.managed(ctx, c, func(cl *client.Client) (client.Managed, []byte, error) { return cl.Pile(ctx, p, !*c.off, at, c.args) }, done)
}

// printDone reports a write without a response body: the message, or {} with --json.
func (a *app) printDone(c *mailCmd, msg string, err error) error {
	if err != nil || *c.json {
		return a.printJSON(nil, err)
	}
	_, err = fmt.Fprintln(a.out, msg)
	return err
}

// printJSON passes the API's JSON through, indented; an empty body prints {}.
func (a *app) printJSON(raw []byte, err error) error {
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, bytes.TrimSpace(raw), "", "  "); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err = a.out.Write(buf.Bytes())
	return err
}

func (a *app) mailRemind(ctx context.Context, c *mailCmd) error {
	if len(c.args) < 1 || !*c.off && len(c.args) < 2 {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail remind: give <id>... <when>, or <id>... --off")
		return errUsage
	}
	var at time.Time
	if !*c.off {
		var err error
		if at, err = parseWhen(c.args[len(c.args)-1], a.now()); err != nil {
			_, _ = fmt.Fprintf(a.errOut, "fluyo mail remind: %v\n", err)
			return errUsage
		}
		c.args = c.args[:len(c.args)-1]
	}
	return a.mailPile(ctx, c, mail.Remind, at)
}

// parseWhen reads a reminder time in local time, with the moments the web's Remind me offers:
// later (17:00 today), tomorrow (08:00), next-week (Monday 08:00).
func parseWhen(s string, now time.Time) (time.Time, error) {
	day := func(d time.Time, h int) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), h, 0, 0, 0, d.Location())
	}
	switch s {
	case "later":
		if !day(now, 17).After(now) {
			return time.Time{}, errors.New("later is 17:00 today; use tomorrow")
		}
		return day(now, 17), nil
	case "tomorrow":
		return day(now.AddDate(0, 0, 1), 8), nil
	case "next-week":
		return day(now.AddDate(0, 0, 7-(int(now.Weekday())+6)%7), 8), nil
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now.Add(d), nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			if layout == "2006-01-02" {
				t = t.Add(8 * time.Hour)
			}
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is no time: use later, tomorrow, next-week, a duration such as 2h, or 2026-12-14 08:00", s)
}
