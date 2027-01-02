package main

import (
	"bufio"
	"bytes"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/access/totp"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/core/slogx"
)

const token = "ghp_a-token-nobody-may-see"

// hub is a GitHub of somebody's own at home, with the person me and their
// repository app.
func hub(t *testing.T, login string, id int64) (*githubtest.Fake, string) {
	t.Helper()
	f := githubtest.New(t, forgeapi.ProductGHES)
	f.SetUser(&githubtest.User{Login: login, ID: id})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: login, ForgeID: id, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true, MergeCommit: true})
	conn, _ := f.Connection()
	return f, conn.WebBaseURL
}

// person is a daemon with somebody signed in.
type person struct {
	*daemon
	header http.Header
	// secret is that of their authenticator app, and recovery the code for when it is lost.
	secret   []byte
	recovery string
}

func signedIn(t *testing.T, vars map[string]string) *person {
	t.Helper()
	p := start(t, vars).setUp(t, "")
	p.onePassword(t)
	return p
}

// setUp makes the first account as a page does: with a password, and an authenticator app,
// which a new forge-scout asks everybody for. code is that of the setup, where one is needed.
func (d *daemon) setUp(t *testing.T, code string) *person {
	t.Helper()
	p := &person{daemon: d, header: page.Clone()}
	first := m{}
	if err := json.Unmarshal([]byte(signIn), &first); err != nil {
		t.Fatal(err)
	}
	if code != "" {
		first["token"] = code
	}
	var next struct{ Pending struct{ Ticket, Next string } }
	if a := p.do(t, http.MethodPost, "/auth/setup/password", first, &next); a.status/100 != 2 || next.Pending.Next != "enrol" {
		t.Fatalf("the setup = %d %s", a.status, a.body)
	}
	p.comesIn(t, p.enrol(t, next.Pending.Ticket))
	return p
}

// comesIn has p go on with the session that a answered.
func (p *person) comesIn(t *testing.T, a *answer) {
	t.Helper()
	p.header = cookie(t, a, page)
	// A page says with each write for whom it was made.
	p.header.Set("Account-Expect", a.header.Get("Account-Hint"))
}

// enrol sets an authenticator app up.
func (p *person) enrol(t *testing.T, ticket string) *answer {
	t.Helper()
	var app struct{ Text string }
	if a := p.do(t, http.MethodPost, "/auth/pending/totp/begin", m{"ticket": ticket}, &app); a.status != http.StatusOK {
		t.Fatalf("the authenticator app = %d %s", a.status, a.body)
	}
	var err error
	if p.secret, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(app.Text); err != nil {
		t.Fatal(err)
	}
	a := p.do(t, http.MethodPost, "/auth/pending/totp/finish", m{"ticket": ticket, "code": totp.Code(p.secret, totp.Step(time.Now()))}, nil)
	if a.status/100 != 2 {
		t.Fatalf("the first code = %d %s", a.status, a.body)
	}
	_, after, _ := strings.Cut(a.body, `"recovery_code":"`)
	p.recovery, _, _ = strings.Cut(after, `"`)
	return a
}

