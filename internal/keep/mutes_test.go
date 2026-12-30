package keep_test

import (
	"context"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

func TestAMuteHoldsWhileItsReasonIsTheSame(t *testing.T) {
	const day = 24 * 60
	h := full(1)
	item := func(r needs.Reason, mark string) needs.Waiting {
		return needs.Waiting{Reason: r, Item: h.Item.Address(), RepoID: 11, Mark: mark}
	}
	line := func(mark string) needs.Waiting {
		return needs.Waiting{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: "ci.yaml", Branch: "main", Run: 7, Mark: mark}
	}
	type step struct {
		now    []needs.Waiting
		minute int
		muted  bool
	}
	for name, tc := range map[string]struct {
		mute needs.Waiting
		then []step
	}{
		"the same":            {mute: line("7"), then: []step{{minute: 1, now: []needs.Waiting{line("7")}, muted: true}}},
		"a new failure":       {mute: line("7"), then: []step{{minute: 1, now: []needs.Waiting{line("9")}}, {minute: 2, now: []needs.Waiting{line("7")}}}},
		"away for a while":    {mute: item(needs.Ready, "a1"), then: []step{{minute: 1}, {minute: 29 * day, now: []needs.Waiting{item(needs.Ready, "a1")}, muted: true}, {minute: 40 * day, now: []needs.Waiting{item(needs.Ready, "a1")}, muted: true}}},
		"away for long":       {mute: item(needs.Ready, "a1"), then: []step{{minute: 1}, {minute: 32 * day}, {minute: 32*day + 1, now: []needs.Waiting{item(needs.Ready, "a1")}}}},
		"asked a second time": {mute: item(needs.ReviewRequested, ""), then: []step{{minute: 1, now: []needs.Waiting{item(needs.ReviewRequested, "")}, muted: true}, {minute: 2}, {minute: 3, now: []needs.Waiting{item(needs.ReviewRequested, "")}}}},
		"another reason":      {mute: item(needs.Ready, "a1"), then: []step{{minute: 1, now: []needs.Waiting{item(needs.Idle, "a1")}}}},
	} {
		t.Run(name, func(t *testing.T) {
			s, site, first, _ := store(t)
			save(t, s, site, first, []forge.Held{h})
			judge := func(minute int, now []needs.Waiting) []keep.Waits {
				t.Helper()
				if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
					t.Fatal(err)
				}
				all := waiting(t, s)
				return all
			}
			seen := judge(0, []needs.Waiting{tc.mute})[0]
			if ok, err := s.Mute(t.Context(), keep.Everyone, seen.ID, "another", "me", at(0)); ok || err != nil {
				t.Fatalf("Mute of what changed since it was seen = %v, %v, want nothing muted", ok, err)
			}
			if ok, err := s.Mute(t.Context(), keep.Everyone, seen.ID, seen.Mark, "me", at(0)); !ok || err != nil {
				t.Fatalf("Mute = %v, %v", ok, err)
			}
			for _, st := range tc.then {
				all := judge(st.minute, st.now)
				if len(all) != len(st.now) {
					t.Fatalf("minute %d: %+v", st.minute, all)
				}
				if len(all) == 1 && (all[0].MutedBy == "me" && all[0].MutedAt.Equal(at(0))) != st.muted {
					t.Errorf("minute %d: muted by %q at %v, want muted %v", st.minute, all[0].MutedBy, all[0].MutedAt, st.muted)
				}
			}
		})
	}
}

func TestUnmute(t *testing.T) {
	s, site, first, _ := store(t)
	h := full(1)
	save(t, s, site, first, []forge.Held{h})
	now := []needs.Waiting{{Reason: needs.Ready, Item: h.Item.Address(), RepoID: 11, Mark: "a1"}}
	if _, _, err := s.Judge(t.Context(), site, at(0), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
		t.Fatal(err)
	}
	all := waiting(t, s)
	if ok, err := s.Mute(t.Context(), keep.Everyone, all[0].ID, "a1", "me", at(0)); !ok || err != nil {
		t.Fatalf("Mute = %v, %v", ok, err)
	}
	for _, want := range []bool{true, false} {
		if ok, err := s.Unmute(t.Context(), keep.Everyone, all[0].ID); ok != want || err != nil {
			t.Errorf("Unmute = %v, %v, want %v", ok, err, want)
		}
	}
	if all = waiting(t, s); !all[0].MutedAt.IsZero() {
		t.Errorf("%+v waits, want it not muted", all)
	}
}

