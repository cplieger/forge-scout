package act

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/gitea/giteatest"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
)

// lab is a service over a simulated GitLab whose pull request 2 is as mr says.
func lab(t *testing.T, mr *gitlabtest.MergeRequest) *Service {
	t.Helper()
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
	f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "team/app", Name: "app", ID: 11, DefaultBranch: "main", AccessLevel: 40, Visibility: "private", MergeMethod: "merge", SquashOption: "default_off"})
	mr.IID, mr.Title, mr.State, mr.Author, mr.SourceBranch, mr.TargetBranch, mr.HeadSHA = 2, "two", "opened", "her", "f", "main", head
	mr.CreatedAt, mr.UpdatedAt, mr.Mergeable = time.Now(), time.Now(), true
	f.MergeRequests.Add(11, mr)
	return over(t, "gitlab", f.WebURL(), []string{"team"}, func() *forgeapi.Client { return f.Client(t, "glpat-test") })
}

// tea is the same over a simulated Gitea.
func tea(t *testing.T, pending bool) *Service {
	t.Helper()
	f := giteatest.New(t, forgeapi.ProductGitea)
	f.SetUser(&giteatest.User{Login: "me", ID: 1})
	f.AddRepo(&giteatest.Repo{Owner: "me", Name: "app", ID: 11, DefaultBranch: "main", Push: true, HasIssues: true, CreatedAt: time.Now(), UpdatedAt: time.Now()})
	f.Pulls.Add("me/app", &giteatest.PullRequest{
		Number: 2, Title: "two", State: "open", Author: "her", HeadRef: "f", HeadSHA: head, BaseRef: "main", Mergeable: true, ChecksPending: pending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	conn, _ := f.Connection()
	return over(t, "gitea", conn.WebBaseURL, []string{"me"}, func() *forgeapi.Client { return f.Client(t, "gitea-test") })
}

// standing is how the site has pull request 2.
func standing(t *testing.T, s *Service) forgeapi.MergeStatus {
	t.Helper()
	c, err := s.Open(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r, err := sites.NewReader(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := r.Ref(new(last(t, s).Repo))
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.MergeStatus(t.Context(), ref, forgeapi.PRRef{Number: 2}, 11)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// TestAMergeAtTheOtherSites presses at GitLab and Gitea and holds the log to what
// the site has afterwards.
func TestAMergeAtTheOtherSites(t *testing.T) {
	running := func() *gitlabtest.MergeRequest {
		return &gitlabtest.MergeRequest{DetailedMergeStatus: "MERGEABLE", PipelineStatus: "RUNNING"}
	}
	now, green := sites.Merge{Head: head, Target: "main"}, sites.Merge{Head: head, Target: "main", WhenGreen: true}
	squash, later, other := now, green, green
	squash.Method = "squash"
	later.LaterCommits, later.Method = true, "merge"
	other.LaterCommits, other.Method = true, "squash"
	for name, tc := range map[string]struct {
		site    func(t *testing.T) *Service
		presses []sites.Merge
		ends    keep.Result
		reason  string
		state   forgeapi.PRState
		armed   forgeapi.Support
	}{
		"GitLab, now": {
			site: func(t *testing.T) *Service {
				return lab(t, &gitlabtest.MergeRequest{DetailedMergeStatus: "MERGEABLE", PipelineStatus: "SUCCESS"})
			},
			presses: []sites.Merge{now}, ends: keep.Done, state: forgeapi.PRStateMerged,
		},
		"GitLab, now, squashed though it is not set so": {
			site: func(t *testing.T) *Service {
				return lab(t, &gitlabtest.MergeRequest{DetailedMergeStatus: "MERGEABLE", PipelineStatus: "SUCCESS"})
			},
			presses: []sites.Merge{squash}, ends: keep.Refused, reason: "strategy_not_allowed", state: forgeapi.PRStateOpen,
		},
		"GitLab, now, while a pipeline runs": {
			site: func(t *testing.T) *Service { return lab(t, running()) }, presses: []sites.Merge{now}, ends: keep.Done, reason: "waits_for_checks", state: forgeapi.PRStateOpen, armed: forgeapi.SupportYes,
		},
		"GitLab, once it is green, of this commit alone": {
			site: func(t *testing.T) *Service { return lab(t, running()) }, presses: []sites.Merge{green}, ends: keep.Done, state: forgeapi.PRStateOpen, armed: forgeapi.SupportYes,
		},
		"Gitea, now": {
			site: func(t *testing.T) *Service { return tea(t, false) }, presses: []sites.Merge{squash}, ends: keep.Done, state: forgeapi.PRStateMerged,
		},
		"Gitea, once it is green, of this commit alone": {
			site: func(t *testing.T) *Service { return tea(t, true) }, presses: []sites.Merge{green}, ends: keep.Refused, reason: "later_commits", state: forgeapi.PRStateOpen,
		},
		"Gitea, once it is green, and then in another way": {
			site: func(t *testing.T) *Service { return tea(t, true) }, presses: []sites.Merge{later, other}, ends: keep.Refused, reason: "already_armed", state: forgeapi.PRStateOpen,
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := tc.site(t)
			for i := range tc.presses {
				what := "pulls.merge"
				if tc.presses[i].WhenGreen {
					what = "pulls.arm"
				}
				_, err := s.merge(t.Context(), what, pull, &tc.presses[i])
				if i < len(tc.presses)-1 && err != nil {
					t.Fatalf("press %d = %v", i, err)
				}
			}
			a, st := last(t, s), standing(t, s)
			if a.Result != tc.ends || a.Reason != tc.reason {
				t.Errorf("the log says %s, %q, want %s, %q", a.Result, a.Reason, tc.ends, tc.reason)
			}
			if st.State != tc.state || tc.armed == forgeapi.SupportYes && st.AutoMergeArmed != tc.armed {
				t.Errorf("the site has it %s, waiting for its checks %v, want %s, %v", st.State, st.AutoMergeArmed, tc.state, tc.armed)
			}
			if !strings.HasPrefix(a.Detail, head+" into main") {
				t.Errorf("the log says of what: %q", a.Detail)
			}
		})
	}
}

// TestTheMethodIsSent squashes at GitHub.
func TestTheMethodIsSent(t *testing.T) {
	s, f, _ := atWork(t)
	if _, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main", Method: "squash"}); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Requests() {
		if strings.HasSuffix(r.Route, "/pulls/2/merge-async") && strings.HasPrefix(r.Route, "PUT ") {
			if !strings.Contains(r.Body, `"merge_method":"squash"`) {
				t.Errorf("GitHub got %s, want it squashed", r.Body)
			}
			return
		}
	}
	t.Error("no merge was sent")
}

// TestAMergeThatWasThereBefore has somebody else merge first.
func TestAMergeThatWasThereBefore(t *testing.T) {
	s, f, _ := atWork(t)
	pr := f.Pulls.Get("me/app", 2)
	pr.State, pr.MergedBy = "MERGED", "her"
	f.Pulls.Set("me/app", &pr)
	before := len(f.Requests())
	if a, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main"}); err != nil || a.Result != keep.Done || a.Reason != "already_merged" {
		t.Errorf("the merge = %s, %q, %v, want it told as merged before", a.Result, a.Reason, err)
	}
	if sent := changes(f, before); len(sent) != 0 {
		t.Errorf("%q was sent", sent)
	}
	if _, _, err := s.Store.ItemAt(t.Context(), kim, 1, "11", forge.KindPullRequest, 2); err == nil {
		t.Error("the merged one is still listed")
	}
}

// TestTakingBackAMergeWhoseAnswerIsLost goes through, and ends what nobody knew the
// end of.
func TestTakingBackAMergeWhoseAnswerIsLost(t *testing.T) {
	s, f, _ := atWork(t)
	pr := f.Pulls.Get("me/app", 2)
	pr.AutoMerge = true
	f.Pulls.Set("me/app", &pr)
	if _, err := s.onItem(t.Context(), "pulls.arm", forge.KindPullRequest, pull, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		return sites.Merging{Waits: true}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cancelMerge(t.Context(), "pulls.cancel_auto_merge", pull, "b2c3d4e5", "main"); refusal(err) == nil {
		t.Error("it is taken back for another commit than the person saw")
	}
	if left, err := s.Store.Followed(t.Context()); err != nil || len(left) != 1 {
		t.Errorf("after the refusal %d are followed, %v, want the merge that waits still", len(left), err)
	}
	if _, err := s.cancelMerge(t.Context(), "pulls.cancel_auto_merge", pull, head, "main"); err != nil {
		t.Errorf("taking it back = %v", err)
	}
	if pr := f.Pulls.Get("me/app", 2); pr.AutoMerge {
		t.Error("it waits for its checks still")
	}
	all, err := s.Store.Actions(t.Context(), keep.Everyone)
	if err != nil || len(all) != 3 || all[2].Result != keep.Unknown || all[2].Reason != "taken_back" {
		t.Errorf("the log = %+v, %v, want the first ended", all, err)
	}
}

// TestAMergeUnderWayIsNotTakenBack arms one that its site merges at once, which it
// says by a ticket.
func TestAMergeUnderWayIsNotTakenBack(t *testing.T) {
	s, _, _ := atWork(t)
	if _, err := s.onItem(t.Context(), "pulls.arm", forge.KindPullRequest, pull, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		return sites.Merging{Waits: true, Ticket: "t"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err := s.cancelMerge(t.Context(), "pulls.cancel_auto_merge", pull, head, "main")
	if e, ok := errors.AsType[*keep.UnderWayError](err); !ok || e.Number != 1 {
		t.Errorf("taking it back = %v, want the merge named", err)
	}
	if left, err := s.Store.Followed(t.Context()); err != nil || len(left) != 1 {
		t.Errorf("%d are followed, %v", len(left), err)
	}
}

// TestWhatHasEndedStaysAsItIs has the follower come back with an old answer.
func TestWhatHasEndedStaysAsItIs(t *testing.T) {
	s, _, _ := atWork(t)
	a := keep.Action{Site: 1, What: "pulls.arm", Kind: "pull_request", ID: 2, Result: keep.Pending, Began: time.Now()}
	if err := s.Store.Begin(t.Context(), &a); err != nil {
		t.Fatal(err)
	}
	for _, how := range []keep.Result{keep.Unknown, keep.Done} {
		a.Result, a.Ended = how, time.Now()
		if err := s.Store.End(t.Context(), &a); err != nil {
			t.Fatal(err)
		}
	}
	if got := last(t, s); got.Result != keep.Unknown {
		t.Errorf("the log says %s, want what was written first", got.Result)
	}
}

// TestAMergeThroughTheQueue has a branch that only a queue merges into.
func TestAMergeThroughTheQueue(t *testing.T) {
	s, f, _ := atWork(t)
	inQueue(f, func(*githubtest.PullRequest) {})
	const pull = "1.11.2"
	if _, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main"}); err == nil {
		t.Error("a direct merge goes past the queue")
	}
	if a := last(t, s); a.Result != keep.Refused || a.Reason != "queue_required" || a.ByQueue {
		t.Errorf("the direct merge = %+v, want queue_required", a)
	}
	a, err := s.merge(t.Context(), "pulls.merge", pull, &sites.Merge{Head: head, Target: "main", ByQueue: true})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); a.Result == keep.Pending; time.Sleep(20 * time.Millisecond) {
		if _, err := s.follow(t.Context(), time.Now()); err != nil {
			t.Fatal(err)
		}
		if a = last(t, s); time.Now().After(deadline) {
			t.Fatalf("the merge does not end: %+v", a)
		}
	}
	if a.Result != keep.Done || a.Reason != sites.NoteQueued || !a.ByQueue || !strings.Contains(a.Detail, "through the queue") {
		t.Errorf("the merge = %+v, want it in line", a)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		in, _, err := s.Store.Queues(t.Context(), keep.Everyone, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(in) == 1 && in[0].Number == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("in line are %+v, want pull request 2", in)
		}
	}
}

// TestTheEndOfALostMergeThroughTheQueue has an answer get lost while the site has put
// the pull request in line.
func TestTheEndOfALostMergeThroughTheQueue(t *testing.T) {
	s, f, _ := atWork(t)
	const pull = "1.11.2"
	if _, err := s.onItem(t.Context(), "pulls.merge", forge.KindPullRequest, pull, keep.Action{ByQueue: true}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		return sites.Merging{Waits: true}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if left, err := s.follow(t.Context(), time.Now()); err != nil || left != 1 {
		t.Errorf("while the site shows nothing %d wait, %v, want one", left, err)
	}
	inQueue(f, func(pr *githubtest.PullRequest) {
		pr.QueueEntry = &githubtest.QueueEntry{EnqueuedAt: time.Now(), State: "QUEUED", Position: 1}
	})
	if left, err := s.follow(t.Context(), time.Now()); err != nil || left != 0 {
		t.Errorf("once it stands in line %d wait, %v", left, err)
	}
	if a := last(t, s); a.Result != keep.Done || a.Reason != sites.NoteQueued {
		t.Errorf("the merge = %+v, want it queued", a)
	}
}

// inQueue has pull request 2 of f merge through a queue, as edit changes it.
func inQueue(f *githubtest.Fake, edit func(pr *githubtest.PullRequest)) {
	pr := githubtest.PullRequest{
		Number: 2, Title: "two", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: head, BaseRef: "main", Mergeable: "MERGEABLE", MergeState: "CLEAN",
		CreatedAt: time.Now(), UpdatedAt: time.Now(), MergeQueue: true,
	}
	edit(&pr)
	f.Pulls.Set("me/app", &pr)
}

// TestWhatWaitsForAQueueIsTakenBack arms one whose checks still run.
func TestWhatWaitsForAQueueIsTakenBack(t *testing.T) {
	s, f, _ := atWork(t)
	const pull = "1.11.2"
	inQueue(f, func(pr *githubtest.PullRequest) { pr.MergeState = "BLOCKED" })
	if a, err := s.merge(t.Context(), "pulls.arm", pull, &sites.Merge{Head: head, Target: "main", ByQueue: true, WhenGreen: true, LaterCommits: true}); err != nil || a.Result != keep.Done {
		t.Fatalf("arm = %+v, %v", a, err)
	}
	if !f.Pulls.Get("me/app", 2).AutoMerge {
		t.Fatal("nothing waits")
	}
	if a, err := s.cancelMerge(t.Context(), "pulls.cancel_auto_merge", pull, head, "main"); err != nil || a.Result != keep.Done || f.Pulls.Get("me/app", 2).AutoMerge {
		t.Errorf("taking it back = %+v, %v, and it waits still: %v", a, err, f.Pulls.Get("me/app", 2).AutoMerge)
	}
}

// TestOnePutOutBeforeAnybodyLooked joins a queue, and leaves it before the first look.
func TestOnePutOutBeforeAnybodyLooked(t *testing.T) {
	s, f, _ := atWork(t)
	inQueue(f, func(*githubtest.PullRequest) {})
	if a, err := s.merge(t.Context(), "pulls.merge", "1.11.2", &sites.Merge{Head: head, Target: "main", ByQueue: true}); err != nil || a.Ticket == "" {
		t.Fatalf("the merge = %+v, %v, want a ticket", a, err)
	}
	pr := f.Pulls.Get("me/app", 2)
	if pr.QueueEntry == nil {
		t.Fatal("it does not stand in line")
	}
	pr.QueueEntry = nil
	f.Pulls.Set("me/app", &pr)
	left := 1
	for range 3 { // the site takes a moment to say how a ticket ended
		var err error
		if left, err = s.follow(t.Context(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if left != 0 {
		t.Errorf("%d wait still", left)
	}
	if a := last(t, s); a.Result != keep.Done || a.Reason != sites.NoteQueued {
		t.Errorf("the merge = %+v, want that it was in line", a)
	}
}

// TestATrainTakesOnlyTheWayThatIsSet asks for a squash that the merge request is not set
// to, and for a way that GitLab does not let anybody choose.
func TestATrainTakesOnlyTheWayThatIsSet(t *testing.T) {
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
	f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "team/app", Name: "app", ID: 11, DefaultBranch: "main", AccessLevel: 40, Visibility: "private", MergeMethod: "merge", SquashOption: "default_off", MergeTrains: true})
	f.MergeRequests.Add(11, &gitlabtest.MergeRequest{
		IID: 2, Title: "two", State: "opened", Author: "her", SourceBranch: "f", TargetBranch: "main", HeadSHA: head, DetailedMergeStatus: "MERGEABLE", PipelineStatus: "SUCCESS", Mergeable: true,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	s := over(t, "gitlab", f.WebURL(), []string{"team"}, func() *forgeapi.Client { return f.Client(t, "glpat-test") })
	for method, want := range map[string]keep.Result{"squash": keep.Refused, "rebase": keep.Refused} {
		if _, err := s.merge(t.Context(), "pulls.merge", "1.11.2", &sites.Merge{Head: head, Target: "main", Method: method, ByQueue: true}); err == nil {
			t.Errorf("%s is taken", method)
		}
		if a := last(t, s); a.Result != want || a.Reason != forgeapi.CodeStrategyNotAllowed {
			t.Errorf("%s = %+v, want strategy_not_allowed", method, a)
		}
	}
	if a, err := s.merge(t.Context(), "pulls.merge", "1.11.2", &sites.Merge{Head: head, Target: "main", ByQueue: true}); err != nil || a.Result != keep.Done || a.Reason != sites.NoteQueued {
		t.Errorf("the way that is set = %+v, %v, want it in line", a, err)
	}
}
