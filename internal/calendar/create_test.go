package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// A Stalwart that makes the event, then refuses the key when Create reads it back: Create reports
// ErrUnread with the event it sent, and the refusal stays in the error.
func TestCreateUnread(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
				`"accounts":{"a":{"name":"bob@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
			return
		}
		var req struct {
			MethodCalls [][3]json.RawMessage `json:"methodCalls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var out [][3]any
		for _, c := range req.MethodCalls {
			var name, id string
			_ = json.Unmarshal(c[0], &name)
			_ = json.Unmarshal(c[2], &id)
			switch name {
			case "ParticipantIdentity/get":
				out = append(out, [3]any{name, map[string]any{"list": []any{map[string]any{"calendarAddress": "mailto:bob@x.test", "isDefault": true}}}, id})
			case "Calendar/get":
				out = append(out, [3]any{name, map[string]any{"list": []any{map[string]any{"id": "c1", "isDefault": true, "myRights": map[string]bool{"mayWriteAll": true}}}}, id})
			case "CalendarEvent/set":
				out = append(out, [3]any{name, map[string]any{"created": map[string]any{"e": map[string]string{"id": "ev1"}}}, id})
			default: // the read-back
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
	}))
	defer srv.Close()

	c := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "key"})
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, ams)
	ev, err := c.Create(context.Background(), NewEvent{Title: "Intro: Yara", Start: start, End: start.Add(30 * time.Minute), TimeZone: "Europe/Amsterdam",
		Attendees: []jmap.Address{{Name: "Yara", Email: "yara@example.com"}}})
	if !errors.Is(err, ErrUnread) || !errors.Is(err, jmap.ErrUnauthorized) {
		t.Fatalf("err %v, want ErrUnread and the refusal", err)
	}
	if ev.ID != "ev1" || ev.Title != "Intro: Yara" || !ev.Start.Equal(start) || !ev.End.Equal(start.Add(30*time.Minute)) {
		t.Fatalf("the event sent: %+v", ev)
	}
}
