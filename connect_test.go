package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

const token = "ghp_a-token-nobody-may-see"

// hub is a GitHub of somebody's own at home, with the person me and their
// repository app.
func hub(t *testing.T, login string, id int64) (*githubtest.Fake, string) {
	t.Helper()
	f := githubtest.New(t, forgeapi.ProductGHES)
	f.SetUser(&githubtest.User{Login: login, ID: id})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: login, ForgeID: id, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true})
	conn, _ := f.Connection()
	return f, conn.WebBaseURL
}

// person is a daemon with somebody signed in.
type person struct {
	*daemon
	header http.Header
}

func signedIn(t *testing.T, vars map[string]string) *person {
	t.Helper()
	d := start(t, vars)
	made := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/setup/password", signIn, page)
	h := cookie(t, made, page)
	// A page says with each write for whom it was made.
	h.Set("Account-Expect", made.header.Get("Account-Hint"))
	return &person{daemon: d, header: h}
}

// do sends a call with a body and reads its answer into out.
func (p *person) do(t *testing.T, method, path string, body, out any, header ...string) *answer {
	t.Helper()
	var text string
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		text = string(b)
	}
	h := p.header.Clone()
	for i := 0; i+1 < len(header); i += 2 {
		h.Set(header[i], header[i+1])
	}
	a := p.call(t, method, "https://"+p.https+"/api"+path, text, h)
	if out != nil && a.status/100 == 2 {
		if err := json.Unmarshal([]byte(a.body), out); err != nil {
			t.Fatalf("%s %s = %s: %v", method, path, a.body, err)
		}
	}
	return a
}

type m = map[string]any

// connect checks and saves the account of tok at web under key.
func (p *person) connect(t *testing.T, key, web, tok string, owners ...string) *answer {
	t.Helper()
	conn := m{"web_url": web, "kind": "github", "name": "", "owners": append([]string{}, owners...), "home_network": true}
	body := m{"key": key, "connection": conn}
	if tok == "" {
		conn["keep_token"] = true
	} else {
		body["token"] = tok
	}
	var checked struct {
		Ticket  string `json:"check_ticket"`
		Account string `json:"account"`
	}
	if a := p.do(t, http.MethodPost, "/forges/check", body, &checked); a.status != http.StatusOK {
		return a
	}
	body["check_ticket"] = checked.Ticket
	return p.do(t, http.MethodPost, "/forges/connect", body, nil)
}

type connection struct {
	ID, Name, Kind, Account, Token, Tag, Version string
	WebURL                                       string `json:"web_url"`
	Reading                                      struct{ State, Reason string }
	Owners                                       []string
}

func (p *person) connection(t *testing.T, key string) (c connection) {
	t.Helper()
	if a := p.do(t, http.MethodGet, "/connections/"+key, nil, &c); a.status != http.StatusOK {
		t.Fatalf("the connection %s = %d %s", key, a.status, a.body)
	}
	return c
}

