package act

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
)

// TestWhatIsOfferedWhileAnActionIsUnderWay has one after the other on the same thing: only a
// merge that waits can be taken back.
func TestWhatIsOfferedWhileAnActionIsUnderWay(t *testing.T) {
	codeOf := func(err error) errcode.Code {
		if e, ok := errors.AsType[*httpwire.Error](err); ok {
			return e.Code
		}
		if err != nil {
			t.Errorf("%v is no answer of a call", err)
		}
		return ""
	}
	for name, tc := range map[string]struct {
		what         string
		no, noCancel errcode.Code
		// by is who alone sees what is under way, 0 where all do.
		by int64
	}{
		"nothing":                           {},
		"a label, which ends with its call": {what: "issues.labels"},
		"a merge":                           {what: mergeName, no: httpwire.CodeActionUnresolved, noCancel: httpwire.CodeActionUnresolved},
		"what kim alone sees":               {what: mergeName, by: kim, no: httpwire.CodeActionUnresolved, noCancel: httpwire.CodeActionUnresolved},
		"what somebody else alone sees":     {what: mergeName, by: kim + 1, no: codeSiteUnreachable, noCancel: codeSiteUnreachable},
		"a merge that waits":                {what: armName, no: httpwire.CodeActionUnresolved},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, id := atWork(t)
			site, _, number, err := at(id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.what != "" {
				on := keep.Target{Site: site, Kind: string(forge.KindIssue), ID: number, Repo: forge.Repo{ForgeID: 11}}
				if err := s.Store.Begin(t.Context(), &keep.Action{What: tc.what, Target: on, Connection: "home", Began: time.Now(), Person: tc.by}); err != nil {
					t.Fatal(err)
				}
			}
			if stand := s.Acts(t.Context(), string(forge.KindIssue), view.ID(id)); codeOf(stand.No) != tc.no || codeOf(stand.NoCancel) != tc.noCancel {
				t.Errorf("it is refused with %v, and to take it back with %v, want %q and %q", stand.No, stand.NoCancel, tc.no, tc.noCancel)
			}
		})
	}
}

// TestAnActionThatIsDoneIsToldWithoutItsOffers has the store fail once the site has done it.
func TestAnActionThatIsDoneIsToldWithoutItsOffers(t *testing.T) {
	s, _, id := atWork(t)
	did, err := s.close(t.Context(), closingIssue, forge.KindIssue, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, "alter table actions rename to gone")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.answer(t.Context())(did, nil); err != nil || a.Result != "done" {
		t.Errorf("the answer = %+v, %v, want what was done", a, err)
	}
}

// TestNothingIsOfferedThroughAClosedAccount has the token of the one account not open.
func TestNothingIsOfferedThroughAClosedAccount(t *testing.T) {
	s, _, id := atWork(t)
	s.Ready = func(*keep.Connection) error {
		return &forgeapi.Error{Kind: forgeapi.KindUnauthorized, Code: forgeapi.CodeReconnectRequired}
	}
	e, ok := errors.AsType[*httpwire.Error](s.Acts(t.Context(), string(forge.KindIssue), view.ID(id)).No)
	if !ok || e.Code != codeSiteRefused || e.Reason != forgeapi.CodeReconnectRequired {
		t.Errorf("it is refused with %v, want what the call answers", e)
	}
}
