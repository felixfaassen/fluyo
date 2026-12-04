//go:build contract

// Package contract exercises exactly what Fluyo uses of Stalwart, against a running instance
// that `fluyo upgrade` installed (its smoke test creates the account used here). Run:
//
//	go test -tags contract ./contract/...
//
// Environment, with the defaults of the local instance (docs/deploy.md):
//
//	FLUYO_URL         public URL                  https://localhost:31443
//	FLUYO_CONNECT     address that URL's host:port is reached on   127.0.0.1:31443
//	FLUYO_SUBMISSIONS SMTP submission over TLS    127.0.0.1:31465
//	FLUYO_IMAPS       IMAP over TLS               127.0.0.1:31993
//	FLUYO_DOMAIN      mail domain                 fluyo.test
//	FLUYO_CONTEXT     kubectl context holding Secret fluyo/stalwart-smoke and ConfigMap fluyo/fluyo-ca   rancher-desktop
package contract

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var (
	base        = env("FLUYO_URL", "https://localhost:31443")
	connect     = env("FLUYO_CONNECT", "127.0.0.1:31443")
	submissions = env("FLUYO_SUBMISSIONS", "127.0.0.1:31465")
	imaps       = env("FLUYO_IMAPS", "127.0.0.1:31993")
	domain      = env("FLUYO_DOMAIN", "fluyo.test")
	kubeContext = env("FLUYO_CONTEXT", "rancher-desktop")
)

func TestStalwartContract(t *testing.T) {
	ctx := context.Background()
	user, password := smokeAccount(t)
	tc := instanceTLS(t)
	hc := httpClient(t, tc)
	step := func(name string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("OK %s", name)
	}

	p, err := oidc.Discover(ctx, hc, base)
	step("OIDC discovery", err)
	if strings.TrimRight(p.Issuer, "/") != base || p.RegistrationEndpoint == "" || p.RevocationEndpoint == "" {
		t.Fatalf("OIDC discovery: issuer %q, registration %q, revocation %q", p.Issuer, p.RegistrationEndpoint, p.RevocationEndpoint)
	}

	oc := &oidc.Client{HTTP: hc, Provider: p, Sleep: oidc.SleepCtx, Now: time.Now}
	oc.ClientID, err = oc.Register(ctx)
	step("dynamic client registration", err)

	d, err := oc.StartDevice(ctx)
	step("device authorization", err)
	step("device approval as "+user, approveDevice(hc, user, password, d.UserCode))
	pollCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tok, err := oc.PollDevice(pollCtx, d)
	step("device token", err)

	subject := fmt.Sprintf("fluyo-contract-%d", time.Now().UnixNano())
	addr := user + "@" + domain
	step("SMTP submission on "+submissions, sendMail(tc, user, password, addr, subject))
	step("IMAP on "+imaps+" finds the message", retry(func() error { return imapFind(tc, user, password, subject) }))

	jc := &jmap.Client{HTTP: hc, Server: base, Token: tok.AccessToken}
	step("JMAP session", jc.Session(ctx))
	step("JMAP Mailbox/query, Email/query, Email/get find the message", retry(func() error {
		emails, err := jc.Inbox(ctx, 50)
		if err != nil {
			return err
		}
		for _, e := range emails {
			if e.Subject == subject {
				return nil
			}
		}
		return errors.New("message not in the newest 50 of the inbox")
	}))

	tok, err = oc.Refresh(ctx, tok)
	step("token refresh", err)
	step("JMAP with the refreshed token", (&jmap.Client{HTTP: hc, Server: base, Token: tok.AccessToken}).Session(ctx))

	step("token revocation", oc.Revoke(ctx, tok))
	err = (&jmap.Client{HTTP: hc, Server: base, Token: tok.AccessToken}).Session(ctx)
	if !errors.Is(err, jmap.ErrUnauthorized) {
		t.Fatalf("access token after revocation: got %v, want %v", err, jmap.ErrUnauthorized)
	}
	t.Log("OK revocation ends the access token")
}

// smokeAccount reads the account that deploy/smoke-test.sh creates.
func smokeAccount(t *testing.T) (string, string) {
	get := func(key string) string {
		out, err := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "get", "secret", "stalwart-smoke",
			"-o", "jsonpath={.data."+key+"}").Output()
		if err != nil {
			t.Fatalf("reading Secret stalwart-smoke (run fluyo upgrade first): %v", err)
		}
		b, err := base64.StdEncoding.DecodeString(string(out))
		if err != nil || len(b) == 0 {
			t.Fatalf("Secret stalwart-smoke has no %s", key)
		}
		return string(b)
	}
	return get("username"), get("password")
}

