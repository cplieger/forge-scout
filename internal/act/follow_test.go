package act

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

const pull = "1.11.2"

// TestAMergeIsFollowedToItsEnd merges at GitHub, which says how it went only when it
// is asked again.
func TestAMergeIsFollowedToItsEnd(t *testing.T) {
	s, f, _ := atWork(t)
	a, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main"})
	if err != nil || a.Result != keep.Pending || !a.Ended.IsZero() {
		t.Fatalf("the merge = %+v, %v, want it waiting for GitHub", a, err)
	}
	if got := last(t, s); got.Ticket == "" || got.Result != keep.Pending {
		t.Fatalf("the log has %+v, want GitHub's ticket kept", got)
	}
	left, err := s.follow(t.Context(), time.Now())
	if got := last(t, s); err != nil || left != 0 || got.Result != keep.Done || got.Ended.IsZero() || got.Ticket != "" {
		t.Errorf("after a look %d wait, %v, and the log has %+v, want it done", left, err, got)
	}
	if _, _, err := s.Store.ItemAt(t.Context(), kim, 1, "11", forge.KindPullRequest, 2); err == nil {
		t.Error("the merged pull request is still listed")
	}
	if pr := f.Pulls.Get("me/app", 2); pr.State != "MERGED" {
		t.Errorf("the pull request is %s", pr.State)
	}
}

// TestAMergeWhoseAnswerIsLost sends a merge that nobody answers, and then finds
// something at the site or nothing.
func TestAMergeWhoseAnswerIsLost(t *testing.T) {
	for name, tc := range map[string]struct {
		what   string
		site   func(pr *githubtest.PullRequest)
		after  time.Duration
		ends   keep.Result
		reason string
	}{
		"merged":                       {what: "pulls.merge", site: func(pr *githubtest.PullRequest) { pr.State, pr.MergedBy = "MERGED", "me" }, ends: keep.Done},
		"merged by somebody else":      {what: "pulls.merge", site: func(pr *githubtest.PullRequest) { pr.State, pr.MergedBy = "MERGED", "her" }, ends: keep.Done, reason: "merged_by_another"},
		"closed":                       {what: "pulls.merge", site: func(pr *githubtest.PullRequest) { pr.State = "CLOSED" }, ends: keep.Refused, reason: "not_mergeable"},
		"open":                         {what: "pulls.merge", after: 9 * time.Minute, ends: keep.Pending},
		"open for long":                {what: "pulls.merge", after: 11 * time.Minute, ends: keep.Unknown, reason: "not_shown"},
		"waits for its checks":         {what: "pulls.arm", site: func(pr *githubtest.PullRequest) { pr.AutoMerge = true }, ends: keep.Done},
		"a merge that was not to wait": {what: "pulls.merge", site: func(pr *githubtest.PullRequest) { pr.AutoMerge = true }, ends: keep.Done, reason: "waits_for_checks"},
	} {
		t.Run(name, func(t *testing.T) {
			s, f, _ := atWork(t)
			began := time.Now()
			if _, err := s.onItem(t.Context(), tc.what, forge.KindPullRequest, pull, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
				return sites.Merging{Waits: true}, nil
			}); err != nil {
				t.Fatal(err)
			}
			if tc.site != nil {
				pr := f.Pulls.Get("me/app", 2)
				tc.site(&pr)
				f.Pulls.Set("me/app", &pr)
			}
			left, err := s.follow(t.Context(), began.Add(tc.after))
			if a := last(t, s); err != nil || a.Result != tc.ends || a.Reason != tc.reason || (left == 1) != (tc.ends == keep.Pending) {
				t.Errorf("after a look %d wait, %v, and the log says %s, %q, want %s, %q", left, err, a.Result, a.Reason, tc.ends, tc.reason)
			}
		})
	}
}

// TestAMergeWhoseTicketIsForgotten has GitHub no longer know the ticket: from then on
// the pull request itself says how it went.
func TestAMergeWhoseTicketIsForgotten(t *testing.T) {
	for _, tc := range []struct {
		state string
		after time.Duration
		want  keep.Result
	}{{"MERGED", 0, keep.Done}, {"OPEN", time.Hour, keep.Pending}, {"OPEN", 25 * time.Hour, keep.Unknown}} {
		s, f, _ := atWork(t)
		if _, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main"}); err != nil {
			t.Fatal(err)
		}
		pr := f.Pulls.Get("me/app", 2)
		pr.State, pr.MergeRequest = tc.state, ""
		f.Pulls.Set("me/app", &pr)
		if _, err := s.follow(t.Context(), time.Now().Add(tc.after)); err != nil {
			t.Fatal(err)
		}
		if a := last(t, s); a.Result != tc.want {
			t.Errorf("%s after %v: the log says %s, want %s", tc.state, tc.after, a.Result, tc.want)
		}
	}
}

