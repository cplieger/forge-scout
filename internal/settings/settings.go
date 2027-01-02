// Package settings is what a person can change about forge-scout: how often the
// sites are read, and what does not count. Each change holds at once.
package settings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"reflect"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

// Minutes is a time between two rounds.
type Minutes int

// Range bounds Minutes: up to two weeks.
func (Minutes) Range() (lo, hi int64) { return 1, 14 * 24 * 60 }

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
	// PrivateFindings reads those of private repositories too.
	PrivateFindings bool `json:"private_findings"`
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

// The kinds. Any is each of them.
const (
	Any     RuleKind = "any"
	Pull    RuleKind = "pull_request"
	Issue   RuleKind = "issue"
	Finding RuleKind = "finding"
	// A finding of one kind.
	CodeFinding       RuleKind = "code_finding"
	DependencyFinding RuleKind = "dependency_finding"
	SecretFinding     RuleKind = "secret_finding"
)

// Values lists the kinds.
func (RuleKind) Values() []string {
	return []string{string(Any), string(Pull), string(Issue), string(Finding), string(CodeFinding), string(DependencyFinding), string(SecretFinding)}
}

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
	// Site is the web address of a site, as its connections have it.
	Site Text `json:"site"`
	// Owner is the beginning of a repository's path.
	Owner Text `json:"owner"`
	// Repository is a whole path.
	Repository Text `json:"repository"`
	Author     Text `json:"author"`
	Label      Text `json:"label"`
	// Title is a regular expression that fits a part of the title, large letters or small.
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

// Form is how a line of the log is written.
type Form string

// Values lists the forms.
func (Form) Values() []string { return []string{"json", "text"} }

// Log is what forge-scout writes about itself.
type Log struct {
	Level  Level `json:"level"`
	Format Form  `json:"format"`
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
	// Actions is for how many days the log of what was done here is kept.
	Actions HistoryDays `json:"actions_days"`
}

// The fields of History.
const runsDays, actionsDays = "runs_days", "actions_days"

// shorter are the fields by which now keeps less than was, so that days are deleted.
func shorter(was, now History) (fields []string) {
	if now.Runs < was.Runs {
		fields = append(fields, runsDays)
	}
	if now.Actions < was.Actions {
		fields = append(fields, actionsDays)
	}
	return fields
}

// losses says how much a save of now deletes by field.
func losses(ctx context.Context, q sqlitestore.Queryer, now History, field string) (settingsapi.Loss, error) {
	if field == actionsDays {
		return keep.Lost(ctx, q, true, int(now.Actions))
	}
	return keep.Lost(ctx, q, false, int(now.Runs))
}

// Values are all settings of one moment.
type Values struct {
	// Zone is where a day begins at midnight: for the statistics, and for the hour of the
	// nightly backup. The log is in UTC.
	Zone    *time.Location
	Space   Space
	History History
	LeftOut LeftOut
	Log     Log
	Reading Reading
	// titles are those of LeftOut's rules, nil for a rule without one.
	titles []*regexp.Regexp
	// Unread says that this version does not take how long the history goes back as it is
	// stored, and KeepsAll that nothing of it is deleted: then, and while nobody has said
	// that the settings are right for the data that is there.
	Unread, KeepsAll bool
}

// Settings are the sections in the app's own file.
type Settings struct {
	all     *settings.Settings
	general *settings.Section[settingsapi.GeneralSettings]
	reading *settings.Section[Reading]
	leftOut *settings.Section[LeftOut]
	log     *settings.Section[Log]
	space   *settings.Section[Space]
	history *settings.Section[History]
	backups *settings.Section[backupapi.Settings]
	now     atomic.Pointer[Values]
	logger  *slog.Logger
	db      *sqlitestore.DB
	set     settingsapi.Set
	changed func(v *Values, counts bool)
	// moved tells the open pages, nil while there is no API.
	moved atomic.Pointer[func(list string, persons ...string)]
	stop  func()
}

