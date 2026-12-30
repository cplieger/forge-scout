package act

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/httpwire"
)

// between is the pause after each step: GitHub asks for a second between two changes.
const between = time.Second

var (
	errBusy = errors.New("act: several things are under way already")
	// errStopped is why a batch ends that a person stops.
	errStopped = errors.New("act: a person stopped it")
)

// underWay is the batch that runs, or none.
type underWay struct {
	stop   context.CancelCauseFunc
	number int64
}

// Busy reports a batch that is under way.
func (s *Service) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs.stop != nil
}

// RunBatches does what [Service.start] hands over, one batch after the other, until
// ctx ends.
func (s *Service) RunBatches(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case run := <-s.batches:
			run(ctx)
		}
	}
}

// steps does the step at place of a batch.
type steps func(ctx context.Context, place int) (keep.Action, error)

// start writes b down and has it run for the person or the key behind ctx, as long
// as that has the right to each step.
func (s *Service) start(ctx context.Context, b *keep.Batch, do steps) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs.stop != nil {
		return errBusy
	}
	_, name := s.Caller(ctx)
	b.Began, b.Who, b.Owner = time.Now(), name, httpwire.PrincipalOf(ctx).Credential()
	if err := s.Store.BeginBatch(ctx, b); err != nil {
		return err
	}
	ctx, stop := context.WithCancelCause(context.WithoutCancel(ctx))
	s.runs = underWay{number: b.Number, stop: stop}
	s.batches <- func(app context.Context) {
		defer context.AfterFunc(app, func() { stop(nil) })()
		defer stop(nil)
		s.Logger.Info("act.batch.started", "batch", b.Number, "verb", b.Verb, "steps", len(b.Steps))
		b.State, b.Reason = s.run(ctx, b, do)
		b.Ended = time.Now()
		c := count(b)
		s.Logger.Info("act.batch.ended", "batch", b.Number, "state", b.State, "reason", b.Reason, "done", c.Done+c.Pending, "refused", c.Refused, "unknown", c.Unknown, "not_sent", c.NotSent)
		if err := s.over(ctx, b); err != nil {
			s.Logger.Error("act.batch.unwritten", "batch", b.Number, "error", err)
			for err != nil && pause(app, s.between) {
				err = s.over(ctx, b)
			}
		}
	}
	return nil
}

// over writes how b ended, and lets the next one start.
func (s *Service) over(ctx context.Context, b *keep.Batch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.Store.EndBatch(ctx, b); err != nil {
		return err
	}
	s.runs = underWay{}
	return nil
}

// run does one step after the other, and answers how that ended.
func (s *Service) run(ctx context.Context, b *keep.Batch, do steps) (state keep.State, reason string) {
	// away are the sites that did not answer, each with why: what else is there is not
	// tried.
	away := map[string]error{}
	for i := range b.Steps {
		site, _, _ := strings.Cut(b.Steps[i].Target, ".")
		a, err := keep.Action{}, away[site]
		if err == nil {
			if i > 0 && !pause(ctx, s.between) {
				return halted(ctx)
			}
			a, err = do(context.WithValue(ctx, stepKey{}, &keep.StepAt{Batch: b.Number, Place: i}), i)
		}
		switch {
		case errors.Is(err, errAccessEnded):
			return keep.BatchCancelled, string(codeAccessEnded)
		case errors.Is(err, errAccounts):
			s.Logger.Warn("act.batch.unchecked", "batch", b.Number, "error", err)
			return keep.BatchCancelled, string(httpwire.CodeAccountsUnavailable)
		case a.Number == 0 && ctx.Err() != nil:
			return halted(ctx)
		}
		if e, ok := errors.AsType[*httpwire.Error](err); ok && e.Code == codeSiteUnreachable && e.Reason != busy {
			away[site] = err
		}
		if failed := s.stepEnds(ctx, b, i, &a, err); failed != nil {
			s.Logger.Error("act.batch.unwritten", "batch", b.Number, "error", failed)
			return keep.BatchCancelled, string(httpwire.CodeStoreUnavailable)
		}
	}
	return keep.BatchDone, ""
}

// stepKey is where ctx has the step of a batch that an action is.
type stepKey struct{}

func stepOf(ctx context.Context) *keep.StepAt {
	at, _ := ctx.Value(stepKey{}).(*keep.StepAt)
	return at
}

// pause waits for d, and reports whether the batch goes on.
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
	return ctx.Err() == nil
}

// halted is how a batch stands that ctx ended: a person did, or the app stops.
func halted(ctx context.Context) (state keep.State, reason string) {
	if errors.Is(context.Cause(ctx), errStopped) {
		return keep.BatchCancelled, ""
	}
	return keep.BatchInterrupted, ""
}

// stepEnds keeps how the step at place went. What was sent is in the action log, so
// only why nothing was is written. Its error is the store's.
func (s *Service) stepEnds(ctx context.Context, b *keep.Batch, place int, a *keep.Action, err error) error {
	at := &b.Steps[place]
	at.Action, at.Result, at.Reason = a.Number, a.Result, a.Reason
	if a.Number != 0 {
		return nil
	}
	e, ok := errors.AsType[*httpwire.Error](toldWhy(err))
	if !ok {
		return err
	}
	at.Result, at.Reason = keep.Refused, cmp.Or(e.Reason, string(e.Code))
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return s.Store.RefuseStep(ctx, b, place)
}
