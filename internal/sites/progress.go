package sites

import (
	"context"
	"sync/atomic"
)

// Progress is how many of the rows that [Each] asks for have been read.
type Progress struct {
	done, total atomic.Int64
	// taken says that an Each counts: one inside its reads does not.
	taken atomic.Bool
}

type progressKey struct{}

// Counted has every Each under ctx count in p.
func Counted(ctx context.Context, p *Progress) context.Context {
	return context.WithValue(ctx, progressKey{}, p)
}

// Of answers how many are read of how many, 0 of 0 while nothing is counted.
func (p *Progress) Of() (done, total int64) { return p.done.Load(), p.total.Load() }

// begin has the Progress of ctx count total rows. It answers what counts one of them and
// what ends the counting.
func begin(ctx context.Context, total int) (count, done func()) {
	p, _ := ctx.Value(progressKey{}).(*Progress)
	if p == nil || !p.taken.CompareAndSwap(false, true) {
		return func() {}, func() {}
	}
	p.done.Store(0)
	p.total.Store(int64(total))
	return func() { p.done.Add(1) }, func() { p.total.Store(0); p.done.Store(0); p.taken.Store(false) }
}