// New describes the sections.
func New() (*Settings, error) {
	s := &Settings{
		general: settingsapi.General(),
		reading: &settings.Section[Reading]{Name: "reading", Default: func() Reading {
			return Reading{EveryMinutes: 2, IdleDays: 30, PrivateFindings: true, Robots: Texts{}, Branches: Branches{}}
		}, Check: checkReading},
		leftOut: &settings.Section[LeftOut]{Name: "left_out", Default: func() LeftOut { return LeftOut{Rules: Rules{}} }, Check: checkLeftOut},
		log:     &settings.Section[Log]{Name: "log", Default: func() Log { return Log{Level: "info", Format: "json"} }, Local: true},
		space:   &settings.Section[Space]{Name: "store", Default: func() Space { return Space{MaxMiB: 512} }},
		history: &settings.Section[History]{Name: "history", Default: func() History { return History{Runs: 90, Actions: 90} }},
		backups: backupapi.Section(),
	}
	var err error
	if s.all, err = settings.New("forge-scout", &sealed.Sealer{}, httpwire.FieldsRefused, s.general, s.reading, s.leftOut, s.space, s.history, s.backups, s.log); err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	return s, nil
}

// All are the settings as the store has them.
func (s *Settings) All() *settings.Settings { return s.all }

// Begin comes after [Settings.Set] and before [Settings.Open] and every job. hasData says
// that db holds what the settings could delete.
func (s *Settings) Begin(ctx context.Context, db *sqlitestore.DB, hasData bool) error {
	return db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error { return s.set.Begin(ctx, tx, hasData) })
}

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
		at := fmt.Sprintf("rules[%d]", i)
		if v.Rules[i] == (Rule{Kind: Any, Draft: EitherWay}) {
			f.Refuse(at, errcode.FieldRequired, at) // it would leave out everything
		}
		for name, bad := range v.Rules[i].wrong() {
			if bad {
				f.Refuse(at+"."+name, errcode.FieldMalformed, at+"."+name)
			}
		}
	}
}

// wrong says of each field whether nothing could fit it: a finding has no author, label
// or title, and only a pull request is a draft.
func (r *Rule) wrong() map[string]bool {
	none := func(t Text) bool { return r.Kind.findings("") && t != "" }
	_, noPattern := pattern(r.Title)
	return map[string]bool{
		"site": !oneLine(r.Site) || r.Site != "" && !webAddress(r.Site), "owner": !oneLine(r.Owner), "repository": !oneLine(r.Repository),
		"author": !oneLine(r.Author) || none(r.Author), "label": !oneLine(r.Label) || none(r.Label), "title": !oneLine(r.Title) || noPattern != nil || none(r.Title),
		"draft": r.Draft != EitherWay && (r.Kind.findings("") || r.Kind == Issue),
	}
}

func webAddress(t Text) bool {
	u, err := url.Parse(string(t))
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// maxSteps is how long the program of a title may be: one that counts to a thousand over
// and over takes a second for each title it is held against.
const maxSteps = 2000

// pattern is a rule's title.
func pattern(title Text) (*regexp.Regexp, error) {
	parsed, err := syntax.Parse("(?i)"+string(title), syntax.Perl)
	if err != nil {
		return nil, err
	}
	program, err := syntax.Compile(parsed.Simplify())
	if err != nil {
		return nil, err
	}
	if len(program.Inst) > maxSteps {
		return nil, fmt.Errorf("settings: a title of %d steps, more than %d", len(program.Inst), maxSteps)
	}
	return regexp.Compile("(?i)" + string(title))
}

// compiled is v with the titles of its rules. One that is no expression fits nothing.
func (v *Values) compiled() *Values {
	v.titles = make([]*regexp.Regexp, len(v.LeftOut.Rules))
	for i := range v.LeftOut.Rules {
		if title := v.LeftOut.Rules[i].Title; title != "" {
			v.titles[i], _ = pattern(title)
		}
	}
	return v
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
			s.logger.Error("settings.values.unread", "error", err)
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
		reading, err1 := s.reading.Stored(ctx, tx)
		leftOut, err2 := s.leftOut.Stored(ctx, tx)
		log, err3 := s.log.Stored(ctx, tx)
		space, err4 := s.space.Stored(ctx, tx)
		history, err5 := s.history.Get(ctx, tx, runsDays, actionsDays)
		if v.Unread = errors.Is(err5, settings.ErrInvalid); v.Unread {
			err5 = nil
		}
		general, err6 := s.general.Stored(ctx, tx)
		var unknown error
		if v.Zone, unknown = general.Value.TimeZone.Location(); unknown != nil {
			v.Zone = time.Local // this version's list of zones does not have it
		}
		v.Reading, v.LeftOut, v.Log, v.Space, v.History = reading.Value, leftOut.Value, log.Value, space.Value, history
		confirmed, err7 := settingsapi.Confirmed(ctx, tx, settingsapi.Deletes)
		v.KeepsAll = v.Unread || !confirmed
		return errors.Join(err1, err2, err3, err4, err5, err6, err7)
	})
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	was := s.now.Swap(v.compiled())
	if moved := s.moved.Load(); moved != nil {
		(*moved)(wire.ListSettings)
	}
	s.changed(v, was != nil && (!reflect.DeepEqual(was.Reading, v.Reading) || !reflect.DeepEqual(was.LeftOut, v.LeftOut) || was.Space != v.Space))
	return nil
}

