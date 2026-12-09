package server

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/x509roots/fallback/bundle"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// errInside refuses a picture whose address is inside the network: Fluyo fetches from within the
// cluster, so a signature must not reach Stalwart, the API or anything else there.
var errInside = errors.New("its address is inside the network")

// cgnat is the shared address space (RFC 6598) some clusters and carriers use inside.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// publicOnly is the dialer's check on the address it connects to, after DNS and after every redirect.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errInside
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return errInside
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip) {
		return errInside
	}
	return nil
}

// publicRoots are the web's root certificates (Mozilla's list), built into Fluyo: the image is
// FROM scratch, and SSL_CERT_FILE points Go's own roots at the cluster's CA alone.
func publicRoots() *x509.CertPool {
	p := x509.NewCertPool()
	for r := range bundle.Roots() {
		c, err := x509.ParseCertificate(r.Certificate)
		if err != nil {
			continue
		}
		if r.Constraint == nil {
			p.AddCert(c)
		} else {
			p.AddCertWithConstraint(c, r.Constraint)
		}
	}
	return p
}

// pictureClient fetches the pictures of a signature's code: https only, public addresses only, no
// proxy, a short timeout, the web's roots. Tests swap it for one that trusts their TLS server.
var pictureClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
		TLSClientConfig:     &tls.Config{RootCAs: publicRoots()},
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("it redirects away from https")
		}
		if len(via) >= 3 {
			return errors.New("it redirects too often")
		}
		return nil
	},
}

// fetchPicture loads one picture of a signature; problem says why it is not kept.
func fetchPicture(ctx context.Context, raw string) (data []byte, typ, problem string) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, "", "only pictures on https or in the code (data:) are kept"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", "it did not load"
	}
	resp, err := pictureClient.Do(req)
	if err != nil {
		if errors.Is(err, errInside) {
			return nil, "", errInside.Error()
		}
		return nil, "", "it did not load"
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Sprintf("it did not load (HTTP %d)", resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, mail.MaxLogo+1))
	if err != nil {
		return nil, "", "it did not load"
	}
	return checkPicture(data, resp.ContentLength)
}

// checkPicture keeps a PNG, JPEG or GIF of at most 1 MB; length is its full size when known.
func checkPicture(data []byte, length int64) ([]byte, string, string) {
	if len(data) > mail.MaxLogo {
		if length > mail.MaxLogo {
			return nil, "", fmt.Sprintf("it is %s, and a picture can be 1 MB at most", size(int(length)))
		}
		return nil, "", "it is larger than 1 MB, and a picture can be 1 MB at most"
	}
	typ, _, _ := strings.Cut(http.DetectContentType(data), ";")
	if !slices.Contains(mail.LogoTypes, typ) {
		return nil, "", "it is not a PNG, JPG or GIF picture"
	}
	return data, typ, ""
}

// storePictures keeps a copy of each picture in t's code with an https or data: src, and gives back
// the pictures t points at: kept ones and new ones, the others dropped. removed gains a note per
// picture that is not kept.
func storePictures(ctx context.Context, t mail.HTMLSignature, had map[string]audit.Picture, removed []string) (mail.HTMLSignature, map[string]audit.Picture, []string) {
	if t.Mode != "code" {
		return t, nil, removed
	}
	all := map[string]audit.Picture{}
	for id, p := range had {
		all[id] = p
	}
	code, notes := mail.StorePictures(t.Code, func(src string) (string, string) {
		var data []byte
		var typ, problem string
		if b, _, ok := mail.DataPicture(src); ok {
			data, typ, problem = checkPicture(b, int64(len(b)))
		} else {
			data, typ, problem = fetchPicture(ctx, src)
		}
		if problem != "" {
			return "", problem
		}
		sum := sha256.Sum256(data)
		id := hex.EncodeToString(sum[:12])
		all[id] = audit.Picture{Data: data, Type: typ}
		return id, ""
	})
	t.Code = code
	kept := map[string]audit.Picture{}
	for _, id := range mail.PictureIDs(code) {
		if p, ok := all[id]; ok {
			kept[id] = p
		}
	}
	return t, kept, append(removed, notes...)
}

// size says n bytes in KB or MB, as the editor shows it.
func size(n int) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", (n+1023)>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}
