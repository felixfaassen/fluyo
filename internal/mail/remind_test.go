package mail

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// fakeStore is a JMAP server holding mailboxes and emails, enough for Remind and ReturnDue.
type fakeStore struct {
	emails      map[string]*email
	next        int
	failDestroy bool
	failImport  string // the blob id whose import is refused
	failUpdate  string // the message id whose update the server fails
	calls       []string
	extraBoxes  []map[string]any // mailboxes created with Mailbox/set
	sent        []map[string]any // emails created with Email/set and submitted
	script      string           // the text of the fluyo Sieve script, once written
	unindexed   string           // a message id the from filter misses, as an index that lags delivery
	uploads     []string         // the content types of uploaded blobs
	// identities is what Identity/get returns, nil for the one identity of the account's own address.
	identities []any
	submitted  []string // the identity ids of the submissions
	// noDirectory refuses Principal/query (forbidden), as for a key without the permission.
	noDirectory bool
}

// owner is the principal Principal/query finds for an address: the user's own account a for
// noor's addresses, the group g for the team's (aliases included), nobody else.
func owner(addr string) []string {
	switch addr = strings.ToLower(addr); {
	case strings.HasPrefix(addr, "noor"):
		return []string{"a"}
	case strings.HasPrefix(addr, "team"):
		return []string{"g"}
	}
	return []string{}
}

// maxObjectsInGet is the fake's cap on the ids of one get call and the updates of one set call,
// Stalwart's default for both (maxObjectsInGet, maxObjectsInSet).
const maxObjectsInGet = 500

var fakeBoxes = []map[string]any{
	{"id": "in", "name": "Inbox", "role": "inbox"}, {"id": "tr", "name": "Trash", "role": "trash"},
	{"id": "se", "name": "Sent", "role": "sent"}, {"id": "dr", "name": "Drafts", "role": "drafts"},
	{"id": "ns", "name": "New senders"}, {"id": "up", "name": "Updates"}, {"id": "rc", "name": "Receipts"},
	{"id": "rp", "name": "To reply"}, {"id": "kp", "name": "Keep"}, {"id": "rm", "name": "Remind me"},
}

