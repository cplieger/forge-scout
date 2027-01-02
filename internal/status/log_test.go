package status_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/go/core/lifecycle"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/health/v2/healthtest"
	"github.com/cplieger/go/sqlitestore"
)

func follow(ctx context.Context, t *testing.T, w *status.Watch, logger *slog.Logger) {
	said, err := status.NewLog(logger)
	if err != nil {
		t.Error(err)
		return
	}
	_ = w.Follow(ctx, said, logger)
}

// followed is what a watch writes while each of steps holds for some minutes, one text
// for each line.
func followed(t *testing.T, handler func(*bytes.Buffer) slog.Handler, steps ...func(f *status.Facts) error) (lines []string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		var at atomic.Int32
		w := &status.Watch{Read: func(context.Context) (*status.Facts, error) { f := &status.Facts{}; return f, steps[at.Load()](f) }}
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); follow(ctx, t, w, slog.New(handler(&log))) }()
		time.Sleep(30 * time.Second) // so that each step begins between two looks
		for i := range steps {
			at.Store(int32(i))
			time.Sleep(4 * time.Minute)
			synctest.Wait()
		}
		stop()
		<-done
		lines = strings.Split(strings.TrimSpace(log.String()), "\n")
	})
	return lines
}

// TestWhatIsWrongIsWritten has a file closed for twelve and a half minutes, for some of
// which nobody can look, then a list cut for four, then nothing wrong.
func TestWhatIsWrongIsWritten(t *testing.T) {
	closed := func(f *status.Facts) error {
		f.Closed = map[string]error{"accounts": sqlitestore.ErrDamaged}
		return nil
	}
	cut := func(f *status.Facts) error {
		d := connections.Doc{ID: "home", Token: connections.CredentialSet}
		d.Reading.State = connections.StatePartial
		f.Connections = []connections.Doc{d}
		return nil
	}
	lines := followed(t, func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
		closed, func(*status.Facts) error { return errors.New("no") }, closed, cut, func(*status.Facts) error { return nil })
	got := make([]string, len(lines))
	for i, l := range lines {
		var v struct {
			Level, Msg, Code, ID         string
			Standing, Problems, Warnings int
			Stood                        int `json:"stood_seconds"`
		}
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			t.Fatal(err)
		}
		if got[i] = fmt.Sprint(v.Level, " ", v.Msg, " ", v.Problems, v.Warnings); v.Msg != "status.look.ended" {
			got[i] = fmt.Sprintf("%s %s %s %s %d %ds", v.Level, strings.TrimPrefix(v.Msg, "condition.state."), v.Code, v.ID, v.Standing, v.Stood)
		}
	}
	want := []string{
		"ERROR began store_unreadable accounts 1 0s", "INFO status.look.ended 1 0",
		"ERROR stands store_unreadable accounts 1 600s", "INFO status.look.ended 1 0",
		"WARN began connection_partial home 1 0s", "INFO ended store_unreadable accounts 0 780s",
		"INFO ended connection_partial home 0 240s", "INFO status.look.ended 0 0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the log says\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestALookThatHangsIsSeen has the facts come for a while, and then not at all.
func TestALookThatHangsIsSeen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hangs atomic.Bool
		w := &status.Watch{Read: func(ctx context.Context) (*status.Facts, error) {
			if hangs.Load() {
				<-ctx.Done()
			}
			return &status.Facts{}, ctx.Err()
		}}
		if w.Hangs() {
			t.Error("it hangs before the first look")
		}
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); follow(ctx, t, w, slog.New(slog.DiscardHandler)) }()
		time.Sleep(10*time.Minute + time.Second)
		if w.Hangs() {
			t.Error("it hangs while it looks every minute")
		}
		hangs.Store(true)
		time.Sleep(7 * time.Minute)
		if !w.Hangs() {
			t.Error("nobody sees that it hangs")
		}
		stop()
		<-done
	})
}

