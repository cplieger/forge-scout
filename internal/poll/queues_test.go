package poll_test

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// TestAQueueInARound has one pull request go through a queue, one be put out of it, and
// one whose branch has none.
func TestAQueueInARound(t *testing.T) {
	f, c := home(t)
	c.Queues = mergequeue.Source{}
	joined := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	set := func(n int, base, state string, entry *githubtest.QueueEntry) {
		pr := githubtest.PullRequest{
			Number: n, Title: "t", Author: "her", AuthorType: "User", State: state, HeadRef: "f", HeadSHA: "a1", BaseRef: base, Mergeable: "MERGEABLE", MergeState: "CLEAN",
			CreatedAt: began, UpdatedAt: began, MergeQueue: base == "main", QueueEntry: entry,
		}
		f.Pulls.Set("me/app", &pr)
	}
	for n, base := range map[int]string{1: "main", 2: "main", 3: "next"} {
		f.Pulls.Add("me/app", &githubtest.PullRequest{Number: n, State: "OPEN", HeadSHA: "a1", BaseRef: base, HeadRef: "f"})
		set(n, base, "OPEN", nil)
	}
	round := func(minute int) (ready []int) {
		t.Helper()
		var told poll.Told
		for _, err := range []error{c.Repositories(t.Context(), &told), c.Items(t.Context(), &told), c.ReadQueues(t.Context(), &told, 0)} {
			if err != nil {
				t.Fatal(err)
			}
		}
		if len(told.Cut) > 0 {
			t.Errorf("minute %d: %v is cut", minute, told.Cut)
		}
		site := poll.Site{Store: c.Store, ID: c.Site, Accounts: []poll.Account{{Login: "me", Shared: true}}}
		if _, _, err := site.Judge(t.Context(), at(minute)); err != nil {
			t.Fatal(err)
		}
		for _, w := range waiting(t, c.Store) {
			if w.Reason == needs.Ready {
				ready = append(ready, w.Item.Number)
			}
		}
		slices.Sort(ready)
		return ready
	}
	queues := func() (in []int, left []string) {
		t.Helper()
		places, gone, err := c.Store.Queues(t.Context(), keep.Everyone, time.Now().Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		for i := range places {
			in = append(in, places[i].Number)
		}
		for i := range gone {
			left = append(left, map[bool]string{true: "merged ", false: "dropped "}[gone[i].Merged]+gone[i].Repo+" "+gone[i].Branch+" "+string(rune('0'+gone[i].Number)))
		}
		return in, left
	}
	if ready := round(1); !slices.Equal(ready, []int{1, 2, 3}) {
		t.Errorf("before any is in line %v are ready, want all three", ready)
	}
	set(1, "main", "OPEN", &githubtest.QueueEntry{EnqueuedAt: joined, State: "MERGEABLE", Position: 1, Enqueuer: "her", EnqueuerType: "User"})
	set(2, "main", "OPEN", &githubtest.QueueEntry{EnqueuedAt: joined, State: "QUEUED", Position: 2, Enqueuer: "her", EnqueuerType: "User"})
	if ready := round(2); !slices.Equal(ready, []int{3}) {
		t.Errorf("with two in line %v are ready, want the third", ready)
	}
	if in, left := queues(); !slices.Equal(in, []int{1, 2}) || len(left) != 0 {
		t.Errorf("in line are %v, and %v left, want 1 before 2 and none", in, left)
	}
	set(1, "main", "MERGED", nil)
	set(2, "main", "OPEN", nil)
	if ready := round(3); !slices.Equal(ready, []int{2, 3}) {
		t.Errorf("once the queue has moved %v are ready, want the one that was put out too", ready)
	}
	in, left := queues()
	if slices.Sort(left); len(in) != 0 || !slices.Equal(left, []string{"dropped me/app main 2", "merged me/app main 1"}) {
		t.Errorf("in line are %v, and %v left", in, left)
	}
	round(4)
	if _, again := queues(); len(again) != 2 {
		t.Errorf("after another look %v left, want each once", again)
	}
	all, err := c.Store.OpenItems(t.Context(), keep.Everyone, forge.KindPullRequest)
	if err != nil {
		t.Fatal(err)
	}
	for i := range all {
		if (all[i].Number == 2) == all[i].LeftQueue.IsZero() {
			t.Errorf("%d left its queue at %v", all[i].Number, all[i].LeftQueue)
		}
	}
}

// TestAQueueThatCannotBeRead has the site fail while one stands in line.
func TestAQueueThatCannotBeRead(t *testing.T) {
	f, c := home(t)
	c.Queues = mergequeue.Source{}
	f.Pulls.Add("me/app", &githubtest.PullRequest{
		Number: 1, MergeQueue: true, Title: "t", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: "a1", BaseRef: "main", CreatedAt: began, UpdatedAt: began,
		QueueEntry: &githubtest.QueueEntry{EnqueuedAt: began, State: "QUEUED", Position: 1},
	})
	turn(t, c, 1)
	var told poll.Told
	if err := c.ReadQueues(t.Context(), &told, 0); err != nil || len(told.Cut) != 0 {
		t.Fatal(err, told.Cut)
	}
	f.Answer("POST /graphql", 502, nil, "")
	if err := c.ReadQueues(t.Context(), &told, 0); err != nil || len(told.Cut) != 1 {
		t.Errorf("ReadQueues = %v, cut %v, want it said", err, told.Cut)
	}
	if in, left, err := c.Store.Queues(t.Context(), keep.Everyone, began); err != nil || len(in) != 1 || len(left) != 0 {
		t.Errorf("in line are %+v, and %+v left, %v, want it as before", in, left, err)
	}
}

// look reads everything of c but the runs.
func look(t *testing.T, c *poll.Connection) {
	t.Helper()
	var told poll.Told
	for _, err := range []error{c.Repositories(t.Context(), &told), c.Items(t.Context(), &told), c.ReadQueues(t.Context(), &told, 0)} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// lines are the numbers that stand in a queue, and how many left one.
func lines(t *testing.T, s *keep.Store) (in []int, left int) {
	t.Helper()
	all, gone, err := s.Queues(t.Context(), keep.Everyone, began.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for i := range all {
		in = append(in, all[i].Number)
	}
	return in, len(gone)
}

// queued is a pull request of a branch that a queue merges into.
func queued(n int, state string, entry *githubtest.QueueEntry) *githubtest.PullRequest {
	return &githubtest.PullRequest{
		Number: n, Title: "t", Author: "her", AuthorType: "User", State: state, HeadRef: "f", HeadSHA: "a1", BaseRef: "main", Mergeable: "MERGEABLE", MergeState: "CLEAN",
		CreatedAt: began, UpdatedAt: began, MergeQueue: true, QueueEntry: entry,
	}
}

// TestATrainOfStrangers has the person open one merge request in a project of others,
// whose train is full.
func TestATrainOfStrangers(t *testing.T) {
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
	f.Add(gitlabtest.Namespace{Path: "big", ID: 300, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "big/one", Name: "one", ID: 31, DefaultBranch: "main", Visibility: "public", MergeTrains: true})
	for iid, author := range map[int]string{1: "me", 2: "stranger"} {
		f.MergeRequests.Add(31, &gitlabtest.MergeRequest{IID: iid, Title: "t", Author: author, SourceBranch: "f", TargetBranch: "main", HeadSHA: "a1", State: "opened", CreatedAt: began, UpdatedAt: began})
	}
	f.Merge.AddCar(31, &gitlabtest.Car{IID: 2, User: "stranger", CreatedAt: began, Status: "fresh", PipelineStatus: "running", PipelineID: 1})
	r, err := sites.NewReader(t.Context(), f.Client(t, "glpat-test"))
	if err != nil {
		t.Fatal(err)
	}
	s := keep.New(storetest.DB(t, keep.Parts()...))
	conn := &keep.Connection{Key: "home", Kind: "gitlab", Web: f.WebURL(), Owners: []string{"me"}, Shared: true}
	if err := s.SaveConnection(t.Context(), conn, 0); err != nil {
		t.Fatal(err)
	}
	c := &poll.Connection{Reader: r, Store: s, ID: conn.ID, Site: conn.Site, Queues: mergequeue.Source{}}
	look(t, c)
	if asks, err := s.InQueues(t.Context(), c.ID, true); err != nil || len(asks) != 1 || !slices.Equal(asks[0].Numbers, []int{1}) {
		t.Errorf("asked for are %+v, %v, want the person's own alone", asks, err)
	}
	if in, _ := lines(t, s); len(in) != 0 {
		t.Errorf("in line are %v, want none of the strangers'", in)
	}
	f.Merge.AddCar(31, &gitlabtest.Car{IID: 1, CreatedAt: began, Status: "fresh", PipelineStatus: "running", PipelineID: 2})
	look(t, c)
	if places, _, err := s.Queues(t.Context(), keep.Everyone, began); err != nil || len(places) != 1 || places[0].Number != 1 || places[0].Position != 2 {
		t.Errorf("in line are %+v, %v, want the person's at place 2", places, err)
	}
}

// TestAQueueOfTwoConnections has the second look last, and never again.
func TestAQueueOfTwoConnections(t *testing.T) {
	f, a := home(t)
	a.Queues = mergequeue.Source{}
	conn := &keep.Connection{Key: "work", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
	if err := a.Store.SaveConnection(t.Context(), conn, 0); err != nil {
		t.Fatal(err)
	}
	b := *a
	b.ID = conn.ID
	f.Pulls.Add("me/app", queued(1, "OPEN", &githubtest.QueueEntry{EnqueuedAt: began, State: "QUEUED", Position: 1}))
	look(t, a)
	look(t, &b)
	f.Pulls.Set("me/app", queued(1, "MERGED", nil))
	look(t, a)
	if in, left := lines(t, a.Store); len(in) != 0 || left != 1 {
		t.Errorf("in line are %v, and %d left, want none and one", in, left)
	}
}

// TestAStackInAQueue has one stack in line, and one whose branch has no queue.
func TestAStackInAQueue(t *testing.T) {
	f, c := home(t)
	c.Queues = mergequeue.Source{}
	for n := 1; n <= 4; n++ {
		pr := queued(n, "OPEN", nil)
		if pr.Stack, pr.StackPosition = 7, n; n <= 2 {
			pr.QueueEntry = &githubtest.QueueEntry{EnqueuedAt: began, State: "QUEUED", Position: n}
		} else {
			pr.Stack, pr.StackPosition, pr.MergeQueue, pr.BaseRef = 8, n-2, false, "next"
		}
		f.Pulls.Add("me/app", pr)
	}
	look(t, c)
	if in, _ := lines(t, c.Store); !slices.Equal(in, []int{1, 2}) {
		t.Errorf("in line are %v, want the stack of 1 and 2", in)
	}
	_, all := turn(t, c, 1)
	for i := range all {
		if all[i].Reason == needs.Ready {
			t.Errorf("%d is ready, and nothing here can merge a stack", all[i].Item.Number)
		}
	}
}
