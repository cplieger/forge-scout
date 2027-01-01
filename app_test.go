package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/access/account"
	"github.com/cplieger/access/totp"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/settings"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// The person of these tests.
const signIn = `{"username":"kim@example.org","password":"a long enough passphrase"}`

// page is what a browser sends with a write from forge-scout's own page.
var page = http.Header{"Sec-Fetch-Site": {"same-origin"}}

// cookie is header with the session a answered.
func cookie(t *testing.T, a *answer, header http.Header) http.Header {
	t.Helper()
	h := header.Clone()
	if h == nil {
		h = http.Header{}
	}
	for _, c := range (&http.Response{Header: a.header}).Cookies() {
		if strings.HasSuffix(c.Name, "forge_scout_session") {
			h.Set("Cookie", c.Name+"="+c.Value)
			return h
		}
	}
	t.Fatalf("%d %s sets no session: %v", a.status, a.body, a.header["Set-Cookie"])
	return nil
}

// TestAPersonSetsForgeScoutUp goes from an empty folder to a person who is
// signed in, over a restart.
func TestAPersonSetsForgeScoutUp(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	d := start(t, local(data))
	auth := func() string { return "https://" + d.https + "/api/auth" }

	if a := d.call(t, http.MethodGet, auth()+"/state", "", nil); a.status != http.StatusOK || !strings.Contains(a.body, `"setup_required":true`) {
		t.Fatalf("the state of an empty app = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodPost, auth()+"/setup/password", signIn, http.Header{"Sec-Fetch-Site": {"cross-site"}, "Cookie": {"__Host-forge_scout_session=x"}}); a.status != http.StatusForbidden || a.code(t) != "cross_origin_refused" {
		t.Errorf("a setup from another site's page = %d %s", a.status, a.body)
	}
	made := d.setUp(t, "").header
	if a := d.call(t, http.MethodGet, auth()+"/me", "", made); a.status != http.StatusOK || !strings.Contains(a.body, "kim@example.org") {
		t.Errorf("me after the setup = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodGet, auth()+"/me", "", nil); a.status != http.StatusUnauthorized {
		t.Errorf("me without a session = %d %s, want 401", a.status, a.body)
	}
	if a := d.call(t, http.MethodGet, "http://"+d.plain+"/api/auth/me", "", made); a.status != http.StatusForbidden || a.code(t) != "auth_https_required" {
		t.Errorf("a session over plain HTTP = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodGet, "http://"+d.plain+"/", "", nil); a.status != http.StatusPermanentRedirect || a.header.Get("Location") != "https://"+d.https+"/" {
		t.Errorf("the plain port = %d to %q, want the HTTPS port", a.status, a.header.Get("Location"))
	}
	if code := d.stop(t); code != 0 {
		t.Fatalf("the end = %d, want 0:\n%s", code, d.logs)
	}

	d = start(t, local(data))
	if a := d.call(t, http.MethodGet, auth()+"/me", "", made); a.status != http.StatusOK {
		t.Errorf("me after a restart = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodPost, auth()+"/login/password", signIn, page); a.status/100 != 2 || !strings.Contains(a.body, `"ticket"`) {
		t.Errorf("the sign-in after a restart = %d %s, want the authenticator app asked for", a.status, a.body)
	}
	if strings.Contains(d.logs.String(), "passphrase") {
		t.Error("the log has the password")
	}
}

func TestTheHealthPort(t *testing.T) {
	t.Parallel()
	d := start(t, local(t.TempDir()))
	for path, want := range map[string]string{
		"/healthz": `"ok"`, "/readyz": `"ok"`, "/metrics": `forge_scout_condition{code="store_unavailable",id="accounts"} 0`,
	} {
		if a := d.call(t, http.MethodGet, "http://"+d.ops+path, "", nil); a.status != http.StatusOK || !strings.Contains(a.body, want) {
			t.Errorf("%s = %d %s, want %s in it", path, a.status, a.body, want)
		}
	}
	if a := d.call(t, http.MethodGet, "http://"+d.ops+"/api/auth/state", "", nil); a.status != http.StatusNotFound {
		t.Errorf("the API on the health port = %d, want 404", a.status)
	}
	p, _, stderr := newProc(map[string]string{"OPS_LISTEN_ADDR": d.ops}, "health")
	if code := run(t.Context(), p); code != 0 {
		t.Errorf("health = %d, want 0; stderr %q", code, stderr)
	}
}

// TestAMissingFileIsNotMadeAnew takes one of the two files away. A new and empty one would have
// anybody set forge-scout up, over what belongs to others.
func TestAMissingFileIsNotMadeAnew(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"accounts", "forge-scout"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			data := t.TempDir()
			signedIn(t, local(data)).stop(t)
			live := filepath.Join(data, "sqlite-live", file+".db")
			for _, end := range []string{"", "-wal", "-shm"} {
				if err := os.Remove(live + end); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
			d := start(t, local(data))
			if a := d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, file+".db does not open") {
				t.Errorf("/healthz = %d %s", a.status, a.body)
			}
			if a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/setup/password", signIn, page); a.status/100 == 2 {
				t.Errorf("anybody sets it up: %d %s", a.status, a.body)
			}
			d.stop(t)
			if _, err := os.Stat(live); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the file is there again: %v", err)
			}
		})
	}
}

