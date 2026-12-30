package act

import (
	"cmp"
	"context"
	"errors"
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

// start writes b down and has it run for the person or the key behind ctx, as long
// as that has the right.
func (s *Service) start(ctx context.Context, b *keep.Batch, right string, step func(ctx context.Context, place int) (keep.Action, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs.stop != nil {
		return errBusy
	}
	b.Began, b.Who, b.Owner = time.Now(), s.Who(ctx), httpwire.PrincipalOf(ctx).Credential()
	if err := s.Store.BeginBatch(ctx, b); err != nil {
		return err
	}
	ctx, stop := context.WithCancelCause(context.WithoutCancel(ctx))
	s.runs = underWay{number: b.Number, stop: stop}
	s.batches <- func(app context.Context) {
		defer context.AfterFunc(app, func() { stop(nil) })()
		defer stop(nil)
		s.over(ctx, b, right, step)
	}
	return nil
}

// over does the steps of b until none is left or something ends it, and writes how
// that was.
func (s *Service) over(ctx context.Context, b *keep.Batch, right string, step func(ctx context.Context, place int) (keep.Action, error)) {
	s.Logger.Info("act.batch.started", "batch", b.Number, "verb", b.Verb, "steps", len(b.Steps))
	b.State, b.Reason = s.steps(ctx, b, right, step)
	b.Ended = time.Now()
	// Who reads the end can start the next one at once.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs = underWay{}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.Store.EndBatch(ctx, b); err != nil {
		s.Logger.Error("act.batch.unwritten", "batch", b.Number, "error", err)
	}
	c := count(b)
	s.Logger.Info("act.batch.ended", "batch", b.Number, "state", b.State, "reason", b.Reason, "done", c.Done+c.Pending, "refused", c.Refused, "unknown", c.Unknown, "not_sent", c.NotSent)
}

// steps does one after the other, and answers how that ended.
func (s *Service) steps(ctx context.Context, b *keep.Batch, right string, step func(ctx context.Context, place int) (keep.Action, error)) (state keep.State, reason string) {
	for i := range b.Steps {
		if i > 0 && !pause(ctx, s.between) {
			return halted(ctx)
		}
		switch may, err := s.May(ctx, right); {
		case ctx.Err() != nil:
			return halted(ctx)
		case err != nil:
			s.Logger.Warn("act.batch.unchecked", "batch", b.Number, "error", err)
			return keep.BatchCancelled, string(httpwire.CodeAccountsUnavailable)
		case !may:
			return keep.BatchCancelled, "access_ended"
		}
		a, err := step(ctx, i)
		if a.Number == 0 && ctx.Err() != nil {
			// It waited for its turn, and nothing was sent.
			return halted(ctx)
		}
		if failed := s.stepEnds(ctx, b, i, &a, err); failed != nil {
			s.Logger.Error("act.batch.unwritten", "batch", b.Number, "error", failed)
			return keep.BatchCancelled, string(httpwire.CodeStoreUnavailable)
		}
	}
	return keep.BatchDone, ""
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

// stepEnds writes how the step at place went: what its action came to, or why
// nothing was sent. Its error is the store's.
func (s *Service) stepEnds(ctx context.Context, b *keep.Batch, place int, a *keep.Action, err error) error {
	at := &b.Steps[place]
	at.Action, at.Result, at.Reason = a.Number, a.Result, a.Reason
	if a.Number == 0 {
		e, ok := errors.AsType[*httpwire.Error](toldWhy(err))
		if !ok {
			return err
		}
		at.Result, at.Reason = keep.Refused, cmp.Or(e.Reason, string(e.Code))
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return s.Store.EndStep(ctx, b, place)
}