// TestNothingElseIsPressedWhileAMergeWaits closes a pull request whose merge nobody
// has answered, before and after a restart of the app.
func TestNothingElseIsPressedWhileAMergeWaits(t *testing.T) {
	s, f, id := atWork(t)
	if _, err := s.onItem(t.Context(), "pulls.merge", forge.KindPullRequest, pull, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		return sites.Merging{Waits: true, Ticket: "t"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	merge := last(t, s)
	for _, when := range []string{"before", "after"} {
		before := len(f.Requests())
		_, err := s.close(t.Context(), "pulls.close", forge.KindPullRequest, pull)
		if e, ok := errors.AsType[*keep.UnderWayError](err); !ok || e.Number != merge.Number {
			t.Errorf("%s a restart: the close = %v, want the merge named", when, err)
		}
		if sent := changes(f, before); len(sent) != 0 {
			t.Errorf("%s a restart: %q was sent", when, sent)
		}
		s = New(t.Context(), &Service{Store: s.Store, Open: s.Open, OpenReading: s.OpenReading, Rounds: s.Rounds, Caller: s.Caller, May: s.May, Logger: s.Logger})
	}
	if got := last(t, s); got.Result != keep.Pending || got.Ticket != "t" {
		t.Errorf("after a restart the log has %+v, want the merge waiting still", got)
	}
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); err != nil {
		t.Errorf("another item = %v, want it free", err)
	}
}

// TestAMergeOfWhatThePersonSaw refuses another commit, another branch, and a wait
// that would take later commits along without a word.
func TestAMergeOfWhatThePersonSaw(t *testing.T) {
	for name, tc := range map[string]struct {
		ask    sites.Merge
		reason string
	}{
		"another commit": {sites.Merge{Head: "b2c3d4e5", Target: "main"}, "stale_head"},
		"another branch": {sites.Merge{Head: head, Target: "next"}, "merge_target_changed"},
		"later commits":  {sites.Merge{Head: head, Target: "main", WhenGreen: true}, "later_commits"},
	} {
		t.Run(name, func(t *testing.T) {
			s, f, _ := atWork(t)
			before := len(f.Requests())
			a, err := s.merge(t.Context(), "pulls.merge", pull, &tc.ask)
			if err == nil || a.Result != keep.Refused || a.Reason != tc.reason {
				t.Errorf("the merge = %s, %q, %v, want it refused for %s", a.Result, a.Reason, err, tc.reason)
			}
			if sent := changes(f, before); len(sent) != 0 {
				t.Errorf("%q was sent", sent)
			}
			if pr := f.Pulls.Get("me/app", 2); pr.State != "OPEN" || pr.AutoMerge {
				t.Errorf("the pull request is %s, waiting for its checks %v, want it untouched", pr.State, pr.AutoMerge)
			}
		})
	}
}

// TestTheFollowerEndsAMergeByItself runs as the app does.
func TestTheFollowerEndsAMergeByItself(t *testing.T) {
	s, _, _ := atWork(t)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	time.Sleep(50 * time.Millisecond) // its first look finds nothing, so that only the merge itself wakes it
	if _, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main", Method: "squash"}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); last(t, s).Result != keep.Done; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not ended within 20 seconds: %+v", last(t, s))
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Errorf("Run = %v", err)
	}
}

// TestAMergeThatLandedWithoutAnAnswer breaks the line right after GitHub has merged.
func TestAMergeThatLandedWithoutAnAnswer(t *testing.T) {
	s, f, _ := atWorkAt(t, forgeapi.ProductGHES)
	s.Open = func(context.Context, *keep.Connection) (*forgeapi.Client, error) {
		return f.Client(t, "ghp_test", forgeapi.WithWireTransport(breaking{http.DefaultTransport})), nil
	}
	a, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main"})
	if err != nil || a.Result != keep.Pending {
		t.Fatalf("the merge = %+v, %v, want nobody to know yet", a, err)
	}
	if pr := f.Pulls.Get("me/app", 2); pr.State != "MERGED" {
		t.Fatalf("Setup: the pull request is %s, want GitHub to have merged it", pr.State)
	}
	if _, err := s.follow(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if a := last(t, s); a.Result != keep.Done {
		t.Errorf("after a look the log says %s, %q, want it done", a.Result, a.Reason)
	}
}

// breaking loses the answer to each merge.
type breaking struct{ http.RoundTripper }

func (b breaking) RoundTrip(r *http.Request) (*http.Response, error) {
	answer, err := b.RoundTripper.RoundTrip(r)
	if err == nil && r.Method == http.MethodPut {
		_ = answer.Body.Close()
		return nil, errors.New("the line broke")
	}
	return answer, err
}

// TestAPressDoesNotWaitForASlowSite has the site not answer how a merge went, while
// somebody closes an issue.
func TestAPressDoesNotWaitForASlowSite(t *testing.T) {
	s, _, id := atWork(t)
	if _, err := s.onItem(t.Context(), "pulls.merge", forge.KindPullRequest, pull, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		return sites.Merging{Waits: true}, nil
	}); err != nil {
		t.Fatal(err)
	}
	open, asked, answer := s.OpenReading, make(chan struct{}), make(chan struct{})
	var first sync.Once
	s.OpenReading = func(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error) {
		wait := false
		first.Do(func() { wait = true })
		if wait {
			close(asked)
			<-answer
		}
		return open(ctx, c)
	}
	done := make(chan error, 1)
	go func() { _, err := s.follow(t.Context(), time.Now()); done <- err }()
	<-asked
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := s.close(ctx, "issues.close", forge.KindIssue, id); err != nil {
		t.Errorf("the close = %v, want it done meanwhile", err)
	}
	close(answer)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// TestASiteThatIsAwayIsNoAnswer has the app come back after an hour, or after two
// days, and find no site.
func TestASiteThatIsAwayIsNoAnswer(t *testing.T) {
	for after, want := range map[time.Duration]keep.Result{time.Hour: keep.Pending, 48 * time.Hour: keep.Unknown} {
		s, _, _ := atWork(t)
		if _, err := s.onItem(t.Context(), "pulls.merge", forge.KindPullRequest, pull, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
			return sites.Merging{Waits: true}, nil
		}); err != nil {
			t.Fatal(err)
		}
		s.OpenReading = func(context.Context, *keep.Connection) (*forgeapi.Client, error) {
			return nil, &forgeapi.Error{Kind: forgeapi.KindTransient, Code: forgeapi.CodeUnreachable}
		}
		if _, err := s.follow(t.Context(), time.Now().Add(after)); err != nil {
			t.Fatal(err)
		}
		if a := last(t, s); a.Result != want {
			t.Errorf("after %v: the log says %s, %q, want %s", after, a.Result, a.Reason, want)
		}
	}
}