// TestADamagedFileIsNamed damages each file in turn: forge-scout starts, says
// which, and serves nothing from the other.
func TestADamagedFileIsNamed(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"accounts", "forge-scout"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			data := t.TempDir()
			start(t, local(data)).stop(t)
			kept := []byte("not a database")
			path := filepath.Join(data, "sqlite-live", file+".db")
			if err := os.WriteFile(path, kept, 0o600); err != nil {
				t.Fatal(err)
			}
			d := start(t, local(data))
			if line, ok := d.logs.find("store.file.open_failed"); !ok || line["file"] != file || !strings.Contains(fmt.Sprint(line["detail"]), "docker compose run --rm forge-scout store ") {
				t.Errorf("the log says %v, want the file %s", line, file)
			}
			if a := d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, file+".db does not open") {
				t.Errorf("/healthz = %d %s", a.status, a.body)
			}
			if a := d.call(t, http.MethodGet, "http://"+d.ops+"/metrics", "", nil); !strings.Contains(a.body, `forge_scout_condition{code="store_unavailable",id="`+file+`"} 1`) {
				t.Error("/metrics does not name the file")
			}
			if a := d.call(t, http.MethodGet, "https://"+d.https+"/", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, "DATA_DIR") {
				t.Errorf("a browser gets %d %s, want a page that names the setting", a.status, a.body)
			}
			// People still sign in while the app's own file is damaged.
			state, code := http.StatusServiceUnavailable, "accounts_unavailable"
			if file == "forge-scout" {
				state, code = http.StatusOK, "store_unavailable"
			}
			if a := d.call(t, http.MethodGet, "https://"+d.https+"/api/auth/state", "", nil); a.status != state {
				t.Errorf("the state of the sign-in = %d %s, want %d", a.status, a.body, state)
			}
			if a := d.call(t, http.MethodGet, "https://"+d.https+"/api/pulls", "", nil); a.status != http.StatusServiceUnavailable || a.code(t) != code {
				t.Errorf("a call of the app's own = %d %s, want %s", a.status, a.body, code)
			}
			d.stop(t)
			if now, err := os.ReadFile(path); err != nil || string(now) != string(kept) {
				t.Errorf("the damaged file is changed: %q, %v", now, err)
			}
		})
	}
}

// TestAFileThatLostTrackEndsForgeScout has a save end so that nobody knows whether it
// is stored. The next start finds the file whole.
func TestAFileThatLostTrackEndsForgeScout(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"accounts", "forge-scout"} {
		data := t.TempDir()
		p, _, _ := newProc(local(data))
		a, err := open(t.Context(), p)
		if err != nil {
			t.Fatal(err)
		}
		db := map[string]*sqlitestore.DB{"accounts": a.files.Accounts, "forge-scout": a.files.Own}[file]
		ended := make(chan error, 1)
		go func() { ended <- a.run(t.Context()) }()
		storetest.LoseTrack(t, db, storetest.Lost)
		if err := db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.ExecContext(ctx, "create table trial(x integer) strict")
			return err
		}); !errors.Is(err, sqlitestore.ErrUnknown) {
			t.Fatalf("the save = %v", err)
		}
		select {
		case err := <-ended:
			if !errors.Is(err, errLost) {
				t.Errorf("%s: forge-scout ended with %v", file, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: forge-scout goes on", file)
		}
		start(t, local(data)).stop(t)
	}
}

