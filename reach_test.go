package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"maps"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestTheWayInIsASetting has an owner enter a name for monitoring and the certificate of
// another program: both hold at once, and a file that is not there is named.
func TestTheWayInIsASetting(t *testing.T) {
	t.Parallel()
	const name = "scout.example.org"
	vars := local(t.TempDir())
	p := start(t, vars).setUp(t, "")
	save := func(change m) *answer {
		t.Helper()
		var at struct {
			Value m
			Tag   string
		}
		p.do(t, http.MethodGet, "/signin/reach", nil, &at)
		maps.Copy(at.Value, change)
		if a := p.do(t, http.MethodPost, "/signin/reach/check", m{"value": at.Value}, nil); a.status != http.StatusOK {
			t.Errorf("the check of %v = %d %s", change, a.status, a.body)
		}
		return p.do(t, http.MethodPut, "/signin/reach", m{"value": at.Value}, nil, "If-Match", `"`+at.Tag+`"`)
	}
	scraped := func() int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+p.ops+"/metrics", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "forge-scout"
		a, err := p.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		a.Body.Close()
		return a.StatusCode
	}
	if got := scraped(); got != http.StatusForbidden {
		t.Errorf("the metrics by a name nobody has entered = %d", got)
	}
	if a := save(m{"monitoring_names": []string{"forge-scout"}}); a.status != http.StatusOK {
		t.Fatalf("the name = %d %s", a.status, a.body)
	}
	if got := scraped(); got != http.StatusOK {
		t.Errorf("the metrics by the name = %d", got)
	}

	certificate, key := outside(t, name)
	if a := save(m{"certificate_path": certificate, "key_path": key + ".gone"}); a.status/100 != 4 || !strings.Contains(a.body, "certificate_") {
		t.Errorf("a key that is not there = %d %s", a.status, a.body)
	}
	if a := save(m{"certificate_path": certificate, "key_path": key}); a.status != http.StatusOK {
		t.Fatalf("the certificate = %d %s", a.status, a.body)
	}
	served := func(server string) string {
		c, err := (&tls.Dialer{Config: &tls.Config{ServerName: server, InsecureSkipVerify: true}}).DialContext(t.Context(), "tcp", p.https) //nolint:gosec // which one is served is the question
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		s, _ := c.(*tls.Conn)
		return s.ConnectionState().PeerCertificates[0].Subject.CommonName
	}
	if got := served(name); got != "from outside" {
		t.Errorf("%s has the certificate %q", name, got)
	}
	if got := served(""); got == "from outside" {
		t.Error("the bare address has the certificate from outside")
	}
}

