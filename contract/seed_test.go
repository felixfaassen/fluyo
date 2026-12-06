//go:build contract

package contract

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/template"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
)

// The demo account `make seed` fills. The password is for a local dev instance only.
const (
	demoUser     = "demo"
	demoPassword = "fluyo-demo-dev-only"
	seedDir      = "../testdata/seed"
)

// localContexts are the kubectl contexts of a dev machine; any other needs FLUYO_SEED_FORCE=1.
var localContexts = []string{"rancher-desktop", "docker-desktop", "orbstack", "minikube", "colima"}

// TestSeed recreates account demo and fills every stream, Files, Trash and Drafts with mail from
// testdata/seed. The mail is imported into New senders, where delivery files mail from a new
// sender, with its own Message-ID, references and received time; demo's own replies go to Sent.
// Then demo sorts it through the API with the web app's session. Import takes the place of
// delivery over SMTP: Stalwart lets one sender domain send one recipient 25 messages an hour,
// fewer than one run needs. It runs only from `make seed`.
func TestSeed(t *testing.T) {
	if os.Getenv("FLUYO_SEED") != "1" {
		t.Skip("run with make seed")
	}
	if !slices.Contains(localContexts, kubeContext) && !strings.HasPrefix(kubeContext, "kind-") && !strings.HasPrefix(kubeContext, "k3d-") &&
		os.Getenv("FLUYO_SEED_FORCE") != "1" {
		t.Fatalf("context %q is not a local one; set FLUYO_SEED_FORCE=1 to seed it anyway", kubeContext)
	}
	start := time.Now()
	hc := httpClient(t, instanceTLS(t))
	admin := adminAuth(t)

	// Reset: the demo account of an earlier run goes, with its mail and its Fluyo state (that lives
	// in the account's Sieve script); then demo comes back empty.
	var accounts struct {
		List []struct{ ID, Name string } `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Account/get",{"properties":["name"]},"0"]`, &accounts)
	for _, a := range accounts.List {
		if a.Name == demoUser {
			destroyAccount(t, hc, admin, a.Name, a.ID)
		}
	}
	newAccount(t, hc, admin, demoUser, demoPassword)
	demoAddr := demoUser + "@" + domain
	d := &demoClient{t: t, session: webLogin(t, hc, demoUser, demoPassword)}
	d.call("GET", "/api/v1/mail/streams/newsenders", nil, 200, nil) // Fluyo makes its folders on the first call
	tok, _ := login(t, hc, demoUser, demoPassword, "")
	im := newImporter(t, hc, tok)
	t.Log("OK demo recreated and signed in to the web app")

	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	at := func(daysAgo, h, m int) time.Time {
		return day.AddDate(0, 0, -daysAgo).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}

	// The long conversation: Sanne writes four times, demo answers three times, once with a file
	// that is only in the reply.
	subject := "Renovation of the warehouse: planning"
	sanne := "Sanne de Vries <sanne@bouwbureau-devries.test>"
	var refs []string
	for i, l := range []letter{
		{from: sanne, at: at(5, 9, 12), files: []string{"planning-renovation.docx"},
			text: "Hi,\n\nAttached is the planning for the renovation. Demolition starts in week 2; could you check the order of the work?\n\nSanne"},
		{from: demoAddr, at: at(5, 11, 40), text: "Hi Sanne,\n\nThe order works for us. Electrics before the floor would save a week, if the builders agree."},
		{from: sanne, at: at(4, 8, 55), text: "Thanks. Is there a budget for the kitchen yet? The supplier needs to know by Friday.\n\nSanne"},
		{from: demoAddr, at: at(4, 10, 20), files: []string{"budget-renovation.xlsx"},
			text: "Here is the budget: 9,800 for the kitchen, and the rest per line in the sheet."},
		{from: sanne, at: at(3, 16, 5), text: "The kitchen fits. One question: the underfloor heating adds a week. Can the move shift to 23 February?\n\nSanne"},
		{from: demoAddr, at: at(2, 9, 30), text: "23 February is fine. I'll tell the team."},
		{from: sanne, at: at(1, 14, 10), text: "Great, I'll tell the builders. See you Monday on site.\n\nSanne"},
	} {
		l.subject, l.refs = reSubject(subject, i), refs
		if l.from == demoAddr {
			l.to = sanne
		} else {
			l.to = demoAddr
		}
		refs = append(refs, im.add(l))
	}

	// A conversation with several people.
	group := "Team outing on Friday"
	refs = nil
	for i, l := range []letter{
		{from: "Ruben Smit <ruben@hetpakhuis.test>", cc: "Ines Jansen <ines@hetpakhuis.test>, Marloes Visser <marloes@hetpakhuis.test>", at: at(2, 13, 0),
			files: []string{"route-and-tickets.zip"},
			text:  "Hi all,\n\nFriday we take the boat from the quay at 14:30, dinner at De Haven after. Route and tickets are in the zip.\n\nRuben"},
		{from: "Ines Jansen <ines@hetpakhuis.test>", cc: "Ruben Smit <ruben@hetpakhuis.test>, Marloes Visser <marloes@hetpakhuis.test>", at: at(2, 13, 25),
			files: []string{"team-outing-boat.png"}, text: "Lovely! Here's last year's picture to get in the mood.\n\nInes"},
		{from: "Marloes Visser <marloes@hetpakhuis.test>", cc: "Ruben Smit <ruben@hetpakhuis.test>, Ines Jansen <ines@hetpakhuis.test>", at: at(2, 14, 2),
			text: "I'll bring the cake. Who needs a bike from the station?\n\nMarloes"},
	} {
		l.to, l.subject, l.refs = demoAddr, reSubject(group, i), refs
		refs = append(refs, im.add(l))
	}

	for _, l := range []letter{
		{from: "Femke de Boer <femke@deboer-advies.test>", at: at(1, 16, 45), subject: "Question about the quote", text: "Hi,\n\nDoes the quote include the network cabling, or is that separate?\n\nFemke"},
		{from: "Daan Mulder <daan@mulder-vastgoed.test>", at: at(1, 10, 5), subject: "Can you check the lease before Friday?", text: "Hi,\n\nThe new lease for the warehouse is ready. Could you read it and tell me before Friday if anything is missing?\n\nDaan"},
		{from: "Joris Kok <joris@hetpakhuis.test>", at: at(3, 9, 0), subject: "Wifi and door code for the new office", text: "Wifi: Pakhuis-Gast, password harbour-2027\nDoor code: 4471, then #\n\nJoris"},
		{from: "Anouk Peters <anouk@kickoff-events.test>", at: at(2, 11, 15), subject: "Venue for the January kickoff", text: "Hi,\n\nWe hold the venue for 15 January until next week. Shall I book it?\n\nAnouk"},
		{from: "Pieter Hendriks <pieter@kok-administratie.test>", at: at(1, 8, 30), subject: "Call me back about the invoice", text: "Hi,\n\nThere's a question about invoice 2026-1187. Could you call me back today?\n\nPieter"},
		{from: "Lotte Bos <lotte@bos.test>", at: at(3, 12, 20), subject: "Lunch on Thursday?", text: "Lunch Thursday at the market? Lotte"},
		// New senders: no decision, so they wait.
		{from: "Mila Vermeer <mila@studio-vermeer.test>", at: at(1, 9, 40), subject: "Introduction: interior design for the warehouse", text: "Hello,\n\nI read about your renovation and would love to show you our work for offices in old buildings.\n\nMila Vermeer"},
		{from: "Talentbureau <jobs@talentbureau.test>", at: at(2, 15, 0), subject: "An opportunity that fits you", text: "Hi,\n\nA client of ours is looking for someone with your background. Do you have 15 minutes this week?"},
		{from: "Parkeren Utrecht <noreply@parkeren-utrecht.test>", at: at(4, 7, 0), subject: "Your parking permit is ready", text: "Your parking permit for zone Oost is ready. It starts on 1 January 2027."},
		// Receipts, each with a PDF.
		{from: "Spoorweg Reizen <tickets@spoorweg.test>", at: at(4, 19, 12), subject: "Your e-ticket Utrecht Centraal - Amsterdam Centraal",
			text: "Your ticket for Friday 12 December is attached. Have a good trip.", files: []string{"rail-ticket-utrecht-amsterdam.pdf"}},
		{from: "Wolkhosting <billing@wolkhosting.test>", at: at(5, 6, 0), subject: "Invoice 2026-1187",
			text: "Your invoice for December is attached. It was paid by direct debit.", files: []string{"invoice-2026-1187.pdf"}},
	} {
		l.to = demoAddr
		im.add(l)
	}
	var updates []string
	for i := range 7 {
		when := at(6-i%6, 7, 30+i)
		raw := newsletter(t, i, demoAddr, when)
		updates = append(updates, fromOf(t, raw))
		im.addRaw(raw, when, false)
	}
	t.Logf("OK %d messages imported", im.n)

	// Screening, as the person does from New senders.
	decide := map[string]string{
		"sanne@bouwbureau-devries.test": "in", "ruben@hetpakhuis.test": "in", "ines@hetpakhuis.test": "in", "marloes@hetpakhuis.test": "in",
		"femke@deboer-advies.test": "in", "daan@mulder-vastgoed.test": "in", "joris@hetpakhuis.test": "in",
		"anouk@kickoff-events.test": "in", "pieter@kok-administratie.test": "in", "lotte@bos.test": "in",
		"tickets@spoorweg.test": "receipts", "billing@wolkhosting.test": "receipts",
	}
	for _, s := range updates {
		decide[s] = "updates"
	}
	for sender, decision := range decide {
		d.call("POST", "/api/v1/mail/senders/decide", map[string]string{"sender": sender, "decision": decision}, 204, nil)
	}
	inbox := d.waitStream("inbox", func(ms []item) bool { return len(ms) == 13 })
	d.waitStream("newsenders", func(ms []item) bool { return len(ms) == 3 })
	d.waitStream("updates", func(ms []item) bool { return len(ms) == 7 })
	d.waitStream("receipts", func(ms []item) bool { return len(ms) == 2 })
	t.Log("OK every sender screened")

	// What the person did: read all but one, sorted a few, deleted one, started a draft.
	byS := func(s string) string {
		for _, m := range inbox {
			if m.Subject == s {
				return m.ID
			}
		}
		t.Fatalf("no %q in the Inbox", s)
		return ""
	}
	for _, m := range inbox {
		if m.Subject != "Question about the quote" {
			d.call("PUT", "/api/v1/mail/messages/"+m.ID+"/seen", nil, 204, nil)
		}
	}
	d.call("PUT", "/api/v1/mail/conversations/to-reply", map[string]any{"ids": []string{byS("Can you check the lease before Friday?")}}, 200, nil)
	d.call("PUT", "/api/v1/mail/conversations/keep", map[string]any{"ids": []string{byS("Wifi and door code for the new office")}}, 200, nil)
	d.call("POST", "/api/v1/mail/conversations/delete", map[string]any{"ids": []string{byS("Lunch on Thursday?")}}, 200, nil)
	d.call("POST", "/api/v1/mail/drafts", map[string]any{"to": []any{map[string]string{"name": "Sanne de Vries", "email": "sanne@bouwbureau-devries.test"}},
		"subject": "Notes for Monday", "text": "Hi Sanne,\n\nA few things for Monday on site:\n- the kitchen wall"}, 201, nil)

	// Remind me: the first reminder from the web app creates the scheduler's key. A key left from
	// the demo account of an earlier run is refused at the scheduler's next tick and dropped; until
	// a fresh key exists, setting the reminder again asks for one.
	nextWeek := time.Now().AddDate(0, 0, 7).Truncate(time.Hour)
	venue := map[string]any{"ids": []string{byS("Venue for the January kickoff")}, "at": nextWeek}
	for deadline := time.Now().Add(3 * time.Minute); ; {
		d.call("PUT", "/api/v1/mail/conversations/remind", venue, 200, nil)
		var out struct{ Items []audit.Entry }
		d.call("GET", "/api/v1/audit?limit=1&operation=create-scheduler-key", nil, 200, &out)
		if len(out.Items) == 1 && out.Items[0].Time.After(start) && out.Items[0].Status == 201 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the scheduler holds no fresh key for demo after 3 minutes")
		}
		time.Sleep(15 * time.Second)
	}
	d.call("PUT", "/api/v1/mail/conversations/remind", map[string]any{"ids": []string{byS("Call me back about the invoice")}, "at": time.Now().Add(time.Minute)}, 200, nil)
	d.waitStreamFor("inbox", 4*time.Minute, func(ms []item) bool {
		return slices.ContainsFunc(ms, func(m item) bool { return m.Back && m.Subject == "Call me back about the invoice" })
	})
	t.Log("OK one reminder came back to the Inbox, one waits for next week")

	// The summary: what demo sees, against what the seed made.
	count := func(path string, key string) int {
		var out map[string]json.RawMessage
		d.call("GET", path, nil, 200, &out)
		var list []json.RawMessage
		_ = json.Unmarshal(out[key], &list)
		return len(list)
	}
	rows := []struct {
		name, path, key string
		want            int
	}{
		{"Inbox", "/api/v1/mail/streams/inbox?limit=100", "items", 6},
		{"New senders", "/api/v1/mail/streams/newsenders?limit=100", "items", 3},
		{"Updates", "/api/v1/mail/streams/updates?limit=100", "items", 7},
		{"Receipts", "/api/v1/mail/streams/receipts?limit=100", "items", 2},
		{"To reply", "/api/v1/mail/streams/toreply?limit=100", "items", 1},
		{"Keep", "/api/v1/mail/streams/keep?limit=100", "items", 1},
		{"Remind me", "/api/v1/mail/streams/remind?limit=100", "items", 1},
		{"Trash", "/api/v1/mail/streams/trash?limit=100", "items", 1},
		{"Drafts", "/api/v1/mail/drafts", "items", 1},
		{"Files", "/api/v1/mail/files?limit=100", "files", 6},
	}
	fmt.Printf("\n%-12s %5s %5s\n", "", "count", "want")
	bad := false
	for _, r := range rows {
		n := count(r.path, r.key)
		mark := ""
		if n != r.want {
			mark, bad = "  <-", true
		}
		fmt.Printf("%-12s %5d %5d%s\n", r.name, n, r.want, mark)
	}
	var conv struct{ Items []item }
	d.call("GET", "/api/v1/mail/streams/inbox?limit=100", nil, 200, &conv)
	for _, m := range conv.Items {
		if strings.HasSuffix(m.Subject, subject) && m.Count != 7 {
			t.Errorf("the conversation with Sanne holds %d messages, want 7", m.Count)
		}
		if (m.Subject == "Question about the quote") != m.Unread && !m.Back {
			t.Errorf("%q: unread %v", m.Subject, m.Unread)
		}
	}
	if bad {
		t.Fatal("a count differs from what the seed made")
	}
	fmt.Printf("\nSign in as %s (%s), password %s: for a local dev instance only.\n\n", demoUser, demoAddr, demoPassword)
}