// TestAnEmptyAppAsksForNoCodeAtHome waits before it is set up: a backup of nothing would
// have it ask.
func TestAnEmptyAppAsksForNoCodeAtHome(t *testing.T) {
	t.Parallel()
	d := start(t, local(t.TempDir()))
	time.Sleep(3 * time.Second)
	p := d.setUp(t, "")
	for deadline := time.Now().Add(20 * time.Second); len(p.runs(t)) == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the first night makes no backup once somebody has set it up")
		}
	}
}

// TestDamagedAccountsAreTold damages the last page of the accounts, which the start does
// not look at.
func TestDamagedAccountsAreTold(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	start(t, local(data)).stop(t)
	path := filepath.Join(data, "sqlite-live", "accounts.db")
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(whole[:len(whole)-4096], strings.Repeat("junk", 1024)...), 0o600); err != nil {
		t.Fatal(err)
	}
	d := start(t, local(data))
	const told = `forge_scout_condition{code="store_damaged",id="accounts"} 1`
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(d.call(t, http.MethodGet, "http://"+d.ops+"/metrics", "", nil).body, told); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("nobody is told")
		}
	}
	if line, ok := d.logs.find("sqlitestore.damage.found"); !ok || line["file"] != "accounts" {
		t.Errorf("the log says %v", line)
	}
	// So no backup goes meanwhile.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if line, ok := d.logs.find("store.file.unread"); ok && line["file"] == "accounts" && line["look"] == "check" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the accounts count as readable")
		}
	}
}

// TestAFaultIsToldOnce looks at two files, again and again.
func TestAFaultIsToldOnce(t *testing.T) {
	var log bytes.Buffer
	var f faults
	logger, bad := slog.New(slog.NewTextHandler(&log, nil)), errors.New("bad")
	for i, step := range []struct {
		file, look string
		err        error
		want       bool
		lines      int
	}{
		{"a", "read", nil, false, 0},
		{"a", "read", bad, true, 1},
		{"a", "read", bad, true, 1},
		{"b", "read", nil, false, 1},
		{"a", "check", bad, true, 2},
		{"a", "read", nil, true, 2},
		{"a", "check", nil, false, 2},
		{"a", "read", bad, true, 3},
	} {
		if got := f.told(logger, step.file, step.look, step.err); got != step.want || f.at(step.file) != step.want || strings.Count(log.String(), "\n") != step.lines {
			t.Errorf("step %d = %v with the log %q, want %v and %d lines", i, got, log.String(), step.want, step.lines)
		}
	}
}

// TestACheckWhileTheFolderIsAway reads the files whole while their folder is away, and has
// nothing left of that once it is back.
func TestACheckWhileTheFolderIsAway(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p, _, _ := newProc(vars)
	ctx, stop := context.WithCancel(t.Context())
	a, err := open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(vars["DATA_DIR"], "sqlite-live")
	if err := os.Rename(live, live+".away"); err != nil {
		t.Fatal(err)
	}
	for name, db := range a.stores() {
		if !a.whole(ctx, name, db) {
			t.Errorf("%s has been read whole without its folder", name)
		}
	}
	all, _, err := a.watch.All(ctx)
	for name := range a.stores() {
		if !slices.ContainsFunc(all, func(c health.Condition) bool { return c.Code == "store_gone" && c.ID == name }) {
			t.Errorf("without the folder %+v, %v, want store_gone for %s", all, err, name)
		}
	}
	if err := os.Rename(live+".away", live); err != nil {
		t.Fatal(err)
	}
	if all, _, err := a.watch.All(ctx); err != nil || len(all) != 0 {
		t.Errorf("with the folder back %+v, %v, want nothing wrong", all, err)
	}
	stop()
	if err := a.run(ctx); err != nil {
		t.Error(err)
	}
}

