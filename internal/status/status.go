package status

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
)

// Facts are what is looked at.
type Facts struct {
	// Files are the open files of the store by their names, and Closed those that cannot be
	// read, each with why.
	Files  map[string]sqlitestore.State
	Closed map[string]error
	// Key is what is wrong with the key file, with no code where it is right.
	Key Key
	// Connections are nil where they cannot be read.
	Connections []connections.Doc
	// Readings are when each has to have been read again.
	Readings []poll.Reading
	// Backups are what is wrong with them, and Ports with the certificates and the names.
	Backups, Ports []health.Condition
	// Settings say that somebody has to confirm them, as they are.
	Settings []health.Condition
	// Unasked are the codes of which nobody can tell now, beside those that a file names itself.
	Unasked []string
}

// Key is a key file that is not the right one: nothing opens, and nothing new is sealed.
type Key struct {
	// Later is when the store has had a later key, for one from before.
	Later time.Time
	Code  ConditionCode
	Path  string
	// Reason is why one that is there cannot be used, in the words of sealed.UnusableReason.
	Reason string
}

// OfConnections are the codes that come from the connections, for [Facts.Unasked].
func OfConnections() (all []string) {
	for i := range Codes {
		if c := &Codes[i]; c.Subject == subjectConnection && c.Name != string(connectionStalled) {
			all = append(all, c.Name)
		}
	}
	return all
}

// Unread tells why file cannot be read. What it says of itself is left to explain that, where
// it does.
func (f *Facts) Unread(file string, why error) {
	if f.has(file, sqlitestore.CondGone, sqlitestore.CondDamaged) {
		return
	}
	if f.Closed == nil {
		f.Closed = map[string]error{}
	}
	f.Closed[file] = why
}

// failing reports a file that takes no save, or cannot be read.
func (f *Facts) failing(file string) bool {
	return f.has(file, sqlitestore.CondGone, sqlitestore.CondDamaged, sqlitestore.CondFailing, sqlitestore.CondFull)
}

// has reports a file that is closed, or has a condition of codes.
func (f *Facts) has(file string, codes ...string) bool {
	return f.Closed[file] != nil || slices.ContainsFunc(f.Files[file].Conditions, func(c health.Condition) bool { return slices.Contains(codes, c.Code) })
}

// Watch answers what is wrong now, and remembers since when.
type Watch struct {
	// Read reads the facts.
	Read  func(ctx context.Context) (*Facts, error)
	began map[of]time.Time
	// known has what nobody can tell now, which is not over for that.
	known   health.LastKnown
	changed atomic.Pointer[func()]
	// looked is when the last look has ended, in Unix seconds, 0 before the first.
	looked atomic.Int64
	mu     sync.Mutex
}

// OnChange calls changed whenever [Watch.Follow] sees something begin or end to be
// wrong, until stop. There is one at a time.
func (w *Watch) OnChange(changed func()) (stop func()) {
	w.changed.Store(&changed)
	return func() { w.changed.Store(nil) }
}

type of struct{ code, id string }

// Now answers what is wrong, by code and id, and the codes of which nobody can tell now.
func (w *Watch) Now(ctx context.Context) (wrong []health.Condition, unasked []string, _ error) {
	wrong, f, err := w.look(ctx)
	if err != nil {
		return nil, nil, err
	}
	return wrong, f.unasked(), nil
}

// All answers what is wrong with the ids of everything a code can be about, so that each has
// a series.
func (w *Watch) All(ctx context.Context) (wrong []health.Condition, things map[string][]string, _ error) {
	wrong, f, err := w.look(ctx)
	if err != nil {
		return nil, nil, err
	}
	return wrong, f.things(), nil
}

