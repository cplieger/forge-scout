package sites

import (
	"context"
	"testing"
)

// TestHowFarAStepIs has the rows of a step read lists of their own, which do not count.
func TestHowFarAStepIs(t *testing.T) {
	var p Progress
	ctx := Counted(t.Context(), &p)
	is := func(what string, done, total int64) {
		t.Helper()
		if d, all := p.Of(); d != done || all != total {
			t.Errorf("%s: %d of %d, want %d of %d", what, d, all, done, total)
		}
	}
	is("before", 0, 0)
	first, rest := make(chan struct{}), make(chan struct{})
	over := make(chan struct{})
	go func() {
		defer close(over)
		Each(ctx, []int{0, 1, 2}, func(i int) int {
			if i > 0 {
				<-rest
				return i
			}
			Each(ctx, make([]int, 7), func(int) int { return 0 })
			close(first)
			return i
		})
	}()
	<-first
	for d, _ := p.Of(); d == 0; d, _ = p.Of() { //nolint:revive // the count follows the read by a moment
	}
	is("after the first of three", 1, 3)
	close(rest)
	<-over
	is("after it", 0, 0)
	Each(context.Background(), []int{1}, func(int) int { is("of somebody else", 0, 0); return 0 })
}
