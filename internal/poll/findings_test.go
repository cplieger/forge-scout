package poll_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/keep/keeptest"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/needsapi"
)

func TestFindingsOverSeveralRounds(t *testing.T) {
	c := &poll.Connection{}
	var f *githubtest.Fake
	site := func(first bool) {
		t.Helper()
		if first {
			f, c = home(t)
			c.Findings = findings.Source{}
		} else {
			f, c.Reader = gitHub(t, "app")
		}
		f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true, Admin: true})
	}
	alert := func(class githubtest.AlertClass, n int, level, state string, created time.Time) {
		f.Security.Add("me/app", class, map[string]any{
			"number": n, "state": state, "created_at": created.Format(time.RFC3339), "html_url": "https://github.com/me/app/security/4", "tool": map[string]any{"name": "CodeQL"},
			"rule": map[string]any{"id": "go/path", "severity": "error", "security_severity_level": level}, "secret_type": "a_token",
		})
	}
	read := func() (told poll.Told, all []keep.Waits) {
		t.Helper()
		if err := c.Repositories(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if err := c.ReadFindings(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		s := poll.Site{Store: c.Store, ID: c.Site}
		if _, _, err := s.Judge(t.Context(), at(0)); err != nil {
			t.Fatal(err)
		}
		all = waiting(t, c.Store)
		return told, all
	}
	old := began.Add(-90 * 24 * time.Hour)
	site(true)
	alert(githubtest.AlertCode, 1, "critical", "open", old)
	alert(githubtest.AlertCode, 2, "", "open", old) // a style rule's error
	alert(githubtest.AlertCode, 3, "medium", "open", old)
	alert(githubtest.AlertSecret, 1, "", "open", old)
	told, all := read()
	if told.Findings != 4 || len(all) != 2 || !all[0].Up.IsZero() || !all[1].Up.IsZero() {
		t.Fatalf("the first round: %+v and %+v, want four findings, two that wait, neither of them new", told, all)
	}
	for i := range all {
		if want := map[needs.Reason]string{needs.FindingSevere: "code 1", needs.SecretLeaked: "secret 1"}[all[i].Reason]; all[i].Finding != want || want == "" {
			t.Errorf("%s waits for %q, want %q", all[i].Reason, all[i].Finding, want)
		}
	}
	keeptest.Mute(t, c.Store, &all[0])
	if told, _ = read(); told.Findings != 0 || told.Resolved != 0 {
		t.Errorf("a round without news: %+v, want nothing", told)
	}

	// Code finding 1 was fixed, 5 was found just now, and the secret's list
	// fails.
	site(false)
	alert(githubtest.AlertCode, 1, "critical", "fixed", old)
	alert(githubtest.AlertCode, 2, "", "open", old)
	alert(githubtest.AlertCode, 3, "medium", "open", old)
	alert(githubtest.AlertCode, 5, "high", "open", time.Now().Add(time.Hour))
	f.Security.FailPage("me/app", githubtest.AlertSecret, 1, 502)
	told, all = read()
	if told.Findings != 1 || told.Resolved != 1 || len(told.Cut) != 1 || len(all) != 2 {
		t.Fatalf("the next round: %+v and %+v, want one new, one ended, one list cut and the secret still there", told, all)
	}
	for i := range all {
		if up := all[i].Finding == "code 5"; all[i].Up.IsZero() == up {
			t.Errorf("%s came up at %v, want only code 5 new", all[i].Finding, all[i].Up)
		}
	}
	if _, _, err := c.Store.Judge(t.Context(), c.Site, at(0), func(all *keep.Stand) []needs.Waiting {
		if len(all.Findings) != 4 {
			t.Errorf("%+v are kept, want three of code and the secret", all.Findings)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// What the repository's settings do not allow is asked for once an hour.
func TestARefusedListOfFindingsWaitsAnHour(t *testing.T) {
	f, c := home(t)
	c.Findings = findings.Source{}
	f.Security.FailPage("me/app", githubtest.AlertCode, 1, 404)
	cut := func() map[string]string {
		t.Helper()
		var told poll.Told
		if err := c.Repositories(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if err := c.ReadFindings(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		return told.Cut
	}
	if got := cut(); len(got) == 0 {
		t.Fatal("Setup: no list was refused")
	}
	if got := cut(); len(got) != 0 {
		t.Errorf("a minute later %v is asked for again", got)
	}
}

func TestAForksFindingsAreReadOnlyWhenAskedFor(t *testing.T) {
	f, c := home(t)
	c.Findings = findings.Source{}
	f.AddRepo(&githubtest.Repo{Name: "copy", ID: 15, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", Push: true, Admin: true, Fork: true})
	f.Security.Add("me/copy", githubtest.AlertSecret, map[string]any{"number": 1, "state": "open", "created_at": began.Format(time.RFC3339), "secret_type": "a_token"})
	var told poll.Told
	if err := c.Repositories(t.Context(), &told); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{0, 1} {
		c.NoFindings = func(r *forge.Repo, _ forge.FindingKind) bool { return r.Fork && want == 0 }
		told = poll.Told{}
		if err := c.ReadFindings(t.Context(), &told); err != nil || told.Findings != want {
			t.Errorf("%+v, %v, want %d findings", told, err, want)
		}
	}
}

// shelf is a source with one list, of code findings, for each repository.
type shelf struct {
	lists map[int64]sites.List[forge.Finding]
	ended map[string]error
	open  map[string]bool
	asked int
}

func (*shelf) Kinds(*forgeapi.Client) []forge.FindingKind {
	return []forge.FindingKind{forge.FindingCode}
}

func (s *shelf) List(_ context.Context, _ *sites.Reader, asks []sites.FindingsAsk) []sites.List[forge.Finding] {
	out := make([]sites.List[forge.Finding], len(asks))
	for i := range asks {
		out[i] = s.lists[asks[i].Repo.ForgeID]
		out[i].Of, out[i].Asked = asks[i].Repo.Ref, time.Now()
	}
	s.asked += len(asks)
	return out
}

func (s *shelf) Ended(_ context.Context, _ *sites.Reader, _ sites.FindingsAsk, id string) (bool, error) {
	return !s.open[id], s.ended[id]
}

func severe(repo int64, id string, created time.Time, edit ...func(*forge.Finding)) forge.Finding {
	f := forge.Finding{Kind: forge.FindingCode, ID: id, RepoID: repo, Created: created, Severity: forge.SeverityCritical, Rated: true}
	for _, e := range edit {
		e(&f)
	}
	return f
}

// ledger is a connection with a shelf of findings, and what waits after a round.
func ledger(t *testing.T) (*githubtest.Fake, *poll.Connection, *shelf, func() map[string]keep.Waits) {
	t.Helper()
	f, c := home(t)
	s := &shelf{lists: map[int64]sites.List[forge.Finding]{}, ended: map[string]error{}, open: map[string]bool{}}
	c.Findings = s
	return f, c, s, func() map[string]keep.Waits {
		t.Helper()
		var told poll.Told
		if err := c.Repositories(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if err := c.ReadFindings(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		site := poll.Site{Store: c.Store, ID: c.Site}
		if _, _, err := site.Judge(t.Context(), at(0)); err != nil {
			t.Fatal(err)
		}
		all := waiting(t, c.Store)
		out := map[string]keep.Waits{}
		for i := range all {
			out[all[i].Finding] = all[i]
		}
		return out
	}
}

func rows(all ...forge.Finding) sites.List[forge.Finding] {
	return sites.List[forge.Finding]{Rows: all}
}

func TestWhichFindingsAreNews(t *testing.T) {
	old, young := began.Add(-90*24*time.Hour), time.Now().Add(time.Hour)
	f, c, s, round := ledger(t)
	s.lists[11] = rows(severe(11, "1", old))
	// The findings are switched on later than the app was, in two repositories.
	f.AddRepo(&githubtest.Repo{Name: "second", ID: 17, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main"})
	c.Findings = nil
	round()
	c.Findings = s
	between := time.Now()
	s.lists[11] = rows(severe(11, "1", old), severe(11, "2", between))
	s.lists[17] = rows(severe(17, "11", old), severe(17, "12", between))
	for id, w := range round() {
		if !w.Up.IsZero() {
			t.Errorf("%s was there when the findings were read first, and is called new", id)
		}
	}
	// A repository made since brings its own at once.
	f.AddRepo(&githubtest.Repo{Name: "made", ID: 16, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main"})
	s.lists[16] = rows(severe(16, "7", young), severe(16, "8", old))
	all := round()
	if all["code 7"].Up.IsZero() || !all["code 8"].Up.IsZero() {
		t.Errorf("of a new repository %+v waits, want 7 new, and 8 not, which is older than the first look", all)
	}
	// Finding 1 is fixed, and opened again with its old date.
	s.lists[11] = rows(severe(11, "2", between))
	if _, ok := round()["code 1"]; ok {
		t.Fatal("a fixed finding still waits")
	}
	s.lists[11] = rows(severe(11, "1", old), severe(11, "2", between))
	if w, ok := round()["code 1"]; !ok || w.Up.IsZero() {
		t.Errorf("opened again: %+v, want it new", w)
	}
}

func TestAMuteIsOfOneFindingAndItsOpening(t *testing.T) {
	_, c, s, round := ledger(t)
	both := rows(severe(11, "1", began), severe(11, "2", began))
	s.lists[11] = both
	muted := func(all map[string]keep.Waits, id string) bool {
		w, waits := all[id]
		return waits && keeptest.Muted(t, c.Store, &w)
	}
	w := round()["code 1"]
	keeptest.Mute(t, c.Store, &w)
	if all := round(); !muted(all, "code 1") || muted(all, "code 2") {
		t.Errorf("%+v waits, want finding 1 alone muted", all)
	}
	s.lists[11] = rows(severe(11, "2", began))
	if err := c.ReadFindings(t.Context(), &poll.Told{}); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(keeptest.Entries(t, c.Store), func(e needsapi.Entry) bool { return e.ID == w.Thing() }) {
		t.Error("a finding that has ended can be muted")
	}
	s.lists[11] = both
	if all := round(); muted(all, "code 1") {
		t.Errorf("opened again %+v waits, want finding 1 told anew", all["code 1"])
	}
}

func TestWhatEndsAFinding(t *testing.T) {
	for name, tc := range map[string]struct {
		list  sites.List[forge.Finding]
		ended error
		open  bool
		waits bool
	}{
		"closed":                                {},
		"open all the same":                     {open: true, waits: true},
		"no answer":                             {ended: errors.New("502"), waits: true},
		"a list that was cut":                   {list: sites.List[forge.Finding]{Cut: "timeout"}, waits: true},
		"closed, though the list is not proven": {list: sites.List[forge.Finding]{Cut: sites.NotProven}},
		"open, and the list is not proven":      {list: sites.List[forge.Finding]{Cut: sites.NotProven}, open: true, waits: true},
		"switched off":                          {list: sites.List[forge.Finding]{Cut: forgeapi.CodeFeatureOff}, open: true},
		"the plan ran out":                      {list: sites.List[forge.Finding]{Cut: forgeapi.CodeTierRequired}, waits: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, s, round := ledger(t)
			s.lists[11] = rows(severe(11, "1", began))
			round()
			s.lists[11], s.ended["1"], s.open["1"] = tc.list, tc.ended, tc.open
			if _, waits := round()["code 1"]; waits != tc.waits {
				t.Errorf("it waits: %v, want %v", waits, tc.waits)
			}
		})
	}
}

func TestAKnownFindingIsReadAnew(t *testing.T) {
	f, _, s, round := ledger(t)
	medium := func(f *forge.Finding) { f.Severity = forge.SeverityMedium }
	s.lists[11] = rows(severe(11, "1", began, medium))
	if all := round(); len(all) != 0 {
		t.Fatalf("Setup: %+v waits", all)
	}
	// It became critical, and the list that says so is cut behind it.
	s.lists[11] = sites.List[forge.Finding]{Rows: []forge.Finding{severe(11, "1", began)}, Cut: "timeout"}
	if _, ok := round()["code 1"]; !ok {
		t.Error("a finding that became critical does not wait")
	}
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", Archived: true})
	if all := round(); len(all) != 0 {
		t.Errorf("of an archived repository %+v waits, want nothing", all)
	}
}

func TestARefusedListIsAskedForAgainAfterAnHour(t *testing.T) {
	_, c, s, round := ledger(t)
	s.lists[11] = sites.List[forge.Finding]{Cut: forgeapi.CodeRoleRequired}
	round()
	round()
	if s.asked != 1 {
		t.Fatalf("asked for %d times at once, want once", s.asked)
	}
	repos, err := c.Store.Repositories(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := range repos {
		if err := c.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.ExecContext(ctx, `update reads set asked_at = ? where list = ?`, time.Now().Add(-61*time.Minute).UnixMilli(), keep.FindingsOf(forge.FindingCode, repos[i].Ref))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	round()
	if s.asked != 2 {
		t.Errorf("asked for %d times an hour later, want twice", s.asked)
	}
}

// TestAForksFindingsGoWithTheWishForThem reads a fork's findings, then nobody wants to
// know of them, and then somebody does again, to whom they are no news.
func TestAForksFindingsGoWithTheWishForThem(t *testing.T) {
	f, c := home(t)
	c.Findings = findings.Source{}
	f.AddRepo(&githubtest.Repo{Name: "copy", ID: 13, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", Fork: true, Push: true, Admin: true})
	f.Security.Add("me/copy", githubtest.AlertCode, map[string]any{
		"number": 1, "state": "open", "created_at": began.Format(time.RFC3339), "html_url": "https://github.com/me/copy/security/1", "tool": map[string]any{"name": "CodeQL"},
		"rule": map[string]any{"id": "go/path", "severity": "error", "security_severity_level": "critical"},
	})
	for _, wanted := range []bool{true, false, true} {
		c.NoFindings = func(r *forge.Repo, _ forge.FindingKind) bool { return r.Fork && !wanted }
		var told poll.Told
		if err := c.Repositories(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if err := c.ReadFindings(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if _, _, err := (&poll.Site{Store: c.Store, ID: c.Site}).Judge(t.Context(), at(0)); err != nil {
			t.Fatal(err)
		}
		if all := waiting(t, c.Store); (len(all) == 1) != wanted || wanted && !all[0].Up.IsZero() {
			t.Errorf("wanted %v: %+v waits", wanted, all)
		}
	}
}

// TestAKindTheSiteLacksIsNotAwaited leaves a repository out by a rule, and takes the rule
// back, at a site that has findings in code alone. No list may stay that nobody will read.
func TestAKindTheSiteLacksIsNotAwaited(t *testing.T) {
	_, c, _, round := ledger(t)
	round()
	for _, out := range []bool{true, false, false} {
		c.Unread = func(*forge.Repo) bool { return out }
		round()
	}
	reads, err := c.Store.Reads(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	repos, err := c.Store.Repositories(t.Context(), c.ID)
	if err != nil || len(repos) == 0 {
		t.Fatal(repos, err)
	}
	for _, kind := range forge.FindingKinds {
		if r, is := reads[keep.FindingsOf(kind, repos[0].Ref)]; is && r.FirstWhole.IsZero() {
			t.Errorf("the findings in %s wait to be read for good: %+v", kind, r)
		}
	}
}
