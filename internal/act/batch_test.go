package act

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// runsBatches has s do its batches until the test or stop ends that.
func runsBatches(t *testing.T, s *Service) (stop func()) {
	t.Helper()
	s.between = time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.RunBatches(ctx) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func closes(ids ...view.ID) httpwire.Call[none, none, ManyRequest, none] {
	c := httpwire.Call[none, none, ManyRequest, none]{Body: ManyRequest{Verb: verbClose}}
	for _, id := range ids {
		c.Body.Steps = append(c.Body.Steps, Step{Kind: anIssue, ID: id})
	}
	return c
}

func byID(id view.ID) httpwire.Call[TargetParams, none, none, none] {
	return httpwire.Call[TargetParams, none, none, none]{Params: TargetParams{ID: id}}
}

// ends waits for the end of a job.
func ends(t *testing.T, s *Service, id view.ID) JobDetail {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		d, err := s.jobGet(t.Context(), byID(id))
		if err != nil {
			t.Fatal(err)
		}
		if d.EndedAt != nil {
			return d
		}
		if time.Now().After(deadline) {
			t.Fatalf("the job still runs: %+v", d)
		}
	}
}

func codeOf(err error) errcode.Code {
	if e, ok := errors.AsType[*httpwire.Error](err); ok {
		return e.Code
	}
	return ""
}

// TestSeveralThingsAreDoneOneAfterTheOther closes an issue, one that nobody knows,
// and a pull request.
func TestSeveralThingsAreDoneOneAfterTheOther(t *testing.T) {
	s, f, id := atWork(t)
	runsBatches(t, s)
	ask := closes(view.ID(id), "1.11.9")
	ask.Body.Steps = append(ask.Body.Steps, Step{Kind: aPull, ID: pull})
	before := len(f.Requests())
	got, err := s.actMany(t.Context(), ask)
	if err != nil || got.State != "running" || got.Kind != jobAct || got.Verb != "close" {
		t.Fatalf("the start = %+v, %v", got, err)
	}
	d := ends(t, s, got.ID)
	if d.State != "done" || d.Who != "kim" || d.Cancellable || d.Counts != (Counts{Done: 2, Refused: 1}) {
		t.Errorf("the job = %+v", d.Job)
	}
	for i, want := range []struct {
		title  view.Text
		result StepResult
		reason view.Text
	}{{"one", "done", ""}, {"", "refused", "target_unknown"}, {"two", "done", ""}} {
		if at := d.Steps[i]; at.Title != want.title || at.Result != want.result || at.Reason != want.reason || (at.Action == "") != (want.title == "") {
			t.Errorf("step %d = %+v, want %+v", i, at, want)
		}
	}
	if sent := changes(f, before); !slices.Equal(sent, []string{"PATCH /repos/me/app/issues/1", "PATCH /repos/me/app/pulls/2"}) {
		t.Errorf("%q was sent", sent)
	}
	if again, err := s.actMany(t.Context(), closes("1.11.9")); err != nil {
		t.Errorf("a start after the end = %+v, %v", again, err)
	} else {
		ends(t, s, again.ID)
	}
}

