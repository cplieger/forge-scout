package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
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
	for deadline := time.Now().Add(time.Minute); a.status == http.StatusConflict && a.code(t) == "backup_running" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		a = p.do(t, http.MethodPost, path, body, out)
	}
	if a.status != http.StatusAccepted {
		t.Fatalf("%s = %d %s", path, a.status, a.body)
	}
}

// backUp makes a backup, waits for it, and answers it. It tries again where the nightly
// one has begun just before.
func (p *person) backUp(t *testing.T) kept {
	t.Helper()
	var at struct{ Attempt, Run, Failed string }
	for deadline := time.Now().Add(time.Minute); at.Run == ""; time.Sleep(20 * time.Millisecond) {
		if at.Attempt == "" || at.Failed == "running" {
			at.Failed = ""
			p.begin(t, "/backups/make", m{}, &at)
		}
		if p.do(t, http.MethodGet, "/backups/attempts/"+at.Attempt, nil, &at); time.Now().After(deadline) || at.Failed != "" && at.Failed != "running" {
			t.Fatalf("the backup = %+v\n%s", at, p.logs)
		}
	}
	runs := p.runs(t)
	i := slices.IndexFunc(runs, func(k kept) bool { return k.Run == at.Run })
	if i < 0 {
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
	if line, failed := p.logs.find("lifecycle.part.ended"); failed {
		t.Errorf("a restart that somebody wants stands in the log as a failure: %v", line)
	}
	if _, ok := p.logs.find("app.restart.wanted"); !ok {
		t.Error("the log does not say why it ended")
	}
	if line, ok := p.logs.find("backups.change.asked"); !ok || line["what"] != "restore" || line["by"] == "" || line["backup"] != run {
		t.Errorf("the log says of who asked %v", line)
	}
	return start(t, vars)
}

// renamed gives the connection home another name.
func renamed(t *testing.T, p *person, name string) connection {
	t.Helper()
	at := p.connection(t, "home")
	if a := p.do(t, http.MethodPut, "/connections/home", m{"name": name, "owners": []string{"me"}, "whose": "mine"}, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
		t.Fatalf("the new name = %d %s", a.status, a.body)
	}
	return p.connection(t, "home")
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
	later := renamed(t, p, "later")
	p = p.restored(t, vars, made.Run).back(t)
	// The settings of the backup can keep less than those of today, so somebody has to look.
	asked := func() (tag string, waits []string) {
		t.Helper()
		var all struct {
			Tag       string
			Confirmed bool
			Waits     []string
		}
		var is struct{ Conditions []struct{ Code string } }
		p.answers(t, "/settings/sections", &all)
		p.answers(t, "/status", &is)
		if told := slices.ContainsFunc(is.Conditions, func(c struct{ Code string }) bool { return c.Code == "settings_unconfirmed" }); told == all.Confirmed {
			t.Errorf("confirmed: %v, and the status says %+v", all.Confirmed, is.Conditions)
		}
		return all.Tag, all.Waits
	}
	tag, waits := asked()
	if !slices.Contains(waits, "deletes") {
		t.Errorf("after a restore %v waits, want what the settings delete", waits)
	}
	if a := p.do(t, http.MethodPost, "/settings/confirm", nil, nil, "If-Match", `"`+tag+`x"`); a.status != http.StatusPreconditionFailed {
		t.Errorf("a yes to what nobody has seen = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/settings/confirm", nil, nil, "If-Match", `"`+tag+`"`); a.status/100 != 2 {
		t.Errorf("the yes = %d %s", a.status, a.body)
	}
	if _, waits = asked(); len(waits) > 0 {
		t.Errorf("after the yes %v waits", waits)
	}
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
	if again := renamed(t, p, "even later"); again.Tag == later.Tag || again.Tag == now.Tag {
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
	if _, waits = asked(); len(waits) == 0 {
		t.Error("after the way back nobody is asked whether the settings are right")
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
	if line, ok := d.logs.find("store.data.missing"); !ok || line["level"] != "ERROR" {
		t.Errorf("the log says %v", line)
	}
	lost := func() {
		t.Helper()
		if a := d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, `"store_lost: `) {
			t.Errorf("/healthz = %d %s, want the loss told", a.status, a.body)
		}
	}
	lost()
	// Another start finds the empty store of this one, and the data is as gone as before.
	d.stop(t)
	d = start(t, vars)
	lost()
	if a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/setup/password", signIn, page); a.status/100 == 2 {
		t.Fatalf("anybody sets it up: %d %s", a.status, a.body)
	}
	code, secret, said := admin(t, vars, "setup-token")
	if code != 0 || secret == "" {
		t.Fatalf("the code of the setup = %d, %s", code, said)
	}
	p = d.setUp(t, secret)
	p.onePassword(t)
	for deadline := time.Now().Add(20 * time.Second); d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil).status != http.StatusOK; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it is still unhealthy once somebody has set it up")
		}
	}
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

