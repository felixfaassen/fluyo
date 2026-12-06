package mail

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

var noor = map[string]string{"name": "Noor Bakker", "role": "Consultant", "phone": "+31 30 123 45 67", "email": "noor@bakker-advies.nl"}

func blocks() HTMLSignature {
	return HTMLSignature{Mode: "blocks", Colour: "#1f5f5b",
		Lines: []SigLine{{Text: "{name}", Bold: true}, {Text: "{role} · Bakker Advies"}, {Text: "{phone} · {email}"}},
		Links: []SigLink{{Text: "bakker-advies.nl", URL: "https://bakker-advies.nl"}}}
}

func TestBlockLine(t *testing.T) {
	for _, c := range []struct {
		text   string
		fields map[string]string
		want   string
		ok     bool
	}{
		{"{phone} · {email}", noor, "+31 30 123 45 67 · noor@bakker-advies.nl", true},
		{"{phone} · {email}", map[string]string{"email": "d@x.nl"}, "d@x.nl", true},
		{"{phone} · {email}", map[string]string{"phone": "06"}, "06", true},
		{"{role}, {phone} · {email}", map[string]string{"role": "Lead", "email": "d@x.nl"}, "Lead · d@x.nl", true},
		{"{role} · Bakker Advies", map[string]string{}, "", false},
		{"Tel {phone} · {email}", map[string]string{"email": "d@x.nl"}, "d@x.nl", true},
		{"bakker-advies.nl", nil, "bakker-advies.nl", true},
		{"{name} <b>", map[string]string{"name": "A & B"}, "A &amp; B &lt;b&gt;", true},
	} {
		got, ok := blockLine(c.text, c.fields)
		if got != c.want || ok != c.ok {
			t.Errorf("%q with %v: %q %v, want %q %v", c.text, c.fields, got, ok, c.want, c.ok)
		}
	}
}