// TestAFileThatCannotBeReadIsNamed has the disk fail while forge-scout runs.
func TestAFileThatCannotBeReadIsNamed(t *testing.T) {
	t.Parallel()
	p, _, _ := newProc(local(t.TempDir()))
	ctx, stop := context.WithCancel(t.Context())
	a, err := open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- a.run(ctx) }()
	if state, err := a.own.State(ctx); err != nil || state.MaxBytes != 512<<20 {
		t.Errorf("the store may have %d bytes, %v, want the 512 MiB of the settings", state.MaxBytes, err)
	}
	if kept := a.own.History(); kept != 90*24*time.Hour {
		t.Errorf("the statistics are kept for %v, want the 90 days of the settings", kept)
	}
	for name, db := range a.stores() {
		undo := storetest.FailReads(t, db, errors.New("the disk is gone"))
		all, things, err := a.watch.All(t.Context())
		if err != nil || len(all) != 1 || all[0].Code != "store_unavailable" || all[0].ID != name || len(things["store_file"]) != 2 {
			t.Errorf("without %s what is wrong = %+v, %v, %v", name, all, things, err)
		}
		if keeps := a.keepAll(); keeps != (name == store.Accounts) {
			t.Errorf("without %s every backup stays: %v, want that while nobody can sign in", name, keeps)
		}
		undo()
		if all, _, err := a.watch.All(t.Context()); err != nil || len(all) != 0 || a.keepAll() {
			t.Errorf("afterwards %+v, %v, and every backup stays: %v", all, err, a.keepAll())
		}
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("the end = %v", err)
	}
}

func TestAStartThatIsRefused(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = taken.Close() })
	for name, tc := range map[string]struct {
		vars map[string]string
		want string
	}{
		"a relative folder":      {map[string]string{"DATA_DIR": "data"}, "DATA_DIR"},
		"a relative socket":      {map[string]string{"ADMIN_SOCKET": "admin.sock"}, "ADMIN_SOCKET"},
		"no folder":              {map[string]string{"DATA_DIR": "/nonexistent-forge-scout"}, "DATA_DIR"},
		"a file for a folder":    {map[string]string{"DATA_DIR": file}, "DATA_DIR"},
		"a relative key":         {map[string]string{"KEY_PATH": "made-up-secret"}, "KEY_PATH"},
		"three mistakes at once": {map[string]string{"DATA_DIR": "/nonexistent-forge-scout", "KEY_PATH": "key", "PLAIN_LISTEN_ADDR": "127.0.0.1:17466", "OPS_LISTEN_ADDR": "127.0.0.1:17466"}, "DATA_DIR KEY_PATH PLAIN_LISTEN_ADDR"},
		"two ports that are one": {map[string]string{"PLAIN_LISTEN_ADDR": "127.0.0.1:17466", "OPS_LISTEN_ADDR": "127.0.0.1:17466"}, "OPS_LISTEN_ADDR"},
		"HTTPS port taken":       {map[string]string{"LISTEN_ADDR": taken.Addr().String()}, "LISTEN_ADDR"},
		"plain port taken":       {map[string]string{"PLAIN_LISTEN_ADDR": taken.Addr().String()}, "PLAIN_LISTEN_ADDR"},
		"health port taken":      {map[string]string{"OPS_LISTEN_ADDR": taken.Addr().String()}, "OPS_LISTEN_ADDR"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := t.TempDir()
			vars := local(data)
			maps.Copy(vars, tc.vars)
			p, logs, _ := newProc(vars)
			if code := run(t.Context(), p); code != 1 {
				t.Errorf("run = %d, want 1", code)
			}
			line, ok := logs.find("app.server.start_failed")
			text, _ := line["error"].(string)
			if strings.Contains(fmt.Sprint(line), "made-up-secret") {
				t.Errorf("the log says %v, want nothing of a value that is no path", line)
			}
			if n := strings.Count(text, ": begin it with /"); n > 1 {
				t.Errorf("the log says %q, want nothing of what is not set", text)
			}
			for want := range strings.FieldsSeq(tc.want) {
				if !ok || !strings.Contains(text, want) {
					t.Errorf("the log says %v, want %s named", line, want)
				}
			}
			// Nothing is left running: a start with good variables works.
			start(t, local(data)).stop(t)
		})
	}
}

