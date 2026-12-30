package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

type action struct {
	ID, What, Detail, Who, Result, Reason, Target, Title string
}

// TestWhatAPersonPressesIsDoneAtTheSite closes an issue, opens it again and
// changes its labels, and finds each in the action log.
func TestWhatAPersonPressesIsDoneAtTheSite(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	f.Issues.AddLabel("me/app", &githubtest.Label{Name: "bug"})
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "hers", Author: "her", AuthorType: "User", State: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	type item struct {
		ID     string
		Labels []string
	}
	issues := func() []item {
		t.Helper()
		var l struct{ Items []item }
		if a := p.do(t, http.MethodGet, "/issues", nil, &l); a.status != http.StatusOK {
			t.Fatalf("issues = %d %s", a.status, a.body)
		}
		return l.Items
	}
	wait := func(what string, done func(all []item) bool) (all []item) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if all = issues(); done(all) {
				return all
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, all)
			}
		}
	}
	id := wait("the issue", func(all []item) bool { return len(all) == 1 })[0].ID

	var did action
	if a := p.do(t, http.MethodPost, "/issues/"+id+"/labels", m{"add": []string{"bug"}, "remove": []string{}}, &did); a.status != http.StatusOK || did.Result != "done" || did.Detail != "+bug" {
		t.Fatalf("the label = %d %s", a.status, a.body)
	}
	if all := issues(); len(all) != 1 || !slices.Contains(all[0].Labels, "bug") {
		t.Errorf("after the label: %+v, want it read back at once", all)
	}
	if a := p.do(t, http.MethodPost, "/issues/"+id+"/close", nil, &did); a.status != http.StatusOK || did.Who != "kim@example.org" || did.Target != id || did.Title != "hers" {
		t.Fatalf("the close = %d %s", a.status, a.body)
	}
	if all := issues(); len(all) != 0 {
		t.Errorf("after the close: %+v, want it gone at once", all)
	}
	if a := p.do(t, http.MethodPost, "/issues/"+id+"/close", nil, nil); a.status != http.StatusNotFound || a.code(t) != "target_unknown" {
		t.Errorf("a second close = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/issues/"+id+"/reopen", nil, nil); a.status != http.StatusOK {
		t.Fatalf("the reopening = %d %s", a.status, a.body)
	}
	wait("the issue is back", func(all []item) bool { return len(all) == 1 })

	f.Answer("PATCH /repos/me/app/issues/1", http.StatusForbidden, nil, `{"message":"no"}`)
	if a := p.do(t, http.MethodPost, "/issues/"+id+"/close", nil, nil); a.status != http.StatusConflict || a.code(t) != "site_refused" {
		t.Errorf("a close the site refuses = %d %s", a.status, a.body)
	}
	if all := issues(); len(all) != 1 {
		t.Errorf("after the refusal: %+v, want the issue still open", all)
	}

	var log struct{ Items []action }
	if a := p.do(t, http.MethodGet, "/actions", nil, &log); a.status != http.StatusOK {
		t.Fatalf("the log = %d %s", a.status, a.body)
	}
	var got []string
	for _, a := range log.Items {
		got = append(got, a.What+" "+a.Result)
	}
	if want := []string{"issues.close refused", "issues.reopen done", "issues.close done", "issues.labels done"}; !slices.Equal(got, want) {
		t.Errorf("the log = %q, want %q", got, want)
	}
	for _, path := range []string{"/pulls/" + id + "/close", "/runs/1.11.5/rerun-failed", "/workflows/1.11.5/enable", "/issues/nonsense/close", "/issues/9.11.1/reopen"} {
		if a := p.do(t, http.MethodPost, path, nil, nil); a.status != http.StatusNotFound || a.code(t) != "target_unknown" {
			t.Errorf("%s = %d %s, want target_unknown", path, a.status, a.body)
		}
	}
}

