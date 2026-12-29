package poll

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
	"github.com/cplieger/go/sqlitestore/storetest"
)

func TestWhyARoundReadNothing(t *testing.T) {
	refused := forgeapi.KindUnauthorized.String()
	for name, tc := range map[string]struct {
		told Told
		err  error
		want string
	}{
		"all read":               {told: Told{Whole: 3}},
		"nothing to read":        {},
		"a list cut":             {told: Told{Whole: 1, Cut: map[string]string{"a": "timeout"}}},
		"every list cut":         {told: Told{Cut: map[string]string{"a": "timeout", "b": "half_used"}}, want: "half_used"},
		"the token refused once": {told: Told{Whole: 1, Cut: map[string]string{"a": refused}}, want: refused},
		"the site is away":       {err: &forgeapi.Error{Code: forgeapi.CodeUnreachable}, want: forgeapi.CodeUnreachable},
		"the store":              {err: errors.New("x"), want: "stopped"},
	} {
		if got := trouble(&tc.told, tc.err); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestAListThatASiteDoesNotHaveIsNotMissed(t *testing.T) {
	told := Told{Cut: map[string]string{"a": forgeapi.CodeFeatureOff, "b": "timeout", "c": forgeapi.CodeTierRequired, "d": sites.NotProven}}
	if n := told.missed(""); n != 1 {
		t.Errorf("%d lists are missed, want the one that timed out", n)
	}
}

func TestHowLongARoundWaits(t *testing.T) {
	const minute = time.Minute
	d := &reader{r: NewRounds(&Config{Choices: func() Choices { return Choices{Every: 10 * minute} }})}
	for i, step := range []struct {
		why      string
		err      error
		from, to time.Duration
	}{
		{"", nil, 9 * minute, 11 * minute},
		{"timeout", nil, minute, minute},
		{"timeout", nil, 2 * minute, 2 * minute},
		{"timeout", nil, 4 * minute, 4 * minute},
		{"timeout", nil, 8 * minute, 8 * minute},
		{"timeout", nil, 15 * minute, 15 * minute},
		{"timeout", nil, 15 * minute, 15 * minute},
		{"rate_limited", &forgeapi.Error{RetryAfter: 40 * minute}, 40 * minute, 40 * minute},
		{"", nil, 9 * minute, 11 * minute},
		{"timeout", nil, minute, minute},
		{forgeapi.CodeReconnectRequired, nil, 5 * minute, 5 * minute},
		{forgeapi.CodeReconnectRequired, nil, 30 * minute, 30 * minute},
		{forgeapi.CodeReconnectRequired, nil, 0, 0},
		{"", nil, 9 * minute, 11 * minute},
		{forgeapi.CodeReconnectRequired, nil, 5 * minute, 5 * minute},
	} {
		if got := d.wait(step.why, step.err); got < step.from || got > step.to {
			t.Errorf("step %d, %q: waits %v, want %v to %v", i, step.why, got, step.from, step.to)
		}
	}
}

// readerOf reads a site through open, whenever a test says so.
func readerOf(t *testing.T, kind string, owners []string, open func() *forgeapi.Client) *reader {
	t.Helper()
	s := keep.New(storetest.DB(t, keep.Part))
	at := &keep.Connection{Key: "home", Kind: kind, Web: "https://git.example", Account: "me", AccountID: 1, Owners: owners}
	if err := s.SaveConnection(t.Context(), at, 0); err != nil {
		t.Fatal(err)
	}
	return &reader{at: *at, r: NewRounds(&Config{
		Store: s, Gate: &half.Gate{}, Logger: slog.New(slog.DiscardHandler), Choices: func() Choices { return Choices{Every: time.Minute} },
		Open:    func(context.Context, *keep.Connection) (*forgeapi.Client, error) { return open(), nil },
		Modules: func(*forgeapi.Client) (WorkflowSource, FindingSource) { return nil, findings.Source{} },
	})}
}

// TestAGitLabWithoutUltimateHasItsDaysOfRunsReadAgain starts an old pipeline
// again, which only a reading of all days finds.
func TestAGitLabWithoutUltimateHasItsDaysOfRunsReadAgain(t *testing.T) {
	now := time.Now()
	var client *forgeapi.Client
	gitLab := func(first string) {
		t.Helper()
		f := gitlabtest.New(t)
		f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
		f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
		f.AddProject(&gitlabtest.Project{Path: "team/app", Name: "app", ID: 21, DefaultBranch: "main", Visibility: "private"})
		f.Security.SetBelowUltimate(true)
		f.Pipelines.Add(21, &gitlabtest.Pipeline{ID: 1, IID: 1, Ref: "main", SHA: "a1", Source: "push", Status: first, CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now.Add(-47 * time.Hour)})
		f.Pipelines.Add(21, &gitlabtest.Pipeline{ID: 2, IID: 2, Ref: "side", SHA: "b2", Source: "push", Status: "success", CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)})
		client = f.Client(t, "glpat-test")
	}
	gitLab("success")
	d := readerOf(t, "gitlab", []string{"team"}, func() *forgeapi.Client { return client })
	verdict := func() (v forge.Verdict) {
		t.Helper()
		all, err := d.r.c.Store.JudgingRuns(t.Context(), d.at.ID)
		if err != nil {
			t.Fatal(err)
		}
		for i := range all {
			if all[i].ID == 1 {
				v = all[i].Verdict
			}
		}
		return v
	}
	d.turn(t.Context(), true)
	if v := verdict(); v != forge.VerdictPassing || d.standing.Trouble != "" || d.standing.Whole.IsZero() {
		t.Fatalf("after the first round pipeline 1 is %q, and the reading stands %+v", v, d.standing)
	}
	gitLab("failed")
	d.drop()
	if err := d.open(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := d.read(t.Context(), now.Add(25*time.Hour), true, &Told{}); err != nil {
		t.Fatal(err)
	}
	if v := verdict(); v != forge.VerdictFailing {
		t.Errorf("a day later pipeline 1 is %q, want it failing", v)
	}
}

// TestALookWithOneListCutHasReadSomething has no repository of its own, so that
// nothing but the lists of items is read.
func TestALookWithOneListCutHasReadSomething(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "lib", ID: 31, Owner: forgeapi.Owner{Login: "her", ForgeID: 9, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true})
	f.Issues.Add("her/lib", &githubtest.Issue{Number: 1, ID: 1, Title: "mine", Author: "me", AuthorType: "User", State: "open", CreatedAt: time.Now().Add(-time.Hour), UpdatedAt: time.Now().Add(-time.Hour)})
	refused := true
	once := forgeapi.WithAttemptHook(forgeapi.AttemptHook{Before: func(_ context.Context, a forgeapi.Attempt) error {
		if a.Op == "ListMyIssues" && !refused {
			refused = true
			return errors.New("refused")
		}
		return nil
	}})
	d := readerOf(t, "github", nil, func() *forgeapi.Client { return f.Client(t, "ghp_test", once) })
	if d.turn(t.Context(), true); d.standing.Trouble != "" || d.standing.Cut != 0 {
		t.Fatalf("the first round stands %+v", d.standing)
	}
	refused = false
	if d.turn(t.Context(), false); d.standing.Trouble != "" || d.standing.Cut != 1 {
		t.Errorf("a look with one list cut stands %+v, want one list missed and no trouble", d.standing)
	}
}

// TestASaveDuringTheLastTryIsNotMissed saves a connection while its reading is
// under way, which then stops.
func TestASaveDuringTheLastTryIsNotMissed(t *testing.T) {
	d := &reader{wake: make(chan struct{}, 1), at: keep.Connection{ID: 1, Binding: 7}, revision: 1}
	r := &Rounds{readers: map[int64]*reader{1: d}}
	for _, step := range []struct {
		revision int64
		wakes    int
	}{{1, 0}, {2, 1}} {
		r.follow(t.Context(), []keep.Connection{{ID: 1, Binding: 7, Revision: step.revision}})
		if len(d.wake) != step.wakes {
			t.Errorf("revision %d: %d rounds begin, want %d", step.revision, len(d.wake), step.wakes)
		}
	}
}
