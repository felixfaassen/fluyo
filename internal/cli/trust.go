package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/felixfaassen/fluyo/internal/config"
)

// caTransport adds, per request, the CA stored for the request's host:port (config.CAFile) to the
// system roots, so a local instance's own CA is trusted for that server only. On a certificate
// error against a loopback server it calls refresh once per host:port and retries.
type caTransport struct {
	base    *http.Transport
	caFile  func(hostport string) (string, error)
	refresh func(hostport string) bool // fetches the CA again; true when it changed

	mu     sync.Mutex
	byHost map[string]caEntry
	tried  map[string]bool
}

type caEntry struct {
	pem []byte
	tr  *http.Transport
}

func newCATransport(base *http.Transport) *caTransport {
	return &caTransport{base: base, caFile: config.CAFile, byHost: map[string]caEntry{}, tried: map[string]bool{}}
}

// transport returns the transport for hostport: base without a stored CA, else one whose roots
// include it, rebuilt when the file changes.
func (c *caTransport) transport(hostport string) (*http.Transport, error) {
	f, err := c.caFile(hostport)
	if err != nil {
		return nil, err
	}
	pem, err := os.ReadFile(f) //nolint:gosec // G304: a file in the user's own config directory
	if errors.Is(err, fs.ErrNotExist) {
		return c.base, nil
	}
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.byHost[hostport]; ok && bytes.Equal(e.pem, pem) {
		return e.tr, nil
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%s holds no certificate; delete it and run fluyo login again", f)
	}
	tr := c.base.Clone()
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	c.byHost[hostport] = caEntry{pem: pem, tr: tr}
	return tr, nil
}

func (c *caTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return c.base.RoundTrip(req)
	}
	hp := hostPort(req.URL)
	tr, err := c.transport(hp)
	if err != nil {
		return nil, err
	}
	// The retry needs a fresh body; take it before the first attempt consumes the original.
	var retry *http.Request
	if c.refresh != nil && loopback(req.URL.Hostname()) && (req.Body == nil || req.GetBody != nil) {
		retry = req.Clone(req.Context())
		if req.GetBody != nil {
			if retry.Body, err = req.GetBody(); err != nil {
				return nil, err
			}
		}
	}
	resp, err := tr.RoundTrip(req)
	var ve *tls.CertificateVerificationError
	if retry == nil || !errors.As(err, &ve) {
		return resp, err
	}
	c.mu.Lock()
	tried := c.tried[hp]
	c.tried[hp] = true
	c.mu.Unlock()
	if tried || !c.refresh(hp) {
		return resp, err
	}
	if tr, err = c.transport(hp); err != nil {
		return nil, err
	}
	return tr.RoundTrip(retry)
}

func hostPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), "443")
}

// loopback reports whether host is this machine: the local instance's name or address.
func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// fetchCA reads the local instance's CA from ConfigMap fluyo/fluyo-ca and stores it for hostport;
// true when the stored CA changed.
func (a *app) fetchCA(hostport string) bool {
	cfg, err := config.Load()
	if err != nil {
		return false
	}
	kctx := cfg.KubeContext
	if kctx == "" {
		kctx = envOr("FLUYO_CONTEXT", "rancher-desktop")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pem, err := a.kubectl(ctx, "--context", kctx, "-n", "fluyo", "get", "configmap", "fluyo-ca", "-o", `jsonpath={.data.ca\.crt}`)
	if err != nil || !x509.NewCertPool().AppendCertsFromPEM(pem) {
		return false
	}
	f, err := config.CAFile(hostport)
	if err != nil {
		return false
	}
	if old, err := os.ReadFile(f); err == nil && bytes.Equal(old, pem) { //nolint:gosec // G304: as above
		return false
	}
	// G703: f is config.CAFile of a host:port from a URL the user chose, under their config dir.
	if os.MkdirAll(filepath.Dir(f), 0o700) != nil || os.WriteFile(f, pem, 0o600) != nil { //nolint:gosec // G703: see above
		return false
	}
	_, _ = fmt.Fprintf(a.errOut, "fluyo: trusting the local instance's CA (ConfigMap fluyo/fluyo-ca on context %s) for %s\n", kctx, hostport)
	return true
}