type item struct {
	ID, Subject  string
	Unread, Back bool
	Count        int
}

func reSubject(s string, i int) string {
	if i > 0 {
		return "Re: " + s
	}
	return s
}

// demoClient calls the API as the web app does: with the session cookie and Fluyo-Client: web.
type demoClient struct {
	t       *testing.T
	session *http.Cookie
}

func (d *demoClient) do(method, path, ctype string, body io.Reader, status int, out any) {
	d.t.Helper()
	req, _ := http.NewRequest(method, apiBase+path, body)
	req.AddCookie(d.session)
	req.Header.Set("Fluyo-Client", "web")
	req.Header.Set("Content-Type", ctype)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		d.t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, resp.StatusCode, status, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			d.t.Fatal(err)
		}
	}
}

func (d *demoClient) call(method, path string, in any, status int, out any) {
	d.t.Helper()
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	d.do(method, path, "application/json", body, status, out)
}

// waitStream lists stream by message until ok holds, for up to a minute, and returns the list.
func (d *demoClient) waitStream(stream string, ok func([]item) bool) []item {
	d.t.Helper()
	return d.waitStreamFor(stream, time.Minute, ok)
}

func (d *demoClient) waitStreamFor(stream string, wait time.Duration, ok func([]item) bool) []item {
	d.t.Helper()
	for deadline := time.Now().Add(wait); ; {
		var out struct{ Items []item }
		d.call("GET", "/api/v1/mail/streams/"+stream+"?by=message&limit=100", nil, 200, &out)
		if ok(out.Items) {
			return out.Items
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("%s did not reach the expected state in %s: %d messages", stream, wait, len(out.Items))
		}
		time.Sleep(2 * time.Second)
	}
}

