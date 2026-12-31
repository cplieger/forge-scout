package keep_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/keep/keeptest"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/go/sqlitestore"
)

func theOne(t *testing.T, s *keep.Store, reason needs.Reason) *keep.Waits {
	t.Helper()
	for _, w := range waiting(t, s) {
		if w.Reason == reason {
			return &w
		}
	}
	t.Fatalf("no %s waits: %+v", reason, waiting(t, s))
	return nil
}

func judged(t *testing.T, s *keep.Store, site int64, now time.Time, accounts ...poll.Account) {
	t.Helper()
	if _, _, err := (&poll.Site{Store: s, ID: site, Accounts: accounts}).Judge(t.Context(), now); err != nil {
		t.Fatal(err)
	}
}

// emptied has nothing left of what a backup does not hold.
func emptied(t *testing.T, s *keep.Store) {
	t.Helper()
	if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		for _, table := range keep.Part.NoBackup {
			_, failed := tx.ExecContext(ctx, "delete from "+table)
			err = errors.Join(err, failed)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

const day = 24 * 60

func nights(t *testing.T, s *keep.Store, site int64, from, to int) {
	t.Helper()
	var runs []forge.Run
	for n := from; n <= to; n++ {
		r := ran(int64(n+1), "main", forge.VerdictFailing, forge.TriggerSchedule)
		r.Created, r.Started = at(n*day), at(n*day)
		runs = append(runs, r)
	}
	if _, err := s.SaveRuns(t.Context(), site, at(to*day+1), runs); err != nil {
		t.Fatal(err)
	}
}

// TestAMuteOfAFailureOutlivesItsRuns has a nightly workflow fail for longer than runs are
// kept, and then pass once.
func TestAMuteOfAFailureOutlivesItsRuns(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	nights(t, s, site, 0, 60)
	judged(t, s, site, at(60*day+5))
	w := theOne(t, s, needs.WorkflowFailing)
	keeptest.Mute(t, s, w)
	since := w.Since
	for d := 61; d <= 68; d++ {
		nights(t, s, site, d, d)
		if err := s.DropOldRuns(t.Context(), site, at(d*day+3)); err != nil {
			t.Fatal(err)
		}
		judged(t, s, site, at(d*day+5))
		w = theOne(t, s, needs.WorkflowFailing)
		if !keeptest.Muted(t, s, w) || !w.Since.Equal(since) {
			t.Fatalf("night %d: %+v, want it muted, and since %v", d, w, since)
		}
	}
	for i, verdict := range []forge.Verdict{forge.VerdictPassing, forge.VerdictFailing} {
		r := ran(int64(1000+i), "main", verdict, forge.TriggerSchedule)
		r.Created, r.Started = at(69*day+i), at(69*day+i)
		if _, err := s.SaveRuns(t.Context(), site, at(69*day+2), []forge.Run{r}); err != nil {
			t.Fatal(err)
		}
	}
	judged(t, s, site, at(69*day+5))
	if w = theOne(t, s, needs.WorkflowFailing); keeptest.Muted(t, s, w) {
		t.Errorf("a failure after it had passed is muted: %+v", w)
	}
}

// TestAMuteOfAFailureOutlivesARestore has the runs read again from eight days back.
func TestAMuteOfAFailureOutlivesARestore(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	nights(t, s, site, 0, 20)
	judged(t, s, site, at(20*day+5))
	keeptest.Mute(t, s, theOne(t, s, needs.WorkflowFailing))
	emptied(t, s)
	app(t, s, site, first)
	nights(t, s, site, 13, 20) // [keep.RunsFrom]
	judged(t, s, site, at(20*day+30))
	if w := theOne(t, s, needs.WorkflowFailing); !keeptest.Muted(t, s, w) {
		t.Errorf("after the restore: no longer muted, mark %s", w.Mark)
	}
}

// TestAMuteDoesNotComeBackWithItsCommit has a push of b2 wait for its checks first, as each
// push does, and be ready then. Somebody sets the branch back to a1.
func TestAMuteDoesNotComeBackWithItsCommit(t *testing.T) {
	s, site, first, _ := store(t)
	h := full(1)
	save(t, s, site, first, []forge.Held{h})
	ready := func(mark string) needs.Waiting {
		return needs.Waiting{Reason: needs.Ready, Item: h.Item.Address(), RepoID: 11, Mark: mark}
	}
	judge := func(minute int, now ...needs.Waiting) {
		t.Helper()
		if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
			t.Fatal(err)
		}
	}
	judge(0, ready("a1"))
	keeptest.Mute(t, s, theOne(t, s, needs.Ready))
	judge(1)
	judge(2, ready("b2"))
	if keeptest.Muted(t, s, theOne(t, s, needs.Ready)) {
		t.Fatal("b2 is muted")
	}
	judge(3)
	judge(4, ready("a1"))
	if keeptest.Muted(t, s, theOne(t, s, needs.Ready)) {
		t.Error("the mute holds again after the branch was set back")
	}
}

// TestAMuteOutlivesItsConnection has Ann's own account asked for a review of a pull request
// that everybody sees through another connection. She removes hers and makes it again.
func TestAMuteOutlivesItsConnection(t *testing.T) {
	s := open(t)
	all := &keep.Connection{Key: "all", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true, Account: "robot"}
	hers := &keep.Connection{Key: "ann", Kind: "github", Web: "https://github.com", Person: ann, Account: "ann", AccountID: 5}
	pull := func(why forge.Why) forge.Held {
		h := full(1)
		h.Lost, h.Hidden, h.Item.Author, h.Item.Why, h.Item.Checks = time.Time{}, false, "her", why, forge.VerdictPassing
		return h
	}
	for c, why := range map[*keep.Connection]forge.Why{all: {Owner: true}, hers: {Review: true}} {
		if err := s.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		save(t, s, c.Site, c.ID, []forge.Held{pull(why)})
	}
	robot, me := poll.Account{Login: "robot", Shared: true}, poll.Account{Login: "ann", Person: ann}
	judged(t, s, all.Site, at(5), robot, me)
	keeptest.Mute(t, s, theOne(t, s, needs.ReviewRequested))
	if _, err := s.RemoveConnection(t.Context(), "ann", hers.Binding); err != nil {
		t.Fatal(err)
	}
	judged(t, s, all.Site, at(6), robot)
	again := &keep.Connection{Key: "ann", Kind: "github", Web: "https://github.com", Person: ann, Account: "ann", AccountID: 5}
	if err := s.SaveConnection(t.Context(), again, 0); err != nil {
		t.Fatal(err)
	}
	h := pull(forge.Why{Review: true})
	h.Asked = at(7)
	save(t, s, again.Site, again.ID, []forge.Held{h})
	judged(t, s, all.Site, at(8), robot, me)
	if w := theOne(t, s, needs.ReviewRequested); w.Person != ann || !keeptest.Muted(t, s, w) {
		t.Errorf("connected again: %+v is no longer muted", w)
	}
}

// TestAMuteOfAnOffWorkflowOutlivesItsOwner takes the owner off and names them again. Then
// the workflow is switched on, and goes off once more.
func TestAMuteOfAnOffWorkflowOutlivesItsOwner(t *testing.T) {
	s := open(t)
	hers := &keep.Connection{Key: "first", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
	if err := s.SaveConnection(t.Context(), hers, 0); err != nil {
		t.Fatal(err)
	}
	site, first := hers.Site, hers.ID
	app(t, s, site, first)
	list := func(minute int, state forge.WorkflowState) {
		t.Helper()
		if err := s.SaveWorkflows(t.Context(), site, 11, at(minute), []forge.Workflow{{RepoID: 11, ID: 1, Path: "ci.yaml", Name: "CI", State: state}}); err != nil {
			t.Fatal(err)
		}
	}
	list(1, forge.WorkflowOther)
	list(2, forge.WorkflowOffInactivity)
	judged(t, s, site, at(3))
	w := theOne(t, s, needs.WorkflowDisabled)
	keeptest.Mute(t, s, w)
	c, err := s.ConnectionAt(t.Context(), "first")
	if err != nil {
		t.Fatal(err)
	}
	for _, owners := range [][]string{nil, {"me"}} {
		c.Owners = owners
		if c, err = s.ChangeConnection(t.Context(), &c); err != nil {
			t.Fatal(err)
		}
		judged(t, s, site, at(4))
	}
	app(t, s, site, first)
	list(5, forge.WorkflowOffInactivity)
	judged(t, s, site, at(6))
	if now := theOne(t, s, needs.WorkflowDisabled); !keeptest.Muted(t, s, now) {
		t.Errorf("no longer muted: mark %q, muted was %q", now.Mark, w.Mark)
	}
	list(7, forge.WorkflowOn)
	list(8, forge.WorkflowOffInactivity)
	judged(t, s, site, at(9))
	if now := theOne(t, s, needs.WorkflowDisabled); keeptest.Muted(t, s, now) {
		t.Errorf("off once more it is muted: %+v", now)
	} else {
		keeptest.Mute(t, s, now)
	}
	emptied(t, s) // a backup knows the mute and not the workflows
	app(t, s, site, first)
	list(10, forge.WorkflowOn)
	list(11, forge.WorkflowOffInactivity)
	judged(t, s, site, at(12))
	if now := theOne(t, s, needs.WorkflowDisabled); keeptest.Muted(t, s, now) {
		t.Errorf("seen to run after a restore, and off once more, it is muted: %+v", now)
	}
}

// TestAnOwnerTakenOffMakesNothingNew has a pull request fail its checks for everybody until
// Ann takes its owner off, and for her alone then.
func TestAnOwnerTakenOffMakesNothingNew(t *testing.T) {
	s := open(t)
	hers := &keep.Connection{Key: "ann", Kind: "github", Web: "https://github.com", Person: ann, Account: "ann", AccountID: 5, Owners: []string{"me"}}
	if err := s.SaveConnection(t.Context(), hers, 0); err != nil {
		t.Fatal(err)
	}
	h := full(1)
	h.Lost, h.Hidden, h.Item.Why = time.Time{}, false, forge.Why{Owner: true, Assigned: true}
	save(t, s, hers.Site, hers.ID, []forge.Held{h})
	me := poll.Account{Login: "ann", Person: ann}
	judged(t, s, hers.Site, at(5), me)
	was := theOne(t, s, needs.ChecksFailing)
	c, err := s.ConnectionAt(t.Context(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	c.Owners = nil
	if _, err := s.ChangeConnection(t.Context(), &c); err != nil {
		t.Fatal(err)
	}
	judged(t, s, hers.Site, at(500), me)
	now := theOne(t, s, needs.ChecksFailing)
	if now.Person != ann || now.Up.Equal(at(500)) {
		t.Errorf("it came up at %v and is %v by now for %d, which is news", was.Up, now.Up, now.Person)
	}
}

// TestAFailureAfterALongRestIsNews has a workflow that runs four times a year: it fails and is
// muted, passes the next day, and fails again when that run is no longer stored.
func TestAFailureAfterALongRestIsNews(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	run := func(on int, verdict forge.Verdict) {
		t.Helper()
		r := ran(int64(on+1), "main", verdict, forge.TriggerSchedule)
		r.Created, r.Started = at(on*day), at(on*day)
		if _, err := s.SaveRuns(t.Context(), site, at(on*day+1), []forge.Run{r}); err != nil {
			t.Fatal(err)
		}
		if err := s.DropOldRuns(t.Context(), site, at(on*day+2)); err != nil {
			t.Fatal(err)
		}
		judged(t, s, site, at(on*day+3))
	}
	run(0, forge.VerdictFailing)
	keeptest.Mute(t, s, theOne(t, s, needs.WorkflowFailing))
	run(1, forge.VerdictPassing)
	if all := waiting(t, s); len(all) != 0 {
		t.Fatalf("after it has passed %+v waits", all)
	}
	run(90, forge.VerdictFailing)
	if w := theOne(t, s, needs.WorkflowFailing); keeptest.Muted(t, s, w) {
		t.Errorf("the new failure is muted: %+v", w)
	}
}

// TestAMuteOfOneAccountOutlivesIt has Ann assigned by one account to what another one of
// hers opened. She removes the first and makes it again.
func TestAMuteOfOneAccountOutlivesIt(t *testing.T) {
	s := open(t)
	opened, assigned := &keep.Connection{Key: "opened", Person: ann}, &keep.Connection{Key: "assigned", Person: ann}
	hold := func(c *keep.Connection, minute int, why forge.Why) {
		t.Helper()
		c.Kind, c.Web = "github", "https://github.com"
		if err := s.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		h := full(1)
		h.Lost, h.Hidden, h.Asked, h.Item.Why, h.Item.Checks = time.Time{}, false, at(minute), why, forge.VerdictPassing
		save(t, s, c.Site, c.ID, []forge.Held{h})
		judged(t, s, c.Site, at(minute), poll.Account{Login: "ann", Person: ann})
	}
	hold(opened, 1, forge.Why{Opened: true})
	hold(assigned, 2, forge.Why{Assigned: true})
	keeptest.Mute(t, s, theOne(t, s, needs.Assigned))
	if _, err := s.RemoveConnection(t.Context(), "assigned", assigned.Binding); err != nil {
		t.Fatal(err)
	}
	judged(t, s, opened.Site, at(3), poll.Account{Login: "ann", Person: ann})
	hold(&keep.Connection{Key: "assigned", Person: ann}, 4, forge.Why{Assigned: true})
	if w := theOne(t, s, needs.Assigned); !keeptest.Muted(t, s, w) {
		t.Errorf("connected again it is no longer muted: %+v", w)
	}
}
