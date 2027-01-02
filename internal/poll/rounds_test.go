package poll_test

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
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
	s := keep.New(storetest.DB(t, keep.Parts()...))
	var opened, closed atomic.Int32
	r := poll.NewRounds(&poll.Config{
		Store: s, Gate: &half.Gate{}, Logger: slog.New(slog.DiscardHandler), Choices: func() poll.Choices { return poll.Choices{Every: 20 * time.Millisecond} },
		Open: func(context.Context, *keep.Connection) (*forgeapi.Client, error) {
			opened.Add(1)
			return f.Client(t, "ghp_test"), nil
		},
		Modules: func(*forgeapi.Client) poll.Modules { return poll.Modules{} },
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

	at := &keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}, Shared: true}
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
	if v, err = s.ChangeConnection(t.Context(), &keep.Connection{Key: "home", Revision: v.Revision, Name: "another name", Owners: []string{"me"}, Shared: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeConnection(t.Context(), &keep.Connection{Key: "home", Revision: v.Revision, Name: "another name", Owners: []string{"somebody"}, Shared: true}); err != nil {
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

// rounds runs over s until the test ends.
func rounds(t *testing.T, s *keep.Store, open func(ctx context.Context) (*forgeapi.Client, error)) *poll.Rounds {
	t.Helper()
	r := poll.NewRounds(&poll.Config{
		Store: s, Gate: &half.Gate{}, Logger: slog.New(slog.DiscardHandler), Choices: func() poll.Choices { return poll.Choices{Every: time.Hour} },
		Open:    func(ctx context.Context, _ *keep.Connection) (*forgeapi.Client, error) { return open(ctx) },
		Modules: func(*forgeapi.Client) poll.Modules { return poll.Modules{} },
	})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := r.Run(ctx); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() { stop(); <-done })
	return r
}

// TestASavedCheckStartsAStoppedReadingAgain has a site refuse a token three
// times, and then a person save the same connection.
func TestASavedCheckStartsAStoppedReadingAgain(t *testing.T) {
	f, _ := gitHub(t, "app")
	s := keep.New(storetest.DB(t, keep.Parts()...))
	var opened atomic.Int32
	r := rounds(t, s, func(context.Context) (*forgeapi.Client, error) {
		if opened.Add(1) <= 3 {
			return nil, &forgeapi.Error{Kind: forgeapi.KindUnauthorized}
		}
		return f.Client(t, "ghp_test"), nil
	})
	c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}, Binding: 7, Shared: true}
	if err := s.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	for n := range int32(3) {
		until(t, "a refusal", func() bool { return opened.Load() == n+1 })
		if n < 2 {
			r.Refresh(c.ID)
		}
	}
	until(t, "the reading stops", func() bool { st, _ := r.Standing(c.ID); return st.Trouble != "" && st.Next.IsZero() })
	if err := s.SaveConnection(t.Context(), &c, 7); err != nil {
		t.Fatal(err)
	}
	until(t, "the reading goes on", func() bool { st, _ := r.Standing(c.ID); return !st.Whole.IsZero() })
	until(t, "the refusals are forgotten", func() bool { now, err := s.Refusal(t.Context(), c.ID); return err == nil && now.Times == 0 })
	until(t, "the time of the round is kept", func() bool {
		reads, err := s.Reads(t.Context(), c.ID)
		st, _ := r.Standing(c.ID)
		return err == nil && !st.Whole.IsZero() && reads[keep.Rounds].Whole.Equal(st.Whole.Truncate(time.Millisecond))
	})
}

