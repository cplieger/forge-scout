package main

import (
	"encoding/json"
	"fmt"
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

// answers reads path and fails where it is not there.
func (p *person) answers(t *testing.T, path string, out any) *answer {
	t.Helper()
	a := p.do(t, http.MethodGet, path, nil, out)
	if a.status != http.StatusOK {
		t.Errorf("%s = %d %s", path, a.status, a.body)
	}
	return a
}

// TestWhatAPageReads asks for everything that a page shows beside its lists.
func TestWhatAPageReads(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	f.Actions.AddWorkflow("me/app", &githubtest.Workflow{ID: 5, Name: "ci", Path: ".github/workflows/ci.yaml", State: "active", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	for id := range int64(3) {
		began := time.Now().Add(-time.Duration(id+1) * time.Hour)
		f.Actions.AddRun(&githubtest.WorkflowRun{
			Repo: "me/app", RepoID: 11, ID: id + 6, RunNumber: id + 6, WorkflowID: 5, Path: ".github/workflows/ci.yaml", Name: "ci", HeadBranch: "main", HeadSHA: "a1b2c3d", Event: "push",
			Status: "completed", Conclusion: "success", CreatedAt: began, StartedAt: began, UpdatedAt: began.Add(2 * time.Minute),
		})
	}
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var flows struct {
			Items []struct {
				Median int64 `json:"median_ms"`
			}
		}
		if p.answers(t, "/stats/workflows", &flows); len(flows.Items) == 1 && flows.Items[0].Median == 120_000 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the statistics of the workflows = %+v, want the one, which takes two minutes", flows)
		}
	}
	for _, path := range []string{"/queues", "/stats/queues", "/stats/times", "/status/codes/all", "/lists/now?kind=pulls&kind=runs", "/reference"} {
		p.answers(t, path, nil)
	}
	var version struct{ API, App string }
	if a := p.answers(t, "/version", &version); version.App != "dev" && !strings.Contains(a.body, "dev") {
		t.Errorf("the version = %s", a.body)
	}
	var doc struct{ Paths map[string]any }
	if p.answers(t, "/openapi.json", &doc); len(doc.Paths) < 50 {
		t.Errorf("the document has %d paths", len(doc.Paths))
	}
	if a := p.call(t, http.MethodGet, "https://"+p.https+"/.well-known/api-catalog", "", nil); a.status != http.StatusOK || !strings.Contains(a.body, "openapi.json") {
		t.Errorf("the catalog = %d %s", a.status, a.body)
	}
}

// TestEverySectionIsReadCheckedAndSaved sends each section of the settings back as it is,
// and then changes one.
func TestEverySectionIsReadCheckedAndSaved(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	var all struct{ Sections []struct{ Name string } }
	p.answers(t, "/settings/sections", &all)
	if len(all.Sections) < 7 {
		t.Fatalf("the sections = %+v", all)
	}
	save := func(section string, value any) {
		t.Helper()
		var at struct {
			Value json.RawMessage
			Tag   string
		}
		p.answers(t, "/settings/"+section, &at)
		if value == nil {
			value = at.Value
		}
		if a := p.do(t, http.MethodPost, "/settings/"+section+"/check", m{"value": value}, nil); a.status != http.StatusOK || strings.Contains(a.body, `"refused":[{`) {
			t.Errorf("the check of %s = %d %s", section, a.status, a.body)
		}
		if a := p.do(t, http.MethodPut, "/settings/"+section, m{"value": value}, nil, "If-Match", `"`+at.Tag+`"`); a.status != http.StatusOK {
			t.Errorf("the save of %s = %d %s", section, a.status, a.body)
		}
	}
	for _, s := range all.Sections {
		save(s.Name, nil)
	}
	save("general", m{"time_zone": "Asia/Tokyo"})
	var stands struct {
		TimeZone string `json:"time_zone"`
	}
	if p.answers(t, "/status", &stands); stands.TimeZone != "Asia/Tokyo" {
		t.Errorf("the status has the time zone %q", stands.TimeZone)
	}
	save("history", m{"runs_days": 365, "actions_days": 30})
	var log struct {
		Items []struct {
			Section, Who string
			Fields       []string
		}
	}
	p.answers(t, "/settings/changes", &log)
	if len(log.Items) == 0 || log.Items[0].Section != "history" || !slices.Contains(log.Items[0].Fields, "runs_days") {
		t.Errorf("the changes = %+v, want the history first", log)
	}
}

// TestABackupIsReadDeletedAndMoved brings the settings of a backup back, deletes it, and
// chooses the folder for the next one.
func TestABackupIsReadDeletedAndMoved(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	p := signedIn(t, vars)
	made := p.backUp(t)
	var began struct{ Attempt string }
	p.begin(t, "/backups/settings", m{"run": made.Run}, &began)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var at struct {
			Ended  *time.Time
			Failed string
		}
		if p.answers(t, "/backups/attempts/"+began.Attempt, &at); at.Ended != nil {
			if at.Failed != "" {
				t.Errorf("the settings of the backup: %s", at.Failed)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the settings of the backup do not come back")
		}
	}
	if a := p.do(t, http.MethodDelete, "/backups/runs/"+made.Run, nil, nil); a.status/100 != 2 {
		t.Errorf("the end of a backup = %d %s", a.status, a.body)
	}
	if slices.ContainsFunc(p.runs(t), func(k kept) bool { return k.Run == made.Run }) {
		t.Error("the deleted backup is still there")
	}
	// A person chooses among the folders below /backups, which this machine does not have, and
	// forge-scout's own.
	if a := p.do(t, http.MethodPost, "/backups/move", m{"folder": "usb"}, nil); a.status != http.StatusConflict || a.code(t) != "backup_folder_gone" {
		t.Errorf("a move to a folder that is not there = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/backups/move", m{"folder": ""}, nil); a.status/100 != 2 {
		t.Errorf("a move to forge-scout's own folder = %d %s", a.status, a.body)
	}
	p.answers(t, "/backups/folders", nil)
	p.backUp(t)
}

// TestSeveralAreMergedAtOnce merges two pull requests with one press.
func TestSeveralAreMergedAtOnce(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	now := time.Now().UTC()
	for number := 2; number < 4; number++ {
		f.Pulls.Add("me/app", &githubtest.PullRequest{
			Number: number, Title: "a request", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: "a1b2c3d", BaseRef: "main", Mergeable: "MERGEABLE", MergeState: "CLEAN", CreatedAt: now, UpdatedAt: now,
		})
	}
	if a := p.connect(t, "home", web, token, "me"); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	wait := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	var l struct{ Total int }
	wait("the pull requests are not read", func() bool { p.answers(t, "/pulls", &l); return l.Total == 2 })
	var job struct{ ID, State string }
	step := func(n int) m { return m{"id": fmt.Sprintf("1.11.%d", n), "head": "a1b2c3d", "target": "main"} }
	if a := p.do(t, http.MethodPost, "/batches/merge", m{"verb": "merge", "steps": []m{step(2), step(3)}}, &job); a.status != http.StatusAccepted {
		t.Fatalf("the merges = %d %s", a.status, a.body)
	}
	var end struct {
		State  string
		Counts struct{ Done int }
	}
	wait("the merges do not end", func() bool { p.answers(t, "/jobs/"+job.ID, &end); return end.State != "running" })
	if end.Counts.Done != 2 || f.Pulls.Get("me/app", 2).State != "MERGED" || f.Pulls.Get("me/app", 3).State != "MERGED" {
		t.Errorf("the merges ended %+v", end)
	}
}

// TestASignInByAShortCodeBeginsAndEnds has a site over HTTPS give a code, and the person
// change their mind.
func TestASignInByAShortCodeBeginsAndEnds(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	_, web := hub(t, "me", 1)
	behind, err := url.Parse(web)
	if err != nil {
		t.Fatal(err)
	}
	to := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: behind.Scheme, Host: behind.Host})
	var site *httptest.Server
	site = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/login/device/code"):
			_, _ = fmt.Fprintf(w, `{"device_code":"made-up-code","user_code":"WDJB-MJHT","verification_uri":%q,"expires_in":900,"interval":5}`, site.URL+behind.Path+"/login/device")
		case strings.HasSuffix(r.URL.Path, "/login/oauth/access_token"):
			_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
		default:
			to.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(site.Close)
	var began struct {
		Handle   string
		UserCode string `json:"user_code"`
	}
	body := m{"key": "home", "connection": m{"web_url": site.URL + behind.Path, "kind": "github", "name": "", "owners": []string{"me"}, "home_network": true, "client_id": "Iv23li-ours"}}
	if a := p.do(t, http.MethodPost, "/forges/devices/begin", body, &began); a.status/100 != 2 || began.UserCode != "WDJB-MJHT" || began.Handle == "" {
		t.Fatalf("the sign-in begins = %d %s", a.status, a.body)
	}
	if a := p.answers(t, "/forges/devices/"+began.Handle+"/read", nil); !strings.Contains(a.body, `"state":"polling"`) {
		t.Errorf("the sign-in = %s, want it waiting", a.body)
	}
	if a := p.do(t, http.MethodPost, "/forges/devices/"+began.Handle+"/cancel", nil, nil); a.status/100 != 2 {
		t.Errorf("the end of the sign-in = %d %s", a.status, a.body)
	}
}
