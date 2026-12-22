package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// orgSession is zoe's session: her own account a, the everyone group's account e and the calendars
// group's account k, which Stalwart puts in every member's session.
const orgSession = `"accounts":{"a":{"name":"zoe@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},` +
	`"e":{"name":"everyone-5f3a@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},` +
	`"k":{"name":"calendars@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}`

var testOrg = Org{Everyone: "everyone-5f3a@x.test", Calendars: "calendars@x.test"}

// fakeOrg answers each method call with answer(method, args) and records the calls as JSON.
func fakeOrg(t *testing.T, answer func(method string, args map[string]any) string) (*Calendar, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"http://`+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+orgSession+`}`)
			return
		}
		var req struct {
			MethodCalls [][3]json.RawMessage `json:"methodCalls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var out []string
		for _, c := range req.MethodCalls {
			var name, id string
			var args map[string]any
			_ = json.Unmarshal(c[0], &name)
			_ = json.Unmarshal(c[1], &args)
			_ = json.Unmarshal(c[2], &id)
			mu.Lock()
			calls = append(calls, name+" "+string(c[1]))
			mu.Unlock()
			out = append(out, `["`+name+`",`+answer(name, args)+`,"`+id+`"]`)
		}
		_, _ = io.WriteString(w, `{"methodResponses":[`+strings.Join(out, ",")+`]}`)
	}))
	t.Cleanup(srv.Close)
	c := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"}).Hiding(testOrg)
	return c, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), calls...) }
}

// principals answers the group lookup: the everyone address is principal g, of type typ, with the
// address in other case. typ "loose" is a group with another address, as a filter that matches
// more loosely than exact would find.
func principals(name string, args map[string]any, typ string) (string, bool) {
	email := strings.ToUpper(testOrg.Everyone)
	if typ == "loose" {
		typ, email = "group", "everyone-5f3a-old@x.test"
	}
	switch name {
	case "Principal/query":
		return `{"ids":["g"]}`, true
	case "Principal/get":
		return `{"list":[{"id":"g","type":"` + typ + `","email":"` + email + `"}]}`, true
	}
	return "", false
}

// TestCalendarsHideOrgGroups: the everyone group's account is left out whole, the calendars group's
// own default calendar too; its other calendars are the organisation's.
func TestCalendarsHideOrgGroups(t *testing.T) {
	c, _ := fakeOrg(t, func(_ string, args map[string]any) string {
		switch args["accountId"] {
		case "a":
			return `{"list":[{"id":"d","name":"Zoe","isDefault":true,"myRights":{"mayWriteAll":true}}]}`
		case "e":
			t.Error("the everyone account was read")
			return `{"list":[{"id":"d","name":"Everyone","isDefault":true}]}`
		}
		return `{"list":[{"id":"d","name":"Calendars","isDefault":true},{"id":"oc","name":"Office closures"}]}`
	})
	cals, err := c.Calendars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cals) != 2 || cals[0].ID != "d" || cals[1].ID != "k.oc" || !cals[1].Org || cals[1].Name != "Office closures" || cals[0].Org {
		t.Fatalf("Calendars = %+v; want zoe's own and Office closures, the organisation's", cals)
	}
}

// TestShareDefault: the group is looked up by address and checked to be a group; only its entry in
// shareWith is patched, to read rights or to null; a calendar already as wanted is left alone; the
// share limit is its own error.
func TestShareDefault(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, share, typ, setAnswer string
		details                     bool
		want                        string // the patch sent; empty: none
		err                         error
	}{
		{name: "details", share: `{"x":{"mayReadFreeBusy":true}}`, typ: "group", details: true, want: `{"shareWith/g":{"mayReadFreeBusy":true,"mayReadItems":true}}`},
		{name: "busy", share: `{"g":{"mayReadFreeBusy":true,"mayReadItems":true},"x":{"mayReadFreeBusy":true}}`, typ: "group", want: `{"shareWith/g":null}`},
		{name: "already", share: `{"g":{"mayReadFreeBusy":true,"mayReadItems":true}}`, typ: "group", details: true},
		{name: "already busy", share: `{"x":{"mayReadFreeBusy":true}}`, typ: "group"},
		{name: "not a group", share: `{}`, typ: "individual", details: true, err: ErrNoGroup},
		{name: "another address", share: `{}`, typ: "loose", details: true, err: ErrNoGroup},
		{name: "limit", share: `{}`, typ: "group", details: true, want: `{"shareWith/g":{"mayReadFreeBusy":true,"mayReadItems":true}}`,
			setAnswer: `{"notUpdated":{"d":{"type":"invalidProperties","description":"Maximum number of shares per item exceeded"}}}`, err: ErrShareLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patch string
			c, _ := fakeOrg(t, func(name string, args map[string]any) string {
				if out, ok := principals(name, args, tc.typ); ok {
					return out
				}
				if name == "Calendar/set" {
					b, _ := json.Marshal(args["update"].(map[string]any)["d"])
					patch = string(b)
					if tc.setAnswer != "" {
						return tc.setAnswer
					}
					return `{"updated":{"d":null}}`
				}
				return `{"list":[{"id":"o","name":"Other"},{"id":"d","name":"Zoe","isDefault":true,"shareWith":` + tc.share + `}]}`
			})
			err := c.ShareDefault(ctx, tc.details)
			if !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
				t.Fatalf("ShareDefault = %v, want %v", err, tc.err)
			}
			if patch != tc.want {
				t.Fatalf("patch %s, want %q", patch, tc.want)
			}
		})
	}
}

// TestCreateShared: the calendar is made in the calendars group's account, shared read-only with
// the everyone group by its looked-up id; a refusal there means the person is no editor.
func TestCreateShared(t *testing.T) {
	ctx := context.Background()
	refuse := false
	c, calls := fakeOrg(t, func(name string, args map[string]any) string {
		if out, ok := principals(name, args, "group"); ok {
			return out
		}
		if refuse {
			return `{"notCreated":{"s":{"type":"forbidden"}}}`
		}
		return `{"created":{"s":{"id":"n1"}}}`
	})
	got, err := c.CreateShared(ctx, " Team holidays ")
	if err != nil || got != (SharedCal{ID: "k.n1", Name: "Team holidays", Shared: true}) {
		t.Fatalf("CreateShared = %+v, %v", got, err)
	}
	last := calls()[len(calls())-1]
	if !strings.HasPrefix(last, "Calendar/set ") || !strings.Contains(last, `"accountId":"k"`) ||
		!strings.Contains(last, `"shareWith":{"g":{"mayReadFreeBusy":true,"mayReadItems":true}}`) {
		t.Fatalf("sent %s", last)
	}
	refuse = true
	if _, err := c.CreateShared(ctx, "Board"); !errors.Is(err, ErrNotEditor) {
		t.Fatalf("CreateShared without the right = %v, want ErrNotEditor", err)
	}
	if _, err := c.CreateShared(ctx, "  "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("CreateShared without a name = %v, want ErrInvalid", err)
	}
}

// TestSetShared: the switch patches the everyone group's entry of one organisation calendar; a
// calendar outside the calendars account, or its default, is not found.
func TestSetShared(t *testing.T) {
	ctx := context.Background()
	var patch string
	c, _ := fakeOrg(t, func(name string, args map[string]any) string {
		if out, ok := principals(name, args, "group"); ok {
			return out
		}
		if name == "Calendar/set" {
			b, _ := json.Marshal(args["update"])
			patch = string(b)
			return `{"updated":{"bm":null}}`
		}
		return `{"list":[{"id":"d","name":"Calendars","isDefault":true},{"id":"bm","name":"Board meetings","shareWith":{"g":{"mayReadFreeBusy":true,"mayReadItems":true}}}]}`
	})
	got, err := c.SetShared(ctx, "k.bm", false)
	if err != nil || got != (SharedCal{ID: "k.bm", Name: "Board meetings"}) || patch != `{"bm":{"shareWith/g":null}}` {
		t.Fatalf("SetShared off = %+v, %v, patch %s", got, err, patch)
	}
	for _, id := range []string{"k.d", "bm", "e.bm"} {
		if _, err := c.SetShared(ctx, id, true); !errors.Is(err, ErrNotFound) {
			t.Errorf("SetShared(%s) = %v, want ErrNotFound", id, err)
		}
	}
}

// TestRooms: rooms come from the directory by type location, by name, with their addresses.
func TestRooms(t *testing.T) {
	c, calls := fakeOrg(t, func(name string, _ map[string]any) string {
		if name == "Principal/query" {
			return `{"ids":["r1","r2"]}`
		}
		return `{"list":[{"id":"r2","name":"Room Maas","email":"Maas@x.test"},{"id":"r1","name":"Room IJssel","email":"ijssel@x.test","description":"First floor"}]}`
	})
	rooms, err := c.Rooms(context.Background())
	if err != nil || len(rooms) != 2 || rooms[0].Name != "Room IJssel" || rooms[1].Email != "maas@x.test" {
		t.Fatalf("Rooms = %+v, %v", rooms, err)
	}
	if !strings.Contains(calls()[0], `"filter":{"type":"location"}`) {
		t.Fatalf("query %s", calls()[0])
	}
}
