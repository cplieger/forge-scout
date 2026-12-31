package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

type action struct {
	ID, What, Detail, Who, Result, Reason, Target, Title string
	Offers                                               []offer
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
	if a := p.do(t, http.MethodPost, "/issues/"+id+"/close", nil, &did); a.status != http.StatusOK || did.Who != "kim@example.org" || did.Target != id || did.Title != "hers" || !slices.Equal(told(did.Offers), []string{"issues.reopen"}) {
		t.Fatalf("the close = %d %s", a.status, a.body)
	}
	p.offered(t, "/actions", did.ID, "issues.reopen")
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
	p.offered(t, "/actions", did.ID) // it is open again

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
	const lint = ".github/workflows/lint.yaml"
	for id, on := range map[int64][2]string{6: {ci, "a1b2c3d"}, 7: {ci, "a1b2c3d"}, 9: {lint, "a1b2c3d"}, 8: {ci, "0000008"}} {
		f.Actions.AddRun(&githubtest.WorkflowRun{
			Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 5, Path: on[0], Name: "ci", HeadBranch: "f", HeadSHA: on[1], Event: "push",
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
		if n == 7 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of 7 rows are read", n)
		}
	}
	label := m{"add": []string{"bug"}, "remove": []string{}}
	before := len(f.Requests())
	// writes are the changes sent since the last call.
	writes := func() (sent []string) {
		all := f.Requests()
		for _, r := range all[before:] {
			if method, _, _ := strings.Cut(r.Route, " "); method != http.MethodGet && r.Route != "POST /graphql" {
				sent = append(sent, r.Route)
			}
		}
		before = len(all)
		return sent
	}
	p.plain(t, "/pulls")
	p.offered(t, "/issues", "1.11.1", "issues.close", "issues.labels")
	p.offered(t, "/pulls", "1.11.2", "pulls.arm", "pulls.cancel_auto_merge", "pulls.close", "pulls.labels", "pulls.merge", "pulls.rerun_failed")
	p.offered(t, "/runs", "1.11.8", "runs.rerun_failed")
	p.offered(t, "/workflows", "1.11.5", "workflows.enable")
	const runs = "POST /repos/me/app/actions/runs/"
	for _, tc := range []struct {
		path string
		body any
		sent []string
	}{
		{"/issues/1.11.1/labels", label, []string{"POST /repos/me/app/issues/1/labels"}},
		{"/issues/1.11.1/close", nil, []string{"PATCH /repos/me/app/issues/1"}},
		{"/issues/1.11.1/reopen", nil, []string{"PATCH /repos/me/app/issues/1"}},
		{"/pulls/1.11.2/labels", label, []string{"POST /repos/me/app/issues/2/labels"}},
		{"/pulls/1.11.2/rerun-failed", m{"head": "a1b2c3d"}, []string{runs + "7/rerun-failed-jobs", runs + "9/rerun-failed-jobs"}},
		{"/pulls/1.11.2/close", nil, []string{"PATCH /repos/me/app/pulls/2"}},
		{"/pulls/1.11.2/reopen", nil, []string{"PATCH /repos/me/app/pulls/2"}},
		{"/runs/1.11.8/rerun-failed", nil, []string{runs + "8/rerun-failed-jobs"}},
		{"/workflows/1.11.5/enable", nil, []string{"PUT /repos/me/app/actions/workflows/5/enable"}},
	} {
		var did action
		if a := p.do(t, http.MethodPost, tc.path, tc.body, &did); a.status != http.StatusOK || did.Result != "done" {
			t.Errorf("%s = %d %s", tc.path, a.status, a.body)
		}
		if sent := writes(); !slices.Equal(sent, tc.sent) {
			t.Errorf("%s sent %q, want %q", tc.path, sent, tc.sent)
		}
	}
	if pr := f.Pulls.Get("me/app", 2); pr.State != "OPEN" {
		t.Errorf("the pull request is %s after it was opened again", pr.State)
	}
	p.offered(t, "/workflows", "1.11.5") // it is on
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
	// Somebody pushed: the person saw the checks of the commit before.
	pr := f.Pulls.Get("me/app", 2)
	pr.HeadSHA = "b2c3d4e"
	f.Pulls.Set("me/app", &pr)
	if a := p.do(t, http.MethodPost, "/pulls/1.11.2/rerun-failed", m{"head": "a1b2c3d"}, nil); a.status != http.StatusConflict || !strings.Contains(a.body, "stale_head") {
		t.Errorf("the checks of the commit before = %d %s", a.status, a.body)
	}
	if sent := writes(); len(sent) != 0 {
		t.Errorf("for the commit before %q was sent, want nothing", sent)
	}
	if a := p.do(t, http.MethodPost, "/issues/1.0.1/close", nil, nil); a.status != http.StatusNotFound {
		t.Errorf("repository 0 = %d %s", a.status, a.body)
	}
}

// TestAPersonMergesNowAndLater has one pull request wait for its checks, takes that
// back, and merges another one.
func TestAPersonMergesNowAndLater(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	now := time.Now().UTC()
	for number, state := range map[int]string{2: "BLOCKED", 3: "CLEAN", 4: "CLEAN"} {
		f.Pulls.Add("me/app", &githubtest.PullRequest{
			Number: number, Title: "a request", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: "a1b2c3d", BaseRef: "main", Mergeable: "MERGEABLE", MergeState: state, CreatedAt: now, UpdatedAt: now,
		})
	}
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	pulls := func() int {
		t.Helper()
		var l struct{ Total int }
		p.do(t, http.MethodGet, "/pulls", nil, &l)
		return l.Total
	}
	for deadline := time.Now().Add(20 * time.Second); pulls() != 3; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the pull requests are not read")
		}
	}
	saw := func(more m) m {
		body := m{"head": "a1b2c3d", "target": "main"}
		maps.Copy(body, more)
		return body
	}
	for _, step := range []struct {
		path   string
		body   m
		status int
		reason string
		waits  bool
	}{
		{"/pulls/1.11.2/arm", saw(m{"later_commits": false}), http.StatusConflict, "later_commits", false},
		{"/pulls/1.11.2/arm", saw(m{"later_commits": true}), http.StatusOK, "", true},
		{"/pulls/1.11.2/cancel-auto-merge", saw(m{"head": "b2c3d4e"}), http.StatusConflict, "stale_head", true},
		{"/pulls/1.11.2/cancel-auto-merge", saw(nil), http.StatusOK, "", false},
		{"/pulls/1.11.3/merge", saw(m{"head": "b2c3d4e"}), http.StatusConflict, "stale_head", false},
		{"/pulls/1.11.3/merge", saw(m{"method": "merge"}), http.StatusOK, "", false},
		{"/pulls/1.11.3/merge", saw(nil), http.StatusNotFound, "", false},
		{"/pulls/1.11.2/merge", saw(m{"method": "any"}), http.StatusBadRequest, "", false},
	} {
		if a := p.do(t, http.MethodPost, step.path, step.body, nil); a.status != step.status || !strings.Contains(a.body, step.reason) {
			t.Errorf("%s with %v = %d %s, want %d %s", step.path, step.body, a.status, a.body, step.status, step.reason)
		}
		if pr := f.Pulls.Get("me/app", 2); pr.AutoMerge != step.waits {
			t.Errorf("after %s with %v it waits for its checks: %v, want %v", step.path, step.body, pr.AutoMerge, step.waits)
		}
	}
	if pr := f.Pulls.Get("me/app", 3); pr.State != "MERGED" || pulls() != 2 {
		t.Errorf("the merged one is %s, and %d pull requests are listed, want it gone at once", pr.State, pulls())
	}

	// GitHub merges, and its answer is lost: the app finds out by itself.
	f.Answer("PUT /repos/me/app/pulls/4/merge", http.StatusBadGateway, nil, "")
	var did action
	if a := p.do(t, http.MethodPost, "/pulls/1.11.4/merge", saw(nil), &did); a.status != http.StatusOK || did.Result != "pending" {
		t.Fatalf("a merge without an answer = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/pulls/1.11.4/close", nil, nil); a.status != http.StatusConflict || a.code(t) != "action_unresolved" || !strings.Contains(a.body, `"action_id":"`+did.ID+`"`) {
		t.Errorf("a close meanwhile = %d %s", a.status, a.body)
	}
	pr := f.Pulls.Get("me/app", 4)
	pr.State, pr.MergedBy = "MERGED", "me"
	f.Pulls.Set("me/app", &pr)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var log struct{ Items []action }
		p.do(t, http.MethodGet, "/actions", nil, &log)
		n := pulls()
		if log.Items[0].ID == did.ID && log.Items[0].Result == "done" && n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the log still has %+v, and %d pull requests are listed, want the open one alone", log.Items[0], n)
		}
	}
}

