package poll

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/sqlitestore"
)

const (
	// wholeEvery is how often a round reads everything. The others look for what
	// changed.
	wholeEvery = 15 * time.Minute
	day        = 24 * time.Hour
	// Longest is what one round may take.
	Longest = 30 * time.Minute
	// storeWait is how long after a failed read of the store it is tried again.
	storeWait = time.Minute
)

// Config is what Rounds stands on. Every field but the last is required.
type Config struct {
	Store *keep.Store
	// Open opens the client of a connection, which reads and never writes.
	Open func(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error)
	// Modules are what the client's site has beside items and runs.
	Modules func(c *forgeapi.Client) Modules
	Gate    *half.Gate
	Logger  *slog.Logger
	// Choices are those of this moment.
	Choices func() Choices
	// Read is told of a site after each round that read it, once everything there was
	// read; nil for nobody.
	Read func(ctx context.Context, site int64)
}

// Rounds reads every connection again and again, each in its own time.
type Rounds struct {
	readers map[int64]*reader
	// asked is when a refresh of each connection was asked for last, of all
	// under 0.
	asked map[int64]time.Time
	// moved tells the open pages that the list of the connections has changed: how a
	// reading stands is in no table. nil while there is no API.
	moved atomic.Pointer[func(list string, persons ...string)]
	c     Config
	mu    sync.Mutex
}

// NewRounds makes the rounds of c, which Run runs.
func NewRounds(c *Config) *Rounds {
	return &Rounds{c: *c, readers: map[int64]*reader{}, asked: map[int64]time.Time{}}
}

// Run reads until ctx ends. It follows the stored connections: a new one is read
// at once, a changed one from the start, and one that is gone no more.
func (r *Rounds) Run(ctx context.Context) error {
	if used, err := r.c.Store.Usage(ctx); err != nil {
		r.c.Logger.Warn("poll.usage.unread", "error", err)
	} else {
		r.c.Gate.Restore(used)
	}
	changed := make(chan struct{}, 1)
	stop := r.c.Store.DB().OnSaved(func(all []sqlitestore.Change) {
		if slices.ContainsFunc(all, func(c sqlitestore.Change) bool { return c.Kind == keep.ChangedConnections }) {
			signal(changed)
		}
	})
	defer r.follow(ctx, nil)
	defer stop()
	for {
		var again <-chan time.Time
		if all, err := r.c.Store.Connections(ctx); err != nil {
			r.c.Logger.Warn("poll.connections.unread", "error", err)
			again = time.After(storeWait)
		} else {
			r.follow(ctx, all)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		case <-again:
		}
	}
}