// TestARestartAsksNoSiteThatRefuses starts the rounds anew after one refusal, after the
// third, after the time to wait is over, and after somebody has saved the connection.
func TestARestartAsksNoSiteThatRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		times int
		ago   time.Duration
		saved bool
		asked bool
	}{
		"a minute after the first": {times: 1, ago: time.Minute},
		"after the wait":           {times: 1, ago: 6 * time.Minute, asked: true},
		"by a clock a year ahead":  {times: 2, ago: -365 * 24 * time.Hour},
		"a day after the third":    {times: 3, ago: 24 * time.Hour},
		"with another save":        {times: 3, ago: time.Minute, saved: true, asked: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := keep.New(storetest.DB(t, keep.Parts()...))
			c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}, Binding: 7, Shared: true}
			if err := s.SaveConnection(t.Context(), &c, 0); err != nil {
				t.Fatal(err)
			}
			last := time.Now().Add(-tc.ago).Truncate(time.Millisecond)
			if err := s.SaveRefusal(t.Context(), &c, &keep.Refusal{Times: tc.times, Reason: forgeapi.CodeReconnectRequired, Since: last, Last: last}); err != nil {
				t.Fatal(err)
			}
			if tc.saved {
				if err := s.SaveConnection(t.Context(), &c, 7); err != nil {
					t.Fatal(err)
				}
			}
			var opened atomic.Int32
			r := rounds(t, s, func(context.Context) (*forgeapi.Client, error) {
				opened.Add(1)
				return nil, &forgeapi.Error{Kind: forgeapi.KindUnauthorized}
			})
			var st poll.Standing
			until(t, "a word of the connection", func() bool { st, _ = r.Standing(c.ID); return st.Trouble != "" })
			if asked := opened.Load() > 0; asked != tc.asked {
				t.Errorf("the site was asked: %v, want %v", asked, tc.asked)
			}
			if !tc.saved && !st.Since.Equal(last) || !tc.asked && st.Next.IsZero() != (tc.times == 3) || time.Until(st.Next) > 31*time.Minute {
				t.Errorf("the reading stands at %+v, want since %v", st, last)
			}
			r.Refresh(c.ID)
			until(t, "the site is asked when a person wants it", func() bool { return opened.Load() > 0 })
			until(t, "the count goes on", func() bool {
				now, err := s.Refusal(t.Context(), c.ID)
				return err == nil && now.Times > 0 && (tc.saved || now.Times > tc.times)
			})
		})
	}
}

// TestARestartKnowsWhenASiteWasRead looks at a connection while the first round after a
// restart waits for its site.
func TestARestartKnowsWhenASiteWasRead(t *testing.T) {
	s := keep.New(storetest.DB(t, keep.Parts()...))
	c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}, Binding: 7, Shared: true}
	if err := s.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	whole := time.Now().Add(-10 * time.Minute).Truncate(time.Millisecond)
	read := whole.Add(8 * time.Minute)
	if err := errors.Join(s.SaveRead(t.Context(), c.ID, keep.Rounds, whole, true, ""), s.SaveRead(t.Context(), c.ID, keep.Rounds, read, false, "")); err != nil {
		t.Fatal(err)
	}
	r := rounds(t, s, func(ctx context.Context) (*forgeapi.Client, error) { <-ctx.Done(); return nil, ctx.Err() })
	var st poll.Standing
	until(t, "the first round", func() bool { st, _ = r.Standing(c.ID); return st.Now != nil })
	if !st.Read.Equal(read) || !st.Whole.Equal(whole) || st.Trouble != "" {
		t.Errorf("the reading stands at %+v, want it read at %v and whole at %v", st, read, whole)
	}
}

