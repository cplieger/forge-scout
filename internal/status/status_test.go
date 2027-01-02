package status_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/settingsapi"
)

func TestTheListOfCodesIsWhole(t *testing.T) {
	if err := status.Codes.Validate(); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(status.Codes.Names(), sqlitestore.CondUnknown) {
		t.Error("the list has the code with which forge-scout ends")
	}
}

// TestWhatIsWrong derives the conditions of one connection, one file or the
// certificates, each of which the list has to describe.
func TestWhatIsWrong(t *testing.T) {
	at := func(minute int) *time.Time { return new(time.Date(2026, 12, 1, 8, minute, 0, 0, time.UTC)) }
	conn := func(change func(d *connections.Doc)) *status.Facts {
		d := connections.Doc{ID: "home", WebURL: "https://github.com", Token: connections.CredentialSet, CreatedAt: *at(0)}
		d.Reading = connections.Progress{State: connections.StateCurrent, ReadAt: at(1), NextAt: at(5)}
		change(&d)
		return &status.Facts{Connections: []connections.Doc{d}}
	}
	reads := func(state connections.State, reason string) *status.Facts {
		return conn(func(d *connections.Doc) {
			d.Reading.State, d.Reading.Reason, d.Reading.Since = state, connections.Name(reason), at(2)
		})
	}
	// stands is a file that says code of itself since 08:06.
	stands := func(f *status.Facts, file, code string) *status.Facts {
		i := slices.IndexFunc(sqlitestore.ConditionCodes(), func(c health.Code) bool { return c.Name == code })
		k := sqlitestore.ConditionCodes()[i]
		c := health.Condition{Code: code, ID: file, Level: k.Level, Since: *at(6)}
		for _, fact := range k.Facts {
			c.Facts.SetNumber(fact.Name, 1)
		}
		f.Files = map[string]sqlitestore.State{file: {Conditions: []health.Condition{c}}}
		return f
	}
	unread := func(f *status.Facts) *status.Facts {
		f.Unread("forge-scout", errors.New("the disk is gone"))
		return f
	}
	for name, tc := range map[string]struct {
		facts *status.Facts
		// want are the codes, each with its id and since when, "?" where nobody knows.
		want string
	}{
		"nothing":                            {facts: conn(func(*connections.Doc) {})},
		"a connection never read":            {facts: conn(func(d *connections.Doc) { d.Reading = connections.Progress{State: connections.StateNone} })},
		"a token the site refuses":           {facts: reads(connections.StateStopped, "unauthorized"), want: "connection_refused home 08:02"},
		"the same, tried again":              {facts: reads(connections.StateFailing, "reconnect_required"), want: "connection_refused home 08:02"},
		"a site that is away":                {facts: reads(connections.StateFailing, "unreachable"), want: "connection_unread home 08:02"},
		"half of the hour is used":           {facts: reads(connections.StateFailing, "half_used"), want: "connection_allowance_used home 08:02"},
		"a list that was cut":                {facts: reads(connections.StatePartial, ""), want: "connection_partial home ?"},
		"a token that does not open":         {facts: conn(func(d *connections.Doc) { d.Token = connections.CredentialMissing }), want: "connection_token_lost home ?"},
		"a site without encryption":          {facts: conn(func(d *connections.Doc) { d.WebURL = "http://git.lan" }), want: "connection_without_encryption home 08:00"},
		"a key file that went away":          {facts: &status.Facts{Key: status.Key{Code: status.KeyFileGone, Path: "/data/keys/forge-scout.key"}}, want: "key_file_gone  ?"},
		"no key file":                        {facts: &status.Facts{Key: status.Key{Code: status.KeyFileMissing, Path: "/data/keys/forge-scout.key"}}, want: "key_file_missing  ?"},
		"a file that does not open":          {facts: &status.Facts{Closed: map[string]error{"accounts": sqlitestore.ErrDamaged}}, want: "store_unreadable accounts ?"},
		"a full file":                        {facts: stands(&status.Facts{}, "accounts", sqlitestore.CondFull), want: "store_limit_reached accounts 08:06"},
		"a save nobody knows the end of":     {facts: stands(&status.Facts{}, "accounts", sqlitestore.CondUnknown)},
		"an address for programs without it": {facts: conn(func(d *connections.Doc) { d.APIURL = "http://git.lan:3000" }), want: "connection_without_encryption home 08:00"},
		"a store that is why, nobody else":   {facts: reads(connections.StateFailing, "store_unavailable"), want: "connection_unread home 08:02"},
		"a store that says it is why":        {facts: stands(reads(connections.StateFailing, "store_unavailable"), "forge-scout", sqlitestore.CondFailing), want: "store_saves_failing forge-scout 08:06"},
		"a store that only warns":            {facts: stands(reads(connections.StateFailing, "store_unavailable"), "forge-scout", sqlitestore.CondNearFull), want: "connection_unread home 08:02, store_limit_near forge-scout 08:06"},
		"a file whose read failed":           {facts: unread(stands(&status.Facts{}, "forge-scout", sqlitestore.CondNearFull)), want: "store_limit_near forge-scout 08:06, store_unreadable forge-scout ?"},
		"a full one whose read failed":       {facts: unread(stands(&status.Facts{}, "forge-scout", sqlitestore.CondFull)), want: "store_limit_reached forge-scout 08:06, store_unreadable forge-scout ?"},
		"a damaged one whose read failed":    {facts: unread(stands(&status.Facts{}, "forge-scout", sqlitestore.CondDamaged)), want: "store_damaged forge-scout 08:06"},
		"backups that fail":                  {facts: &status.Facts{Backups: []health.Condition{{Code: "backup_failed", Level: health.LevelProblem, Since: *at(6)}}}, want: "backup_failed  08:06"},
		"a reading that hangs":               {facts: &status.Facts{Readings: []poll.Reading{{Connection: "home", Deadline: *at(1)}, {Connection: "work", Deadline: time.Now()}, {Connection: "off"}}}, want: "connection_stalled home 08:11"},
		"a certificate that was not renewed": {facts: &status.Facts{Ports: []health.Condition{{Code: "tls_reissue_failed", Level: health.LevelProblem, Since: *at(4)}}}, want: "tls_reissue_failed  08:04"},
	} {
		w := &status.Watch{Read: func(context.Context) (*status.Facts, error) { return tc.facts, nil }}
		began := time.Now().UTC().Truncate(time.Second)
		got, _, err := w.Now(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for i := range got {
			if err := status.Codes.Check(got[i]); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if red := got[i].Code == "store_unreadable"; got[i].Unhealthy != red {
				t.Errorf("%s: %s turns the container red: %v, want %v", name, got[i].Code, got[i].Unhealthy, red)
			}
			since := got[i].Since.Format("15:04")
			if !got[i].Since.Before(began) {
				since = "?"
			}
			lines = append(lines, got[i].Code+" "+got[i].ID+" "+since)
		}
		if text := strings.Join(lines, ", "); text != tc.want {
			t.Errorf("%s = %q, want %q", name, text, tc.want)
		}
	}
}

// TestAConditionKeepsItsBeginning looks at a connection that is cut, that is whole and that is
// cut again: only where nobody else says since when, the watch remembers it.
func TestAConditionKeepsItsBeginning(t *testing.T) {
	state := connections.StatePartial
	w := &status.Watch{Read: func(context.Context) (*status.Facts, error) {
		d := connections.Doc{ID: wire.ConnectionID("home"), Token: connections.CredentialSet}
		d.Reading.State = state
		return &status.Facts{Files: map[string]sqlitestore.State{"accounts": {}}, Connections: []connections.Doc{d}}, nil
	}}
	since := func() time.Time {
		t.Helper()
		all, things, err := w.All(t.Context())
		if err != nil || !slices.Equal(things["store_file"], []string{"accounts"}) || !slices.Equal(things["connection"], []string{"home"}) {
			t.Fatalf("All = %v, %v, %v", all, things, err)
		}
		if len(all) == 0 {
			return time.Time{}
		}
		return all[0].Since
	}
	first := since()
	time.Sleep(1100 * time.Millisecond)
	if again := since(); first.IsZero() || !again.Equal(first) {
		t.Errorf("it holds since %v and then since %v", first, again)
	}
	state = connections.StateCurrent
	if at := since(); !at.IsZero() {
		t.Errorf("whole, it still holds since %v", at)
	}
	state = connections.StatePartial
	if again := since(); !again.After(first) {
		t.Errorf("it holds anew since %v, as before", again)
	}
}

// TestWhatNobodyCanTellIsNotOver has a file nearly full, then a disk that does not answer, then
// one that has room.
func TestWhatNobodyCanTellIsNotOver(t *testing.T) {
	near := health.Condition{Code: sqlitestore.CondNearFull, ID: "accounts", Level: health.LevelWarning, Since: time.Now()}
	var state sqlitestore.State
	w := &status.Watch{Read: func(context.Context) (*status.Facts, error) {
		return &status.Facts{Files: map[string]sqlitestore.State{"accounts": state}}, nil
	}}
	for i, step := range []struct {
		state sqlitestore.State
		want  int
	}{
		{sqlitestore.State{Conditions: []health.Condition{near}}, 1},
		{sqlitestore.State{Unasked: []string{sqlitestore.CondNearFull}}, 1},
		{sqlitestore.State{Unasked: []string{sqlitestore.CondNearFull}}, 1},
		{sqlitestore.State{}, 0},
		{sqlitestore.State{Unasked: []string{sqlitestore.CondNearFull}}, 0},
	} {
		state = step.state
		if all, unasked, err := w.Now(t.Context()); err != nil || len(all) != step.want || !slices.Equal(unasked, state.Unasked) {
			t.Errorf("look %d: %v and %v, %v, want %d and %v", i, all, unasked, err, step.want, state.Unasked)
		}
	}
}

// TestAStoreThatDoesNotAnswerEndsNothing has the connections and the settings unread for a
// look, and then read again without fault.
func TestAStoreThatDoesNotAnswerEndsNothing(t *testing.T) {
	facts := &status.Facts{Connections: []connections.Doc{{ID: "home", Token: connections.CredentialSet, APIURL: "http://git.lan"}}, Settings: []health.Condition{{Code: settingsapi.CondUnconfirmed, Level: health.LevelWarning}}}
	w := &status.Watch{Read: func(context.Context) (*status.Facts, error) { return facts, nil }}
	first, _, err := w.Now(t.Context())
	if err != nil || len(first) < 2 {
		t.Fatalf("Setup: %v, %v", first, err)
	}
	facts = &status.Facts{Unasked: append(status.OfConnections(), settingsapi.CondUnconfirmed)}
	if all, unasked, err := w.Now(t.Context()); err != nil || !reflect.DeepEqual(all, first) || !slices.Equal(unasked, facts.Unasked) {
		t.Errorf("unread: %v, %v, %v, want %v still", all, unasked, err, first)
	}
	facts = &status.Facts{}
	if all, _, err := w.Now(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("read again: %v, %v, want nothing", all, err)
	}
}