// TestAMissingKeyIsWaitedFor takes the key file away, as a disk that is late does, and puts
// it back: nothing is lost by the start in between.
func TestAMissingKeyIsWaitedFor(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	p := signedIn(t, local(data))
	_, web := hub(t, "me", 1)
	if a := p.connect(t, "home", web, token); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	header := p.header
	p.stop(t)
	key := filepath.Join(data, "keys", "forge-scout.key")
	if err := os.Rename(key, key+".away"); err != nil {
		t.Fatal(err)
	}
	d := start(t, local(data))
	if line, _ := d.logs.find("store.key.wrong"); line["code"] != "key_file_missing" || line["path"] != "keys/forge-scout.key" || line["sealed"] != float64(1) {
		t.Errorf("the log says %v, want the path and one secret", line)
	}
	if a := d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil); a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, `"key_file_missing: `) {
		t.Errorf("/healthz = %d %s", a.status, a.body)
	}
	if a := d.call(t, http.MethodGet, "http://"+d.ops+"/metrics", "", nil); !strings.Contains(a.body, `forge_scout_condition{code="key_file_missing",id=""} 1`) || !strings.Contains(a.body, `forge_scout_errors_logged_total{event="store.key.wrong"} 1`) {
		t.Error("/metrics does not tell of the key file")
	}
	// Somebody is still signed in, sees what is stored and what is wrong, and loses nothing.
	p = &person{daemon: d, header: header}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		c := p.connection(t, "home")
		if c.Token == "missing" && c.Reading.Reason == "token_unreadable" && c.Reading.State == "failing" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the connection = %+v, want its token unreadable and tried again", c)
		}
	}
	var is struct{ Conditions []struct{ Code string } }
	if a := p.do(t, http.MethodGet, "/status", nil, &is); a.status != http.StatusOK || !slices.ContainsFunc(is.Conditions, func(c struct{ Code string }) bool { return c.Code == "key_file_missing" }) || strings.Contains(a.body, "connection_token_lost") {
		t.Errorf("the status = %d %s, want the key file and not each token", a.status, a.body)
	}
	if a := p.connect(t, "work", web, token); a.status != http.StatusServiceUnavailable || a.code(t) != "key_file_missing" {
		t.Errorf("another connection = %d %s", a.status, a.body)
	}
	p.stop(t)
	if _, err := os.Stat(key); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a new key lies in the place of the old one: %v", err)
	}
	if err := os.Rename(key+".away", key); err != nil {
		t.Fatal(err)
	}
	p = &person{daemon: start(t, local(data)), header: header}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		c := p.connection(t, "home")
		if c.Token == "set" && c.Reading.State == "current" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("with the key back the connection = %+v, want it read", c)
		}
	}
}

// TestAKeyIsMadeOnlyWhereNothingNeedsTheOldOne has somebody with an authenticator app and
// somebody without one lose the key file. Neither has connected a site.
func TestAKeyIsMadeOnlyWhereNothingNeedsTheOldOne(t *testing.T) {
	t.Parallel()
	for name, sealed := range map[string]int{"without an authenticator app": 0, "with one": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := t.TempDir()
			signedIn(t, local(data)).stop(t)
			if sealed > 0 {
				withAuthenticator(t, data)
			}
			key := filepath.Join(data, "keys", "forge-scout.key")
			if err := os.Remove(key); err != nil {
				t.Fatal(err)
			}
			d := start(t, local(data))
			line, missed := d.logs.find("store.key.wrong")
			if missed != (sealed > 0) || missed && (line["code"] != "key_file_missing" || line["sealed"] != float64(sealed)) {
				t.Errorf("the log says %v, want the key missed for %d secrets", line, sealed)
			}
			if _, err := os.Stat(key); (err == nil) == missed {
				t.Errorf("the key file then: %v", err)
			}
			// With the password alone nobody comes in who has an authenticator app.
			a := d.call(t, http.MethodPost, "https://"+d.https+"/api/auth/login/password", signIn, page)
			if in := a.header["Set-Cookie"] != nil; a.status != http.StatusOK || in == missed || strings.Contains(a.body, `"next":"second_factor"`) != missed {
				t.Errorf("a sign-in with the password = %d %s %v", a.status, a.body, a.header["Set-Cookie"])
			}
		})
	}
}