// What a scan can rebuild is emptied and read again after a new form or a
// restore: what a person muted is not.
func TestAMuteOutlivesTheTablesBeingReadAgain(t *testing.T) {
	for _, reason := range []needs.Reason{needs.Ready, needs.Assigned, needs.ReviewRequested, needs.ChangesRequested, needs.ChecksFailing} {
		t.Run(string(reason), func(t *testing.T) {
			s, site, first, _ := store(t)
			h := full(1)
			judge := func(minute int, now ...needs.Waiting) []keep.Waits {
				t.Helper()
				if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
					t.Fatal(err)
				}
				all := waiting(t, s)
				return all
			}
			waits := needs.Waiting{Reason: reason, Item: h.Item.Address(), RepoID: 11, Mark: "a1"}
			save(t, s, site, first, []forge.Held{h})
			seen := judge(0, waits)[0]
			if ok, err := s.Mute(t.Context(), keep.Everyone, seen.ID, seen.Mark, "me", at(0)); !ok || err != nil {
				t.Fatalf("Mute = %v, %v", ok, err)
			}
			if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from items`)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			judge(1)
			save(t, s, site, first, []forge.Held{h})
			if all := judge(2, waits); len(all) != 1 || all[0].MutedBy != "me" {
				t.Errorf("after the items were read again: %+v, want it muted still", all)
			}
		})
	}
}

// A review that is asked for a second time is told again, although the request
// was gone in between.
func TestAMuteEndsWithAnItemThatLeaves(t *testing.T) {
	s, site, first, second := store(t)
	h := full(1)
	waits := needs.Waiting{Reason: needs.ReviewRequested, Item: h.Item.Address(), RepoID: h.Item.RepoID}
	judge := func(minute int, now ...needs.Waiting) []keep.Waits {
		t.Helper()
		if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
			t.Fatal(err)
		}
		all := waiting(t, s)
		return all
	}
	leave := func(connection int64, minute int) {
		t.Helper()
		if err := s.SaveItems(t.Context(), site, connection, nil, []keep.Ended{{Address: h.Item.Address(), Asked: at(minute)}}); err != nil {
			t.Fatal(err)
		}
	}
	save(t, s, site, first, []forge.Held{h})
	save(t, s, site, second, []forge.Held{h})
	seen := judge(0, waits)[0]
	if ok, err := s.Mute(t.Context(), keep.Everyone, seen.ID, seen.Mark, "me", at(0)); !ok || err != nil {
		t.Fatalf("Mute = %v, %v", ok, err)
	}
	leave(first, 1)
	if all := judge(1, waits); all[0].MutedBy != "me" {
		t.Errorf("while another account keeps it: %+v, want it muted still", all)
	}
	leave(second, 2)
	judge(2)
	h.Asked = at(3)
	save(t, s, site, first, []forge.Held{h})
	if all := judge(3, waits); len(all) != 1 || all[0].MutedBy != "" {
		t.Errorf("asked for again: %+v, want it not muted", all)
	}
}

// TestAMuteOfWhatIsLeftOutDoesNotAge leaves a repository out for a year, or has its
// reason gone for as long.
func TestAMuteOfWhatIsLeftOutDoesNotAge(t *testing.T) {
	const day = 24 * 60
	for _, leftOut := range []bool{true, false} {
		s, site, first, _ := store(t)
		app(t, s, site, first)
		h := full(1)
		reason := needs.Waiting{Reason: needs.Assigned, Item: h.Item.Address(), RepoID: 11}
		judge := func(minute int, now ...needs.Waiting) {
			t.Helper()
			if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
				t.Fatal(err)
			}
		}
		save(t, s, site, first, []forge.Held{h})
		judge(1, reason)
		if ok, err := s.Mute(t.Context(), keep.Everyone, waiting(t, s)[0].ID, "", "me", at(1)); !ok || err != nil {
			t.Fatalf("Mute = %v, %v", ok, err)
		}
		repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", LeftOut: leftOut}
		if err := s.SaveRepositories(t.Context(), site, first, "me", at(2), []forge.Repo{repo}); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveItems(t.Context(), site, first, nil, []keep.Ended{{Address: h.Item.Address(), Asked: h.Asked, LeftOut: true}}); err != nil {
			t.Fatal(err)
		}
		for _, minute := range []int{2, 40 * day, 365 * day} {
			judge(minute)
		}
		h.Asked = at(366 * day)
		save(t, s, site, first, []forge.Held{h})
		judge(366*day, reason)
		if all := waiting(t, s); len(all) != 1 || (all[0].MutedBy == "me") != leftOut {
			t.Errorf("left out %v: a year later %+v waits, want it muted: %v", leftOut, all, leftOut)
		}
	}
}
