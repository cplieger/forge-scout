package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

func (w *world) problems(t *testing.T) []string {
	t.Helper()
	var list struct {
		Items []struct {
			Code string `json:"code"`
			ID   string `json:"id"`
		} `json:"items"`
	}
	w.get(t, "/api/problems", &list)
	out := []string{}
	for _, p := range list.Items {
		out = append(out, p.Code+" "+p.ID)
	}
	slices.Sort(out)
	return out
}

// TestWhatIsGoneGoes holds that an entry goes after two whole readings missed
// it, and that a reading that failed takes nothing away.
func TestWhatIsGoneGoes(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.pull("ann/app", 1, "stays")
	w.pull("ann/app", 2, "is merged")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "at first", "stays: ready", "is merged: ready")

	merged := w.hub.Pulls.Get("ann/app", 2)
	merged.State = "MERGED"
	w.hub.Pulls.Set("ann/app", &merged)
	w.mustRead(t, 1)
	w.expect(t, "missed once", "stays: ready", "is merged: ready")
	w.mustRead(t, 1)
	w.expect(t, "missed twice", "stays: ready")

	stays := w.hub.Pulls.Get("ann/app", 1)
	stays.State = "CLOSED"
	w.hub.Pulls.Set("ann/app", &stays)
	w.hub.AnswerDocument("PRMine", http.StatusBadGateway, "")
	for range 3 {
		if got := w.read(t, 1); got[0] != "failed unreachable" {
			t.Fatalf("a reading GitHub does not answer = %q\n%s", got, w.log.text())
		}
	}
	l := w.expect(t, "unreachable", "stays: ready")
	if !slices.Equal(l.Missing, []string{"ann: pulls"}) || l.AsOf == nil {
		t.Errorf("missing = %q, as_of %v", l.Missing, l.AsOf)
	}
	if got := w.problems(t); !slices.Equal(got, []string{"unreachable 1.pulls"}) {
		t.Errorf("the problems = %q", got)
	}
}

// TestARunStartedAgain holds that a failing workflow stops waiting once the
// same run passes, and goes on counting when the next one fails.
func TestARunStartedAgain(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.workflow("ann/app", "active")
	w.run("ann/app", 1, 1, 10*day, "failure")
	w.run("ann/app", 1, 2, 9*day, "failure")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	l := w.expect(t, "at first", "CI: main_fails")
	if f := l.Items[0].Failures; f.Count != 2 || !f.AtLeast {
		t.Errorf("nobody saw the first failure, yet it says %+v", f)
	}
	w.run("ann/app", 1, 2, 9*day, "success")
	w.mustRead(t, 1)
	w.expect(t, "the same run passed")
	w.run("ann/app", 1, 3, day, "", func(r *githubtest.WorkflowRun) { r.Status = "in_progress" })
	w.mustRead(t, 1)
	w.expect(t, "one still runs")
	w.run("ann/app", 1, 3, day, "failure")
	w.mustRead(t, 1)
	l = w.expect(t, "it failed", "CI: main_fails")
	if f := l.Items[0].Failures; f.Count != 1 || f.AtLeast {
		t.Errorf("the first failure after a good run = %+v", f)
	}
}

