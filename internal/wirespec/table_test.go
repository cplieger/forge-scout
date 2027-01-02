package wirespec_test

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/access/accesswire/accesswiretest"
	"github.com/cplieger/access/account"
	"github.com/cplieger/forge-scout/docs"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/act"
	"github.com/cplieger/forge-scout/internal/backups"
	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/settings"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// table is forge-scout's own calls.
func table(t *testing.T) *httpwire.Table {
	t.Helper()
	conns, err := connections.New(&connections.Config{Store: keep.New(nil), Keys: &sealed.Sealer{}, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	rounds := poll.NewRounds(&poll.Config{})
	calls, err := conns.Calls(rounds.Standing, rounds.Judge)
	if err != nil {
		t.Fatal(err)
	}
	chosen, err := settings.New()
	if err != nil {
		t.Fatal(err)
	}
	files, err := store.Closed(&store.Config{Data: t.TempDir(), Version: "4.0.0", Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	nobody := func(context.Context) string { return "" }
	kept, err := backups.Calls(&backups.Config{Files: files, Section: chosen.Backups(), Who: nobody, Restart: func() {}})
	if err != nil {
		t.Fatal(err)
	}
	signIn, _, err := accounts.SignIn(&accounts.WayIn{})
	if err != nil {
		t.Fatal(err)
	}
	choices, err := signIn.Adapter(&account.Service{}, chosen.Set(nobody, func(context.Context, string) bool { return false }, kept, kept.Apply, conns.Table()))
	if err != nil {
		t.Fatal(err)
	}
	waits, err := view.NewNeeds(files.Set, func(context.Context) ([]health.Condition, []string, error) { return nil, nil, nil }, func(context.Context) (int64, string) { return 0, "" })
	if err != nil {
		t.Fatal(err)
	}
	return wirespec.Table(nil, append(calls, rounds.Calls(), (&view.View{Store: keep.New(storetest.DB(t, keep.Parts()...))}).Calls(), waits.Adapter(), choices, (&act.Service{}).Calls(), kept.Adapter())...)
}

// TestWhoMayCallWhat sends every call as every kind of caller: nobody, people and
// keys with and without the right, with an old and a fresh sign-in.
func TestWhoMayCallWhat(t *testing.T) {
	rate, err := httpserver.NewKeyedRateLimiter(httpserver.KeyedRate{Burst: 1000})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := sealed.OpenKeyFile(t.Context(), filepath.Join(t.TempDir(), "keys", "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = keys.Close() })
	if err := keys.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	api := table(t)
	api.Adapters = api.Adapters[1:] // without the document, whose calls ask nobody
	httpwiretest.AccessMatrix(t, api, accesswiretest.Guard(t, accounts.Rights()), accesswiretest.Credentials(t, accounts.Rights()), accesswiretest.Expect,
		httpwire.WithSchema(docs.OpenAPI), httpwire.WithSealer(keys.Sealer()), httpwire.WithKeyRate(rate),
		httpwire.WithCursorOwner(func(p httpwire.Principal) string { return cmp.Or(p.Hint(), p.Credential()) }))
}

// TestTheRightEachCallAsksFor holds the calls that change something to the list a
// person agreed to. Those of the connections ask further: without the right to change them
// a person has their own accounts alone (internal/connections).
func TestTheRightEachCallAsksFor(t *testing.T) {
	derived, err := httpwire.Derive(table(t), accesswiretest.Guard(t, accounts.Rights()).Codes)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"pulls.close": "triage", "pulls.reopen": "triage", "pulls.labels": "triage", "pulls.rerun_failed": "triage", "issues.close": "triage", "issues.reopen": "triage", "issues.labels": "triage",
		"runs.rerun_failed": "triage", "workflows.enable": "triage", "batches.act": "triage", "batches.merge": "merge", "jobs.cancel": "view", "pulls.merge": "merge", "pulls.arm": "merge", "pulls.cancel_auto_merge": "merge",
		"connections.save": "view", "connections.refresh": "triage", "needs.mute": "triage", "needs.unmute": "triage", "needs.seen": "view, a person",
		"forge.detect": "view, confirmed", "forge.test": "view, confirmed", "forge.connect": "view, confirmed", "forge.delete": "view, confirmed",
		"backups.make": "settings", "settings.backups.get": "view", "backups.attempts.get": "settings", "backups.runs.delete": "users, a person, signed in anew", "backups.restore": "users, a person, signed in anew",
		"backups.back": "users, a person, signed in anew", "backups.settings": "users, a person, signed in anew", "backups.withdraw": "users, a person, signed in anew", "backups.folders": "settings", "backups.move": "settings",
		"forge.device.begin": "view, confirmed", "forge.device.read": "view, confirmed", "forge.device.cancel": "view, confirmed",
	}
	for i := range derived.Endpoints {
		e := &derived.Endpoints[i]
		if e.Access.Class == httpwire.Public {
			if e.Method != http.MethodGet || !slices.Contains([]string{"document.get", "document.version", "document.reference", "document.api_catalog"}, e.Name) {
				t.Errorf("%s asks nobody who they are", e.Name)
			}
			continue
		}
		if setup := accesswire.SetupAccess(); reflect.DeepEqual(e.Access, setup) {
			if !strings.HasPrefix(e.Name, "backups.setup.") {
				t.Errorf("%s asks for the code of the setup alone", e.Name)
			}
			continue
		}
		got := []string{e.Access.Scope}
		if e.Access.Class == httpwire.Session {
			got = append(got, "a person")
		}
		switch e.Access.RecentAuth {
		case httpwire.RecentStepUp:
			got = append(got, "confirmed")
		case httpwire.RecentFullSignIn:
			got = append(got, "signed in anew")
		}
		right := cmp.Or(want[e.Name], "view")
		if strings.HasPrefix(e.Name, "settings.") && want[e.Name] == "" {
			right = "settings"
		}
		// How people sign in, an owner alone changes.
		switch saves := strings.HasSuffix(e.Name, ".save") || e.Name == "signin.import"; {
		case !strings.HasPrefix(e.Name, "signin."):
		case strings.HasSuffix(e.Name, ".check"):
			right = "owner, a person"
		case saves:
			right = "owner, a person, signed in anew"
		default:
			right = "settings"
		}
		if text := strings.Join(got, ", "); text != right {
			t.Errorf("%s asks for %s, want %s", e.Name, text, right)
		}
		delete(want, e.Name)
	}
	if len(want) > 0 {
		t.Errorf("no such calls: %v", want)
	}
}
