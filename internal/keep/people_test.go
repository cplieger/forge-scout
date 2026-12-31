package keep_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

const (
	ann int64 = 501
	ben int64 = 502
	eve int64 = 503
)

// team is a site with an account of ann's, who names an owner, one of ben's, one that is
// everybody's, and one of a person who has gone. What each brings has a number of its
// own: 1 is of the named owner, and ben is asked about it too.
func team(t *testing.T) (s *keep.Store, site int64, of map[string]*keep.Connection) {
	t.Helper()
	s, of = open(t), map[string]*keep.Connection{}
	for i, c := range []*keep.Connection{{Key: "ann", Person: ann, Account: "ann-at-work"}, {Key: "ben", Person: ben, Account: "Ben"}, {Key: "all", Shared: true, Account: "robot"}, {Key: "gone", Account: "old"}} {
		c.Kind, c.Web, c.Name, c.Owners = "github", "https://github.com", c.Key, []string{"me"}
		if err := s.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		of[c.Key], site = c, c.Site
		own := full(i + 2)
		own.Lost, own.Item.RepoID, own.Item.RepoRef, own.Item.Repo, own.Item.Author, own.Item.Why = time.Time{}, int64(20+i), "o"+c.Key, c.Key+"/own", "her", forge.Why{Assigned: true}
		held := []forge.Held{own}
		if why, asked := map[string]forge.Why{"ann": {Owner: true}, "ben": {Review: true}}[c.Key]; asked {
			named := full(1)
			named.Lost, named.Item.Author, named.Item.Why = time.Time{}, "ben", why
			held = append(held, named)
		}
		if err := s.SaveItems(t.Context(), site, c.ID, held, nil); err != nil {
			t.Fatal(err)
		}
	}
	return s, site, of
}

// TestEachPersonSeesWhatIsTheirs reads every list as each of them, as somebody without
// an account there, and for all together.
func TestEachPersonSeesWhatIsTheirs(t *testing.T) {
	s, site, _ := team(t)
	for who, want := range map[int64]struct {
		items, acts, reads string
	}{
		ann:           {items: "1 2+ 4", acts: "ann ann all -", reads: "ann ann - all -"},
		ben:           {items: "1! 3+ 4", acts: "ben - all -", reads: "ben - ben all -"},
		eve:           {items: "1 4", acts: "all - all -", reads: "ann - - all -"},
		keep.Everyone: {items: "1! 2+ 3+ 4 5+", acts: "ann ann all gone", reads: "ann ann ben all gone"},
	} {
		pulls, err := s.OpenItems(t.Context(), who, forge.KindPullRequest)
		if err != nil {
			t.Fatal(err)
		}
		var items, reads []string
		for i := range pulls {
			p := &pulls[i]
			text := fmt.Sprint(p.Number)
			if p.Why.Review {
				text += "!"
			}
			it, alone, err := s.ItemAt(t.Context(), who, site, p.RepoRef, p.Kind, int64(p.Number))
			if err != nil || it.Title != p.Title {
				t.Errorf("ItemAt %d for %d = %+v, %v", p.Number, who, it, err)
			}
			if alone {
				text += "+"
			}
			items = append(items, text)
		}
		slices.Sort(items)
		for n, ref := range []string{"v1.a", "oann", "oben", "oall", "ogone"} {
			at := &forge.Address{Repo: ref, Kind: forge.KindPullRequest, Number: n + 1}
			c, err := s.Reader(t.Context(), who, site, 0, at)
			if errors.Is(err, keep.ErrNoActor) {
				c.Key, err = "-", nil
			}
			if _, _, unseen := s.ItemAt(t.Context(), who, site, ref, at.Kind, int64(at.Number)); err != nil || (unseen != nil) != (c.Key == "-") {
				t.Errorf("%s for %d: Reader = %q, %v, ItemAt = %v", ref, who, c.Key, err, unseen)
			}
			reads = append(reads, c.Key)
		}
		if got := strings.Join(items, " "); got != want.items {
			t.Errorf("%d sees %q, want %q", who, got, want.items)
		}
		if got := strings.Join(reads, " "); got != want.reads {
			t.Errorf("%d reads through %q, want %q", who, got, want.reads)
		}
	}
}

