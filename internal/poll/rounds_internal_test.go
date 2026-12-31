package poll

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

func TestWhyARoundReadNothing(t *testing.T) {
	refused := forgeapi.KindUnauthorized.String()
	over, cancel := context.WithCancel(t.Context())
	cancel()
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
		"the store":              {err: ofStore(t.Context(), errors.New("x")), want: "store_unavailable"},
		"the time is over":       {err: ofStore(over, context.DeadlineExceeded), want: "timeout"},
		"anything else":          {err: errors.New("x"), want: "stopped"},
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
	s := keep.New(storetest.DB(t, keep.Parts()...))
	at := &keep.Connection{Key: "home", Kind: kind, Web: "https://git.example", Account: "me", AccountID: 1, Owners: owners, Shared: true}
	if err := s.SaveConnection(t.Context(), at, 0); err != nil {
		t.Fatal(err)
	}
	return &reader{at: *at, r: NewRounds(&Config{
		Store: s, Gate: &half.Gate{}, Logger: slog.New(slog.DiscardHandler), Choices: func() Choices { return Choices{Every: time.Minute} },
		Open:    func(context.Context, *keep.Connection) (*forgeapi.Client, error) { return open(), nil },
		Modules: func(*forgeapi.Client) Modules { return Modules{Findings: findings.Source{}} },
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

// TestARobotThatAPersonNamesHasNoWord has a person answer and then a robot of the
// settings, as a round reads it and as it is read back after a press.
func TestARobotThatAPersonNamesHasNoWord(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true})
	word := func(by string, hours int) githubtest.Word {
		return githubtest.Word{Author: by, AuthorType: "User", At: time.Now().Add(time.Duration(hours) * time.Hour)}
	}
	pr := githubtest.PullRequest{
		Number: 2, Title: "mine", Author: "me", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: "a1", BaseRef: "main", CreatedAt: time.Now().Add(-9 * time.Hour), UpdatedAt: time.Now().Add(-2 * time.Hour),
		Comments: 2, LastComments: []githubtest.Word{word("her", -3), word("Tidy", -2)},
	}
	f.Pulls.Add("me/app", &pr)
	d := readerOf(t, "github", []string{"me"}, func() *forgeapi.Client { return f.Client(t, "ghp_test") })
	d.r.c.Choices = func() Choices {
		return Choices{Every: time.Minute, Robot: func(login string) bool { return login == "Tidy" }}
	}
	by := func() string {
		t.Helper()
		known, err := d.r.c.Store.Known(t.Context(), d.at.ID)
		if err != nil || len(known) != 1 {
			t.Fatalf("Known = %v, %v", known, err)
		}
		for _, h := range known {
			if h.Item.LastWord != nil {
				return h.Item.LastWord.By
			}
		}
		return ""
	}
	if d.turn(t.Context(), true); by() != "her" {
		t.Errorf("after a round the last word is %q's, want hers", by())
	}
	pr.Comments, pr.UpdatedAt = 4, time.Now()
	pr.LastComments = []githubtest.Word{word("him", -1), word("Tidy", 0)}
	f.Pulls.Set("me/app", &pr)
	reader, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test"))
	if err != nil {
		t.Fatal(err)
	}
	repos, err := d.r.c.Store.Repositories(t.Context(), d.at.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.r.Reread(t.Context(), &d.at, reader, &keep.Target{Repo: repos[0], Kind: string(forge.KindPullRequest), ID: 2}); err != nil {
		t.Fatal(err)
	}
	if by() != "him" {
		t.Errorf("read back the last word is %q's, want his", by())
	}
}

// TestAChangedChoiceIsJudgedFromWhatIsStored calls an item idle earlier, without
// asking any site.
func TestAChangedChoiceIsJudgedFromWhatIsStored(t *testing.T) {
	d := readerOf(t, "github", []string{"me"}, func() *forgeapi.Client { t.Error("a site is asked"); return nil })
	s := d.r.c.Store
	if err := s.SaveRepositories(t.Context(), d.at.Site, d.at.ID, "me", time.Now(), []forge.Repo{{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main"}}); err != nil {
		t.Fatal(err)
	}
	it := forge.Item{
		Repo: "me/app", RepoRef: "v1.a", RepoID: 11, Owner: "me", Kind: forge.KindIssue, Number: 1, Title: "t", Author: "me", Why: forge.Why{Owner: true},
		Created: time.Now().Add(-9 * day), Updated: time.Now().Add(-5 * day),
	}
	if err := s.SaveItems(t.Context(), d.at.Site, d.at.ID, []forge.Held{{Item: it, Asked: time.Now()}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ days, waits int }{{30, 0}, {3, 1}} {
		d.r.c.Choices = func() Choices { return Choices{IdleAfter: time.Duration(step.days) * day} }
		d.r.Rejudge(t.Context())
		if all, err := s.Needs(t.Context(), keep.Everyone); err != nil || len(all) != step.waits {
			t.Errorf("idle after %d days: %+v waits, %v, want %d", step.days, all, err, step.waits)
		}
	}
}

// TestTheBeginningOfATrouble has a site fail in several ways, and then answer.
func TestTheBeginningOfATrouble(t *testing.T) {
	d := readerOf(t, "github", nil, nil)
	var was time.Time
	for i, step := range []struct {
		why   string
		stays bool
	}{{"timeout", false}, {"unreachable", true}, {"half_used", false}, {"store_unavailable", false}, {"unauthorized", false}, {"reconnect_required", true}, {"timeout", false}, {"", false}, {"timeout", false}} {
		time.Sleep(2 * time.Millisecond)
		d.settle(&Told{}, true, step.why, time.Minute, nil)
		if d.standing.Trouble != step.why || d.standing.Since.Equal(was) != step.stays {
			t.Errorf("step %d, %q: since %v, before that since %v", i, step.why, d.standing.Since, was)
		}
		was = d.standing.Since
	}
}

// TestAFullDiskIsNoSiteThatIsAway has the store take nothing while the site answers.
func TestAFullDiskIsNoSiteThatIsAway(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	d := readerOf(t, "github", nil, func() *forgeapi.Client { return f.Client(t, "ghp_test") })
	if err := d.r.c.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `update sites set runs_until = 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if d.turn(t.Context(), true); d.standing.Trouble != "" {
		t.Fatalf("before = %+v", d.standing)
	}
	if from, err := d.r.c.Store.FirstRuns(t.Context(), d.at.Site, time.Now()); err != nil || !from.Equal(keep.RunsFrom(time.Now())) {
		t.Errorf("once all is read the next first reading begins at %v, %v", from, err)
	}
	undo := storetest.RefuseSaves(t, d.r.c.Store.DB(), sqlitestore.ErrFull)
	if d.turn(t.Context(), true); d.standing.Trouble != StoreFailed {
		t.Errorf("the trouble = %q", d.standing.Trouble)
	}
	undo()
	if d.turn(t.Context(), true); d.standing.Trouble != "" {
		t.Errorf("after = %+v", d.standing)
	}
}

// TestAListCutStaysCutUntilAllIsReadAgain has a look come between two whole rounds.
func TestAListCutStaysCutUntilAllIsReadAgain(t *testing.T) {
	d := readerOf(t, "github", nil, nil)
	var log bytes.Buffer
	d.r.c.Logger = slog.New(slog.NewTextHandler(&log, nil))
	repo, err := forgeapi.RepoAt(forgeapi.FamilyGitHub, "me/app")
	if err != nil {
		t.Fatal(err)
	}
	cut, none := &Told{Whole: 1, Cut: map[string]string{keep.RunsOf(repo.Encode()): "timeout", "issues of me": "timeout", "c": forgeapi.CodeFeatureOff}}, &Told{Whole: 1}
	for i, step := range []struct {
		told *Told
		all  bool
		why  string
		want int
		says string
	}{
		{cut, true, "", 2, `poll.lists.cut connection=home lists="[issues of me: timeout runs me/app: timeout]"`},
		{none, false, "", 2, ""},
		{&Told{}, true, "unreachable", 2, `poll.connection.failed connection=home reason=unreachable stopped=false error="no route"`},
		{none, false, "", 2, "poll.connection.recovered connection=home reason=unreachable"},
		{none, true, "", 0, "poll.lists.whole connection=home"},
		{cut, false, "", 2, "poll.lists.cut"},
		{none, false, "", 0, "poll.lists.whole"},
		{&Told{Whole: 1, Empty: []string{"mee"}}, true, "", 0, "poll.owners.empty connection=home owners=[mee]"},
		{&Told{Whole: 1, Empty: []string{"mee"}}, true, "", 0, ""},
		{none, true, "", 0, ""},
	} {
		log.Reset()
		err = nil
		if step.why != "" {
			err = errors.New("no route")
		}
		if d.settle(step.told, step.all, step.why, time.Minute, err); d.standing.Cut != step.want {
			t.Errorf("step %d: %d lists are cut, want %d", i, d.standing.Cut, step.want)
		}
		if !strings.Contains(log.String(), step.says) || (step.says == "") != (log.Len() == 0) {
			t.Errorf("step %d says %q, want %q", i, log.String(), step.says)
		}
	}
}

// TestAFirstRoundHasADeadline has the first round hang in the opening of the client.
func TestAFirstRoundHasADeadline(t *testing.T) {
	opening, open := make(chan struct{}), make(chan struct{})
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	d := readerOf(t, "github", nil, func() *forgeapi.Client {
		close(opening)
		<-open
		return f.Client(t, "ghp_test")
	})
	d.r.readers[1] = d
	reading := func(what string, last, deadline time.Time) {
		t.Helper()
		if all := d.r.Readings(); len(all) != 1 || all[0].Connection != "home" || !all[0].Last.Equal(last) || !all[0].Deadline.Equal(deadline) {
			t.Errorf("%s = %+v, want read at %v and by %v", what, all, last, deadline)
		}
	}
	reading("before", time.Time{}, time.Time{})
	began, over := time.Now(), make(chan struct{})
	go func() { defer close(over); d.turn(t.Context(), true) }()
	<-opening
	if all := d.r.Readings(); all[0].Deadline.Before(began.Add(Longest)) || all[0].Deadline.After(time.Now().Add(Longest)) {
		t.Errorf("under way = %+v, want its end within %v", all, Longest)
	}
	if st, _ := d.r.Standing(1); st.Now == nil || st.Now.Step != StepAccount || st.Now.Began.Before(began) {
		t.Errorf("under way it stands at %+v, want the round and its step", st.Now)
	}
	heard := func(string, ...string) {
		if st, _ := d.r.Standing(1); st.Now != nil {
			t.Errorf("told of the end, somebody reads %+v", st.Now)
		}
	}
	d.r.moved.Store(&heard)
	close(open)
	<-over
	reading("after it", d.standing.Read, d.standing.Next.Add(Longest))
	d.settle(&Told{}, true, "unauthorized", 0, nil)
	reading("once it has stopped", d.standing.Read, time.Time{})
}

// TestAWalkOfAllDaysThatWasCutIsTold has yesterday's walk not whole, while each
// shorter one is.
func TestAWalkOfAllDaysThatWasCutIsTold(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	d := readerOf(t, "github", nil, func() *forgeapi.Client { return f.Client(t, "ghp_test") })
	s := d.r.c.Store
	for i, tc := range []struct {
		ago   time.Duration
		whole bool
		want  int
	}{{30 * time.Hour, true, 0}, {time.Hour, false, 1}, {25 * time.Hour, false, 0}} {
		if i == 2 {
			// A day later all of them are tried again.
			if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, `update reads set asked_at = ? where list = ?`, time.Now().Add(-tc.ago).UnixMilli(), keep.DaysOfRuns)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		} else if err := s.SaveRead(t.Context(), d.at.ID, keep.DaysOfRuns, time.Now().Add(-tc.ago), tc.whole, ""); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			continue
		}
		if d.turn(t.Context(), true); d.standing.Trouble != "" || d.standing.Cut != tc.want {
			t.Errorf("step %d: %d lists are cut, %q, want %d", i, d.standing.Cut, d.standing.Trouble, tc.want)
		}
	}
}

// TestAFullStoreEndsNoRound has no room for the runs of a repository whose issue is
// read all the same. With room again they come.
func TestAFullStoreEndsNoRound(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true})
	now := time.Now()
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "hers", Author: "her", AuthorType: "User", State: "open", CreatedAt: now, UpdatedAt: now})
	f.Actions.AddRun(&githubtest.WorkflowRun{
		Repo: "me/app", RepoID: 11, ID: 1, RunNumber: 1, WorkflowID: 5, Path: ".github/workflows/ci.yaml", Name: "ci", HeadBranch: "main",
		HeadSHA: "a1", Event: "push", Status: "completed", Conclusion: "failure", CreatedAt: now, UpdatedAt: now,
	})
	d := readerOf(t, "github", []string{"me"}, func() *forgeapi.Client { return f.Client(t, "ghp_test") })
	s := d.r.c.Store
	for _, tc := range []struct {
		limit     int64
		cut, runs int
	}{{64 << 10, 1, 0}, {64 << 20, 0, 1}} {
		if err := s.Limit(t.Context(), tc.limit); err != nil {
			t.Fatal(err)
		}
		d.turn(t.Context(), true)
		runs, err1 := s.Runs(t.Context())
		waits, err2 := s.Needs(t.Context(), keep.Everyone)
		if err := errors.Join(err1, err2); err != nil || d.standing.Trouble != "" || (d.standing.Cut > 0) != (tc.cut > 0) || len(runs) != tc.runs || len(waits) != 1+tc.runs {
			t.Errorf("with %d bytes: %+v, %d runs, %d wait, %v", tc.limit, d.standing, len(runs), len(waits), err)
		}
	}
}

// TestANamedBranchCountsAtOnce names a branch on which a run has failed, and takes the
// name away, while no site is asked.
func TestANamedBranchCountsAtOnce(t *testing.T) {
	d := readerOf(t, "github", []string{"me"}, func() *forgeapi.Client { t.Error("a site is asked"); return nil })
	s := d.r.c.Store
	if err := s.SaveRepositories(t.Context(), d.at.Site, d.at.ID, "me", time.Now(), []forge.Repo{{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main"}}); err != nil {
		t.Fatal(err)
	}
	run := forge.Run{RepoID: 11, ID: 1, Workflow: "ci", Name: "ci", Branch: "next", Trigger: forge.TriggerOther, Verdict: forge.VerdictFailing, Started: time.Now(), Created: time.Now()}
	if _, err := s.SaveRuns(t.Context(), d.at.Site, time.Now(), []forge.Run{run}); err != nil {
		t.Fatal(err)
	}
	for _, named := range [][]string{nil, {"next"}, nil} {
		d.r.c.Choices = func() Choices { return Choices{Branches: func(string) []string { return named }} }
		d.r.Rejudge(t.Context())
		if all, err := s.Needs(t.Context(), keep.Everyone); err != nil || len(all) != len(named) {
			t.Errorf("with %q named %+v waits, %v", named, all, err)
		}
	}
}

// TestEachRoundReadsTheQueues has a pull request in line.
func TestEachRoundReadsTheQueues(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", Push: true})
	pr := githubtest.PullRequest{
		Number: 1, Title: "t", Author: "me", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: "a1", BaseRef: "main", CreatedAt: time.Now(), UpdatedAt: time.Now(), MergeQueue: true,
		QueueEntry: &githubtest.QueueEntry{EnqueuedAt: time.Now(), State: "QUEUED", Position: 1},
	}
	f.Pulls.Add("me/app", &pr)
	d := readerOf(t, "github", []string{"me"}, func() *forgeapi.Client { return f.Client(t, "ghp_test") })
	d.r.c.Modules = func(*forgeapi.Client) Modules { return Modules{Queues: mergequeue.Source{}} }
	in := func() int {
		t.Helper()
		all, _, err := d.r.c.Store.Queues(t.Context(), keep.Everyone, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	if d.turn(t.Context(), true); in() != 1 {
		t.Errorf("after a whole round %d stand in line, want one", in())
	}
	pr.QueueEntry = nil
	f.Pulls.Set("me/app", &pr)
	if d.turn(t.Context(), false); in() != 0 {
		t.Errorf("after a look for changes %d stand in line, want none", in())
	}
}
