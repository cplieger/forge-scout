package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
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
	if !opens() {
		t.Fatal("it does not answer to its new name once that is saved")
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

// TestSignInSettingsThatCannotBeRead has their table gone. Nobody signs in then, and whoever
// runs the server is told: the health port answers, and a browser gets the outage page.
func TestSignInSettingsThatCannotBeRead(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	signedIn(t, local(data)).stop(t)
	db, err := sql.Open("sqlite", filepath.Join(data, "sqlite-live", "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	var table string
	if err := db.QueryRowContext(t.Context(), "select name from sqlite_schema where type = 'table' and name like 'settings%' limit 1").Scan(&table); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), "alter table "+table+" rename to away"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	d := start(t, local(data))
	if a := d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, "accounts.db") {
		t.Errorf("/healthz = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/login/password", signIn, page); a.status != http.StatusServiceUnavailable || a.code(t) != "accounts_unavailable" {
		t.Errorf("a sign-in = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodGet, "https://"+d.https+"/", "", nil); a.status != http.StatusServiceUnavailable {
		t.Errorf("a browser gets %d %s", a.status, a.body)
	}
}
