// Package discover finds what the CLI needs on this machine and on the network: the Fluyo
// instance behind a mail address, the cluster, AI tools and local model runners. Everything here
// only reads; each source takes its dependencies so tests run without network or the real home.
package discover

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// LookupSRV has the signature of (*net.Resolver).LookupSRV.
type LookupSRV func(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)

// Attempt is one source tried, with what it gave.
type Attempt struct {
	Source string
	Result string
}

// Instance is the outcome of discovery for one domain.
type Instance struct {
	Server   string // https origin, e.g. https://mail.example.com
	Source   string // the source that gave the answer
	Attempts []Attempt
}

var domainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// Domain returns the lower-cased domain of a mail address, or an error when it is no address.
func Domain(address string) (string, error) {
	at := strings.LastIndex(address, "@")
	d := strings.ToLower(address[at+1:])
	if at < 1 || !domainRe.MatchString(d) {
		return "", fmt.Errorf("%q is no mail address, e.g. bob@example.com", address)
	}
	return d, nil
}

// SRV looks up _jmap._tcp.<domain> (RFC 8620) and returns the https origin of the first target.
func SRV(ctx context.Context, lookup LookupSRV, domain string) (string, error) {
	_, recs, err := lookup(ctx, "jmap", "tcp", domain)
	var de *net.DNSError
	if errors.As(err, &de) && de.IsNotFound {
		return "", errors.New("no record")
	}
	if err != nil {
		return "", err
	}
	for _, r := range recs {
		host := strings.TrimSuffix(r.Target, ".")
		if host == "" { // "." means the service is explicitly not available
			continue
		}
		if r.Port == 443 {
			return "https://" + host, nil
		}
		return "https://" + net.JoinHostPort(host, strconv.Itoa(int(r.Port))), nil
	}
	return "", errors.New("no usable record")
}

// WellKnown probes <origin>/.well-known/jmap. A redirect (Stalwart answers 307 to the session
// URL it advertises), 200 or 401 is a hit; the server is the origin of the session URL.
func WellKnown(ctx context.Context, hc *http.Client, origin string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/.well-known/jmap", nil)
	if err != nil {
		return "", err
	}
	c := *hc
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode/100 == 3:
		loc, err := resp.Location()
		if err != nil || loc.Host == "" || (loc.Scheme != "https" && loc.Scheme != req.URL.Scheme) {
			return "", fmt.Errorf("HTTP %d without a usable Location", resp.StatusCode)
		}
		return (&url.URL{Scheme: loc.Scheme, Host: loc.Host}).String(), nil
	case resp.StatusCode == http.StatusOK, resp.StatusCode == http.StatusUnauthorized:
		return origin, nil
	}
	return "", fmt.Errorf("HTTP %d", resp.StatusCode)
}

// Find tries, in order, DNS SRV, https://<domain>/.well-known/jmap and
// https://mail.<domain>/.well-known/jmap; the first hit wins. The caller confirms the OIDC issuer.
func Find(ctx context.Context, lookup LookupSRV, hc *http.Client, domain string) (Instance, error) {
	var in Instance
	try := func(source string, f func() (string, error)) bool {
		s, err := f()
		if err != nil {
			in.Attempts = append(in.Attempts, Attempt{source, err.Error()})
			return false
		}
		in.Attempts = append(in.Attempts, Attempt{source, "found " + s})
		in.Server, in.Source = s, source
		return true
	}
	if try("DNS SRV _jmap._tcp."+domain, func() (string, error) { return SRV(ctx, lookup, domain) }) {
		return in, nil
	}
	for _, host := range []string{domain, "mail." + domain} {
		if try("https://"+host+"/.well-known/jmap", func() (string, error) { return WellKnown(ctx, hc, "https://"+host) }) {
			return in, nil
		}
	}
	tried := make([]string, len(in.Attempts))
	for i, a := range in.Attempts {
		tried[i] = a.Source
	}
	return in, fmt.Errorf("no Fluyo instance found for %s (tried %s); pass --server <url>", domain, strings.Join(tried, ", "))
}

// API probes the Fluyo API at base: /healthz answers 200 while the API and its audit log work.
func API(ctx context.Context, hc *http.Client, base string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
