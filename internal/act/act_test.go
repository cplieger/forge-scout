package act

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// kim is who presses.
const kim int64 = 7

func TestThePartsOfAnID(t *testing.T) {
	for id, want := range map[string]struct {
		site, number int64
		repository   string
	}{"1.11.412": {1, 412, "11"}, "2.v1.a.b.7": {2, 7, "v1.a.b"}} {
		if site, repository, number, err := at(id); err != nil || site != want.site || repository != want.repository || number != want.number {
			t.Errorf("at(%s) = %d, %s, %d, %v", id, site, repository, number, err)
		}
	}
	for _, id := range []string{"", "1", "1.2", ".2.3", "1.2.", "1.2.x", "x.2.3", "1.2.0", "1.2.-3", "1.0.5", ".."} {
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
		"no such label":   {err: &forgeapi.Error{Kind: forgeapi.KindUpstream, Code: "validation", Status: 200}, code: codeSiteRefused, reason: "validation"},
		"never sent":      {err: &forgeapi.Error{Kind: forgeapi.KindUnknown, Code: "request_invalid"}, code: codeSiteRefused, reason: "request_invalid"},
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

// TestWhyASiteIsAway says it as every app of ours does, where the cause is known.
func TestWhyASiteIsAway(t *testing.T) {
	e := refusal(fmt.Errorf("get: %w", syscall.ECONNREFUSED))
	if e.Code != codeSiteUnreachable || e.Message != httpclient.CauseRefused.Describe() {
		t.Errorf("the refusal = %+v", e)
	}
	if e := refusal(errors.New("secret text")); strings.Contains(e.Message, "secret") || e.Message == "" {
		t.Errorf("without a cause = %+v", e)
	}
}

// head is the commit of pull request 2.
const head = "a1b2c3d4"

// atWork is a service over a simulated GitHub, whose connection "home" has read
// issue 1 of repository 11, with the label old on it, and pull request 2.
func atWork(t *testing.T) (s *Service, f *githubtest.Fake, id string) {
	t.Helper()
	return atWorkAt(t, forgeapi.ProductGitHubCom)
}

// atWorkAt is the same at github.com or at a server of one's own.
func atWorkAt(t *testing.T, product forgeapi.Product) (s *Service, f *githubtest.Fake, id string) {
	t.Helper()
	f = githubtest.New(t, product)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true, SquashMerge: true})
	for _, l := range []string{"old", "new"} {
		f.Issues.AddLabel("me/app", &githubtest.Label{Name: l})
	}
	f.Pulls.Add("me/app", &githubtest.PullRequest{Number: 2, Title: "two", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: head, BaseRef: "main", Mergeable: "MERGEABLE", MergeState: "CLEAN", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "one", Author: "her", AuthorType: "User", State: "open", Labels: []githubtest.Label{{Name: "old"}}, CreatedAt: time.Now(), UpdatedAt: time.Now()})
	s = over(t, "github", "https://github.com", []string{"me"}, func() *forgeapi.Client { return f.Client(t, "ghp_test") })
	return s, f, "1.11.1"
}

// over is a service over a site of kind, once its connection "home" has read pull
// request 2 of repository 11.
func over(t *testing.T, kind, web string, owners []string, client func() *forgeapi.Client) *Service {
	t.Helper()
	store := keep.New(storetest.DB(t, keep.Parts()...))
	c := keep.Connection{Key: "home", Kind: kind, Web: web, Account: "me", AccountID: 1, Owners: owners, Person: kim}
	if err := store.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	open := func(context.Context, *keep.Connection) (*forgeapi.Client, error) { return client(), nil }
	quiet := slog.New(slog.DiscardHandler)
	rounds := poll.NewRounds(&poll.Config{
		Store: store, Open: open, Gate: &half.Gate{}, Logger: quiet, Choices: func() poll.Choices { return poll.Choices{Every: time.Hour} },
		Modules: func(*forgeapi.Client) poll.Modules { return poll.Modules{Queues: mergequeue.Source{}} },
	})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = rounds.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	s := New(t.Context(), &Service{Store: store, Open: open, OpenReading: open, Ready: func(*keep.Connection) error { return nil }, Rounds: rounds, Caller: func(context.Context) (int64, string) { return kim, "kim" }, May: func(context.Context, string) (bool, error) { return true, nil }, Logger: quiet})
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		_, _, err := store.ItemAt(t.Context(), kim, c.Site, "11", forge.KindPullRequest, 2)
		if st, _ := rounds.Standing(c.ID); err == nil && !st.Read.IsZero() {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatal("the site is not read within 20 seconds")
		}
	}
}