// onePassword has an owner ask nobody for a second factor any more, themselves included.
func (p *person) onePassword(t *testing.T) {
	t.Helper()
	var at struct{ Tag string }
	p.do(t, http.MethodGet, "/signin/factors", nil, &at)
	off := m{"value": m{"second_factor": false, "owner_passwords_only": false}}
	if a := p.do(t, http.MethodPost, "/signin/factors/check", off, nil); a.status != http.StatusOK {
		t.Fatalf("the check of no second factor = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPut, "/signin/factors", off, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
		t.Fatalf("no second factor = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/auth/totp/remove", m{"code": totp.Code(p.secret, totp.Step(time.Now())+1)}, nil); a.status/100 != 2 {
		t.Fatalf("no authenticator app = %d %s", a.status, a.body)
	}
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
	if strings.Contains(strings.Join(a.header.Values("Set-Cookie"), " "), "forge_scout_session=") {
		// Who may do what has changed, and the browser gets another cookie.
		p.header = cookie(t, a, p.header)
	}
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
		Ticket  string `json:"test_ticket"`
		Account string `json:"account"`
	}
	if a := p.do(t, http.MethodPost, "/forges/test", body, &checked); a.status != http.StatusOK {
		return a
	}
	body["test_ticket"] = checked.Ticket
	return p.do(t, http.MethodPost, "/forges/connect", body, nil)
}

type connection struct {
	ID, Name, Kind, Account, Token, Tag, Version, Whose, Person string
	WebURL                                                      string `json:"web_url"`
	Reading                                                     struct{ State, Reason string }
	Owners                                                      []string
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

	change := m{"name": "At home", "owners": []string{"me", "group/sub", "ME"}, "whose": "mine"}
	if a := p.do(t, http.MethodPut, "/connections/home", change, nil, "If-Match", `"7"`); a.status != http.StatusPreconditionFailed {
		t.Errorf("a change of another version = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPut, "/connections/home", change, &c, "If-Match", `"`+c.Tag+`"`); a.status != http.StatusOK || c.Name != "At home" || len(c.Owners) != 2 {
		t.Errorf("the change = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPut, "/connections/home", m{"name": "x", "owners": []string{"../me"}, "whose": "mine"}, nil, "If-Match", `"`+c.Tag+`"`); a.status != http.StatusBadRequest {
		t.Errorf("an owner that is no path = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/connections/other", nil, nil); a.status != http.StatusNotFound || a.code(t) != "connection_unknown" {
		t.Errorf("a connection that is not there = %d %s", a.status, a.body)
	}

	header, before := p.header, p.logs
	p.stop(t)
	read := 0
	err := filepath.WalkDir(data, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if read++; strings.Contains(string(b), token) {
			t.Errorf("%s has the token in clear", d.Name())
		}
		return err
	})
	if err != nil || read < 3 {
		t.Errorf("%d files of the data are read, %v", read, err)
	}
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

	if strings.Contains(before.String()+p.logs.String(), token) {
		t.Error("the log has the token")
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
	if a := p.connect(t, "again", moved, token); a.status != http.StatusOK {
		t.Errorf("a second token of the same account = %d %s", a.status, a.body)
	}
}

// TestATokenStaysAtItsSite moves one of two connections at a site to another
// address: the other one's token is not sent there.
func TestATokenStaysAtItsSite(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	_, old := hub(t, "me", 1)
	_, behind := hub(t, "me", 1)
	at, err := url.Parse(behind)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	sent := map[string]int{}
	watched := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent[r.Header.Get("Authorization")]++
		mu.Unlock()
		httputil.NewSingleHostReverseProxy(at).ServeHTTP(w, r)
	}))
	t.Cleanup(watched.Close)
	moved := watched.URL
	const other = "ghp_of-another-connection"
	for key, tok := range map[string]string{"mine": token, "other": other} {
		if a := p.connect(t, key, old, tok, "me"); a.status != http.StatusOK {
			t.Fatalf("connect %s = %d %s", key, a.status, a.body)
		}
	}
	if a := p.connect(t, "mine", moved, token, "me"); a.status != http.StatusOK {
		t.Fatalf("the move = %d %s", a.status, a.body)
	}
	var c connection
	for deadline := time.Now().Add(20 * time.Second); c.Reading.State != "failing" || p.connection(t, "mine").Reading.State != "current"; time.Sleep(20 * time.Millisecond) {
		if c = p.connection(t, "other"); time.Now().After(deadline) {
			t.Fatalf("the other connection = %+v", c)
		}
	}
	if c.WebURL != moved || c.Reading.Reason != "reconnect_required" {
		t.Errorf("the other connection = %+v, want it to ask for a new token", c)
	}
	mu.Lock()
	defer mu.Unlock()
	if sent["Bearer "+other] != 0 || sent["Bearer "+token] == 0 {
		t.Errorf("the new address saw the other connection's token %d times and its own %d times", sent["Bearer "+other], sent["Bearer "+token])
	}
}

// TestAKeyConnects has a program connect a site and remove it again, with the right to
// and without.
func TestAKeyConnects(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	_, web := hub(t, "me", 1)
	_, elsewhere := hub(t, "me", 1)
	key := func(rights ...string) {
		t.Helper()
		p = p.back(t)
		var made struct{ Key string }
		if a := p.do(t, http.MethodPost, "/auth/apikeys", m{"label": strings.Join(rights, " "), "rights": rights}, &made); a.status != http.StatusCreated || !strings.HasPrefix(made.Key, "forge_scout_") {
			t.Fatalf("the key = %d %s", a.status, a.body)
		}
		p.header = http.Header{"Authorization": {"Bearer " + made.Key}}
	}
	key("view", "triage", "merge", "settings", "users", "api_keys")
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusForbidden {
		t.Errorf("without the right = %d %s", a.status, a.body)
	}
	// Fewer days delete what is older: a key with the right for the settings may do that.
	var at struct{ Tag string }
	p.answers(t, "/settings/history", &at)
	fewer := m{"value": m{"runs_days": 30, "actions_days": 30}}
	if a := p.do(t, http.MethodPut, "/settings/history", fewer, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
		t.Errorf("a shorter history by a key = %d %s", a.status, a.body)
	}
	key("view", "connections")
	if a := p.do(t, http.MethodPut, "/settings/history", fewer, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusForbidden {
		t.Errorf("a shorter history without the right = %d %s", a.status, a.body)
	}
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("with the right = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/connections", nil, nil); a.status != http.StatusOK || strings.Contains(a.body, token) {
		t.Errorf("the list for a key = %d %s", a.status, a.body)
	}
	if a := p.connect(t, "home", elsewhere, "", "me"); a.status != http.StatusForbidden || a.code(t) != "person_required" {
		t.Errorf("the stored token at another address = %d %s, want a person asked", a.status, a.body)
	}
	if a := p.do(t, http.MethodDelete, "/forges/home?version="+p.connection(t, "home").Version, nil, nil); a.status != http.StatusOK {
		t.Errorf("the removal = %d %s", a.status, a.body)
	}
	p.header = http.Header{}
	if a := p.do(t, http.MethodGet, "/connections", nil, nil); a.status != http.StatusUnauthorized {
		t.Errorf("the list for nobody = %d", a.status)
	}
}

type need struct {
	ID, Mark, Code, Level, Subject, Site, Repository, Title, URL, Author string
	Number                                                               int
	New                                                                  bool
	MutedBy                                                              string `json:"muted_by"`
	ItemID                                                               string `json:"item_id"`
}

// mute mutes n for as long as it is as it was, and answers whether anything was muted.
func (p *person) mute(t *testing.T, n need) bool {
	t.Helper()
	var l struct{ Refused []struct{ ID string } }
	if a := p.do(t, http.MethodPost, "/needs/mute", m{"needs": []m{{"code": n.Code, "id": n.ID, "mark": n.Mark}}}, &l); a.status != http.StatusOK {
		t.Fatalf("the mute of %+v = %d %s", n, a.status, a.body)
	}
	return len(l.Refused) == 0
}

type needList struct {
	At     time.Time
	Items  []need
	Counts map[string]map[string]int
	Total  int
	Kinds  int `json:"items_total"`
}

// TestWhatWaitsIsListed reads what waits at a site, mutes it, and says that it
// was seen.
func TestWhatWaitsIsListed(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	issue := func(n int, title string) {
		f.Issues.Add("me/app", &githubtest.Issue{Number: n, ID: int64(n), Title: title, Author: "her", AuthorType: "User", State: "open", CreatedAt: time.Now().Add(-time.Hour), UpdatedAt: time.Now().Add(-time.Hour)})
	}
	issue(1, "An issue <b>of</b> hers")
	issue(2, "Another one")
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	needs := func(query string) (l needList) {
		t.Helper()
		if a := p.do(t, http.MethodGet, "/needs?subject=issue"+strings.Replace(query, "?", "&", 1), nil, &l); a.status != http.StatusOK {
			t.Fatalf("needs%s = %d %s", query, a.status, a.body)
		}
		return l
	}
	var l needList
	for deadline := time.Now().Add(20 * time.Second); l.Total < 2; time.Sleep(20 * time.Millisecond) {
		if l = needs(""); time.Now().After(deadline) {
			t.Fatalf("what waits = %+v", l)
		}
	}
	first := needs("?q=hers").Items[0]
	want := need{ID: "issue/" + first.ItemID, ItemID: first.ItemID, Mark: first.Mark, Code: "from_someone_else", Level: "decide", Subject: "issue", Site: web, Repository: "me/app", Title: "An issue <b>of</b> hers", URL: first.URL, Author: "her", Number: 1}
	if first != want || !strings.HasSuffix(first.URL, "/me/app/issues/1") || l.Kinds != 2 {
		t.Errorf("the row = %+v, want %+v; %d things", first, want, l.Kinds)
	}
	for list, total := range map[string]int{"issues": 2, "issues?sort=title&label=x": 0, "pulls": 0, "runs?result=failing": 0, "runs?repaired=true": 0, "workflows": 0, "findings?severity=high&tool=CodeQL": 0, "repositories?owner=me": 1, "owners": 1} {
		var got struct{ Total int }
		if a := p.do(t, http.MethodGet, "/"+list, nil, &got); a.status != http.StatusOK || got.Total != total {
			t.Errorf("%s = %d %s, want %d", list, a.status, a.body, total)
		}
	}
	type status struct {
		Version               string
		Waiting               struct{ Broken, Decide, Stale, New int }
		Connections, Troubled int
		Conditions            []struct{ Code, ID, Level string }
	}
	stands := func() (s status) {
		t.Helper()
		if a := p.do(t, http.MethodGet, "/status", nil, &s); a.status != http.StatusOK {
			t.Fatalf("the status = %d %s", a.status, a.body)
		}
		return s
	}
	if s := stands(); s.Version != version || s.Waiting.Decide != 2 || s.Waiting.Broken != 0 || s.Waiting.Stale != 1 || s.Connections != 1 || s.Troubled != 0 || slices.ContainsFunc(s.Conditions, func(c struct{ Code, ID, Level string }) bool { return c.ID == "home" && c.Level == "problem" }) {
		t.Errorf("the status = %+v", s)
	}
	opened := func(what string, issues, waiting float64) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			var open struct {
				Series []struct {
					Key    string
					Values []*float64
				}
			}
			a := p.do(t, http.MethodGet, "/stats/open?days=2&zone=Europe/Paris", nil, &open)
			if a.status != http.StatusOK || len(open.Series) != 3 || len(open.Series[1].Values) != 2 {
				t.Fatalf("what is open = %d %s", a.status, a.body)
			}
			if n := open.Series[1].Values[1]; n != nil && *n == issues && *open.Series[2].Values[1] == waiting {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %s, want %v issues and %v waiting", what, a.body, issues, waiting)
			}
		}
	}
	opened("at first", 2, 2)
	if a := p.do(t, http.MethodGet, "/stats/runs?zone=Nowhere", nil, nil); a.status != http.StatusBadRequest || a.code(t) != "zone_unknown" {
		t.Errorf("a zone nobody knows = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/stats/runs?by=repository", nil, nil); a.status != http.StatusOK || !strings.Contains(a.body, `"type":"bins"`) {
		t.Errorf("the runs = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/stats/repositories?days=90", nil, nil); a.status != http.StatusOK {
		t.Errorf("the repositories = %d %s", a.status, a.body)
	}
	if one := needs("?limit=1&counts=true"); len(one.Items) != 1 || one.Total != 2 || one.Counts["code"]["from_someone_else"] != 2 || one.Counts["subject"]["connection"] != 1 || one.At.IsZero() {
		t.Errorf("a page of one = %+v", one)
	}
	// What is wrong with forge-scout waits too, as the status has it, and can be muted.
	var wrong needList
	if p.do(t, http.MethodGet, "/needs?subject=connection", nil, &wrong); wrong.Total != 1 || wrong.Items[0].Code != "connection_without_encryption" || wrong.Items[0].ID != "home" || wrong.Items[0].Title == "" || !p.mute(t, wrong.Items[0]) {
		t.Fatalf("what is wrong = %+v", wrong)
	}
	if s := stands(); s.Waiting.Stale != 0 || len(s.Conditions) != 1 {
		t.Errorf("the status after a warning was muted = %+v, want it among the conditions alone", s)
	}
	if got := needs("?code=idle&code=pr_ready"); got.Total != 0 {
		t.Errorf("other codes = %+v", got)
	}
	if a := p.do(t, http.MethodGet, "/needs?level=nonsense", nil, nil); a.status != http.StatusBadRequest {
		t.Errorf("a level there is not = %d %s", a.status, a.body)
	}

	older := first
	older.Mark += "x"
	if p.mute(t, older) || !p.mute(t, first) {
		t.Error("something older is muted, or what waits is not")
	}
	if left, muted := needs(""), needs("?muted=true"); left.Total != 1 || muted.Total != 1 || muted.Items[0].ID != first.ID || muted.Items[0].MutedBy != "kim@example.org" {
		t.Errorf("after the mute: %+v, muted %+v", left, muted)
	}
	if a := p.do(t, http.MethodPost, "/connections/refresh", m{}, nil); a.status/100 != 2 {
		t.Fatalf("a refresh = %d %s", a.status, a.body)
	}
	opened("after the mute", 2, 1)
	if s := stands(); s.Waiting.Decide != 1 {
		t.Errorf("the status after the mute = %+v, want one waiting", s)
	}
	if a := p.do(t, http.MethodPost, "/needs/unmute", m{"needs": []m{{"code": first.Code, "id": first.ID}}}, nil); a.status != http.StatusNoContent || needs("").Total != 2 {
		t.Errorf("the end of the mute = %d %s", a.status, a.body)
	}

	if a := p.do(t, http.MethodPost, "/needs/seen", m{"at": time.Now().Add(time.Hour)}, nil); a.status != http.StatusNoContent {
		t.Errorf("seen = %d %s", a.status, a.body)
	}
	issue(3, "What came later")
	for deadline := time.Now().Add(20 * time.Second); needs("?new=true").Total != 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("what is new = %+v", needs("?new=true"))
		}
		p.do(t, http.MethodPost, "/connections/refresh", m{"connection": "home"}, nil)
	}
}