// letter is one plain message, with files from testdata/seed/files.
type letter struct {
	from, to, cc, subject, text, id string
	refs, files                     []string
	at                              time.Time
}

func (l letter) raw(t *testing.T) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\n", l.from, l.to)
	if l.cc != "" {
		fmt.Fprintf(&b, "Cc: %s\r\n", l.cc)
	}
	fmt.Fprintf(&b, "Subject: %s\r\nDate: %s\r\nMessage-ID: <%s>\r\nMIME-Version: 1.0\r\n", l.subject, l.at.Format(time.RFC1123Z), l.id)
	if len(l.refs) > 0 {
		fmt.Fprintf(&b, "In-Reply-To: <%s>\r\nReferences: <%s>\r\n", l.refs[len(l.refs)-1], strings.Join(l.refs, "> <"))
	}
	text := strings.ReplaceAll(l.text, "\n", "\r\n") + "\r\n"
	if len(l.files) == 0 {
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n" + text)
		return b.String()
	}
	b.WriteString("Content-Type: multipart/mixed; boundary=m1\r\n\r\n--m1\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + text)
	for _, f := range l.files {
		fmt.Fprintf(&b, "--m1\r\nContent-Type: %s; name=%q\r\nContent-Disposition: attachment; filename=%q\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n",
			typeOf(f), f, f, wrap64(seedFile(t, "files", f)))
	}
	b.WriteString("--m1--\r\n")
	return b.String()
}