// TestAnAppNobodyInstalled holds that this is a state with a name, and ends by
// itself once the App is installed.
func TestAnAppNobodyInstalled(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.pull("ann/app", 1, "good")
	w.connect(t, ann, 11, false)
	if got := w.read(t, 1); !slices.Equal(got, []string{"failed not_installed", "failed not_installed"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	if got := w.problems(t); !slices.Equal(got, []string{"not_installed 1"}) {
		t.Errorf("the problems = %q", got)
	}
	if l := w.expect(t, "not installed"); l.AsOf != nil || !slices.Equal(l.Missing, []string{"ann: pulls", "ann: runs"}) {
		t.Errorf("as_of %v, missing %q", l.AsOf, l.Missing)
	}
	w.install(ann, 11)
	w.mustRead(t, 1)
	w.expect(t, "installed", "good: ready")
	if got := w.problems(t); len(got) != 0 {
		t.Errorf("the problems = %q", got)
	}
}

// TestOneRepositoryThatRefuses holds that the others are read all the same,
// and that the refused one is named.
func TestOneRepositoryThatRefuses(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.repo(ann, 2, "closed")
	for _, repo := range []string{"ann/app", "ann/closed"} {
		w.workflow(repo, "active")
	}
	w.run("ann/app", 1, 1, day, "failure")
	w.hub.Answer("GET /repos/ann/closed/actions/runs", http.StatusForbidden, nil, `{"message":"Resource not accessible by integration"}`)
	w.connect(t, ann, 11, true)
	if got := w.read(t, 1); !slices.Equal(got, []string{"done", "failed not_allowed"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	l := w.expect(t, "one refused", "CI: main_fails")
	if !slices.Equal(l.Missing, []string{"ann: runs"}) {
		t.Errorf("missing = %q", l.Missing)
	}
	if got := w.problems(t); !slices.Equal(got, []string{"not_allowed 1.runs"}) {
		t.Errorf("the problems = %q", got)
	}
}

// TestARefusedKey holds that nothing is asked again with it, that what was read
// stays, and that a new key brings the site back.
func TestARefusedKey(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.pull("ann/app", 1, "good")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)

	w.stop() // a restart, so that the key has to prove itself again
	w.hub.Answer("GET /app/installations", http.StatusUnauthorized, nil, `{"message":"A JSON web token could not be decoded"}`)
	w.start(t)
	if got := w.read(t, 1); !slices.Equal(got, []string{"failed key_refused", "failed key_refused"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	if l := w.expect(t, "refused", "good: ready"); l.AsOf == nil || len(l.Missing) != 2 {
		t.Errorf("as_of %v, missing %q", l.AsOf, l.Missing)
	}
	if got := w.problems(t); !slices.Equal(got, []string{"key_refused 1"}) {
		t.Errorf("the problems = %q", got)
	}
	if a := w.call(t, "PUT", "/api/sites/1/key", map[string]any{"key": "no key"}); a.status != http.StatusUnprocessableEntity {
		t.Errorf("a text that is no key = %d %s", a.status, a.body)
	}
	if a := w.call(t, "PUT", "/api/sites/1/key", map[string]any{"key": appKey()}); a.status != http.StatusNoContent {
		t.Errorf("a new key = %d %s", a.status, a.body)
	}
}

// TestOneAccountOnce holds that a second App of an account is refused and
// replaces nothing, and that a site can be removed with everything of it.
func TestOneAccountOnce(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.pull("ann/app", 1, "good")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)

	body, err := json.Marshal(map[string]any{"account": "ann", "app": "11", "key": appKey()})
	if err != nil {
		t.Fatal(err)
	}
	var made struct {
		ID string `json:"id"`
	}
	a := w.call(t, "POST", "/api/github-apps/bring", json.RawMessage(body))
	if err := json.Unmarshal([]byte(a.body), &made); err != nil || made.ID == "" {
		t.Fatalf("bring = %d %s", a.status, a.body)
	}
	if a := w.call(t, "POST", "/api/github-apps/waiting/"+url.PathEscape(made.ID)+"/accept", nil); a.status != http.StatusConflict || !strings.Contains(a.body, "site_taken") {
		t.Errorf("a second App of the account = %d %s", a.status, a.body)
	}
	w.expect(t, "after the refusal", "good: ready")

	if a := w.call(t, "DELETE", "/api/sites/1", nil); a.status != http.StatusNoContent {
		t.Fatalf("remove = %d %s", a.status, a.body)
	}
	w.expect(t, "removed")
	if a := w.call(t, "DELETE", "/api/sites/1", nil); a.status != http.StatusNotFound {
		t.Errorf("remove again = %d %s", a.status, a.body)
	}
	if a := w.call(t, "POST", "/api/github-apps/waiting/"+url.PathEscape(made.ID)+"/accept", nil); a.status != http.StatusOK {
		t.Errorf("accept after the removal = %d %s", a.status, a.body)
	}
	w.mustRead(t, 2)
	w.expect(t, "connected again", "good: ready")
}

// TestOnlyChosenRepositories holds that a public repository nobody chose for
// the App is not shown, though its key could read it.
func TestOnlyChosenRepositories(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.repo(ann, 2, "other")
	w.pull("ann/app", 1, "chosen")
	w.pull("ann/other", 2, "not chosen")
	w.hub.Apps.AddInstallation(&githubtest.Installation{ID: 1100, Account: ann, Permissions: holds, Selected: true, Repos: []int64{1}})
	w.connect(t, ann, 11, false)
	w.mustRead(t, 1)
	w.expect(t, "one chosen", "chosen: ready")
}