// TestASettingHoldsAtOnce leaves a repository out by a rule, then one author, and
// takes both back.
func TestASettingHoldsAtOnce(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "hers", Author: "her", AuthorType: "User", State: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	total := func(path string) int {
		t.Helper()
		var l struct{ Total int }
		if a := p.do(t, http.MethodGet, path, nil, &l); a.status != http.StatusOK {
			t.Fatalf("%s = %d %s", path, a.status, a.body)
		}
		return l.Total
	}
	wait := func(what string, needs, issues, leftOut int) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); total("/needs?subject=issue") != needs || total("/issues") != issues || total("/issues?left_out=true") != leftOut; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d wait, %d issues, %d left out; want %d, %d, %d", what, total("/needs?subject=issue"), total("/issues"), total("/issues?left_out=true"), needs, issues, leftOut)
			}
		}
	}
	save := func(section string, value any) *answer {
		t.Helper()
		var at struct{ Tag string }
		p.do(t, http.MethodGet, "/settings/"+section, nil, &at)
		return p.do(t, http.MethodPut, "/settings/"+section, m{"value": value}, nil, "If-Match", `"`+at.Tag+`"`)
	}
	rule := func(change m) m {
		r := m{"kind": "any", "site": "", "owner": "", "repository": "", "author": "", "label": "", "title": "", "draft": "either"}
		maps.Copy(r, change)
		return m{"rules": []m{r}}
	}
	wait("at first", 1, 1, 0)
	if a := save("left_out", rule(m{"author": "HER"})); a.status != http.StatusOK {
		t.Fatalf("the rule on an author = %d %s", a.status, a.body)
	}
	wait("with a rule on her", 0, 0, 1)
	if a := save("left_out", rule(m{"title": "^nothing"})); a.status != http.StatusOK {
		t.Fatalf("the rule on another title = %d %s", a.status, a.body)
	}
	wait("with a rule on another title", 1, 1, 0)
	if a := save("left_out", rule(m{"title": "^HER.$"})); a.status != http.StatusOK {
		t.Fatalf("the rule on the title = %d %s", a.status, a.body)
	}
	wait("with a rule on the title", 0, 0, 1)
	if a := save("left_out", rule(m{"site": web, "repository": "me/app"})); a.status != http.StatusOK {
		t.Fatalf("the rule on a repository = %d %s", a.status, a.body)
	}
	wait("with a rule on the repository", 0, 0, 0)
	if n := total("/repositories?left_out=true"); n != 1 {
		t.Errorf("%d repositories are left out, want the one", n)
	}
	if a := save("left_out", m{"rules": []m{}}); a.status != http.StatusOK {
		t.Fatalf("no rule = %d %s", a.status, a.body)
	}
	wait("without a rule again", 1, 1, 0)
	if a := save("left_out", rule(nil)); a.status != http.StatusBadRequest || !strings.Contains(a.body, "rules[0]") {
		t.Errorf("a rule that leaves out everything = %d %s", a.status, a.body)
	}
	if a := save("store", m{"max_mib": 15}); a.status != http.StatusBadRequest {
		t.Errorf("a store of 15 MiB = %d %s", a.status, a.body)
	}
	if a := save("store", m{"max_mib": 16}); a.status != http.StatusOK {
		t.Errorf("a store of 16 MiB = %d %s", a.status, a.body)
	}
	if a := save("log", m{"level": "warn", "format": "yaml"}); a.status != http.StatusBadRequest {
		t.Errorf("the log as yaml = %d %s", a.status, a.body)
	}
	if p.form.Format() != slogx.JSON {
		t.Error("the log is not JSON before anybody has chosen")
	}
	if a := save("log", m{"level": "warn", "format": "text"}); a.status != http.StatusOK {
		t.Fatalf("the log = %d %s", a.status, a.body)
	}
	for deadline := time.Now().Add(20 * time.Second); p.level.Level() != slog.LevelWarn || p.form.Format() != slogx.Text; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the log goes on at its old level or in its old form")
		}
	}
}

