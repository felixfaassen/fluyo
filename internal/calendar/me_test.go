package calendar

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// TestMeLeavesGroupsOut: Stalwart lists a calendar address for each group the user is in, here
// before the user's own; Me keeps the user's own addresses, the default first, and leaves the
// group's out.
func TestMeLeavesGroupsOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
				`"accounts":{"a":{"name":"zoe@x.test","isPersonal":true,"accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}},`+
				`"g":{"name":"team@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"methodResponses":[["ParticipantIdentity/get",{"list":[`+
			`{"calendarAddress":"mailto:Team@x.test","isDefault":false},`+
			`{"calendarAddress":"mailto:zoe.alias@x.test","isDefault":false},`+
			`{"calendarAddress":"mailto:zoe@x.test","isDefault":true}]},"0"]]}`)
	}))
	defer srv.Close()

	me, err := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"}).Me(context.Background())
	if err != nil || !slices.Equal(me, []string{"zoe@x.test", "zoe.alias@x.test"}) {
		t.Fatalf("Me = %v, %v; want [zoe@x.test zoe.alias@x.test]", me, err)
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