// TestEachPressSendsItsOwnChange presses every button there is and looks at what
// the site got.
func TestEachPressSendsItsOwnChange(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	now := time.Now().UTC()
	const ci = ".github/workflows/ci.yaml"
	f.Issues.AddLabel("me/app", &githubtest.Label{Name: "bug"})
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "an issue", Author: "her", AuthorType: "User", State: "open", CreatedAt: now, UpdatedAt: now})
	f.Pulls.Add("me/app", &githubtest.PullRequest{Number: 2, Title: "a request", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: "a1b2c3d", BaseRef: "main", CreatedAt: now, UpdatedAt: now})
	f.Actions.AddWorkflow("me/app", &githubtest.Workflow{ID: 5, Name: "ci", Path: ci, State: "disabled_inactivity", CreatedAt: now, UpdatedAt: now})
	for id, head := range map[int64]string{7: "a1b2c3d", 8: "0000008"} {
		f.Actions.AddRun(&githubtest.WorkflowRun{
			Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 5, Path: ci, Name: "ci", HeadBranch: "f", HeadSHA: head, Event: "push",
			Status: "completed", Conclusion: "failure", CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
		})
	}
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		n := 0
		for _, list := range []string{"/pulls", "/issues", "/runs", "/workflows"} {
			var l struct{ Total int }
			p.do(t, http.MethodGet, list, nil, &l)
			n += l.Total
		}
		if n == 5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of 5 rows are read", n)
		}
	}
	label := m{"add": []string{"bug"}, "remove": []string{}}
	for _, tc := range []struct {
		path  string
		body  any
		route string
	}{
		{"/issues/1.11.1/labels", label, "POST /repos/me/app/issues/1/labels"},
		{"/issues/1.11.1/close", nil, "PATCH /repos/me/app/issues/1"},
		{"/issues/1.11.1/reopen", nil, "PATCH /repos/me/app/issues/1"},
		{"/pulls/1.11.2/labels", label, "POST /repos/me/app/issues/2/labels"},
		{"/pulls/1.11.2/rerun-failed", m{"head": "a1b2c3d"}, "POST /repos/me/app/actions/runs/7/rerun-failed-jobs"},
		{"/pulls/1.11.2/close", nil, "PATCH /repos/me/app/pulls/2"},
		{"/pulls/1.11.2/reopen", nil, "PATCH /repos/me/app/pulls/2"},
		{"/runs/1.11.8/rerun-failed", nil, "POST /repos/me/app/actions/runs/8/rerun-failed-jobs"},
		{"/workflows/1.11.5/enable", nil, "PUT /repos/me/app/actions/workflows/5/enable"},
	} {
		before := len(f.Requests())
		var did action
		if a := p.do(t, http.MethodPost, tc.path, tc.body, &did); a.status != http.StatusOK || did.Result != "done" {
			t.Errorf("%s = %d %s", tc.path, a.status, a.body)
		}
		var sent []string
		for _, r := range f.Requests()[before:] {
			if method, _, _ := strings.Cut(r.Route, " "); method != http.MethodGet && r.Route != "POST /graphql" {
				sent = append(sent, r.Route)
			}
		}
		if !slices.Equal(sent, []string{tc.route}) {
			t.Errorf("%s sent %q, want %s", tc.path, sent, tc.route)
		}
	}
	if pr := f.Pulls.Get("me/app", 2); pr.State != "OPEN" {
		t.Errorf("the pull request is %s after it was opened again", pr.State)
	}
	if w, _ := f.Actions.Workflow("me/app", 5); w.State != "active" {
		t.Errorf("the workflow is %s after it was switched on", w.State)
	}
	// What the press changed is read back at once.
	var l struct{ Items []struct{ State string } }
	if p.do(t, http.MethodGet, "/workflows", nil, &l); len(l.Items) != 1 || l.Items[0].State != "on" {
		t.Errorf("the workflows = %+v, want it on", l.Items)
	}
	for path, body := range map[string]any{"/issues/1.11.1/labels": m{"add": []string{}, "remove": []string{}}, "/pulls/1.11.2/rerun-failed": m{"head": "x"}} {
		if a := p.do(t, http.MethodPost, path, body, nil); a.status != http.StatusBadRequest {
			t.Errorf("%s with %v = %d %s, want it refused", path, body, a.status, a.body)
		}
	}
	if a := p.do(t, http.MethodPost, "/pulls/1.11.2/rerun-failed", m{"head": "9999999"}, nil); a.status != http.StatusConflict || !strings.Contains(a.body, "stale_head") {
		t.Errorf("the checks of another commit = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/issues/1.0.1/close", nil, nil); a.status != http.StatusNotFound {
		t.Errorf("repository 0 = %d %s", a.status, a.body)
	}
}
