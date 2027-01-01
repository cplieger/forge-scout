package settings

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/sqlitestore/storetest"
	"github.com/cplieger/go/storewire/settingsapi"
)

func rules(r ...Rule) *Values {
	for i := range r {
		if r[i].Kind == "" {
			r[i].Kind = Any
		}
		if r[i].Draft == "" {
			r[i].Draft = EitherWay
		}
	}
	return (&Values{LeftOut: LeftOut{Rules: r}}).compiled()
}

func TestWhatARuleLeavesOut(t *testing.T) {
	pull := &forge.Item{Kind: forge.KindPullRequest, Repo: "Group/sub/app", Author: "Renovate", Title: "Update the Ünï lib", Labels: []string{"Deps", "ui"}, Draft: true, Robot: forge.Yes}
	for name, tc := range map[string]struct {
		rule Rule
		want bool
	}{
		"its kind":                       {Rule{Kind: Pull}, true},
		"another kind":                   {Rule{Kind: Issue}, false},
		"its owner":                      {Rule{Owner: "group"}, true},
		"a group below":                  {Rule{Owner: "group/SUB"}, true},
		"the beginning of an owner":      {Rule{Owner: "gro"}, false},
		"its repository":                 {Rule{Repository: "group/sub/APP"}, true},
		"a part of its repository":       {Rule{Repository: "group/sub"}, false},
		"its author":                     {Rule{Author: "renovate"}, true},
		"another author":                 {Rule{Author: "reno"}, false},
		"one of its labels":              {Rule{Label: "deps"}, true},
		"a label it lacks":               {Rule{Label: "dep"}, false},
		"a part of its title":            {Rule{Title: "UPDATE THE"}, true},
		"an expression for its title":    {Rule{Title: "^update .* lib$"}, true},
		"one that asks for the size":     {Rule{Title: "(?-i)^update"}, false},
		"one that fits nothing there":    {Rule{Title: "^the"}, false},
		"a draft":                        {Rule{Draft: IsDraft}, true},
		"its site":                       {Rule{Site: "https://GIT.example/"}, true},
		"another site":                   {Rule{Site: "https://github.com", Owner: "group"}, false},
		"the App's other name":           {Rule{Author: "renovate[bot]"}, true},
		"findings alone":                 {Rule{Kind: Finding, Owner: "group"}, false},
		"no draft":                       {Rule{Draft: NoDraft}, false},
		"all of several":                 {Rule{Kind: Pull, Owner: "group", Label: "ui", Draft: IsDraft}, true},
		"all of several but one":         {Rule{Kind: Pull, Owner: "group", Label: "bug", Draft: IsDraft}, false},
		"a rule for drafts, on an issue": {Rule{Kind: Issue, Draft: IsDraft}, false},
	} {
		if got := rules(tc.rule).Item("https://git.example", pull) == 1; got != tc.want {
			t.Errorf("%s: left out %v, want %v", name, got, tc.want)
		}
	}
	if rules(Rule{Author: "renovate"}).Item("", &forge.Item{Author: "Renovate[bot]", Robot: forge.Yes}) == 0 || rules(Rule{Author: "renovate[bot]"}).Item("", &forge.Item{Author: "renovate", Robot: forge.No}) != 0 {
		t.Error("an App is not known by both of its names, or a person by an App's")
	}
	if rules().Item("", pull) != 0 || rules(Rule{Kind: Issue}, Rule{Kind: Pull}).Item("", pull) != 2 {
		t.Error("no rule leaves something out, or one of two does not")
	}
}

// TestWhichRepositoriesAreNotRead holds apart a rule on a repository, which stops
// its reading, and one on some of its items, which does not.
func TestWhichRepositoriesAreNotRead(t *testing.T) {
	repo := &forge.Repo{Path: "me/app", Fork: true}
	for name, tc := range map[string]struct {
		v    *Values
		want bool
	}{
		"nothing chosen":                {rules(), false},
		"forks left out":                {&Values{Reading: Reading{LeaveOutForks: true}}, true},
		"its owner":                     {rules(Rule{Owner: "ME"}), true},
		"itself":                        {rules(Rule{Repository: "me/app"}), true},
		"another one":                   {rules(Rule{Repository: "me/other"}), false},
		"its pull requests":             {rules(Rule{Repository: "me/app", Kind: Pull}), false},
		"what one author opens there":   {rules(Rule{Repository: "me/app", Author: "x"}), false},
		"what is found there":           {rules(Rule{Repository: "me/app", Kind: Finding}), false},
		"its whole site":                {rules(Rule{Site: "https://git.example"}), true},
		"itself at another site":        {rules(Rule{Site: "https://github.com", Repository: "me/app"}), false},
		"a rule on another, and itself": {rules(Rule{Repository: "x/y"}, Rule{Owner: "me"}), true},
	} {
		if got := tc.v.Repository("https://git.example", repo); got != tc.want {
			t.Errorf("%s: not read %v, want %v", name, got, tc.want)
		}
	}
}

