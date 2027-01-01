package act

import (
	"context"
	"errors"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/sites"
)

const (
	// soon and slow are the first and the longest wait between two looks for the end
	// of a merge.
	soon = 3 * time.Second
	slow = time.Minute
	// shown is how long after a merge whose answer was lost the site has to show it.
	shown = 10 * time.Minute
	// longestWait is how long a site may take that gave a ticket, or that says nothing
	// at all.
	longestWait = 24 * time.Hour
)

// Run looks for the end of each merge that its site finishes later, or whose answer
// was lost, until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	s.looking(ctx, s.follow)
	s.presses.Wait()     // what was sent is written down before the store closes
	s.turn <- struct{}{} // also by a batch
	defer func() { <-s.turn }()
	return s.write(context.WithoutCancel(ctx))
}

// looking calls follow whenever it is time for a look, until ctx ends.
func (s *Service) looking(ctx context.Context, follow func(ctx context.Context, now time.Time) (left int, _ error)) {
	wait, look := soon, time.NewTimer(0)
	defer look.Stop()
	at := time.Now() // of the next look, or zero for none
	next := func(d time.Duration) { at = time.Now().Add(d); look.Reset(d) }
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.sent:
			// A new one brings the next look forward and never puts it off.
			wait = soon
			if at.IsZero() || time.Until(at) > soon {
				next(soon)
			}
			continue
		case <-look.C:
		}
		left, err := follow(ctx, time.Now())
		if err != nil && ctx.Err() == nil {
			s.Logger.Warn("act.follow.failed", "error", err)
		}
		at = time.Time{}
		if left > 0 || err != nil {
			wait = min(2*wait, slow)
			next(wait)
		}
	}
}

// follow writes the ends that are not yet, looks once at each merge, and answers how
// many have not ended. It holds the turn only while it reads which those are, so that none of them is just being sent, and
// no press waits for a slow site.
func (s *Service) follow(ctx context.Context, now time.Time) (left int, _ error) {
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	err := s.write(ctx)
	all, failed := s.Store.Followed(ctx)
	<-s.turn
	err = errors.Join(err, failed)
	for i := range all {
		ended, failed := s.look(ctx, &all[i], now)
		if !ended {
			left++
		}
		err = errors.Join(err, failed)
	}
	return left, err
}

// look asks the site of a how it ended, and writes that.
func (s *Service) look(ctx context.Context, a *keep.Action, now time.Time) (ended bool, _ error) {
	ctx, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	by, err := s.Store.ConnectionAt(ctx, a.Connection)
	if err != nil && !errors.Is(err, keep.ErrNoConnection) {
		return false, err
	}
	if err != nil || by.Site != a.Site || by.Web != a.Web || by.Created.After(a.Began) { // one made since can be another account
		return true, s.ends(ctx, a, now, keep.Unknown, "connection_gone")
	}
	answer, reader, err := s.merged(ctx, a, &by)
	if reader != nil {
		defer reader.Client().Close()
	}
	if answer.Waits {
		return s.waits(ctx, a, now, answer.Ticket, err)
	}
	how, why := keep.Done, answer.Note
	if err != nil {
		how, why = keep.Refused, sites.Reason(err)
	}
	return true, errors.Join(s.ends(ctx, a, now, how, why), s.reread(ctx, &by, reader, &a.Target))
}

// waits keeps what is known of a that has not ended, or gives it up: ten minutes
// after a site that says nothing of it, a day after one that gave a ticket or that
// did not answer at all.
func (s *Service) waits(ctx context.Context, a *keep.Action, now time.Time, ticket string, unanswered error) (ended bool, _ error) {
	most := shown
	if a.Ticket != "" || unanswered != nil {
		most = longestWait
	}
	if unanswered != nil {
		s.Logger.Debug("act.follow.unanswered", "action", a.Number, "error", unanswered)
	}
	switch {
	case now.Sub(a.Began) >= most:
		return true, s.ends(ctx, a, now, keep.Unknown, "not_shown")
	case ticket == a.Ticket:
		return false, nil
	}
	a.Ticket = ticket
	return false, s.Store.End(ctx, a)
}

func (s *Service) merged(ctx context.Context, a *keep.Action, by *keep.Connection) (sites.Merging, *sites.Reader, error) {
	still := sites.Merging{Waits: true, Ticket: a.Ticket}
	client, err := s.OpenReading(ctx, by)
	if err != nil {
		return still, nil, err
	}
	reader, err := sites.NewReader(ctx, client)
	if err != nil {
		client.Close()
		return still, nil, err
	}
	how := reader.Merged
	if a.ByQueue {
		how = func(ctx context.Context, repo *forge.Repo, number int, ticket string, whenGreen bool) (sites.Merging, error) {
			return mergequeue.Merged(ctx, reader, repo, number, ticket, whenGreen)
		}
	}
	answer, err := how(ctx, &a.Repo, int(a.ID), a.Ticket, a.What == armName)
	return answer, reader, err
}

func (s *Service) ends(ctx context.Context, a *keep.Action, now time.Time, how keep.Result, reason string) error {
	a.Result, a.Reason, a.Ended, a.Ticket = how, reason, now, ""
	return s.Store.End(ctx, a)
}
