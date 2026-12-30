// Package settings is what a person can change about forge-scout: how often the
// sites are read, and what does not count. Each change holds at once.
package settings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

// Minutes is a time between two rounds.
type Minutes int

// Range bounds Minutes.
func (Minutes) Range() (lo, hi int64) { return 2, 60 }

// Days are days in which nothing happens.
type Days int

// Range bounds Days.
func (Days) Range() (lo, hi int64) { return 1, 365 }

// Text is one line a person types, "" for no condition.
type Text string

const maxText = 255

// Bytes bounds a Text.
func (Text) Bytes() (lo, hi int) { return 0, maxText }

// Texts are several.
type Texts []Text

// Count bounds the list.
func (Texts) Count() (lo, hi int) { return 0, 100 }

// Reading is how the sites are read, and what counts there.
type Reading struct {
	// EveryMinutes is the time between two rounds of a connection.
	EveryMinutes Minutes `json:"every_minutes"`
	// IdleDays is after how many days without a change an item waits as idle.
	IdleDays Days `json:"idle_days"`
	// LeaveOutForks reads no fork.
	LeaveOutForks bool `json:"leave_out_forks"`
	// ForksFindings reads the security findings of forks too: GitHub reports what is
	// wrong in the code a fork copied as the fork's own.
	ForksFindings bool `json:"forks_findings"`
	// Robots are accounts that count as robots although their site does not say so.
	Robots Texts `json:"robots"`
	// Branches are those on which a failed workflow counts beside the default one of
	// each repository.
	Branches Branches `json:"branches"`
}

// Branch is a branch that counts.
type Branch struct {
	// Repository is a whole path, or empty for each repository that has the branch.
	Repository Text `json:"repository"`
	Branch     Text `json:"branch"`
}

// Branches are several.
type Branches []Branch

// Count bounds the list.
func (Branches) Count() (lo, hi int) { return 0, 100 }

// RuleKind is what a rule is about.
type RuleKind string

// The kinds. Any is both.
const (
	Any   RuleKind = "any"
	Pull  RuleKind = "pull_request"
	Issue RuleKind = "issue"
)

// Values lists the kinds.
func (RuleKind) Values() []string { return []string{string(Any), string(Pull), string(Issue)} }

// RuleDraft is whether a rule asks for a draft.
type RuleDraft string

// The answers. EitherWay asks nothing.
const (
	EitherWay RuleDraft = "either"
	IsDraft   RuleDraft = "draft"
	NoDraft   RuleDraft = "ready"
)

// Values lists the answers.
func (RuleDraft) Values() []string {
	return []string{string(EitherWay), string(IsDraft), string(NoDraft)}
}

// Rule leaves out what fits every condition it has.
type Rule struct {
	Kind RuleKind `json:"kind"`
	// Owner is the beginning of a repository's path.
	Owner Text `json:"owner"`
	// Repository is a whole path.
	Repository Text `json:"repository"`
	Author     Text `json:"author"`
	Label      Text `json:"label"`
	// Title is a part of the title.
	Title Text      `json:"title"`
	Draft RuleDraft `json:"draft"`
}

// Rules are all of them. One is enough to leave something out.
type Rules []Rule

// Count bounds the list.
func (Rules) Count() (lo, hi int) { return 0, 100 }

// LeftOut is what a person does not want to see.
type LeftOut struct {
	Rules Rules `json:"rules"`
}

// Level is how much the log says.
type Level string

// Values lists the levels.
func (Level) Values() []string { return []string{"debug", "info", "warn", "error"} }

// Log is what forge-scout writes about itself.
type Log struct {
	Level Level `json:"level"`
}

// MiB is a size.
type MiB int64

// Range bounds MiB: up to a TiB.
func (MiB) Range() (lo, hi int64) { return 16, 1 << 20 }

// Space is how much forge-scout may keep.
type Space struct {
	// MaxMiB is how large its own file may grow. A full one takes no more runs.
	MaxMiB MiB `json:"max_mib"`
}

// HistoryDays are how many days are counted.
type HistoryDays int

// Range bounds HistoryDays: up to three years.
func (HistoryDays) Range() (lo, hi int64) { return 7, 1096 }

// History is how long the statistics reach back.
type History struct {
	// Runs is for how many days runs and what was open are counted. 100,000 runs take
	// about 20 MiB.
	Runs HistoryDays `json:"runs_days"`
}

// Values are all settings of one moment.
type Values struct {
	Space   Space
	History History
	LeftOut LeftOut
	Log     Log
	Reading Reading
}

// Settings are the sections in the app's own file.
type Settings struct {
	all     *settings.Settings
	reading *settings.Section[Reading]
	leftOut *settings.Section[LeftOut]
	log     *settings.Section[Log]
	space   *settings.Section[Space]
	history *settings.Section[History]
	backups *settings.Section[backupapi.Settings]
	now     atomic.Pointer[Values]
	logger  *slog.Logger
	db      *sqlitestore.DB
	changed func(v *Values, counts bool)
	// moved tells the open pages, nil while there is no API.
	moved atomic.Pointer[func(list string, persons ...string)]
	stop  func()
}