// TestWhoseFindingsAreNotRead has rules on findings, and a fork.
func TestWhoseFindingsAreNotRead(t *testing.T) {
	own, fork, private := &forge.Repo{Path: "me/app"}, &forge.Repo{Path: "me/copy", Fork: true}, &forge.Repo{Path: "me/own", Private: true}
	asked := &Values{Reading: Reading{ForksFindings: true}}
	for name, tc := range map[string]struct {
		v    *Values
		repo *forge.Repo
		want bool
	}{
		"nothing chosen":       {rules(), own, false},
		"a fork":               {rules(), fork, true},
		"a fork, asked for":    {asked, fork, false},
		"a private one":        {rules(), private, true},
		"a private, asked for": {&Values{Reading: Reading{PrivateFindings: true}}, private, false},
		"all findings":         {rules(Rule{Kind: Finding}), own, true},
		"those in code":        {rules(Rule{Kind: CodeFinding}), own, true},
		"those of packages":    {rules(Rule{Kind: DependencyFinding}), own, false},
		"its own":              {rules(Rule{Kind: Finding, Repository: "me/app"}), own, true},
		"those at its site":    {rules(Rule{Kind: Finding, Site: "https://git.example"}), own, true},
		"those at another one": {rules(Rule{Kind: Finding, Site: "https://github.com"}), own, false},
		"its pull requests":    {rules(Rule{Kind: Pull, Repository: "me/app"}), own, false},
	} {
		if got := tc.v.NoFindings("https://git.example", tc.repo, forge.FindingCode); got != tc.want {
			t.Errorf("%s: not read %v, want %v", name, got, tc.want)
		}
	}
}

func TestWhichBranchesCount(t *testing.T) {
	v := &Values{Reading: Reading{Branches: Branches{{Branch: "main"}, {Repository: "Me/App", Branch: "next"}, {Repository: "me/other", Branch: "old"}}}}
	for path, want := range map[string][]string{"me/app": {"main", "next"}, "me/other": {"main", "old"}, "x/y": {"main"}} {
		if got := v.Branches(path); !slices.Equal(got, want) {
			t.Errorf("of %s %q count, want %q", path, got, want)
		}
	}
	if got := (&Values{}).Branches("me/app"); len(got) != 0 {
		t.Errorf("without a choice %q count", got)
	}
}

type refused map[string]errcode.Code

func (r refused) Refuse(path string, code errcode.Code, _ ...string) { r[path] = code }
func (r refused) RefuseRange(path string, _ errcode.Range, restsOn ...string) {
	r.Refuse(path, errcode.FieldRange, restsOn...)
}

func TestWhatASaveRefuses(t *testing.T) {
	var _ settings.Findings = refused{}
	got := refused{}
	checkLeftOut(got, rules(Rule{}, Rule{Kind: Pull}, Rule{Title: "a\nb"}, Rule{Title: " "}, Rule{Title: "a("}, Rule{Kind: SecretFinding, Label: "x"}, Rule{Kind: Issue, Draft: IsDraft}, Rule{Site: "github.com"}, Rule{Kind: Finding}, Rule{Site: "https://github.com"}, Rule{Title: Text(strings.Repeat("(a?){1000}", 3))}, Rule{Title: `^(chore|build)\(deps(-dev)?\): .{1,200}$`}).LeftOut)
	checkReading(got, Reading{Robots: Texts{"bot", "", "a\tb", " bot"}, Branches: Branches{{Branch: "release/1"}, {Repository: "me/app"}, {Repository: "me/app\n", Branch: "two words"}}})
	want := refused{
		"rules[0]": errcode.FieldRequired, "rules[2].title": errcode.FieldMalformed, "robots[1]": errcode.FieldMalformed, "robots[2]": errcode.FieldMalformed, "robots[3]": errcode.FieldMalformed, "rules[3].title": errcode.FieldMalformed,
		"rules[4].title": errcode.FieldMalformed, "rules[5].label": errcode.FieldMalformed, "rules[6].draft": errcode.FieldMalformed, "rules[7].site": errcode.FieldMalformed, "rules[10].title": errcode.FieldMalformed,
		"branches[1].branch": errcode.FieldRequired, "branches[2].branch": errcode.FieldMalformed, "branches[2].repository": errcode.FieldMalformed,
	}
	for path, code := range want {
		if got[path] != code {
			t.Errorf("%s is refused as %q, want %q", path, got[path], code)
		}
	}
	if len(got) != len(want) {
		t.Errorf("refused %v, want %v", got, want)
	}
}

