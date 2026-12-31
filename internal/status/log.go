package status

import (
	"context"
	"log/slog"
	"time"

	"github.com/cplieger/go/health/v2"
)

const (
	lookEvery = time.Minute
	// saidEvery is how many looks lie between two lines about what still stands.
	saidEvery = 10
)

// Follow writes into the log what begins to be wrong, what has ended, and every ten
// minutes what still stands with how much that is, until ctx ends. The rules of
// alerts/logql.yaml read these lines, as TestTheLogRulesReadWhatIsWritten holds.
func (w *Watch) Follow(ctx context.Context, logger *slog.Logger) {
	said := map[of]time.Time{}
	for n := 0; ; n++ {
		if all, _, err := w.Now(ctx); err == nil {
			if changed := w.changed.Load(); say(ctx, logger, said, all, n%saidEvery == 0) && changed != nil {
				(*changed)()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(lookEvery):
		}
	}
}

// say tells what of all is not in said yet, or everything with whole, and what of said
// no longer holds. It reports whether anything began or ended.
func say(ctx context.Context, logger *slog.Logger, said map[of]time.Time, all []health.Condition, whole bool) (changed bool) {
	line := func(level slog.Level, at of, active int, since time.Time) {
		logger.Log(ctx, level, "status.condition", "code", at.code, "id", at.id, "active", active, "since", since, "stood", time.Since(since).Round(time.Second).String())
	}
	now, count := map[of]bool{}, map[health.Level]int{}
	for i := range all {
		c := &all[i]
		at := of{c.Code, c.ID}
		now[at] = true
		count[c.Level]++
		_, known := said[at]
		if changed = changed || !known; known && !whole {
			continue
		}
		said[at] = c.Since
		level := slog.LevelWarn
		if c.Level == health.LevelProblem {
			level = slog.LevelError
		}
		line(level, at, 1, c.Since)
	}
	for at, since := range said {
		if !now[at] {
			delete(said, at)
			changed = true
			line(slog.LevelInfo, at, 0, since)
		}
	}
	if whole {
		logger.InfoContext(ctx, "status.look", "problems", count[health.LevelProblem], "warnings", count[health.LevelWarning])
	}
	return changed
}
