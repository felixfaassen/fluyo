package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// meServer answers the session (zoe@x.test, with the group team@x.test as an account of its own),
// ParticipantIdentity/get with idents, Principal/query by owner, and records each
// ParticipantIdentity/set it gets. A nil owner is a booking key: both are forbidden.
func meServer(t *testing.T, idents string, owner map[string]string, sets *[]map[string]any) *jmap.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
				`"accounts":{"a":{"name":"zoe@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},`+
				`"g":{"name":"team@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
			return
		}
		var req struct{ MethodCalls [][3]json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		var out []any
		for _, c := range req.MethodCalls {
			var name, id string
			var args map[string]any
			_ = json.Unmarshal(c[0], &name)
			_ = json.Unmarshal(c[1], &args)
			_ = json.Unmarshal(c[2], &id)
			switch name {
			case "ParticipantIdentity/get":
				out = append(out, []any{name, json.RawMessage(`{"list":[` + idents + `]}`), id})
			case "Principal/query":
				if owner == nil {
					out = append(out, []any{"error", map[string]any{"type": "forbidden"}, id})
					continue
				}
				ids := []string{}
				if o, ok := owner[args["filter"].(map[string]any)["email"].(string)]; ok {
					ids = append(ids, o)
				}
				out = append(out, []any{name, map[string]any{"ids": ids}, id})
			case "ParticipantIdentity/set":
				*sets = append(*sets, args)
				if owner == nil {
					out = append(out, []any{"error", map[string]any{"type": "forbidden"}, id})
					continue
				}
				out = append(out, []any{name, map[string]any{}, id})
			default:
				t.Errorf("unexpected method %s", name)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
	}))
	t.Cleanup(srv.Close)
	return &jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"}
}

// TestMeLeavesGroupsOut: Stalwart lists a calendar address for each address of a group the user
// is in, its alias included, here before the user's own; Me keeps the user's own addresses, the
// default first, and leaves the group's out. Without the directory, the session decides, which
// leaves the group's alias in.
func TestMeLeavesGroupsOut(t *testing.T) {
	idents := `{"id":"0","calendarAddress":"mailto:Team@x.test","isDefault":false},` +
		`{"id":"1","calendarAddress":"mailto:team.sales@x.test","isDefault":false},` +
		`{"id":"2","calendarAddress":"mailto:zoe.alias@x.test","isDefault":false},` +
		`{"id":"3","calendarAddress":"mailto:zoe@x.test","isDefault":true}`
	owner := map[string]string{"team@x.test": "g", "team.sales@x.test": "g", "zoe.alias@x.test": "a", "zoe@x.test": "a"}
	var sets []map[string]any
	me, err := New(meServer(t, idents, owner, &sets)).Me(context.Background())
	if err != nil || !slices.Equal(me, []string{"zoe@x.test", "zoe.alias@x.test"}) || len(sets) != 0 {
		t.Fatalf("Me = %v, %v, sets %v; want [zoe@x.test zoe.alias@x.test] and no change", me, err, sets)
	}
	me, err = New(meServer(t, idents, nil, &sets)).Me(context.Background())
	if err != nil || !slices.Equal(me, []string{"zoe@x.test", "team.sales@x.test", "zoe.alias@x.test"}) || len(sets) != 0 {
		t.Fatalf("Me without the directory = %v, %v, sets %v; want [zoe@x.test team.sales@x.test zoe.alias@x.test]", me, err, sets)
	}
}

// TestMeAfterRename: after an administrator renamed zoe (once ann), Stalwart still lists the old
// address as the default and no address for the new name. Me makes a calendar address for the new
// name the default and returns it first; the old address is nobody's and is left out.
func TestMeAfterRename(t *testing.T) {
	idents := `{"id":"0","calendarAddress":"mailto:ann@x.test","isDefault":true},` +
		`{"id":"1","calendarAddress":"mailto:team@x.test","isDefault":false}`
	var sets []map[string]any
	me, err := New(meServer(t, idents, map[string]string{"team@x.test": "g"}, &sets)).Me(context.Background())
	if err != nil || !slices.Equal(me, []string{"zoe@x.test"}) {
		t.Fatalf("Me = %v, %v; want [zoe@x.test]", me, err)
	}
	if len(sets) != 1 || sets[0]["onSuccessSetIsDefault"] != "#own" ||
		sets[0]["create"].(map[string]any)["own"].(map[string]any)["calendarAddress"] != "mailto:zoe@x.test" {
		t.Fatalf("ParticipantIdentity/set %v; want mailto:zoe@x.test created as the default", sets)
	}

	// The new address is there already but not the default: it becomes the default.
	idents = `{"id":"0","calendarAddress":"mailto:ann@x.test","isDefault":true},` +
		`{"id":"5","calendarAddress":"mailto:zoe@x.test","isDefault":false}`
	sets = nil
	me, err = New(meServer(t, idents, map[string]string{}, &sets)).Me(context.Background())
	if err != nil || !slices.Equal(me, []string{"zoe@x.test"}) || len(sets) != 1 || sets[0]["onSuccessSetIsDefault"] != "5" || sets[0]["create"] != nil {
		t.Fatalf("Me = %v, %v, sets %v; want [zoe@x.test] and identity 5 made the default", me, err, sets)
	}

	// A booking key may neither query the directory nor change the addresses: it still organises
	// from the new address, and the old one, which no other account of the session names, counts.
	idents = `{"id":"0","calendarAddress":"mailto:ann@x.test","isDefault":true}`
	sets = nil
	me, err = New(meServer(t, idents, nil, &sets)).Me(context.Background())
	if err != nil || !slices.Equal(me, []string{"zoe@x.test", "ann@x.test"}) || len(sets) != 1 {
		t.Fatalf("Me with a booking key = %v, %v, sets %v; want [zoe@x.test ann@x.test] after a refused change", me, err, sets)
	}
}

// TestRespondNamesTheGroup: an invitation that went to a group the user is in is the group's to
// answer, and the error says so by naming the group.
func TestRespondNamesTheGroup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
				`"accounts":{"a":{"name":"zoe@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},`+
				`"g":{"name":"team@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "CalendarEvent/get") {
			_, _ = io.WriteString(w, `{"methodResponses":[["CalendarEvent/get",{"list":[{"id":"e1","title":"Standup","participants":{`+
				`"o":{"calendarAddress":"mailto:boss@y.test","roles":{"owner":true}},`+
				`"t":{"calendarAddress":"mailto:Team@x.test","roles":{"attendee":true}}}}]},"0"]]}`)
			return
		}
		_, _ = io.WriteString(w, `{"methodResponses":[["ParticipantIdentity/get",{"list":[`+
			`{"calendarAddress":"mailto:team@x.test","isDefault":false},`+
			`{"calendarAddress":"mailto:zoe@x.test","isDefault":true}]},"0"]]}`)
	}))
	defer srv.Close()

	_, err := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"}).Respond(context.Background(), "e1", "accepted")
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "team@x.test, a group you are in") {
		t.Fatalf("Respond = %v; want ErrInvalid naming the group team@x.test", err)
	}
}

// TestRespondInSharedCalendar: in a colleague's shared calendar, the colleague and an organizer
// who also shares with the user are other accounts in the session too, and no group, so the error
// is the plain one.
func TestRespondInSharedCalendar(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
				`"accounts":{"a":{"name":"zoe@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},`+
				`"b":{"name":"Bob@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},`+
				`"c":{"name":"ann@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "CalendarEvent/get") {
			_, _ = io.WriteString(w, `{"methodResponses":[["CalendarEvent/get",{"list":[{"id":"e1","title":"Review","participants":{`+
				`"o":{"calendarAddress":"mailto:ann@x.test","roles":{"owner":true}},`+
				`"b":{"calendarAddress":"mailto:bob@x.test","roles":{"attendee":true}}}}]},"0"]]}`)
			return
		}
		_, _ = io.WriteString(w, `{"methodResponses":[["ParticipantIdentity/get",{"list":[`+
			`{"calendarAddress":"mailto:zoe@x.test","isDefault":true}]},"0"]]}`)
	}))
	defer srv.Close()

	_, err := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"}).Respond(context.Background(), "b.e1", "accepted")
	if !errors.Is(err, ErrInvalid) || !strings.HasSuffix(err.Error(), ": you are not invited to this event") {
		t.Fatalf("Respond = %v; want ErrInvalid, you are not invited to this event", err)
	}
}

// TestRespondByDirectory: an invitation to a group's alias, which the session does not show,
// names the group, because the directory gives the alias to the group; an invitation to the user's
// old address after a rename, which the directory gives nobody, gets the plain error.
func TestRespondByDirectory(t *testing.T) {
	for _, tc := range []struct{ to, want string }{
		{"team.sales@x.test", "team.sales@x.test, a group you are in"},
		{"ann@x.test", ": you are not invited to this event"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/.well-known/jmap" {
				_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
					`"accounts":{"a":{"name":"zoe@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},`+
					`"g":{"name":"team@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
				return
			}
			var req struct{ MethodCalls [][3]json.RawMessage }
			_ = json.NewDecoder(r.Body).Decode(&req)
			var out []any
			for _, c := range req.MethodCalls {
				var name, id string
				var args struct{ Filter struct{ Email string } }
				_ = json.Unmarshal(c[0], &name)
				_ = json.Unmarshal(c[1], &args)
				_ = json.Unmarshal(c[2], &id)
				switch name {
				case "CalendarEvent/get":
					out = append(out, []any{name, json.RawMessage(`{"list":[{"id":"e1","title":"Standup","participants":{` +
						`"o":{"calendarAddress":"mailto:boss@y.test","roles":{"owner":true}},` +
						`"t":{"calendarAddress":"mailto:` + tc.to + `","roles":{"attendee":true}}}}]}`), id})
				case "ParticipantIdentity/get":
					out = append(out, []any{name, json.RawMessage(`{"list":[{"id":"0","calendarAddress":"mailto:ann@x.test","isDefault":true},` +
						`{"id":"1","calendarAddress":"mailto:team.sales@x.test","isDefault":false}]}`), id})
				case "Principal/query":
					ids := []string{}
					if strings.HasPrefix(args.Filter.Email, "team") {
						ids = []string{"g"}
					}
					out = append(out, []any{name, map[string]any{"ids": ids}, id})
				case "ParticipantIdentity/set":
					out = append(out, []any{name, map[string]any{"created": map[string]any{"own": map[string]string{"id": "2"}}}, id})
				default:
					t.Errorf("unexpected method %s", name)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
		}))
		_, err := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"}).Respond(context.Background(), "e1", "accepted")
		srv.Close()
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Respond to an invitation for %s = %v; want ErrInvalid with %q", tc.to, err, tc.want)
		}
	}
}
