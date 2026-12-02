package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

func TestIntrospect(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		tok := r.FormValue("token")
		if r.URL.Path != "/auth/introspect" || r.Header.Get("Authorization") != "Bearer "+tok {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		switch tok {
		case "good":
			_, _ = fmt.Fprint(w, `{"active":true,"username":"bob@x.test","client_id":"c1","exp":2000}`)
		case "revoked":
			_, _ = fmt.Fprint(w, `{"active":false}`)
		default:
			http.Error(w, "", http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	now := time.Unix(1000, 0)
	who := Introspect(srv.Client(), srv.URL+"/", func() time.Time { return now })
	ctx := context.Background()

	for range 2 {
		id, err := who(ctx, "good")
		if err != nil || id.User != "bob@x.test" || id.ClientID != "c1" {
			t.Fatalf("%+v %v", id, err)
		}
	}
	if calls != 1 {
		t.Fatalf("cached token asked %d times", calls)
	}
	now = time.Unix(2000, 0) // expired: ask again
	if _, err := who(ctx, "good"); err != nil || calls != 2 {
		t.Fatalf("after expiry: %v, %d calls", err, calls)
	}
	for _, tok := range []string{"revoked", "bad"} {
		if _, err := who(ctx, tok); !errors.Is(err, jmap.ErrUnauthorized) {
			t.Errorf("%s: %v", tok, err)
		}
	}
}
