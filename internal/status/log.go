package status

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/cplieger/go/health/v2"
)

const (
	lookEvery = time.Minute
	// saidEvery is how many looks lie between two lines about what still stands. The rules of
	// alerts/logql.yaml have a range of 25 minutes for it.
	saidEvery = 10
)

// Follow writes into the log what begins to be wrong, what has ended, and every ten
// minutes what still stands with how much that is, until ctx ends. The rules of
// alerts/logql.yaml read these lines, as TestTheLogRulesReadWhatIsWritten holds.
func (w *Watch) Follow(ctx context.Context, logger *slog.Logger) error {
	said, err := health.NewConditionLog(Codes, health.ConditionLogOptions{Logger: logger, Detail: Meaning, Repeat: saidEvery * lookEvery})
	if err != nil {
		return err
	}
	var before []health.Condition
	for n := 0; ; n++ {
		if all, _, err := w.Now(ctx); err == nil {
			said.Record(all)
			if n%saidEvery == 0 {
				logger.InfoContext(ctx, "status.look.ended", "problems", count(all, health.LevelProblem), "warnings", count(all, health.LevelWarning))
			}
			same := slices.EqualFunc(all, before, func(a, b health.Condition) bool { return a.Code == b.Code && a.ID == b.ID })
			if changed := w.changed.Load(); !same && changed != nil {
				(*changed)()
			}
			before = all
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(lookEvery):
		}
	}
}

// Meaning is what the code means for a person.
func Meaning(code string) string {
	i := slices.IndexFunc(Codes, func(c health.Code) bool { return c.Name == code })
	if i < 0 {
		return ""
	}
	return Codes[i].Meaning
}

func count(all []health.Condition, level health.Level) (n int) {
	for i := range all {
		if all[i].Level == level {
			n++
		}
	}
	return n
}
