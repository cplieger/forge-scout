package poll_test

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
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
		site := poll.Site{Store: c.Store, ID: c.Site, Persons: []string{"me"}}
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
		places, gone, err := c.Store.Queues(t.Context(), time.Now().Add(-time.Hour))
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
	all, err := c.Store.OpenItems(t.Context(), forge.KindPullRequest)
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
	if in, left, err := c.Store.Queues(t.Context(), began); err != nil || len(in) != 1 || len(left) != 0 {
		t.Errorf("in line are %+v, and %+v left, %v, want it as before", in, left, err)
	}
}
