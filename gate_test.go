package main

import (
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cplieger/forge-scout/docs"
)

// answered are the calls that the tests have made of a running forge-scout and that did
// what they are for, as "GET /api/pulls".
var answered = struct {
	calls map[string]bool
	mu    sync.Mutex
}{calls: map[string]bool{}}

func answeredWell(method, url string) {
	_, path, _ := strings.Cut(url, "://")
	_, path, _ = strings.Cut(path, "/")
	path, _, _ = strings.Cut(path, "?")
	answered.mu.Lock()
	defer answered.mu.Unlock()
	answered.calls[method+" /"+path] = true
}

// TestMain fails a whole run in which a call of the API was never made with success: what a
// person can do has to work through the calls alone.
func TestMain(m *testing.M) {
	trust, err := trusted()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.Remove(trust)
	if code == 0 && flag.Lookup("test.run").Value.String() == "" && flag.Lookup("test.list").Value.String() == "" {
		missing, err := neverCalled()
		if err != nil || len(missing) > 0 {
			fmt.Fprintf(os.Stderr, "no test has these calls do what they are for: %v\n\t%s\n", err, strings.Join(missing, "\n\t"))
			code = 1
		}
	}
	os.Exit(code)
}

// trusted has every client of this process trust the certificate of httptest, as that of any
// site. It answers the file that says so.
func trusted() (file string, _ error) {
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	f, err := os.CreateTemp("", "roots-*.pem")
	if err != nil {
		return "", err
	}
	return f.Name(), errors.Join(pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), f.Close(), os.Setenv("SSL_CERT_FILE", f.Name()))
}

// reachedByNobody are the calls that no test can make, with the reason.
var reachedByNobody = map[string]string{
	"POST /api/backups/withdraw": "forge-scout ends in the moment in which a wish for a backup is made, so nothing waits that could be taken back. The library's own tests have it",
}

func neverCalled() (missing []string, _ error) {
	var doc struct {
		Paths map[string]map[string]json.RawMessage
	}
	if err := json.Unmarshal(docs.OpenAPI, &doc); err != nil {
		return nil, err
	}
	for path, methods := range doc.Paths {
		for method := range methods {
			method = strings.ToUpper(method)
			if slices.Contains([]string{"PARAMETERS", "SUMMARY", "DESCRIPTION", "SERVERS"}, method) {
				continue
			}
			if reachedByNobody[method+" "+path] == "" && !wasCalled(method, path) {
				missing = append(missing, method+" "+path)
			}
		}
	}
	slices.Sort(missing)
	return missing, nil
}

// wasCalled reports a call that fits pattern, in which a name in braces stands for anything.
func wasCalled(method, pattern string) bool {
	want := strings.Split(method+" "+pattern, "/")
	for call := range answered.calls {
		if slices.EqualFunc(want, strings.Split(call, "/"), func(want, got string) bool { return want == got || strings.HasPrefix(want, "{") }) {
			return true
		}
	}
	return false
}
