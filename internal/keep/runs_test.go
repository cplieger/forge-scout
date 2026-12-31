package keep_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
)

func ran(id int64, branch string, v forge.Verdict, by forge.Trigger) forge.Run {
	return forge.Run{
		Created: at(1), Started: at(2), Workflow: "ci.yaml", Name: "ci", Branch: branch, Head: "a1", URL: "https://github.com/me/app/actions/runs/1",
		Trigger: by, Verdict: v, RepoID: 11, ID: id, Waiting: v == forge.VerdictPending,
	}
}

// app is repository 11 of connection first.
func app(t *testing.T, s *keep.Store, site, first int64) {
	t.Helper()
	repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main"}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(0), []forge.Repo{repo}); err != nil {
		t.Fatalf("SaveRepositories = %v", err)
	}
}

func TestRunsComeBackAsTheyWereSaved(t *testing.T) {
	s, site, first, second := store(t)
	app(t, s, site, first)
	const pass, pending = forge.VerdictPassing, forge.VerdictPending
	all := []forge.Run{
		ran(1, "main", pass, forge.TriggerPush), ran(2, "v1.2.3", pending, forge.TriggerSchedule), ran(3, "next", pass, forge.TriggerManual),
		ran(4, "main", pending, forge.TriggerPullRequest),
	}
	all[0].Number, all[0].Took = 1060, 90*time.Second
	saved := func(asked time.Time, runs ...forge.Run) int64 {
		t.Helper()
		n, err := s.SaveRuns(t.Context(), site, asked, runs)
		if err != nil {
			t.Fatalf("SaveRuns = %v", err)
		}
		return n
	}
	if n := saved(at(5), all...); n != 4 {
		t.Errorf("SaveRuns wrote %d, want 4", n)
	}
	if n := saved(at(6), all...); n != 0 {
		t.Errorf("SaveRuns of the same wrote %d, want 0", n)
	}
	older, newer := all[0], all[0]
	older.Verdict, newer.Verdict = forge.VerdictCancelled, forge.VerdictFailing
	if n := saved(at(9), newer) + saved(at(8), older); n != 1 {
		t.Errorf("a newer and then an older answer wrote %d, want 1", n)
	}
	all[0] = newer
	judging, err := s.JudgingRuns(t.Context(), first)
	if err != nil || !reflect.DeepEqual(judging, all[:2]) {
		t.Errorf("JudgingRuns = %+v, %v, want the default branch's and the version's own", judging, err)
	}
	held, err := s.PendingRuns(t.Context(), first)
	if err != nil || !reflect.DeepEqual(held, []forge.Run{all[1], all[3]}) {
		t.Errorf("PendingRuns = %+v, %v, want runs 2 and 4", held, err)
	}
	if others, err := s.PendingRuns(t.Context(), second); err != nil || len(others) != 0 {
		t.Errorf("another connection's PendingRuns = %+v, %v, want none", others, err)
	}
	if err := s.DropRun(t.Context(), site, 11, 2); err != nil {
		t.Fatal(err)
	}
	if held, _ = s.PendingRuns(t.Context(), first); slices.ContainsFunc(held, func(r forge.Run) bool { return r.ID == 2 }) {
		t.Error("run 2 is still there")
	}
}

