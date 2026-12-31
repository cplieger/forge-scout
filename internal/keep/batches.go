package keep

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// ChangedJobs is the kind of a change of the batches.
const ChangedJobs = "jobs"

// maxBatches is how many of them are kept, the newest.
const maxBatches = 100

// NotSent is the result of a step that was not reached, yet or for good.
const NotSent Result = "not_sent"

// State is how a batch stands.
type State string

// The states. A batch is cancelled when somebody stops it, or when who started it
// may no longer do that, and interrupted when the app stops.
const (
	BatchRunning     State = "running"
	BatchDone        State = "done"
	BatchCancelled   State = "cancelled"
	BatchInterrupted State = "interrupted"
)

// Batch is one press for several things, which are done one after the other.
type Batch struct {
	Began, Ended time.Time
	// Kind is the call that started it, and Verb what it does to each.
	Kind, Verb string
	Who        string
	// Owner is the sign-in or the key that started it.
	Owner string
	State State
	// Reason is why it was cancelled, where no person did that.
	Reason string
	Steps  []Step
	Number int64
}

// StepAt names a step: the number of its batch, and its place there.
type StepAt struct {
	Batch int64
	Place int
}

// Step is one of the things. Once it is sent, how it ended is what its action has.
type Step struct {
	// Kind and Target name it, by the id its list has.
	Kind, Target string
	Result       Result
	Reason       string
	// Repository, Title and URL are known once it was sent.
	Repository, Title, URL string
	// Action is its entry in the action log, or 0 where nothing was sent.
	Action int64
}

// BeginBatch writes that b starts, and gives it its number. No other one runs.
func (s *Store) BeginBatch(ctx context.Context, b *Batch) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		b.State = BatchRunning
		if err := interrupt(ctx, tx, b.Began); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `insert into batches(kind, verb, who, owner, began_at, state, reason) values(?, ?, ?, ?, ?, ?, '') returning id`,
			b.Kind, b.Verb, b.Who, b.Owner, b.Began.UnixMilli(), b.State).Scan(&b.Number); err != nil {
			return err
		}
		for i := range b.Steps {
			b.Steps[i].Result = NotSent
			if err := exec(ctx, tx, `insert into steps(batch, place, kind, target, action, result, reason) values(?, ?, ?, ?, 0, ?, '')`, b.Number, i, b.Steps[i].Kind, b.Steps[i].Target, NotSent); err != nil {
				return err
			}
		}
		from, err := s.actionsFrom(ctx, tx, b.Began)
		return errors.Join(err,
			exec(ctx, tx, `delete from batches where began_at < ? or id <= ?`, from, b.Number-maxBatches),
			changed(ctx, tx, ChangedJobs),
		)
	})
}

// RefuseStep writes why the step at place of b was not sent.
func (s *Store) RefuseStep(ctx context.Context, b *Batch, place int) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			exec(ctx, tx, `update steps set result = 'refused', reason = ? where batch = ? and place = ?`, b.Steps[place].Reason, b.Number, place),
			changed(ctx, tx, ChangedJobs),
		)
	})
}

// EndBatch writes how b ended.
func (s *Store) EndBatch(ctx context.Context, b *Batch) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			exec(ctx, tx, `update batches set ended_at = ?, state = ?, reason = ? where id = ?`, millis(b.Ended), b.State, b.Reason, b.Number),
			changed(ctx, tx, ChangedJobs),
		)
	})
}

// InterruptBatches ends what still stands as running when the app starts.
func (s *Store) InterruptBatches(ctx context.Context, now time.Time) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error { return interrupt(ctx, tx, now) })
}

func interrupt(ctx context.Context, tx *sqlitestore.Tx, now time.Time) error {
	return exec(ctx, tx, `update batches set state = ?, ended_at = ? where state = ?`, BatchInterrupted, now.UnixMilli(), BatchRunning)
}

const batchQuery = `select b.id, b.kind, b.verb, b.who, b.owner, b.began_at, b.ended_at, b.state, b.reason, s.kind, s.target, s.action,
		coalesce(a.result, s.result), coalesce(a.reason, s.reason), iif(` + open + `, coalesce(a.path, ''), ''), iif(` + open + `, coalesce(a.title, ''), ''), iif(` + open + `, coalesce(a.url, ''), '')
	from batches b join steps s on s.batch = b.id left join actions a on a.id = s.action `

// Batches are all that are kept, the newest first. A step on what person does not see says
// only how it went.
func (s *Store) Batches(ctx context.Context, person int64) ([]Batch, error) {
	return s.batches(ctx, batchQuery+`order by b.id desc, s.place`, sql.Named("person", person))
}

// BatchAt is the batch with a number, as person sees it.
func (s *Store) BatchAt(ctx context.Context, person, number int64) (Batch, error) {
	return first(s.batches(ctx, batchQuery+`where b.id = @number order by s.place`, sql.Named("person", person), sql.Named("number", number)))
}

func (s *Store) batches(ctx context.Context, query string, args ...any) (all []Batch, _ error) {
	_, err := read(ctx, s, func(r *sql.Rows) (none struct{}, _ error) {
		var b Batch
		var at Step
		var began int64
		var ended sql.NullInt64
		if err := r.Scan(&b.Number, &b.Kind, &b.Verb, &b.Who, &b.Owner, &began, &ended, &b.State, &b.Reason, &at.Kind, &at.Target, &at.Action,
			&at.Result, &at.Reason, &at.Repository, &at.Title, &at.URL); err != nil {
			return none, err
		}
		if n := len(all); n == 0 || all[n-1].Number != b.Number {
			b.Began, b.Ended = time.UnixMilli(began).UTC(), timeOf(ended)
			all = append(all, b)
		}
		of := &all[len(all)-1]
		of.Steps = append(of.Steps, at)
		return none, nil
	}, query, args...)
	return all, err
}