// TestConnectionsInAFileOfSettings takes the settings of one forge-scout to another, and
// brings them back with other owners, and then with another site.
func TestConnectionsInAFileOfSettings(t *testing.T) {
	t.Parallel()
	p, q := signedIn(t, local(t.TempDir())), signedIn(t, local(t.TempDir()))
	_, web := hub(t, "me", 1)
	lacks := func(p *person, want string) {
		t.Helper()
		var l struct{ Missing [][]string }
		if a := p.do(t, http.MethodGet, "/settings/sections", nil, &l); a.status != http.StatusOK || fmt.Sprint(l.Missing) != want {
			t.Errorf("the sections = %d, missing %v, want %s", a.status, l.Missing, want)
		}
	}
	lacks(p, "[[connections]]")
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	lacks(p, "[]")
	file := p.do(t, http.MethodGet, "/settings/export", nil, nil)
	if file.status != http.StatusOK || !strings.Contains(file.body, `"web_url":`) || strings.Contains(file.body, token) {
		t.Fatalf("the file = %d %s", file.status, file.body)
	}
	type conn struct {
		ID, Name, Token, Whose string
		WebURL                 string `json:"web_url"`
		Owners                 []string
	}
	home := func(p *person) (c conn) {
		t.Helper()
		p.do(t, http.MethodGet, "/connections/home", nil, &c)
		return c
	}
	bring := func(p *person, body string) *answer {
		t.Helper()
		if a := p.do(t, http.MethodPost, "/settings/import/check", json.RawMessage(body), nil); a.status != http.StatusOK {
			t.Errorf("the check of a file = %d %s", a.status, a.body)
		}
		return p.do(t, http.MethodPost, "/settings/import", json.RawMessage(body), nil)
	}
	if a := q.do(t, http.MethodPost, "/settings/import/check", json.RawMessage(file.body), nil); a.status != http.StatusOK || !strings.Contains(a.body, "connections") {
		t.Errorf("the check of the file elsewhere = %d %s, want the connection named", a.status, a.body)
	}
	if a := q.do(t, http.MethodGet, "/connections/home", nil, nil); a.status != http.StatusNotFound {
		t.Errorf("after the check alone the connection is there: %d %s", a.status, a.body)
	}
	if a := bring(q, file.body); a.status != http.StatusOK {
		t.Fatalf("the file elsewhere = %d %s", a.status, a.body)
	}
	if c := home(q); c.WebURL != web || c.Token != "missing" || c.Whose != "nobody" || !slices.Equal(c.Owners, []string{"me"}) {
		t.Errorf("elsewhere it is %+v, want the site with its owner, for somebody to sign in", c)
	}
	lacks(q, "[[connections]]")
	if a := q.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Errorf("signing in there = %d %s", a.status, a.body)
	}
	var one bytes.Buffer // without blanks, so that a text can be found in it
	if err := json.Compact(&one, []byte(file.body)); err != nil {
		t.Fatal(err)
	}
	if a := bring(p, strings.Replace(one.String(), `"owners":["me"]`, `"owners":["me","team"]`, 1)); a.status != http.StatusOK {
		t.Fatalf("the file with one owner more = %d %s", a.status, a.body)
	}
	if c := home(p); c.Token != "set" || !slices.Equal(c.Owners, []string{"me", "team"}) {
		t.Errorf("with one owner more it is %+v, want its token kept", c)
	}
	if a := bring(p, strings.ReplaceAll(file.body, web, "https://elsewhere.example")); a.status != http.StatusBadRequest || !strings.Contains(a.body, "connections[0].web_url") {
		t.Errorf("the file with another site = %d %s", a.status, a.body)
	}
	for wrong, field := range map[string]string{`"kind":"gitea"`: "kind", `"owners":["a b"]`: "owners"} {
		was := map[string]string{"kind": `"kind":"github"`, "owners": `"owners":["me"]`}[field]
		if a := bring(p, strings.Replace(one.String(), was, wrong, 1)); a.status != http.StatusBadRequest || !strings.Contains(a.body, "connections[0]."+field) {
			t.Errorf("the file with %s = %d %s", wrong, a.status, a.body)
		}
	}
	if c := home(p); c.WebURL != web || c.Token != "set" {
		t.Errorf("after that it is %+v, want it as before", c)
	}
}

