// Package act does at a site what a person presses: it closes, labels and runs
// again, one thing after the other, writes each into the action log before it is
// sent, and reads the result back.
package act

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/modules/workflows"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/httpwire"
)

const (
	// longest is what one action may take, with the reading after it.
	longest = 2 * time.Minute
	// answered is how long whoever presses waits for their answer: a proxy before forge-scout
	// gives up after a minute.
	answered = 45 * time.Second
	// busy is the reason of what was not tried, since an earlier action took so long.
	busy = "busy"
)

// Service does the actions. Every field is required.
type Service struct {
	Store *keep.Store
	// Open opens a client of a connection that may write.
	Open func(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error)
	// OpenReading opens one that reads by itself, within what an hour leaves for that.
	OpenReading func(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error)
	// Ready is why neither can open one, without asking the site, or nil.
	Ready func(c *keep.Connection) error
	// Rounds judge anew what waits, and read again what an action changed.
	Rounds *poll.Rounds
	// Caller is the person behind a request, or whose key it carries, and their name.
	Caller func(ctx context.Context) (id int64, name string)
	// May reports whether who is behind a request, or was when it came, has a right
	// now.
	May    func(ctx context.Context, right string) (bool, error)
	Logger *slog.Logger
	// turn is held by the action under way.
	turn chan struct{}
	// sent says that a merge waits for its end.
	sent chan struct{}
	// batches hands over the one that starts, and mu guards runs, the one under way.
	batches chan func(ctx context.Context)
	runs    underWay
	// unwritten are the actions that ended while the store took nothing. Whoever holds
	// the turn has them.
	unwritten []keep.Action
	// between and answered are as the constants, and after is time's, but in a test.
	between, answered time.Duration
	after             func(time.Duration) <-chan time.Time
	// presses are those under way, also when nobody waits for them any more.
	presses sync.WaitGroup
	mu      sync.Mutex
}

// New is a service with the turn free, after it has ended what was under way when
// the app stopped.
func New(ctx context.Context, s *Service) *Service {
	s.turn, s.sent, s.batches, s.between = make(chan struct{}, 1), make(chan struct{}, 1), make(chan func(context.Context), 1), between
	s.answered, s.after = answered, time.After
	if err := errors.Join(s.Store.Interrupted(ctx), s.Store.InterruptBatches(ctx, time.Now())); err != nil {
		s.Logger.Warn("act.log.unwritten", "error", err)
	}
	return s
}

// job is one action: on what, through which connection, and how.
type job struct {
	send func(ctx context.Context, r *sites.Reader) (sites.Merging, error)
	// begun hears of the action once it is written down and before it is sent.
	begun func(keep.Action)
	by    keep.Connection
	keep.Action
}

// Why nothing is done for somebody who was let in when the request came.
var (
	errAccessEnded = errors.New("act: who asked for it may no longer do that")
	errAccounts    = errors.New("act: the accounts cannot be read")
)

// rightTo is the right that what asks for.
func rightTo(what string) string {
	switch what {
	case mergeName, armName, cancelName:
		return accounts.RightMerge
	}
	return accounts.RightTriage
}

// do has a press done, and answers how it ended. Where its site takes longer than somebody waits
// for an answer, that is how it stands now, and the log says later how it ended. A step of a
// batch has nobody who waits.
func (s *Service) do(ctx context.Context, what string, find func(ctx context.Context) (*job, error)) (keep.Action, error) {
	if stepOf(ctx) != nil {
		return s.inTurn(ctx, longest, what, find, func(keep.Action) {})
	}
	type end struct {
		err error
		keep.Action
	}
	begun, ended := make(chan keep.Action, 1), make(chan end, 1)
	s.presses.Go(func() {
		defer func() { // as the API does it for what runs in its handler
			if v := recover(); v != nil {
				s.Logger.LogAttrs(ctx, slog.LevelError, "act.action.crashed", slogx.PanicAttrs(v)...)
				ended <- end{err: errors.New("act: a press crashed")}
			}
		}()
		a, err := s.inTurn(ctx, s.answered, what, find, func(a keep.Action) { begun <- a })
		ended <- end{err, a}
	})
	select {
	case e := <-ended:
		return e.Action, e.err
	case <-ctx.Done(): // nobody waits any more
		return keep.Action{}, ctx.Err()
	case <-s.after(s.answered):
	}
	select {
	case e := <-ended: // what was not sent by now ends unsent
		return e.Action, e.err
	case <-ctx.Done():
		return keep.Action{}, ctx.Err()
	case a := <-begun:
		return a, nil
	}
}