// Conditions are what is wrong with the settings in db: one that this version does not take,
// and that somebody has to say that they are right.
func (s *Settings) Conditions(ctx context.Context, db *sqlitestore.DB) (all []health.Condition, err error) {
	err = db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		unconfirmed, err1 := settingsapi.Conditions(ctx, tx)
		invalid, err2 := s.all.Conditions(ctx, tx)
		all = slices.Concat(unconfirmed, invalid)
		return errors.Join(err1, err2)
	})
	return all, err
}

// Invalid is the code of a stored setting that this version does not take.
const Invalid = settings.CondInvalid

// Codes are those of [Settings.Conditions].
func Codes() health.Codes { return append(settingsapi.ConditionCodes(), settings.ConditionCodes()...) }

// Place is the time zone of now, the container's while the settings are not open.
func (s *Settings) Place() *time.Location {
	if v := s.now.Load(); v != nil {
		return v.Zone
	}
	return time.Local
}

// Now are the settings in force.
func (s *Settings) Now() *Values { return s.now.Load() }

// Set is what the calls that read and change the settings stand on, those of the backups among
// them. who names the person behind a request, may says whether they have a right, and
// landed runs once a save or a file is stored.
func (s *Settings) Set(who func(ctx context.Context) string, may func(ctx context.Context, right string) bool, backups *backupapi.Calls, landed func(ctx context.Context) error, tables ...settingsapi.Table) settingsapi.Set {
	right, kept := wire.Right(access.RightSettings), backups.Row()
	// Whoever may look at forge-scout sees when its backups are made, and how many stay.
	if row, is := kept.(*settingsapi.Section[backupapi.Settings, settingsapi.NoSecrets]); is {
		row.ReadRight = access.RightView
	}
	s.set = settingsapi.Set{
		Name: "settings", Settings: s.all, File: func() (*sqlitestore.DB, error) { return s.db, nil }, Read: right, Save: right, Who: who, May: may,
		Landed: func(ctx context.Context) error { return errors.Join(s.read(ctx), landed(ctx)) }, // a yes to the settings changes none of them
		Tables: tables, Needs: needed(tables),
		Rows: []settingsapi.Row{
			&settingsapi.Section[settingsapi.GeneralSettings, settingsapi.NoSecrets]{Section: s.general, Title: "General"},
			&settingsapi.Section[Reading, settingsapi.NoSecrets]{Section: s.reading, Title: "Reading"},
			&settingsapi.Section[LeftOut, settingsapi.NoSecrets]{Section: s.leftOut, Title: "Left out"},
			&settingsapi.Section[Space, settingsapi.NoSecrets]{Section: s.space, Title: "Size of the store"},
			&settingsapi.Section[History, settingsapi.NoSecrets]{
				Section: s.history, Title: "History", Removes: shorter, RemoveRight: access.RightSettings, RemoveAction: "shorten_history", RemoveByKey: true, Losses: losses,
				Effects: []settingsapi.SectionEffect{{Effect: settingsapi.Deletes, Fields: []string{runsDays, actionsDays}}},
			},
			kept,
			&settingsapi.Section[Log, settingsapi.NoSecrets]{Section: s.log, Title: "Log"},
		},
	}
	return s.set
}

// Watch tells moved of the list of the settings whenever changed ones hold, until stop. It is
// for the adapter that answers their calls.
func (s *Settings) Watch(moved func(list string, persons ...string)) (stop func()) {
	s.moved.Store(&moved)
	return func() { s.moved.Store(nil) }
}