func TestARepositoryThatLeavesTakesItsRuns(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	if _, err := s.SaveRuns(t.Context(), site, at(1), []forge.Run{ran(1, "main", forge.VerdictPassing, forge.TriggerOther)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRunWalk(t.Context(), site, first, 11, at(3)); err != nil {
		t.Fatal(err)
	}
	if walks, err := s.RunWalks(t.Context(), first); err != nil || !walks[11].Equal(at(3)) {
		t.Errorf("RunWalks = %v, %v, want repository 11 from %v", walks, err, at(3))
	}
	gone, err := s.Repositories(t.Context(), first)
	if err != nil || len(gone) != 1 {
		t.Fatalf("Setup: Repositories = %v, %v, want one", gone, err)
	}
	for _, list := range []string{keep.RunsOf(gone[0].Ref), keep.WorkflowsOf(gone[0].Ref), keep.RepositorysList(forge.KindIssue, gone[0].Ref), keep.RepositoriesOf("me"), keep.OwnersList(forge.KindIssue, "me")} {
		if err := s.SaveRead(t.Context(), first, list, at(3), true, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DropRepositories(t.Context(), site, first, gone, []string{"me"}); err != nil {
		t.Fatal(err)
	}
	if n := rows(t, s, "repositories") + rows(t, s, "runs") + rows(t, s, "run_walks") + rows(t, s, "reads"); n != 0 {
		t.Errorf("%d rows are left of a repository that is gone", n)
	}
}

func TestReadsKeepTheFirstAndTheLastWholeTime(t *testing.T) {
	s, _, first, _ := store(t)
	for _, r := range []struct {
		at  int
		cut string
	}{{1, "timeout"}, {2, ""}, {3, "overlooked"}, {5, "timeout"}, {4, ""}} {
		if err := s.SaveRead(t.Context(), first, "x", at(r.at), r.cut != "timeout", r.cut); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Reads(t.Context(), first)
	if want := (keep.Read{Asked: at(5), FirstWhole: at(2), Whole: at(3), Cut: "timeout"}); err != nil || got["x"] != want {
		t.Errorf("Reads = %+v, %v, want %+v", got["x"], err, want)
	}
}

func TestOldRunsGo(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	const day = 24 * 60
	old := func(id int64, days int, branch string, v forge.Verdict, by forge.Trigger) forge.Run {
		r := ran(id, branch, v, by)
		r.Created, r.Started = at(-days*day), at(-days*day)
		return r
	}
	const pass, pending, other = forge.VerdictPassing, forge.VerdictPending, forge.TriggerOther
	if _, err := s.SaveRuns(t.Context(), site, at(1), []forge.Run{
		old(1, 9, "next", pass, other), old(2, 11, "next", pass, other), old(3, 11, "next", pending, other), old(4, 11, "main", pass, forge.TriggerPullRequest),
		old(5, 63, "main", pass, other), old(6, 63, "v1.2.3", pass, other), old(7, 65, "main", pass, other), old(8, 65, "next", pending, other),
	}); err != nil {
		t.Fatal(err)
	}
	again := old(9, 65, "main", forge.VerdictFailing, other)
	again.Started = at(0)
	if _, err := s.SaveRuns(t.Context(), site, at(1), []forge.Run{again}); err != nil {
		t.Fatal(err)
	}
	if err := s.DropOldRuns(t.Context(), site, at(0)); err != nil {
		t.Fatal(err)
	}
	var left []int64
	if err := s.DB().Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		left, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (id int64, err error) { return id, r.Scan(&id) }, "select id from runs order by id")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := []int64{1, 3, 5, 6, 9}; !slices.Equal(left, want) {
		t.Errorf("runs %v are left, want %v", left, want)
	}
}

func TestARunStartedAgainKeepsHowItWent(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	const pass, fail, pending, cancelled = forge.VerdictPassing, forge.VerdictFailing, forge.VerdictPending, forge.VerdictCancelled
	for i, step := range []struct {
		verdict forge.Verdict
		want    []forge.Verdict
	}{
		{fail, []forge.Verdict{fail}},
		{pending, []forge.Verdict{fail, pending}},
		{cancelled, []forge.Verdict{fail, cancelled}},
		{pending, []forge.Verdict{fail, pending}},
		{pass, []forge.Verdict{pass}},
		{pending, []forge.Verdict{pass, pending}},
	} {
		r := ran(1, "main", step.verdict, forge.TriggerOther)
		r.Started = at(10 * i)
		if _, err := s.SaveRuns(t.Context(), site, at(10*i), []forge.Run{r}); err != nil {
			t.Fatal(err)
		}
		all, err := s.JudgingRuns(t.Context(), first)
		if err != nil {
			t.Fatal(err)
		}
		var got []forge.Verdict
		for j := range all {
			got = append(got, all[j].Verdict)
		}
		if !slices.Equal(got, step.want) || !all[len(all)-1].Started.Equal(r.Started) || len(all) == 2 && !all[0].Started.Before(r.Started) {
			t.Errorf("step %d: %+v, want the attempts %v", i, all, step.want)
		}
	}
}

// TestAFullStoreTakesNoMoreRuns gives the file a limit it has reached. What a person
// changes still goes in, and with more room the runs do too.
func TestAFullStoreTakesNoMoreRuns(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	limit := func(bytes int64) {
		t.Helper()
		if err := s.Limit(t.Context(), bytes); err != nil {
			t.Fatal(err)
		}
		if state, err := s.State(t.Context()); err != nil || state.MaxBytes != bytes || slices.ContainsFunc(state.Conditions, func(c health.Condition) bool { return c.Code == sqlitestore.CondFull }) != (bytes == 64<<10) {
			t.Errorf("with %d bytes the file is %+v, %v", bytes, state, err)
		}
	}
	runs := []forge.Run{ran(1, "main", forge.VerdictPassing, forge.TriggerOther)}
	limit(64 << 10)
	if _, err := s.SaveRuns(t.Context(), site, at(1), runs); !errors.Is(err, sqlitestore.ErrFull) {
		t.Errorf("SaveRuns = %v, want it refused", err)
	}
	many := make([]forge.Repo, 500)
	for i := range many {
		many[i] = forge.Repo{ForgeID: int64(100 + i), Ref: "v1." + strconv.Itoa(i), Path: "me/" + strings.Repeat("long", 50) + strconv.Itoa(i), Owner: "me"}
	}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(1), many); err != nil {
		t.Errorf("what else is stored = %v", err)
	}
	// A file that is larger than its new limit has room for the rest as well.
	enlarge(t, s, 10<<20)
	limit(64 << 10)
	for i := range many {
		many[i].ForgeID, many[i].Ref, many[i].Path = many[i].ForgeID+1000, many[i].Ref+"b", many[i].Path+"b"
	}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(2), many); err != nil {
		t.Errorf("what else is stored in a file above its limit = %v", err)
	}
	limit(64 << 20)
	if n, err := s.SaveRuns(t.Context(), site, at(1), runs); err != nil || n != 1 {
		t.Errorf("with more room SaveRuns = %d, %v", n, err)
	}
	limit(64 << 10)
	runs = []forge.Run{ran(1, "main", forge.VerdictFailing, forge.TriggerOther), ran(2, "main", forge.VerdictPassing, forge.TriggerOther)}
	if n, err := s.SaveRuns(t.Context(), site, at(3), runs); !errors.Is(err, sqlitestore.ErrFull) || n != 1 {
		t.Errorf("a known one and a new one: SaveRuns = %d, %v, want the first taken", n, err)
	}
	if n, err := s.SaveRuns(t.Context(), site, at(4), []forge.Run{ran(1, "main", forge.VerdictPassing, forge.TriggerOther)}); err != nil || n != 1 {
		t.Errorf("a known one alone: SaveRuns = %d, %v", n, err)
	}
	if all, err := s.Runs(t.Context()); err != nil || len(all) != 1 || all[0].Verdict != forge.VerdictPassing {
		t.Errorf("the runs = %+v, %v, want the first as it went last", all, err)
	}
}

// enlarge makes the file of s larger by bytes.
func enlarge(t *testing.T, s *keep.Store, bytes int) {
	t.Helper()
	if err := s.Limit(t.Context(), 1<<30); err != nil {
		t.Fatal(err)
	}
	if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `with recursive n(i) as (select 1 union all select i + 1 from n where i < ?)
			insert into batches(kind, verb, who, owner, began_at, state, reason) select 'act', 'close', 'x', '', 1, 'done', hex(zeroblob(512)) from n`, bytes>>10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
