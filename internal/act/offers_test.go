package act

import (
	"errors"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
)

// TestWhatIsOfferedWhileAnActionIsUnderWay has one on an issue whose answer nobody has yet,
// and one that has a merge wait: only that one can be taken back.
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
	}{
		"nothing":            {},
		"a label":            {what: "issues.labels", no: httpwire.CodeActionUnresolved, noCancel: httpwire.CodeActionUnresolved},
		"a merge that waits": {what: armName, no: httpwire.CodeActionUnresolved},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, id := atWork(t)
			site, _, number, err := at(id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.what != "" {
				on := keep.Target{Site: site, Kind: string(forge.KindIssue), ID: number, Repo: forge.Repo{ForgeID: 11}}
				if err := s.Store.Begin(t.Context(), &keep.Action{What: tc.what, Target: on, Connection: "home", Began: time.Now()}); err != nil {
					t.Fatal(err)
				}
			}
			if stand := s.Acts(t.Context(), string(forge.KindIssue), view.ID(id)); codeOf(stand.No) != tc.no || codeOf(stand.NoCancel) != tc.noCancel {
				t.Errorf("it is refused with %v, and to take it back with %v, want %q and %q", stand.No, stand.NoCancel, tc.no, tc.noCancel)
			}
		})
	}
}
