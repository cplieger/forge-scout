package poll_test

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// until waits for what the rounds do by themselves.
func until(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not within 20 seconds: %s", what)
		}
	}
}

// TestRoundsFollowTheConnections connects a site while the rounds run, gives the
// connection another owner, and removes it.
func TestRoundsFollowTheConnections(t *testing.T) {
	f, _ := gitHub(t, "app")
	issue(f, "me/app", 1, "open", "first")
	s := keep.New(storetest.DB(t, keep.Part))
	var opened, closed atomic.Int32
	r := poll.NewRounds(&poll.Config{
		Store: s, Gate: &half.Gate{}, Logger: slog.New(slog.DiscardHandler), Choices: func() poll.Choices { return poll.Choices{Every: 20 * time.Millisecond} },
		Open: func(context.Context, *keep.Connection) (*forgeapi.Client, error) {
			opened.Add(1)
			return f.Client(t, "ghp_test"), nil
		},
		Modules: func(*forgeapi.Client) (poll.WorkflowSource, poll.FindingSource) { return nil, nil },
	})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := r.Run(ctx); err != nil {
			t.Error(err)
		}
		closed.Add(1)
	}()

	at := &keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}}
	if err := s.SaveConnection(t.Context(), at, 0); err != nil {
		t.Fatal(err)
	}
	items := func() int {
		known, err := s.Known(t.Context(), at.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(known)
	}
	until(t, "the first issue", func() bool { return items() == 1 })
	until(t, "a whole reading", func() bool { st, ok := r.Standing(at.ID); return ok && !st.Whole.IsZero() && st.Trouble == "" })
	// All days are read once, however many whole readings follow.
	runs := f.Sent("GET /repos/{owner}/{repo}/actions/runs")
	first, _ := r.Standing(at.ID)
	r.Refresh(at.ID)
	until(t, "another whole reading", func() bool { st, _ := r.Standing(at.ID); return st.Whole.After(first.Whole) })
	reads, err := s.Reads(t.Context(), at.ID)
	if err != nil || reads[keep.DaysOfRuns].Whole.IsZero() || reads[keep.DaysOfRuns].Whole.After(first.Read) {
		t.Errorf("the days of runs = %+v, %v, want read with the first round alone; %d lists of runs", reads[keep.DaysOfRuns], err, runs)
	}
	issue(f, "me/app", 2, "open", "second")
	until(t, "an issue that came later", func() bool { return items() == 2 })
	if r.Refresh(at.ID) != 1 || r.Refresh(0) != 1 || r.Refresh(at.ID+1) != 0 {
		t.Error("a refresh does not begin the connection's round alone")
	}

	before := opened.Load()
	v, err := s.ConnectionAt(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeConnection(t.Context(), "home", v.Revision, "another name", []string{"me"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeConnection(t.Context(), "home", v.Revision+1, "another name", []string{"somebody"}); err != nil {
		t.Fatal(err)
	}
	until(t, "a new reading for the new owner", func() bool { return opened.Load() == before+1 })
	if _, err := s.RemoveConnection(t.Context(), "home", 0); err != nil {
		t.Fatal(err)
	}
	until(t, "the end of the reading", func() bool { _, ok := r.Standing(at.ID); return !ok })
	stop()
	<-done
}