func (f *fakeStore) serve(t *testing.T) *Mail {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"apiUrl": srv.URL + "/api", "uploadUrl": srv.URL + "/upload/{accountId}",
				"primaryAccounts": map[string]string{"urn:ietf:params:jmap:mail": "a"},
				// Stalwart names an account by its primary address; a group the user is in shows as an account of its own.
				"accounts": map[string]any{"a": map[string]any{"name": "noor@example.nl", "isPersonal": true},
					"g": map[string]any{"name": "Team@example.nl", "isPersonal": false}}})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/upload/") {
			b, _ := io.ReadAll(r.Body)
			f.uploads = append(f.uploads, r.Header.Get("Content-Type"))
			_ = json.NewEncoder(w).Encode(map[string]any{"blobId": "up" + strconv.Itoa(len(f.uploads)), "size": len(b)})
			return
		}
		var req struct{ MethodCalls [][3]json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		for _, e := range f.emails {
			e.ThreadID = threadOf(e) // a message without a thread is a conversation of its own
		}
		var out []any
		results := map[string]any{} // call id → result, for back-references
		for _, c := range req.MethodCalls {
			var name, id string
			var args map[string]any
			_ = json.Unmarshal(c[0], &name)
			_ = json.Unmarshal(c[1], &args)
			_ = json.Unmarshal(c[2], &id)
			f.calls = append(f.calls, name)
			var res any
			if u, ok := args["update"].(map[string]any); ok && len(u) > maxObjectsInGet {
				out = append(out, []any{"error", map[string]any{"type": "requestTooLarge"}, id})
				continue
			}
			if strings.HasSuffix(name, "/get") && len(idsOf(args, results)) > maxObjectsInGet {
				out = append(out, []any{"error", map[string]any{"type": "requestTooLarge"}, id})
				continue
			}
			if name == "Principal/query" && f.noDirectory {
				out = append(out, []any{"error", map[string]any{"type": "forbidden"}, id})
				continue
			}
			switch name {
			case "Principal/query":
				res = map[string]any{"ids": owner(args["filter"].(map[string]any)["email"].(string))}
			case "Mailbox/get":
				res = map[string]any{"list": slices.Concat(fakeBoxes, f.extraBoxes)}
			case "Mailbox/set":
				created := map[string]any{}
				for k, v := range args["create"].(map[string]any) {
					b := maps.Clone(v.(map[string]any))
					b["id"] = "box-" + k
					f.extraBoxes = append(f.extraBoxes, b)
					created[k] = map[string]any{"id": b["id"]}
				}
				res = map[string]any{"created": created}
			case "Identity/get":
				ids := f.identities
				if ids == nil {
					ids = []any{map[string]any{"id": "me", "name": "Noor", "email": "noor@example.nl"}}
				}
				res = map[string]any{"list": ids}
			case "EmailSubmission/set":
				f.submitted = append(f.submitted, fmt.Sprint(args["create"].(map[string]any)["s"].(map[string]any)["identityId"]))
				res = map[string]any{"created": map[string]any{"s": map[string]any{"id": "sub"}}}
			case "SieveScript/get":
				res = map[string]any{"state": "s", "list": []any{}}
				if f.script != "" {
					res = map[string]any{"state": "s", "list": []any{map[string]any{"id": "sc", "name": scriptName, "blobId": "blob", "isActive": true}}}
				}
			case "Blob/get":
				res = map[string]any{"list": []any{}}
				if f.script != "" {
					res = map[string]any{"list": []any{map[string]any{"id": "blob", "data:asText": f.script}}}
				}
			case "Blob/upload":
				if b, ok := args["create"].(map[string]any)["b"].(map[string]any); ok && b["type"] == "application/sieve" {
					f.script = b["data"].([]any)[0].(map[string]any)["data:asText"].(string)
				}
				res = map[string]any{"created": map[string]any{"b": map[string]any{"id": "blob"}}}
			case "SieveScript/set":
				res = map[string]any{"created": map[string]any{"s": map[string]any{"id": "sc"}}, "newState": "s2"}
			case "Email/query":
				var l []*email
				for _, e := range f.emails {
					if e.ID == f.unindexed && e.MailboxIDs["up"] || match(args["filter"].(map[string]any), e) {
						l = append(l, e)
					}
				}
				slices.SortFunc(l, func(a, b *email) int {
					if c := b.ReceivedAt.Compare(a.ReceivedAt); c != 0 {
						return c
					}
					return strings.Compare(a.ID, b.ID)
				})
				ids, threads := []string{}, map[string]bool{}
				for _, e := range l {
					if args["collapseThreads"] == true {
						if threads[threadOf(e)] {
							continue
						}
						threads[threadOf(e)] = true
					}
					ids = append(ids, e.ID)
				}
				if pos, ok := args["position"].(float64); ok {
					ids = ids[min(int(pos), len(ids)):]
				}
				if n, ok := args["limit"].(float64); ok {
					ids = ids[:min(int(n), len(ids))]
				}
				res = map[string]any{"ids": ids}
			case "Email/get":
				list := []any{}
				for _, k := range idsOf(args, results) {
					if e := f.emails[k]; e != nil {
						list = append(list, onlyProps(e, args["properties"]))
					}
				}
				res = map[string]any{"list": list}
			case "Thread/get":
				list := []any{}
				for _, t := range idsOf(args, results) {
					var ids []string
					for _, e := range f.emails {
						if threadOf(e) == t {
							ids = append(ids, e.ID)
						}
					}
					slices.Sort(ids)
					if ids != nil {
						list = append(list, map[string]any{"id": t, "emailIds": ids})
					}
				}
				res = map[string]any{"list": list}
			case "Email/import":
				e := args["emails"].(map[string]any)["e"].(map[string]any)
				if e["blobId"] == f.failImport {
					res = map[string]any{"notCreated": map[string]any{"e": map[string]any{"type": "overQuota"}}}
					break
				}
				f.next++
				nid := "n" + strconv.Itoa(f.next)
				ne := &email{ID: nid, BlobID: e["blobId"].(string), MailboxIDs: map[string]bool{}, Keywords: map[string]bool{}}
				for k := range e["mailboxIds"].(map[string]any) {
					ne.MailboxIDs[k] = true
				}
				for k := range e["keywords"].(map[string]any) {
					ne.Keywords[k] = true
				}
				ne.ReceivedAt, _ = time.Parse(time.RFC3339, e["receivedAt"].(string))
				f.emails[nid] = ne
				res = map[string]any{"created": map[string]any{"e": map[string]any{"id": nid}}}
			case "Email/set":
				created := map[string]any{}
				if c, ok := args["create"].(map[string]any); ok {
					for k, v := range c {
						f.sent = append(f.sent, v.(map[string]any))
						created[k] = map[string]any{"id": "sent-" + k}
					}
				}
				notDestroyed := map[string]any{}
				if l, ok := args["destroy"].([]any); ok {
					for _, v := range l {
						if f.failDestroy {
							notDestroyed[v.(string)] = map[string]any{"type": "forbidden"}
						} else {
							delete(f.emails, v.(string))
						}
					}
				}
				notUpdated := map[string]any{}
				if u, ok := args["update"].(map[string]any); ok {
					for k, p := range u {
						e := f.emails[k]
						if k == f.failUpdate {
							notUpdated[k] = map[string]any{"type": "serverFail"}
							continue
						}
						boxes, kw := maps.Clone(e.MailboxIDs), maps.Clone(e.Keywords)
						for path, v := range p.(map[string]any) {
							kind, key, patch := strings.Cut(path, "/")
							m := kw
							if kind == "mailboxIds" {
								m = boxes
							}
							switch {
							case !patch: // the whole property
								clear(m)
								for b := range v.(map[string]any) {
									m[b] = true
								}
							case v == nil:
								delete(m, key)
							default:
								m[key] = true
							}
						}
						if len(boxes) == 0 { // RFC 8621: a message is in at least one mailbox
							notUpdated[k] = map[string]any{"type": "invalidProperties"}
							continue
						}
						e.MailboxIDs, e.Keywords = boxes, kw
					}
				}
				res = map[string]any{"created": created, "notDestroyed": notDestroyed, "notUpdated": notUpdated}
			default:
				t.Errorf("unexpected method %s", name)
			}
			// A round trip through JSON, as a real server's result would look to a back-reference.
			b, _ := json.Marshal(res)
			var generic any
			_ = json.Unmarshal(b, &generic)
			results[id] = generic
			out = append(out, []any{name, res, id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
	}))
	t.Cleanup(srv.Close)
	return New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "t"})
}

