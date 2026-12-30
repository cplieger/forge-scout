package keep_test

import (
	"errors"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
)

func batchOf(began time.Time, targets ...string) *keep.Batch {
	b := &keep.Batch{Kind: "act", Verb: "close", Who: "kim", Owner: "session:1", Began: began}
	for _, id := range targets {
		b.Steps = append(b.Steps, keep.Step{Kind: "issue", Target: id})
	}
	return b
}

// TestAStepHasWhatItsActionCameTo writes one step that was refused before it was
// sent, and one whose action ends later than the batch.
func TestAStepHasWhatItsActionCameTo(t *testing.T) {
	s, site, _, _ := store(t)
	b := batchOf(at(0), "1.11.1", "1.11.2", "1.11.3")
	if err := s.BeginBatch(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	a := keep.Action{What: "pulls.merge", Began: at(1), Site: site, Kind: "pull_request", ID: 2, Title: "two", URL: "https://x/2", Repo: forge.Repo{ForgeID: 11, Path: "me/app"}}
	if err := s.Begin(t.Context(), &a); err != nil {
		t.Fatal(err)
	}
	b.Steps[0].Result, b.Steps[0].Reason = keep.Refused, "target_unknown"
	b.Steps[1].Result, b.Steps[1].Action = keep.Pending, a.Number
	for place := range 2 {
		if err := s.EndStep(t.Context(), b, place); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.BatchAt(t.Context(), b.Number)
	if err != nil || got.State != keep.BatchRunning || got.Who != "kim" || got.Owner != "session:1" || got.Verb != "close" || len(got.Steps) != 3 {
		t.Fatalf("the batch = %+v, %v", got, err)
	}
	if one := got.Steps[0]; one.Result != keep.Refused || one.Reason != "target_unknown" || one.Action != 0 || one.Title != "" {
		t.Errorf("the refused step = %+v", one)
	}
	if two := got.Steps[1]; two.Result != keep.Pending || two.Title != "two" || two.Repository != "me/app" || two.URL != "https://x/2" {
		t.Errorf("the step that was sent = %+v", two)
	}
	if three := got.Steps[2]; three.Result != keep.NotSent || three.Target != "1.11.3" {
		t.Errorf("the step that is left = %+v", three)
	}
	a.Result, a.Reason, a.Ended = keep.Refused, "not_mergeable", at(2)
	if err := s.End(t.Context(), &a); err != nil {
		t.Fatal(err)
	}
	if got, err = s.BatchAt(t.Context(), b.Number); err != nil || got.Steps[1].Result != keep.Refused || got.Steps[1].Reason != "not_mergeable" {
		t.Errorf("after its end the step = %+v, %v", got.Steps[1], err)
	}
	if _, err := s.BatchAt(t.Context(), b.Number+1); !errors.Is(err, keep.ErrNoTarget) {
		t.Errorf("a number nobody has = %v", err)
	}
}

// TestWhatRanWhenTheAppStoppedIsInterrupted starts the app again, and has a batch
// whose end could not be written.
func TestWhatRanWhenTheAppStoppedIsInterrupted(t *testing.T) {
	s, _, _, _ := store(t)
	ended := batchOf(at(0), "1.11.1")
	for _, b := range []*keep.Batch{ended, batchOf(at(2), "1.11.2")} {
		if err := s.BeginBatch(t.Context(), b); err != nil {
			t.Fatal(err)
		}
		if b == ended {
			b.State, b.Reason, b.Ended = keep.BatchCancelled, "access_ended", at(1)
			if err := s.EndBatch(t.Context(), b); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.InterruptBatches(t.Context(), at(3)); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginBatch(t.Context(), batchOf(at(4), "1.11.3")); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginBatch(t.Context(), batchOf(at(5), "1.11.4")); err != nil {
		t.Fatal(err)
	}
	all, err := s.Batches(t.Context())
	if err != nil || len(all) != 4 {
		t.Fatalf("the batches = %+v, %v", all, err)
	}
	for i, want := range []struct {
		state  keep.State
		reason string
		ended  time.Time
	}{{state: keep.BatchRunning}, {keep.BatchInterrupted, "", at(5)}, {keep.BatchInterrupted, "", at(3)}, {keep.BatchCancelled, "access_ended", at(1)}} {
		if b := all[i]; b.State != want.state || b.Reason != want.reason || !b.Ended.Equal(want.ended) || len(b.Steps) != 1 {
			t.Errorf("number %d is %s, %q, ended at %v, want %s, %q, %v", b.Number, b.State, b.Reason, b.Ended, want.state, want.reason, want.ended)
		}
	}
}

// TestTheNewestBatchesAreKept begins more than are kept, and one long after.
func TestTheNewestBatchesAreKept(t *testing.T) {
	s, _, _, _ := store(t)
	for range 103 {
		if err := s.BeginBatch(t.Context(), batchOf(at(0), "1.11.1", "1.11.2")); err != nil {
			t.Fatal(err)
		}
	}
	if all, err := s.Batches(t.Context()); err != nil || len(all) != 100 || all[0].Number != 103 || all[99].Number != 4 {
		t.Errorf("%d are kept, %v, want the last 100", len(all), err)
	}
	if err := s.BeginBatch(t.Context(), batchOf(at(0).Add(91*24*time.Hour), "1.11.1")); err != nil {
		t.Fatal(err)
	}
	if all, err := s.Batches(t.Context()); err != nil || len(all) != 1 {
		t.Errorf("91 days later %d are kept, %v, want the new one", len(all), err)
	}
}
