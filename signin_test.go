package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAnOwnerNamesForgeScout sets it up by its number, gives it a name, opens it by that, and
// makes the name its address. Then the command on the server takes it away.
func TestAnOwnerNamesForgeScout(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	_, port, err := net.SplitHostPort(p.https)
	if err != nil {
		t.Fatal(err)
	}
	tr, _ := p.client.Transport.(*http.Transport)
	tr = tr.Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
	}
	t.Cleanup(tr.CloseIdleConnections)
	named := *p.daemon
	named.client, named.https = &http.Client{Transport: tr}, "scout.example.org:"+port
	there := &person{daemon: &named, header: p.header.Clone()}
	there.header.Set("Origin", "https://"+named.https)
	opens := func() bool {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+named.https+"/api/auth/state", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := named.client.Do(req)
		if err != nil {
			return false // the certificate has another name
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}
	if opens() {
		t.Fatal("it answers to a name that nobody has given it")
	}

	put := func(who *person, section string, value m) *answer {
		t.Helper()
		var at struct{ Tag string }
		who.do(t, http.MethodGet, "/signin/"+section, nil, &at)
		who.do(t, http.MethodPost, "/signin/"+section+"/check", m{"value": value}, nil)
		return who.do(t, http.MethodPut, "/signin/"+section, m{"value": value}, nil, "If-Match", `"`+at.Tag+`"`)
	}
	name := "https://" + named.https
	if a := put(p, "address", m{"address": name, "aliases": []string{}}); a.status/100 != 4 || !strings.Contains(a.body, "address_opened_elsewhere") {
		t.Errorf("the address from a page that was opened by a number = %d %s", a.status, a.body)
	}
	if a := put(p, "address", m{"address": "", "aliases": []string{name}}); a.status != http.StatusOK {
		t.Fatalf("one more name = %d %s", a.status, a.body)
	}
	for deadline := time.Now().Add(20 * time.Second); !opens(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it does not answer to its new name")
		}
	}
	if a := put(there, "address", m{"address": name, "aliases": []string{}}); a.status != http.StatusOK {
		t.Fatalf("the address from its own page = %d %s", a.status, a.body)
	}
	if a := put(there, "stay", m{"trusted_days": 3, "other_minutes": 20}); a.status != http.StatusOK {
		t.Errorf("the times = %d %s", a.status, a.body)
	}
	for _, path := range []string{"/signin/sections", "/signin/changes"} {
		if a := p.do(t, http.MethodGet, path, nil, nil); a.status != http.StatusOK {
			t.Errorf("%s = %d %s", path, a.status, a.body)
		}
	}
	file := p.do(t, http.MethodGet, "/signin/export", nil, nil)
	if a := p.do(t, http.MethodPost, "/signin/import", json.RawMessage(file.body), nil); a.status != http.StatusOK {
		t.Errorf("the file taken back = %d %s", a.status, a.body)
	}

	if code, _, said := admin(t, vars, "set-address", "none"); code != 0 {
		t.Fatalf("set-address = %d %s", code, said)
	}
	var now struct{ Value struct{ Address string } }
	if a := p.do(t, http.MethodGet, "/signin/address", nil, &now); a.status != http.StatusOK || now.Value.Address != "" || !opens() {
		t.Errorf("after set-address the address = %d %s, want none, and the name still answered to", a.status, a.body)
	}
}