// TestNobodyActsAsSomebodyElse asks for the account that acts, on what everybody sees and
// on what each brings alone.
func TestNobodyActsAsSomebodyElse(t *testing.T) {
	s, site, of := team(t)
	named := &forge.Address{Repo: "v1.a", Kind: forge.KindPullRequest, Number: 1}
	acts := func(who int64, item *forge.Address) string {
		t.Helper()
		c, err := s.Actor(t.Context(), who, site, 11, item)
		switch {
		case errors.Is(err, keep.ErrNotTheirs):
			return "not theirs"
		case errors.Is(err, keep.ErrNoActor):
			return "nobody"
		case err != nil:
			t.Fatal(err)
		}
		return c.Key
	}
	repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", Push: forge.Yes}
	know := func(key string, push forge.Known) {
		t.Helper()
		repo.Push = push
		if err := s.SaveRepositories(t.Context(), site, of[key].ID, "me", at(1), []forge.Repo{repo}); err != nil {
			t.Fatal(err)
		}
	}
	know("ann", forge.Yes)
	for _, item := range []*forge.Address{named, nil} {
		if got := []string{acts(ann, item), acts(ben, item), acts(eve, item)}; !slices.Equal(got, []string{"ann", "ben", "all"}) {
			t.Errorf("on %v act %q, want each with their own, and eve with everybody's", item, got)
		}
	}
	for key, item := range map[string]*forge.Address{"ann": {Repo: "oann", Number: 2}, "ben": {Repo: "oben", Number: 3}} {
		item.Kind = forge.KindPullRequest
		if got := acts(eve, item); got != "nobody" {
			t.Errorf("eve acts on what only %s sees with %q", key, got)
		}
	}
	know("ben", forge.No)
	know("all", forge.Yes)
	if got := acts(ben, named); got != "all" {
		t.Errorf("ben, who may not push there, acts with %q, want everybody's account", got)
	}
	know("ben", forge.Yes)
	if got := acts(ben, named); got != "ben" {
		t.Errorf("ben, who may push there, acts with %q, want his own account", got)
	}
	if _, err := s.RemoveConnection(t.Context(), "all", of["all"].Binding); err != nil {
		t.Fatal(err)
	}
	if got := []string{acts(ben, named), acts(eve, named), acts(eve, nil)}; !slices.Equal(got, []string{"ben", "not theirs", "not theirs"}) {
		t.Errorf("without an account for everybody act %q", got)
	}
	by, err := s.Seer(t.Context(), of["ben"], 11, &forge.Address{Repo: "oann", Kind: forge.KindPullRequest, Number: 2})
	if err != nil || by.Key != "ann" {
		t.Errorf("what ben changed and only ann's account has seen is read by %q, %v", by.Key, err)
	}
	if by, err = s.Seer(t.Context(), of["ben"], 11, named); err != nil || by.Key != "ben" {
		t.Errorf("what ben changed and sees is read by %q, %v", by.Key, err)
	}
}

