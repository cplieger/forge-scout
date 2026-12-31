package keep_test

import (
	"context"
	"strings"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/keep/keeptest"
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
		"away for a while":    {mute: item(needs.Ready, "a1"), then: []step{{minute: 1}, {minute: 29 * day, now: []needs.Waiting{item(needs.Ready, "a1")}, muted: true}}},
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
			keeptest.Mute(t, s, &judge(0, []needs.Waiting{tc.mute})[0])
			for _, st := range tc.then {
				all := judge(st.minute, st.now)
				if len(all) != len(st.now) {
					t.Fatalf("minute %d: %+v", st.minute, all)
				}
				if len(all) == 1 && keeptest.Muted(t, s, &all[0]) != st.muted {
					t.Errorf("minute %d: muted %v, want %v", st.minute, !st.muted, st.muted)
				}
			}
		})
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
			keeptest.Mute(t, s, &judge(0, waits)[0])
			if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from items`)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			judge(1)
			save(t, s, site, first, []forge.Held{h})
			if all := judge(2, waits); len(all) != 1 || !keeptest.Muted(t, s, &all[0]) {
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
	keeptest.Mute(t, s, &judge(0, waits)[0])
	leave(first, 1)
	if all := judge(1, waits); !keeptest.Muted(t, s, &all[0]) {
		t.Errorf("while another account keeps it: %+v, want it muted still", all)
	}
	leave(second, 2)
	judge(2)
	h.Asked = at(3)
	save(t, s, site, first, []forge.Held{h})
	if all := judge(3, waits); len(all) != 1 || keeptest.Muted(t, s, &all[0]) {
		t.Errorf("asked for again: %+v, want it not muted", all)
	}
}

// TestAMuteEndsWithAClosedItem closes a pull request that is ready, or has nothing keep it
// any more, and has it there again with the same commit.
func TestAMuteEndsWithAClosedItem(t *testing.T) {
	for _, closed := range []bool{true, false} {
		s, site, first, _ := store(t)
		h := full(1)
		judge := func(minute int) *keep.Waits {
			t.Helper()
			h.Asked = at(minute)
			save(t, s, site, first, []forge.Held{h})
			if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting {
				return []needs.Waiting{{Reason: needs.Ready, Item: h.Item.Address(), RepoID: 11, Mark: "a1"}}
			}); err != nil {
				t.Fatal(err)
			}
			return &waiting(t, s)[0]
		}
		keeptest.Mute(t, s, judge(1))
		if err := s.SaveItems(t.Context(), site, first, nil, []keep.Ended{{Address: h.Item.Address(), Asked: at(2), Closed: closed}}); err != nil {
			t.Fatal(err)
		}
		if muted := keeptest.Muted(t, s, judge(3)); muted == closed {
			t.Errorf("closed %v: muted %v when it is there again, want %v", closed, muted, !closed)
		}
	}
}

// TestAMuteOfWhatIsLeftOutGoesOn leaves a repository out, and one kind of its findings, or has
// the reasons gone alone: a mute ends some time where nothing is said of it any more.
func TestAMuteOfWhatIsLeftOutGoesOn(t *testing.T) {
	for name, tc := range map[string]struct{ repository, secrets, item, code, secret bool }{
		"the repository": {repository: true, item: true, code: true, secret: true},
		"its secrets":    {secrets: true, secret: true},
		"nothing":        {},
	} {
		t.Run(name, func(t *testing.T) {
			s, site, first, _ := store(t)
			app(t, s, site, first)
			h := full(1)
			save(t, s, site, first, []forge.Held{h})
			judge := func(now ...needs.Waiting) {
				t.Helper()
				if _, _, err := s.Judge(t.Context(), site, at(1), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
					t.Fatal(err)
				}
			}
			judge(needs.Waiting{Reason: needs.Ready, Item: h.Item.Address(), RepoID: 11, Mark: "a1"},
				needs.Waiting{Reason: needs.FindingSevere, RepoID: 11, Finding: "code 1", Mark: "1"}, needs.Waiting{Reason: needs.SecretLeaked, RepoID: 11, Finding: "secret 1", Mark: "1"})
			all := waiting(t, s)
			for i := range all {
				keeptest.Mute(t, s, &all[i])
			}
			repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", LeftOut: tc.repository}
			if err := s.SaveRepositories(t.Context(), site, first, "me", at(2), []forge.Repo{repo}); err != nil {
				t.Fatal(err)
			}
			if tc.secrets {
				if err := s.ForgetFindings(t.Context(), site, first, &repo, forge.FindingSecret); err != nil { // which nobody has read since a restore
					t.Fatal(err)
				}
			}
			judge()
			goes := map[string]bool{}
			for _, e := range keeptest.Entries(t, s) {
				goes[e.Code] = true
			}
			if goes["pr_ready"] != tc.item || goes["finding_severe"] != tc.code || goes["secret_leaked"] != tc.secret {
				t.Errorf("%v go on, want %+v", goes, tc)
			}
		})
	}
}

// TestTheNameOfAThing holds that no two things have one name, and that none is longer than
// the mutes take.
func TestTheNameOfAThing(t *testing.T) {
	long := strings.Repeat("b", 2000)
	item := forge.Address{Repo: "v1.a", Kind: forge.KindIssue, Number: 7}
	pull := item
	pull.Kind = forge.KindPullRequest
	names := map[string]string{}
	for want, w := range map[string]*keep.Waits{
		"issue/1.11.7":                     {Site: 1, Waiting: needs.Waiting{RepoID: 11, Item: item}},
		"issue/1.v1.a.7":                   {Site: 1, Waiting: needs.Waiting{Item: item}},
		"issue/2.11.7@3":                   {Site: 2, Waiting: needs.Waiting{RepoID: 11, Item: item, Person: 3}},
		"pull_request/1.11.7":              {Site: 1, Waiting: needs.Waiting{RepoID: 11, Item: pull}},
		"finding/1.11.code.7":              {Site: 1, Waiting: needs.Waiting{RepoID: 11, Finding: "code 7"}},
		"workflow/1.11.ci.yaml:main":       {Site: 1, Waiting: needs.Waiting{RepoID: 11, Workflow: "ci.yaml", Branch: "main"}},
		"workflow/1.11.ci.yaml:main:a1":    {Site: 1, Waiting: needs.Waiting{RepoID: 11, Workflow: "ci.yaml", Branch: "main", Commit: "a1"}},
		"workflow/1.11.ci.yaml:release@20": {Site: 1, Waiting: needs.Waiting{RepoID: 11, Workflow: "ci.yaml", Branch: "release@20"}},
		"a long branch":                    {Site: 1, Waiting: needs.Waiting{RepoID: 11, Workflow: "ci.yaml", Branch: long}},
		"another":                          {Site: 1, Waiting: needs.Waiting{RepoID: 11, Workflow: "ci.yaml", Branch: long + "b", Mark: long}},
	} {
		e := w.Entry()
		if strings.Contains(want, "/") && e.ID != want {
			t.Errorf("the name = %s, want %s", e.ID, want)
		}
		if other, taken := names[e.ID]; taken || len(e.ID) > 1024 || len(e.Mark) > 255 {
			t.Errorf("%s has the name %s, %d bytes, with a mark of %d, as %q", want, e.ID, len(e.ID), len(e.Mark), other)
		}
		names[e.ID] = want
	}
}
