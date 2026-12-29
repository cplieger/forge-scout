package act

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

func TestThePartsOfAnID(t *testing.T) {
	for id, want := range map[string]struct {
		site, number int64
		repository   string
	}{"1.11.412": {1, 412, "11"}, "2.v1.a.b.7": {2, 7, "v1.a.b"}} {
		if site, repository, number, err := at(id); err != nil || site != want.site || repository != want.repository || number != want.number {
			t.Errorf("at(%s) = %d, %s, %d, %v", id, site, repository, number, err)
		}
	}
	for _, id := range []string{"", "1", "1.2", ".2.3", "1.2.", "1.2.x", "x.2.3", "1.2.0", "1.2.-3", ".."} {
		if _, _, _, err := at(id); !errors.Is(err, keep.ErrNoTarget) {
			t.Errorf("at(%q) = %v, want no target", id, err)
		}
	}
}

func TestWhyASiteDidNotDoIt(t *testing.T) {
	if refusal(nil) != nil {
		t.Error("no error is a refusal")
	}
	for name, tc := range map[string]struct {
		err    error
		code   errcode.Code
		reason string
		wait   time.Duration
	}{
		"refused":         {err: &forgeapi.Error{Kind: forgeapi.KindForbidden}, code: codeSiteRefused, reason: "forbidden"},
		"with a code":     {err: &forgeapi.Error{Kind: forgeapi.KindNotMergeable, Code: "x_y"}, code: codeSiteRefused, reason: "x_y"},
		"a wrong label":   {err: &forgeapi.Error{Kind: forgeapi.KindUpstream, Code: "validation", Status: 422}, code: codeSiteRefused, reason: "validation"},
		"a broken site":   {err: &forgeapi.Error{Kind: forgeapi.KindUpstream, Status: 502}, code: codeSiteUnreachable, reason: "upstream"},
		"too much":        {err: &forgeapi.Error{Kind: forgeapi.KindRateLimited, RetryAfter: time.Hour}, code: codeSiteUnreachable, reason: "rate_limited", wait: time.Hour},
		"held back":       {err: &forgeapi.Error{Kind: forgeapi.KindDeferred, RetryAfter: time.Second}, code: codeSiteUnreachable, reason: "deferred", wait: time.Second},
		"away":            {err: &forgeapi.Error{Kind: forgeapi.KindTransient, Code: forgeapi.CodeUnreachable}, code: codeSiteUnreachable, reason: forgeapi.CodeUnreachable},
		"the answer lost": {err: &forgeapi.Error{Kind: forgeapi.KindTransient, Code: forgeapi.CodeOutcomeUnknown}, code: httpwire.CodeOutcomeUnknown},
		"anything else":   {err: errors.New("secret text"), code: codeSiteUnreachable, reason: "stopped"},
	} {
		if e := refusal(tc.err); e.Code != tc.code || e.Reason != tc.reason || e.RetryAfter != tc.wait {
			t.Errorf("%s = %+v, want %s, %q, %v", name, e, tc.code, tc.reason, tc.wait)
		}
	}
}

// atWork is a service over a simulated GitHub, whose connection "home" has read
// issue 1 of repository 11, with the label old on it.
func atWork(t *testing.T) (s *Service, f *githubtest.Fake, id string) {
	t.Helper()
	f = githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true})
	for _, l := range []string{"old", "new"} {
		f.Issues.AddLabel("me/app", &githubtest.Label{Name: l})
	}
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "one", Author: "her", AuthorType: "User", State: "open", Labels: []githubtest.Label{{Name: "old"}}, CreatedAt: time.Now(), UpdatedAt: time.Now()})
	store := keep.New(storetest.DB(t, keep.Part))
	c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Owners: []string{"me"}}
	if err := store.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	open := func(context.Context, *keep.Connection) (*forgeapi.Client, error) { return f.Client(t, "ghp_test"), nil }
	quiet := slog.New(slog.DiscardHandler)
	rounds := poll.NewRounds(&poll.Config{
		Store: store, Open: open, Gate: &half.Gate{}, Logger: quiet, Choices: func() poll.Choices { return poll.Choices{Every: time.Hour} },
		Modules: func(*forgeapi.Client) (poll.WorkflowSource, poll.FindingSource) { return nil, nil },
	})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = rounds.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	s, err := New(t.Context(), &Service{Store: store, Open: open, Rounds: rounds, Who: func(context.Context) string { return "kim" }, Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if st, _ := rounds.Standing(c.ID); !st.Whole.IsZero() {
			return s, f, "1.11.1"
		}
		if time.Now().After(deadline) {
			t.Fatal("the site is not read within 20 seconds")
		}
	}
}

func last(t *testing.T, s *Service) keep.Action {
	t.Helper()
	all, err := s.Store.Actions(t.Context())
	if err != nil || len(all) == 0 {
		t.Fatalf("Actions = %+v, %v", all, err)
	}
	return all[0]
}

// TestAHalfDoneChangeIsNotCalledRefused has the site take the new label and
// refuse to take the old one off.
func TestAHalfDoneChangeIsNotCalledRefused(t *testing.T) {
	s, f, id := atWork(t)
	f.Answer("DELETE /repos/me/app/issues/1/labels/old", http.StatusForbidden, nil, `{"message":"no"}`)
	_, err := s.label(t.Context(), "issues.labels", forge.KindIssue, id, []string{"new"}, []string{"old"})
	if e, ok := errors.AsType[*httpwire.Error](err); !ok || e.Code != httpwire.CodeOutcomeUnknown {
		t.Errorf("the change = %v, want an outcome nobody promises", err)
	}
	if a := last(t, s); a.Result != keep.Unknown {
		t.Errorf("the log says %q, want unknown", a.Result)
	}
}

// TestWhatTheSiteDidIsToldWithoutItsEntry has the disk fill up while the site
// closes the issue.
func TestWhatTheSiteDidIsToldWithoutItsEntry(t *testing.T) {
	s, _, id := atWork(t)
	a, err := s.onItem(t.Context(), "issues.close", forge.KindIssue, id, "", func(context.Context, *sites.Reader, *forge.Item) error {
		storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
		return nil
	})
	if err != nil || a.Result != keep.Done {
		t.Errorf("the close = %q, %v, want it done", a.Result, err)
	}
}

// TestAnotherSiteUnderAnOldNameIsLeftAlone closes an issue, then gives the name of
// its connection to another site.
func TestAnotherSiteUnderAnOldNameIsLeftAlone(t *testing.T) {
	s, f, id := atWork(t)
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.RemoveConnection(t.Context(), "home", 0); err != nil {
		t.Fatal(err)
	}
	other := keep.Connection{Key: "home", Kind: "github", Web: "https://github.example", Account: "me", AccountID: 1}
	if err := s.Store.SaveConnection(t.Context(), &other, 0); err != nil {
		t.Fatal(err)
	}
	before := len(f.Requests())
	if _, err := s.reopen(t.Context(), "issues.reopen", forge.KindIssue, id); !errors.Is(err, keep.ErrNoTarget) {
		t.Errorf("the reopening = %v, want no target", err)
	}
	for _, r := range f.Requests()[before:] {
		if strings.HasPrefix(r.Route, "PATCH ") {
			t.Errorf("%s went to the other site", r.Route)
		}
	}
}
