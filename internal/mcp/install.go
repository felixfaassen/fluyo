package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The edits below change only the fluyo entry of an AI tool's config file and leave every
// other byte as it was, so a user's own formatting, comments-free JSON and key order survive.

// member is one key of a JSON object, with the byte offsets of its key and value.
type member struct {
	key                     string
	keyStart, valStart, end int
}

var errNotObject = errors.New("not a JSON object")

func ws(b []byte, i int) int {
	for i < len(b) && strings.IndexByte(" \t\r\n", b[i]) >= 0 {
		i++
	}
	return i
}

// skip returns the offset just past the JSON value starting at i.
func skip(b []byte, i int) (int, error) {
	if i >= len(b) {
		return 0, errors.New("unexpected end of JSON")
	}
	switch b[i] {
	case '"':
		for j := i + 1; j < len(b); j++ {
			switch b[j] {
			case '\\':
				j++
			case '"':
				return j + 1, nil
			}
		}
		return 0, errors.New("unterminated string")
	case '{', '[':
		depth := 0
		for j := i; j < len(b); j++ {
			switch b[j] {
			case '"':
				e, err := skip(b, j)
				if err != nil {
					return 0, err
				}
				j = e - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1, nil
				}
			}
		}
		return 0, errors.New("unbalanced JSON")
	}
	j := i
	for j < len(b) && strings.IndexByte(",}] \t\r\n", b[j]) < 0 {
		j++
	}
	return j, nil
}

// members lists the members of the object opening at b[open], and the offset of its '}'.
func members(b []byte, open int) ([]member, int, error) {
	if open >= len(b) || b[open] != '{' {
		return nil, 0, errNotObject
	}
	var out []member
	i := ws(b, open+1)
	for i < len(b) && b[i] != '}' {
		m := member{keyStart: i}
		e, err := skip(b, i)
		if err != nil || b[i] != '"' {
			return nil, 0, errNotObject
		}
		if err := json.Unmarshal(b[i:e], &m.key); err != nil {
			return nil, 0, err
		}
		i = ws(b, e)
		if i >= len(b) || b[i] != ':' {
			return nil, 0, errNotObject
		}
		m.valStart = ws(b, i+1)
		if m.end, err = skip(b, m.valStart); err != nil {
			return nil, 0, err
		}
		out = append(out, m)
		i = ws(b, m.end)
		if i < len(b) && b[i] == ',' {
			i = ws(b, i+1)
		}
	}
	if i >= len(b) {
		return nil, 0, errNotObject
	}
	return out, i, nil
}

func find(ms []member, key string) int {
	for i, m := range ms {
		if m.key == key {
			return i
		}
	}
	return -1
}

func splice(b []byte, from, to int, s string) []byte {
	out := append([]byte{}, b[:from]...)
	out = append(out, s...)
	return append(out, b[to:]...)
}

// insert adds "key": val as the first member of the object opening at b[open], indented like
// the members already there.
func insert(b []byte, open int, ms []member, key, val string) []byte {
	k, _ := json.Marshal(key)
	if len(ms) == 0 {
		return splice(b, open+1, open+1, string(k)+": "+val)
	}
	indent := string(b[open+1 : ms[0].keyStart])
	return splice(b, ms[0].keyStart, ms[0].keyStart, string(k)+": "+val+","+indent)
}

// SetJSON returns b with <servers>.fluyo set to entry; b may be empty for a new file.
func SetJSON(b []byte, servers string, entry any) ([]byte, error) {
	v, err := json.Marshal(entry)
	if err != nil {
		return nil, err
	}
	val := string(v)
	if len(bytes.TrimSpace(b)) == 0 {
		return fmt.Appendf(nil, "{\n  %q: {\n    \"fluyo\": %s\n  }\n}\n", servers, val), nil
	}
	root := ws(b, 0)
	ms, _, err := members(b, root)
	if err != nil {
		return nil, err
	}
	i := find(ms, servers)
	if i < 0 {
		return insert(b, root, ms, servers, `{"fluyo": `+val+`}`), nil
	}
	inner, _, err := members(b, ms[i].valStart)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", servers, err)
	}
	if j := find(inner, "fluyo"); j >= 0 {
		return splice(b, inner[j].valStart, inner[j].end, val), nil
	}
	return insert(b, ms[i].valStart, inner, "fluyo", val), nil
}

// RemoveJSON returns b without <servers>.fluyo, and whether there was one.
func RemoveJSON(b []byte, servers string) ([]byte, bool, error) {
	root := ws(b, 0)
	ms, _, err := members(b, root)
	if err != nil {
		return nil, false, err
	}
	i := find(ms, servers)
	if i < 0 {
		return b, false, nil
	}
	inner, closing, err := members(b, ms[i].valStart)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", servers, err)
	}
	j := find(inner, "fluyo")
	switch {
	case j < 0:
		return b, false, nil
	case j+1 < len(inner):
		return splice(b, inner[j].keyStart, inner[j+1].keyStart, ""), true, nil
	case j > 0:
		return splice(b, inner[j-1].end, inner[j].end, ""), true, nil
	}
	return splice(b, ms[i].valStart+1, closing, ""), true, nil
}

// tomlSpan finds the [mcp_servers.fluyo] table: from its header line to the next table.
func tomlSpan(b []byte) (int, int, bool) {
	start, off := -1, 0
	for _, line := range strings.SplitAfter(string(b), "\n") {
		l := strings.ReplaceAll(strings.TrimSpace(line), " ", "")
		switch {
		case start < 0 && (l == "[mcp_servers.fluyo]" || l == `[mcp_servers."fluyo"]`):
			start = off
		case start >= 0 && strings.HasPrefix(l, "["):
			return start, off, true
		}
		off += len(line)
	}
	return start, len(b), start >= 0
}

// SetTOML returns b with the [mcp_servers.fluyo] table set to command and args.
func SetTOML(b []byte, command string, args []string) []byte {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = strconv.Quote(a)
	}
	table := "[mcp_servers.fluyo]\ncommand = " + strconv.Quote(command) + "\nargs = [" + strings.Join(q, ", ") + "]\n"
	if start, end, ok := tomlSpan(b); ok {
		if end < len(b) {
			table += "\n"
		}
		return splice(b, start, end, table)
	}
	switch {
	case len(b) == 0:
		return []byte(table)
	case b[len(b)-1] != '\n':
		table = "\n\n" + table
	default:
		table = "\n" + table
	}
	return append(append([]byte{}, b...), table...)
}

// RemoveTOML returns b without the [mcp_servers.fluyo] table, and whether there was one.
func RemoveTOML(b []byte) ([]byte, bool) {
	start, end, ok := tomlSpan(b)
	if !ok {
		return b, false
	}
	// Take the blank line SetTOML put before an appended table with it.
	if end == len(b) && start >= 2 && b[start-1] == '\n' && b[start-2] == '\n' {
		start--
	}
	return splice(b, start, end, ""), true
}