// newsletter renders message i of testdata/seed/updates, its pictures from testdata/seed/pictures.
func newsletter(t *testing.T, i int, to string, at time.Time) string {
	paths, _ := filepath.Glob(filepath.Join(seedDir, "updates", "*.eml"))
	if len(paths) != 7 {
		t.Fatalf("testdata/seed/updates holds %d messages, want 7", len(paths))
	}
	tpl, err := template.New(filepath.Base(paths[i])).Funcs(template.FuncMap{
		"pic": func(name string) string { return wrap64(seedFile(t, "pictures", name)) },
	}).ParseFiles(paths[i])
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := tpl.Execute(&b, map[string]string{"To": to, "Date": at.Format(time.RFC1123Z), "ID": randHex(8)}); err != nil {
		t.Fatal(err)
	}
	return received(at) + strings.ReplaceAll(b.String(), "\n", "\r\n")
}

// received is the header the mail server adds on delivery, so the message carries its arrival.
func received(at time.Time) string {
	return "Received: from mx.seed.test by mail." + domain + " with ESMTPS; " + at.Format(time.RFC1123Z) + "\r\n"
}

// importer puts messages into demo's account as delivery would: mail to demo in New senders,
// unread, where Fluyo files mail from a sender without a decision; demo's own in Sent, read.
type importer struct {
	t                *testing.T
	jc               *jmap.Client
	newSenders, sent string
	n                int
}

