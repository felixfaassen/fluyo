//go:build contract

package mail_test

import (
	"context"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestSignatureContract: a message sent from a saved draft, and a reply whose text already ends with
// the signature, each arrive at the other throwaway account with the signature once.
func TestSignatureContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	a, b := newUser(t, hc, admin, "signaturect-"+tag+"-a"), newUser(t, hc, admin, "signaturect-"+tag+"-b")
	sig := mail.Signature("{name}\n{role} · Bakker Advies\n{phone}\n{email}", map[string]string{"name": "Noor Bakker", "role": "Consultant", "email": a.addr})
	if sig != "Noor Bakker\nConsultant · Bakker Advies\n"+a.addr {
		t.Fatalf("rendered %q", sig)
	}

	// The first List creates the folders and the Sieve script, so mail from a stranger waits in New senders.
	for _, u := range []user{a, b} {
		if _, err := u.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
			t.Fatal(err)
		}
	}

	subject := "agenda " + tag
	d := mail.Draft{To: []jmap.Address{{Email: b.addr}}, Subject: subject, Text: "Hi Ruben,\n\nThe agenda follows.", Signature: sig}
	id, err := a.m.SaveDraft(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := a.m.ReadDraft(ctx, id); err != nil || strings.Contains(saved.Text, "-- ") {
		t.Fatalf("the saved draft holds the signature: %q %v", saved.Text, err)
	}
	d.DraftID = id
	if _, err := a.m.Send(ctx, d); err != nil {
		t.Fatal(err)
	}
	got := waitIn(t, b, mail.NewSenders, subject)
	msg, err := b.m.Read(ctx, got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(msg.Text, "-- \n") != 1 || !strings.HasSuffix(strings.TrimRight(msg.Text, "\r\n "), sig) {
		t.Fatalf("arrived as %q", msg.Text)
	}
	t.Log("OK the message sent from a draft arrives with the signature once")

	bsig := "Ruben de Wit"
	if _, err := b.m.Reply(ctx, got, mail.Draft{Text: "Thanks.\n\n-- \n" + bsig, Signature: bsig}); err != nil {
		t.Fatal(err)
	}
	back := waitIn(t, a, mail.NewSenders, "Re: "+subject)
	reply, err := a.m.Read(ctx, back)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(reply.Text, "-- \n") != 1 || strings.Count(reply.Text, bsig) != 1 {
		t.Fatalf("reply arrived as %q", reply.Text)
	}
	t.Log("OK a reply that already ends with the signature does not get it twice")
}
