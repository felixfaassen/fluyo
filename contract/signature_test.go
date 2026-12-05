//go:build contract

package contract

import "testing"

// TestSignatureContract proves the signature API on the deployed instance: a person who is not an
// admin reads the signature and saves their own details, and the template for everyone answers 403.
// Arriving once is proven against Stalwart in internal/mail; the throwaway account is no admin.
func TestSignatureContract(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	name := "signaturect-" + randHex(4)
	pw := createAccount(t, hc, adminAuth(t), name)
	tok, _ := login(t, hc, name, pw, "")
	cli := map[string]string{"Fluyo-Client": "cli"}

	var s struct {
		Email, Role string
		Admin       bool
	}
	call(t, tok, cli, "GET", "/api/v1/settings/signature", nil, 200, &s)
	if s.Admin || s.Email != name+"@"+domain {
		t.Fatalf("get-signature: %+v", s)
	}
	call(t, tok, cli, "PUT", "/api/v1/settings/signature", map[string]string{"name": "Noor Bakker", "role": "Consultant", "phone": ""}, 200, &s)
	if s.Role != "Consultant" {
		t.Fatalf("put-signature-fields: %+v", s)
	}
	call(t, tok, cli, "PUT", "/api/v1/settings/signature/template", map[string]string{"template": "{name}"}, 403, nil)
	t.Log("OK a person saves their own details and cannot change the signature for everyone")
}
