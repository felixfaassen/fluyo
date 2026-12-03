package deploy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// leaf writes a self-signed certificate for names and 127.0.0.1, valid for days, and returns its path.
func leaf(t *testing.T, days int, names ...string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(0, 0, days),
		DNSNames: names, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "tls.crt")
	if err := os.WriteFile(f, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestNeedsCert pins install.sh's renewal decision (needs_cert in common.sh).
func TestNeedsCert(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl not on PATH")
	}
	for name, c := range map[string]struct {
		file  string
		renew bool
	}{
		"missing":          {filepath.Join(t.TempDir(), "none.crt"), true},
		"fresh":            {leaf(t, 825, "localhost", "mail.fluyo.test"), false},
		"31 days left":     {leaf(t, 31, "localhost", "mail.fluyo.test"), false},
		"under 30 days":    {leaf(t, 10, "localhost", "mail.fluyo.test"), true},
		"misses mail host": {leaf(t, 825, "localhost"), true},
		"misses public":    {leaf(t, 825, "mail.fluyo.test"), true},
	} {
		cmd := exec.Command("sh", "-c", `. ./common.sh; parse_args; needs_cert "$1"`, "sh", c.file)
		cmd.Env = append(os.Environ(), "FLUYO_DOMAIN=", "FLUYO_HOSTNAME=", "FLUYO_PUBLIC_HOST=") // the defaults
		err := cmd.Run()
		if ee := (*exec.ExitError)(nil); err != nil && !errors.As(err, &ee) {
			t.Fatal(err)
		}
		if renew := err == nil; renew != c.renew {
			t.Errorf("%s: needs_cert = %v, want %v", name, renew, c.renew)
		}
	}
}