// TestARuleOnFindings leaves out what is found in one repository, and asks the metrics what
// all the readings took.
func TestARuleOnFindings(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	f.Security.Add("me/app", githubtest.AlertSecret, map[string]any{"number": 1, "state": "open", "created_at": time.Now().Format(time.RFC3339), "secret_type": "a_token"})
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	found := func(what string, want int) {
		t.Helper()
		var l struct{ Total int }
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if a := p.do(t, http.MethodGet, "/findings", nil, &l); a.status == http.StatusOK && l.Total == want {
				return
			} else if time.Now().After(deadline) {
				t.Fatalf("%s: %d %s, want %d findings", what, a.status, a.body, want)
			}
		}
	}
	found("at first", 1)
	var at struct{ Tag string }
	p.do(t, http.MethodGet, "/settings/left_out", nil, &at)
	rule := m{"kind": "finding", "site": web, "owner": "", "repository": "me/app", "author": "", "label": "", "title": "", "draft": "either"}
	if a := p.do(t, http.MethodPut, "/settings/left_out", m{"value": m{"rules": []m{rule}}}, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
		t.Fatalf("the rule = %d %s", a.status, a.body)
	}
	found("with the rule", 0)
	var c struct {
		Reading struct {
			Allowances []struct {
				Pool             string
				Limit, Remaining int
			}
		}
	}
	if a := p.do(t, http.MethodGet, "/connections/home", nil, &c); len(c.Reading.Allowances) == 0 || c.Reading.Allowances[0].Pool != "core" || c.Reading.Allowances[0].Limit != 5000 {
		t.Errorf("what the site allows = %s", a.body)
	}
	for _, series := range []string{`site_requests_total{connection="home",operation="ListRepos",pool="graphql"}`, `site_allowance_limit{connection="home",pool="core"}`, `reading_last_duration_seconds{connection="home"}`} {
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			a := p.call(t, http.MethodGet, "http://"+p.ops+"/metrics", "", nil)
			if _, value, ok := strings.Cut(a.body, "\nforge_scout_"+series+" "); ok && !strings.HasPrefix(value, "0\n") {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("the metrics have no number for %s", series)
			}
		}
	}
}