// withAuthenticator gives the first person of the closed forge-scout over data the sealed
// secret of an authenticator app.
func withAuthenticator(t *testing.T, data string) {
	t.Helper()
	chosen, err := settings.New()
	if err != nil {
		t.Fatal(err)
	}
	signIn, _, err := accounts.SignIn(&accounts.WayIn{})
	if err != nil {
		t.Fatal(err)
	}
	files, err := store.Open(t.Context(), &store.Config{Data: data, Version: version, Logger: slog.New(slog.DiscardHandler), Settings: chosen.All(), People: []sqlitestore.Part{signIn.Part()}})
	if err != nil {
		t.Fatal(err)
	}
	err = accessdb.New(files.Accounts).Update(t.Context(), func(tx account.Tx) error {
		people, err := tx.ListUsers(t.Context())
		if err != nil {
			return err
		}
		return tx.SetTOTP(t.Context(), access.TOTP{UserID: people[0].ID, Sealed: "sealed", CreatedAt: time.Now()})
	})
	if err = errors.Join(err, files.Close(t.Context())); err != nil {
		t.Fatal(err)
	}
}

// TestAMissingKeyMakesNoSignInEasier has the key file away: a password alone lets nobody in
// whose authenticator app it sealed, and the command on the server says that the file has to
// come back first.
func TestAMissingKeyMakesNoSignInEasier(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	vars := local(data)
	start(t, vars).setUp(t, "").stop(t)
	if err := os.Remove(filepath.Join(data, "keys", "forge-scout.key")); err != nil {
		t.Fatal(err)
	}
	p := &person{daemon: start(t, vars), header: page.Clone()}
	var next struct{ Pending struct{ Next string } }
	if a := p.do(t, http.MethodPost, "/auth/login/password", m{"username": "kim@example.org", "password": "a long enough passphrase"}, &next); next.Pending.Next != "second_factor" || a.header["Set-Cookie"] != nil {
		t.Errorf("a sign-in with the password alone = %d %s", a.status, a.body)
	}
	if code, _, said := admin(t, vars, "temporary-password", "kim@example.org", "--reset-second-factor"); code != 1 || !strings.Contains(said, "key file") {
		t.Errorf("a temporary password = %d %s, want the key file asked for", code, said)
	}
}