// TestWhatWaitsForOneIsTheirs has a reason for each of two people and one for all: each
// has their own and mutes it for themselves, and what somebody opened is not from
// somebody else for them.
func TestWhatWaitsForOneIsTheirs(t *testing.T) {
	s, site, of := team(t)
	on := forge.Address{Repo: "v1.a", Kind: forge.KindPullRequest, Number: 1}
	judge := func(all ...needs.Waiting) {
		t.Helper()
		for i := range all {
			all[i].Item, all[i].RepoID, all[i].Mark = on, 11, "m"
		}
		if _, _, err := s.Judge(t.Context(), site, at(5), func(*keep.Stand) []needs.Waiting { return all }); err != nil {
			t.Fatal(err)
		}
	}
	waits := func(who int64) (text string, ids map[string]int64) {
		t.Helper()
		all, err := s.Needs(t.Context(), who)
		if err != nil {
			t.Fatal(err)
		}
		ids = map[string]int64{}
		for i := range all {
			n := string(all[i].Reason)
			if all[i].Person != 0 {
				n += "+"
			}
			ids[n] = all[i].ID
			if !all[i].MutedAt.IsZero() {
				n += " muted"
			}
			text += n + "; "
		}
		return text, ids
	}
	judge(needs.Waiting{Reason: needs.ReviewRequested, Person: ann}, needs.Waiting{Reason: needs.ReviewRequested, Person: ben}, needs.Waiting{Reason: needs.FromSomeoneElse})
	for who, want := range map[int64]string{ann: "review_requested+; from_someone_else; ", ben: "review_requested+; ", eve: "from_someone_else; ", keep.Everyone: "review_requested+; review_requested+; "} {
		if got, _ := waits(who); got != want {
			t.Errorf("for %d waits %q, want %q", who, got, want)
		}
	}
	items, err := s.OpenItems(t.Context(), ben, forge.KindPullRequest)
	if i := slices.IndexFunc(items, func(i keep.ListedItem) bool { return i.Number == 1 }); err != nil || i < 0 || !slices.Equal(items[i].Reasons, []string{"review_requested"}) {
		t.Errorf("the pull request of ben for him = %+v, %v", items, err)
	}

	_, hers := waits(ann)
	for _, id := range []int64{hers["review_requested+"], 0} {
		if did, err := s.Mute(t.Context(), ben, id, "m", "ben", at(6)); did || err != nil {
			t.Errorf("ben mutes what waits for ann = %v, %v", did, err)
		}
	}
	if did, err := s.Mute(t.Context(), ann, hers["review_requested+"], "m", "ann", at(6)); !did || err != nil {
		t.Fatalf("Mute = %v, %v", did, err)
	}
	judge(needs.Waiting{Reason: needs.ReviewRequested, Person: ann}, needs.Waiting{Reason: needs.ReviewRequested, Person: ben})
	if a, _ := waits(ann); a != "review_requested+ muted; " {
		t.Errorf("for ann waits %q, want it muted", a)
	}
	if b, _ := waits(ben); b != "review_requested+; " {
		t.Errorf("for ben waits %q, want nothing muted", b)
	}
	if did, err := s.Unmute(t.Context(), ben, hers["review_requested+"]); did || err != nil {
		t.Errorf("ben ends ann's mute = %v, %v", did, err)
	}

	// Ann goes: what was hers goes with her, and her account belongs to nobody.
	var told []string
	stop := s.DB().OnSaved(func(all []sqlitestore.Change) {
		for _, c := range all {
			told = append(told, c.Kind)
		}
	})
	if all, err := s.People(t.Context()); err != nil || !slices.Equal(all, []int64{ann, ben}) {
		t.Errorf("People = %v, %v, want those who have something here", all, err)
	}
	if err := s.Settle(t.Context(), []int64{ann}); err != nil {
		t.Fatal(err)
	}
	stop()
	if want := []string{keep.ChangedConnections, keep.ChangedWaiting, keep.ChangedMutes}; !slices.Equal(told, want) {
		t.Errorf("an open page hears of %q, want %q", told, want)
	}
	if all, err := s.People(t.Context()); err != nil || !slices.Equal(all, []int64{ben}) {
		t.Errorf("after ann is gone People = %v, %v", all, err)
	}
	if all, _ := waits(keep.Everyone); all != "review_requested+; " {
		t.Errorf("after ann is gone waits %q", all)
	}
	if c, err := s.ConnectionAt(t.Context(), "ann"); err != nil || c.Person != 0 || c.Shared || c.Revision == of["ann"].Revision {
		t.Errorf("ann's account = %+v, %v, want it nobody's", c, err)
	}
}

// TestMyOwnWordIsNoAnswer has everybody's account asked something, and ann answer from her
// own: for the others somebody has answered.
func TestMyOwnWordIsNoAnswer(t *testing.T) {
	s, site, of := team(t)
	it := full(4)
	it.Asked, it.Lost, it.Item.RepoID, it.Item.RepoRef, it.Item.Repo, it.Item.Why = at(2), time.Time{}, 22, "oall", "all/own", forge.Why{Assigned: true}
	it.Item.Author, it.Item.LastWord = "her", &forge.Word{By: "ANN-at-work", At: at(2)}
	if err := s.SaveItems(t.Context(), site, of["all"].ID, []forge.Held{it}, nil); err != nil {
		t.Fatal(err)
	}
	answered := needs.Waiting{Reason: needs.Answered, Item: it.Item.Address(), RepoID: 22}
	if _, _, err := s.Judge(t.Context(), site, at(3), func(*keep.Stand) []needs.Waiting { return []needs.Waiting{answered} }); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[int64]int{ann: 0, ben: 1, eve: 1} {
		if all, err := s.Needs(t.Context(), who); err != nil || len(all) != want {
			t.Errorf("for %d waits %+v, %v, want %d", who, all, err, want)
		}
	}
}