// needed are the tables without which forge-scout can do nothing, each by itself.
func needed(tables []settingsapi.Table) (groups [][]string) {
	for i := range tables {
		groups = append(groups, []string{tables[i].Name})
	}
	return groups
}

// MaxBytes is how large the app's own file may grow.
func (v *Values) MaxBytes() int64 { return int64(v.Space.MaxMiB) << 20 }

// HistoryFor is how long the statistics keep what they count.
func (v *Values) HistoryFor() time.Duration { return v.days(v.History.Runs) }

// ActionsFor is how long the log of what was done is kept.
func (v *Values) ActionsFor() time.Duration { return v.days(v.History.Actions) }

func (v *Values) days(n HistoryDays) time.Duration {
	if v.KeepsAll {
		n = 100 * 365
	}
	return time.Duration(n) * 24 * time.Hour
}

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

// Repository reports a repository at site nobody wants to read: a fork where forks are
// left out, or one that a rule names and nothing else.
func (v *Values) Repository(site string, r *forge.Repo) bool {
	return v.Reading.LeaveOutForks && r.Fork || slices.ContainsFunc(v.LeftOut.Rules, func(rule Rule) bool {
		return rule == (Rule{Kind: Any, Draft: EitherWay, Site: rule.Site, Owner: rule.Owner, Repository: rule.Repository}) && rule.of(site, r.Path)
	})
}

// findings reports a rule on the findings of kind, or on some of any kind for "".
func (k RuleKind) findings(kind forge.FindingKind) bool {
	return k == Finding || kind != "" && k == RuleKind(string(kind)+"_finding") || kind == "" && strings.HasSuffix(string(k), "_finding")
}

// NoFindings reports a repository at site whose findings of a kind nobody wants to read.
func (v *Values) NoFindings(site string, r *forge.Repo, kind forge.FindingKind) bool {
	return r.Fork && !v.Reading.ForksFindings || r.Private && !v.Reading.PrivateFindings || slices.ContainsFunc(v.LeftOut.Rules, func(rule Rule) bool { return rule.Kind.findings(kind) && rule.of(site, r.Path) })
}

// Item is the number of the first rule that leaves out an item at site, counted from 1, and
// 0 where none does.
func (v *Values) Item(site string, it *forge.Item) int {
	for i := range v.LeftOut.Rules {
		if r := &v.LeftOut.Rules[i]; r.of(site, it.Repo) && r.takes(it) && (r.Title == "" || v.titles[i] != nil && v.titles[i].MatchString(it.Title)) {
			return i + 1
		}
	}
	return 0
}

// of reports a repository that fits the rule's.
func (r *Rule) of(site, path string) bool {
	return (r.Site == "" || strings.EqualFold(strings.TrimRight(string(r.Site), "/"), strings.TrimRight(site, "/"))) &&
		(r.Repository == "" || same(r.Repository, path)) &&
		(r.Owner == "" || strings.HasPrefix(strings.ToLower(path), strings.ToLower(string(r.Owner))+"/"))
}

// takes reports an item that fits every condition but those on its place and its title.
func (r *Rule) takes(it *forge.Item) bool {
	return (r.Kind == Any || string(r.Kind) == string(it.Kind)) &&
		(r.Author == "" || same(r.Author, it.Author) || it.Robot == forge.Yes && same(bare(string(r.Author)), string(bare(it.Author)))) &&
		(r.Label == "" || slices.ContainsFunc(it.Labels, func(l string) bool { return same(r.Label, l) })) &&
		(r.Draft == EitherWay || it.Kind == forge.KindPullRequest && it.Draft == (r.Draft == IsDraft))
}

// bare is the login of a GitHub App without the ending that GitHub gives it on some of
// its answers and leaves out on others.
func bare(login string) Text {
	if n := len(login) - len("[bot]"); n > 0 && strings.EqualFold(login[n:], "[bot]") {
		login = login[:n]
	}
	return Text(login)
}

// Slog is the log's level.
func (v *Values) Slog() slog.Level {
	var l slog.Level
	if l.UnmarshalText([]byte(v.Log.Level)) != nil {
		return slog.LevelInfo
	}
	return l
}

// Form is how the log is written, as JSON where nobody has chosen.
func (v *Values) Form() slogx.Format {
	form, _ := slogx.ParseFormat(string(v.Log.Format))
	return form
}