// TestADamagedFileComesBackFromItsBackup damages the app's own file, whole and in one of its
// tables. People still sign in, and whoever may bring a backup back finds it and does.
func TestADamagedFileComesBackFromItsBackup(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(t *testing.T, vars map[string]string, path string) error{
		"whole": func(_ *testing.T, _ map[string]string, path string) error {
			return os.WriteFile(path, []byte("not a database"), 0o600)
		},
		"settings":    junkIn("settings_sections"),
		"connections": junkIn("connections"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			damagedAndBack(t, damage)
		})
	}
}

// junkIn overwrites the first page of a table, which a start that only opens the file does not
// meet.
func junkIn(table string) func(t *testing.T, vars map[string]string, path string) error {
	return func(t *testing.T, vars map[string]string, path string) error {
		t.Helper()
		pr, _, _ := newProc(vars)
		a, err := open(t.Context(), pr)
		if err != nil {
			return err
		}
		var at, size int64
		err = a.files.Own.Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			return tx.QueryRowContext(ctx, `select rootpage, page_size from sqlite_schema, pragma_page_size where name = ?`, table).Scan(&at, &size)
		})
		if err = errors.Join(err, a.close(t.Context())); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_, err = f.WriteAt(bytes.Repeat([]byte("junk"), int(size/4)), (at-1)*size)
		return errors.Join(err, f.Close())
	}
}

