package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/measure/v3"
)

// logBuf collects a daemon's JSON log lines.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// find returns the first line whose msg is msg.
func (l *logBuf) find(msg string) (map[string]any, bool) {
	for line := range strings.Lines(l.String()) {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil && m["msg"] == msg {
			return m, true
		}
	}
	return nil, false
}

// newProc is a proc over vars that logs to the returned buffer.
func newProc(vars map[string]string, args ...string) (*proc, *logBuf, *bytes.Buffer) {
	logs, stderr := &logBuf{}, &bytes.Buffer{}
	lookup := func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	failed := measure.NewErrorsLogged()
	h, level, form := slogx.NewHandler(slogx.Options{Output: logs, Errors: func(event string) { failed.Inc(event) }})
	return &proc{args: args, lookup: lookup, stdout: &bytes.Buffer{}, stderr: stderr, level: level, form: form, failed: failed, logger: slog.New(h)}, logs, stderr
}

// daemon is a forge-scout running in the test.
type daemon struct {
	logs              *logBuf
	level             *slog.LevelVar
	form              *slogx.FormatVar
	cancel            context.CancelFunc
	code              chan int
	client            *http.Client
	https, plain, ops string
}

// local are the variables of a daemon on free loopback ports over data.
func local(data string) map[string]string {
	return map[string]string{"DATA_DIR": data, "LISTEN_ADDR": "127.0.0.1:0", "PLAIN_LISTEN_ADDR": "127.0.0.1:0", "OPS_LISTEN_ADDR": "127.0.0.1:0"}
}

// start runs forge-scout over vars until the test ends, and trusts its
// certificate.
func start(t *testing.T, vars map[string]string) *daemon {
	t.Helper()
	p, logs, _ := newProc(vars)
	ctx, cancel := context.WithCancel(context.Background())
	d := &daemon{logs: logs, level: p.level, form: p.form, cancel: cancel, code: make(chan int, 1)}
	go func() { d.code <- run(ctx, p) }()
	t.Cleanup(func() { d.stop(t) })
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if line, ok := logs.find("httpserver.ports.opened"); ok {
			d.https, _ = line["https"].(string)
			d.plain, _ = line["plain"].(string)
			d.ops, _ = line["ops"].(string)
			d.client = trusting(t, vars["DATA_DIR"])
			return d
		}
		if len(d.code) > 0 {
			break
		}
	}
	t.Fatalf("forge-scout did not start:\n%s", logs)
	return nil
}

func trusting(t *testing.T, data string) *http.Client {
	t.Helper()
	pem, err := os.ReadFile(filepath.Join(data, "tls-public", "bundle.pem"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		t.Fatal("the trust bundle holds no certificate")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// stop ends the daemon and returns its exit code.
func (d *daemon) stop(t *testing.T) int {
	t.Helper()
	d.cancel()
	select {
	case c := <-d.code:
		d.code <- c
		return c
	case <-time.After(20 * time.Second):
		t.Fatal("forge-scout did not stop")
		return -1
	}
}

// answer is what a call answered.
type answer struct {
	header http.Header
	body   string
	status int
}

// code is the code of a refusal.
func (a *answer) code(t *testing.T) string {
	t.Helper()
	var e httpserver.ErrorResponse
	if err := json.Unmarshal([]byte(a.body), &e); err != nil {
		t.Fatalf("%d %q is no refusal", a.status, a.body)
	}
	return string(e.Code)
}

// call sends method url with body, as header changes it.
func (d *daemon) call(t *testing.T, method, url, body string, header http.Header) *answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	maps.Copy(req.Header, header)
	resp, err := d.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode/100 == 2 {
		answeredWell(method, url)
	}
	var refused struct{ Code, Message string }
	if resp.StatusCode >= 400 && json.Unmarshal(b, &refused) == nil && refused.Code != "" && refused.Message == "" {
		t.Errorf("%s %s is refused as %s without a sentence for a person", method, url, refused.Code)
	}
	return &answer{status: resp.StatusCode, body: string(b), header: resp.Header}
}