// changes are the routes of what was sent since request before that changes
// something.
func changes(f *githubtest.Fake, before int) (sent []string) {
	for _, r := range f.Requests()[before:] {
		if method, _, _ := strings.Cut(r.Route, " "); method != http.MethodGet && r.Route != "POST /graphql" {
			sent = append(sent, r.Route)
		}
	}
	return sent
}

func last(t *testing.T, s *Service) keep.Action {
	t.Helper()
	all, err := s.Store.Actions(t.Context(), keep.Everyone)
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
// labels the issue. The entry says so later, before the next one is sent.
func TestWhatTheSiteDidIsToldWithoutItsEntry(t *testing.T) {
	s, _, id := atWork(t)
	var undo func()
	a, err := s.onItem(t.Context(), "issues.labels", forge.KindIssue, id, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		undo = storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
		return sites.Merging{}, nil
	})
	if err != nil || a.Result != keep.Done {
		t.Errorf("the change = %q, %v, want it done", a.Result, err)
	}
	undo()
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); err != nil {
		t.Fatal(err)
	}
	all, err := s.Store.Actions(t.Context(), keep.Everyone)
	if err != nil || len(all) != 2 || all[0].Result != keep.Done || all[1].Result != keep.Done {
		t.Errorf("the log = %+v, %v, want both done", all, err)
	}
}

// TestAnEntryIsWrittenHoweverLongTheSiteTook ends an action whose time is over.
func TestAnEntryIsWrittenHoweverLongTheSiteTook(t *testing.T) {
	s, _, _ := atWork(t)
	a := keep.Action{Site: 1, What: "issues.close", Result: keep.Pending, Began: time.Now()}
	if err := s.Store.Begin(t.Context(), &a); err != nil {
		t.Fatal(err)
	}
	over, cancel := context.WithCancel(t.Context())
	cancel()
	a.Result, a.Ended = keep.Done, time.Now()
	s.end(over, &a)
	if got := last(t, s); got.Result != keep.Done {
		t.Errorf("the log says %q, want done", got.Result)
	}
}

// TestASecondPressFindsWhatTheFirstLeft presses twice at once.
func TestASecondPressFindsWhatTheFirstLeft(t *testing.T) {
	s, f, id := atWork(t)
	ends := make(chan error)
	for range 2 {
		go func() {
			_, err := s.close(t.Context(), "issues.close", forge.KindIssue, id)
			ends <- err
		}()
	}
	one, two := <-ends, <-ends
	if one != nil {
		one, two = two, one
	}
	if one != nil || !errors.Is(two, keep.ErrNoTarget) {
		t.Errorf("two presses = %v and %v, want one done and one without a target", one, two)
	}
	sent := 0
	for _, r := range f.Requests() {
		if strings.HasPrefix(r.Route, "PATCH ") {
			sent++
		}
	}
	if sent != 1 {
		t.Errorf("%d closes were sent, want one", sent)
	}
}

// TestOnlyWhatWasClosedHereIsReopened asks for an issue that was only labelled
// here, then for a closed one whose connection leads elsewhere by now.
func TestOnlyWhatWasClosedHereIsReopened(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(t *testing.T, s *Service, id string)
		opens  bool
	}{
		"closed here": {before: func(t *testing.T, s *Service, id string) { closed(t, s, id) }, opens: true},
		"labelled here": {before: func(t *testing.T, s *Service, id string) {
			if _, err := s.label(t.Context(), "issues.labels", forge.KindIssue, id, []string{"new"}, nil); err != nil {
				t.Fatal(err)
			}
		}},
		"the name is another site's": {before: func(t *testing.T, s *Service, id string) {
			closed(t, s, id)
			if _, err := s.Store.RemoveConnection(t.Context(), "home", 0); err != nil {
				t.Fatal(err)
			}
			elsewhere(t, s)
		}},
		"the site moved": {before: func(t *testing.T, s *Service, id string) {
			closed(t, s, id)
			elsewhere(t, s)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s, f, id := atWork(t)
			tc.before(t, s, id)
			before := len(f.Requests())
			_, err := s.reopen(t.Context(), "issues.reopen", forge.KindIssue, id)
			if tc.opens != (err == nil) || !tc.opens && !errors.Is(err, keep.ErrNoTarget) {
				t.Errorf("the reopening = %v, want it done: %v", err, tc.opens)
			}
			sent := slices.ContainsFunc(f.Requests()[before:], func(r githubtest.Request) bool { return strings.HasPrefix(r.Route, "PATCH ") })
			if sent != tc.opens {
				t.Errorf("something was sent: %v, want %v", sent, tc.opens)
			}
		})
	}
}

