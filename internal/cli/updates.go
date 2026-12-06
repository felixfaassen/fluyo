package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// mailUpdates reads Updates as text, marks updates read, hides or shows senders in the reading
// view, and lets a sender's pictures load or blocks them.
func (a *app) mailUpdates(ctx context.Context, c *mailCmd) error {
	sub := ""
	if len(c.args) > 0 {
		sub = c.args[0]
	}
	ok := map[string]bool{"": len(c.args) == 0, "hidden": len(c.args) == 1, "stories": len(c.args) <= 2, "read": len(c.args) > 1,
		"hide": len(c.args) == 2, "show": len(c.args) == 2, "images": len(c.args) <= 2, "block-images": len(c.args) == 2}[sub]
	if !ok {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail updates: no argument, stories [message-id], hidden, read <id>..., hide <sender>, show <sender>, images [sender] or block-images <sender>")
		return errUsage
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	switch sub {
	case "read":
		before, raw, err := cl.MarkRead(ctx, c.args[1:])
		if err == nil {
			err = saveUndo(before)
		}
		if err != nil || *c.json {
			return a.printJSON(raw, err)
		}
		_, err = fmt.Fprintf(a.out, "Marked %d %s read. Undo with: fluyo mail undo\n", len(before), plural(len(before), "update"))
		return err
	case "hide":
		return a.printDone(c, "Hidden from the reading view: "+c.args[1]+". Their mail stays in Updates. Show again with: fluyo mail updates show "+c.args[1],
			cl.Hide(ctx, c.args[1], true))
	case "show":
		return a.printDone(c, "Shown in the reading view again: "+c.args[1], cl.Hide(ctx, c.args[1], false))
	case "images":
		if len(c.args) == 2 {
			return a.printDone(c, "Pictures from "+c.args[1]+" load from now on. Block them again with: fluyo mail updates block-images "+c.args[1],
				cl.ShowImages(ctx, c.args[1], true))
		}
		senders, raw, err := cl.ImageSenders(ctx)
		if err != nil || *c.json {
			return a.printJSON(raw, err)
		}
		_, err = fmt.Fprint(a.out, strings.Join(append(senders, ""), "\n"))
		return err
	case "block-images":
		return a.printDone(c, "Pictures from "+c.args[1]+" are blocked again.", cl.ShowImages(ctx, c.args[1], false))
	case "stories":
		var items []mail.Story
		var raw []byte
		if len(c.args) == 2 {
			items, raw, err = cl.Stories(ctx, c.args[1])
		} else {
			items, raw, err = cl.UpdateStories(ctx, mail.Page{Offset: *c.offset, Limit: *c.limit})
		}
		if err != nil || *c.json {
			return a.printJSON(raw, err)
		}
		for _, s := range items {
			state := "read"
			if s.Unread {
				state = "unread"
			}
			_, _ = fmt.Fprintf(a.out, "%s · %s · %s\n%s\n", addrList([]jmap.Address{s.Sender}), s.ReceivedAt.Local().Format("2006-01-02 15:04"), state, s.Title)
			if text := strings.TrimSpace(s.PlainText()); text != "" {
				_, _ = fmt.Fprintln(a.out, "\n"+text+"\n")
			} else if s.Lead != "" {
				_, _ = fmt.Fprintln(a.out, s.Lead)
			}
			if s.Link != "" {
				_, _ = fmt.Fprintf(a.out, "Read on %s: %s\n", s.Site, s.Link)
			}
			_, _ = fmt.Fprintf(a.out, "Story %s of message %s\n\n", s.ID, s.MessageID)
		}
		return nil
	case "hidden":
		senders, raw, err := cl.Hidden(ctx)
		if err != nil || *c.json {
			return a.printJSON(raw, err)
		}
		_, err = fmt.Fprint(a.out, strings.Join(append(senders, ""), "\n"))
		return err
	}
	items, raw, err := cl.ReadUpdates(ctx, mail.Page{Offset: *c.offset, Limit: *c.limit})
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	for i, r := range items {
		if i > 0 {
			_, _ = fmt.Fprintln(a.out, "\n"+strings.Repeat("─", 40)+"\n")
		}
		state := "read"
		if r.Unread {
			state = "unread"
		}
		_, _ = fmt.Fprintf(a.out, "%s · %s · %s\n%s\nId: %s\n\n", addrList(r.From), r.ReceivedAt.Local().Format("2006-01-02 15:04"), state, r.Subject, r.ID)
		text := strings.TrimRight(r.Text, "\n")
		if text == "" && r.Pictures > 0 {
			text = fmt.Sprintf("(no text: %d %s; open it in the web app)", r.Pictures, plural(r.Pictures, "picture"))
		}
		_, _ = fmt.Fprintln(a.out, text)
	}
	return nil
}
