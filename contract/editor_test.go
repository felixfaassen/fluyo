//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// TestDocumentEditContract proves, against an instance with the drive and documents on, that a
// real .docx opens in Collabora Online and saves back into the drive: Fluyo gives the token and
// the editor's address (open-drive-document), Collabora reads the file over WOPI from the API's
// Service (FLUYO_WOPI_URL) and loads it in a jail (--o:mount_jail_tree=false, no extra
// capabilities), and a save from the editor is a new version of the file. It speaks to Collabora
// over its WebSocket as the browser's editor page does.
func TestDocumentEditContract(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	admin := adminAuth(t)
	name := "docct-" + randHex(3)
	tok, _ := login(t, hc, name, createAccount(t, hc, admin, name), "")
	dir := "/People/" + name + "@" + domain
	file := dir + "/planning-renovation.docx"

	// The own folder is made on the first visit; the file goes in over WebDAV, as Word saves it.
	call(t, tok, nil, "GET", "/api/v1/drive/list?path="+url.QueryEscape(dir), nil, 200, nil)
	docx, err := os.ReadFile("../testdata/seed/files/planning-renovation.docx")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("PUT", apiBase+"/dav/drive"+file, bytes.NewReader(docx))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("PUT %s: %v %v", file, err, resp)
	}
	_ = resp.Body.Close()
	versions := func() int {
		var v struct{ Items []struct{ ID string } }
		call(t, tok, nil, "GET", "/api/v1/drive/versions?path="+url.QueryEscape(file), nil, 200, &v)
		return len(v.Items)
	}
	before := versions()

	var ed struct {
		URL            string `json:"url"`
		AccessToken    string `json:"accessToken"`
		AccessTokenTTL int64  `json:"accessTokenTtl"`
		ReadOnly       bool   `json:"readOnly"`
	}
	call(t, tok, nil, "POST", "/api/v1/drive/open", map[string]string{"path": file}, 200, &ed)
	u, err := url.Parse(ed.URL)
	if err != nil || !strings.HasPrefix(ed.URL, documentsBase+"/browser/") || ed.ReadOnly {
		t.Fatalf("open-drive-document: %q read only %v", ed.URL, ed.ReadOnly)
	}
	src := u.Query().Get("WOPISrc")
	if !strings.HasPrefix(src, "http://fluyo:8080/wopi/files/") {
		t.Fatalf("WOPISrc %q: Collabora accepts only http://fluyo:8080 (aliasgroup1)", src)
	}
	t.Log("OK Fluyo gives the editor's address with the WOPISrc on the API's Service")

	// The editor page's WebSocket: /cool/<document URL with its token>/ws, then coolclient and load.
	doc := src + "?access_token=" + url.QueryEscape(ed.AccessToken) + "&access_token_ttl=" + strconv.FormatInt(ed.AccessTokenTTL, 10)
	ws := "ws" + strings.TrimPrefix(documentsBase, "http") + "/cool/" + url.QueryEscape(doc) + "/ws?WOPISrc=" + url.QueryEscape(src) + "&compat=/ws"
	cfg, err := websocket.NewConfig(ws, apiBase)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatalf("Collabora's WebSocket: %v", err)
	}
	defer func() { _ = conn.Close() }()
	send := func(msg string) {
		if err := websocket.Message.Send(conn, msg); err != nil {
			t.Fatalf("send %q: %v", strings.Fields(msg)[0], err)
		}
	}
	// await reads messages until one starts with a prefix in want; an error message fails the test.
	await := func(what string, within time.Duration, want ...string) string {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(within))
		for {
			var b []byte
			if err := websocket.Message.Receive(conn, &b); err != nil {
				t.Fatalf("%s: %v\n%s", what, err, collaboraLog(t))
			}
			m := string(b)
			for _, w := range want {
				if strings.HasPrefix(m, w) {
					return m
				}
			}
			if strings.HasPrefix(m, "error:") {
				t.Fatalf("%s: %.300s\n%s", what, m, collaboraLog(t))
			}
		}
	}
	send("coolclient 0.1")
	send("load url=" + url.QueryEscape(doc) + " lang=en-US deviceFormFactor=desktop")
	// The first start of a document process copies the template into its jail: allow two minutes.
	await("loading the document", 2*time.Minute, "status:", "statusupdate:")
	t.Log("OK Collabora loads the .docx over WOPI, in its jail")

	send("save dontTerminateEdit=1 dontSaveIfUnmodified=0")
	res := await("saving", time.Minute, "unocommandresult:")
	if !strings.Contains(res, ".uno:Save") || strings.Contains(res, `"success":false`) || strings.Contains(res, `"success":"false"`) {
		t.Fatalf("save: %.300s\n%s", res, collaboraLog(t))
	}
	if err := retry(func() error {
		if n := versions(); n <= before {
			return fmt.Errorf("%d versions, %d before the save", n, before)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Log("OK a save in Collabora is a new version of the file in the drive")
}

// accessTokens hides the tokens in Collabora's WOPI URLs.
var accessTokens = regexp.MustCompile(`access_token(%3D|=)[^&%\s"]+`)

// collaboraLog is the end of Collabora's log, tokens hidden, for a failed load or save.
func collaboraLog(t *testing.T) string {
	out, err := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "logs", "deploy/collabora", "--tail=60").CombinedOutput() //nolint:gosec // G204: fixed program, the context is the test's own setting
	if err != nil {
		return "kubectl logs deploy/collabora: " + err.Error()
	}
	return "Collabora's log:\n" + accessTokens.ReplaceAllString(string(out), "access_token=…")
}