func closed(t *testing.T, s *Service, id string) {
	t.Helper()
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); err != nil {
		t.Fatal(err)
	}
}

// elsewhere gives the connection "home" another address.
func elsewhere(t *testing.T, s *Service) {
	t.Helper()
	if err := s.Store.SaveConnection(t.Context(), &keep.Connection{Key: "home", Kind: "github", Web: "https://github.example", Account: "me", AccountID: 1, Person: kim}, 0); err != nil {
		t.Fatal(err)
	}
}

// TestNothingIsSentWithoutItsEntry has the disk fill up right before the entry is
// written.
func TestNothingIsSentWithoutItsEntry(t *testing.T) {
	s, f, id := atWork(t)
	open := s.Open
	s.Open = func(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error) {
		storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
		return open(ctx, c)
	}
	before := len(f.Requests())
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); !errors.Is(err, sqlitestore.ErrFull) {
		t.Errorf("the close = %v, want the full store named", err)
	}
	for _, r := range f.Requests()[before:] {
		if strings.HasPrefix(r.Route, "PATCH ") {
			t.Errorf("%s was sent", r.Route)
		}
	}
}

// TestAnActionGoesOnWhenItsCallerGoes has the page closed while the site works.
func TestAnActionGoesOnWhenItsCallerGoes(t *testing.T) {
	s, _, id := atWork(t)
	ctx, leave := context.WithCancel(t.Context())
	var sent error
	_, err := s.onItem(ctx, "issues.close", forge.KindIssue, id, keep.Action{}, func(ctx context.Context, r *sites.Reader, it *forge.Item) (sites.Merging, error) {
		leave()
		sent = r.Close(ctx, new(repoOf(it)), forge.KindIssue, it.Number)
		return sites.Merging{}, sent
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("the close = %v, want nothing but the end of the call", err)
	}
	s.presses.Wait()
	if sent != nil {
		t.Errorf("the close at the site = %v, want it done", sent)
	}
	needs, err := s.Store.Needs(t.Context(), keep.Everyone)
	if err != nil || slices.ContainsFunc(needs, func(n keep.Need) bool { return n.Kind == "issue" }) {
		t.Errorf("%+v, %v still waits, want the issue gone after the close", needs, err)
	}
}

// TestAPressIsAnsweredWhileItsSiteGoesOn has a site take longer than anybody waits: the answer
// says that it is under way, a second press does nothing in the meantime, and the log says how
// it ended.
func TestAPressIsAnsweredWhileItsSiteGoesOn(t *testing.T) {
	s, _, issue := atWork(t)
	slow, sent, went := make(chan struct{}), make(chan time.Time, 1), 0
	press := func() (keep.Action, error) {
		return s.onItem(t.Context(), "issues.close", forge.KindIssue, issue, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
			went++
			sent <- time.Now()
			<-slow
			return sites.Merging{}, nil
		})
	}
	s.after = func(time.Duration) <-chan time.Time { return sent } // the site has it, and is slow
	a, err := press()
	if err != nil || a.Result != keep.Pending || a.Number == 0 || a.Title != "one" {
		t.Errorf("the answer = %+v, %v, want it under way", a, err)
	}
	s.after, s.answered = time.After, 50*time.Millisecond
	if _, err := press(); err == nil {
		t.Error("a second press is taken while the first one is under way")
	}
	close(slow)
	s.presses.Wait()
	all, err := s.Store.Actions(t.Context(), kim)
	if err != nil || len(all) != 1 || all[0].Result != keep.Done || went != 1 {
		t.Errorf("the log = %+v, %v, after %d were sent, want one that is done", all, err, went)
	}
}

// TestAKeyThatEndsWhileTheSiteAnswers has the right end while the site says who the
// account is.
func TestAKeyThatEndsWhileTheSiteAnswers(t *testing.T) {
	s, f, id := atWork(t)
	may, open := true, s.Open
	s.May = func(context.Context, string) (bool, error) { return may, nil }
	s.Open = func(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error) {
		may = false
		return open(ctx, c)
	}
	before := len(f.Requests())
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); !errors.Is(err, errAccessEnded) {
		t.Errorf("the press = %v, want its right to have ended", err)
	}
	if sent := changes(f, before); len(sent) != 0 {
		t.Errorf("%q was sent", sent)
	}
	if all, err := s.Store.Actions(t.Context(), keep.Everyone); err != nil || len(all) != 0 {
		t.Errorf("the log = %+v, %v, want nothing", all, err)
	}
}