// TestWhoseAConnectionStays saves connections again and gives them to others.
func TestWhoseAConnectionStays(t *testing.T) {
	s, _, of := team(t)
	for key, want := range map[string]keep.Connection{"ann": {Person: ann}, "all": {Shared: true}, "gone": {Person: ben}} {
		c := *of[key]
		was := c.Binding
		c.Person, c.Shared, c.Binding, c.Token = ben, false, 9, "sealed"
		if err := s.SaveConnection(t.Context(), &c, was); err != nil {
			t.Fatal(err)
		}
		if got, err := s.ConnectionAt(t.Context(), key); err != nil || got.Person != want.Person || got.Shared != want.Shared {
			t.Errorf("%s, connected again by ben, is of %d, everybody's %v, %v, want %+v", key, got.Person, got.Shared, err, want)
		}
	}
	c, err := s.ConnectionAt(t.Context(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	c.Person, c.Shared = 0, true
	if c, err = s.ChangeConnection(t.Context(), &c); err != nil || c.Person != 0 || !c.Shared {
		t.Fatalf("ann's account for everybody = %+v, %v", c, err)
	}
	// What waits for everybody by that is no news.
	news := needs.Waiting{Reason: needs.Assigned, Item: forge.Address{Repo: "oann", Kind: forge.KindPullRequest, Number: 2}, RepoID: 20}
	if _, _, err := s.Judge(t.Context(), c.Site, at(9), func(*keep.Stand) []needs.Waiting { return []needs.Waiting{news} }); err != nil {
		t.Fatal(err)
	}
	if all, err := s.Needs(t.Context(), eve); err != nil || len(all) != 1 || !all[0].Up.IsZero() {
		t.Errorf("what waits for eve = %+v, %v, want one that is not new", all, err)
	}
}

// TestWhatAnnDidAloneStaysHers has ann act, one of several steps, on what only her account
// sees, and once on what all see.
func TestWhatAnnDidAloneStaysHers(t *testing.T) {
	s, site, _ := team(t)
	b := &keep.Batch{Kind: "act", Verb: "close", Who: "ann", Owner: "session:1", Began: at(1), Steps: []keep.Step{{Kind: "issues", Target: "1.20.2"}, {Kind: "issues", Target: "1.11.1"}}}
	if err := s.BeginBatch(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	for i, a := range []*keep.Action{{Person: ann, Repo: forge.Repo{ForgeID: 20, Ref: "oann", Path: "ann/own"}, ID: 2, Title: "hers", URL: "https://github.com/ann/own/2"}, {Repo: forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app"}, ID: 1, Title: "ours"}} {
		a.Site, a.What, a.Kind, a.Connection, a.Web, a.Who, a.Began, a.Step = site, "issues.close", "issue", "ann", "https://github.com", "ann", at(1), &keep.StepAt{Batch: b.Number, Place: i}
		if err := s.Begin(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		a.Result, a.Ended = keep.Done, at(2)
		if err := s.End(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	for who, want := range map[int64]string{ann: "ours hers | hers ann/own https://github.com/ann/own/2 ours", ben: "ours |    ours"} {
		log, err := s.Actions(t.Context(), who)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for i := range log {
			got = append(got, log[i].Title)
		}
		done, err := s.BatchAt(t.Context(), who, b.Number)
		if err != nil || len(done.Steps) != 2 {
			t.Fatalf("BatchAt = %+v, %v", done, err)
		}
		if all, failed := s.Batches(t.Context(), who); failed != nil || len(all) != 1 || all[0].Steps[0] != done.Steps[0] {
			t.Errorf("Batches = %+v, %v, want what BatchAt has", all, failed)
		}
		first := done.Steps[0]
		if text := fmt.Sprintf("%s | %s %s %s %s", strings.Join(got, " "), first.Title, first.Repository, first.URL, done.Steps[1].Title); text != want {
			t.Errorf("%d reads %q, want %q", who, text, want)
		}
		if _, err := s.ClosedAt(t.Context(), who, site, "20", forge.KindIssue, 2); (err == nil) != (who == ann) {
			t.Errorf("what ann closed for %d: %v", who, err)
		}
	}
}

// TestAQueueOfHersAlone has a pull request in the queue of a repository that nobody
// named, which only ann's account sees, and one in ours.
func TestAQueueOfHersAlone(t *testing.T) {
	s, site, of := team(t)
	repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", Push: forge.Yes}
	if err := s.SaveRepositories(t.Context(), site, of["ann"].ID, "me", at(1), []forge.Repo{repo}); err != nil {
		t.Fatal(err)
	}
	queues := func(who int64) string {
		t.Helper()
		in, left, err := s.Queues(t.Context(), who, at(-60))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for i := range in {
			got = append(got, "in "+in[i].Repo)
		}
		for i := range left {
			got = append(got, "left "+left[i].Repo)
		}
		slices.Sort(got)
		return strings.Join(got, ", ")
	}
	look := func(minute int, state forge.PlaceState) {
		t.Helper()
		for _, ask := range []forge.InQueue{{Repo: forge.Repo{ForgeID: 20, Ref: "oann", Path: "ann/own"}, Numbers: []int{2}}, {Repo: repo, Numbers: []int{1}}} {
			if err := s.SavePlaces(t.Context(), site, of["ann"].ID, at(minute), &ask, []forge.Place{{Number: ask.Numbers[0], State: state, Entered: at(1), Branch: "main", Merged: state == ""}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	look(2, forge.PlaceWaiting)
	for who, want := range map[int64]string{ann: "in ann/own, in me/app", ben: "in me/app", eve: "in me/app", keep.Everyone: "in ann/own, in me/app"} {
		if got := queues(who); got != want {
			t.Errorf("%d sees %q, want %q", who, got, want)
		}
	}
	look(3, "")
	for who, want := range map[int64]string{ann: "left ann/own, left me/app", ben: "left me/app", keep.Everyone: "left ann/own, left me/app"} {
		if got := queues(who); got != want {
			t.Errorf("afterwards %d sees %q, want %q", who, got, want)
		}
	}
}

// TestAReasonThatMovesIsNoNews has a reason of ann alone become everybody's, as when she
// names the owner, and one of everybody's hers: the first is as old as it was, and her mute
// holds for her alone.
func TestAReasonThatMovesIsNoNews(t *testing.T) {
	s, site, _ := team(t)
	idle := needs.Waiting{Reason: needs.Idle, Mark: "m", RepoID: 11, Item: forge.Address{Repo: "v1.a", Kind: forge.KindPullRequest, Number: 1}}
	judge := func(minute int, persons ...int64) {
		t.Helper()
		now := make([]needs.Waiting, len(persons))
		for i, person := range persons {
			now[i] = idle
			now[i].Person = person
		}
		if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
			t.Fatal(err)
		}
	}
	only := func(who int64) keep.Need {
		t.Helper()
		all, err := s.Needs(t.Context(), who)
		if err != nil || len(all) != 1 {
			t.Fatalf("for %d waits %+v, %v, want one", who, all, err)
		}
		return all[0]
	}
	judge(1, ann)
	first := only(ann)
	c, err := s.ConnectionAt(t.Context(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	c.Person, c.Shared = 0, true // which makes no reason of hers new, and none old
	if _, err := s.ChangeConnection(t.Context(), &c); err != nil {
		t.Fatal(err)
	}
	if did, err := s.Mute(t.Context(), ann, first.ID, "m", "ann", at(2)); !did || err != nil {
		t.Fatal(did, err)
	}
	judge(7, 0)
	if hers := only(ann); !hers.Up.Equal(first.Up) || hers.MutedAt.IsZero() {
		t.Errorf("what is everybody's by now = %+v for ann, want it as old as it was, and muted", hers)
	}
	if his := only(ben); !his.MutedAt.IsZero() {
		t.Errorf("ann's mute holds for ben: %+v", his)
	}
	if did, err := s.Mute(t.Context(), ben, only(ben).ID, "m", "ben", at(8)); !did || err != nil {
		t.Fatal(did, err)
	}
	if hers, all := only(ann), only(eve); hers.MutedAt.IsZero() || all.MutedAt.IsZero() {
		t.Errorf("everybody's mute = %+v for ann and %+v for eve", hers, all)
	}
	if did, err := s.Unmute(t.Context(), ann, only(ann).ID); !did || err != nil || !only(ann).MutedAt.IsZero() {
		t.Errorf("after the end of the mutes ann has %+v, %v, %v", only(ann), did, err)
	}
	judge(9, ann, ben)
	if hers, his := only(ann), only(ben); !hers.Up.Equal(first.Up) || !his.Up.Equal(first.Up) {
		t.Errorf("what is each one's again came up at %v and %v, want %v", hers.Up, his.Up, first.Up)
	}
	judge(10)
	judge(11, ann)
	judge(12, ann, ben)
	if hers, his := only(ann), only(ben); !hers.Up.Equal(at(11)) || !his.Up.Equal(at(12)) {
		t.Errorf("what ben is asked later came up at %v, and ann's at %v", his.Up, hers.Up)
	}
}

// TestAnOwnerNobodyNamesIsNotEverybodys takes the owner off ann's account, whose site may
// not answer any more.
func TestAnOwnerNobodyNamesIsNotEverybodys(t *testing.T) {
	s, site, _ := team(t)
	c, err := s.ConnectionAt(t.Context(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	c.Owners = []string{"Me"}
	if c, err = s.ChangeConnection(t.Context(), &c); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRepositories(t.Context(), site, c.ID, "me", at(1), []forge.Repo{{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", Push: forge.Yes}}); err != nil {
		t.Fatal(err)
	}
	sees := func(who int64) (numbers []int) {
		t.Helper()
		all, err := s.OpenItems(t.Context(), who, forge.KindPullRequest)
		if err != nil {
			t.Fatal(err)
		}
		for i := range all {
			numbers = append(numbers, all[i].Number)
		}
		slices.Sort(numbers)
		return numbers
	}
	if got := sees(eve); !slices.Equal(got, []int{1, 4}) {
		t.Fatalf("eve sees %v", got)
	}
	c.Owners = nil
	if _, err := s.ChangeConnection(t.Context(), &c); err != nil {
		t.Fatal(err)
	}
	if got := [][]int{sees(eve), sees(ann), sees(ben)}; !slices.EqualFunc(got, [][]int{{4}, {2, 4}, {1, 3, 4}}, slices.Equal) {
		t.Errorf("eve, ann and ben see %v, want nothing of the owner but what ben is asked about", got)
	}
	if all, err := s.AllRepositories(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("the repositories = %+v, %v", all, err)
	}
}

// TestAnAuthorClosesTheirOwn has nobody stand in for who opened it, may they push or not.
func TestAnAuthorClosesTheirOwn(t *testing.T) {
	s, site, of := team(t)
	if err := s.SaveRepositories(t.Context(), site, of["all"].ID, "me", at(1), []forge.Repo{{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", Push: forge.Yes}}); err != nil {
		t.Fatal(err)
	}
	it := full(1)
	it.Asked, it.Lost, it.Item.Why = at(2), time.Time{}, forge.Why{Opened: true}
	if err := s.SaveItems(t.Context(), site, of["ben"].ID, []forge.Held{it}, nil); err != nil {
		t.Fatal(err)
	}
	if c, err := s.StandIn(t.Context(), of["ben"], 11, new(it.Item.Address()), true); !errors.Is(err, keep.ErrNoActor) {
		t.Errorf("for the author stands in %q, %v", c.Key, err)
	}
	if c, err := s.StandIn(t.Context(), of["ben"], 11, new(it.Item.Address()), false); err != nil || c.Key != "all" {
		t.Errorf("for what an author may not do stands in %q, %v, want everybody's account", c.Key, err)
	}
}

// TestWhatIOpenedUnderAnotherName is not from somebody else.
func TestWhatIOpenedUnderAnotherName(t *testing.T) {
	s, site, of := team(t)
	it := full(2)
	it.Asked, it.Lost, it.Item.RepoID, it.Item.RepoRef, it.Item.Repo, it.Item.Author, it.Item.Why = at(2), time.Time{}, 20, "oann", "ann/own", "ann-before", forge.Why{Opened: true}
	if err := s.SaveItems(t.Context(), site, of["ann"].ID, []forge.Held{it}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Judge(t.Context(), site, at(3), func(*keep.Stand) []needs.Waiting {
		return []needs.Waiting{{Reason: needs.FromSomeoneElse, Item: it.Item.Address(), RepoID: 20}}
	}); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[int64]int{ann: 0, eve: 1} {
		if all, err := s.Needs(t.Context(), who); err != nil || len(all) != want {
			t.Errorf("for %d waits %+v, %v, want %d", who, all, err, want)
		}
	}
}

// TestNobodysAccountIsNoNewsForWhoTakesIt connects it again.
func TestNobodysAccountIsNoNewsForWhoTakesIt(t *testing.T) {
	s, site, of := team(t)
	judge := func(minute int, all ...needs.Waiting) {
		t.Helper()
		if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return all }); err != nil {
			t.Fatal(err)
		}
	}
	judge(1)
	c := *of["gone"]
	was := c.Binding
	c.Person, c.Binding = eve, 9
	if err := s.SaveConnection(t.Context(), &c, was); err != nil {
		t.Fatal(err)
	}
	judge(5, needs.Waiting{Reason: needs.Assigned, Person: eve, RepoID: 23, Item: forge.Address{Repo: "ogone", Kind: forge.KindPullRequest, Number: 5}})
	if all, err := s.Needs(t.Context(), eve); err != nil || len(all) != 1 || !all[0].Up.IsZero() {
		t.Errorf("for eve waits %+v, %v, want one that is not new", all, err)
	}
}

// TestWhoStandsInForMe asks for everybody's account where mine has never seen the
// repository.
func TestWhoStandsInForMe(t *testing.T) {
	s, site, of := team(t)
	repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", Push: forge.Yes}
	review := &forge.Address{Repo: "v1.a", Kind: forge.KindPullRequest, Number: 1} // ben is asked for it
	for step, want := range []string{"", "all", "", "", "all"} {
		switch step {
		case 1:
			if err := s.SaveRepositories(t.Context(), site, of["all"].ID, "me", at(1), []forge.Repo{repo}); err != nil {
				t.Fatal(err)
			}
		case 2:
			repo.Push = forge.No
			if err := s.SaveRepositories(t.Context(), site, of["all"].ID, "me", at(2), []forge.Repo{repo}); err != nil {
				t.Fatal(err)
			}
		case 3:
			repo.Push = forge.Yes
			for _, key := range []string{"all", "ben"} {
				if err := s.SaveRepositories(t.Context(), site, of[key].ID, "me", at(3), []forge.Repo{repo}); err != nil {
					t.Fatal(err)
				}
			}
		case 4: // the site does not say what ben may
			repo.Push = forge.NotKnown
			if err := s.SaveRepositories(t.Context(), site, of["ben"].ID, "me", at(4), []forge.Repo{repo}); err != nil {
				t.Fatal(err)
			}
		}
		c, err := s.StandIn(t.Context(), of["ben"], 11, nil, false)
		if c.Key != want || (want == "") != errors.Is(err, keep.ErrNoActor) {
			t.Errorf("step %d: for ben stands in %q, %v, want %q", step, c.Key, err, want)
		}
		if c, err = s.StandIn(t.Context(), of["ben"], 11, review, true); c.Key != want || (want == "") != errors.Is(err, keep.ErrNoActor) {
			t.Errorf("step %d: for ben, who is asked, stands in %q, %v, want %q", step, c.Key, err, want)
		}
	}
}

// TestAnAnswerAfterAnOwnerWasTakenOff comes when nobody names the owner any more.
func TestAnAnswerAfterAnOwnerWasTakenOff(t *testing.T) {
	s, site, _ := team(t)
	c, err := s.ConnectionAt(t.Context(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	c.Owners = nil
	if c, err = s.ChangeConnection(t.Context(), &c); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRepositories(t.Context(), site, c.ID, "me", at(1), []forge.Repo{{ForgeID: 31, Ref: "v1.z", Path: "me/hidden", Owner: "me", DefaultBranch: "main"}}); err != nil {
		t.Fatal(err)
	}
	late, mine := full(7), full(8)
	late.Asked, late.Lost, late.Item.RepoID, late.Item.RepoRef, late.Item.Why = at(2), time.Time{}, 31, "v1.z", forge.Why{Owner: true}
	mine.Asked, mine.Lost, mine.Item.RepoID, mine.Item.RepoRef, mine.Item.Why = at(2), time.Time{}, 31, "v1.z", forge.Why{Owner: true, Assigned: true}
	if err := s.SaveItems(t.Context(), site, c.ID, []forge.Held{late, mine}, nil); err != nil {
		t.Fatal(err)
	}
	if all, err := s.AllRepositories(t.Context()); err != nil || slices.ContainsFunc(all, func(r keep.ListedRepository) bool { return r.Path == "me/hidden" }) {
		t.Errorf("the repositories = %+v, %v, want none of that owner", all, err)
	}
	for who, want := range map[int64]bool{ann: true, eve: false} {
		all, err := s.OpenItems(t.Context(), who, forge.KindPullRequest)
		if err != nil {
			t.Fatal(err)
		}
		has := func(n int) bool {
			return slices.ContainsFunc(all, func(i keep.ListedItem) bool { return i.Number == n })
		}
		if has(7) || has(8) != want {
			t.Errorf("%d sees the owner's %v and what is theirs %v, want false and %v", who, has(7), has(8), want)
		}
	}
}

// TestAMuteOutlivesARuleOnFindings mutes a finding that nobody wants to know of for longer
// than a mute whose reason is gone lasts.
func TestAMuteOutlivesARuleOnFindings(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	r := forge.Repo{ForgeID: 11, Ref: "v1.a"}
	leak := forge.Finding{RepoID: 11, Kind: forge.FindingSecret, ID: "1", Rule: "a key", Severity: forge.SeverityHigh}
	look := func(day int, there bool) []keep.Need {
		t.Helper()
		var waits []needs.Waiting
		if there {
			if _, _, err := s.SaveFindings(t.Context(), site, 11, forge.FindingSecret, []forge.Finding{leak}, func(*forge.Finding) bool { return true }); err != nil {
				t.Fatal(err)
			}
			waits = []needs.Waiting{{Reason: needs.FindingSevere, RepoID: 11, Finding: "secret 1", Mark: "1"}}
		} else if err := s.ForgetFindings(t.Context(), site, &r, forge.FindingSecret); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Judge(t.Context(), site, at(day*24*60), func(*keep.Stand) []needs.Waiting { return waits }); err != nil {
			t.Fatal(err)
		}
		all, err := s.Needs(t.Context(), keep.Everyone)
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	if err := s.SaveRead(t.Context(), first, keep.FindingsOf(forge.FindingSecret, "v1.a"), at(0), true, ""); err != nil {
		t.Fatal(err)
	}
	all := look(0, true)
	if len(all) != 1 {
		t.Fatalf("Setup: %+v waits", all)
	}
	if muted, err := s.Mute(t.Context(), eve, all[0].ID, all[0].Mark, "eve", at(1)); err != nil || !muted {
		t.Fatalf("Setup: muted %v, %v", muted, err)
	}
	for _, day := range []int{1, 40, 80} {
		if all = look(day, false); len(all) != 0 {
			t.Fatalf("on day %d %+v waits", day, all)
		}
	}
	if err := s.WantFindings(t.Context(), site, &r, forge.FindingSecret, at(81*24*60)); err != nil {
		t.Fatal(err)
	}
	if all = look(81, true); len(all) != 1 || all[0].MutedAt.IsZero() {
		t.Errorf("without the rule %+v waits, want it muted as before", all)
	}
	// It ends at its site, and comes up again after more than a month.
	for _, day := range []int{82, 83, 120} {
		if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.ExecContext(ctx, `delete from findings`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Judge(t.Context(), site, at(day*24*60), func(*keep.Stand) []needs.Waiting { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if all = look(121, true); len(all) != 1 || !all[0].MutedAt.IsZero() {
		t.Errorf("a month after it had gone %+v waits, want no mute any more", all)
	}
}

// TestWhatWaitedForAllEndsWithTheOwner has an issue that is Ann's own too wait for
// everybody, until nobody names its owner any more.
func TestWhatWaitedForAllEndsWithTheOwner(t *testing.T) {
	s, site, _ := team(t)
	c, err := s.ConnectionAt(t.Context(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	it := full(9)
	it.Asked, it.Lost, it.Item.Why = at(2), time.Time{}, forge.Why{Owner: true, Assigned: true}
	if err := s.SaveItems(t.Context(), site, c.ID, []forge.Held{it}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Judge(t.Context(), site, at(3), func(*keep.Stand) []needs.Waiting {
		return []needs.Waiting{{Reason: needs.Idle, Item: it.Item.Address(), RepoID: it.Item.RepoID}, {Reason: needs.Assigned, Item: it.Item.Address(), RepoID: it.Item.RepoID, Person: ann}}
	}); err != nil {
		t.Fatal(err)
	}
	sees := func(when string, want map[int64]int) {
		t.Helper()
		for who, n := range want {
			if all, err := s.Needs(t.Context(), who); err != nil || len(all) != n {
				t.Errorf("%s %d has %+v wait, %v, want %d", when, who, all, err, n)
			}
		}
	}
	sees("while the owner is named", map[int64]int{ann: 2, eve: 1})
	c.Owners = nil
	if _, err := s.ChangeConnection(t.Context(), &c); err != nil {
		t.Fatal(err)
	}
	sees("without the owner", map[int64]int{ann: 1, eve: 0})
}