// TestAPersonConnectsASite goes from the address of a site to a stored
// connection, changes it and removes it, over a restart.
func TestAPersonConnectsASite(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	p := signedIn(t, local(data))
	f, web := hub(t, "me", 1)

	var found struct{ Family string }
	if a := p.do(t, http.MethodPost, "/forges/detect", m{"connection": m{"web_url": web, "name": "", "owners": []string{}, "home_network": true}}, &found); a.status != http.StatusOK || found.Family != "github" {
		t.Fatalf("detect = %d %s", a.status, a.body)
	}
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	c := p.connection(t, "home")
	if c.Account != "me" || c.Token != "set" || c.WebURL != web || c.Kind != "github" || fmt.Sprint(c.Owners) != "[me]" {
		t.Errorf("the connection = %+v", c)
	}

	for deadline := time.Now().Add(20 * time.Second); c.Reading.State != "current"; time.Sleep(20 * time.Millisecond) {
		if c = p.connection(t, "home"); time.Now().After(deadline) {
			t.Fatalf("the site is not read: %+v", c)
		}
	}
	for i, tc := range []struct {
		of     any
		status int
	}{{m{"connection": "home"}, http.StatusNoContent}, {m{"connection": "home"}, http.StatusTooManyRequests}, {m{}, http.StatusNoContent}, {m{}, http.StatusTooManyRequests}, {m{"connection": "other"}, http.StatusNotFound}} {
		if a := p.do(t, http.MethodPost, "/connections/refresh", tc.of, nil); a.status != tc.status || (a.status == http.StatusTooManyRequests) != (a.header.Get("Retry-After") != "") {
			t.Errorf("refresh %d = %d %s, want %d", i, a.status, a.body, tc.status)
		}
	}

	change := m{"name": "At home", "owners": []string{"me", "group/sub", "ME"}}
	if a := p.do(t, http.MethodPut, "/connections/home", change, nil, "If-Match", `"7"`); a.status != http.StatusPreconditionFailed {
		t.Errorf("a change of another version = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPut, "/connections/home", change, &c, "If-Match", `"`+c.Tag+`"`); a.status != http.StatusOK || c.Name != "At home" || len(c.Owners) != 2 {
		t.Errorf("the change = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPut, "/connections/home", m{"name": "x", "owners": []string{"../me"}}, nil, "If-Match", `"`+c.Tag+`"`); a.status != http.StatusBadRequest {
		t.Errorf("an owner that is no path = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/connections/other", nil, nil); a.status != http.StatusNotFound || a.code(t) != "connection_unknown" {
		t.Errorf("a connection that is not there = %d %s", a.status, a.body)
	}

	header := p.header
	p.stop(t)
	p = &person{daemon: start(t, local(data)), header: header}
	var list struct {
		Items []connection
		Total int
	}
	if a := p.do(t, http.MethodGet, "/connections", nil, &list); a.status != http.StatusOK || list.Total != 1 || list.Items[0].Token != "set" || list.Items[0].Name != "At home" {
		t.Fatalf("the list after a restart = %d %s", a.status, a.body)
	}
	seen := f.Sent("GET /user")
	if a := p.connect(t, "home", web, "", "me"); a.status != http.StatusOK || f.Sent("GET /user") == seen {
		t.Errorf("a save that keeps the token = %d %s, asked the site %v", a.status, a.body, f.Sent("GET /user") > seen)
	}

	if a := p.do(t, http.MethodDelete, "/forges/home?version=1", nil, nil); a.status != http.StatusConflict {
		t.Errorf("the removal of another version = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodDelete, "/forges/home?version="+p.connection(t, "home").Version, nil, nil); a.status != http.StatusOK {
		t.Errorf("the removal = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/connections", nil, &list); list.Total != 0 {
		t.Errorf("the list after the removal = %d %s", a.status, a.body)
	}

	if strings.Contains(p.logs.String(), token) {
		t.Error("the log has the token")
	}
	files, err := filepath.Glob(filepath.Join(data, "sqlite-live", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if b, err := os.ReadFile(f); err != nil || strings.Contains(string(b), token) {
			t.Errorf("%s has the token in clear, or does not read: %v", filepath.Base(f), err)
		}
	}
}

// TestAConnectionKeepsItsAccountAndItsSite tries what would mix two people's or
// two sites' items.
func TestAConnectionKeepsItsAccountAndItsSite(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	_, mine := hub(t, "me", 1)
	_, hers := hub(t, "her", 2)
	_, moved := hub(t, "me", 1)
	for key, web := range map[string]string{"mine": mine, "hers": hers} {
		if a := p.connect(t, key, web, token); a.status != http.StatusOK {
			t.Fatalf("connect %s = %d %s", key, a.status, a.body)
		}
	}
	if a := p.connect(t, "mine", hers, token); a.status/100 == 2 {
		t.Errorf("another account in the place of mine is taken: %s", a.body)
	}
	if a := p.connect(t, "mine", moved, token); a.status != http.StatusOK {
		t.Errorf("my account at the site's new address = %d %s", a.status, a.body)
	}
	if c := p.connection(t, "mine"); c.WebURL != moved {
		t.Errorf("after the move: %+v", c)
	}
	// The old address is free again, the new one is not.
	if a := p.connect(t, "again", moved, token); a.status != http.StatusOK {
		t.Errorf("a second token of the same account = %d %s", a.status, a.body)
	}
}

// TestAKeyConnectsNothing gives an API key every right.
func TestAKeyConnectsNothing(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	_, web := hub(t, "me", 1)
	if a := p.connect(t, "home", web, token); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	version := p.connection(t, "home").Version
	var made struct{ Key string }
	a := p.do(t, http.MethodPost, "/auth/apikeys", m{"label": "a program", "rights": []string{"view", "triage", "merge", "settings", "connections", "users", "api_keys"}}, &made)
	if a.status != http.StatusCreated {
		t.Fatalf("the key = %d %s", a.status, a.body)
	}
	p.header = http.Header{"Authorization": {"Bearer " + made.Key}}
	if a := p.do(t, http.MethodGet, "/connections", nil, nil); a.status != http.StatusOK || strings.Contains(a.body, token) {
		t.Errorf("the list for a key = %d %s", a.status, a.body)
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/forges/check", m{"key": "x", "token": token, "connection": m{"web_url": web, "kind": "github", "name": "", "owners": []string{}, "home_network": true}}},
		{http.MethodDelete, "/forges/home?version=" + version, nil},
	} {
		if a := p.do(t, tc.method, tc.path, tc.body, nil); a.status != http.StatusForbidden || a.code(t) != "person_required" {
			t.Errorf("%s %s with a key = %d %s, want person_required", tc.method, tc.path, a.status, a.body)
		}
	}
	p.header = http.Header{}
	if a := p.do(t, http.MethodGet, "/connections", nil, nil); a.status != http.StatusUnauthorized {
		t.Errorf("the list for nobody = %d", a.status)
	}
}