// TestOneItemIsReadAtItsSite opens a pull request and an issue, and the labels of
// their repository.
func TestOneItemIsReadAtItsSite(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	now := time.Now().UTC()
	f.Issues.AddLabel("me/app", &githubtest.Label{Name: "bug", Color: "ff0000", Description: "It does not work"})
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "an issue", Body: strings.Repeat("ü", 200_000), Author: "her", AuthorType: "User", State: "open", CreatedAt: now, UpdatedAt: now})
	f.Pulls.Add("me/app", &githubtest.PullRequest{Number: 2, Title: "a request", Body: "Please **merge**.", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: "a1b2c3d", BaseRef: "main", CreatedAt: now, UpdatedAt: now})
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var pulls, issues struct{ Total int }
		p.do(t, http.MethodGet, "/pulls", nil, &pulls)
		if p.do(t, http.MethodGet, "/issues", nil, &issues); pulls.Total == 1 && issues.Total == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the site is not read")
		}
	}
	pr := f.Pulls.Get("me/app", 2)
	pr.HeadSHA, pr.Title = "b2c3d4e", "renamed"
	f.Pulls.Set("me/app", &pr)
	var pull struct {
		ID, State, Title, Body, Head, Target string
		MergeMethods                         []string `json:"merge_methods"`
		Offers                               []offer
	}
	if a := p.do(t, http.MethodGet, "/pulls/1.11.2", nil, &pull); a.status != http.StatusOK || pull.State != "open" || pull.Title != "renamed" || pull.Body != "Please **merge**." || pull.Head != "b2c3d4e" || pull.Target != "main" || !slices.Equal(pull.MergeMethods, []string{"merge"}) {
		t.Errorf("the pull request = %d %s, want it as it is now", a.status, a.body)
	}
	if got := told(pull.Offers); !slices.Equal(got, []string{"pulls.arm", "pulls.cancel_auto_merge", "pulls.close", "pulls.labels", "pulls.merge"}) {
		t.Errorf("the pull request offers %q", got)
	}
	if i := slices.IndexFunc(pull.Offers, func(o offer) bool { return o.Call == "pulls.merge" }); i < 0 || pull.Offers[i].MayWrite != "yes" || !slices.Equal(pull.Offers[i].Methods, []string{"merge"}) {
		t.Errorf("a merge = %+v, want how it can be done", pull.Offers)
	}
	var issue struct {
		Body string
		Cut  bool `json:"body_cut"`
	}
	if a := p.do(t, http.MethodGet, "/issues/1.11.1", nil, &issue); a.status != http.StatusOK || !issue.Cut || len(issue.Body) != 256<<10 || !strings.HasSuffix(issue.Body, "ü") {
		t.Errorf("the issue = %d with %d bytes, cut %v, want 256 KiB of whole letters", a.status, len(issue.Body), issue.Cut)
	}
	var labels struct {
		Labels []struct{ Name, Color, Description string }
		Cut    bool
	}
	if a := p.do(t, http.MethodGet, "/repositories/1.11/labels", nil, &labels); a.status != http.StatusOK || len(labels.Labels) != 1 || labels.Labels[0].Name != "bug" || labels.Labels[0].Color != "#ff0000" || labels.Cut {
		t.Errorf("the labels = %d %s", a.status, a.body)
	}
	for _, path := range []string{"/pulls/1.11.1", "/issues/1.11.9", "/pulls/9.11.2", "/repositories/1.12/labels", "/repositories/x/labels"} {
		if a := p.do(t, http.MethodGet, path, nil, nil); a.status != http.StatusNotFound || a.code(t) != "target_unknown" {
			t.Errorf("%s = %d %s, want target_unknown", path, a.status, a.body)
		}
	}
	f.Answer("POST /graphql", http.StatusBadGateway, nil, "")
	f.Answer("GET /repos/me/app/issues/1", http.StatusBadGateway, nil, "")
	if a := p.do(t, http.MethodGet, "/issues/1.11.1", nil, nil); a.status != http.StatusBadGateway || a.code(t) != "site_unreachable" {
		t.Errorf("with the site away = %d %s", a.status, a.body)
	}
	offers := map[string]string{}
	var caps struct {
		Items []struct{ Connection, Feature, State string }
	}
	p.do(t, http.MethodGet, "/capabilities", nil, &caps)
	for _, c := range caps.Items {
		offers[c.Connection+" "+c.Feature] = c.State
	}
	if len(offers) != 10 || offers["home merge_queue"] != "limited" || offers["home workflows"] != "offered" || offers["home merge_of_one_commit"] != "unknown" {
		t.Errorf("what GitHub offers = %v", offers)
	}
	var row struct {
		Items []struct {
			MergeMethods []string `json:"merge_methods"`
		}
	}
	if p.do(t, http.MethodGet, "/repositories", nil, &row); len(row.Items) != 1 || !slices.Equal(row.Items[0].MergeMethods, []string{"merge"}) {
		t.Errorf("the repositories = %+v", row)
	}
}