// New describes the sections.
func New() (*Settings, error) {
	s := &Settings{
		reading: &settings.Section[Reading]{Name: "reading", Default: func() Reading { return Reading{EveryMinutes: 2, IdleDays: 30, Robots: Texts{}, Branches: Branches{}} }, Check: checkReading},
		leftOut: &settings.Section[LeftOut]{Name: "left_out", Default: func() LeftOut { return LeftOut{Rules: Rules{}} }, Check: checkLeftOut},
		log:     &settings.Section[Log]{Name: "log", Default: func() Log { return Log{Level: "info"} }},
		space:   &settings.Section[Space]{Name: "store", Default: func() Space { return Space{MaxMiB: 512} }},
		history: &settings.Section[History]{Name: "history", Default: func() History { return History{Runs: 90} }},
		backups: backupapi.Section(),
	}
	var err error
	if s.all, err = settings.New("forge-scout", &sealed.Sealer{}, s.reading, s.leftOut, s.space, s.history, s.backups, s.log); err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	return s, nil
}

// Part is the tables of the settings.
func (s *Settings) Part() sqlitestore.Part { return s.all.Part() }

// Backups are when backups are made and how many stay.
func (s *Settings) Backups() *settings.Section[backupapi.Settings] { return s.backups }

// oneLine reports a text of one line without space around it.
func oneLine(t Text) bool {
	return strings.TrimSpace(string(t)) == string(t) && utf8.ValidString(string(t)) && !strings.ContainsFunc(string(t), textsafe.IsUnsafeSingleLine)
}

func checkReading(f settings.Findings, v Reading) {
	for i, r := range v.Robots {
		if r == "" || !oneLine(r) {
			at := fmt.Sprintf("robots[%d]", i)
			f.Refuse(at, errcode.FieldMalformed, at)
		}
	}
	for i, b := range v.Branches {
		at := fmt.Sprintf("branches[%d]", i)
		if b.Branch == "" {
			f.Refuse(at+".branch", errcode.FieldRequired, at+".branch")
		}
		// No branch has a space in its name.
		for name, t := range map[string]Text{"repository": b.Repository, "branch": b.Branch} {
			if !oneLine(t) || strings.ContainsFunc(string(t), unicode.IsSpace) {
				f.Refuse(at+"."+name, errcode.FieldMalformed, at+"."+name)
			}
		}
	}
}

func checkLeftOut(f settings.Findings, v LeftOut) {
	for i := range v.Rules {
		r := &v.Rules[i]
		at := fmt.Sprintf("rules[%d]", i)
		if *r == (Rule{Kind: r.Kind, Draft: r.Draft}) && r.Kind == Any && r.Draft == EitherWay {
			f.Refuse(at, errcode.FieldRequired, at) // it would leave out everything
		}
		for name, t := range map[string]Text{"owner": r.Owner, "repository": r.Repository, "author": r.Author, "label": r.Label, "title": r.Title} {
			if !oneLine(t) {
				f.Refuse(at+"."+name, errcode.FieldMalformed, at+"."+name)
			}
		}
	}
}

// Open puts the stored settings of db in force, and each change from then on.
// changed hears of each, and of the first; counts says that it changes what is read
// or what waits.
func (s *Settings) Open(ctx context.Context, db *sqlitestore.DB, logger *slog.Logger, changed func(v *Values, counts bool)) error {
	s.db, s.logger, s.changed = db, logger, changed
	if err := s.read(ctx); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	s.stop = db.OnSaved(func(all []sqlitestore.Change) {
		if !slices.ContainsFunc(all, func(c sqlitestore.Change) bool { return strings.HasPrefix(c.Kind, "settings.") }) {
			return
		}
		if err := s.read(ctx); err != nil {
			s.logger.Error("settings.unread", "error", err)
		}
	})
	return nil
}

// Close ends the following of changes.
func (s *Settings) Close(context.Context) error {
	s.stop()
	return nil
}

func (s *Settings) read(ctx context.Context) error {
	v := &Values{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		reading, err1 := s.reading.Get(ctx, tx)
		leftOut, err2 := s.leftOut.Get(ctx, tx)
		log, err3 := s.log.Get(ctx, tx)
		space, err4 := s.space.Get(ctx, tx)
		history, err5 := s.history.Get(ctx, tx)
		v.Reading, v.LeftOut, v.Log, v.Space, v.History = reading.Value, leftOut.Value, log.Value, space.Value, history.Value
		return errors.Join(err1, err2, err3, err4, err5)
	})
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	was := s.now.Swap(v)
	if moved := s.moved.Load(); moved != nil {
		(*moved)(wire.ListSettings)
	}
	s.changed(v, was != nil && (!reflect.DeepEqual(was.Reading, v.Reading) || !reflect.DeepEqual(was.LeftOut, v.LeftOut) || was.Space != v.Space))
	return nil
}

