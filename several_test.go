package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

type job struct {
	ID, State, Reason, Who, Verb string
	Counts                       struct {
		Done, Refused int
		NotSent       int `json:"not_sent"`
	}
	Cancellable bool
	Steps       []struct{ Target, Result, Reason, Title string }
}

// TestSeveralThingsAtOnce has a program close issues for a person: somebody else can
// see that and not stop it, the person takes its key away, and it ends there.
func TestSeveralThingsAtOnce(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	for n := 1; n <= 4; n++ {
		f.Issues.Add("me/app", &githubtest.Issue{Number: n, ID: int64(n), Title: "an issue", Author: "her", AuthorType: "User", State: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	}
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	open := func() int {
		var l struct{ Total int }
		p.do(t, http.MethodGet, "/issues", nil, &l)
		return l.Total
	}
	until := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: not within 20 seconds", what)
			}
		}
	}
	until("the issues are read", func() bool { return open() == 4 })
	closing := m{"verb": "close", "steps": []m{{"kind": "issue", "id": "1.11.1"}, {"kind": "issue", "id": "1.11.2"}, {"kind": "issue", "id": "1.11.3"}}}

	keyWith := func(rights ...string) (k *person, path string) {
		t.Helper()
		var made struct{ Key string }
		a := p.do(t, http.MethodPost, "/auth/apikeys", m{"label": strings.Join(rights, " and "), "rights": rights}, &made)
		if a.status != http.StatusCreated {
			t.Fatalf("a key = %d %s", a.status, a.body)
		}
		return &person{daemon: p.daemon, header: http.Header{"Authorization": {"Bearer " + made.Key}}}, strings.TrimPrefix(a.header.Get("Location"), "/api")
	}
	looks, _ := keyWith("view")
	acts, itsKey := keyWith("view", "triage")
	if a := looks.do(t, http.MethodPost, "/batches/act", closing, nil); a.status != http.StatusForbidden {
		t.Errorf("a start without the right = %d %s", a.status, a.body)
	}
	if a := acts.do(t, http.MethodPost, "/batches/merge", m{"verb": "merge", "steps": []m{{"id": "1.11.1", "head": "a1b2c3d", "target": "main"}}}, nil); a.status != http.StatusForbidden {
		t.Errorf("a merge without the right = %d %s", a.status, a.body)
	}
	var j job
	if a := acts.do(t, http.MethodPost, "/batches/act", closing, &j); a.status != http.StatusAccepted || j.State != "running" {
		t.Fatalf("the start = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/batches/act", closing, nil); a.status != http.StatusConflict || a.code(t) != "job_running" {
		t.Errorf("a second start = %d %s", a.status, a.body)
	}
	at := func(who *person) (now job) {
		t.Helper()
		if a := who.do(t, http.MethodGet, "/jobs/"+j.ID, nil, &now); a.status != http.StatusOK {
			t.Fatalf("the job = %d %s", a.status, a.body)
		}
		return now
	}
	if !at(acts).Cancellable || !at(p).Cancellable || at(looks).Cancellable {
		t.Error("who started it and who may change the settings can stop it, and nobody else")
	}
	if a := looks.do(t, http.MethodPost, "/jobs/"+j.ID+"/cancel", nil, nil); a.status != http.StatusForbidden || a.code(t) != "job_not_owned" {
		t.Errorf("a stop by another key = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodDelete, itsKey, nil, nil); a.status/100 != 2 {
		t.Fatalf("the key goes = %d %s", a.status, a.body)
	}
	until("the job ends", func() bool { return at(p).State != "running" })
	if got := at(p); got.State != "cancelled" || got.Reason != "access_ended" || got.Counts.Done == 3 || got.Cancellable || got.Verb != "close" {
		t.Errorf("without its key the job = %+v", got)
	}

	// The person does the rest, and stops it on the way.
	if a := p.do(t, http.MethodPost, "/batches/act", closing, &j); a.status != http.StatusAccepted {
		t.Fatalf("the person's start = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/jobs/"+j.ID+"/cancel", nil, nil); a.status != http.StatusOK {
		t.Errorf("the person's stop = %d %s", a.status, a.body)
	}
	until("the second job ends", func() bool { return at(p).State != "running" })
	if got := at(p); got.State != "cancelled" || got.Reason != "" || got.Counts.NotSent == 0 || got.Who != "kim@example.org" || len(got.Steps) != 3 {
		t.Errorf("the stopped job = %+v", got)
	}
	var l struct {
		Items []job
		Total int
	}
	if a := p.do(t, http.MethodGet, "/jobs?kind=act", nil, &l); a.status != http.StatusOK || l.Total != 2 || l.Items[0].ID != j.ID {
		t.Errorf("the jobs = %d %s", a.status, a.body)
	}
	if p.do(t, http.MethodGet, "/jobs?kind=merge", nil, &l); l.Total != 0 {
		t.Errorf("%d merging jobs, want none", l.Total)
	}
	if open() == 0 {
		t.Error("every issue is closed, want the last one left alone")
	}
}
