package mail

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const tpl = "{name}\n{role} · Bakker Advies\n{phone}\nbakker-advies.nl"

func TestSignatureRender(t *testing.T) {
	for _, c := range []struct {
		name   string
		fields map[string]string
		want   string
	}{
		{"all filled", map[string]string{"name": "Noor Bakker", "role": "Consultant", "phone": "+31 30 123 45 67"},
			"Noor Bakker\nConsultant · Bakker Advies\n+31 30 123 45 67\nbakker-advies.nl"},
		{"an empty field drops its line, separator included", map[string]string{"name": "Noor Bakker", "phone": " "},
			"Noor Bakker\nbakker-advies.nl"},
		{"nothing filled leaves the fixed lines", nil, "bakker-advies.nl"},
		{"a value cannot add lines", map[string]string{"name": "Noor\nBakker", "role": "x", "phone": "1"},
			"Noor Bakker\nx · Bakker Advies\n1\nbakker-advies.nl"},
	} {
		if got := Signature(tpl, c.fields); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if Signature("{name}\n", map[string]string{}) != "" {
		t.Error("a template of empty fields renders text")
	}
}

func TestValidSignature(t *testing.T) {
	if err := ValidSignature(tpl + "\n{email}"); err != nil {
		t.Error(err)
	}
	if err := ValidSignature("{fax}"); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown field: %v", err)
	}
	if err := ValidSignature(strings.Repeat("x", MaxSignature+1)); !errors.Is(err, ErrInvalid) {
		t.Errorf("too long: %v", err)
	}
}

func TestSignOnce(t *testing.T) {
	sig := "Noor Bakker\nbakker-advies.nl"
	once := sign("Hi Femke,\n\nNoor\n\n", sig)
	if once != "Hi Femke,\n\nNoor\n\n-- \n"+sig {
		t.Errorf("signed %q", once)
	}
	if again := sign(once, sig); again != once {
		t.Errorf("signed twice: %q", again)
	}
	if crlf := sign("Hi Femke,\r\n\r\n-- \r\nNoor Bakker\r\nbakker-advies.nl\r\n", sig); crlf != "Hi Femke,\n\n-- \n"+sig+"\n" {
		t.Errorf("CRLF text signed again: %q", crlf)
	}
	if sign("", sig) != "-- \n"+sig || sign("Hi", "") != "Hi" {
		t.Error("empty text or no signature")
	}
}

// TestSignatureOnSend: send, send from a draft, reply and forward each carry the signature once,
// and a saved draft does not.
func TestSignatureOnSend(t *testing.T) {
	ctx := context.Background()
	sig := "Noor Bakker\nbakker-advies.nl"
	f := workshop()
	var o email
	_ = json.Unmarshal([]byte(`{"id":"m1","threadId":"w","subject":"Room","from":[{"name":"Marloes","email":"marloes@example.nl"}],
		"to":[{"email":"noor@example.nl"}],"mailboxIds":{"in":true},"keywords":{},"textBody":[{"partId":"1"}],
		"bodyValues":{"1":{"value":"The room is booked."}},"messageId":["<m1@x>"]}`), &o)
	o.ReceivedAt = t0
	f.emails["m1"] = &o
	m := f.serve(t)
	text := func(i int) string {
		return f.sent[i]["bodyValues"].(map[string]any)["t"].(map[string]any)["value"].(string)
	}
	if _, err := m.SaveDraft(ctx, Draft{To: addr("femke@example.nl"), Text: "Hi", Signature: sig}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text(len(f.sent)-1), "-- ") {
		t.Error("a saved draft carries the signature")
	}
	n := len(f.sent)
	if _, err := m.Send(ctx, Draft{To: addr("femke@example.nl"), Text: "Hi\n\n-- \n" + sig, DraftID: "dr", Signature: sig}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Reply(ctx, "m1", Draft{Text: "Thanks", Signature: sig}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Forward(ctx, "m1", Draft{To: addr("ines@example.nl"), Text: "FYI", Signature: sig}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"Hi\n\n-- \n" + sig, "Thanks\n\n-- \n" + sig, "FYI\n\n-- \n" + sig + "\n\n---------- Forwarded message"} {
		got := text(n + i)
		if !strings.HasPrefix(got, want) || strings.Count(got, "-- \n") != 1 {
			t.Errorf("message %d: %q", i, got)
		}
	}
}
