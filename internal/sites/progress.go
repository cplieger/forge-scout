package sites

import (
	"context"
	"sync"
)

// Progress is how many of the rows that [Each] asks for have been read.
type Progress struct {
	done, total int64
	// taken says that an Each counts: one inside its reads does not.
	taken bool
	mu    sync.Mutex
}

type progressKey struct{}

// Counted has every Each under ctx count in p.
func Counted(ctx context.Context, p *Progress) context.Context {
	return context.WithValue(ctx, progressKey{}, p)
}

// Of answers how many are read of how many, 0 of 0 while nothing is counted.
func (p *Progress) Of() (done, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done, p.total
}

// begin has the Progress of ctx count total rows. It answers what counts one of them and
// what ends the counting.
func begin(ctx context.Context, total int) (count, done func()) {
	nothing := func() {}
	p, _ := ctx.Value(progressKey{}).(*Progress)
	if p == nil {
		return nothing, nothing
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.taken {
		return nothing, nothing
	}
	p.done, p.total, p.taken = 0, int64(total), true
	return func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.done++
		}, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.done, p.total, p.taken = 0, 0, false
		}
}
