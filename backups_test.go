package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// back signs the person of these tests in again.
func (d *daemon) back(t *testing.T) *person {
	t.Helper()
	p := &person{daemon: d, header: page.Clone()}
	a := p.do(t, http.MethodPost, "/auth/login/password", m{"username": "kim@example.org", "password": "a long enough passphrase"}, nil)
	if a.status != http.StatusOK {
		t.Fatalf("the sign-in = %d %s", a.status, a.body)
	}
	p.header = cookie(t, a, page)
	p.header.Set("Account-Expect", a.header.Get("Account-Hint"))
	return p
}

// kept is a backup as the list has it.
type kept struct {
	Run    string
	Asks   []string
	Counts map[string]int
}

// begin asks for something at path, once the nightly backup is over that a new store
// makes at once.
func (p *person) begin(t *testing.T, path string, body, out any) {
	t.Helper()
	a := p.do(t, http.MethodPost, path, body, out)
	for deadline := time.Now().Add(20 * time.Second); a.status == http.StatusConflict && a.code(t) == "backup_running" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		a = p.do(t, http.MethodPost, path, body, out)
	}
	if a.status != http.StatusAccepted {
		t.Fatalf("%s = %d %s", path, a.status, a.body)
	}
}

// backUp makes a backup, waits for it, and answers it.
func (p *person) backUp(t *testing.T) kept {
	t.Helper()
	var at struct{ Attempt, Run, Failed string }
	p.begin(t, "/backups/make", m{}, &at)
	for deadline := time.Now().Add(20 * time.Second); at.Run == "" && at.Failed == ""; time.Sleep(20 * time.Millisecond) {
		if p.do(t, http.MethodGet, "/backups/attempts/"+at.Attempt, nil, &at); time.Now().After(deadline) {
			t.Fatal("the backup does not end")
		}
	}
	runs := p.runs(t)
	i := slices.IndexFunc(runs, func(k kept) bool { return k.Run == at.Run })
	if at.Failed != "" || i < 0 {
		t.Fatalf("the backup = %+v among %+v", at, runs)
	}
	return runs[i]
}

func (p *person) runs(t *testing.T) []kept {
	t.Helper()
	var l struct{ Runs []kept }
	if a := p.do(t, http.MethodGet, "/backups/runs", nil, &l); a.status != http.StatusOK {
		t.Fatalf("the backups = %d %s", a.status, a.body)
	}
	return l.Runs
}

