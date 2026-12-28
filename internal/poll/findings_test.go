package poll_test

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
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
		all, err := c.Store.Waits(t.Context(), c.Site)
		if err != nil {
			t.Fatal(err)
		}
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
	if ok, err := c.Store.Mute(t.Context(), all[0].ID, all[0].Mark, "me", at(0)); !ok || err != nil {
		t.Fatalf("Mute = %v, %v", ok, err)
	}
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
	if kept, err := c.Store.Findings(t.Context(), c.Site); err != nil || len(kept) != 4 || kept[0].Kind != forge.FindingCode {
		t.Errorf("Findings = %+v, %v, want three of code and the secret", kept, err)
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
		c.ForksFindings = want == 1
		told = poll.Told{}
		if err := c.ReadFindings(t.Context(), &told); err != nil || told.Findings != want {
			t.Errorf("with forks %v: %+v, %v, want %d findings", c.ForksFindings, told, err, want)
		}
	}
}