// TestAMuteOutlivesARule mutes a reason that ends with its item, leaves the issue
// out by its label and then by its repository, and takes the rule back.
func TestAMuteOutlivesARule(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	f.Issues.AddLabel("me/app", &githubtest.Label{Name: "later"})
	f.Issues.Add("me/app", &githubtest.Issue{
		Number: 1, ID: 1, Title: "mine", Author: "me", AuthorType: "User", State: "open", Assignees: []string{"me"}, Labels: []githubtest.Label{{Name: "later"}}, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	needs := func(query string) (l needList) {
		t.Helper()
		if a := p.do(t, http.MethodGet, "/needs?subject=issue"+strings.Replace(query, "?", "&", 1), nil, &l); a.status != http.StatusOK {
			t.Fatalf("needs = %d %s", a.status, a.body)
		}
		return l
	}
	wait := func(what string, waits, muted int) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); len(needs("").Items) != waits || len(needs("?muted=true").Items) != muted; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v wait and %+v are muted, want %d and %d", what, needs(""), needs("?muted=true"), waits, muted)
			}
		}
	}
	issues := func(query string) int {
		t.Helper()
		var l struct{ Total int }
		if a := p.do(t, http.MethodGet, "/issues"+query, nil, &l); a.status != http.StatusOK {
			t.Fatalf("issues = %d %s", a.status, a.body)
		}
		return l.Total
	}
	wait("at first", 1, 0)
	first := needs("").Items[0]
	if first.Code != "assigned" || !p.mute(t, first) {
		t.Fatalf("%+v is not muted", first)
	}
	save := func(rules ...m) {
		t.Helper()
		var at struct{ Tag string }
		p.do(t, http.MethodGet, "/settings/left_out", nil, &at)
		if a := p.do(t, http.MethodPut, "/settings/left_out", m{"value": m{"rules": append([]m{}, rules...)}}, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
			t.Fatalf("the rules = %d %s", a.status, a.body)
		}
	}
	for name, change := range map[string]m{"its label": {"label": "LATER"}, "its repository": {"repository": "me/app"}} {
		rule := m{"kind": "any", "site": "", "owner": "", "repository": "", "author": "", "label": "", "title": "", "draft": "either"}
		maps.Copy(rule, change)
		save(rule)
		wait("with a rule on "+name, 0, 0)
		// An issue of a repository that is not read is in no list at all.
		for deadline := time.Now().Add(20 * time.Second); name == "its repository" && issues("?left_out=true") != 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the issue is still there")
			}
		}
		save()
		wait("without the rule on "+name, 0, 1)
	}
}

