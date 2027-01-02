// Package half keeps forge-scout's own readings within half of what a site
// allows an account in an hour, or in a minute where the site counts by that.
// The other half is for whatever else the account is used for, and for what a
// person asks for.
package half

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
)

// ErrUsed refuses a reading: forge-scout has used its half.
var ErrUsed = errors.New("half: half of what the site allows is used")

// Gate counts the calls of every connection, for each account and each limit
// the site keeps for it. It holds the last hour, whatever hour the site counts:
// GitHub answers one account's queries from two hours that begin apart, and
// half of any hour is no more than half of the site's. The zero value has
// counted nothing.
type Gate struct {
	pools map[forge.Pool]*count
	taken map[Taken]int
	mu    sync.Mutex
}

// Taken names what the requests of a connection are for, and the limit they draw on.
type Taken struct{ Connection, Pool, Operation string }

// Taken is what each took since forge-scout started, in the site's own unit.
func (g *Gate) Taken() map[Taken]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return maps.Clone(g.taken)
}

type count struct {
	// used is what was taken in each minute since 1970.
	used map[int64]int
	// limit is zero until the site told one, for so many minutes.
	limit   int
	minutes int64
	// flying is what the attempts take that have not ended.
	flying int
}

// hour is the longest any site counts, in minutes, and what one counts that does not say so.
const hour = 60

func now() int64 { return time.Now().Unix() / 60 }

// last is what was taken in the last minutes, the running one beside them.
func (c *count) last(minutes int64) (sum int) {
	to := now()
	for at, n := range c.used {
		if at >= to-minutes && at <= to {
			sum += n
		}
	}
	return sum
}

func (c *count) take(n int) {
	to := now()
	for at := range c.used {
		if at < to-hour || at > to {
			delete(c.used, at)
		}
	}
	if n > 0 {
		c.used[to] += n
	}
}

func (g *Gate) at(p forge.Pool) *count {
	c := g.pools[p]
	if c == nil {
		c = &count{used: map[int64]int{}}
		if g.pools == nil {
			g.pools = map[forge.Pool]*count{}
		}
		g.pools[p] = c
	}
	return c
}

// Hook counts the attempts of connection's client and refuses those that no person asked
// for with [ErrUsed].
func (g *Gate) Hook(connection string) forgeapi.AttemptHook {
	return forgeapi.AttemptHook{Before: g.before, After: func(_ context.Context, a forgeapi.Attempt, ans forgeapi.Answer) { //nolint:gocritic // the hook's signature
		g.after(connection, &a, &ans)
	}}
}

func poolOf(a *forgeapi.Attempt, name string) forge.Pool {
	return forge.Pool{Site: a.Quota.Instance, Kind: int(a.Quota.Kind), Account: a.Quota.ID, Name: name}
}

func (g *Gate) before(_ context.Context, a forgeapi.Attempt) error { //nolint:gocritic // the hook's signature
	// Whose a client's first calls are is not known yet: a handful.
	if a.Quota.Kind == forgeapi.QuotaPending {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.at(poolOf(&a, a.Pool))
	if !a.Person && c.limit > 0 && c.last(c.minutes)+c.flying+a.Estimate > c.limit/2 {
		return ErrUsed
	}
	c.flying += a.Estimate
	return nil
}

func (g *Gate) after(connection string, a *forgeapi.Attempt, ans *forgeapi.Answer) {
	if a.Quota.Kind == forgeapi.QuotaPending {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	pool := cmp.Or(ans.Limit.Pool, a.Pool)
	before := g.at(poolOf(a, a.Pool))
	before.flying = max(0, before.flying-a.Estimate)
	c := g.at(poolOf(a, pool))
	if ans.Limit.Limit > 0 {
		c.limit, c.minutes = ans.Limit.Limit, hour
		if m := int64(ans.Limit.Per / time.Minute); m > 0 {
			c.minutes = min(m, hour)
		}
	}
	cost := ans.Cost
	if !ans.CostKnown && ans.Dispatch != forgeapi.DispatchUnsent {
		cost = a.Estimate
	}
	c.take(cost)
	if g.taken == nil {
		g.taken = map[Taken]int{}
	}
	g.taken[Taken{connection, pool, a.Op}] += cost
}

// Usage is what was taken in each minute of the last hour, in one order.
func (g *Gate) Usage() []forge.Usage {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []forge.Usage
	for p, c := range g.pools {
		c.take(0)
		for at, n := range c.used {
			out = append(out, forge.Usage{Pool: p, Minute: at, Calls: n})
		}
	}
	slices.SortFunc(out, func(a, b forge.Usage) int {
		return cmp.Or(strings.Compare(a.Pool.String(), b.Pool.String()), cmp.Compare(a.Minute, b.Minute))
	})
	return out
}

// Restore adds what was taken before a restart. The first answer after it says
// the limit again.
func (g *Gate) Restore(kept []forge.Usage) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := range kept {
		g.at(kept[i].Pool).used[kept[i].Minute] += kept[i].Calls
	}
}
