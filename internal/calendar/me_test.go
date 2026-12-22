package calendar

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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