// TestAStopWritesWhatTheStoreDidNotTake has the disk full at the end of an action, and room again
// when forge-scout is told to stop.
func TestAStopWritesWhatTheStoreDidNotTake(t *testing.T) {
	s, _, id := atWork(t)
	var undo func()
	if _, err := s.onItem(t.Context(), "issues.labels", forge.KindIssue, id, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		undo = storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
		return sites.Merging{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	undo()
	told, stop := context.WithCancel(t.Context())
	stop()
	if err := s.Run(told); err != nil {
		t.Errorf("the stop = %v", err)
	}
	if a := last(t, s); a.Result != keep.Done {
		t.Errorf("the log says %q after the stop, want done", a.Result)
	}
}

// TestTheFollowerWritesWhatTheStoreDidNotTake has the disk full at the end of the last
// action there is.
func TestTheFollowerWritesWhatTheStoreDidNotTake(t *testing.T) {
	s, _, id := atWork(t)
	var undo func()
	if _, err := s.onItem(t.Context(), "issues.labels", forge.KindIssue, id, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		undo = storetest.RefuseSaves(t, s.Store.DB(), sqlitestore.ErrFull)
		return sites.Merging{Note: "x"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.follow(t.Context(), time.Now()); err == nil {
		t.Error("a store that takes nothing is no error of the look")
	}
	if a := last(t, s); a.Result != keep.Pending {
		t.Errorf("the log says %q before the store takes it", a.Result)
	}
	undo()
	if left, err := s.follow(t.Context(), time.Now()); err != nil || left != 0 {
		t.Errorf("the look = %d, %v", left, err)
	}
	if a := last(t, s); a.Result != keep.Done || a.Reason != "x" {
		t.Errorf("the log says %q, %q", a.Result, a.Reason)
	}
}

// TestAnEndThatIsTwiceRefusedIsStillKnown has the store refuse the end of a change, and
// its second try before the next press, while it takes everything else.
func TestAnEndThatIsTwiceRefusedIsStillKnown(t *testing.T) {
	s, _, id := atWork(t)
	run := func(query string) {
		t.Helper()
		if err := s.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.ExecContext(ctx, query)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	run(`create trigger refuse before update of result on actions when new.result = 'done' begin select raise(abort, 'no'); end`)
	if _, err := s.onItem(t.Context(), "issues.labels", forge.KindIssue, id, keep.Action{}, func(context.Context, *sites.Reader, *forge.Item) (sites.Merging, error) {
		return sites.Merging{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); err == nil {
		t.Error("the press went on although an earlier end is not written")
	}
	run(`drop trigger refuse`)
	if _, err := s.close(t.Context(), "issues.close", forge.KindIssue, id); err != nil {
		t.Fatal(err)
	}
	all, err := s.Store.Actions(t.Context(), keep.Everyone)
	if err != nil || len(all) != 2 || all[1].Result != keep.Done {
		t.Errorf("the log = %+v, %v, want the first told as done", all, err)
	}
}

// TestEverybodysAccountStandsIn has lee press, whose own account has never seen the
// repository: it acts where the site lets it push there, and everybody's does elsewhere.
func TestEverybodysAccountStandsIn(t *testing.T) {
	s, f, id := atWork(t)
	home, err := s.Store.ConnectionAt(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	home.Person, home.Shared = 0, true
	if _, err = s.Store.ChangeConnection(t.Context(), &home); err != nil {
		t.Fatal(err)
	}
	const lee int64 = 8
	if err = s.Store.SaveConnection(t.Context(), &keep.Connection{Key: "lee", Kind: home.Kind, Web: home.Web, Account: "lee", AccountID: 2, Person: lee}, 0); err != nil {
		t.Fatal(err)
	}
	s.Caller = func(context.Context) (int64, string) { return lee, "lee" }
	press := func(want string) {
		t.Helper()
		if a, failed := s.label(t.Context(), "issues.labels", forge.KindIssue, id, []string{"new"}, nil); failed != nil || a.Connection != want {
			t.Errorf("acts %q, %v, want %q", a.Connection, failed, want)
		}
	}
	press("lee")
	for _, route := range []string{"GET /repos/me/app", "GET /repositories/11"} {
		f.Answer(route, http.StatusNotFound, nil, `{"message":"Not Found"}`)
	}
	press("home")
}
