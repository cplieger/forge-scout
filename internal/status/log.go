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

// NewLog is the log of the conditions, which also says what of them turns /healthz red.
func NewLog(logger *slog.Logger) (*health.ConditionLog, error) {
	return health.NewConditionLog(Codes, health.ConditionLogOptions{Logger: logger, Detail: Meaning, Repeat: saidEvery * lookEvery})
}

// Tell tells said what is wrong now, and answers it, or false where nobody can tell.
func (w *Watch) Tell(ctx context.Context, said *health.ConditionLog) (wrong []health.Condition, ok bool) {
	wrong, _, err := w.Now(ctx)
	w.looked.Store(time.Now().Unix())
	if err != nil {
		return nil, false
	}
	said.Record(wrong)
	return wrong, true
}

// Hangs reports that no look has ended for a while. What the last one saw is old then.
func (w *Watch) Hangs() bool {
	at := w.looked.Load()
	return at != 0 && time.Since(time.Unix(at, 0)) > 5*lookEvery
}

// Follow tells said what is wrong, and writes every ten minutes how much that is, until ctx
// ends. So the log has what begins to be wrong, what has ended, and every ten minutes what
// still stands. The rules of alerts/logql.yaml read these lines, as
// TestTheLogRulesReadWhatIsWritten holds.
func (w *Watch) Follow(ctx context.Context, said *health.ConditionLog, logger *slog.Logger) error {
	var before []health.Condition
	for n := 0; ; n++ {
		if all, ok := w.Tell(ctx, said); ok {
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