// inTurn finds what to do once nothing else is under way, so that a second press finds
// what the first one left, and does it. Until it is sent it ends with ctx, and after unsent.
func (s *Service) inTurn(ctx context.Context, unsent time.Duration, what string, find func(ctx context.Context) (*job, error), begun func(keep.Action)) (keep.Action, error) {
	asked := ctx
	ctx, cancel := context.WithTimeout(ctx, unsent)
	defer cancel()
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		if err := asked.Err(); err != nil {
			return keep.Action{}, err
		}
		return keep.Action{}, &httpwire.Error{Code: codeSiteUnreachable, Reason: busy, Message: "an earlier action still runs"}
	}
	if err := s.write(ctx); err != nil {
		return keep.Action{}, err // before anything calls these ends unknown
	}
	if err := s.Store.Interrupted(ctx); err != nil {
		return keep.Action{}, err
	}
	j, err := find(ctx)
	if err != nil {
		return keep.Action{}, err
	}
	j.What, j.begun = what, begun
	return s.send(ctx, j)
}

// write writes the ends the store did not take.
func (s *Service) write(ctx context.Context) error {
	for len(s.unwritten) > 0 {
		if err := s.Store.End(ctx, &s.unwritten[0]); err != nil {
			return err
		}
		s.unwritten = s.unwritten[1:]
	}
	return nil
}

// still says why who asked for what may not do it any more: the sign-in or the key
// has ended since.
func (s *Service) still(ctx context.Context, what string) error {
	switch may, err := s.May(ctx, rightTo(what)); {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return fmt.Errorf("%w: %w", errAccounts, err)
	case !may:
		return errAccessEnded
	}
	return nil
}

// send does j, writes its entry before and after, and reads what it changed. What
// was sent is seen to its end, also when nobody waits for it any more.
func (s *Service) send(ctx context.Context, j *job) (keep.Action, error) {
	by := &j.by
	_, name := s.Caller(ctx)
	j.Connection, j.Web, j.Who, j.Began, j.Result, j.Step = by.Key, by.Web, name, time.Now(), keep.Pending, stepOf(ctx)
	client, err := s.Open(ctx, by)
	if err != nil {
		return j.Action, refusal(err)
	}
	defer client.Close()
	reader, err := sites.NewReader(ctx, client)
	if err != nil {
		return j.Action, refusal(err)
	}
	// The site has taken its time to say who the account is.
	if ended := s.still(ctx, j.What); ended != nil {
		return j.Action, ended
	}
	err = s.Store.Begin(ctx, &j.Action)
	if err != nil {
		return j.Action, err
	}
	j.begun(j.Action)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), longest)
	defer cancel()
	answer, err := j.send(ctx, reader)
	failed := refusal(err)
	j.Ended, j.Result, j.Reason = time.Now(), keep.Done, answer.Note
	switch {
	case failed != nil && failed.Code == httpwire.CodeOutcomeUnknown:
		j.Result = keep.Unknown
	case failed != nil:
		j.Result, j.Reason = keep.Refused, failed.Reason
	case answer.Waits:
		j.Ended, j.Result, j.Ticket = time.Time{}, keep.Pending, answer.Ticket
	}
	written := s.end(ctx, &j.Action)
	if !written {
		s.unwritten = append(s.unwritten, j.Action)
	}
	if !written || j.Result == keep.Pending {
		select {
		case s.sent <- struct{}{}:
		default:
		}
	}
	// It has been done, so a reading that fails is no failure of it.
	if err := s.reread(ctx, by, reader, &j.Target); err != nil {
		s.Logger.Warn("act.target.unread", "action", j.Number, "error", err)
	}
	if failed != nil {
		return j.Action, failed
	}
	return j.Action, nil
}