// TestWhatWasUsedOutlivesAKill has a reading that does not end, as when somebody kills
// forge-scout in the middle of one. What it has used of the site's limit is saved by then.
func TestWhatWasUsedOutlivesAKill(t *testing.T) {
	t.Parallel()
	f, _ := gitHub(t, "app")
	s, g := keep.New(storetest.DB(t, keep.Parts()...)), &half.Gate{}
	count := g.Hook("home")
	r := poll.NewRounds(&poll.Config{
		Store: s, Gate: g, Logger: slog.New(slog.DiscardHandler), Choices: func() poll.Choices { return poll.Choices{Every: time.Hour} },
		Modules: func(*forgeapi.Client) poll.Modules { return poll.Modules{} },
		Open: func(context.Context, *keep.Connection) (*forgeapi.Client, error) {
			return f.Client(t, "ghp_test", forgeapi.WithAttemptHook(forgeapi.AttemptHook{After: count.After, Before: func(ctx context.Context, a forgeapi.Attempt) error {
				if len(g.Usage()) > 0 {
					<-ctx.Done()
					return ctx.Err()
				}
				return count.Before(ctx, a)
			}})), nil
		},
	})
	if err := s.SaveConnection(t.Context(), &keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}, Shared: true}, 0); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	until(t, "the save of what was used", func() bool { kept, err := s.Usage(t.Context()); return err == nil && len(kept) > 0 })
	if st, _ := r.Standing(1); !st.Read.IsZero() {
		t.Errorf("the reading ended at %v, so this shows nothing", st.Read)
	}
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// TestWhatSomebodyAsksForIsReadPastTheHalf has forge-scout use its half of the site's limit. Its
// own next reading is refused then, and the one that somebody asks for is not.
func TestWhatSomebodyAsksForIsReadPastTheHalf(t *testing.T) {
	t.Parallel()
	f, _ := gitHub(t, "app")
	s, g := keep.New(storetest.DB(t, keep.Parts()...)), &half.Gate{}
	r := poll.NewRounds(&poll.Config{
		Store: s, Gate: g, Logger: slog.New(slog.DiscardHandler), Choices: func() poll.Choices { return poll.Choices{Every: time.Hour} },
		Modules: func(*forgeapi.Client) poll.Modules { return poll.Modules{} },
		Open: func(context.Context, *keep.Connection) (*forgeapi.Client, error) {
			return f.Client(t, "ghp_test", forgeapi.WithAttemptHook(g.Hook("home"))), nil
		},
	})
	c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}, Shared: true}
	if err := s.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	standing := func() poll.Standing { st, _ := r.Standing(c.ID); return st }
	until(t, "the first reading", func() bool { return !standing().Whole.IsZero() })
	full := g.Usage()
	for i := range full {
		full[i].Calls = 1 << 20
	}
	g.Restore(full)
	first := standing().Whole
	r.Refresh(c.ID)
	until(t, "the end at the half", func() bool { return standing().Trouble == sites.HalfUsed })
	r.Ask(c.ID)
	until(t, "the reading that somebody asked for", func() bool { return standing().Trouble == "" && standing().Whole.After(first) })
	r.Refresh(c.ID)
	until(t, "the end at the half again", func() bool { return standing().Trouble == sites.HalfUsed })
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// TestTwoReadingsOfAConnectionNeverMeet changes a connection while its first
// reading waits for the site.
func TestTwoReadingsOfAConnectionNeverMeet(t *testing.T) {
	f, _ := gitHub(t, "app")
	s := keep.New(storetest.DB(t, keep.Parts()...))
	var opened atomic.Int32
	first, second := make(chan struct{}), make(chan struct{})
	rounds(t, s, func(context.Context) (*forgeapi.Client, error) {
		if opened.Add(1) > 1 {
			close(second)
			return f.Client(t, "ghp_test"), nil
		}
		return f.Client(t, "ghp_test", forgeapi.WithAttemptHook(forgeapi.AttemptHook{Before: func(ctx context.Context, _ forgeapi.Attempt) error {
			close(first)
			<-ctx.Done()
			select {
			case <-second:
				t.Error("the next reading begins before the last one has ended")
			case <-time.After(100 * time.Millisecond):
			}
			return ctx.Err()
		}})), nil
	})
	c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}, Shared: true}
	if err := s.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	<-first
	v, err := s.ConnectionAt(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeConnection(t.Context(), &keep.Connection{Key: "home", Revision: v.Revision, Name: "", Owners: []string{"other"}, Shared: true}); err != nil {
		t.Fatal(err)
	}
	until(t, "the next reading", func() bool { return opened.Load() == 2 })
}
