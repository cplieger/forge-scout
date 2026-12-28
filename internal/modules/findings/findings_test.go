package findings_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/gitea/giteatest"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
)

var found = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func reader(t *testing.T, c *forgeapi.Client) *sites.Reader {
	t.Helper()
	r, err := sites.NewReader(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// one is the one finding of kind that r's site has in owner's repository.
func one(t *testing.T, r *sites.Reader, owner string, kind forge.FindingKind, cut string) (sites.FindingsAsk, forge.Finding) {
	t.Helper()
	repos := r.Repositories(t.Context(), []string{owner})[0]
	if len(repos.Rows) != 1 {
		t.Fatalf("Setup: Repositories = %+v, cut %q", repos.Rows, repos.Cut)
	}
	ask := sites.FindingsAsk{Repo: repos.Rows[0], Kind: kind}
	l := findings.Source{}.List(t.Context(), r, []sites.FindingsAsk{ask})[0]
	if len(l.Rows) != 1 || l.Cut != cut {
		t.Fatalf("%s: List = %+v, cut %q, want one finding and %q", kind, l.Rows, l.Cut, cut)
	}
	return ask, l.Rows[0]
}

func TestGitHubsFindings(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", Push: true, Admin: true})
	at := found.Format(time.RFC3339)
	add := func(class githubtest.AlertClass, more map[string]any) {
		record := map[string]any{"number": 4, "state": "open", "created_at": at, "updated_at": at, "html_url": "https://github.com/me/app/security/4"}
		for k, v := range more {
			record[k] = v
		}
		f.Security.Add("me/app", class, record)
	}
	add(githubtest.AlertCode, map[string]any{
		"tool": map[string]any{"name": "CodeQL"}, "rule": map[string]any{"id": "go/path", "description": "A path from outside", "severity": "error", "security_severity_level": "high"},
		"most_recent_instance": map[string]any{"location": map[string]any{"path": "main.go", "start_line": 7}},
	})
	add(githubtest.AlertDependabot, map[string]any{
		"dependency":             map[string]any{"package": map[string]any{"ecosystem": "go", "name": "x/net"}, "manifest_path": "go.mod"},
		"security_advisory":      map[string]any{"ghsa_id": "GHSA-1", "summary": "It hangs", "severity": "critical"},
		"security_vulnerability": map[string]any{"package": map[string]any{"ecosystem": "go", "name": "x/net"}, "severity": "critical"},
	})
	add(githubtest.AlertSecret, map[string]any{"secret_type": "a_token", "secret_type_display_name": "A Token", "validity": "active", "secret": "never read"})

	r := reader(t, f.Client(t, "ghp_test"))
	if kinds := (findings.Source{}).Kinds(r.Client()); len(kinds) != 3 {
		t.Errorf("Kinds = %v, want all three", kinds)
	}
	base := forge.Finding{Created: found, Updated: found, ID: "4", URL: "https://github.com/me/app/security/4", RepoID: 11}
	for kind, edit := range map[forge.FindingKind]func(*forge.Finding){
		forge.FindingCode: func(f *forge.Finding) {
			f.Tool, f.Rule, f.Title, f.Place, f.Severity, f.Rated = "CodeQL", "go/path", "A path from outside", "main.go:7", forge.SeverityHigh, true
		},
		forge.FindingDependency: func(f *forge.Finding) {
			f.Tool, f.Rule, f.Title, f.Place, f.Package, f.Severity, f.Rated = "Dependabot", "GHSA-1", "It hangs", "go.mod", "x/net", forge.SeverityCritical, true
		},
		forge.FindingSecret: func(f *forge.Finding) {
			f.Rule, f.Severity, f.Works, f.Leaked = "A Token", forge.SeverityUnknown, forge.Yes, true
		},
	} {
		want := base
		want.Kind = kind
		edit(&want)
		ask, got := one(t, r, "me", kind, "")
		if !got.Same(&want) {
			t.Errorf("%s:\n got %+v\nwant %+v", kind, got, want)
		}
		if ended, err := (findings.Source{}).Ended(t.Context(), r, ask, "4"); ended || err != nil {
			t.Errorf("%s: Ended = %v, %v, want it open", kind, ended, err)
		}
	}
	// GitHub lists private keys and passwords only where they are asked for.
	if !slices.ContainsFunc(f.Requests(), func(r githubtest.Request) bool {
		return strings.HasSuffix(r.Route, "/secret-scanning/alerts") && strings.Contains(r.Query, "rsa_private_key") && strings.Contains(r.Query, "password")
	}) {
		t.Error("no list of the generic secrets was asked for")
	}
	f.Security.SetState("me/app", githubtest.AlertCode, 4, "fixed")
	ask := sites.FindingsAsk{Kind: forge.FindingCode, Repo: r.Repositories(t.Context(), []string{"me"})[0].Rows[0]}
	if ended, err := (findings.Source{}).Ended(t.Context(), r, ask, "4"); !ended || err != nil {
		t.Errorf("a fixed one: Ended = %v, %v, want true", ended, err)
	}
	ask.Kind = forge.FindingSecret
	if ended, err := (findings.Source{}).Ended(t.Context(), r, ask, "5"); !ended || err != nil {
		t.Errorf("a secret the site no longer has: Ended = %v, %v, want true", ended, err)
	}
	f.Answer("GET /repos/me/app/code-scanning/alerts/4", http.StatusBadGateway, nil, "{}")
	ask.Kind = forge.FindingCode
	if ended, err := (findings.Source{}).Ended(t.Context(), r, ask, "4"); ended || err == nil {
		t.Errorf("without an answer: Ended = %v, %v, want an error", ended, err)
	}
}

// A tool that finds nothing but secrets hands them in as code scanning alerts.
func TestASecretFoundByAToolIsALeakedOne(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", Push: true, Admin: true})
	r := reader(t, f.Client(t, "ghp_test"))
	for tool, tc := range map[string]struct {
		tags   []string
		leaked bool
	}{"Gitleaks": {leaked: true}, "Trivy": {tags: []string{"secret", "security"}, leaked: true}, "CodeQL": {tags: []string{"security"}}} {
		f.Security.Add("me/app", githubtest.AlertCode, map[string]any{
			"number": 1, "state": "open", "created_at": found.Format(time.RFC3339), "tool": map[string]any{"name": tool}, "rule": map[string]any{"id": "a-key", "description": "It found hunter2", "severity": "warning", "tags": tc.tags},
		})
		if _, got := one(t, r, "me", forge.FindingCode, ""); got.Leaked != tc.leaked || (got.Title == "") != tc.leaked {
			t.Errorf("%s: leaked %v, title %q, want %v and no words of the tool about a secret", tool, got.Leaked, got.Title, tc.leaked)
		}
	}
}

func TestGitLabsFindings(t *testing.T) {
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
	f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "team/app", Name: "app", ID: 11, DefaultBranch: "main", AccessLevel: 40, Visibility: "private"})
	f.Security.Add(&gitlabtest.Vulnerability{
		Project: "team/app", Title: "A path from outside", Severity: "HIGH", State: "DETECTED", ReportType: "SAST", Scanner: "Semgrep", PrimaryID: "go.path", File: "main.go", DetectedAt: found, UpdatedAt: found,
	})
	r := reader(t, f.Client(t, "glpat-test"))
	ask, got := one(t, r, "team", forge.FindingCode, "")
	if got.Severity != forge.SeverityHigh || !got.Rated || got.Tool != "Semgrep" || got.Title != "A path from outside" || got.RepoID != 11 || !got.Created.Equal(found) {
		t.Errorf("List = %+v, want the high one of Semgrep", got)
	}
	if ended, err := (findings.Source{}).Ended(t.Context(), r, ask, got.ID); ended || err != nil {
		t.Errorf("Ended = %v, %v, want it open", ended, err)
	}
	// Below its highest plan GitLab gives no count, so nothing proves the list.
	f.Security.SetBelowUltimate(true)
	l := findings.Source{}.List(t.Context(), r, []sites.FindingsAsk{ask})[0]
	if l.Whole() {
		t.Errorf("List below the highest plan = %+v, want it named as not whole", l)
	}
}

func TestGiteaHasNone(t *testing.T) {
	f := giteatest.New(t, forgeapi.ProductGitea)
	f.SetUser(&giteatest.User{Login: "me", ID: 1})
	if kinds := (findings.Source{}).Kinds(f.Client(t, "token")); len(kinds) != 0 {
		t.Errorf("Kinds = %v, want none", kinds)
	}
}