// reread reads back what an action of by changed. Where that account has never seen it,
// one that does reads it.
func (s *Service) reread(ctx context.Context, by *keep.Connection, reader *sites.Reader, t *keep.Target) error {
	var item *forge.Address
	if kind := forge.Kind(t.Kind); kind == forge.KindPullRequest || kind == forge.KindIssue {
		item = &forge.Address{Repo: t.Repo.Ref, Kind: kind, Number: int(t.ID)}
	}
	seer, err := s.Store.Seer(ctx, by, t.Repo.ForgeID, item)
	switch {
	case errors.Is(err, keep.ErrNoActor), err == nil && seer.ID == by.ID:
		return s.Rounds.Reread(ctx, by, reader, t)
	case err != nil:
		return err
	}
	client, err := s.OpenReading(ctx, &seer)
	if err != nil {
		return err
	}
	defer client.Close()
	if reader, err = sites.NewReader(ctx, client); err != nil {
		return err
	}
	return s.Rounds.Reread(ctx, &seer, reader, t)
}

// end writes how a ended, whatever time its site took, and reports whether it did.
// The person hears it also where it cannot be written.
func (s *Service) end(ctx context.Context, a *keep.Action) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.Store.End(ctx, a); err != nil {
		s.Logger.Error("act.log.unwritten", "action", a.Number, "result", a.Result, "error", err)
		return false
	}
	return true
}

// refusal is why a site did not do it, or that nobody knows whether it did.
func refusal(err error) *httpwire.Error {
	if err == nil {
		return nil
	}
	e := &httpwire.Error{Code: codeSiteUnreachable, Reason: sites.Reason(err), Message: httpclient.Describe(err)}
	fe, ok := errors.AsType[*forgeapi.Error](err)
	away := []forgeapi.ErrorKind{forgeapi.KindTransient, forgeapi.KindRateLimited, forgeapi.KindDeferred}
	switch {
	case errors.Is(err, sites.ErrPartly):
		e.Code, e.Reason, e.Message = httpwire.CodeOutcomeUnknown, "", "the site did a part of it"
	case !ok:
	case fe.Code == forgeapi.CodeOutcomeUnknown:
		e.Code, e.Reason, e.Message = httpwire.CodeOutcomeUnknown, "", "the site may have done it"
	case slices.Contains(away, fe.Kind) || fe.Kind == forgeapi.KindUpstream && fe.Status >= 500:
		e.RetryAfter = fe.RetryAfter
	default:
		e.Code = codeSiteRefused
	}
	return e
}

// at is an id in its parts: the site, its repository and the number there. The
// repository can hold dots.
func at(id string) (site int64, repository string, number int64, err error) {
	first, last := strings.IndexByte(id, '.'), strings.LastIndexByte(id, '.')
	if first < 1 || last <= first {
		return 0, "", 0, keep.ErrNoTarget
	}
	site, err1 := strconv.ParseInt(id[:first], 10, 64)
	number, err2 := strconv.ParseInt(id[last+1:], 10, 64)
	repository = id[first+1 : last]
	// 0 is no repository: it stands for each whose number is not known.
	if err1 != nil || err2 != nil || number < 1 || repository == "0" {
		return 0, "", 0, keep.ErrNoTarget
	}
	return site, repository, number, nil
}

// onItem is an action on an open item, of which says has what it was given.
func (s *Service) onItem(ctx context.Context, what string, kind forge.Kind, id string, says keep.Action, send func(ctx context.Context, r *sites.Reader, it *forge.Item) (sites.Merging, error)) (keep.Action, error) {
	return s.do(ctx, what, func(ctx context.Context) (*job, error) {
		site, repository, number, err := at(id)
		if err != nil {
			return nil, err
		}
		person, _ := s.Caller(ctx)
		it, alone, err := s.Store.ItemAt(ctx, person, site, repository, kind, number)
		if err != nil {
			return nil, err
		}
		if alone {
			says.Person = person
		}
		repo := repoOf(&it)
		by, err := s.actor(ctx, site, &repo, new(it.Address()), strings.HasSuffix(what, ".close"))
		if err != nil {
			return nil, err
		}
		return &job{
			by: by, send: func(ctx context.Context, r *sites.Reader) (sites.Merging, error) { return send(ctx, r, &it) },
			Detail: says.Detail, ByQueue: says.ByQueue, Person: says.Person, Site: site, Repo: repoOf(&it), Kind: string(kind), ID: number, Title: it.Title, URL: it.URL,
		}, nil
	})
}

