package obs

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/measure/v3"
)

const alerts = "../../alerts"

// notAlerted are the codes that no rule reads.
var notAlerted = map[string]string{
	"connection_allowance_used":     "it ends by itself within the hour, and is as the owner wants it",
	"connection_partial":            "a site that gives a list only in part does so for good, and capabilities.list says it",
	"connection_without_encryption": "somebody chose that when they connected the site",
}

// TestTheAlertRulesReadWhatIsServed holds each series and code that a rule reads to
// the page, and each code to a rule or a reason for none.
func TestTheAlertRulesReadWhatIsServed(t *testing.T) {
	alertrules.CheckPromQL(t, alerts, alertrules.PromQL{
		Build: func(t testing.TB, read alertrules.ConditionRead) *measure.Registry {
			t.Helper()
			return New("v4.0.0-test", &Source{
				Conditions: read,
				Readings: func(context.Context) ([]Reading, error) {
					return []Reading{{Connection: "home", Last: time.Now(), Deadline: time.Now()}}, nil
				},
			}).registry
		},
		Read: func(context.Context) ([]health.Condition, map[string][]string, error) {
			return []health.Condition{{Code: "store_unavailable", ID: "accounts", Level: health.LevelProblem, Since: time.Now().UTC().Truncate(time.Second)}}, map[string][]string{"connection": {"home"}, "file": {"accounts"}}, nil
		},
		Codes: status.Codes, NoRule: notAlerted,
		Released: map[string]string{"ForgeScoutDown": "", "ForgeScoutProblem": "", "ForgeScoutWarning": "", "ForgeScoutReadingStalled": "", "ForgeScoutScanDegraded": "ForgeScoutProblem", "ForgeScoutScanStalled": "ForgeScoutReadingStalled"},
	})
}

// TestTheAlertRulesTellProblemsFromWarnings holds the two lists of codes to the level
// each code has.
func TestTheAlertRulesTellProblemsFromWarnings(t *testing.T) {
	rules := alertrules.Load(t, alerts+"/promql.yaml")
	for alert, level := range map[string]health.Level{"ForgeScoutProblem": health.LevelProblem, "ForgeScoutWarning": health.LevelWarning} {
		i := slices.IndexFunc(rules, func(r alertrules.Rule) bool { return r.Alert == alert })
		if i < 0 {
			t.Fatalf("there is no %s", alert)
		}
		_, list, _ := strings.Cut(rules[i].Expr, `code=~"`)
		list, _, _ = strings.Cut(list, `"`)
		for _, c := range status.Codes {
			want := c.Level == level && notAlerted[c.Name] == ""
			if got := slices.Contains(strings.Split(list, "|"), c.Name); got != want {
				t.Errorf("%s has %s: %v, want %v", alert, c.Name, got, want)
			}
		}
	}
}
