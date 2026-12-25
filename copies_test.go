package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/app"
	"github.com/cplieger/go/process/command"
	"github.com/cplieger/go/process/job"
)

// do runs a job to its end.
func (w *world) do(t *testing.T, kind, target string) job.Job {
	t.Helper()
	var j job.Job
	err := os.ErrDeadlineExceeded
	for range 200 { // the one of the app's start may be saving
		if j, _, err = w.scout.runner.Start(t.Context(), kind, target, "ann", nil); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err == nil {
		j, err = w.scout.runner.Wait(t.Context(), j.ID)
	}
	if err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	return j
}

// newest is the name of the newest copy.
func (w *world) newest(t *testing.T) string {
	t.Helper()
	var all struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(w.call(t, "GET", "/api/copies", nil).body), &all); err != nil || len(all.Items) == 0 {
		t.Fatalf("the copies = %+v, %v", all, err)
	}
	return all.Items[0].Name
}

// connected to a GitLab, read and counted.
func withGitLab(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	e := gitLab(t)
	e.repo(1, "ann/app")
	e.pull(1, "ann/app", 1, "good", "success", true)
	w.other = map[string]*elsewhere{"https://code.example": e}
	connected(t, w.call(t, "POST", "/api/sites", app.SiteConnect{Server: "https://code.example", Key: "a-token"}))
	w.mustRead(t, 1)
	if j := w.do(t, "count_day", ""); j.State != job.Done {
		t.Fatalf("the count = %+v", j)
	}
	return w
}

// TestAnotherMachine holds that a copy is enough: on a machine with nothing
// but the copy the app reads the sites again, and has its numbers. Nobody can
// sign in there before they are woken.
func TestAnotherMachine(t *testing.T) {
	w := withGitLab(t)
	if a := w.call(t, "POST", "/api/people", map[string]any{"name": "ann", "admin": true}); a.status/100 != 2 {
		t.Fatalf("people.add = %d %s", a.status, a.body)
	}
	if j := w.do(t, "copy", ""); j.State != job.Done {
		t.Fatalf("the copy = %+v\n%s", j, w.log.text())
	}
	name := w.newest(t)
	w.stop()

	old := w.set.copies
	w.set = testSettings(t)
	w.set.copies = old
	w.log = &safeLog{}
	for _, what := range []string{"restore", "restore-accounts"} {
		var out, bad bytes.Buffer
		if code := command.Run(t.Context(), command.Env{In: strings.NewReader(""), Out: &out, Err: &bad, Describe: description, Socket: w.set.socket(), Stopped: stoppedCommands(w.set)}, []string{what, name}); code != 0 {
			t.Fatalf("%s = %d\n%s%s", what, code, out.String(), bad.String())
		}
	}
	key, err := openKey(w.set.data)
	if err != nil {
		t.Fatal(err)
	}
	w.seal = key.Sealer()
	w.start(t)
	w.mustRead(t, 1)
	w.expect(t, "on another machine", "good: ready")
	if days := get[app.NumbersList](t, w, "/api/numbers").Items; len(days) == 0 || days[len(days)-1].PullRequests != 1 {
		t.Errorf("the numbers = %+v", days)
	}
	if strings.Contains(w.log.text(), "a-token") {
		t.Error("the log holds the key")
	}
	if a := w.call(t, "GET", "/api/people", nil); !strings.Contains(a.body, `"asleep":true`) || strings.Contains(a.body, `"asleep":false`) {
		t.Errorf("somebody can sign in with what the copy holds: %s", a.body)
	}
	raw, err := os.ReadFile(w.set.file(appFile))
	if err != nil || bytes.Contains(raw, []byte("open:a-token")) {
		t.Errorf("the key lies open in the app's own file (%v)", err)
	}
}

// TestBack holds that a call brings a copy back: the app ends, and goes on
// with the copy's data.
func TestBack(t *testing.T) {
	w := withGitLab(t)
	w.do(t, "copy", "")
	name := w.newest(t)
	if a := w.call(t, "DELETE", "/api/sites/1", nil); a.status != http.StatusNoContent {
		t.Fatalf("remove = %d", a.status)
	}
	ended := make(chan struct{})
	w.scout.restart = func() { close(ended) }
	if a := w.call(t, "POST", "/api/copies/"+name+"/restore", nil); a.status != http.StatusOK {
		t.Fatalf("restore = %d %s", a.status, a.body)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the app does not end")
	}
	w.stop()
	w.start(t)
	w.mustRead(t, 1)
	w.expect(t, "after the restore", "good: ready")
	if a := w.call(t, "GET", "/api/copies", nil); !strings.Contains(a.body, `"last_restore"`) || !strings.Contains(a.body, name) {
		t.Errorf("the copies do not say what was restored: %s", a.body)
	}
}

// TestACopyThatFails holds that it does not fail in silence.
func TestACopyThatFails(t *testing.T) {
	w := newWorld(t)
	w.do(t, "copy", "")
	if got := w.problems(t); len(got) != 0 {
		t.Fatalf("the problems = %q", got)
	}
	w.stop()
	good := w.set.copies
	w.set.copies = filepath.Join(t.TempDir(), "a file")
	if err := os.WriteFile(w.set.copies, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.start(t)
	if j := w.do(t, "copy", ""); j.State == job.Done {
		t.Fatalf("a copy into a file = %+v", j)
	}
	if got := w.problems(t); !slices.Equal(got, []string{"copy_failed "}) {
		t.Errorf("the problems = %q", got)
	}
	w.stop()
	w.set.copies = good
	w.start(t)
	w.do(t, "copy", "")
	if got := w.problems(t); len(got) != 0 {
		t.Errorf("after a good one the problems = %q", got)
	}
}

// TestALostKeyFile holds that a copy also helps when only the key file is gone.
func TestALostKeyFile(t *testing.T) {
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, appFile), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openKey(data); err == nil {
		t.Fatal("the app made a new key beside old data")
	}
	log := &safeLog{}
	key, err := keyForRestore(data, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.text(), "restore-accounts") {
		t.Errorf("nobody says that the other file needs the lost key: %q", log.text())
	}
	log = &safeLog{}
	again, err := keyForRestore(data, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil || again.ID() != key.ID() || log.text() != "" {
		t.Errorf("the second file of the copy gets another key: %v, %q", err, log.text())
	}
}
