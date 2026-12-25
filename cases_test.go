package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/app"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/connect"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/parts/problems"
)

// age changes the stored repositories, as time would.
func (w *world) age(t *testing.T, change func(*store.Repository)) {
	t.Helper()
	err := w.scout.db.Update(t.Context(), func(tx *bolttable.Tx) error {
		repos, err := store.All(tx.Read(), store.Repositories, bolttable.Range{})
		for id := range repos {
			repo := repos[id]
			change(&repo)
			err = errors.Join(err, store.Repositories.Put(tx, id, &repo))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (w *world) problems(t *testing.T) []string {
	t.Helper()
	list := get[problems.ProblemList](t, w, "/api/problems")
	out := []string{}
	for _, p := range list.Items {
		out = append(out, p.Code+" "+p.ID)
	}
	slices.Sort(out)
	return out
}

// TestWhatIsClosedGoes holds that an entry goes as soon as GitHub says that it
// is closed, that one the search only lost stays, and that a reading that
// failed takes nothing away.
func TestWhatIsClosedGoes(t *testing.T) {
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
	w.expect(t, "merged", "stays: ready")

	w.hub.AnswerDocument("PRMine", http.StatusOK, `{"data":{"search":{"issueCount":0,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]},"rateLimit":{"cost":1,"remaining":4999,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`)
	w.mustRead(t, 1)
	w.expect(t, "the search lost it", "stays: ready")

	w.hub.AnswerDocument("PRMine", http.StatusBadGateway, "")
	if got := w.read(t, 1); got[0] != "failed unreachable" {
		t.Fatalf("a reading GitHub does not answer = %q\n%s", got, w.log.text())
	}
	l := w.expect(t, "unreachable", "stays: ready")
	if !slices.Equal(l.Missing, []string{"ann: pulls"}) || l.AsOf == nil {
		t.Errorf("missing = %q, as_of %v", l.Missing, l.AsOf)
	}
	if got := w.problems(t); !slices.Equal(got, []string{"unreachable 1.pulls"}) {
		t.Errorf("the problems = %q", got)
	}
}

// TestAnOldRunStartedAgain holds that a run which passed a week ago, is
// started again and fails, shows.
func TestAnOldRunStartedAgain(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.workflow("ann/app", "active")
	w.run("ann/app", 1, 1, 8*day, "success")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "it passed")
	w.run("ann/app", 1, 1, 8*day, "failure")
	w.age(t, func(r *store.Repository) { r.RunsOlder = ago(2 * time.Hour) }) // the passed ones are asked for once an hour
	w.mustRead(t, 1)
	w.expect(t, "it failed", "CI: main_fails")
}

// TestAWorkflowThatIsGone holds that a deleted workflow does not come back
// with the runs that remain of it.
func TestAWorkflowThatIsGone(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.workflow("ann/app", "active")
	w.run("ann/app", 1, 1, day, "failure")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "at first", "CI: main_fails")
	w.workflow("ann/app", "deleted")
	for range 3 {
		w.mustRead(t, 1)
		w.expect(t, "deleted")
	}
}

// TestAnotherMainBranch holds that a branch is judged by its own runs.
func TestAnotherMainBranch(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.workflow("ann/app", "active")
	w.run("ann/app", 1, 1, 20*day, "failure", func(r *githubtest.WorkflowRun) { r.HeadBranch = "next" })
	w.run("ann/app", 1, 2, day, "success")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "main passes")
	w.repo(ann, 1, "app", func(r *githubtest.Repo) { r.DefaultBranch = "next" })
	w.mustRead(t, 1)
	w.expect(t, "next fails since long", "CI: main_fails")
}

// TestARepositoryTakenFromTheApp holds that nothing of it is left at once, not
// even from a reading that began before.
func TestARepositoryTakenFromTheApp(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.repo(ann, 2, "secret", func(r *githubtest.Repo) { r.Private = true })
	w.pull("ann/app", 1, "open")
	w.pull("ann/secret", 2, "private title")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "at first", "open: ready", "private title: ready")
	w.hub.Apps.AddInstallation(&githubtest.Installation{ID: 1100, Account: ann, Permissions: holds, Selected: true, Repos: []int64{1}})
	w.mustRead(t, 1)
	w.expect(t, "taken away", "open: ready")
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
	if got := w.read(t, 1); !slices.Equal(got, []string{"failed not_installed", "failed not_installed", "failed not_installed"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	if got := w.problems(t); !slices.Equal(got, []string{"not_installed 1"}) {
		t.Errorf("the problems = %q", got)
	}
	if l := w.expect(t, "not installed"); l.AsOf != nil || !slices.Equal(l.Missing, []string{"ann: issues", "ann: pulls", "ann: runs"}) {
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
	if got := w.read(t, 1); !slices.Equal(got, []string{"done", "done", "failed not_allowed"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	l := w.expect(t, "one refused", "CI: main_fails")
	if !slices.Equal(l.Missing, []string{"ann/closed: runs"}) {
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
	if got := w.read(t, 1); !slices.Equal(got, []string{"failed key_refused", "failed key_refused", "failed key_refused"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	if l := w.expect(t, "refused", "good: ready"); l.AsOf == nil || len(l.Missing) != 3 {
		t.Errorf("as_of %v, missing %q", l.AsOf, l.Missing)
	}
	if got := w.problems(t); !slices.Equal(got, []string{"key_refused 1"}) {
		t.Errorf("the problems = %q", got)
	}
	if a := w.call(t, "PUT", "/api/sites/1/key", app.SiteKey{Key: "no key"}); a.status != http.StatusUnprocessableEntity {
		t.Errorf("a text that is no key = %d %s", a.status, a.body)
	}
	if a := w.call(t, "PUT", "/api/sites/1/key", app.SiteKey{Key: appKey()}); a.status != http.StatusNoContent {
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

	var made connect.GitHubAppWaiting
	a := w.call(t, "POST", "/api/github-apps/bring", connect.GitHubAppByHand{Account: "ann", App: "11", Key: appKey()})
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

// TestTheKeyFile holds that a missing key is only made for an app without data,
// and that data restored without its key says what helps.
func TestTheKeyFile(t *testing.T) {
	data := t.TempDir()
	first, err := openKey(data)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := openKey(data); err != nil || again.Sealer().ID() != first.Sealer().ID() {
		t.Errorf("the second start = %v, want the same key", err)
	}
	if err := os.WriteFile(filepath.Join(data, "app.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(data, "key")); err != nil {
		t.Fatal(err)
	}
	if _, err := openKey(data); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("data without its key = %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "key", "forge-scout.key")); err == nil {
		t.Error("a new key was made beside old data")
	}
}

// TestIssues holds which issues wait, that one which is closed, deleted or
// moved goes, and that none goes because the site does not answer.
func TestIssues(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.repo(ann, 2, "chosen by nobody", func(r *githubtest.Repo) { r.Archived = true })
	w.issue("ann/app", 1, "from bob", "bob")
	w.issue("ann/app", 2, "my own", "ann")
	w.issue("ann/app", 3, "from a robot", "robot", func(i *githubtest.Issue) { i.AuthorType = "Bot" })
	w.issue("ann/app", 4, "forgotten", "ann", func(i *githubtest.Issue) { i.UpdatedAt = ago(40 * day) })
	w.issue("ann/app", 5, "both", "bob", func(i *githubtest.Issue) { i.CreatedAt, i.UpdatedAt = ago(50*day), ago(40*day) })
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	l := w.expect(t, "at first", "both: from_others idle", "from bob: from_others", "forgotten: idle")
	if i := l.Items[1]; i.Kind != "issue" || i.Issue == nil || i.Issue.Number != 1 || i.Issue.Author != "bob" || i.Pull != nil || i.Repository != "ann/app" || i.Link == "" {
		t.Errorf("an issue = %+v", i)
	}
	closeIssue(t, w.hub.Client(t, "token"), "ann/app", 1)
	w.mustRead(t, 1)
	w.expect(t, "one is closed", "both: from_others idle", "forgotten: idle")

	w.repo(ann, 3, "other")
	w.issue("ann/other", 9, "moved here", "bob")
	closeIssue(t, w.hub.Client(t, "token"), "ann/app", 4) // so that the search does not name them
	closeIssue(t, w.hub.Client(t, "token"), "ann/app", 5)
	w.hub.Answer("GET /repos/ann/app/issues/4", http.StatusMovedPermanently, http.Header{"Location": {"/repos/ann/other/issues/9"}}, "")
	w.hub.Answer("GET /repos/ann/app/issues/5", http.StatusGone, nil, `{"message":"This issue was deleted"}`)
	w.mustRead(t, 1)
	w.expect(t, "one moved, one is deleted", "moved here: from_others")

	w.hub.Answer("POST /graphql", http.StatusBadGateway, nil, "")
	if got := w.read(t, 1); got[1] != "failed unreachable" {
		t.Fatalf("the readings = %q", got)
	}
	if l := w.expect(t, "no answer", "moved here: from_others"); !slices.Contains(l.Missing, "ann: issues") {
		t.Errorf("missing = %q", l.Missing)
	}
}

// TestOneIssueThatCannotBeRead holds that one bad answer about a single entry
// keeps nothing of the list back.
func TestOneIssueThatCannotBeRead(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.issue("ann/app", 1, "first issue", "bob")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	closeIssue(t, w.hub.Client(t, "token"), "ann/app", 1)
	w.issue("ann/app", 3, "second issue", "bob")
	w.hub.Answer("GET /repos/ann/app/issues/1", http.StatusBadGateway, nil, "")
	if got := w.read(t, 1); !slices.Equal(got, []string{"done", "failed unreachable", "done"}) {
		t.Fatalf("the readings = %q", got)
	}
	l := w.expect(t, "one cannot be asked", "first issue: from_others", "second issue: from_others")
	if !slices.Equal(l.Missing, []string{"ann: issues"}) {
		t.Errorf("missing = %q", l.Missing)
	}
}

// TestAskedOfYouAtGitHub holds the same for GitHub, and that a pull request
// which merges by itself waits for the review it still needs.
func TestAskedOfYouAtGitHub(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	blocked := func(more func(*githubtest.PullRequest)) func(*githubtest.PullRequest) {
		return func(p *githubtest.PullRequest) { p.Author, p.MergeState = "bob", "BLOCKED"; more(p) }
	}
	w.pull("ann/app", 1, "please review", blocked(func(p *githubtest.PullRequest) { p.Requested, p.AutoMerge = []string{"Ann"}, true }))
	w.pull("ann/app", 2, "please finish", blocked(func(p *githubtest.PullRequest) { p.Assignees = []string{"ann"} }))
	w.pull("ann/app", 3, "for carl", blocked(func(p *githubtest.PullRequest) { p.Requested, p.Assignees = []string{"carl"}, []string{"carl"} }))
	w.pull("ann/app", 4, "my own", func(p *githubtest.PullRequest) { p.Assignees, p.MergeState = []string{"ann"}, "BLOCKED" })
	w.issue("ann/app", 5, "please do", "ann", func(i *githubtest.Issue) { i.Assignees = []string{"ann"} })
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "asked of ann", "please review: review_asked", "please do: assigned", "please finish: assigned from_others", "for carl: from_others")
}
