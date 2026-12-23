package drive

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
)

// bearer is the credential of a person signed in with the fake Stalwart: the token is the user name.
func bearer(user string) Credential {
	return func(context.Context) (string, bool) { return "Bearer " + user, true }
}

// edit opens name in the editor as user.
func (e *env) edit(user, name string) Editing {
	e.t.Helper()
	ed, err := e.as(user).Edit(name, bearer(user), time.Time{})
	if err != nil {
		e.t.Fatalf("edit %s as %s: %v", name, user, err)
	}
	return ed
}

// wopi sends one WOPI request for the file of ed; hdr are header pairs.
func (e *env) wopi(ed Editing, method, sub, body string, hdr ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	p := "/wopi/files/" + ed.FileID
	if sub != "" {
		p += "/" + sub
	}
	r := httptest.NewRequest(method, p+"?access_token="+ed.Token, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.d.WOPI("https://fluyo.test").ServeHTTP(w, r)
	return w
}

func fileInfo(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("CheckFileInfo: %d", w.Code)
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestWOPIOperations(t *testing.T) {
	e := newEnv(t)
	e.do("ben", "PUT", "/dav/drive/Team/offer.docx", "v1") // ben saved it last; anna saves in the editor
	ed := e.edit("anna", "/Team/offer.docx")
	if ed.ReadOnly || ed.FileID == "" || !ed.Expires.Equal(e.now.Add(EditorTTL)) {
		t.Fatalf("edit: %+v", ed)
	}

	info := fileInfo(t, e.wopi(ed, "GET", "", ""))
	if info["BaseFileName"] != "offer.docx" || info["Size"] != float64(2) || info["UserCanWrite"] != true || info["ReadOnly"] != false ||
		info["UserId"] != "anna@fluyo.test" || info["SupportsLocks"] != true || info["PostMessageOrigin"] != "https://fluyo.test" {
		t.Errorf("CheckFileInfo: %v", info)
	}
	if w := e.wopi(ed, "GET", "contents", ""); w.Code != http.StatusOK || w.Body.String() != "v1" || w.Header().Get("X-WOPI-ItemVersion") == "" {
		t.Errorf("GetFile: %d %q", w.Code, w.Body)
	}

	lock := func(override, id string, hdr ...string) *httptest.ResponseRecorder {
		return e.wopi(ed, "POST", "", "", append([]string{"X-WOPI-Override", override, "X-WOPI-Lock", id}, hdr...)...)
	}
	if w := lock("LOCK", "L1"); w.Code != http.StatusOK {
		t.Fatalf("Lock: %d", w.Code)
	}
	if w := lock("LOCK", "L1"); w.Code != http.StatusOK {
		t.Errorf("Lock again with the same id refreshes it: %d", w.Code)
	}
	if w := e.wopi(ed, "POST", "", "", "X-WOPI-Override", "GET_LOCK"); w.Code != http.StatusOK || w.Header().Get("X-WOPI-Lock") != "L1" {
		t.Errorf("GetLock: %d %q", w.Code, w.Header().Get("X-WOPI-Lock"))
	}
	if w := lock("LOCK", "L2"); w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "L1" {
		t.Errorf("Lock with another id: %d %q", w.Code, w.Header().Get("X-WOPI-Lock"))
	}
	if w := lock("REFRESH_LOCK", "L1"); w.Code != http.StatusOK {
		t.Errorf("RefreshLock: %d", w.Code)
	}
	if w := lock("REFRESH_LOCK", "L9"); w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "L1" {
		t.Errorf("RefreshLock with another id: %d", w.Code)
	}

	// PutFile with the lock: a new version, and an audit entry under the client documents.
	before, _ := e.d.Versions("/Team/offer.docx")
	e.now = e.now.Add(time.Second)
	w := e.wopi(ed, "POST", "contents", "v2", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L1")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "LastModifiedTime") {
		t.Fatalf("PutFile: %d %s", w.Code, w.Body)
	}
	if got := e.do("anna", "GET", "/dav/drive/Team/offer.docx", "").Body.String(); got != "v2" {
		t.Errorf("after PutFile the file reads %q", got)
	}
	after, _ := e.d.Versions("/Team/offer.docx")
	if len(after) != len(before)+1 {
		t.Fatalf("versions: %d before, %d after", len(before), len(after))
	}
	if by := after[len(after)-1].By; by != "anna@fluyo.test" {
		t.Errorf("the editor's version is by %q, want anna@fluyo.test", by)
	}
	puts, _ := e.log.Entries(func(x audit.Entry) bool { return x.Operation == "wopi-put-file" })
	if len(puts) != 1 || puts[0].Client != "documents" || puts[0].Actor != "anna@fluyo.test" || puts[0].Targets[0] != "/Team/offer.docx" || puts[0].Status != http.StatusCreated {
		t.Errorf("PutFile audit: %+v", puts)
	}
	if w := e.wopi(ed, "POST", "contents", "v3", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L2"); w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "L1" {
		t.Errorf("PutFile with another lock id: %d %q", w.Code, w.Header().Get("X-WOPI-Lock"))
	}

	// UnlockAndRelock, then Unlock.
	if w := lock("LOCK", "L2", "X-WOPI-OldLock", "L9"); w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "L1" {
		t.Errorf("UnlockAndRelock with a wrong old id: %d", w.Code)
	}
	if w := lock("LOCK", "L2", "X-WOPI-OldLock", "L1"); w.Code != http.StatusOK {
		t.Errorf("UnlockAndRelock: %d", w.Code)
	}
	if w := lock("UNLOCK", "L1"); w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "L2" {
		t.Errorf("Unlock with the old id: %d %q", w.Code, w.Header().Get("X-WOPI-Lock"))
	}
	if w := lock("UNLOCK", "L2"); w.Code != http.StatusOK {
		t.Errorf("Unlock: %d", w.Code)
	}
	if w := e.wopi(ed, "POST", "", "", "X-WOPI-Override", "GET_LOCK"); w.Header().Get("X-WOPI-Lock") != "" {
		t.Errorf("GetLock after Unlock: %q", w.Header().Get("X-WOPI-Lock"))
	}
	if w := lock("UNLOCK", "L2"); w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "" {
		t.Errorf("Unlock of an unlocked file: %d", w.Code)
	}
	locks, _ := e.log.Entries(func(x audit.Entry) bool {
		return strings.HasPrefix(x.Operation, "wopi-") && x.Operation != "wopi-put-file"
	})
	if len(locks) == 0 || locks[0].Client != "documents" {
		t.Errorf("lock audit: %+v", locks)
	}
	if w := e.wopi(ed, "POST", "", "", "X-WOPI-Override", "RENAME_FILE"); w.Code != http.StatusNotImplemented {
		t.Errorf("RenameFile: %d", w.Code)
	}
}

// Without the lock only an empty file takes a save; a save on content replaced since is refused
// with Collabora's 1010.
func TestWOPIPutFileRules(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	e.do("anna", "PUT", "/dav/drive/Team/empty.docx", "")
	ed := e.edit("anna", "/Team/a.docx")
	if w := e.wopi(ed, "POST", "contents", "x", "X-WOPI-Override", "PUT"); w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "" {
		t.Errorf("PutFile without a lock: %d", w.Code)
	}
	empty := e.edit("anna", "/Team/empty.docx")
	if w := e.wopi(empty, "POST", "contents", "first", "X-WOPI-Override", "PUT"); w.Code != http.StatusOK {
		t.Errorf("PutFile on an empty file without a lock: %d", w.Code)
	}

	stamp := fileInfo(t, e.wopi(ed, "GET", "", ""))["LastModifiedTime"].(string)
	e.wopi(ed, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L")
	w := e.wopi(ed, "POST", "contents", "v2", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L", "X-COOL-WOPI-Timestamp", stamp)
	if w.Code != http.StatusOK {
		t.Fatalf("PutFile with the current timestamp: %d", w.Code)
	}
	w = e.wopi(ed, "POST", "contents", "v3", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L", "X-COOL-WOPI-Timestamp", stamp)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"COOLStatusCode":1010`) {
		t.Errorf("PutFile on a stale timestamp: %d %s", w.Code, w.Body)
	}
	if got := e.do("anna", "GET", "/dav/drive/Team/a.docx", "").Body.String(); got != "v2" {
		t.Errorf("the file reads %q", got)
	}
}

// A person removed from the folder's group loses the file on the next call, without waiting for
// the drive's session cache.
func TestWOPIAccessLostMidSession(t *testing.T) {
	e := newEnv(t)
	e.do("ben", "PUT", "/dav/drive/Team/a.docx", "v1")
	ed := e.edit("anna", "/Team/a.docx")
	e.wopi(ed, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L")
	if w := e.wopi(ed, "GET", "contents", ""); w.Code != http.StatusOK {
		t.Fatalf("GetFile: %d", w.Code)
	}
	e.st.mu.Lock()
	e.st.groups["anna"] = nil
	e.st.mu.Unlock()
	for _, w := range []*httptest.ResponseRecorder{
		e.wopi(ed, "GET", "", ""),
		e.wopi(ed, "GET", "contents", ""),
		e.wopi(ed, "POST", "contents", "anna's", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L"),
	} {
		if w.Code != http.StatusNotFound {
			t.Errorf("after removal: %d, want 404", w.Code)
		}
	}
	if got := e.do("ben", "GET", "/dav/drive/Team/a.docx", "").Body.String(); got != "v1" {
		t.Errorf("the file reads %q", got)
	}
}

// A token is for one person and one file, until it expires or its sign-in ends.
func TestWOPITokenRefused(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "a")
	e.do("anna", "PUT", "/dav/drive/Team/b.docx", "b")
	a, b := e.edit("anna", "/Team/a.docx"), e.edit("anna", "/Team/b.docx")
	if w := e.wopi(Editing{FileID: b.FileID, Token: a.Token}, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a's token on b: %d", w.Code)
	}
	if w := e.wopi(Editing{FileID: a.FileID, Token: "forged"}, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a forged token: %d", w.Code)
	}
	if w := e.wopi(Editing{FileID: a.FileID}, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", w.Code)
	}
	// The token in the Authorization header, as Collabora also sends it.
	r := httptest.NewRequest("GET", "/wopi/files/"+a.FileID+"/contents", nil)
	r.Header.Set("Authorization", "Bearer "+a.Token)
	w := httptest.NewRecorder()
	e.d.WOPI("").ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "a" {
		t.Errorf("token in the header: %d", w.Code)
	}

	ended, err := e.as("anna").Edit("/Team/a.docx", func(context.Context) (string, bool) { return "", false }, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if w := e.wopi(ended, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a token whose sign-in ended: %d", w.Code)
	}
	other, err := e.as("anna").Edit("/Team/a.docx", bearer("ben"), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if w := e.wopi(other, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a token whose credential is someone else's: %d", w.Code)
	}

	e.now = e.now.Add(EditorTTL)
	if w := e.wopi(a, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("an expired token: %d", w.Code)
	}
	if _, err := e.as("anna").Edit("/Team", bearer("anna"), time.Time{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a top-level folder: %v", err)
	}
	if _, err := e.as("carl").Edit("/Team/a.docx", bearer("carl"), time.Time{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("carl outside the group: %v", err)
	}
	if _, err := e.as("anna").Edit("/Team/none.docx", bearer("anna"), time.Time{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a file that is not there: %v", err)
	}
}

// While Word holds the file over WebDAV, the editor opens it to read and cannot lock or save it.
func TestWOPIWordHoldsTheLock(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/deck.pptx", "anna's")
	if w := e.do("anna", "LOCK", "/dav/drive/Team/deck.pptx", lockBody, "Timeout", "Second-600"); w.Code != http.StatusOK {
		t.Fatalf("LOCK: %d", w.Code)
	}
	ed := e.edit("ben", "/Team/deck.pptx")
	if !ed.ReadOnly || ed.LockedBy != "anna@fluyo.test" {
		t.Errorf("edit while Word holds it: %+v", ed)
	}
	info := fileInfo(t, e.wopi(ed, "GET", "", ""))
	if info["UserCanWrite"] != false || info["ReadOnly"] != true {
		t.Errorf("CheckFileInfo: %v", info)
	}
	w := e.wopi(ed, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L")
	if w.Code != http.StatusConflict || w.Header().Get("X-WOPI-Lock") != "" || !strings.Contains(w.Header().Get("X-WOPI-LockFailureReason"), "anna@fluyo.test") {
		t.Errorf("Lock: %d %q %q", w.Code, w.Header().Get("X-WOPI-Lock"), w.Header().Get("X-WOPI-LockFailureReason"))
	}
	if w := e.wopi(ed, "POST", "contents", "ben's", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L"); w.Code != http.StatusConflict {
		t.Errorf("PutFile: %d", w.Code)
	}
	if got := e.do("anna", "GET", "/dav/drive/Team/deck.pptx", "").Body.String(); got != "anna's" {
		t.Errorf("the file reads %q", got)
	}
}

// While the editor holds the file, Word's LOCK and any WebDAV write answer 423, without a
// conflict copy; the admin sees the lock as the browser's.
func TestWOPIBrowserHoldsTheLock(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/deck.pptx", "v1")
	ed := e.edit("ben", "/Team/deck.pptx")
	if w := e.wopi(ed, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L"); w.Code != http.StatusOK {
		t.Fatalf("Lock: %d", w.Code)
	}
	if w := e.do("anna", "LOCK", "/dav/drive/Team/deck.pptx", lockBody, "Timeout", "Second-600"); w.Code != http.StatusLocked {
		t.Errorf("Word's LOCK: %d, want 423", w.Code)
	}
	if w := e.do("anna", "PUT", "/dav/drive/Team/deck.pptx", "anna's"); w.Code != http.StatusLocked || w.Header().Get("Fluyo-Conflict-Copy") != "" {
		t.Errorf("a PUT without the lock: %d %q, want 423 and no copy", w.Code, w.Header().Get("Fluyo-Conflict-Copy"))
	}
	if w := e.do("anna", "DELETE", "/dav/drive/Team/deck.pptx", ""); w.Code != http.StatusLocked {
		t.Errorf("DELETE: %d", w.Code)
	}
	if _, err := e.as("anna").Restore("/Team/deck.pptx", "1"); !errors.Is(err, ErrLocked) {
		t.Errorf("restore: %v", err)
	}
	// Another person in the same document saves with the editor's lock id.
	other := e.edit("anna", "/Team/deck.pptx")
	if w := e.wopi(other, "POST", "contents", "v2", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L"); w.Code != http.StatusOK {
		t.Errorf("anna's PutFile in the shared document: %d", w.Code)
	}
	ls, _ := e.d.Locks().List()
	if len(ls) != 1 || !ls[0].Browser || ls[0].User != "ben@fluyo.test" {
		t.Errorf("locks: %+v", ls)
	}
	items, _ := e.as("anna").List("/Team")
	if len(items) != 1 || items[0].LockedBy != "ben@fluyo.test" || !items[0].InBrowser {
		t.Errorf("listing: %+v", items)
	}

	// A folder above a file the editor holds stays, and the answer names the file.
	e.do("anna", "MKCOL", "/dav/drive/Team/Sales", "")
	e.do("anna", "PUT", "/dav/drive/Team/Sales/offer.docx", "v1")
	sales := e.edit("ben", "/Team/Sales/offer.docx")
	if w := e.wopi(sales, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "S"); w.Code != http.StatusOK {
		t.Fatalf("Lock offer.docx: %d", w.Code)
	}
	for _, who := range []string{"anna", "ben"} {
		if w := e.do(who, "DELETE", "/dav/drive/Team/Sales", ""); w.Code != http.StatusLocked || !strings.Contains(w.Body.String(), "/Team/Sales/offer.docx") {
			t.Errorf("%s DELETE Sales: %d %q, want 423 naming the file", who, w.Code, w.Body)
		}
	}
	if w := e.do("anna", "GET", "/dav/drive/Team/Sales/offer.docx", ""); w.Body.String() != "v1" {
		t.Errorf("offer.docx reads %q after the refused delete", w.Body)
	}
}

// A reader opens the file to read and can neither lock nor save it.
func TestWOPIReader(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	ed := e.edit("dora", "/Team/a.docx")
	if !ed.ReadOnly || ed.LockedBy != "" {
		t.Errorf("edit: %+v", ed)
	}
	if info := fileInfo(t, e.wopi(ed, "GET", "", "")); info["UserCanWrite"] != false {
		t.Errorf("CheckFileInfo: %v", info)
	}
	if w := e.wopi(ed, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L"); w.Code != http.StatusNotFound {
		t.Errorf("Lock: %d", w.Code)
	}
	if w := e.wopi(ed, "POST", "contents", "x", "X-WOPI-Override", "PUT"); w.Code != http.StatusNotFound {
		t.Errorf("PutFile: %d", w.Code)
	}
}

// A file's id stays the same through a rename, a move with its folder, and Word's save by backup.
func TestWOPIFileIDStable(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "MKCOL", "/dav/drive/Team/Acme", "")
	e.do("anna", "PUT", "/dav/drive/Team/Acme/offer.docx", "v1")
	ed := e.edit("anna", "/Team/Acme/offer.docx")

	e.do("anna", "MOVE", "/dav/drive/Team/Acme/offer.docx", "", "Destination", "/dav/drive/Team/Acme/final.docx")
	if info := fileInfo(t, e.wopi(ed, "GET", "", "")); info["BaseFileName"] != "final.docx" {
		t.Errorf("after rename: %v", info)
	}
	e.do("anna", "MOVE", "/dav/drive/Team/Acme", "", "Destination", "/dav/drive/Team/Clients")
	if w := e.wopi(ed, "GET", "contents", ""); w.Code != http.StatusOK || w.Body.String() != "v1" {
		t.Errorf("after moving the folder: %d", w.Code)
	}
	if again := e.edit("anna", "/Team/Clients/final.docx"); again.FileID != ed.FileID {
		t.Errorf("id after the moves: %s, want %s", again.FileID, ed.FileID)
	}

	// Word on a mounted drive: the document to a backup, its new file in place, the backup deleted.
	e.do("anna", "MOVE", "/dav/drive/Team/Clients/final.docx", "", "Destination", "/dav/drive/Team/Clients/~backup.tmp")
	e.do("anna", "PUT", "/dav/drive/Team/Clients/~new.tmp", "v2")
	e.do("anna", "MOVE", "/dav/drive/Team/Clients/~new.tmp", "", "Destination", "/dav/drive/Team/Clients/final.docx")
	e.do("anna", "DELETE", "/dav/drive/Team/Clients/~backup.tmp", "")
	if w := e.wopi(ed, "GET", "contents", ""); w.Code != http.StatusOK || w.Body.String() != "v2" {
		t.Errorf("after Word's save: %d %q", w.Code, w.Body)
	}
}

// A save larger than MaxSave answers 413 and leaves the file as it was, with or without a length.
func TestWOPIPutFileTooLarge(t *testing.T) {
	e := newEnv(t)
	e.d.maxSave = 4
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	ed := e.edit("anna", "/Team/a.docx")
	e.wopi(ed, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L")
	if w := e.wopi(ed, "POST", "contents", "12345", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L"); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a save with a length above the cap: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/wopi/files/"+ed.FileID+"/contents?access_token="+ed.Token, io.MultiReader(strings.NewReader("123"), strings.NewReader("45")))
	r.ContentLength = -1
	r.Header.Set("X-WOPI-Override", "PUT")
	r.Header.Set("X-WOPI-Lock", "L")
	w := httptest.NewRecorder()
	e.d.WOPI("").ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a save without a length above the cap: %d", w.Code)
	}
	if got := e.do("anna", "GET", "/dav/drive/Team/a.docx", "").Body.String(); got != "v1" {
		t.Errorf("the file reads %q", got)
	}
	if w := e.wopi(ed, "POST", "contents", "1234", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L"); w.Code != http.StatusOK {
		t.Errorf("a save at the cap: %d", w.Code)
	}
}

// A token ends with the credential it stands on, and one person holds at most maxGrants tokens.
func TestWOPIGrantLimits(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	ed, err := e.as("anna").Edit("/Team/a.docx", bearer("anna"), e.now.Add(time.Hour))
	if err != nil || !ed.Expires.Equal(e.now.Add(time.Hour)) {
		t.Fatalf("edit with a credential ending in an hour: %+v %v", ed, err)
	}
	e.now = e.now.Add(time.Hour)
	if w := e.wopi(ed, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("after the credential ended: %d", w.Code)
	}

	first := e.edit("anna", "/Team/a.docx")
	var last Editing
	for range maxGrants {
		e.now = e.now.Add(time.Second)
		last = e.edit("anna", "/Team/a.docx")
	}
	ben := e.edit("ben", "/Team/a.docx")
	if w := e.wopi(first, "GET", "contents", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("the oldest of %d tokens: %d", maxGrants+1, w.Code)
	}
	for _, x := range []Editing{last, ben} {
		if w := e.wopi(x, "GET", "contents", ""); w.Code != http.StatusOK {
			t.Errorf("a newer token: %d", w.Code)
		}
	}
	n := 0
	for _, g := range e.d.grants {
		if g.user == "anna@fluyo.test" {
			n++
		}
	}
	if n != maxGrants {
		t.Errorf("anna holds %d tokens, want %d", n, maxGrants)
	}
}

// A WebDAV client that names the editor's lock token still cannot write through it.
func TestWOPILockTokenOnlyForTheHost(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	ed := e.edit("anna", "/Team/a.docx")
	e.wopi(ed, "POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L")
	tok, err := e.d.locks.WOPIToken("/Team/a.docx", "L")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"anna", "ben"} {
		if w := e.do(user, "PUT", "/dav/drive/Team/a.docx", user+"'s", "If", "(<"+tok+">)"); w.Code < 400 {
			t.Errorf("%s's WebDAV PUT with the editor's token: %d", user, w.Code)
		}
	}
	if got := e.do("anna", "GET", "/dav/drive/Team/a.docx", "").Body.String(); got != "v1" {
		t.Errorf("the file reads %q", got)
	}
}
