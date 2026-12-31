package status_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
)

func TestTheListOfCodesIsWhole(t *testing.T) {
	if err := status.Codes.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, c := range sqlitestore.Conditions() {
		if c != sqlitestore.CondUnknown && !slices.Contains(status.Codes.Names(), c) { // forge-scout ends with that one
			t.Errorf("a file can say %s, and the list lacks it", c)
		}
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
	file := func(s sqlitestore.State) *status.Facts {
		s.DiskBytes = 1 << 40
		return &status.Facts{Files: map[string]sqlitestore.State{"accounts": s}}
	}
	own := func(f *status.Facts, s sqlitestore.State) *status.Facts {
		s.DiskBytes = 1 << 40
		f.Files = map[string]sqlitestore.State{"forge-scout": s}
		return f
	}
	unread := func(f *status.Facts) *status.Facts {
		f.Unread("forge-scout")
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
		"no key file":                        {facts: &status.Facts{Keyless: "/data/keys/forge-scout.key"}, want: "key_file_missing  ?"},
		"a file that does not open":          {facts: &status.Facts{Closed: []string{"accounts"}}, want: "store_unavailable accounts ?"},
		"a full file":                        {facts: file(sqlitestore.State{Bytes: 100, MaxBytes: 100}), want: "store_limit_reached accounts ?"},
		"a file nearly full":                 {facts: file(sqlitestore.State{Bytes: 85, MaxBytes: 100}), want: "store_limit_near accounts ?"},
		"a save nobody knows the end of":     {facts: file(sqlitestore.State{Unknown: true})},
		"an address for programs without it": {facts: conn(func(d *connections.Doc) { d.APIURL = "http://git.lan:3000" }), want: "connection_without_encryption home 08:00"},
		"a store that is why, nobody else":   {facts: reads(connections.StateFailing, "store_unavailable"), want: "connection_unread home 08:02"},
		"a store that says it is why":        {facts: own(reads(connections.StateFailing, "store_unavailable"), sqlitestore.State{FailingSince: *at(6)}), want: "store_saves_failing forge-scout 08:06"},
		"a store that only warns":            {facts: own(reads(connections.StateFailing, "store_unavailable"), sqlitestore.State{Bytes: 85, MaxBytes: 100}), want: "connection_unread home 08:02, store_limit_near forge-scout ?"},
		"a file whose read failed":           {facts: unread(own(&status.Facts{}, sqlitestore.State{Bytes: 85, MaxBytes: 100})), want: "store_limit_near forge-scout ?, store_unavailable forge-scout ?"},
		"a full one whose read failed":       {facts: unread(own(&status.Facts{}, sqlitestore.State{Bytes: 100, MaxBytes: 100})), want: "store_limit_reached forge-scout ?"},
		"a disk that refuses saves":          {facts: file(sqlitestore.State{FailingSince: *at(6)}), want: "store_saves_failing accounts 08:06"},
		"a reading that hangs":               {facts: &status.Facts{Readings: []poll.Reading{{Connection: "home", Deadline: *at(1)}, {Connection: "work", Deadline: time.Now()}, {Connection: "off"}}}, want: "connection_stalled home 08:11"},
		"a long log":                         {facts: file(sqlitestore.State{LogBytes: 1 << 30}), want: "store_log_long accounts ?"},
		"a root near its end":                {facts: &status.Facts{Certs: &httpserver.CertFacts{RootFinalWindowSince: *at(3), RootNotAfter: *at(9)}}, want: "tls_root_expiring  08:03"},
		"a certificate that was not renewed": {facts: &status.Facts{Certs: &httpserver.CertFacts{ReissueFailedSince: *at(4)}}, want: "tls_reissue_failed  08:04"},
	} {
		w := &status.Watch{Read: func(context.Context) (*status.Facts, error) { return tc.facts, nil }}
		began := time.Now().UTC().Truncate(time.Second)
		got, err := w.Now(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for i := range got {
			if err := status.Codes.Check(got[i]); err != nil {
				t.Errorf("%s: %v", name, err)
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

// TestAConditionKeepsItsBeginning looks three times at a file that is full, that is
// not, and that is again.
func TestAConditionKeepsItsBeginning(t *testing.T) {
	s := sqlitestore.State{Bytes: 100, MaxBytes: 100, DiskBytes: 1 << 40}
	w := &status.Watch{Read: func(context.Context) (*status.Facts, error) {
		return &status.Facts{Files: map[string]sqlitestore.State{"accounts": s}, Connections: []connections.Doc{{ID: wire.ConnectionID("home"), Token: connections.CredentialSet}}}, nil
	}}
	since := func() time.Time {
		t.Helper()
		all, things, err := w.All(t.Context())
		if err != nil || !slices.Equal(things["file"], []string{"accounts"}) || !slices.Equal(things["connection"], []string{"home"}) {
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
	s.Bytes = 1
	if at := since(); !at.IsZero() {
		t.Errorf("with room it still holds since %v", at)
	}
	s.Bytes = 100
	if again := since(); !again.After(first) {
		t.Errorf("full again it holds since %v, want a new beginning after %v", again, first)
	}
	w.Read = func(context.Context) (*status.Facts, error) { return nil, errors.New("no") }
	if _, err := w.Now(t.Context()); err == nil {
		t.Error("facts that cannot be read are no news")
	}
}
