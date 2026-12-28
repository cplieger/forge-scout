package keep_test

import (
	"slices"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
)

func TestUsageIsWhatWasSavedLast(t *testing.T) {
	s := open(t, t.TempDir())
	core := forge.Usage{Pool: forge.Pool{Site: "https://github.com", Kind: 1, Account: 7, Name: "core"}, Minute: 29_974_509, Calls: 12}
	later, documents := core, core
	later.Minute++
	documents.Pool.Name = "graphql"
	for _, want := range [][]forge.Usage{{core, later, documents}, {documents}} {
		if err := s.SaveUsage(t.Context(), want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Usage(t.Context()); err != nil || !slices.Equal(got, want) {
			t.Errorf("Usage = %+v, %v, want %+v", got, err, want)
		}
	}
}
