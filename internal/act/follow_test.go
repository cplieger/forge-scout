package act

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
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
		"merged":                       {what: "pulls.merge", site: func(pr *githubtest.PullRequest) { pr.State = "MERGED" }, ends: keep.Done},
		"closed":                       {what: "pulls.merge", site: func(pr *githubtest.PullRequest) { pr.State = "CLOSED" }, ends: keep.Refused, reason: "not_mergeable"},
		"open":                         {what: "pulls.merge", after: 9 * time.Minute, ends: keep.Pending},
		"open for long":                {what: "pulls.merge", after: 11 * time.Minute, ends: keep.Unknown, reason: "not_shown"},
		"waits for its checks":         {what: "pulls.arm", site: func(pr *githubtest.PullRequest) { pr.AutoMerge = true }, ends: keep.Done},
		"a merge that was not to wait": {what: "pulls.merge", site: func(pr *githubtest.PullRequest) { pr.AutoMerge = true }, ends: keep.Pending},
	} {
		t.Run(name, func(t *testing.T) {
			s, f, _ := atWork(t)
			began := time.Now()
			if _, err := s.onItem(t.Context(), tc.what, forge.KindPullRequest, pull, "", func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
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
	if _, err := s.onItem(t.Context(), "pulls.merge", forge.KindPullRequest, pull, "", func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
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
		again := *s
		s = New(t.Context(), &again)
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