// threadOf is a fake message's thread: its ThreadID, or its own id when it has none.
func threadOf(e *email) string {
	if e.ThreadID != "" {
		return e.ThreadID
	}
	return e.ID
}

// onlyProps gives e with only the asked properties and its id, as JMAP does; all of it without a list.
func onlyProps(e *email, props any) any {
	l, ok := props.([]any)
	if !ok {
		return e
	}
	var all map[string]any
	b, _ := json.Marshal(e)
	_ = json.Unmarshal(b, &all)
	out := map[string]any{"id": e.ID}
	for _, p := range l {
		if v, ok := all[p.(string)]; ok {
			out[p.(string)] = v
		}
	}
	return out
}

// match evaluates the JMAP filters Fluyo sends: inMailbox, after and AND/OR/NOT operators.
func match(f map[string]any, e *email) bool {
	if op, ok := f["operator"].(string); ok {
		for _, c := range f["conditions"].([]any) {
			m := match(c.(map[string]any), e)
			if op == "NOT" && m {
				return false
			}
			if op == "OR" && m {
				return true
			}
			if op == "AND" && !m {
				return false
			}
		}
		return op != "OR"
	}
	if box, ok := f["inMailbox"].(string); ok && !e.MailboxIDs[box] {
		return false
	}
	if not, ok := f["inMailboxOtherThan"].([]any); ok {
		other := false
		for b := range e.MailboxIDs {
			other = other || !slices.Contains(not, any(b))
		}
		if !other {
			return false
		}
	}
	if kw, ok := f["hasKeyword"].(string); ok && !e.Keywords[kw] {
		return false
	}
	if f["hasAttachment"] == true && len(e.Attachments) == 0 {
		return false
	}
	if from, ok := f["from"].(string); ok && !strings.Contains(strings.ToLower(fmt.Sprint(e.From)), strings.ToLower(from)) {
		return false
	}
	if text, ok := f["text"].(string); ok {
		// Every word a whole word of the subject, the preview or the senders, or its start when it ends
		// in *: like Stalwart, not in attachment names.
		hay := strings.FieldsFunc(strings.ToLower(fmt.Sprint(e.Subject, " ", e.Preview, " ", e.From)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		for _, w := range strings.Fields(strings.ToLower(text)) {
			stem, pre := strings.CutSuffix(w, "*")
			if !slices.ContainsFunc(hay, func(h string) bool { return h == stem || pre && strings.HasPrefix(h, stem) }) {
				return false
			}
		}
	}
	if after, ok := f["after"].(string); ok {
		t, _ := time.Parse(time.RFC3339, after)
		if !e.ReceivedAt.After(t) {
			return false
		}
	}
	return true
}

// idsOf reads the ids of a get call, or resolves its back-reference ("/ids" or "/list/*/<prop>").
func idsOf(args map[string]any, results map[string]any) []string {
	var out []string
	if l, ok := args["ids"].([]any); ok {
		for _, v := range l {
			out = append(out, v.(string))
		}
		return out
	}
	ref, ok := args["#ids"].(map[string]any)
	if !ok {
		return nil
	}
	r := results[ref["resultOf"].(string)].(map[string]any)
	path := ref["path"].(string)
	if path == "/ids" {
		for _, v := range r["ids"].([]any) {
			out = append(out, v.(string))
		}
		return out
	}
	prop := strings.TrimPrefix(path, "/list/*/")
	for _, it := range r["list"].([]any) {
		switch v := it.(map[string]any)[prop].(type) {
		case string:
			if v != "" && !slices.Contains(out, v) {
				out = append(out, v)
			}
		case []any:
			for _, x := range v {
				out = append(out, x.(string))
			}
		}
	}
	return out
}

func TestRemindAndReturn(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	f := &fakeStore{emails: map[string]*email{
		"due":   {ID: "due", BlobID: "b1", MailboxIDs: map[string]bool{"in": true, "rp": true}, Keywords: map[string]bool{"$seen": true, "$flagged": true}},
		"early": {ID: "early", BlobID: "b2", MailboxIDs: map[string]bool{"up": true}, Keywords: map[string]bool{}},
	}}
	m := f.serve(t)

	if err := m.Remind(ctx, "due", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := m.Remind(ctx, "early", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	d := f.emails["due"]
	if d.MailboxIDs["in"] || !d.MailboxIDs["rm"] || !d.MailboxIDs["rp"] {
		t.Fatalf("reminded message: out of the Inbox into Remind me, To reply kept: %v", d.MailboxIDs)
	}
	if at, ok := remindAt(d.Keywords); !ok || !at.Equal(now.Add(-time.Minute)) {
		t.Fatalf("due time stored: %v %v", at, ok)
	}
	// A second Remind replaces the time instead of adding one.
	if err := m.Remind(ctx, "early", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := countRemind(f.emails["early"].Keywords); n != 1 {
		t.Fatalf("early has %d remind keywords", n)
	}

	got, err := m.ReturnDue(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Old != "due" {
		t.Fatalf("returned %v, want due only", got)
	}
	if _, ok := f.emails["due"]; ok {
		t.Error("the original stays after a successful import")
	}
	n := f.emails[got[0].New]
	if !n.MailboxIDs["in"] || n.MailboxIDs["rm"] || !n.MailboxIDs["rp"] || n.Keywords["$seen"] || !n.Keywords["$flagged"] ||
		!n.Keywords[back] || countRemind(n.Keywords) != 0 || n.BlobID != "b1" || !n.ReceivedAt.Equal(now) {
		t.Fatalf("returned copy: %+v", n)
	}
	if !f.emails["early"].MailboxIDs["rm"] {
		t.Error("an early reminder came back")
	}

	// Cancel: back in the Inbox at once, same id.
	if err := m.Unremind(ctx, "early"); err != nil {
		t.Fatal(err)
	}
	if e := f.emails["early"]; !e.MailboxIDs["in"] || e.MailboxIDs["rm"] || countRemind(e.Keywords) != 0 {
		t.Fatalf("cancelled: %+v", e)
	}
	if err := m.Unremind(ctx, "early"); err == nil {
		t.Error("cancelling a message outside Remind me must fail")
	}
}

// A failure between the import and the destroy leaves the copy and the original: a duplicate,
// never a loss, and the original does not come back a second time.
func TestReturnDueDestroyFails(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	f := &fakeStore{failDestroy: true, emails: map[string]*email{
		"due": {ID: "due", BlobID: "b1", MailboxIDs: map[string]bool{"rm": true},
			Keywords: map[string]bool{remindPrefix + strconv.FormatInt(now.Unix(), 10): true}},
	}}
	m := f.serve(t)
	if got, err := m.ReturnDue(ctx, now); err == nil || len(got) != 1 || got[0].Old != "due" {
		t.Fatalf("a failed destroy must report an error and still list the copy for its audit entry: %+v %v", got, err)
	}
	if len(f.emails) != 2 {
		t.Fatalf("want the original and its copy, have %d messages", len(f.emails))
	}
	if o := f.emails["due"]; len(o.MailboxIDs) != 1 || !o.MailboxIDs["tr"] || countRemind(o.Keywords) != 0 {
		t.Fatalf("the original is not in the trash alone, without its reminder: %+v", o)
	}
	got, err := m.ReturnDue(ctx, now.Add(time.Minute))
	if err != nil || len(got) != 0 || len(f.emails) != 2 {
		t.Fatalf("second run: %v %v, %d messages", got, err, len(f.emails))
	}
}

func countRemind(kw map[string]bool) int {
	n := 0
	for k := range kw {
		if strings.HasPrefix(k, remindPrefix) {
			n++
		}
	}
	return n
}

// Back for you ends once the message is read, also when another client read it.
func TestBackOnlyWhileUnread(t *testing.T) {
	if !(email{Keywords: map[string]bool{back: true}}).summary().Back {
		t.Error("an unread returned message is not Back")
	}
	if (email{Keywords: map[string]bool{back: true, "$seen": true}}).summary().Back {
		t.Error("a returned message read elsewhere is still Back")
	}
}

// A message that fails to import waits for the next run; the other due messages still come back.
func TestReturnDueImportFails(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	due := map[string]bool{remindPrefix + strconv.FormatInt(now.Unix(), 10): true}
	f := &fakeStore{failImport: "b1", emails: map[string]*email{
		"one": {ID: "one", BlobID: "b1", MailboxIDs: map[string]bool{"rm": true}, Keywords: maps.Clone(due)},
		"two": {ID: "two", BlobID: "b2", MailboxIDs: map[string]bool{"rm": true}, Keywords: maps.Clone(due)},
	}}
	m := f.serve(t)
	got, err := m.ReturnDue(ctx, now)
	if err == nil || !strings.Contains(err.Error(), "import one") {
		t.Fatalf("the failed import is not reported: %v", err)
	}
	if len(got) != 1 || got[0].Old != "two" {
		t.Fatalf("the second message did not return: %+v", got)
	}
	if o := f.emails["one"]; !o.MailboxIDs["rm"] || countRemind(o.Keywords) != 1 {
		t.Fatalf("the failed one must stay due for the next run: %+v", o)
	}
}
