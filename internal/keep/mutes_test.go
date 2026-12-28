package keep_test

import (
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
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
				all, err := s.Waits(t.Context(), site)
				if err != nil {
					t.Fatal(err)
				}
				return all
			}
			seen := judge(0, []needs.Waiting{tc.mute})[0]
			if ok, err := s.Mute(t.Context(), seen.ID, "another", "me", at(0)); ok || err != nil {
				t.Fatalf("Mute of what changed since it was seen = %v, %v, want nothing muted", ok, err)
			}
			if ok, err := s.Mute(t.Context(), seen.ID, seen.Mark, "me", at(0)); !ok || err != nil {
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
	all, err := s.Waits(t.Context(), site)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Mute(t.Context(), all[0].ID, "a1", "me", at(0)); !ok || err != nil {
		t.Fatalf("Mute = %v, %v", ok, err)
	}
	for _, want := range []bool{true, false} {
		if ok, err := s.Unmute(t.Context(), all[0].ID); ok != want || err != nil {
			t.Errorf("Unmute = %v, %v, want %v", ok, err, want)
		}
	}
	if all, err = s.Waits(t.Context(), site); err != nil || !all[0].MutedAt.IsZero() {
		t.Errorf("Waits = %+v, %v, want it not muted", all, err)
	}
}