// outside writes a certificate for name and its key, as certbot does.
func outside(t *testing.T, name string) (certificate, key string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "from outside"}, DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	made, err := x509.CreateCertificate(rand.Reader, c, c, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certificate, key = filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
	for path, b := range map[string]*pem.Block{certificate: {Type: "CERTIFICATE", Bytes: made}, key: {Type: "PRIVATE KEY", Bytes: sealed}} {
		if err := os.WriteFile(path, pem.EncodeToMemory(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return certificate, key
}

// TestAProxyIsNoVisitor has everybody come through one proxy, which an owner trusts. A stranger
// who types wrong passwords is held up alone, and the plain port takes a sign-in that the proxy
// was sent over HTTPS.
func TestAProxyIsNoVisitor(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	through := func(from string) http.Header {
		h := page.Clone()
		h.Set("X-Forwarded-Proto", "https")
		h.Set("X-Forwarded-For", from)
		return h
	}
	var at struct {
		Value m
		Tag   string
	}
	p.do(t, http.MethodGet, "/signin/reach", nil, &at)
	at.Value["trusted_proxies"] = []string{"127.0.0.1"}
	if a := p.do(t, http.MethodPut, "/signin/reach", m{"value": at.Value}, nil, "If-Match", `"`+at.Tag+`"`, "X-Forwarded-Proto", "https", "X-Forwarded-For", "192.168.1.5"); a.status != http.StatusOK {
		t.Fatalf("the proxy = %d %s", a.status, a.body)
	}
	signs := func(base, from, body string) *answer {
		t.Helper()
		return p.call(t, http.MethodPost, base+"/api/auth/login/password", body, through(from))
	}
	const wrong = `{"username":"kim@example.org","password":"not the right passphrase"}`
	// It calls the HTTPS port as docs/hardening.md says.
	tr, _ := p.client.Transport.(*http.Transport)
	check := tr.TLSClientConfig.Clone()
	check.ServerName = "forge-scout.internal"
	if c, err := (&tls.Dialer{Config: check}).DialContext(t.Context(), "tcp", p.https); err != nil {
		t.Errorf("the certificate for a proxy = %v", err)
	} else {
		c.Close()
	}
	held := false
	for range 50 {
		if held = signs("https://"+p.https, "198.51.100.7", wrong).status == http.StatusTooManyRequests; held {
			break
		}
	}
	if !held {
		t.Error("nobody stops a stranger who types wrong passwords")
	}
	for _, base := range []string{"https://" + p.https, "http://" + p.daemon.plain} {
		if a := signs(base, "192.168.1.5", signIn); a.status != http.StatusOK || a.header["Set-Cookie"] == nil {
			t.Errorf("the owner behind the same proxy, by %s = %d %s", base, a.status, a.body)
		}
	}
	h := through("192.168.1.5")
	h.Set("X-Forwarded-Proto", "http")
	if a := p.call(t, http.MethodPost, "http://"+p.daemon.plain+"/api/auth/login/password", signIn, h); a.status == http.StatusOK {
		t.Errorf("a sign-in that came to the proxy in the clear = %d", a.status)
	}
	if log := p.logs.String(); !strings.Contains(log, `"client_ip":"198.51.100.7"`) {
		t.Error("the log does not say where the stranger comes from")
	}
}

// TestWhatTheLogShowsOfAnAddress asks for a pull request by its id, and for a sign-in under
// way by its secret handle.
func TestWhatTheLogShowsOfAnAddress(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	p.do(t, http.MethodGet, "/pulls/1.123.45", nil, nil)
	p.do(t, http.MethodPost, "/forges/devices/secret0handle/cancel", m{}, nil)
	p.do(t, http.MethodGet, "/forges/devices/secret0handle/cancel", nil, nil) // which no call answers
	log := p.logs.String()
	for path, want := range map[string]bool{"/api/pulls/1.123.45": true, "/api/forges/devices/{handle}/cancel": true, "secret0handle": false} {
		if strings.Contains(log, path) != want {
			t.Errorf("the log has %s: %v, want %v", path, !want, want)
		}
	}
}

// TestTheWayInFromTheServer has the two commands for somebody whom no page opens: one names
// forge-scout and the proxy in front of it, and the other forgets the proxy again.
func TestTheWayInFromTheServer(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	trusts := func() []string {
		t.Helper()
		var at struct {
			Value struct {
				Proxies []string `json:"trusted_proxies"`
			}
		}
		if a := p.do(t, http.MethodGet, "/signin/reach", nil, &at); a.status != http.StatusOK {
			t.Fatalf("the proxies = %d %s", a.status, a.body)
		}
		return at.Value.Proxies
	}
	if code, _, said := admin(t, vars, "set-address", "https://scout.example.org", "--proxy", "192.0.2.5"); code != 0 || !slices.Equal(trusts(), []string{"192.0.2.5"}) {
		t.Errorf("set-address = %d %s, and it trusts %v", code, said, trusts())
	}
	if code, _, said := admin(t, vars, "reset-reach"); code != 0 || len(trusts()) != 0 {
		t.Errorf("reset-reach = %d %s, and it trusts %v", code, said, trusts())
	}
}

// TestBehindAProxyTheSetupAsksForTheCode has a new forge-scout that no proxy is entered in yet:
// at home nobody needs the code, and whoever a proxy hands on does.
func TestBehindAProxyTheSetupAsksForTheCode(t *testing.T) {
	t.Parallel()
	d := start(t, local(t.TempDir()))
	for name, needs := range map[string]bool{"Accept": false, "X-Forwarded-For": true, "X-Forwarded-Proto": true, "Via": true} {
		h := page.Clone()
		h.Set(name, "192.168.1.5")
		a := d.call(t, http.MethodGet, "https://"+d.https+"/api/auth/state", "", h)
		if got := strings.Contains(a.body, `"setup_token_required":true`); got != needs {
			t.Errorf("with %s the setup asks for its code: %v, want %v", name, got, needs)
		}
	}
}
