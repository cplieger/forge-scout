package main

import (
	"net/http"
	"slices"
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