func newImporter(t *testing.T, hc *http.Client, tok string) *importer {
	ctx := context.Background()
	jc := &jmap.Client{HTTP: hc, Server: base, Token: tok}
	if err := jc.Session(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := jc.Call(ctx, jmap.Invocation{"Mailbox/get", map[string]any{"accountId": jc.AccountID(), "properties": []string{"name", "role"}}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	var boxes struct {
		List []struct{ ID, Name, Role string }
	}
	if err := json.Unmarshal(res[0], &boxes); err != nil {
		t.Fatal(err)
	}
	im := &importer{t: t, jc: jc}
	for _, b := range boxes.List {
		switch {
		case b.Name == "New senders":
			im.newSenders = b.ID
		case b.Role == "sent":
			im.sent = b.ID
		}
	}
	if im.newSenders == "" || im.sent == "" {
		t.Fatalf("demo has no New senders or Sent mailbox: %+v", boxes.List)
	}
	return im
}

// add imports l, sent by demo when it goes to someone else, and returns its Message-ID.
func (im *importer) add(l letter) string {
	l.id = randHex(8) + "@seed.fluyo.test"
	sent := l.to != demoUser+"@"+domain
	raw := l.raw(im.t)
	if !sent {
		raw = received(l.at) + raw
	}
	im.addRaw(raw, l.at, sent)
	return l.id
}

// addRaw imports one message per call, so the messages of a conversation arrive in order and
// Stalwart threads a reply onto the message it answers.
func (im *importer) addRaw(raw string, at time.Time, sent bool) {
	im.t.Helper()
	ctx := context.Background()
	blob, _, err := im.jc.Upload(ctx, "message/rfc822", strings.NewReader(raw))
	if err != nil {
		im.t.Fatal(err)
	}
	box, keywords := im.newSenders, map[string]bool{}
	if sent {
		box, keywords = im.sent, map[string]bool{"$seen": true}
	}
	res, err := im.jc.Call(ctx, jmap.Invocation{"Email/import", map[string]any{"accountId": im.jc.AccountID(), "emails": map[string]any{
		"e": map[string]any{"blobId": blob, "mailboxIds": map[string]bool{box: true}, "keywords": keywords, "receivedAt": at.UTC().Format(time.RFC3339)},
	}}, "0"})
	if err != nil {
		im.t.Fatal(err)
	}
	var out struct {
		NotCreated map[string]any `json:"notCreated"`
	}
	_ = json.Unmarshal(res[0], &out)
	if len(out.NotCreated) > 0 {
		im.t.Fatalf("import: %v", out.NotCreated)
	}
	im.n++
}

func fromOf(t *testing.T, raw string) string {
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	a, err := mail.ParseAddress(m.Header.Get("From"))
	if err != nil {
		t.Fatal(err)
	}
	return a.Address
}

func seedFile(t *testing.T, dir, name string) []byte {
	b, err := os.ReadFile(filepath.Join(seedDir, dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func typeOf(name string) string {
	return map[string]string{
		".pdf": "application/pdf", ".png": "image/png", ".zip": "application/zip",
		".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	}[filepath.Ext(name)]
}

// wrap64 is base64 in lines of 76 characters, as MIME wants.
func wrap64(b []byte) string {
	s := base64.StdEncoding.EncodeToString(b)
	var out strings.Builder
	for len(s) > 76 {
		out.WriteString(s[:76] + "\n")
		s = s[76:]
	}
	out.WriteString(s)
	return out.String()
}
