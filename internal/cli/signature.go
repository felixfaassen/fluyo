package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/felixfaassen/fluyo/internal/mail"
)

const signatureUsage = `Usage: fluyo signature <verb> [flags]

Fluyo adds one signature, set by your admin, to the mail you send from the web app, the CLI and AI
tools. You fill in your own fields.

Verbs:
  show [--html] [--api URL]                           print your signature, to paste into another mail app; --html: the HTML one, for Thunderbird or Outlook
  fields set [--name N] [--role R] [--phone P] [--api URL]  fill in your own fields; an empty field leaves its line out
`

const adminUsage = `Usage: fluyo admin <area> <verb> [flags]

Settings for everyone; only the accounts fluyo serve names in --admins may read or change them.

Areas:
  booking show|set                    the booking policy every booking link keeps to; see fluyo admin booking --help
  calendar show|set|new|share         what colleagues see of each other's calendars, and the calendars everyone shares; see fluyo admin calendar --help
  drive folders|folder|remove|locks|unlock|hand-over
                                      the drive's top-level folders, their groups, locks and the folders of people who left; see fluyo admin drive --help
  signature show|set                  the signature for everyone, below

The signature for everyone: plain text with {name}, {role}, {phone} and {email}, filled from each
person's own fields. A line with an empty field is left out. Only the accounts fluyo serve names in
--admins may set it.

Verbs:
  show [--html] [--api URL]           print the template; --html: the HTML signature, as JSON
  set [--html] [--file F] [--api URL] set the template from file F, or from standard input; empty removes the signature

With --html, set reads the HTML signature as JSON: {"mode":"code","code":"<b>{name}</b>"}, or
{"mode":"blocks","colour":"#1f5f5b","lines":[{"text":"{name}","bold":true}],"links":[{"text":"Site","url":"https://…"}]}.
{"mode":""} removes it. Fluyo takes scripts, forms, style sheets and outside fonts out of code, keeps a copy of each picture, and says what it left out.
`

// signature is `fluyo signature`: a person's own signature.
func (a *app) signature(ctx context.Context, args []string) error {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(a.out, signatureUsage)
		return errHelp
	}
	fs := flag.NewFlagSet("signature", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	base := apiFlag(fs)
	switch {
	case len(args) >= 1 && args[0] == "show":
		asHTML := fs.Bool("html", false, "print the HTML signature")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		cl, err := a.apiClient(ctx, *base)
		if err != nil {
			return err
		}
		s, _, err := cl.Signature(ctx)
		if err != nil {
			return loginErr(err)
		}
		if *asHTML {
			if s.SignatureHTML == "" {
				_, _ = fmt.Fprintln(a.errOut, "No HTML signature: your admin has not set one.")
				return nil
			}
			_, _ = fmt.Fprintln(a.out, s.SignatureHTML)
			return nil
		}
		if s.Signature == "" {
			_, _ = fmt.Fprintln(a.errOut, "No signature: your admin has not set one, or your fields leave every line out.")
			return nil
		}
		_, _ = fmt.Fprintf(a.out, "-- \n%s\n", s.Signature)
		return nil
	case len(args) >= 2 && args[0] == "fields" && args[1] == "set":
		name := fs.String("name", "", "your name; empty: the name of your mail identity")
		role := fs.String("role", "", "your role")
		phone := fs.String("phone", "", "your phone number")
		if err := parseFlags(fs, args[2:]); err != nil {
			return err
		}
		cl, err := a.apiClient(ctx, *base)
		if err != nil {
			return err
		}
		cur, _, err := cl.Signature(ctx)
		if err != nil {
			return loginErr(err)
		}
		// Only the flags given change; the others keep what is stored.
		set := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
		if !set["name"] {
			*name = cur.Name
		}
		if !set["role"] {
			*role = cur.Role
		}
		if !set["phone"] {
			*phone = cur.Phone
		}
		s, _, err := cl.SetSignatureFields(ctx, *name, *role, *phone)
		if err != nil {
			return loginErr(err)
		}
		_, _ = fmt.Fprintf(a.out, "Saved. Your signature:\n-- \n%s\n", s.Signature)
		return nil
	}
	_, _ = fmt.Fprint(a.errOut, signatureUsage)
	return errUsage
}

// admin is `fluyo admin`: the booking policy, the calendar settings and the signature for everyone.
func (a *app) admin(ctx context.Context, args []string) error {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(a.out, adminUsage)
		return errHelp
	}
	if len(args) > 0 && args[0] == "booking" {
		return a.verbs(ctx, "admin booking", adminBookingVerbs, args[1:])
	}
	if len(args) > 0 && args[0] == "calendar" {
		return a.verbs(ctx, "admin calendar", adminCalendarVerbs, args[1:])
	}
	if len(args) > 0 && args[0] == "drive" {
		return a.verbs(ctx, "admin drive", adminDriveVerbs, args[1:])
	}
	if len(args) < 2 || args[0] != "signature" || (args[1] != "show" && args[1] != "set") {
		_, _ = fmt.Fprint(a.errOut, adminUsage)
		return errUsage
	}
	fs := flag.NewFlagSet("admin signature "+args[1], flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	base := apiFlag(fs)
	file := fs.String("file", "", "read the template from this file instead of standard input")
	asHTML := fs.Bool("html", false, "the HTML signature, as JSON")
	if err := parseFlags(fs, args[2:]); err != nil {
		return err
	}
	cl, err := a.apiClient(ctx, *base)
	if err != nil {
		return err
	}
	if args[1] == "show" {
		s, _, err := cl.Signature(ctx)
		if err != nil {
			return loginErr(err)
		}
		if *asHTML {
			if s.HTML.Mode == "" {
				_, _ = fmt.Fprintln(a.errOut, "No HTML signature is set for everyone.")
				return nil
			}
			b, _ := json.MarshalIndent(s.HTML, "", "  ")
			_, _ = fmt.Fprintln(a.out, string(b))
			return nil
		}
		if s.Template == "" {
			_, _ = fmt.Fprintln(a.errOut, "No signature is set for everyone.")
			return nil
		}
		_, _ = fmt.Fprintln(a.out, s.Template)
		return nil
	}
	r := a.in
	if *file != "" {
		f, err := os.Open(*file) //nolint:gosec // G304: the admin names their own file
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, 64<<10))
	if err != nil {
		return err
	}
	if *asHTML {
		var h mail.HTMLSignature
		if err := json.Unmarshal(b, &h); err != nil {
			return fmt.Errorf("the HTML signature is JSON: %w", err)
		}
		s, _, err := cl.SetSignatureHTML(ctx, h)
		if err != nil {
			return loginErr(err)
		}
		for _, r := range s.Removed {
			_, _ = fmt.Fprintf(a.errOut, "Left out: %s\n", r)
		}
		if s.HTML.Mode == "" {
			_, _ = fmt.Fprintln(a.out, "The HTML signature for everyone is removed.")
			return nil
		}
		_, _ = fmt.Fprintf(a.out, "Saved for everyone. Yours now reads:\n%s\n", s.SignatureHTML)
		return nil
	}
	s, _, err := cl.SetSignatureTemplate(ctx, string(b))
	if err != nil {
		return loginErr(err)
	}
	if s.Template == "" {
		_, _ = fmt.Fprintln(a.out, "The signature for everyone is removed.")
		return nil
	}
	_, _ = fmt.Fprintf(a.out, "Saved for everyone. Yours now reads:\n-- \n%s\n", s.Signature)
	return nil
}