// signal wakes whoever waits for c, once for all signals until then.
func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// follow makes the readers those of all. It waits for each that ends, so that no
// connection is ever read twice at a time.
func (r *Rounds) follow(ctx context.Context, all []keep.Connection) {
	var over []*reader
	r.mu.Lock()
	for id, d := range r.readers {
		if !slices.ContainsFunc(all, func(c keep.Connection) bool { return c.ID == id && readAlike(&c, &d.at) }) {
			d.cancel()
			over = append(over, d)
			delete(r.readers, id)
		}
	}
	r.mu.Unlock()
	for _, d := range over {
		<-d.done
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range all {
		if d := r.readers[all[i].ID]; d != nil {
			// A reading that has stopped, or is about to, tries again.
			if d.revision != all[i].Revision {
				signal(d.wake)
			}
			d.revision = all[i].Revision
			continue
		}
		reading, cancel := context.WithCancel(ctx)
		d := &reader{r: r, at: all[i], revision: all[i].Revision, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
		r.readers[all[i].ID] = d
		go d.run(reading)
	}
}

// readAlike reports that nothing changed that a reading depends on.
func readAlike(a, b *keep.Connection) bool {
	return a.Binding == b.Binding && a.Web == b.Web && a.API == b.API && a.Home == b.Home && slices.Equal(a.Owners, b.Owners)
}

// StoreFailed is the reason of a round that ended since the store took or gave nothing,
// whatever its site does.
const StoreFailed = "store_unavailable"

// Standing is how the reading of a connection stands.
type Standing struct {
	// Read is when the last round ended that read something, Whole when the last
	// one did that read everything to its end.
	Read, Whole time.Time
	// Since is from when on there is trouble of this kind.
	Since time.Time
	// Next is when the next round begins, zero where none does by itself.
	Next time.Time
	// Trouble is why the last round read nothing, in one word.
	Trouble string
	// Cut is how many lists the last round that asked for all did not read to their
	// end, or a later one.
	Cut int
	// Empty are the owners that had no repository then: a name can be mistyped, or their
	// repositories are hidden from the account.
	Empty []string
	// Budget is what the site said last of what it allows the account.
	Budget forgeapi.BudgetState
	// cutWhole is that number of the last round that asked for all.
	cutWhole int
}

// Reading is when a connection was read last, and by when the round under way or the
// next one has ended, zero where none comes by itself.
type Reading struct {
	Last, Deadline time.Time
	// Budget is what the site said last of what it allows the account.
	Budget     forgeapi.BudgetState
	Connection string
	// Took is how long the last reading of everything took, 0 before the first.
	Took time.Duration
}

// Readings are those of all connections, by name.
func (r *Rounds) Readings() []Reading {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := make([]Reading, 0, len(r.readers))
	for _, d := range r.readers {
		d.mu.Lock()
		v := Reading{Connection: d.at.Key, Last: d.standing.Read, Took: d.took}
		if d.client != nil {
			v.Budget = d.client.BudgetState()
		}
		if at := cmp.Or(d.began, d.standing.Next); !at.IsZero() {
			v.Deadline = at.Add(Longest)
		}
		d.mu.Unlock()
		all = append(all, v)
	}
	slices.SortFunc(all, func(a, b Reading) int { return cmp.Compare(a.Connection, b.Connection) })
	return all
}

// Standing is how the reading of the connection stands, and false before its
// first round began.
func (r *Rounds) Standing(connection int64) (Standing, bool) {
	r.mu.Lock()
	d := r.readers[connection]
	r.mu.Unlock()
	if d == nil {
		return Standing{}, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.standing
	if d.client != nil {
		s.Budget = d.client.BudgetState()
	}
	return s, true
}

// Offers are what the site of the connection has, and false until it has said so.
func (r *Rounds) Offers(connection int64) (map[forge.Feature]forge.Offer, bool) {
	r.mu.Lock()
	d := r.readers[connection]
	r.mu.Unlock()
	if d == nil {
		return nil, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.offers, d.offers != nil
}

// Stuck reports a round that goes on although its time is long over.
func (r *Rounds) Stuck() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for d := range maps.Values(r.readers) {
		d.mu.Lock()
		began := d.began
		d.mu.Unlock()
		if !began.IsZero() && time.Since(began) > Longest+Longest/2 {
			return true
		}
	}
	return false
}

// watch has moved called after each round, until stop.
func (r *Rounds) watch(moved func(list string, persons ...string)) (stop func()) {
	r.moved.Store(&moved)
	return func() { r.moved.Store(nil) }
}

// Refresh begins a whole round of the connection now, or of every one with 0, and
// answers how many that are. One under way is followed by another.
func (r *Rounds) Refresh(connection int64) (n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, d := range r.readers {
		if connection == 0 || connection == id {
			signal(d.wake)
			n++
		}
	}
	return n
}

// Rejudge says anew what waits at every site, from what is stored and what a person has
// chosen since.
func (r *Rounds) Rejudge(ctx context.Context) {
	choices := r.c.Choices()
	chosen := r.c.Store.Choose(ctx, choices.Unread, choices.Branches, time.Now())
	all, err := r.c.Store.Connections(ctx)
	err = errors.Join(chosen, err)
	for i := range all {
		if skip := findingsAt(all[i].Web, choices.NoFindings); skip != nil {
			repos, failed := r.c.Store.Repositories(ctx, all[i].ID)
			err = errors.Join(err, failed, forgetFindings(ctx, r.c.Store, all[i].Site, all[i].ID, repos, skip))
		}
	}
	done := map[int64]bool{}
	for i := range all {
		if site := all[i].Site; !done[site] {
			done[site] = true
			err = errors.Join(err, r.Judge(ctx, site))
		}
	}
	if err != nil {
		r.c.Logger.Warn("poll.judge.failed", "error", err)
	}
}

// reader reads one connection.
type reader struct {
	whole      time.Time
	r          *Rounds
	cancel     context.CancelFunc
	done, wake chan struct{}
	// c is nil until its site has said who the account is.
	c     *Connection
	at    keep.Connection
	began time.Time
	// took is how long the last reading of everything took, and client is c's, for whoever
	// asks what is left of the allowance.
	took   time.Duration
	client *forgeapi.Client
	// revision is the connection's as follow saw it last.
	revision int64
	// refused and failed count the rounds in a row the site refused the token
	// in, and those that read nothing for another reason.
	refused, failed int
	offers          map[forge.Feature]forge.Offer
	standing        Standing
	mu              sync.Mutex
}

func (d *reader) run(ctx context.Context) {
	defer close(d.done)
	defer d.drop()
	all := true
	for {
		wait := d.turn(ctx, all)
		var next <-chan time.Time
		if wait > 0 {
			next = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-next:
			all = false
		case <-d.wake:
			all = true
		}
	}
}

// drop closes the client, so that the next round opens one with the token of
// that time.
func (d *reader) drop() {
	if d.c != nil {
		d.c.Reader.Client().Close()
		d.c = nil
		d.mu.Lock()
		d.client = nil
		d.mu.Unlock()
	}
}

// turn is one round. It answers how long to wait for the next one, 0 where only a
// person can help.
func (d *reader) turn(ctx context.Context, all bool) time.Duration {
	now := time.Now()
	d.mark(now)
	defer d.mark(time.Time{})
	round, cancel := context.WithTimeout(ctx, Longest)
	defer cancel()
	all = all || now.Sub(d.whole) >= wholeEvery
	var told Told
	err := d.open(round)
	if err == nil {
		err = ofStore(round, d.read(round, now, all, &told))
	}
	if ctx.Err() != nil {
		return 0
	}
	why := trouble(&told, err)
	if why == "" && all {
		d.whole = now
	}
	if why == "" && !d.whole.IsZero() && d.r.c.Read != nil {
		d.r.c.Read(ctx, d.at.Site)
	}
	wait := d.wait(why, err)
	d.settle(&told, all, why, wait, err)
	return wait
}

func (d *reader) mark(began time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.began = began
}

func (d *reader) open(ctx context.Context) error {
	if d.c != nil {
		return nil
	}
	client, err := d.r.c.Open(ctx, &d.at)
	if err != nil {
		return err
	}
	reader, err := sites.NewReader(ctx, client)
	if err != nil {
		client.Close()
		return err
	}
	d.c = &Connection{Reader: reader, Store: d.r.c.Store, Owners: d.at.Owners, Site: d.at.Site, ID: d.at.ID}
	d.c.Modules = d.r.c.Modules(client)
	offers := d.c.offers()
	d.mu.Lock()
	d.offers, d.client = offers, client
	d.mu.Unlock()
	return nil
}

// findingsAt is no at one site, nil for nil.
func findingsAt(site string, no func(string, *forge.Repo, forge.FindingKind) bool) func(*forge.Repo, forge.FindingKind) bool {
	if no == nil {
		return nil
	}
	return func(r *forge.Repo, kind forge.FindingKind) bool { return no(site, r, kind) }
}

// read is what one round reads, and what then waits. Its error is one of the
// store: what a site does not tell is in told.
func (d *reader) read(ctx context.Context, now time.Time, all bool, told *Told) error {
	c := d.c
	choices := d.r.c.Choices()
	c.Unread, c.NoFindings, c.Branches, c.Reader.Robot = nil, findingsAt(d.at.Web, choices.NoFindings), choices.Branches, choices.Robot
	if choices.Unread != nil {
		c.Unread = func(r *forge.Repo) bool { return choices.Unread(d.at.Web, r) }
	}
	// The first reading of the runs goes on where it was cut. After that all days
	// are tried once a day, whether they come whole or not.
	var daily, again bool
	if all {
		reads, err := c.Store.Reads(ctx, c.ID)
		if err != nil {
			return err
		}
		last := reads[keep.DaysOfRuns]
		again = !last.FirstWhole.IsZero()
		daily = !again || now.Sub(last.Asked) >= day
		if !daily && last.Whole.Before(last.Asked) {
			told.cut(keep.DaysOfRuns, "not_whole") // until tomorrow's, which tries again
		}
	}
	for _, step := range []struct {
		do func() error
		on bool
	}{
		{func() error { return c.Store.DropOldRuns(ctx, c.Site, now) }, daily}, // first, so that a full store gets room
		{func() error { return c.Repositories(ctx, told) }, all},
		{func() error { return c.Items(ctx, told) }, all},
		{func() error { return c.Changes(ctx, told) }, !all},
		{func() error { return c.ReadQueues(ctx, told, 0) }, true},
		{func() error { return c.ReadFindings(ctx, told) }, all},
		// Days of runs take minutes, and what else waits is known now.
		{func() error { return d.judge(ctx) }, daily},
		{func() error { return c.Runs(ctx, now, daily && again, told) }, true},
		{func() error { return c.ReadWorkflows(ctx, now, daily, told) }, all},
		{func() error { return c.daysAreRead(ctx, now, told.missed(keep.RunsOf("")) == 0) }, daily},
		{func() error { return d.judge(ctx) }, true},
		{func() error { return c.Store.SaveUsage(ctx, d.r.c.Gate.Usage()) }, true},
	} {
		if !step.on {
			continue
		}
		if err := step.do(); err != nil {
			return err
		}
	}
	return nil
}

// daysAreRead says that all days of runs were tried at now, whole or not.
func (c *Connection) daysAreRead(ctx context.Context, now time.Time, whole bool) error {
	if err := c.Store.SaveRead(ctx, c.ID, keep.DaysOfRuns, now, whole, ""); err != nil || !whole {
		return err
	}
	return c.Store.RunsAreRead(ctx, c.Site)
}

func (d *reader) judge(ctx context.Context) error { return d.r.Judge(ctx, d.at.Site) }

// Refused reports the reason of a site that does not take the token.
func Refused(reason string) bool { return slices.Contains(refusedReasons, reason) }

// refusedReasons are those of a site that does not take the token.
var refusedReasons = []string{forgeapi.CodeReconnectRequired, forgeapi.CodeCredentialChanged, forgeapi.KindUnauthorized.String()}

var errStore = errors.New("poll: the store")

// ofStore marks err as the store's, unless the time of the round is over: then the
// site was too slow.
func ofStore(round context.Context, err error) error {
	if err == nil || round.Err() != nil {
		return err
	}
	return fmt.Errorf("%w: %w", errStore, err)
}

// kindOf is which kind of trouble why is: each has its own condition.
func kindOf(why string) string {
	switch {
	case why == "", why == sites.HalfUsed, why == StoreFailed:
		return why
	case Refused(why):
		return "refused"
	}
	return "unread"
}

// trouble is why a round read nothing, or that the site refused the token, and
// empty for a round that read something.
func trouble(told *Told, err error) string {
	if errors.Is(err, errStore) {
		return StoreFailed
	}
	if err != nil {
		return sites.Reason(err)
	}
	reasons := slices.Sorted(maps.Values(told.Cut))
	for _, why := range reasons {
		if Refused(why) {
			return why
		}
	}
	if told.Whole == 0 && len(reasons) > 0 {
		return reasons[0]
	}
	return ""
}

// wait is how long until the next round after one that ended with why.
func (d *reader) wait(why string, err error) time.Duration {
	if why == "" {
		d.refused, d.failed = 0, 0
		return time.Duration(float64(d.r.c.Choices().Every) * (0.9 + rand.Float64()/5)) //nolint:gosec // G404: only spreads the rounds
	}
	if Refused(why) {
		d.drop()
		d.refused++
		switch d.refused {
		case 1:
			return 5 * time.Minute
		case 2:
			return 30 * time.Minute
		}
		return 0
	}
	d.failed++
	wait := min(time.Minute<<min(d.failed-1, 4), 15*time.Minute)
	if fe, ok := errors.AsType[*forgeapi.Error](err); ok {
		wait = max(wait, fe.RetryAfter)
	}
	return wait
}

// settle keeps how the round ended, and says it in the log where that is new.
func (d *reader) settle(told *Told, all bool, why string, wait time.Duration, err error) {
	now := time.Now()
	d.mu.Lock()
	before := d.standing
	s := &d.standing
	s.Cut, s.Next = told.missed(""), time.Time{}
	if all && why == "" {
		s.cutWhole, s.Empty = s.Cut, told.Empty
	}
	s.Cut = max(s.Cut, s.cutWhole)
	if wait > 0 {
		s.Next = now.Add(wait)
	}
	if s.Trouble = why; kindOf(why) != kindOf(before.Trouble) {
		s.Since = now
	}
	if why == "" {
		s.Read = now
		if all {
			d.took = now.Sub(d.began)
		}
		if all && s.Cut == 0 {
			s.Whole = now
		}
	}
	after := *s
	d.mu.Unlock()
	if moved := d.r.moved.Load(); moved != nil {
		(*moved)(keep.ChangedConnections)
	}
	d.say(&before, &after, told, err)
	d.r.c.Logger.Debug("poll.round", "connection", d.at.Key, "wrote", told.Wrote, "left", told.Left, "runs", told.Runs, "findings", told.Findings, "cut", told.missed(""), "took", now.Sub(d.began).Round(time.Millisecond))
}

// say writes into the log what is new about how the reading stands.
func (d *reader) say(before, after *Standing, told *Told, err error) {
	log := d.r.c.Logger.With("connection", d.at.Key)
	if after.Trouble != before.Trouble {
		if after.Trouble == "" {
			log.Info("poll.connection.recovered", "reason", before.Trouble)
		} else {
			log.Warn("poll.connection.failed", "reason", after.Trouble, "stopped", after.Next.IsZero(), "error", err)
		}
	}
	switch {
	case after.Cut > 0 && before.Cut == 0:
		log.Warn("poll.lists.cut", "lists", told.which(d.at.Kind))
	case after.Cut == 0 && before.Cut > 0 && after.Trouble == "":
		log.Info("poll.lists.whole")
	}
	if len(after.Empty) > 0 && !slices.Equal(after.Empty, before.Empty) {
		log.Warn("poll.owners.empty", "owners", after.Empty, "detail", "the site shows this account no repository of theirs: look at how the name is written, and at what the account may see")
	}
}