// TestTheLogRulesReadWhatIsWritten holds each rule for Loki to the lines of a watch, in both
// forms that the log can have.
func TestTheLogRulesReadWhatIsWritten(t *testing.T) {
	var lines []string
	for _, form := range []slogx.Format{slogx.JSON, slogx.Text} {
		written := followed(t, func(b *bytes.Buffer) slog.Handler {
			h, _, _ := slogx.NewHandler(slogx.Options{Output: b, Format: form})
			return h
		}, func(f *status.Facts) error {
			d := connections.Doc{ID: "home", Token: connections.CredentialSet}
			d.Reading.State = connections.StatePartial
			lost := connections.Doc{ID: "lab", Token: connections.CredentialMissing}
			f.Closed, f.Connections = map[string]error{"accounts": sqlitestore.ErrDamaged}, []connections.Doc{d, lost}
			f.Readings = []poll.Reading{{Connection: "work", Deadline: time.Now().Add(-time.Hour)}}
			return nil
		})
		var log bytes.Buffer
		h, _, _ := slogx.NewHandler(slogx.Options{Output: &log, Format: form})
		slog.New(h).Error("app.names.unchanged", "error", "bad")
		lifecycle.Begin(slog.New(h), "forge-scout", "4.0.0")
		written = append(written, strings.Split(strings.TrimSpace(log.String()), "\n")...)
		for _, rule := range alertrules.Load(t, "../../alerts/logql.yaml") {
			if !slices.ContainsFunc(written, func(line string) bool { return alertrules.Matches(t, "../../alerts/logql.yaml", rule.Alert, line) }) {
				t.Errorf("%s finds no line of a log in form %d", rule.Alert, form)
			}
		}
		lines = append(lines, written...)
	}
	alertrules.CheckLogQL(t, "../../alerts", alertrules.LogQL{
		Lines: lines, Codes: status.Codes, Alternative: true,
		Released: map[string]string{"ForgeScoutDown": "", "ForgeScoutStoreFault": "", "ForgeScoutProblem": "", "ForgeScoutNeedsYou": "", "ForgeScoutErrorLogged": "", "ForgeScoutRestarting": "", "ForgeScoutReadingStalled": "", "ForgeScoutScanDegraded": "ForgeScoutProblem", "ForgeScoutScanStalled": "ForgeScoutReadingStalled"},
	})
}

// TestBothFilesOfRulesReadTheSameCodes holds the rules for Loki to the lists of codes in those
// for a metric store: each finds the lines of the same conditions, in both forms of the log.
func TestBothFilesOfRulesReadTheSameCodes(t *testing.T) {
	const loki = "../../alerts/logql.yaml"
	listed := map[string][]string{}
	for _, r := range alertrules.Load(t, "../../alerts/promql.yaml") {
		if _, list, found := strings.Cut(r.Expr, `code=~"`); found {
			list, _, _ = strings.Cut(list, `"`)
			listed[r.Alert] = strings.Split(list, "|")
		}
	}
	if len(listed) != 3 {
		t.Fatalf("the rules for metrics list %v, want the faults of the store, the problems and the warnings", listed)
	}
	for _, form := range []slogx.Format{slogx.JSON, slogx.Text} {
		for i := range status.Codes {
			c := &status.Codes[i]
			var log bytes.Buffer
			h, _, _ := slogx.NewHandler(slogx.Options{Output: &log, Format: form})
			said, err := health.NewConditionLog(status.Codes, health.ConditionLogOptions{Logger: slog.New(h), Detail: status.Meaning})
			if err != nil {
				t.Fatal(err)
			}
			said.Record([]health.Condition{{Code: c.Name, ID: "home", Level: c.Level}})
			for alert, codes := range listed {
				if finds := alertrules.Matches(t, loki, alert, strings.TrimSpace(log.String())); finds != slices.Contains(codes, c.Name) {
					t.Errorf("%s in form %d: the rule for the log finds it: %t, for metrics: %t", c.Name, form, finds, !finds)
				}
			}
		}
	}
}

// TestEachConditionHasASentence holds the log to say what each code means.
func TestEachConditionHasASentence(t *testing.T) {
	healthtest.CheckDetail(t, status.Codes, status.Meaning)
}

// TestAChangeOfWhatIsWrongIsTold has a file closed for eight minutes, and then nothing
// wrong.
func TestAChangeOfWhatIsWrongIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Bool
		w := &status.Watch{Read: func(context.Context) (*status.Facts, error) {
			if closed.Load() {
				return &status.Facts{Closed: map[string]error{"accounts": sqlitestore.ErrDamaged}}, nil
			}
			return &status.Facts{}, nil
		}}
		var told atomic.Int32
		stop := w.OnChange(func() { told.Add(1) })
		ctx, end := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); follow(ctx, t, w, slog.New(slog.DiscardHandler)) }()
		time.Sleep(30 * time.Second)
		for i, step := range []struct {
			closed bool
			told   int32
		}{{false, 0}, {true, 1}, {true, 1}, {false, 2}, {true, 2}} {
			if closed.Store(step.closed); i == 4 {
				stop()
			}
			time.Sleep(4 * time.Minute)
			synctest.Wait()
			if got := told.Load(); got != step.told {
				t.Errorf("step %d: told %d times, want %d", i, got, step.told)
			}
		}
		end()
		<-done
	})
}