func TestRenderBlocks(t *testing.T) {
	got := RenderHTMLSignature(blocks(), noor, "cid:"+LogoCID)
	for _, want := range []string{`<img src="cid:logo@fluyo"`, `<b style="color:#1f5f5b;font-size:15px">Noor Bakker</b>`,
		"Consultant · Bakker Advies", `<a href="https://bakker-advies.nl" style="color:#1f5f5b">bakker-advies.nl</a>`, "<table"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	daan := RenderHTMLSignature(blocks(), map[string]string{"name": "Daan", "email": "d@x.nl"}, "")
	if strings.Contains(daan, "Bakker Advies") || strings.Contains(daan, "·") || strings.Contains(daan, "<img") || !strings.Contains(daan, "d@x.nl") {
		t.Errorf("empty fields: %s", daan)
	}
	if RenderHTMLSignature(HTMLSignature{}, noor, "x") != "" {
		t.Error("no mode renders a signature")
	}
}

func TestRenderCodeKeepsTheLineRule(t *testing.T) {
	code := `<table><tr><td><img src="{logo}" width="56"></td><td><b>{name}</b><br>{role} · Bakker Advies<br>` +
		`<a href="tel:{phone}">{phone}</a><br><a href="mailto:{email}">{email}</a></td></tr></table>`
	clean, _ := sanitizeSignature(code)
	got := renderCode(clean, map[string]string{"name": "Daan & co", "email": "d@x.nl"}, "")
	if strings.Contains(got, "Bakker Advies") || strings.Contains(got, "tel:") || strings.Contains(got, "<img") {
		t.Errorf("lines with an empty field or the logo stayed: %s", got)
	}
	if !strings.Contains(got, "<b>Daan &amp; co</b>") || !strings.Contains(got, `href="mailto:d@x.nl"`) {
		t.Errorf("fields not filled: %s", got)
	}
	if got := renderCode(clean, noor, "https://f/logo"); !strings.Contains(got, `src="https://f/logo"`) || !strings.Contains(got, "Consultant · Bakker Advies") {
		t.Errorf("all filled: %s", got)
	}
}

func TestSanitizeSignature(t *testing.T) {
	clean, removed := sanitizeSignature(`<link rel="stylesheet" href="https://fonts.googleapis.com/css?family=Inter">` +
		`<script>alert(1)</script><form><input></form><p onclick="x()" style="color:red" class="c">Hi <img src="https://track.example/p.gif">` +
		`<img src="{logo}" alt="Logo"><a href="javascript:x()">bad</a><a href="https://ok.nl">ok</a>` +
		`<span style="background:url(https://x.nl/a.png)">u</span><svg><circle/></svg></p><style>@import url("https://fonts.googleapis.com/x");</style>`)
	for _, bad := range []string{"script", "alert", "form", "input", "onclick", "track.example", "javascript", "url(", "class=", "svg", "fonts.googleapis"} {
		if strings.Contains(clean, bad) {
			t.Errorf("%q kept: %s", bad, clean)
		}
	}
	for _, good := range []string{`style="color:red"`, `<img src="{logo}" alt="Logo"/>`, `<a href="https://ok.nl">ok</a>`, "Hi "} {
		if !strings.Contains(clean, good) {
			t.Errorf("%q removed: %s", good, clean)
		}
	}
	for _, want := range []string{"a font from fonts.googleapis.com", "<script>", "<form>", "a picture from track.example; the logo is the only picture, as {logo}"} {
		if !slices.Contains(removed, want) {
			t.Errorf("removed %q not reported: %q", want, removed)
		}
	}
	if c, r := sanitizeSignature(`<b>{name}</b><br><a href="mailto:{email}">{email}</a>`); len(r) != 0 || !strings.Contains(c, `mailto:{email}`) {
		t.Errorf("clean code changed: %s %q", c, r)
	}
}

func TestCleanHTMLSignature(t *testing.T) {
	if _, _, err := CleanHTMLSignature(HTMLSignature{Mode: "code", Code: "{fax}"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown field: %v", err)
	}
	if _, _, err := CleanHTMLSignature(HTMLSignature{Mode: "blocks", Links: []SigLink{{Text: "x", URL: "javascript:alert(1)"}}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad link: %v", err)
	}
	if _, _, err := CleanHTMLSignature(HTMLSignature{Mode: "blocks", Colour: "red"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad colour: %v", err)
	}
	if _, _, err := CleanHTMLSignature(HTMLSignature{Mode: "rich"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad mode: %v", err)
	}
	got, removed, err := CleanHTMLSignature(HTMLSignature{Mode: "code", Code: `<b>{name}</b><script>x</script>`, Colour: "#000000"})
	if err != nil || got.Code != "<b>{name}</b>" || got.Colour != "" || !slices.Equal(removed, []string{"<script>"}) {
		t.Errorf("code: %+v %q %v", got, removed, err)
	}
}

// TestHTMLSignatureOnSend: with an HTML signature a message is multipart/alternative, the HTML in
// multipart/related with the logo as an inline cid: part; the text part keeps the plain signature,
// and each message carries the signature once.
func TestHTMLSignatureOnSend(t *testing.T) {
	ctx := context.Background()
	sig := "Noor Bakker\nbakker-advies.nl"
	html := RenderHTMLSignature(blocks(), noor, "cid:"+LogoCID)
	logo := &Logo{Data: []byte("\x89PNG\r\n\x1a\n"), Type: "image/png"}
	f := workshop()
	var o email
	_ = json.Unmarshal([]byte(`{"id":"m1","threadId":"w","subject":"Room","from":[{"name":"Marloes","email":"marloes@example.nl"}],
		"to":[{"email":"noor@example.nl"}],"mailboxIds":{"in":true},"keywords":{},"textBody":[{"partId":"1"}],
		"bodyValues":{"1":{"value":"The room is booked."}},"messageId":["<m1@x>"],
		"attachments":[{"blobId":"b1","name":"plan.pdf","type":"application/pdf","size":10}]}`), &o)
	o.ReceivedAt = t0
	f.emails["m1"] = &o
	m := f.serve(t)
	d := func(text string) Draft {
		return Draft{To: addr("femke@example.nl"), Text: text, Signature: sig, SignatureHTML: html, Logo: logo}
	}
	if _, err := m.Send(ctx, d("Hi <Femke>\n\n-- \n"+sig)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Reply(ctx, "m1", d("Thanks")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Forward(ctx, "m1", d("FYI")); err != nil {
		t.Fatal(err)
	}
	if len(f.uploads) != 3 || f.uploads[0] != "image/png" {
		t.Errorf("logo uploads: %q", f.uploads)
	}
	for i, e := range f.sent {
		if e["textBody"] != nil || e["attachments"] != nil {
			t.Errorf("message %d: textBody or attachments next to bodyStructure", i)
		}
		v := e["bodyValues"].(map[string]any)
		text, h := v["t"].(map[string]any)["value"].(string), v["h"].(map[string]any)["value"].(string)
		if strings.Count(text, "-- \n"+sig) != 1 || strings.Count(h, "<div>-- </div>") != 1 || strings.Count(h, "Noor Bakker</b>") != 1 {
			t.Errorf("message %d: signature not once:\n%s\n%s", i, text, h)
		}
		if strings.Contains(h, "bakker-advies.nl\n") {
			t.Errorf("message %d: the plain signature is in the HTML part: %s", i, h)
		}
		body := e["bodyStructure"].(map[string]any)
		if i == 2 {
			if body["type"] != "multipart/mixed" || body["subParts"].([]any)[1].(map[string]any)["blobId"] != "b1" {
				t.Errorf("forward: %v", body)
			}
			body = body["subParts"].([]any)[0].(map[string]any)
			if !strings.Contains(h, "Forwarded message") || strings.Index(h, "Noor Bakker</b>") > strings.Index(h, "Forwarded message") {
				t.Errorf("forward: the signature does not close the person's text: %s", h)
			}
		}
		parts := body["subParts"].([]any)
		rel := parts[1].(map[string]any)
		logoPart := rel["subParts"].([]any)[1].(map[string]any)
		if body["type"] != "multipart/alternative" || parts[0].(map[string]any)["type"] != "text/plain" || rel["type"] != "multipart/related" ||
			logoPart["cid"] != LogoCID || logoPart["disposition"] != "inline" || logoPart["blobId"] == "" {
			t.Errorf("message %d: structure %v", i, body)
		}
	}
	if h := f.sent[0]["bodyValues"].(map[string]any)["h"].(map[string]any)["value"].(string); !strings.Contains(h, "Hi &lt;Femke&gt;") {
		t.Errorf("text not escaped in the HTML part: %s", h)
	}
}