// actor is the account that acts for who asks. One of theirs that has never seen the
// repository is asked first whether it may push there: where it may not, everybody's does,
// unless the item's author may do it too and it is theirs.
func (s *Service) actor(ctx context.Context, site int64, repo *forge.Repo, item *forge.Address, author bool) (keep.Connection, error) {
	person, _ := s.Caller(ctx)
	by, err := s.Store.Actor(ctx, person, site, repo.ForgeID, item)
	if err != nil {
		return by, err
	}
	other, err := s.Store.StandIn(ctx, &by, repo.ForgeID, item, author)
	if errors.Is(err, keep.ErrNoActor) {
		return by, nil
	}
	if err != nil {
		return by, err
	}
	pushes := false
	if err = s.ask(ctx, &by, func(ctx context.Context, r *sites.Reader) (err error) {
		pushes, err = r.Pushes(ctx, repo)
		return err
	}); err != nil || pushes {
		return by, nil //nolint:nilerr // a site that does not answer says so to the action
	}
	return other, nil
}

func repoOf(it *forge.Item) forge.Repo {
	return forge.Repo{ForgeID: it.RepoID, Ref: it.RepoRef, Path: it.Repo}
}

func (s *Service) close(ctx context.Context, what string, kind forge.Kind, id string) (keep.Action, error) {
	return s.onItem(ctx, what, kind, id, keep.Action{}, func(ctx context.Context, r *sites.Reader, it *forge.Item) (sites.Merging, error) {
		return sites.Merging{}, r.Close(ctx, new(repoOf(it)), kind, it.Number)
	})
}

// reopen opens what forge-scout closed: an item that is not open is in the action
// log alone.
func (s *Service) reopen(ctx context.Context, what string, kind forge.Kind, id string) (keep.Action, error) {
	return s.do(ctx, what, func(ctx context.Context) (*job, error) {
		was, by, err := s.closed(ctx, kind, id)
		if err != nil {
			return nil, err
		}
		if person, _ := s.Caller(ctx); by.Person != person {
			// Who opens it does so by themselves, where they have an account for it.
			switch own, failed := s.actor(ctx, by.Site, &was.Repo, nil, false); {
			case failed == nil:
				by = own
			case !by.Shared:
				return nil, failed
			}
		}
		return &job{
			by: by, Target: was.Target, Person: was.Person,
			send: func(ctx context.Context, r *sites.Reader) (sites.Merging, error) {
				return sites.Merging{}, r.Reopen(ctx, &was.Repo, kind, int(was.ID))
			},
		}, nil
	})
}

// closed is what closed the item with id last, and the connection that did.
func (s *Service) closed(ctx context.Context, kind forge.Kind, id string) (was keep.Action, by keep.Connection, _ error) {
	site, repository, number, err := at(id)
	if err != nil {
		return was, by, err
	}
	person, _ := s.Caller(ctx)
	if was, err = s.Store.ClosedAt(ctx, person, site, repository, kind, number); err != nil {
		return was, by, err
	}
	by, err = s.Store.ConnectionAt(ctx, was.Connection)
	if err == nil && (by.Site != site || by.Web != was.Web) {
		// The name or the site has another address by now, where the same number is
		// something else.
		err = keep.ErrNoTarget
	}
	return was, by, err
}

func (s *Service) label(ctx context.Context, what string, kind forge.Kind, id string, add, remove []string) (keep.Action, error) {
	detail := make([]string, 0, len(add)+len(remove))
	for _, l := range add {
		detail = append(detail, "+"+l)
	}
	for _, l := range remove {
		detail = append(detail, "-"+l)
	}
	return s.onItem(ctx, what, kind, id, keep.Action{Detail: string(view.Cut(strings.Join(detail, " ")))}, func(ctx context.Context, r *sites.Reader, it *forge.Item) (sites.Merging, error) {
		return sites.Merging{}, r.Label(ctx, new(repoOf(it)), kind, it.Number, add, remove)
	})
}