// Now are the settings in force.
func (s *Settings) Now() *Values { return s.now.Load() }

// Calls are the calls that read and change the settings, those of the backups among
// them. who names the person behind a request, and may says whether they have a right.
func (s *Settings) Calls(who func(ctx context.Context) string, may func(ctx context.Context, right string) bool, backups *backupapi.Calls) (*httpwire.Adapter, error) {
	right := wire.Right(access.RightSettings)
	a, err := settingsapi.Adapter(settingsapi.Set{
		Name: "settings", Settings: s.all, File: func() (*sqlitestore.DB, error) { return s.db, nil }, Read: right, Save: right, Who: who, May: may, Landed: backups.Apply,
		Rows: []settingsapi.Row{
			&settingsapi.Section[Reading, settingsapi.NoSecrets]{Section: s.reading, Title: "Reading"},
			&settingsapi.Section[LeftOut, settingsapi.NoSecrets]{Section: s.leftOut, Title: "Left out"},
			&settingsapi.Section[Space, settingsapi.NoSecrets]{Section: s.space, Title: "Size of the store"},
			&settingsapi.Section[History, settingsapi.NoSecrets]{Section: s.history, Title: "History"},
			backups.Row(),
			&settingsapi.Section[Log, settingsapi.NoSecrets]{Section: s.log, Title: "Log"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	a.Watch = func(moved func(list string, persons ...string)) (stop func()) {
		s.moved.Store(&moved)
		return func() { s.moved.Store(nil) }
	}
	return a, nil
}

// MaxBytes is how large the app's own file may grow.
func (v *Values) MaxBytes() int64 { return int64(v.Space.MaxMiB) << 20 }

// HistoryFor is how long the statistics keep what they count.
func (v *Values) HistoryFor() time.Duration { return time.Duration(v.History.Runs) * 24 * time.Hour }

// Every is the time between two rounds.
func (v *Values) Every() time.Duration { return time.Duration(v.Reading.EveryMinutes) * time.Minute }

// IdleAfter is when an item waits as idle.
func (v *Values) IdleAfter() time.Duration {
	return time.Duration(v.Reading.IdleDays) * 24 * time.Hour
}

// Robot reports an account that counts as a robot.
func (v *Values) Robot(login string) bool {
	return slices.ContainsFunc(v.Reading.Robots, func(r Text) bool { return same(r, login) })
}

// Branches are those that count beside the default one of the repository at path.
func (v *Values) Branches(path string) (all []string) {
	for _, b := range v.Reading.Branches {
		if b.Repository == "" || same(b.Repository, path) {
			all = append(all, string(b.Branch))
		}
	}
	return all
}

func same(t Text, s string) bool { return strings.EqualFold(string(t), s) }

// Repository reports a repository nobody wants to read: a fork where forks are
// left out, or one that a rule names and nothing else.
func (v *Values) Repository(r *forge.Repo) bool {
	return v.Reading.LeaveOutForks && r.Fork || slices.ContainsFunc(v.LeftOut.Rules, func(rule Rule) bool {
		return rule.Owner+rule.Repository != "" && rule == (Rule{Kind: Any, Draft: EitherWay, Owner: rule.Owner, Repository: rule.Repository}) && rule.of(r.Path)
	})
}

// Item reports an item that a rule leaves out.
func (v *Values) Item(it *forge.Item) bool {
	return slices.ContainsFunc(v.LeftOut.Rules, func(r Rule) bool { return r.takes(it) })
}

// of reports a repository that fits the rule's.
func (r *Rule) of(path string) bool {
	return (r.Repository == "" || same(r.Repository, path)) &&
		(r.Owner == "" || strings.HasPrefix(strings.ToLower(path), strings.ToLower(string(r.Owner))+"/"))
}

func (r *Rule) takes(it *forge.Item) bool {
	return r.of(it.Repo) && (r.Kind == Any || string(r.Kind) == string(it.Kind)) &&
		(r.Author == "" || same(r.Author, it.Author)) &&
		(r.Label == "" || slices.ContainsFunc(it.Labels, func(l string) bool { return same(r.Label, l) })) &&
		(r.Title == "" || strings.Contains(strings.ToLower(it.Title), strings.ToLower(string(r.Title)))) &&
		(r.Draft == EitherWay || it.Kind == forge.KindPullRequest && it.Draft == (r.Draft == IsDraft))
}

// Slog is the log's level.
func (v *Values) Slog() slog.Level {
	var l slog.Level
	if l.UnmarshalText([]byte(v.Log.Level)) != nil {
		return slog.LevelInfo
	}
	return l
}