// TestANewKeyIsMadeOnTheServer has the key file lost for good, with a sealed token and somebody's
// authenticator app. The command makes a new one, and everything is there again but what the old
// key had sealed.
func TestANewKeyIsMadeOnTheServer(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	vars := local(data)
	p := start(t, vars).setUp(t, "")
	_, web := hub(t, "me", 1)
	if a := p.connect(t, "home", web, token); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	if code, _, said := admin(t, vars, "new-key"); code != 1 {
		t.Errorf("new-key beside a key file = %d %s, want it refused", code, said)
	}
	p.stop(t)
	recovery, keys := p.recovery, filepath.Join(data, "keys")
	if err := os.Remove(filepath.Join(keys, "forge-scout.key")); err != nil {
		t.Fatal(err)
	}
	p = &person{daemon: start(t, vars), header: page.Clone()}
	if err := errors.Join(os.Rename(keys, keys+".away"), os.WriteFile(keys, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if code, _, said := admin(t, vars, "new-key"); code != 1 {
		t.Errorf("new-key without a folder for it = %d %s", code, said)
	}
	if line, ok := p.logs.find("store.key.not_made"); !ok || line["path"] != "keys/forge-scout.key" || line["error"] == nil {
		t.Errorf("the log says %v, want why no key was made", line)
	}
	if err := errors.Join(os.Remove(keys), os.Rename(keys+".away", keys)); err != nil {
		t.Fatal(err)
	}
	if code, out, said := admin(t, vars, "new-key"); code != 0 || !strings.Contains(out+said, "2") {
		t.Fatalf("new-key = %d %s %s, want two values lost", code, out, said)
	}
	p.stop(t)
	p = &person{daemon: start(t, vars), header: page.Clone()}
	if a := p.call(t, http.MethodGet, "http://"+p.ops+"/healthz", "", nil); a.status != http.StatusOK {
		t.Errorf("/healthz with the new key = %d %s", a.status, a.body)
	}
	var next struct{ Pending struct{ Ticket, Next string } }
	p.do(t, http.MethodPost, "/auth/login/password", m{"username": "kim@example.org", "password": "a long enough passphrase"}, &next)
	if a := p.do(t, http.MethodPost, "/auth/login/recovery-code", m{"ticket": next.Pending.Ticket, "code": recovery}, &next); next.Pending.Next != "enrol" {
		t.Fatalf("the recovery code = %d %s", a.status, a.body)
	}
	p.enrol(t, next.Pending.Ticket)
	if code, _, said := admin(t, vars, "reset-second-factor", "kim@example.org"); code != 1 || !strings.Contains(said, "temporary-password") {
		t.Errorf("reset-second-factor for the only owner = %d %s, want the command named that helps", code, said)
	}
	code, once, said := admin(t, vars, "temporary-password", "kim@example.org", "--reset-second-factor", "--keep-keys")
	if code != 0 {
		t.Fatalf("temporary-password = %d %s", code, said)
	}
	p.do(t, http.MethodPost, "/auth/login/password", m{"username": "kim@example.org", "password": once}, &next)
	const another = "another passphrase, long enough"
	if a := p.do(t, http.MethodPost, "/auth/login/set-password", m{"ticket": next.Pending.Ticket, "password": another}, &next); next.Pending.Next != "enrol" {
		t.Fatalf("a new password = %d %s", a.status, a.body)
	}
	p.enrol(t, next.Pending.Ticket)
	if a := p.do(t, http.MethodPost, "/auth/login/password", m{"username": "kim@example.org", "password": another}, &next); next.Pending.Next != "second_factor" {
		t.Fatalf("the sign-in with it = %d %s", a.status, a.body)
	}
	p.comesIn(t, p.do(t, http.MethodPost, "/auth/login/code", m{"ticket": next.Pending.Ticket, "code": totp.Code(p.secret, totp.Step(time.Now())+1)}, nil))
	if a := p.connect(t, "home", web, token); a.status != http.StatusOK {
		t.Errorf("the connection gets a token again = %d %s", a.status, a.body)
	}
}

// TestAKeyFileThatIsNotTheRightOne puts another file in the place of the key: forge-scout says
// which one it needs, seals nothing and touches no file, and with the right one all is well again.
func TestAKeyFileThatIsNotTheRightOne(t *testing.T) {
	t.Parallel()
	for code, tc := range map[string]struct {
		put  func(t *testing.T, vars map[string]string, was []byte) []byte
		says string // the fact beside the path
	}{
		"key_file_unusable": {func(*testing.T, map[string]string, []byte) []byte { return nil }, `"damaged"`},
		"key_file_foreign": {func(t *testing.T, _ map[string]string, _ []byte) []byte {
			other := local(t.TempDir())
			start(t, other).stop(t)
			return keyOf(t, other)
		}, `"path"`},
		"key_file_older": {func(t *testing.T, vars map[string]string, was []byte) []byte {
			if err := os.Remove(filepath.Join(vars["DATA_DIR"], "keys", "forge-scout.key")); err != nil {
				t.Fatal(err)
			}
			d := start(t, vars)
			if code, _, said := admin(t, vars, "new-key"); code != 0 {
				t.Fatalf("new-key = %d %s", code, said)
			}
			d.stop(t)
			p := &person{daemon: start(t, vars), header: page.Clone()}
			p.stop(t)
			return was
		}, `"later_key_at"`},
	} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			vars := local(t.TempDir())
			p := signedIn(t, vars)
			_, web := hub(t, "me", 1)
			if a := p.connect(t, "home", web, token); a.status != http.StatusOK {
				t.Fatalf("connect = %d %s", a.status, a.body)
			}
			p.stop(t)
			wrong := tc.put(t, vars, keyOf(t, vars))
			right, path := keyOf(t, vars), filepath.Join(vars["DATA_DIR"], "keys", "forge-scout.key")
			if err := os.WriteFile(path, wrong, 0o600); err != nil {
				t.Fatal(err)
			}
			p.daemon = start(t, vars)
			if line, _ := p.logs.find("store.key.wrong"); line["code"] != code {
				t.Errorf("the log says %v, want %s", line, code)
			}
			healthy := p.call(t, http.MethodGet, "http://"+p.ops+"/healthz", "", nil)
			if healthy.status != http.StatusServiceUnavailable || !strings.Contains(healthy.body, `"`+code+`: `) {
				t.Errorf("/healthz = %d %s", healthy.status, healthy.body)
			}
			p = p.back(t)
			if a := p.do(t, http.MethodGet, "/status", nil, nil); a.status != http.StatusOK || !strings.Contains(a.body, `"code":"`+code+`"`) || !strings.Contains(a.body, tc.says) || strings.Contains(a.body, "connection_token_lost") {
				t.Errorf("the status = %d %s, want %s with %s", a.status, a.body, code, tc.says)
			}
			if a := p.connect(t, "work", web, token); a.status != http.StatusServiceUnavailable || a.code(t) != "key_file_missing" {
				t.Errorf("a new token = %d %s, want it refused", a.status, a.body)
			}
			p.stop(t)
			if now := keyOf(t, vars); !bytes.Equal(now, wrong) {
				t.Error("the file in the place of the key has changed")
			}
			if err := os.WriteFile(path, right, 0o600); err != nil {
				t.Fatal(err)
			}
			d := start(t, vars)
			if a := d.call(t, http.MethodGet, "http://"+d.ops+"/healthz", "", nil); a.status != http.StatusOK {
				t.Errorf("/healthz with the right one = %d %s", a.status, a.body)
			}
		})
	}
}

