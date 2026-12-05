package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
)

const signatureUsage = `Usage: fluyo signature <verb> [flags]

Fluyo adds one signature, set by your admin, to the mail you send from the web app, the CLI and AI
tools. You fill in your own fields.

Verbs:
  show [--api URL]                                    print your signature, to paste into another mail app
  fields set [--name N] [--role R] [--phone P] [--api URL]  fill in your own fields; an empty field leaves its line out
`

const adminUsage = `Usage: fluyo admin signature <verb> [flags]

The signature for everyone: plain text with {name}, {role}, {phone} and {email}, filled from each
person's own fields. A line with an empty field is left out. Only the accounts fluyo serve names in
--admins may set it.

Verbs:
  show [--api URL]              print the template
  set [--file F] [--api URL]    set the template from file F, or from standard input; empty removes the signature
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

// admin is `fluyo admin signature`: the signature for everyone.
func (a *app) admin(ctx context.Context, args []string) error {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(a.out, adminUsage)
		return errHelp
	}
	if len(args) < 2 || args[0] != "signature" || (args[1] != "show" && args[1] != "set") {
		_, _ = fmt.Fprint(a.errOut, adminUsage)
		return errUsage
	}
	fs := flag.NewFlagSet("admin signature "+args[1], flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	base := apiFlag(fs)
	file := fs.String("file", "", "read the template from this file instead of standard input")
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
