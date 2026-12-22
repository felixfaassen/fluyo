package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// styleCmd holds the flags of `fluyo booking set-style` and `fluyo admin booking set-style`.
type styleCmd struct {
	file, people *string
	clear        *bool
	domains      *string
	domainsSet   bool
}

func styleFileFlags(c *mailCmd) {
	c.style.file = c.String("file", "", "read the style sheet from `path`; - reads standard input")
	c.style.clear = c.Bool("clear", false, "remove the style sheet")
}

var styleVerbs = []mailVerb{
	{name: "style", args: "", summary: "your own style sheet for your booking page and offers of times, and whether your organisation allows one",
		example: "fluyo booking style", ops: []string{"get-settings-booking-style"}, run: (*app).bookingStyleShow},
	{name: "set-style", args: "--file F | --clear", summary: "replace your own style sheet; it loads after your organisation's. See docs/booking-style.md for the class names",
		example: "fluyo booking set-style --file brand.css", ops: []string{"put-settings-booking-style"},
		flags: styleFileFlags, run: (*app).bookingStyleSet},
}

var adminStyleVerbs = []mailVerb{
	{name: "style", args: "", summary: "the look of the public booking pages for everyone: the style sheet, whether people may add their own, and the allowed domains",
		example: "fluyo admin booking style", ops: []string{"get-admin-booking-style"}, run: (*app).adminStyleShow},
	{name: "set-style", args: "[--file F | --clear] [--people=true|false] [--domains a.com,b.com]",
		summary: "change the look of the public booking pages for everyone; flags left out keep their value",
		example: "fluyo admin booking set-style --file brand.css --domains fonts.gstatic.com --people=true", ops: []string{"set-admin-booking-style"},
		flags: func(c *mailCmd) {
			styleFileFlags(c)
			c.style.people = c.String("people", "", "true: people may add their own style sheet on top; false: theirs are kept but not served")
			c.style.domains = new(string)
			c.Func("domains", "outside domains pictures and fonts may come from, comma-separated; empty allows none",
				func(v string) error { *c.style.domains, c.style.domainsSet = v, true; return nil })
		}, run: (*app).adminStyleSet},
}

// The style verbs join their groups' tables, after the verbs there.
func init() {
	bookingVerbs = append(bookingVerbs, styleVerbs...)
	adminBookingVerbs = append(adminBookingVerbs, adminStyleVerbs...)
}

// readSheet reads the sheet --file names; ok is false when neither --file nor --clear was given.
func (a *app) readSheet(c *mailCmd) (css string, ok bool, err error) {
	f := c.style
	if *f.clear && *f.file != "" {
		return "", false, a.usageErr(c, "--file and --clear do not go together")
	}
	if *f.clear {
		return "", true, nil
	}
	if *f.file == "" {
		return "", false, nil
	}
	r := a.in
	if *f.file != "-" {
		fh, err := os.Open(*f.file) //nolint:gosec // G304: the user names their own file
		if err != nil {
			return "", false, err
		}
		defer func() { _ = fh.Close() }()
		r = fh
	}
	b, err := io.ReadAll(io.LimitReader(r, calendar.MaxCSS+1))
	return string(b), true, err
}

func (a *app) printSheet(label, css string) {
	if strings.TrimSpace(css) == "" {
		_, _ = fmt.Fprintf(a.out, "%s none\n", label)
		return
	}
	_, _ = fmt.Fprintf(a.out, "%s\n%s\n", label, strings.TrimRight(css, "\n"))
}

func (a *app) printOwnStyle(c *mailCmd, s calendar.OwnStyle, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	yes := map[bool]string{true: "allowed", false: "not allowed; a saved one is kept but not served"}
	_, _ = fmt.Fprintf(a.out, "Your own style: %s\n", yes[s.Allowed])
	a.printSheet("Your style sheet:", s.CSS)
	return nil
}

func (a *app) bookingStyleShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	s, raw, err := cl.OwnStyle(ctx)
	return a.printOwnStyle(c, s, raw, err)
}

func (a *app) bookingStyleSet(ctx context.Context, c *mailCmd) error {
	css, ok, err := a.readSheet(c)
	if err != nil {
		return err
	}
	if !ok {
		return a.usageErr(c, "give --file or --clear")
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	s, raw, err := cl.SetOwnStyle(ctx, css)
	return a.printOwnStyle(c, s, raw, err)
}

func (a *app) printPageStyle(c *mailCmd, p calendar.PageStyle, raw []byte, err error) error {
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	yes := map[bool]string{true: "allowed", false: "not allowed"}
	domains := strings.Join(p.Domains, ", ")
	if domains == "" {
		domains = "none; only data: URLs"
	}
	_, _ = fmt.Fprintf(a.out, "People's own style: %s\nOutside domains:    %s\n", yes[p.People], domains)
	a.printSheet("Style sheet:", p.CSS)
	return nil
}

func (a *app) adminStyleShow(ctx context.Context, c *mailCmd) error {
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	p, raw, err := cl.PageStyle(ctx)
	return a.printPageStyle(c, p, raw, err)
}

func (a *app) adminStyleSet(ctx context.Context, c *mailCmd) error {
	f := c.style
	if v := *f.people; v != "" && v != "true" && v != "false" {
		return a.usageErr(c, "--people is true or false")
	}
	css, ok, err := a.readSheet(c)
	if err != nil {
		return err
	}
	cl, err := a.client(ctx, c)
	if err != nil {
		return err
	}
	p, raw, err := cl.PageStyle(ctx)
	if err != nil {
		return a.printJSON(raw, err)
	}
	if ok {
		p.CSS = css
	}
	boolFlag(*f.people, &p.People)
	if f.domainsSet {
		p.Domains = []string{}
		for _, d := range strings.Split(*f.domains, ",") {
			if d = strings.TrimSpace(d); d != "" {
				p.Domains = append(p.Domains, d)
			}
		}
	}
	p, raw, err = cl.SetPageStyle(ctx, p)
	return a.printPageStyle(c, p, raw, err)
}