// TestOnlyWhatCountsIsReadAnew saves each section.
func TestOnlyWhatCountsIsReadAnew(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatal(err)
	}
	db := storetest.DB(t, s.All().Part(), settingsapi.Part())
	if err := s.Begin(t.Context(), db, false); err != nil {
		t.Fatal(err)
	}
	heard := make(chan bool, 8)
	if err := s.Open(t.Context(), db, slog.New(slog.DiscardHandler), func(_ *Values, counts bool) { heard <- counts }); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(t.Context()) }()
	if <-heard {
		t.Error("the settings of the start count as a change")
	}
	for name, step := range map[string]struct {
		save   func(ctx context.Context, tx *sqlitestore.Tx) error
		counts bool
	}{
		"log": {save: func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := s.log.Change(ctx, tx, "kim", func(v *Log) error { v.Level = "debug"; return nil })
			return err
		}},
		"reading": {counts: true, save: func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := s.reading.Change(ctx, tx, "kim", func(v *Reading) error { v.IdleDays = 7; return nil })
			return err
		}},
		"store": {counts: true, save: func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := s.space.Change(ctx, tx, "kim", func(v *Space) error { v.MaxMiB = 1024; return nil })
			return err
		}},
		"history": {save: func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := s.history.Change(ctx, tx, "kim", func(v *History) error { v.Runs = 365; return nil })
			return err
		}},
		"left out": {counts: true, save: func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := s.leftOut.Change(ctx, tx, "kim", func(v *LeftOut) error {
				v.Rules = Rules{{Kind: Any, Draft: EitherWay, Author: "x"}}
				return nil
			})
			return err
		}},
	} {
		if err := db.Save(t.Context(), step.save); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if counts := <-heard; counts != step.counts {
			t.Errorf("%s: counts %v, want %v", name, counts, step.counts)
		}
	}
	if d := s.Now().HistoryFor(); d != 365*24*time.Hour {
		t.Errorf("the history reaches %v back, want a year", d)
	}
	if n := s.Now().MaxBytes(); n != 1<<30 {
		t.Errorf("the store may have %d bytes, want a GiB", n)
	}
}

// TestAHistoryNobodyCanReadStays opens a store in which the length of the history is a word,
// and one in which it is too short: neither deletes a day until somebody has saved it again.
func TestAHistoryNobodyCanReadStays(t *testing.T) {
	for name, body := range map[string]string{"a word": `{"runs_days":"always","actions_days":365}`, "none": `{"runs_days":0,"actions_days":365}`} {
		t.Run(name, func(t *testing.T) {
			s, err := New()
			if err != nil {
				t.Fatal(err)
			}
			db := storetest.DB(t, s.All().Part(), settingsapi.Part())
			if err := db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, "insert into settings_sections values('history', ?, 'made-up-tag-of-26-letters0', '', '', 'kim', 1, null)", body)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := s.Open(t.Context(), db, slog.New(slog.DiscardHandler), func(*Values, bool) {}); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close(t.Context()) }()
			if v := s.Now(); !v.KeepsAll || v.HistoryFor() < 50*365*24*time.Hour || v.ActionsFor() < 50*365*24*time.Hour {
				t.Errorf("the history reaches %v and %v back, want everything kept", v.HistoryFor(), v.ActionsFor())
			}
		})
	}
}

// TestADayBeginsWhereItIsSet reads the time zone before anybody has chosen one, chooses one,
// and has one stored that this version does not know.
func TestADayBeginsWhereItIsSet(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatal(err)
	}
	db, heard := storetest.DB(t, s.All().Part(), settingsapi.Part()), make(chan bool, 8)
	if err := s.Begin(t.Context(), db, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(t.Context(), db, slog.New(slog.DiscardHandler), func(*Values, bool) { heard <- true }); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(t.Context()) }()
	<-heard
	if got := s.Place(); got != time.Local {
		t.Errorf("a day begins in %v, want the container's own zone", got)
	}
	for _, tc := range []struct {
		name settingsapi.TimeZone
		want string
	}{{"Asia/Tokyo", "Asia/Tokyo"}, {"Nowhere/AtAll", time.Local.String()}} {
		if err := db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.ExecContext(ctx, "delete from settings_sections where name = 'general'")
			if err == nil {
				_, err = tx.ExecContext(ctx, "insert into settings_sections values('general', ?, 'made-up-tag-of-26-letters0', '', '', 'kim', 1, null)", `{"time_zone":"`+string(tc.name)+`"}`)
			}
			if err == nil {
				_, err = tx.Changed(ctx, "settings.general")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		<-heard
		if got := s.Place().String(); got != tc.want {
			t.Errorf("with %s a day begins in %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestAShorterHistoryDeletes(t *testing.T) {
	was := History{Runs: 90, Actions: 90}
	for name, tc := range map[string]struct {
		now  History
		want []string
	}{
		"the same":     {now: was},
		"longer":       {now: History{Runs: 91, Actions: 365}},
		"fewer runs":   {now: History{Runs: 89, Actions: 365}, want: []string{"runs_days"}},
		"both shorter": {now: History{Runs: 7, Actions: 7}, want: []string{"runs_days", "actions_days"}},
	} {
		if got := shorter(was, tc.now); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v delete something, want %v", name, got, tc.want)
		}
	}
}