// instanceTLS trusts only the instance's own CA (ConfigMap fluyo-ca), so every check also proves
// that its certificate verifies for the public host and for 127.0.0.1.
func instanceTLS(t *testing.T) *tls.Config {
	out, err := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "get", "configmap", "fluyo-ca",
		"-o", `jsonpath={.data.ca\.crt}`).Output()
	if err != nil {
		t.Fatalf("reading ConfigMap fluyo-ca (run fluyo upgrade first): %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(out) {
		t.Fatal("ConfigMap fluyo-ca holds no certificate")
	}
	return &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
}

// httpClient sends the public URL's host:port to the connect address and keeps the URL intact.
func httpClient(t *testing.T, tc *tls.Config) *http.Client {
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tc
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == u.Host {
			addr = connect
		}
		return dial(ctx, network, addr)
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}
}

// approveDevice sends what Stalwart's /device page sends when the user approves the code.
func approveDevice(hc *http.Client, user, password, code string) error {
	body, _ := json.Marshal(map[string]any{
		"type": "authDevice", "accountName": user, "accountSecret": password, "code": code, "consent": true,
	})
	resp, err := hc.Post(base+"/api/auth", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Type string `json:"type"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d, type %q", resp.StatusCode, out.Type)
	}
	return nil
}

func sendMail(tc *tls.Config, user, password, addr, subject string) error {
	host, _, _ := net.SplitHostPort(submissions)
	conn, err := tls.Dial("tcp", submissions, tc)
	if err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if err := c.Auth(smtp.PlainAuth("", user, password, host)); err != nil {
		return err
	}
	if err := c.Mail(addr); err != nil {
		return err
	}
	if err := c.Rcpt(addr); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\n\r\nContract test.\r\n", addr, addr, subject); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// imapFind logs in, selects INBOX and searches for the subject; just enough IMAP for the contract.
func imapFind(tc *tls.Config, user, password, subject string) error {
	out, err := imapRun(tc, user, password, "SELECT INBOX", fmt.Sprintf("SEARCH SUBJECT %q", subject))
	if err != nil {
		return err
	}
	if len(imapHits(out[1])) == 0 {
		return errors.New("message not in INBOX")
	}
	return nil
}

// imapRun logs in and runs the commands in order, returning each one's untagged lines.
func imapRun(tc *tls.Config, user, password string, cmds ...string) ([][]string, error) {
	conn, err := tls.Dial("tcp", imaps, tc)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	r := bufio.NewReader(conn)
	if _, err := r.ReadString('\n'); err != nil {
		return nil, err
	}
	n := 0
	cmd := func(line string) ([]string, error) {
		n++
		tag := fmt.Sprintf("a%d", n)
		if _, err := fmt.Fprintf(conn, "%s %s\r\n", tag, line); err != nil {
			return nil, err
		}
		var untagged []string
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return nil, err
			}
			l = strings.TrimRight(l, "\r\n")
			if strings.HasPrefix(l, tag+" ") {
				if !strings.HasPrefix(l, tag+" OK") {
					return nil, fmt.Errorf("IMAP %s: %s", line, strings.TrimPrefix(l, tag+" "))
				}
				return untagged, nil
			}
			untagged = append(untagged, l)
		}
	}
	if _, err := cmd(fmt.Sprintf("LOGIN %q %q", user, password)); err != nil {
		return nil, err
	}
	var out [][]string
	for _, c := range cmds {
		lines, err := cmd(c)
		if err != nil {
			return nil, err
		}
		out = append(out, lines)
	}
	_, _ = cmd("LOGOUT")
	return out, nil
}

// imapHits is the message numbers of a SEARCH answer.
func imapHits(lines []string) []string {
	for _, l := range lines {
		if f := strings.Fields(l); len(f) > 2 && f[0] == "*" && f[1] == "SEARCH" {
			return f[2:]
		}
	}
	return nil
}

// retry gives asynchronous delivery up to 30 seconds.
func retry(f func() error) error {
	var err error
	for range 15 {
		if err = f(); err == nil {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return err
}
