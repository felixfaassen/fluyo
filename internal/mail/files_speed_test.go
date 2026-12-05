//go:build contract

package mail_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestFilesSpeed measures Files on a throwaway account of 50,000 messages, a third with an
// attachment: each JMAP call a Files page makes (the scan page at 100, 250 and 500 messages, the
// sender and the inside query), then whole Files calls, with p50, p95 and Stalwart's peak memory.
// The rare name and the one spreadsheet sit at the very end of the mailbox. It runs only with
// FLUYO_SPEED=1 (or a number of messages), stops before Stalwart nears its memory limit, and
// removes the account at the end.
func TestFilesSpeed(t *testing.T) {
	if os.Getenv("FLUYO_SPEED") == "" {
		t.Skip("set FLUYO_SPEED=1 (or a number of messages) to seed 50,000 messages and measure Files")
	}
	const runs = 20
	// Above stopAt MiB the test stops before Stalwart's memory limit (1Gi on the local instance, #76) kills it.
	const stopAt = 900
	total := 50_000
	if n, err := strconv.Atoi(os.Getenv("FLUYO_SPEED")); err == nil && n > 100 {
		total = n // a smaller mailbox, to try the test itself
	}
	hc := httpClient(t)
	u := newUser(t, hc, adminAuth(t), "filesspeed-"+randHex(4))
	ctx := context.Background()
	if err := u.jc.Session(ctx); err != nil {
		t.Fatal(err)
	}
	acct := u.jc.AccountID()
	blob := func(typ, content string) string {
		id, _, err := u.jc.Upload(ctx, typ, strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pdf, png := blob("application/pdf", "%PDF-1.4 report"), blob("image/png", "\x89PNG\r\n\x1a\nphoto")
	doc, csv := blob("application/msword", "minutes"), blob("text/csv", "a,b\n1,2\n")
	res, err := u.jc.Call(ctx, jmap.Invocation{"Mailbox/query", map[string]any{"accountId": acct, "filter": map[string]any{"role": "inbox"}}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	var mq struct{ IDs []string }
	if err := json.Unmarshal(res[0], &mq); err != nil || len(mq.IDs) != 1 {
		t.Fatalf("inbox: %v %s", err, res[0])
	}
	inbox := mq.IDs[0]

	// Message i is i minutes old; every third has a file. The rare name and the one spreadsheet are the two oldest files.
	senders := []string{"Lotte Smeets", "Ruben de Wit", "Noor Bakker", "Marloes Visser", "Femke Hoogland", "Bram Koster", "Sanne Vos", "Mark Jansen"}
	now := time.Now().UTC().Truncate(time.Minute)
	oldest := (total - 1) / 3 * 3 // the oldest message with a file
	start := time.Now()
	for from := 0; from < total; from += 250 {
		if mi := stalwartMi(); mi > stopAt {
			t.Fatalf("seeding stopped at %d messages: Stalwart at %d Mi", from, mi)
		}
		create := map[string]any{}
		for i := from; i < min(from+250, total); i++ {
			who := senders[i%len(senders)]
			e := map[string]any{
				"mailboxIds": map[string]bool{inbox: true}, "keywords": map[string]bool{"$seen": true},
				"from":       []map[string]string{{"name": who, "email": strings.ToLower(strings.Fields(who)[0]) + "@example.test"}},
				"to":         []map[string]string{{"email": u.addr}},
				"subject":    fmt.Sprintf("Message %d about the warehouse plans", i),
				"receivedAt": now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339),
				"bodyValues": map[string]any{"t": map[string]string{"value": fmt.Sprintf("Text of message %d.", i)}},
				"textBody":   []map[string]string{{"partId": "t", "type": "text/plain"}},
			}
			if i%3 == 0 {
				name, b, typ := fmt.Sprintf("report-%d.pdf", i), pdf, "application/pdf"
				switch {
				case i == oldest:
					name, b, typ = "budget-2019.csv", csv, "text/csv"
				case i == oldest-3:
					name = "kwartaalcijfers-2019.pdf"
				case i%10 == 3:
					name, b, typ = fmt.Sprintf("photo-%d.png", i), png, "image/png"
				case i%10 == 6:
					name, b, typ = fmt.Sprintf("minutes-%d.doc", i), doc, "application/msword"
				}
				e["attachments"] = []map[string]string{{"blobId": b, "type": typ, "name": name, "disposition": "attachment"}}
			}
			create[fmt.Sprint(i)] = e
		}
		var res []json.RawMessage
		for try := range 5 {
			if res, err = u.jc.Call(ctx, jmap.Invocation{"Email/set", map[string]any{"accountId": acct, "create": create}, "0"}); err == nil {
				break
			}
			time.Sleep(time.Duration(try+1) * 2 * time.Second) // the mail server's rate limit
		}
		if err != nil {
			t.Fatal(err)
		}
		var set struct {
			Created    map[string]any `json:"created"`
			NotCreated map[string]any `json:"notCreated"`
		}
		if err := json.Unmarshal(res[0], &set); err != nil || len(set.NotCreated) > 0 {
			t.Fatalf("Email/set at %d: %v %s", from, err, res[0])
		}
	}
	t.Logf("seeded %d messages in %s", total, time.Since(start).Round(time.Second))

	// The search index fills after the messages are stored: wait until every message from Mark is found by sender.
	want := 0
	for i := range total {
		if i%len(senders) == 7 {
			want++
		}
	}
	for try := 0; ; try++ {
		res, err := u.jc.Call(ctx, jmap.Invocation{"Email/query", map[string]any{
			"accountId": acct, "filter": map[string]any{"from": "mark"}, "calculateTotal": true, "limit": 1}, "0"})
		var q struct{ Total int }
		if err == nil {
			err = json.Unmarshal(res[0], &q)
		}
		if err == nil && q.Total == want {
			break
		}
		if try == 300 {
			t.Fatalf("index: %d of %d messages from Mark found: %v", q.Total, want, err)
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("indexed after %s", time.Since(start).Round(time.Second))

	// Each step runs at least runs times and for 30 seconds, while Stalwart's memory is read every
	// 3 seconds: the peak goes next to p50 and p95.
	measure := func(what string, f func() error) {
		var ds []time.Duration
		peak, done := 0, make(chan struct{})
		go func() {
			for {
				if mi := stalwartMi(); mi > peak {
					peak = mi
				}
				select {
				case <-done:
					return
				case <-time.After(3 * time.Second):
				}
			}
		}()
		for end := time.Now().Add(30 * time.Second); len(ds) < runs || time.Now().Before(end); {
			time.Sleep(200 * time.Millisecond) // a person clicks; the mail server limits requests per second
			at := time.Now()
			err := f()
			if rl := (*jmap.RateLimited)(nil); errors.As(err, &rl) {
				time.Sleep(max(rl.After, time.Second))
				continue
			}
			if err != nil {
				close(done)
				t.Fatalf("%s: %v", what, err)
			}
			ds = append(ds, time.Since(at))
			if peak > stopAt {
				close(done)
				t.Fatalf("%s: Stalwart at %d Mi, stopped before its limit", what, peak)
			}
		}
		close(done)
		slices.Sort(ds)
		n := len(ds)
		t.Logf("%-52s p50 %6s  p95 %6s  runs %4d  Stalwart peak %3d Mi", what, ds[n/2].Round(time.Millisecond), ds[n*95/100].Round(time.Millisecond), n, peak)
	}
	t.Logf("Stalwart before: %d Mi", stalwartMi())
	call := func(calls ...jmap.Invocation) func() error {
		return func() error { _, err := u.jc.Call(ctx, calls...); return err }
	}
	scan := func(n int, get bool) func() error {
		calls := []jmap.Invocation{{"Email/query", map[string]any{"accountId": acct, "filter": map[string]any{"hasAttachment": true}, "limit": n,
			"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}}}, "0"}}
		if get {
			calls = append(calls, jmap.Invocation{"Email/get", map[string]any{"accountId": acct,
				"properties":     []string{"id", "threadId", "receivedAt", "from", "subject", "attachments"},
				"bodyProperties": []string{"blobId", "name", "type", "size", "disposition", "cid"},
				"#ids":           map[string]any{"resultOf": "0", "name": "Email/query", "path": "/ids"}}, "1"})
		}
		return call(calls...)
	}
	// The span of the first scan page: the newest 500 messages with a file are the newest 1,500 messages.
	span := []any{map[string]any{"hasAttachment": true}, map[string]any{"after": now.Add(-1500 * time.Minute).Format(time.RFC3339)},
		map[string]any{"before": now.Add(time.Second).Format(time.RFC3339)}}
	word := func(k string) any {
		return map[string]any{"operator": "OR", "conditions": []any{map[string]any{k: "kwartaalcijfers"}, map[string]any{k: "kwartaalcijfers*"}}}
	}
	var elsewhere []any
	for _, k := range []string{"subject", "body", "from", "to", "cc", "bcc"} {
		elsewhere = append(elsewhere, word(k))
	}
	query := func(conds ...any) func() error {
		return call(jmap.Invocation{"Email/query", map[string]any{"accountId": acct,
			"filter": map[string]any{"operator": "AND", "conditions": append(append([]any{}, span...), conds...)}, "limit": 550}, "0"})
	}
	measure("JMAP: query 500 with a file, ids only", scan(500, false))
	for _, n := range []int{100, 250, 500} {
		measure(fmt.Sprintf("JMAP: scan page of %d (query + get attachments)", n), scan(n, true))
	}
	measure("JMAP: sender in the span (from, word or prefix)", query(word("from")))
	measure("JMAP: text in the span (word or prefix)", query(word("text")))
	measure("JMAP: inside only (text AND NOT six fields)", query(word("text"), map[string]any{"operator": "NOT", "conditions": elsewhere}))
	page := func(q mail.FileQuery) func() error {
		return func() error { _, err := u.m.Files(ctx, q, "", 50); return err }
	}
	if p, err := u.m.Files(ctx, mail.FileQuery{}, "", 50); err != nil || len(p.Files) != 50 {
		t.Fatalf("first page: %d files, %v", len(p.Files), err)
	}
	for _, q := range []mail.FileQuery{{Text: "kwartaalcijfers"}, {Kind: mail.Sheet}} {
		n, err := find(ctx, u.m, q)
		if err != nil {
			t.Fatalf("%+v not found: %v", q, err)
		}
		t.Logf("%+v: found on call %d", q, n)
	}
	measure("first page, no filter", page(mail.FileQuery{}))
	measure("first page, PDFs", page(mail.FileQuery{Kind: mail.PDF}))
	measure("first page, Spreadsheets (one, the oldest file)", page(mail.FileQuery{Kind: mail.Sheet}))
	measure("search a sender, first page (lotte)", page(mail.FileQuery{Text: "lotte"}))
	measure("search a rare name, first page (kwartaalcijfers)", page(mail.FileQuery{Text: "kwartaalcijfers"}))
	measure("search a rare name, every page to the hit", func() error { _, err := find(ctx, u.m, mail.FileQuery{Text: "kwartaalcijfers"}); return err })
	measure("Spreadsheets, every page to the hit", func() error { _, err := find(ctx, u.m, mail.FileQuery{Kind: mail.Sheet}); return err })
}

// find follows the cursor until a page holds a file, and says how many calls that took.
func find(ctx context.Context, m *mail.Mail, q mail.FileQuery) (int, error) {
	cursor := ""
	for n := 1; ; n++ {
		p, err := m.Files(ctx, q, cursor, 50)
		if err != nil {
			return n, err
		}
		if len(p.Files) > 0 {
			return n, nil
		}
		if cursor = p.Next; cursor == "" {
			return n, errNot
		}
	}
}

// stalwartMi is the memory of the instance's Stalwart in MiB, as kubectl top reads it; 0 when it cannot.
func stalwartMi() int {
	out, err := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "top", "pod", "-l", "app=stalwart", "--no-headers").Output()
	if err != nil {
		return 0
	}
	f := strings.Fields(string(out))
	if len(f) < 3 {
		return 0
	}
	mi, _ := strconv.Atoi(strings.TrimSuffix(f[2], "Mi"))
	return mi
}