// TestAnEndThatCouldNotBeWrittenIsWrittenLater has the disk full while a merge ends.
func TestAnEndThatCouldNotBeWrittenIsWrittenLater(t *testing.T) {
	s, f, _ := atWork(t)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	time.Sleep(50 * time.Millisecond) // its first look finds nothing
	var undo func()
	if a, err := s.onItem(t.Context(), "pulls.merge", forge.KindPullRequest, pull, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		undo = storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
		pr := f.Pulls.Get("me/app", 2)
		pr.State, pr.MergedBy = "MERGED", "me"
		f.Pulls.Set("me/app", &pr)
		return sites.Merging{}, nil
	}); err != nil || a.Result != keep.Done {
		t.Fatalf("the merge = %+v, %v", a, err)
	}
	undo()
	for deadline := time.Now().Add(20 * time.Second); last(t, s).Result != keep.Done; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the log still says %s", last(t, s).Result)
		}
	}
	stop()
	<-done
}

// TestAMergeWhoseConnectionIsGone removes the connection, or leads it elsewhere.
func TestAMergeWhoseConnectionIsGone(t *testing.T) {
	for name, leave := range map[string]func(t *testing.T, s *Service){
		"removed": func(t *testing.T, s *Service) {
			if _, err := s.Store.RemoveConnection(t.Context(), "home", 0); err != nil {
				t.Fatal(err)
			}
		},
		"elsewhere": elsewhere,
		"made anew, by another account": func(t *testing.T, s *Service) {
			c, err := s.Store.ConnectionAt(t.Context(), "home")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Store.RemoveConnection(t.Context(), "home", 0); err != nil {
				t.Fatal(err)
			}
			c.AccountID, c.Account = 2, "her"
			if err := s.Store.SaveConnection(t.Context(), &c, 0); err != nil {
				t.Fatal(err)
			}
		},
	} {
		s, f, _ := atWork(t)
		if _, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main"}); err != nil {
			t.Fatal(err)
		}
		leave(t, s)
		before := len(f.Requests())
		if left, err := s.follow(t.Context(), time.Now()); err != nil || left != 0 {
			t.Errorf("%s: %d wait, %v", name, left, err)
		}
		if a := last(t, s); a.Result != keep.Unknown || a.Reason != "connection_gone" {
			t.Errorf("%s: the log says %s, %q", name, a.Result, a.Reason)
		}
		for _, r := range f.Requests()[before:] {
			if strings.Contains(r.Route, "/pulls/2") {
				t.Errorf("%s: another site was asked: %s", name, r.Route)
			}
		}
	}
}

// TestNewMergesDoNotPutOffTheLook sends one merge after the other, faster than the
// follower looks.
func TestNewMergesDoNotPutOffTheLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		looks := 0
		s := &Service{sent: make(chan struct{}, 1), Logger: slog.New(slog.DiscardHandler)}
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		done := make(chan struct{})
		go func() {
			defer close(done)
			for pause(ctx, 2*time.Second) {
				s.sent <- struct{}{}
			}
		}()
		s.looking(ctx, func(context.Context, time.Time) (int, error) { looks++; return 1, nil })
		<-done
		if looks < 15 {
			t.Errorf("%d looks within a minute, want one about every three seconds", looks)
		}
	})
}