// TestAPageHearsOfAChange holds the line of the live lists open while a rule, a mute
// and a round change what is listed, and while forge-scout ends.
func TestAPageHearsOfAChange(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "hers", Author: "her", AuthorType: "User", State: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	var needs needList
	for deadline := time.Now().Add(20 * time.Second); len(needs.Items) == 0 || p.connection(t, "home").Reading.State != "current"; time.Sleep(20 * time.Millisecond) {
		if p.do(t, http.MethodGet, "/needs?subject=issue", nil, &needs); time.Now().After(deadline) {
			t.Fatal("nothing waits")
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+p.https+"/api/lists/live?kind=settings&kind=needs&kind=connections&kind=other", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(req.Header, p.header)
	words, ended := make(chan map[string]string), make(chan struct{})
	go func() {
		defer close(ended)
		resp, err := p.client.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			answeredWell(req.Method, req.URL.String())
		}
		for lines := bufio.NewScanner(resp.Body); lines.Scan(); {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				var word struct{ At map[string]string }
				_ = json.Unmarshal([]byte(data), &word)
				words <- word.At
			}
		}
	}()
	hear := func() map[string]string {
		t.Helper()
		select {
		case at := <-words:
			return at
		case <-time.After(20 * time.Second):
			t.Fatal("the line says nothing")
			return nil
		}
	}
	at := hear()
	if len(at) != 3 || at["settings"] == "" || at["needs"] == "" || at["connections"] == "" {
		t.Fatalf("the line begins with %v", at)
	}
	var tag struct{ Tag string }
	p.do(t, http.MethodGet, "/settings/left_out", nil, &tag)
	for _, tc := range []struct {
		list, path string
		change     func() *answer
	}{
		{"needs", "/needs", func() *answer {
			n := &needs.Items[0]
			return p.do(t, http.MethodPost, "/needs/mute", m{"needs": []m{{"code": n.Code, "id": n.ID, "mark": n.Mark}}}, nil)
		}},
		{"settings", "/issues", func() *answer {
			rule := m{"kind": "any", "site": "", "owner": "", "repository": "", "author": "her", "label": "", "title": "", "draft": "either"}
			return p.do(t, http.MethodPut, "/settings/left_out", m{"value": m{"rules": []m{rule}}}, nil, "If-Match", `"`+tag.Tag+`"`)
		}},
		{"connections", "/connections", func() *answer { return p.do(t, http.MethodPost, "/connections/refresh", m{}, nil) }},
	} {
		if a := tc.change(); a.status/100 != 2 {
			t.Fatalf("%s = %d %s", tc.list, a.status, a.body)
		}
		was := at[tc.list]
		for at = hear(); at[tc.list] == was; at = hear() {
		}
		var list struct{ Total int }
		a := p.do(t, http.MethodGet, tc.path, nil, &list)
		if !strings.Contains(a.header.Get("List-Version"), tc.list+`="`) || tc.list == "settings" && list.Total != 0 {
			t.Errorf("%s = %d rows of %s, want the change in it", tc.path, list.Total, a.header.Get("List-Version"))
		}
	}
	go func() {
		for range words { // what else moves
		}
	}()
	began := time.Now()
	if code := p.stop(t); code != 0 || time.Since(began) > 5*time.Second {
		t.Errorf("forge-scout ended with %d after %v", code, time.Since(began))
	}
	<-ended
	close(words)
}

