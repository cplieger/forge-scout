package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/app"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

// hide hides the entry with title and answers its id.
func (w *world) hide(t *testing.T, title string, forGood bool) string {
	t.Helper()
	l := w.waiting(t, "")
	i := slices.IndexFunc(l.Items, func(one app.WaitingItem) bool { return one.Title == title }) //nolint:gocritic // hugeParam: slices fixes it
	if i < 0 {
		t.Fatalf("%q does not wait: %q", title, l.lines())
	}
	id := l.Items[i].ID
	if a := w.call(t, "POST", "/api/waiting/"+strings.ReplaceAll(id, "/", "%2F")+"/hide", app.HideAsk{ForGood: forGood}); a.status != http.StatusNoContent {
		t.Fatalf("hide %s = %d %s", id, a.status, a.body)
	}
	return id
}

// TestHide holds that a hidden entry stays away while nothing happens, and
// comes back when something does: an old press hides nothing new.
func TestHide(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	bob := func(p *githubtest.PullRequest) { p.Author, p.MergeState = "bob", "BLOCKED" }
	w.pull("ann/app", 1, "its checks will fail", bob)
	w.pull("ann/app", 2, "it stays quiet", bob)
	w.pull("ann/app", 3, "it is closed later", bob)
	w.issue("ann/app", 4, "somebody answers", "bob")
	w.issue("ann/app", 5, "hidden for good", "bob")
	w.workflow("ann/app", "active")
	w.run("ann/app", 1, 100, 5*day, "success")
	w.run("ann/app", 1, 101, 4*day, "failure")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	for _, title := range []string{"its checks will fail", "it stays quiet", "somebody answers", "CI"} {
		w.hide(t, title, false)
	}
	closed := w.hide(t, "it is closed later", false)
	good := w.hide(t, "hidden for good", true)

	w.run("ann/app", 1, 102, 3*day, "failure") // it only goes on failing
	w.mustRead(t, 1)
	if l := w.expect(t, "all are hidden"); l.Counts["hidden"]["yes"] != 6 || *l.Total != 0 {
		t.Errorf("counts %v, total %d", l.Counts, *l.Total)
	}
	if got := w.waiting(t, "?hidden=true"); len(got.Items) != 6 {
		t.Errorf("the hidden ones = %q", got.lines())
	}
	w.stop() // a restart changes nothing
	w.start(t)

	time.Sleep(time.Second) // the site counts in seconds
	site := w.hub.Client(t, "token")
	for _, number := range []int{4, 5} {
		closeIssue(t, site, "ann/app", number)
		ref, err := forgeapi.RepoAt(forgeapi.FamilyGitHub, "ann/app")
		if err == nil {
			_, err = site.ReopenIssue(t.Context(), ref, forgeapi.IssueRef{Number: number})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	w.check("ann/app", 1, "failure")
	w.run("ann/app", 1, 103, 2*day, "success")
	w.run("ann/app", 1, 104, day, "failure")
	gone := w.hub.Pulls.Get("ann/app", 3)
	gone.State = "CLOSED"
	w.hub.Pulls.Set("ann/app", &gone)
	w.mustRead(t, 1)
	w.expect(t, "something happened in three", "CI: main_fails", "its checks will fail: checks_fail from_others", "somebody answers: from_others")
	if got := w.waiting(t, "?hidden=true").lines(); !slices.Equal(got, []string{"hidden for good: from_others", "it stays quiet: from_others"}) {
		t.Errorf("still hidden = %q", got)
	}
	if a := w.call(t, "POST", "/api/waiting/"+good+"/show", nil); a.status != http.StatusNoContent {
		t.Errorf("show = %d %s", a.status, a.body)
	}
	if got := w.waiting(t, "?hidden=true").lines(); len(got) != 1 {
		t.Errorf("after one was shown again = %q", got)
	}
	for path, body := range map[string]any{closed + "/show": nil, closed + "/hide": app.HideAsk{}, "pull.1.1.99/hide": app.HideAsk{}} {
		if a := w.call(t, "POST", "/api/waiting/"+path, body); a.status != http.StatusNotFound {
			t.Errorf("%s = %d %s", path, a.status, a.body)
		}
	}
}

// TestThirtyDaysAreNoNews holds that a hidden entry does not come back only
// because nothing happened in it for long.
func TestThirtyDaysAreNoNews(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.issue("ann/app", 1, "asked", "bob", func(i *githubtest.Issue) {
		i.UpdatedAt = time.Now().UTC().Truncate(time.Second).Add(3*time.Second - 30*day)
	})
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "at first", "asked: from_others")
	w.hide(t, "asked", false)
	time.Sleep(4 * time.Second)
	w.expect(t, "a month later")
	if got := w.waiting(t, "?hidden=true").lines(); !slices.Equal(got, []string{"asked: from_others idle"}) {
		t.Errorf("hidden = %q", got)
	}
}

// TestLeaveOut holds that a repository that is left out is gone at once, stays
// away, also under another name, and comes back when it is taken in again.
func TestLeaveOut(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.repo(ann, 2, "loud")
	w.pull("ann/app", 1, "good")
	w.pull("ann/loud", 2, "noise")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.expect(t, "at first", "good: ready", "noise: ready")
	save := func(out ...string) answer {
		out = append([]string{}, out...) // an empty list, not none
		return w.call(t, "PUT", "/api/sites/1", app.SiteEdit{You: "ann", LeaveOut: &out})
	}
	if a := save("ann/other"); a.status != http.StatusBadRequest || !strings.Contains(a.body, "leave_out") {
		t.Errorf("an unknown one = %d %s", a.status, a.body)
	}
	if a := save("Ann/Loud"); a.status != http.StatusNoContent {
		t.Fatalf("leave out = %d %s", a.status, a.body)
	}
	w.expect(t, "at once", "good: ready")
	w.mustRead(t, 1)
	w.expect(t, "after a reading", "good: ready")
	if a := w.call(t, "PUT", "/api/sites/1", app.SiteEdit{You: "ann"}); a.status != http.StatusNoContent {
		t.Fatalf("save without it = %d", a.status)
	}
	if s := get[app.SiteList](t, w, "/api/sites").Items[0]; s.Repositories != 1 || !slices.Equal(s.LeftOut, []string{"ann/loud"}) {
		t.Errorf("the site = %+v", s)
	}
	if a := save(); a.status != http.StatusNoContent {
		t.Fatalf("take in = %d %s", a.status, a.body)
	}
	w.mustRead(t, 1)
	w.expect(t, "taken in again", "good: ready", "noise: ready")
}