// rerunChecks runs the failed checks of the commit head again, and nothing where
// the pull request has another one by now.
func (s *Service) rerunChecks(ctx context.Context, what, id, head string) (keep.Action, error) {
	site, _, _, err := at(id)
	if err != nil {
		return keep.Action{}, err
	}
	return s.onItem(ctx, what, forge.KindPullRequest, id, keep.Action{Detail: head}, func(ctx context.Context, r *sites.Reader, it *forge.Item) (sites.Merging, error) {
		failed, err := s.Store.FailedRuns(ctx, site, it.RepoID, head)
		if err != nil {
			return sites.Merging{}, err
		}
		return sites.Merging{}, r.RerunChecks(ctx, new(repoOf(it)), it.Number, head, failed)
	})
}

// merge merges a pull request as the person saw it, now or once its checks pass.
func (s *Service) merge(ctx context.Context, what, id string, m *sites.Merge) (keep.Action, error) {
	detail := []string{m.Head, "into", m.Target}
	if m.Method != "" {
		detail = append(detail, "by", m.Method)
	}
	if m.LaterCommits {
		detail = append(detail, "with later commits")
	}
	if m.ByQueue {
		detail = append(detail, "through the queue")
	}
	return s.onItem(ctx, what, forge.KindPullRequest, id, keep.Action{Detail: string(view.Cut(strings.Join(detail, " "))), ByQueue: m.ByQueue}, func(ctx context.Context, r *sites.Reader, it *forge.Item) (sites.Merging, error) {
		if m.ByQueue {
			return mergequeue.Merge(ctx, r, it, m)
		}
		return r.Merge(ctx, it, m)
	})
}

func (s *Service) cancelMerge(ctx context.Context, what, id, head, target string) (keep.Action, error) {
	return s.onItem(ctx, what, forge.KindPullRequest, id, keep.Action{Detail: string(view.Cut(head + " into " + target))}, func(ctx context.Context, r *sites.Reader, it *forge.Item) (sites.Merging, error) {
		return sites.Merging{}, mergequeue.CancelMerge(ctx, r, it, head, target, r.CancelMerge(ctx, it, head, target))
	})
}

func (s *Service) rerunRun(ctx context.Context, what, id string) (keep.Action, error) {
	return s.onRepository(ctx, what, id, s.Store.RunAt, func(ctx context.Context, r *sites.Reader, t *keep.Target) error {
		return r.RerunRun(ctx, &t.Repo, t.ID)
	})
}

func (s *Service) enable(ctx context.Context, what, id string) (keep.Action, error) {
	return s.onRepository(ctx, what, id, s.Store.WorkflowAt, func(ctx context.Context, r *sites.Reader, t *keep.Target) error {
		return workflows.Enable(ctx, r, &t.Repo, t.ID)
	})
}

// onRepository is an action on a run or a workflow, which find finds.
func (s *Service) onRepository(ctx context.Context, what, id string, find func(ctx context.Context, site, repository, id int64) (keep.Target, error),
	send func(ctx context.Context, r *sites.Reader, t *keep.Target) error,
) (keep.Action, error) {
	return s.do(ctx, what, func(ctx context.Context) (*job, error) {
		site, repository, number, err := at(id)
		if err != nil {
			return nil, err
		}
		of, err := strconv.ParseInt(repository, 10, 64)
		if err != nil {
			return nil, keep.ErrNoTarget
		}
		t, err := find(ctx, site, of, number)
		if err != nil {
			return nil, err
		}
		by, err := s.actor(ctx, site, &t.Repo, nil, false)
		if err != nil {
			return nil, err
		}
		return &job{
			by: by, Target: t,
			send: func(ctx context.Context, r *sites.Reader) (sites.Merging, error) {
				return sites.Merging{}, send(ctx, r, &t)
			},
		}, nil
	})
}