// TestAStopLetsAnActionEnd stops forge-scout while a site takes its time for a change: the
// change is written down as done before the store closes. One that takes longer than a stop
// may is left for the next start to judge, and the log names what still ran.
func TestAStopLetsAnActionEnd(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		takes time.Duration
		code  int
	}{"in time": {300 * time.Millisecond, 0}, "too late": {12 * time.Second, 1}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			vars := local(t.TempDir())
			p := signedIn(t, vars)
			f, web := hub(t, "me", 1)
			now := time.Now().UTC()
			f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "hers", Author: "her", AuthorType: "User", State: "open", CreatedAt: now, UpdatedAt: now})
			sent := make(chan struct{}, 1)
			if a := p.connect(t, "home", slowly(t, web, tc.takes, sent), token, "me"); a.status != http.StatusOK {
				t.Fatalf("connect = %d %s", a.status, a.body)
			}
			for deadline := time.Now().Add(20 * time.Second); len(p.issues(t)) == 0; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the issue is not read")
				}
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://"+p.https+"/api/issues/1.11.1/close", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header = p.header
			go func() {
				if a, err := p.client.Do(req); err == nil {
					a.Body.Close()
				}
			}()
			<-sent
			from := time.Now()
			if code := p.stop(t); code != tc.code || time.Since(from) > 9*time.Second {
				t.Errorf("the stop took %s and ended with %d, want %d within the time that Docker gives", time.Since(from), code, tc.code)
			}
			if line, _ := p.logs.find("app.server.stopped"); (line != nil) != (tc.code != 0) || line != nil && !strings.Contains(fmt.Sprint(line["error"]), "actions") {
				t.Errorf("the last line = %v", line)
			}
			if tc.code != 0 {
				return // the store is still open in this process
			}
			p.daemon = start(t, vars)
			var l struct{ Items []action }
			if p.do(t, http.MethodGet, "/actions", nil, &l); len(l.Items) != 1 || l.Items[0].Result != "done" {
				t.Errorf("the log of actions = %+v", l.Items)
			}
		})
	}
}

// slowly is the site at web, which does each change at once and answers it after wait. It
// says so on sent when one has come.
func slowly(t *testing.T, web string, wait time.Duration, sent chan<- struct{}) string {
	t.Helper()
	to, err := url.Parse(web)
	if err != nil {
		t.Fatal(err)
	}
	through := httputil.NewSingleHostReverseProxy(to)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			through.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		through.ServeHTTP(rec, r)
		sent <- struct{}{}
		time.Sleep(wait)
		maps.Copy(w.Header(), rec.Header())
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