func (w *Watch) look(ctx context.Context) ([]health.Condition, *Facts, error) {
	w.mu.Lock() // also while it reads: an older look must not end after a newer one
	defer w.mu.Unlock()
	f, err := w.Read(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, now, began := w.known.Fill(derive(f), f.unasked()...), time.Now(), map[of]time.Time{}
	slices.SortFunc(all, func(a, b health.Condition) int {
		return cmp.Or(strings.Compare(a.Code, b.Code), strings.Compare(a.ID, b.ID))
	})
	for i := range all {
		c := &all[i]
		if c.Since.IsZero() {
			at := of{c.Code, c.ID}
			c.Since = cmp.Or(w.began[at], now)
			began[at] = c.Since
		}
		c.Since = c.Since.UTC().Truncate(time.Second)
	}
	w.began = began
	return all, f, nil
}

// unasked are the codes of which nobody can tell now.
func (f *Facts) unasked() []string {
	all := slices.Clone(f.Unasked)
	for name := range f.Files {
		all = append(all, f.Files[name].Unasked...)
	}
	return all
}

// things are the ids by what a code is about.
func (f *Facts) things() map[string][]string {
	files := slices.Collect(maps.Keys(f.Closed))
	for name := range f.Files {
		if !slices.Contains(files, name) {
			files = append(files, name)
		}
	}
	ids := make([]string, len(f.Connections))
	for i := range f.Connections {
		ids[i] = string(f.Connections[i].ID)
	}
	return map[string][]string{subjectFile: files, subjectConnection: ids}
}

// conditions collects them.
type conditions []health.Condition

// add adds one of the kind c of the thing with id, and answers its facts. A zero since
// is one that nobody knows.
func (cs *conditions) add(c ConditionCode, id string, since time.Time) *health.Facts {
	i := slices.IndexFunc(Codes, func(k health.Code) bool { return k.Name == string(c) })
	*cs = append(*cs, health.Condition{Code: string(c), ID: id, Level: Codes[i].Level, Since: since})
	return &(*cs)[len(*cs)-1].Facts
}

// stalledFor is how long after its deadline a reading counts as one that hangs.
const stalledFor = 10 * time.Minute

func derive(f *Facts) conditions {
	cs := make(conditions, 0, len(f.Settings))
	for i := range f.Connections {
		d := &f.Connections[i]
		if d.Reading.Reason == poll.StoreFailed && f.failing(store.Own) {
			d.Reading = connections.Progress{} // the site is not why, and the file has its own
		}
		cs.connection(d, f.Key.Code != "" && f.Key.Code != KeyFileGone)
	}
	for i := range f.Readings {
		r := &f.Readings[i]
		if over := r.Deadline.Add(stalledFor); !r.Deadline.IsZero() && time.Now().After(over) {
			cs.add(connectionStalled, r.Connection, over)
		}
	}
	for name, why := range f.Closed {
		cs = append(cs, sqlitestore.Unreadable(name, time.Time{}, why))
	}
	cs.key(&f.Key)
	for name := range f.Files {
		cs = append(cs, f.Files[name].Conditions...)
	}
	cs = slices.Concat(cs, f.Backups, f.Ports, f.Settings)
	cs = slices.DeleteFunc(cs, func(c health.Condition) bool { return c.Code == sqlitestore.CondUnknown })
	return cs
}

// key adds what is wrong with the key file.
func (cs *conditions) key(k *Key) {
	if k.Code == "" {
		return
	}
	facts := cs.add(k.Code, "", time.Time{})
	facts.SetText(factPath, health.Text(k.Path))
	if k.Reason != "" {
		facts.SetText(factReason, health.Text(k.Reason))
	}
	if !k.Later.IsZero() {
		facts.SetInstant(factLater, k.Later)
	}
}

// connection adds what is wrong with d. Without the right key file no token opens, which has a
// condition of its own.
func (cs *conditions) connection(d *connections.Doc, keyless bool) {
	id, r := string(d.ID), &d.Reading
	if strings.HasPrefix(string(d.WebURL), "http://") || strings.HasPrefix(string(d.APIURL), "http://") {
		cs.add(connectionPlain, id, d.CreatedAt)
	}
	if d.Whose == connections.WhoseNobody {
		cs.add(connectionUnowned, id, time.Time{})
	}
	if d.Token != connections.CredentialSet {
		if !keyless {
			cs.add(connectionTokenLost, id, time.Time{})
		}
		return
	}
	since := time.Time{}
	if r.Since != nil {
		since = *r.Since
	}
	why := health.Text(r.Reason)
	instant := func(f *health.Facts, name string, at *time.Time) {
		if at != nil {
			f.SetInstant(name, *at)
		}
	}
	switch {
	case r.State == connections.StatePartial:
		cs.add(connectionPartial, id, time.Time{})
	case r.State != connections.StateFailing && r.State != connections.StateStopped:
	case r.State == connections.StateStopped || poll.Refused(string(r.Reason)):
		f := cs.add(connectionRefused, id, since)
		f.SetText(factReason, why)
		instant(f, factRead, r.ReadAt)
	case r.Reason == sites.HalfUsed:
		instant(cs.add(allowanceUsed, id, since), factNext, r.NextAt)
	default:
		f := cs.add(connectionUnread, id, since)
		f.SetText(factReason, why)
		instant(f, factRead, r.ReadAt)
		instant(f, factNext, r.NextAt)
	}
}