// TestSeveralMergesAreFollowed merges two at GitHub, which finishes each after its
// answer. The job says so, and later how they ended.
func TestSeveralMergesAreFollowed(t *testing.T) {
	s, f, _ := atWork(t)
	asked := map[string]int{}
	s.May = func(_ context.Context, right string) (bool, error) {
		if right != "settings" {
			asked[right]++
		}
		return true, nil
	}
	runsBatches(t, s)
	ask := httpwire.Call[none, none, MergeManyRequest, none]{Body: MergeManyRequest{Verb: verbMerge, Steps: MergeSteps{{ID: pull, Head: head, Target: "next"}, {ID: pull, Head: head, Target: "main"}}}}
	got, err := s.mergeMany(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	d := ends(t, s, got.ID)
	if d.State != "done" || d.Kind != jobMerge || d.Steps[0].Reason != "merge_target_changed" || d.Steps[1].Result != "pending" {
		t.Fatalf("the job = %+v", d)
	}
	if _, err := s.follow(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if d = ends(t, s, got.ID); d.Counts != (Counts{Done: 1, Refused: 1}) || f.Pulls.Get("me/app", 2).State != "MERGED" {
		t.Errorf("after a look the job = %+v", d)
	}
	if asked["merge"] != 2 || asked["triage"] != 0 {
		t.Errorf("the rights asked for = %v, want merge before each", asked)
	}
}

// TestASecondBetweenTwoSteps does two things that nobody knows, which takes no time
// of its own.
func TestASecondBetweenTwoSteps(t *testing.T) {
	s, _, _ := atWork(t)
	runsBatches(t, s)
	if s.between != time.Millisecond || between < time.Second {
		t.Fatalf("the pause is %v, want a second", between)
	}
	s.between = 200 * time.Millisecond
	got, err := s.actMany(t.Context(), closes("1.11.8", "1.11.9"))
	if err != nil {
		t.Fatal(err)
	}
	if d := ends(t, s, got.ID); d.EndedAt.Sub(d.StartedAt) < 200*time.Millisecond {
		t.Errorf("it took %v", d.EndedAt.Sub(d.StartedAt))
	}
}

// TestWhatEndsABatchEarly ends one of three things after the first.
func TestWhatEndsABatchEarly(t *testing.T) {
	for name, tc := range map[string]struct {
		// ends is asked before the second.
		ends   func(ctx context.Context, t *testing.T, s *Service, id view.ID, stop context.CancelFunc) (may bool, err error)
		state  JobState
		reason view.Text
	}{
		"a person": {ends: func(_ context.Context, t *testing.T, s *Service, id view.ID, _ context.CancelFunc) (bool, error) {
			if j, err := s.jobCancel(t.Context(), byID(id)); err != nil || j.State != "running" {
				t.Errorf("the stop = %+v, %v, want it running still", j, err)
			}
			return true, nil
		}, state: "cancelled"},
		"the app": {ends: func(ctx context.Context, _ *testing.T, _ *Service, _ view.ID, stop context.CancelFunc) (bool, error) {
			stop()
			<-ctx.Done()
			return false, ctx.Err()
		}, state: "interrupted"},
		"a sign-in that ended": {ends: func(context.Context, *testing.T, *Service, view.ID, context.CancelFunc) (bool, error) {
			return false, nil
		}, state: "cancelled", reason: "access_ended"},
		"accounts nobody can read": {ends: func(context.Context, *testing.T, *Service, view.ID, context.CancelFunc) (bool, error) {
			return true, errors.New("no")
		}, state: "cancelled", reason: "accounts_unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			s, f, id := atWork(t)
			s.between = time.Millisecond
			asked, begun := 0, make(chan view.ID, 1)
			ctx, stop := context.WithCancel(t.Context())
			s.May = func(ctx context.Context, right string) (bool, error) {
				if right != "triage" {
					return true, nil
				}
				if asked++; asked != 2 {
					return true, nil
				}
				return tc.ends(ctx, t, s, <-begun, stop)
			}
			done := make(chan struct{})
			go func() { defer close(done); _ = s.RunBatches(ctx) }()
			defer func() { stop(); <-done }()
			before := len(f.Requests())
			c := closes(view.ID(id), pull, "1.11.10")
			c.Body.Steps[1].Kind = aPull
			got, err := s.actMany(t.Context(), c)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.actMany(t.Context(), closes(pull)); codeOf(err) != codeJobRunning {
				t.Errorf("a second start = %v, want it refused", err)
			}
			begun <- got.ID
			d := ends(t, s, got.ID)
			if d.State != tc.state || d.Reason != tc.reason || d.Counts != (Counts{Done: 1, NotSent: 2}) || asked != 2 {
				t.Errorf("the job = %+v after %d questions, want %s, %q", d.Job, asked, tc.state, tc.reason)
			}
			if sent := changes(f, before); len(sent) != 1 {
				t.Errorf("%q was sent, want the first alone", sent)
			}
		})
	}
}

// TestAJobThatEndedIsNotStopped stops one that is over, and one that never was.
func TestAJobThatEndedIsNotStopped(t *testing.T) {
	s, _, _ := atWork(t)
	runsBatches(t, s)
	got, err := s.actMany(t.Context(), closes("1.11.9"))
	if err != nil {
		t.Fatal(err)
	}
	ends(t, s, got.ID)
	if _, err := s.jobCancel(t.Context(), byID(got.ID)); codeOf(err) != codeJobNotCancellable {
		t.Errorf("a stop after the end = %v", err)
	}
	for _, id := range []view.ID{"77", "x"} {
		if _, err := s.jobCancel(t.Context(), byID(id)); codeOf(err) != codeJobUnknown {
			t.Errorf("a stop of %s = %v", id, err)
		}
	}
}

// TestAStoreThatIsFullEndsABatch has the disk fill up after the first of three
// things.
func TestAStoreThatIsFullEndsABatch(t *testing.T) {
	s, f, id := atWork(t)
	runsBatches(t, s)
	asked := 0
	full := make(chan func(), 1)
	s.May = func(_ context.Context, right string) (bool, error) {
		if right == "triage" {
			if asked++; asked == 2 {
				full <- storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
			}
		}
		return true, nil
	}
	before := len(f.Requests())
	c := closes(view.ID(id), pull, "1.11.3")
	c.Body.Steps[1].Kind = aPull
	got, err := s.actMany(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	undo := <-full
	time.Sleep(20 * time.Millisecond)
	undo()
	if d := ends(t, s, got.ID); d.State != "cancelled" || d.Reason != "store_unavailable" || d.Counts != (Counts{Done: 1, NotSent: 2}) {
		t.Errorf("the job = %+v", d.Job)
	}
	if sent := changes(f, before); len(sent) != 1 || asked != 2 {
		t.Errorf("%q was sent and %d times the right was asked for, want the first thing alone", sent, asked)
	}
}

// TestARestartEndsWhatRan has the app stop right after a start.
func TestARestartEndsWhatRan(t *testing.T) {
	s, _, id := atWork(t)
	got, err := s.actMany(t.Context(), closes(view.ID(id)))
	if err != nil {
		t.Fatal(err)
	}
	s = New(t.Context(), &Service{Store: s.Store, Open: s.Open, OpenReading: s.OpenReading, Rounds: s.Rounds, Caller: s.Caller, May: s.May, Logger: s.Logger})
	if d := ends(t, s, got.ID); d.State != "interrupted" || d.Counts != (Counts{NotSent: 1}) {
		t.Errorf("after a restart the job = %+v", d.Job)
	}
}

// TestWhatAVerbWorksOn asks for each verb on each kind.
func TestWhatAVerbWorksOn(t *testing.T) {
	takes := map[string]string{"close": "pull_request issue", "reopen": "pull_request issue", "labels": "pull_request issue", "rerun_failed": "pull_request run", "enable": "workflow"}
	s := &Service{}
	for _, v := range Verb("").Values() {
		for _, k := range TargetKind("").Values() {
			at := Step{Kind: TargetKind(k), ID: "1.11.1"}
			with := at
			with.Head = new(Commit(head))
			want, headed := slices.Contains(strings.Fields(takes[v]), k), Verb(v) == verbRerun && at.Kind == aPull
			if got := s.act(&ManyRequest{Verb: Verb(v)}, &at) != nil; got != (want && !headed) {
				t.Errorf("%s of a %s = %v", v, k, got)
			}
			if got := s.act(&ManyRequest{Verb: Verb(v)}, &with) != nil; got != headed {
				t.Errorf("%s of a %s with a head = %v", v, k, got)
			}
		}
	}
	for name, tc := range map[string]struct {
		r    ManyRequest
		code errcode.Code
	}{
		"no label":            {ManyRequest{Verb: verbLabels, Steps: Steps{{Kind: anIssue, ID: "1.11.1"}}}, codeNothingToDo},
		"a label for nothing": {ManyRequest{Verb: verbClose, Add: Labels{"new"}, Steps: Steps{{Kind: anIssue, ID: "1.11.1"}}}, codeStepMismatch},
		"one that cannot":     {ManyRequest{Verb: verbClose, Steps: Steps{{Kind: anIssue, ID: "1.11.1"}, {Kind: aRun, ID: "1.11.1"}}}, codeStepMismatch},
	} {
		if _, err := s.actMany(t.Context(), httpwire.Call[none, none, ManyRequest, none]{Body: tc.r}); codeOf(err) != tc.code {
			t.Errorf("%s = %v, want %s", name, err, tc.code)
		}
	}
}

// TestEachStepSendsItsOwnChange does every verb once as a batch.
func TestEachStepSendsItsOwnChange(t *testing.T) {
	s, f, id := atWork(t)
	runsBatches(t, s)
	for verb, want := range map[MergeVerb]string{verbArm: "later_commits", verbCancel: ""} {
		got, err := s.mergeMany(t.Context(), httpwire.Call[none, none, MergeManyRequest, none]{Body: MergeManyRequest{Verb: verb, Steps: MergeSteps{{ID: pull, Head: head, Target: "main"}}}})
		if err != nil {
			t.Fatal(err)
		}
		if d := ends(t, s, got.ID); string(d.Steps[0].Reason) != want {
			t.Errorf("%s = %+v, want %q", verb, d.Steps[0], want)
		}
	}
	for _, step := range []struct {
		r    ManyRequest
		sent []string
	}{
		{ManyRequest{Verb: verbLabels, Add: Labels{"new"}, Remove: Labels{"old"}, Steps: Steps{{Kind: anIssue, ID: view.ID(id)}}}, []string{"POST /repos/me/app/issues/1/labels", "DELETE /repos/me/app/issues/1/labels/old"}},
		{ManyRequest{Verb: verbClose, Steps: Steps{{Kind: aPull, ID: pull}}}, []string{"PATCH /repos/me/app/pulls/2"}},
		{ManyRequest{Verb: verbReopen, Steps: Steps{{Kind: aPull, ID: pull}}}, []string{"PATCH /repos/me/app/pulls/2"}},
	} {
		before := len(f.Requests())
		got, err := s.actMany(t.Context(), httpwire.Call[none, none, ManyRequest, none]{Body: step.r})
		if err != nil {
			t.Fatal(err)
		}
		if d := ends(t, s, got.ID); d.Counts != (Counts{Done: 1}) {
			t.Errorf("%s = %+v", step.r.Verb, d)
		}
		if sent := changes(f, before); !slices.Equal(sent, step.sent) {
			t.Errorf("%s sent %q, want %q", step.r.Verb, sent, step.sent)
		}
	}
}

// TestWhileAStepWaitsForItsTurn has something change while another press is under
// way.
func TestWhileAStepWaitsForItsTurn(t *testing.T) {
	for name, tc := range map[string]struct {
		stops  bool
		reason view.Text
	}{"its key is taken away": {reason: "access_ended"}, "a person stops it": {stops: true}} {
		t.Run(name, func(t *testing.T) {
			s, f, id := atWork(t)
			runsBatches(t, s)
			may := true
			s.May = func(_ context.Context, right string) (bool, error) { return may || right == "settings", nil }
			s.turn <- struct{}{}
			before := len(f.Requests())
			got, err := s.actMany(t.Context(), closes(view.ID(id)))
			if err != nil {
				t.Fatal(err)
			}
			for len(s.batches) > 0 {
				time.Sleep(time.Millisecond)
			}
			if tc.stops {
				if _, err := s.jobCancel(t.Context(), byID(got.ID)); err != nil {
					t.Fatal(err)
				}
			} else {
				may = false
			}
			<-s.turn
			if d := ends(t, s, got.ID); d.State != "cancelled" || d.Reason != tc.reason || d.Counts != (Counts{NotSent: 1}) {
				t.Errorf("the job = %+v", d.Job)
			}
			if sent := changes(f, before); len(sent) != 0 {
				t.Errorf("%q was sent", sent)
			}
		})
	}
}

// TestAStepIsKnownWhileItIsSent stops the app before the site has answered.
func TestAStepIsKnownWhileItIsSent(t *testing.T) {
	s, _, id := atWork(t)
	runsBatches(t, s)
	b := &keep.Batch{Kind: "act", Verb: "close", Steps: []keep.Step{{Kind: "issue", Target: id}}}
	var sending keep.Batch
	if err := s.start(t.Context(), b, func(ctx context.Context, _ int) (keep.Action, error) {
		return s.onItem(ctx, "issues.close", forge.KindIssue, id, keep.Action{}, func(ctx context.Context, _ *sites.Reader, _ *forge.Item) (_ sites.Merging, err error) {
			sending, err = s.Store.BatchAt(ctx, keep.Everyone, b.Number)
			return sites.Merging{}, errors.Join(err, s.Store.Interrupted(ctx), s.Store.InterruptBatches(ctx, time.Now()))
		})
	}); err != nil {
		t.Fatal(err)
	}
	d := ends(t, s, "1")
	if at := sending.Steps[0]; at.Result != keep.Pending || at.Title != "one" {
		t.Errorf("while it is sent the step = %+v", at)
	}
	if at := d.Steps[0]; at.Result != "unknown" || at.Reason != "interrupted" || at.Action == "" {
		t.Errorf("after the restart the step = %+v, want it told as sent", at)
	}
}

// TestAnEndIsWrittenOnceTheStoreTakesIt has the disk fill up before the end of a
// batch.
func TestAnEndIsWrittenOnceTheStoreTakesIt(t *testing.T) {
	s, _, _ := atWork(t)
	runsBatches(t, s)
	b := &keep.Batch{Kind: "act", Verb: "close", Steps: []keep.Step{{Kind: "issue", Target: "1.11.1"}}}
	full := make(chan func(), 1)
	if err := s.start(t.Context(), b, func(context.Context, int) (keep.Action, error) {
		full <- storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
		return keep.Action{Number: 7, Result: keep.Done}, nil
	}); err != nil {
		t.Fatal(err)
	}
	undo := <-full
	time.Sleep(20 * time.Millisecond)
	if d, err := s.jobGet(t.Context(), byID("1")); err != nil || d.State != "running" {
		t.Errorf("before its end is written the job = %+v, %v", d.Job, err)
	}
	undo()
	if d := ends(t, s, "1"); d.State != "done" {
		t.Errorf("the job = %+v", d.Job)
	}
	if _, err := s.actMany(t.Context(), closes("1.11.9")); err != nil {
		t.Errorf("the next start = %v", err)
	}
}

// TestASiteThatIsAwayIsAskedOnce has the first of three things find its site away.
func TestASiteThatIsAwayIsAskedOnce(t *testing.T) {
	s, f, id := atWork(t)
	runsBatches(t, s)
	f.Answer("PATCH /repos/me/app/issues/1", http.StatusServiceUnavailable, nil, "")
	before := len(f.Requests())
	got, err := s.actMany(t.Context(), closes(view.ID(id), "1.11.8", "2.11.9"))
	if err != nil {
		t.Fatal(err)
	}
	d := ends(t, s, got.ID)
	if d.State != "done" || d.Steps[1].Reason != d.Steps[0].Reason || d.Steps[1].Reason == "target_unknown" || d.Steps[2].Reason != "target_unknown" {
		t.Errorf("the steps = %+v", d.Steps)
	}
	for _, r := range changes(f, before) {
		if r != "PATCH /repos/me/app/issues/1" {
			t.Errorf("%s was sent", r)
		}
	}
}

// TestASiteIsNotAwayWhileAnotherActionRuns has a step give up its turn.
func TestASiteIsNotAwayWhileAnotherActionRuns(t *testing.T) {
	s, _, _ := atWork(t)
	b := &keep.Batch{Steps: []keep.Step{{Target: "1.11.1"}, {Target: "1.11.2"}}}
	if err := s.Store.BeginBatch(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	asked := 0
	s.run(t.Context(), b, func(context.Context, int) (keep.Action, error) {
		asked++
		return keep.Action{}, &httpwire.Error{Code: codeSiteUnreachable, Reason: busy}
	})
	if asked != 2 || b.Steps[1].Reason != busy {
		t.Errorf("%d steps were tried, and the steps = %+v", asked, b.Steps)
	}
}

// TestAMergeIsAskedAsThePersonChose sends the method, and later commits only where
// a merge waits.
func TestAMergeIsAskedAsThePersonChose(t *testing.T) {
	s, _, _ := atWork(t)
	runsBatches(t, s)
	many := func(r MergeManyRequest) (JobDetail, error) {
		t.Helper()
		got, err := s.mergeMany(t.Context(), httpwire.Call[none, none, MergeManyRequest, none]{Body: r})
		if err != nil {
			return JobDetail{}, err
		}
		return ends(t, s, got.ID), nil
	}
	one := MergeSteps{{ID: pull, Head: head, Target: "main", Method: new(view.Method("squash"))}}
	if _, err := many(MergeManyRequest{Verb: verbMerge, Steps: one, LaterCommits: true}); codeOf(err) != codeStepMismatch {
		t.Errorf("later commits of a merge now = %v", err)
	}
	if _, err := many(MergeManyRequest{Verb: verbArm, Steps: one, LaterCommits: true}); err != nil {
		t.Fatal(err)
	}
	if a := last(t, s); a.What != "pulls.arm" || a.Detail != head+" into main by squash with later commits" || a.Reason == "later_commits" {
		t.Errorf("the log has %q, %q, %q", a.What, a.Detail, a.Reason)
	}
}