func damagedAndBack(t *testing.T, damage func(t *testing.T, vars map[string]string, path string) error) {
	t.Helper()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	made := p.backUp(t)
	p.stop(t)
	if err := damage(t, vars, filepath.Join(vars["DATA_DIR"], "sqlite-live", "forge-scout.db")); err != nil {
		t.Fatal(err)
	}
	p = start(t, vars).back(t)
	if a := p.call(t, http.MethodGet, "http://"+p.ops+"/healthz", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, "forge-scout.db") {
		t.Errorf("/healthz = %d %s, want the file named", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/pulls", nil, nil); a.status != http.StatusServiceUnavailable || a.code(t) != "store_unavailable" {
		t.Errorf("the pull requests = %d %s", a.status, a.body)
	}
	for _, path := range []string{"/status", "/needs"} {
		if a := p.do(t, http.MethodGet, path, nil, nil); a.status != http.StatusOK || !strings.Contains(a.body, `"code":"store_unreadable"`) || !strings.Contains(a.body, `"reason":"damaged"`) || !strings.Contains(a.body, `"id":"forge-scout"`) {
			t.Errorf("%s = %d %s, want the file named", path, a.status, a.body)
		} else if strings.Contains(a.body, `"connections":`) {
			t.Errorf("%s = %s, want no number of connections, which nobody can count", path, a.body)
		}
	}
	runs := p.runs(t)
	i := slices.IndexFunc(runs, func(k kept) bool { return k.Run == made.Run })
	if i < 0 {
		t.Fatalf("the backups = %+v, want %s among them", runs, made.Run)
	}
	// What only the damaged file has is lost, which a person has to agree to.
	p = p.restored(t, vars, made.Run, append(runs[i].Asks, "today_unreadable:forge-scout")...).back(t)
	if a := p.do(t, http.MethodGet, "/needs", nil, nil); a.status != http.StatusOK {
		t.Errorf("what waits with the backup = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodGet, "/auth/security-log", nil, nil); a.status != http.StatusOK || !strings.Contains(a.body, `"forge_scout.backup_restore"`) || !strings.Contains(a.body, made.Run) {
		t.Errorf("the security log = %d %s, want who brought which backup back", a.status, a.body)
	}
}

// TestADataFolderThatGoesAway takes the files from a running forge-scout, as a disk does that
// goes away: whoever is signed in is told, and so are the metrics.
func TestADataFolderThatGoesAway(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	live := filepath.Join(vars["DATA_DIR"], "sqlite-live")
	if err := os.Rename(live, live+".away"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/status", "/needs"} {
		if a := p.do(t, http.MethodGet, path, nil, nil); a.status != http.StatusOK || !strings.Contains(a.body, `"code":"store_gone"`) {
			t.Errorf("%s = %d %s, want the file named", path, a.status, a.body)
		}
	}
	if a := p.call(t, http.MethodGet, "http://"+p.ops+"/metrics", "", nil); !strings.Contains(a.body, `forge_scout_condition{code="store_gone",id="forge-scout"} 1`) {
		t.Error("the metrics do not tell of it")
	}
}

// TestANewServerBeginsWithABackup has whoever sets it up choose a backup in place of an empty
// start, by the code of the setup and before anybody has an account.
func TestANewServerBeginsWithABackup(t *testing.T) {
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
	code := func() string {
		t.Helper()
		n, secret, said := admin(t, vars, "setup-token")
		if n != 0 || secret == "" {
			t.Fatalf("the code of the setup = %d, %s", n, said)
		}
		return secret
	}
	d := start(t, vars)
	stranger := &person{daemon: d, header: page.Clone()}
	if a := stranger.do(t, http.MethodGet, "/backups/setup/runs", nil, nil); a.status/100 != 4 {
		t.Fatalf("the backups for anybody = %d %s", a.status, a.body)
	}
	owner := &person{daemon: d, header: page.Clone()}
	owner.header.Set(accesswire.SetupTokenHeader, code())
	for _, path := range []string{"/backups/setup/state", "/backups/setup/folders"} {
		if a := owner.do(t, http.MethodGet, path, nil, nil); a.status != http.StatusOK {
			t.Errorf("%s = %d %s", path, a.status, a.body)
		}
	}
	if a := owner.do(t, http.MethodPost, "/backups/setup/move", m{"folder": ""}, nil); a.status/100 != 2 {
		t.Errorf("the folder of the backups = %d %s", a.status, a.body)
	}
	var list struct{ Runs []kept }
	owner.do(t, http.MethodGet, "/backups/setup/runs", nil, &list)
	i := slices.IndexFunc(list.Runs, func(k kept) bool { return k.Run == made.Run })
	if i < 0 {
		t.Fatalf("the backups = %+v", list)
	}
	if a := owner.do(t, http.MethodPost, "/backups/setup/restore", m{"run": made.Run, "agreed": list.Runs[i].Asks}, nil); a.status/100 != 2 {
		t.Fatalf("the backup in the setup = %d %s", a.status, a.body)
	}
	select {
	case <-d.code:
		d.code <- 1
	case <-time.After(20 * time.Second):
		t.Fatal("forge-scout goes on")
	}
	d = start(t, vars)
	p = d.setUp(t, code())
	if c := p.connection(t, "home"); c.WebURL != web || c.Whose != "mine" {
		t.Errorf("the connection = %+v, want theirs from the backup", c)
	}
	p.header.Set(accesswire.SetupTokenHeader, "x")
	if a := p.do(t, http.MethodGet, "/backups/setup/runs", nil, nil); a.status/100 != 4 {
		t.Errorf("the setup's list once somebody has set it up = %d %s", a.status, a.body)
	}
}

// TestAKeyBesideNoDataIsALoss has the data and the backups gone, as with a disk that nobody
// has mounted, while the key file lies on another one.
func TestAKeyBesideNoDataIsALoss(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	vars["KEY_PATH"] = filepath.Join(t.TempDir(), "key")
	signedIn(t, vars).stop(t)
	for _, dir := range []string{"sqlite-live", "backups"} {
		if err := os.RemoveAll(filepath.Join(vars["DATA_DIR"], dir)); err != nil {
			t.Fatal(err)
		}
	}
	d := start(t, vars)
	if a := d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, `"store_lost: `) {
		t.Errorf("/healthz = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/setup/password", signIn, page); a.status/100 == 2 {
		t.Errorf("anybody sets it up: %d %s", a.status, a.body)
	}
}

// TestWhoMayBringABackupBack has a key that may do everything a key can.
func TestWhoMayBringABackupBack(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	made := p.backUp(t)
	var all struct{ Key string }
	if a := p.do(t, http.MethodPost, "/auth/apikeys", m{"label": "all", "rights": []string{"view", "triage", "merge", "settings", "connections", "users", "api_keys"}}, &all); a.status != http.StatusCreated {
		t.Fatalf("the key = %d %s", a.status, a.body)
	}
	k := &person{daemon: p.daemon, header: http.Header{"Authorization": {"Bearer " + all.Key}}}
	if n := len(k.runs(t)); n < 1 {
		t.Errorf("the key sees %d backups", n)
	}
	k.begin(t, "/backups/make", m{}, nil)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/backups/restore", m{"run": made.Run}}, {http.MethodDelete, "/backups/runs/" + made.Run, nil},
	} {
		if a := k.do(t, c.method, c.path, c.body, nil); a.status != http.StatusUnauthorized && a.status != http.StatusForbidden {
			t.Errorf("%s %s by a key = %d %s, want it refused", c.method, c.path, a.status, a.body)
		}
	}
	// A key sets the backups up, but has none of the good ones pushed out.
	if a := k.do(t, http.MethodGet, "/backups/folders", nil, nil); a.status != http.StatusOK {
		t.Errorf("the folders by a key = %d %s", a.status, a.body)
	}
	for change, want := range map[string]int{"hour": http.StatusOK, "nightly": http.StatusForbidden} {
		var at struct {
			Tag   string
			Value m
		}
		k.do(t, http.MethodGet, "/settings/backups", nil, &at)
		at.Value[change] = 3
		if a := k.do(t, http.MethodPut, "/settings/backups", m{"value": at.Value}, nil, "If-Match", `"`+at.Tag+`"`); a.status != want {
			t.Errorf("another %s by a key = %d %s, want %d", change, a.status, a.body, want)
		}
	}
	// So does one that has nothing but the right for the settings.
	var script struct{ Key string }
	p.do(t, http.MethodPost, "/auth/apikeys", m{"label": "script", "rights": []string{"settings"}}, &script)
	s := &person{daemon: p.daemon, header: http.Header{"Authorization": {"Bearer " + script.Key}}}
	var hour struct {
		Tag   string
		Value m
	}
	s.do(t, http.MethodGet, "/settings/backups", nil, &hour)
	hour.Value["hour"] = 4
	if a := s.do(t, http.MethodPut, "/settings/backups", m{"value": hour.Value}, nil, "If-Match", `"`+hour.Tag+`"`); a.status != http.StatusOK {
		t.Errorf("another hour by a key for the settings alone = %d %s", a.status, a.body)
	}
}

// TestNoRestoreWithoutTheKeyFile deletes the key file while forge-scout runs, puts that of
// another installation in its place, and then the right one. A restore starts forge-scout anew,
// and with either of the first two that would be the end of every stored token.
func TestNoRestoreWithoutTheKeyFile(t *testing.T) {
	t.Parallel()
	vars, other := local(t.TempDir()), local(t.TempDir())
	p := signedIn(t, vars)
	start(t, other).stop(t)
	_, web := hub(t, "me", 1)
	made := p.backUp(t)
	key := func(vars map[string]string) string { return filepath.Join(vars["DATA_DIR"], "keys", "forge-scout.key") }
	right, err := os.ReadFile(key(vars))
	foreign, err2 := os.ReadFile(key(other))
	if err := errors.Join(err, err2, os.Remove(key(vars))); err != nil {
		t.Fatal(err)
	}
	refused := func(when string) {
		t.Helper()
		if a := p.do(t, http.MethodPost, "/backups/restore", m{"run": made.Run}, nil); a.status != http.StatusConflict || a.code(t) != "backup_key_file_gone" {
			t.Errorf("a restore %s = %d %s", when, a.status, a.body)
		}
		if a := p.connect(t, "work", web, token, "me"); a.status != http.StatusConflict || a.code(t) != "secret_key_file_gone" {
			t.Errorf("a new token %s = %d %s, want it refused", when, a.status, a.body)
		}
		if code, _, said := admin(t, vars, "new-key"); code != 1 || strings.Contains(said, "stop the app") {
			t.Errorf("new-key %s = %d %s", when, code, said)
		}
		if a := p.do(t, http.MethodGet, "/status", nil, nil); !strings.Contains(a.body, `"key_file_gone"`) {
			t.Errorf("the status %s = %s", when, a.body)
		}
		// Whatever restarts an unhealthy container would lose the key.
		if a := p.call(t, http.MethodGet, "http://"+p.ops+"/healthz", "", nil); a.status != http.StatusOK {
			t.Errorf("/healthz %s = %d %s", when, a.status, a.body)
		}
	}
	refused("without the key file")
	if err := os.WriteFile(key(vars), foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	refused("with the key file of another installation")
	if err := os.WriteFile(key(vars), right, 0o600); err != nil {
		t.Fatal(err)
	}
	if a := p.do(t, http.MethodGet, "/status", nil, nil); strings.Contains(a.body, "key_file") {
		t.Errorf("the status with the right file back = %s", a.body)
	}
	p.restored(t, vars, made.Run).back(t)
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

// TestTheStoreCommandBesideARunningForgeScout asks for the data of before while forge-scout runs, with
// its key file in place and then without it.
func TestTheStoreCommandBesideARunningForgeScout(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	signedIn(t, vars)
	says := func() string {
		c, _, stderr := newProc(vars, "store", "back")
		if code := run(t.Context(), c); code == 0 {
			t.Error("the data is changed beside a running forge-scout")
		}
		return fmt.Sprint(c.stdout, stderr)
	}
	if said := says(); !strings.Contains(said, "Stop it first") {
		t.Errorf("with its key file the command says %q", said)
	}
	if err := os.Remove(filepath.Join(vars["DATA_DIR"], "keys", "forge-scout.key")); err != nil {
		t.Fatal(err)
	}
	if said := says(); !strings.Contains(said, "a stop would lose it") {
		t.Errorf("without its key file the command says %q", said)
	}
}

// dayLater has the last save that shortens something be longer ago than a day, and than the
// one more that the first start after it gives, and so the time in which nobody could sign in.
func dayLater(t *testing.T, vars map[string]string) {
	t.Helper()
	p, _, _ := newProc(vars)
	a, err := open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	err = a.own.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, "update settingsapi_shorter set saved_at = saved_at - 180000000, again_at = saved_at - 90000000")
		return err
	})
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := errors.Join(err, a.run(ctx)); err != nil {
		t.Fatal(err)
	}
	// The store writes it once its nights have begun, which a short start does not wait for.
	note := filepath.Join(vars["DATA_DIR"], "sqlite-live", "keep-all.json")
	if _, err := os.Stat(note); err != nil {
		return
	}
	if err := os.WriteFile(note, []byte(time.Now().Add(-25*time.Hour).UTC().Format(`{"over":"`+time.RFC3339+`"}`)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestHowManyBackupsStay has a person keep 30 of those made by hand, where 7 stay
// without a word, and damages one file after the other. Then they keep 2.
func TestHowManyBackupsStay(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	vars := local(data)
	p := signedIn(t, vars)
	keeps := func(n int) {
		t.Helper()
		var at struct{ Tag string }
		p.do(t, http.MethodGet, "/settings/backups", nil, &at)
		if a := p.do(t, http.MethodPut, "/settings/backups", m{"value": m{"hour": 2, "nightly": 7, "by_hand": n, "by_key": 3}}, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
			t.Fatalf("the setting = %d %s", a.status, a.body)
		}
	}
	keeps(30)
	p.backUp(t) // and with it the nightly one is over
	p.stop(t)
	files := map[string]string{store.Accounts: "forge-scout-accounts-*.db", store.Own: "forge-scout-2*.db"}
	count := func(file string) int {
		all, err := filepath.Glob(filepath.Join(data, "backups", files[file]))
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	// more starts forge-scout, and makes n backups of what opens, each of something new.
	more := func(n int) {
		t.Helper()
		c, _, _ := newProc(vars)
		ctx, stop := context.WithCancel(t.Context())
		a, err := open(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		for db, change := range map[*sqlitestore.DB]string{a.files.Own: `insert into needs_seen(person, seen_at) values(random(), 1)`, a.files.Accounts: `update access_users set updated_at = updated_at + 1`} {
			for range n {
				if db == nil {
					continue
				}
				if err := db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
					_, err := tx.ExecContext(ctx, change)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				_, err := a.files.Backups.Run(ctx, backup.ByHand, "")
				for ; errors.Is(err, backup.ErrRunning) || errors.Is(err, sqlitestore.ErrExists); _, err = a.files.Backups.Run(ctx, backup.ByHand, "") {
					time.Sleep(20 * time.Millisecond) // the nightly one of a new store, or ten names taken in advance
				}
				if err != nil && a.files.Own != nil && a.files.Accounts != nil {
					t.Fatal(err)
				}
			}
		}
		if list, err := a.files.Backups.List(ctx); err != nil || len(list.Backups) == 0 || list.Backups[0].KeyID == "" {
			t.Errorf("the backups = %+v, %v, want them with the name of their key", list, err)
		}
		stop()
		if err := a.run(ctx); err != nil {
			t.Error(err)
		}
	}
	more(5)
	was := map[string]int{store.Accounts: count(store.Accounts), store.Own: count(store.Own)}
	if min(was[store.Accounts], was[store.Own]) < 10 {
		t.Fatalf("%v backups stay of 10 or more, and 30 are to stay", was)
	}
	for damaged, whole := range map[string]string{store.Accounts: store.Own, store.Own: store.Accounts} {
		live := filepath.Join(data, "sqlite-live", damaged+".db")
		good, err := os.ReadFile(live)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(live, []byte("no database"), 0o600); err != nil {
			t.Fatal(err)
		}
		before := count(whole)
		if more(1); count(whole) <= before {
			t.Errorf("with %s damaged %d backups of %s are left of %d", damaged, count(whole), whole, before)
		}
		if err := os.WriteFile(live, good, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(2100 * time.Millisecond) // a backup has the name of its second or of the next ten: two are free then
	p = start(t, vars).back(t)
	keeps(2)
	p.backUp(t)
	if left := count(store.Own); left < 10 {
		t.Errorf("%d backups stay within a day of the smaller number, want all of them", left)
	}
	p.stop(t)
	dayLater(t, vars)
	p = start(t, vars).back(t)
	p.backUp(t)
	left := count(store.Own)
	if left > 4 { // with the nightly ones
		t.Errorf("%d backups stay, want 2 by hand", left)
	}
	p.stop(t)
	if more(2); count(store.Own) > left {
		t.Errorf("after a restart %d backups stay, want %d as before", count(store.Own), left)
	}
	// Nobody can sign in to take the smaller number back, so all stay.
	if err := os.WriteFile(filepath.Join(data, "sqlite-live", "accounts.db"), []byte("no database"), 0o600); err != nil {
		t.Fatal(err)
	}
	was[store.Own] = count(store.Own)
	if more(3); count(store.Own) < was[store.Own]+3 {
		t.Errorf("with damaged accounts %d backups stay of %d", count(store.Own), was[store.Own]+3)
	}
}

// storeSays runs a command of the store over the closed forge-scout of vars, and answers what it prints.
func storeSays(t *testing.T, vars map[string]string, args ...string) string {
	t.Helper()
	c, _, said := newProc(vars, append([]string{"store"}, args...)...)
	if code := run(t.Context(), c); code != 0 {
		t.Fatalf("store %v = %d: %s%s", args, code, c.stdout, said)
	}
	return fmt.Sprint(c.stdout)
}

// askedFor are the two files of the one backup in list that somebody asked for: the first start
// made one too.
func askedFor(t *testing.T, list string) (names []string) {
	t.Helper()
	for line := range strings.Lines(list) {
		if words := strings.Fields(line); len(words) > 0 && words[len(words)-1] == "by_hand" {
			names = append(names, words[0])
		}
	}
	if len(names) != 2 {
		t.Fatalf("the backups that somebody asked for are %v in\n%s", names, list)
	}
	return names
}

// TestTheCommandsBringABackupBack does it all on the server, as on a day on which forge-scout does
// not start: a backup, its way back, and the way back from that.
func TestTheCommandsBringABackupBack(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	_, web := hub(t, "me", 1)
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	before := p.connection(t, "home").Name
	var at struct{ Tag string }
	p.do(t, http.MethodGet, "/settings/backups", nil, &at)
	if a := p.do(t, http.MethodPut, "/settings/backups", m{"value": m{"hour": 2, "nightly": 7, "by_hand": 29, "by_key": 3}}, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
		t.Fatalf("the setting = %d %s", a.status, a.body)
	}
	p.stop(t)
	storeSays(t, vars, "backup")
	is := func(when, name string) {
		t.Helper()
		p = start(t, vars).back(t)
		if c := p.connection(t, "home"); c.Name != name || c.Token != "set" {
			t.Errorf("%s the connection = %+v, want it as %q with its token", when, c, name)
		}
	}
	is("after the backup", before)
	renamed(t, p, "later")
	// One that the backup does not know.
	_, lab := hub(t, "me", 1)
	if a := p.connect(t, "lab", lab, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect the lab = %d %s", a.status, a.body)
	}
	p.stop(t)
	if said := storeSays(t, vars, append([]string{"restore"}, askedFor(t, storeSays(t, vars, "backups"))...)...); !strings.Contains(said, `"by_hand":29`) || !strings.Contains(said, "second_factor") {
		t.Errorf("the restore ends with %s, want the settings that count now", said)
	}
	is("after the restore", before)
	p.stop(t)
	storeSays(t, vars, "back")
	is("after the way back", "later")
	if c := p.connection(t, "lab"); c.Token != "set" {
		t.Errorf("the connection that the backup did not know = %+v after the way back, want its token", c)
	}
}

// TestANewServerIsSetUpFromABackup does what docs/backups.md says: it takes a backup to a
// server that nobody has set up, with the commands, and the person of then sets it up.
func TestANewServerIsSetUpFromABackup(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]bool{"new": false, "used": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setUpFromABackup(t, before)
		})
	}
}

func setUpFromABackup(t *testing.T, before bool) {
	t.Helper()
	old := local(t.TempDir())
	p := signedIn(t, old)
	_, web := hub(t, "me", 1)
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	p.invite(t, "ben@example.org", "view")
	p.backUp(t)
	p.stop(t)

	from := "--from=" + filepath.Join(old["DATA_DIR"], "backups")
	vars := local(t.TempDir())
	if before {
		start(t, vars).stop(t)
	}
	storeSays(t, vars, append([]string{"restore", from}, askedFor(t, storeSays(t, vars, "backups", from))...)...)

	d := start(t, vars)
	if a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/setup/password", signIn, page); a.status/100 == 2 {
		t.Fatalf("anybody sets it up: %d %s", a.status, a.body)
	}
	// The nightly backups go on, also when nobody opens the page for weeks.
	for deadline := time.Now().Add(20 * time.Second); !before; time.Sleep(20 * time.Millisecond) {
		if line, ok := d.logs.find("backup.made"); ok && line["why"] == "nightly" {
			break
		}
		if time.Now().After(deadline) {
			t.Error("no nightly backup is made before somebody has signed in after the restore")
			break
		}
	}
	code, secret, said := admin(t, vars, "setup-token")
	if code != 0 || secret == "" {
		t.Fatalf("the code of the setup = %d, %s", code, said)
	}
	p = d.setUp(t, secret)
	if c := p.connection(t, "home"); c.WebURL != web || c.Token != "missing" || c.Whose != "mine" {
		t.Errorf("the connection = %+v, want it theirs and without a token", c)
	}
	var users []struct {
		Username string
		Enabled  bool
	}
	if p.do(t, http.MethodGet, "/auth/users", nil, &users); len(users) != 2 || !slices.ContainsFunc(users, func(u struct {
		Username string
		Enabled  bool
	},
	) bool {
		return u.Username == "ben@example.org" && !u.Enabled
	}) {
		t.Errorf("the people = %+v, want ben too, switched off", users)
	}
}
