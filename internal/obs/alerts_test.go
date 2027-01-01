package obs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/measure/v3"
)

const alerts = "../../alerts"

// notAlerted are the codes that no rule reads.
var notAlerted = map[string]string{
	"connection_allowance_used":     "it ends by itself within the hour, and is as the owner wants it",
	"connection_without_encryption": "somebody chose that when they connected the site",
	"connection_stalled":            "ForgeScoutReadingStalled reads its deadline",
}

// quiet are the lines at ERROR that the alert on all of them leaves out.
var quiet = map[string]string{
	"condition.state.began":         "the alert of the condition rings",
	"condition.state.changed":       "the alert of the condition rings",
	"condition.state.stands":        "the alert of the condition rings",
	"store.data.missing":            "ForgeScoutStoreFault has it as store_lost",
	"store.file.open_failed":        "ForgeScoutStoreFault has it as store_unavailable",
	"store.file.unread":             "ForgeScoutStoreFault has it as store_unavailable",
	"store.key.wrong":               "ForgeScoutStoreFault has it as the condition of the key file",
	"sqlitestore.file.not_in_place": "ForgeScoutStoreFault has it as store_gone",
	"sqlitestore.damage.found":      "ForgeScoutStoreFault has it as store_damaged",
	"backup.failed":                 "ForgeScoutProblem has it as backup_failed, once the tries after it have failed too",
	"backup.remove_failed":          "ForgeScoutNeedsYou has it as backup_old_stay",
	"access.sweep.failures_failed":  "the store takes no save then, and ForgeScoutStoreFault has that",
}

// TestTheAlertRulesReadWhatIsServed holds each series and code that a rule reads to
// the page, and each code to a rule or a reason for none.
func TestTheAlertRulesReadWhatIsServed(t *testing.T) {
	alertrules.CheckPromQL(t, alerts, alertrules.PromQL{
		Build: func(t testing.TB, read alertrules.ConditionRead) *measure.Registry {
			t.Helper()
			return New("v4.0.0-test", &Source{
				Failed:     measure.NewErrorsLogged(),
				Conditions: read,
				Readings: func() []poll.Reading {
					return []poll.Reading{{Connection: "home", Last: time.Now(), Deadline: time.Now()}}
				},
			}).registry
		},
		Read: func(context.Context) ([]health.Condition, map[string][]string, error) {
			return []health.Condition{{Code: "store_unavailable", ID: "accounts", Level: health.LevelProblem, Since: time.Now().UTC().Truncate(time.Second)}}, map[string][]string{"connection": {"home"}, "store_file": {"accounts"}}, nil
		},
		Codes: status.Codes, NoRule: notAlerted, QuietErrors: quiet,
		Released: map[string]string{"ForgeScoutDown": "", "ForgeScoutStoreFault": "", "ForgeScoutProblem": "", "ForgeScoutNeedsYou": "", "ForgeScoutErrorLogged": "", "ForgeScoutRestarting": "", "ForgeScoutReadingStalled": "", "ForgeScoutScanDegraded": "ForgeScoutProblem", "ForgeScoutScanStalled": "ForgeScoutReadingStalled"},
	})
}

// TestTheAlertRulesTellProblemsFromWarnings holds the lists of codes to the level each code
// has, and what is in danger to the rule that does not wait.
func TestTheAlertRulesTellProblemsFromWarnings(t *testing.T) {
	rules := alertrules.Load(t, alerts+"/promql.yaml")
	in := map[string]string{}
	for _, r := range rules {
		_, list, _ := strings.Cut(r.Expr, `code=~"`)
		list, _, _ = strings.Cut(list, `"`)
		for c := range strings.SplitSeq(list, "|") {
			if c != "" && in[c] != "" {
				t.Errorf("%s is in %s and in %s", c, in[c], r.Alert)
			}
			in[c] = r.Alert
		}
	}
	for _, c := range status.Codes {
		want := "ForgeScoutNeedsYou"
		switch {
		case notAlerted[c.Name] != "":
			want = ""
		case strings.HasPrefix(c.Name, "key_file_"), c.Level == health.LevelProblem && strings.HasPrefix(c.Name, "store_") && c.Name != "store_limit_reached":
			want = "ForgeScoutStoreFault"
		case c.Level == health.LevelProblem:
			want = "ForgeScoutProblem"
		}
		if in[c.Name] != want {
			t.Errorf("%s is in %q, want %q", c.Name, in[c.Name], want)
		}
	}
}
