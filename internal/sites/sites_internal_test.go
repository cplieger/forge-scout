package sites

import (
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
)

// A state told in no word we know is no end: the list is cut instead.
func TestAnItemOfNoKnownStateIsNoEnd(t *testing.T) {
	row := func(n int, open, ended bool) told {
		return told{Kind: forge.KindIssue, RepoRef: "app", Number: n, open: open, ended: ended}
	}
	l := ItemList{Kind: forge.KindIssue}
	l.take(List[told]{Of: "me", Rows: []told{row(1, true, false), row(2, false, true), row(3, false, false)}})
	if len(l.Rows) != 1 || l.Rows[0].Number != 1 || len(l.Ended) != 1 || l.Ended[0].Number != 2 || l.Cut != "state_unknown" {
		t.Errorf("take = open %v, ended %v, cut %q, want 1, 2 and the state named", l.Rows, l.Ended, l.Cut)
	}
}
