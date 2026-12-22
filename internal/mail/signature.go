package mail

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// SignatureFields are the fields a signature template may hold, each as {field}. booking is the
// person's booking page, empty (so its line drops out) while the page is off.
var SignatureFields = []string{"name", "role", "phone", "email", "booking"}

// MaxSignature bounds a template and a rendered signature, in bytes.
const MaxSignature = 2000

var fieldRe = regexp.MustCompile(`\{([a-z]+)\}`)

// ValidSignature checks a template: plain text, at most MaxSignature bytes, only known fields.
func ValidSignature(template string) error {
	if len(template) > MaxSignature {
		return fmt.Errorf("%w: a signature is at most %d bytes", ErrInvalid, MaxSignature)
	}
	for _, m := range fieldRe.FindAllStringSubmatch(template, -1) {
		if !known(m[1]) {
			return fmt.Errorf("%w: {%s} is not a field; use %s", ErrInvalid, m[1], "{"+strings.Join(SignatureFields, "}, {")+"}")
		}
	}
	return nil
}

func known(f string) bool {
	for _, k := range SignatureFields {
		if k == f {
			return true
		}
	}
	return false
}

// Signature renders template with fields. A line with a field that is empty drops out whole, so no
// separator is left dangling; blank lines at the start and end go.
func Signature(template string, fields map[string]string) string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(template, "\r\n", "\n"), "\n") {
		empty := false
		line = fieldRe.ReplaceAllStringFunc(line, func(f string) string {
			name := f[1 : len(f)-1]
			if !known(name) {
				return f
			}
			v := strings.TrimSpace(strings.ReplaceAll(fields[name], "\n", " "))
			if v == "" {
				empty = true
			}
			return v
		})
		if !empty {
			out = append(out, strings.TrimRight(line, " \t"))
		}
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

// sign appends sig to text under the standard "-- " separator, once: a text that already ends with
// it (a client added it, or a draft held it) is left as it is.
func sign(text, sig string) string {
	if sig == "" {
		return text
	}
	block := "-- \n" + sig
	// A client may send CRLF line ends; the suffix check and the result use LF alone.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	body := strings.TrimRight(text, "\n ")
	if strings.HasSuffix(body, block) {
		return text
	}
	if body == "" {
		return block
	}
	return body + "\n\n" + block
}

// Me returns the identity the user sends from: the name and address of the identity of their own
// address, never a group's.
func (m *Mail) Me(ctx context.Context) (jmap.Address, error) {
	if err := m.ensure(ctx); err != nil {
		return jmap.Address{}, err
	}
	me, err := m.sender(ctx)
	if err != nil {
		return jmap.Address{}, err
	}
	return jmap.Address{Name: me.Name, Email: me.Email}, nil
}