func keyOf(t *testing.T, vars map[string]string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(vars["DATA_DIR"], "keys", "forge-scout.key"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestOneForgeScoutForOneFolder(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	d := start(t, local(data))
	p, logs, _ := newProc(local(data))
	if code := run(t.Context(), p); code != 1 {
		t.Errorf("a second one = %d, want 1:\n%s", code, logs)
	}
	if a := d.call(t, http.MethodGet, "https://"+d.https+"/api/auth/state", "", nil); a.status != http.StatusOK {
		t.Errorf("the first one then = %d %s", a.status, a.body)
	}
}

func TestReadEnvDefaults(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	e, err := readEnv(func(k string) (string, bool) {
		if k == "DATA_DIR" {
			return data, true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if e.https.Addr != wantHTTPS || e.ops.Addr != wantOps || e.plain.Addr != wantPlain || e.keyPath != filepath.Join(data, "keys", "forge-scout.key") {
		t.Errorf("readEnv = %+v, want the defaults", e)
	}
	if _, err := os.Stat(filepath.Dir(e.keyPath)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("reading the environment makes the folder of the key: %v", err)
	}
}

// The ports of forge-scout's block: 29200 + 10 times its index, 4, in
// cplieger/ci's ports.yaml.
const (
	wantHTTPS = ":29240"
	wantOps   = ":29241"
	wantPlain = ":29242"
)

// TestTheSettingsReachTheReading gives each setting a value of its own.
func TestTheSettingsReachTheReading(t *testing.T) {
	c := choicesOf(&settings.Values{
		Reading: settings.Reading{EveryMinutes: 7, IdleDays: 9, ForksFindings: true, LeaveOutForks: true, Robots: settings.Texts{"Tidy"}, Branches: settings.Branches{{Branch: "next"}}},
	})
	if c.Every != 7*time.Minute || c.IdleAfter != 9*24*time.Hour || c.NoFindings("", &forge.Repo{Fork: true}, forge.FindingCode) || !c.Robot("tidy") || c.Robot("her") || !c.Unread("", &forge.Repo{Fork: true}) || c.Unread("", &forge.Repo{}) || !slices.Equal(c.Branches("me/app"), []string{"next"}) {
		t.Errorf("the reading gets %+v", c)
	}
}

// TestNothingOldGoesBeforeAYes starts over data whose settings nobody has confirmed, as after a
// restore: nothing of the history may go by them.
func TestNothingOldGoesBeforeAYes(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	kept := func(before string) time.Duration {
		t.Helper()
		p, _, _ := newProc(local(data))
		a, err := open(t.Context(), p)
		if err != nil {
			t.Fatal(err)
		}
		if before != "" {
			err = a.own.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, before)
				return err
			})
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if err := errors.Join(err, a.run(ctx)); err != nil {
			t.Fatal(err)
		}
		return a.own.History()
	}
	const quarter = 90 * 24 * time.Hour
	if d := kept("delete from settingsapi_confirmed"); d != quarter {
		t.Errorf("a new forge-scout keeps %v, want 90 days", d)
	}
	if d := kept(""); d < 100*quarter {
		t.Errorf("before a yes it keeps %v, want everything", d)
	}
}