// TestASignInByAShortCode names the site's App with its first connection: a sign-in begins
// with it, and at a site without one it is not offered. The simulated site speaks plain
// HTTP, where no sign-in goes, so it ends there.
func TestASignInByAShortCode(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	_, web := hub(t, "me", 1)
	conn := m{"web_url": web, "kind": "github", "name": "", "owners": []string{"me"}, "home_network": true}
	begin := func(want string) {
		t.Helper()
		if a := p.do(t, http.MethodPost, "/forges/devices/begin", m{"key": "home", "connection": conn}, nil); a.code(t) != want {
			t.Errorf("a sign-in = %d %s, want %s", a.status, a.body, want)
		}
	}
	begin("forge_device_unsupported")
	conn["client_id"] = "Iv23li-ours"
	begin("connection_invalid")
	var tested struct {
		Ticket string `json:"test_ticket"`
	}
	body := m{"key": "home", "connection": conn, "token": token}
	if a := p.do(t, http.MethodPost, "/forges/test", body, &tested); a.status != http.StatusOK {
		t.Fatalf("the test = %d %s", a.status, a.body)
	}
	body["test_ticket"] = tested.Ticket
	if a := p.do(t, http.MethodPost, "/forges/connect", body, nil); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/connections/home", nil, nil); !strings.Contains(a.body, `"client_id":"Iv23li-ours"`) {
		t.Errorf("the connection = %s", a.body)
	}
	delete(conn, "client_id")
	begin("connection_invalid")
	conn["client_id"] = "not a number"
	begin("invalid_body")
}