// restored asks for run, waits for forge-scout to end, and starts it again over vars.
func (p *person) restored(t *testing.T, vars map[string]string, run string, agreed ...string) *daemon {
	t.Helper()
	p.begin(t, "/backups/restore", m{"run": run, "agreed": agreed}, nil)
	select {
	case code := <-p.code:
		if p.code <- code; code != 1 {
			t.Errorf("forge-scout ended with %d, want whoever runs it to start it again", code)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("forge-scout goes on")
	}
	if _, ok := p.logs.find("app.restart.wanted"); !ok {
		t.Error("the log does not say why it ended")
	}
	if line, ok := p.logs.find("backups.asked"); !ok || line["what"] != "restore" || line["by"] == "" || line["backup"] != run {
		t.Errorf("the log says of who asked %v", line)
	}
	return start(t, vars)
}

// TestABackupComesBack changes a connection after a backup, brings that back, and goes
// back from there. The token, which no backup holds, stays.
func TestABackupComesBack(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	_, web := hub(t, "me", 1)
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	before := p.connection(t, "home")
	made := p.backUp(t)
	if made.Counts["connections"] != 1 || len(made.Asks) != 0 {
		t.Errorf("the backup = %+v, want one connection and nothing to ask", made)
	}
	rename := func(p *person, name string) connection {
		t.Helper()
		at := p.connection(t, "home")
		if a := p.do(t, http.MethodPut, "/connections/home", m{"name": name, "owners": []string{"me"}}, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
			t.Fatalf("the new name = %d %s", a.status, a.body)
		}
		return p.connection(t, "home")
	}
	later := rename(p, "later")
	p = p.restored(t, vars, made.Run).back(t)
	var state struct {
		Change struct {
			Ended                   *time.Time
			By, Run, Refused, State string
		}
		Counts map[string]int
	}
	p.do(t, http.MethodGet, "/backups/state", nil, &state)
	if c := state.Change; c.Ended == nil || c.Refused != "" || c.Run != made.Run || c.By != "kim@example.org" || state.Counts["connections"] != 1 {
		t.Errorf("the state = %+v", state)
	}
	now := p.connection(t, "home")
	if now.Name != before.Name || now.Token != "set" || now.Tag == later.Tag {
		t.Errorf("the connection = %+v, want it as before with its token", now)
	}
	for deadline := time.Now().Add(20 * time.Second); now.Reading.State != "current"; time.Sleep(20 * time.Millisecond) {
		if now = p.connection(t, "home"); time.Now().After(deadline) {
			t.Fatalf("the site is not read again: %+v", now)
		}
	}
	if again := rename(p, "even later"); again.Tag == later.Tag || again.Tag == now.Tag {
		t.Errorf("the tag %q was there before", again.Tag)
	}

	var past struct{ States []struct{ State, By string } }
	p.do(t, http.MethodGet, "/backups/replaced", nil, &past)
	if len(past.States) == 0 {
		t.Fatal("what was replaced is gone")
	}
	p.begin(t, "/backups/back", m{"state": past.States[0].State}, nil)
	<-p.code
	p.code <- 1
	p = start(t, vars).back(t)
	if c := p.connection(t, "home"); c.Name != "later" || c.Token != "set" {
		t.Errorf("after the way back the connection = %+v", c)
	}
}

// TestANewServerTakesABackup loses the data and keeps the backups. The first visitor
// needs the code, and the connection has to be signed in again.
func TestANewServerTakesABackup(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	_, web := hub(t, "me", 1)
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	made := p.backUp(t)
	p.stop(t)
	if err := os.RemoveAll(filepath.Join(vars["DATA_DIR"], "sqlite-live")); err != nil {
		t.Fatal(err)
	}
	d := start(t, vars)
	if line, ok := d.logs.find("store.data.missing"); !ok || line["level"] != "WARN" {
		t.Errorf("the log says %v", line)
	}
	if a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/setup/password", signIn, page); a.status/100 == 2 {
		t.Fatalf("anybody sets it up: %d %s", a.status, a.body)
	}
	code, secret, said := admin(t, vars, "setup-token")
	if code != 0 || secret == "" {
		t.Fatalf("the code of the setup = %d, %s", code, said)
	}
	withCode := strings.TrimSuffix(signIn, "}") + `,"token":"` + secret + `"}`
	a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/setup/password", withCode, page)
	if a.status/100 != 2 {
		t.Fatalf("the setup with the code = %d %s", a.status, a.body)
	}
	p = d.back(t)
	runs := p.runs(t)
	i := slices.IndexFunc(runs, func(k kept) bool { return k.Run == made.Run })
	if i < 0 || !slices.Contains(runs[i].Asks, "other_store") {
		t.Fatalf("the backups = %+v", runs)
	}
	if a := p.do(t, http.MethodPost, "/backups/restore", m{"run": made.Run}, nil); a.status != http.StatusConflict || a.code(t) != "backup_not_agreed" {
		t.Errorf("a backup of another store = %d %s, want a question", a.status, a.body)
	}
	p = p.restored(t, vars, made.Run, runs[i].Asks...).back(t)
	if c := p.connection(t, "home"); c.WebURL != web || c.Token != "missing" {
		t.Errorf("the connection = %+v, want it without a token", c)
	}
}

// TestWhoMayBringABackupBack has a key that may do everything a key can.
func TestWhoMayBringABackupBack(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	made := p.backUp(t)
	code, key, said := admin(t, vars, "create-key", "--label", "all", "--right", "view", "--right", "settings", "--right", "connections")
	if code != 0 {
		t.Fatalf("the key = %d, %s", code, said)
	}
	k := &person{daemon: p.daemon, header: http.Header{"Authorization": {"Bearer " + key}}}
	if n := len(k.runs(t)); n < 1 {
		t.Errorf("the key sees %d backups", n)
	}
	k.begin(t, "/backups/make", m{}, nil)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/backups/restore", m{"run": made.Run}}, {http.MethodDelete, "/backups/runs/" + made.Run, nil}, {http.MethodGet, "/backups/folders", nil},
	} {
		if a := k.do(t, c.method, c.path, c.body, nil); a.status != http.StatusUnauthorized && a.status != http.StatusForbidden {
			t.Errorf("%s %s by a key = %d %s, want it refused", c.method, c.path, a.status, a.body)
		}
	}
}

// TestTheStoreCommand lists and checks while forge-scout is stopped.
func TestTheStoreCommand(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	made := p.backUp(t)
	p.stop(t)
	run := func(args ...string) (int, string) {
		t.Helper()
		c, _, stderr := newProc(vars, append([]string{"store"}, args...)...)
		out := &bytes.Buffer{}
		c.stdout = out
		return run(t.Context(), c), out.String() + stderr.String()
	}
	if code, said := run("check"); code != 0 {
		t.Errorf("check = %d, %s", code, said)
	}
	if code, said := run("backups"); code != 0 || strings.Count(said, "forge-scout-2") < 1 {
		t.Errorf("backups = %d, %s, want %+v in it", code, said, made)
	}
	if code, said := run("no-such-thing"); code != 2 {
		t.Errorf("a wrong command = %d, %s", code, said)
	}
}
