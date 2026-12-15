package wirespec_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/httpwire"
)

// rows are every row the table declares, by name: forge-scout's own,
// each in its place.
var rows = map[string]string{
	"api.document.get":                  "GET /openapi.json",
	"api.reference.get":                 "GET /reference",
	"api.catalog.get":                   "GET /.well-known/api-catalog",
	"status.get":                        "GET /status",
	"status.codes.get":                  "GET /status/codes",
	"needs.list":                        "GET /needs",
	"pulls.list":                        "GET /pulls",
	"pulls.get":                         "GET /pulls/{id}",
	"issues.list":                       "GET /issues",
	"issues.get":                        "GET /issues/{id}",
	"workflows.list":                    "GET /workflows",
	"workflows.get":                     "GET /workflows/{id}",
	"alerts.list":                       "GET /alerts",
	"repositories.list":                 "GET /repositories",
	"labels.list":                       "GET /repositories/{id}/labels",
	"owners.list":                       "GET /owners",
	"mutes.list":                        "GET /mutes",
	"actions.list":                      "GET /actions",
	"frames.runs_per_day.get":           "GET /frames/runs-per-day",
	"frames.failing_repositories.get":   "GET /frames/failing-repositories",
	"frames.open_items.get":             "GET /frames/open-items",
	"frames.code_scanning_severity.get": "GET /frames/code-scanning-severity",
	"connections.list":                  "GET /connections",
	"connections.get":                   "GET /connections/{id}",
	"connections.check":                 "POST /connections/check",
	"connections.accept_account":        "POST /connections/{id}/accept-account",
	"pulls.merge":                       "POST /pulls/{id}/merge",
	"pulls.arm":                         "POST /pulls/{id}/arm",
	"pulls.cancel_auto_merge":           "POST /pulls/{id}/cancel-auto-merge",
	"pulls.close":                       "POST /pulls/{id}/close",
	"pulls.reopen":                      "POST /pulls/{id}/reopen",
	"pulls.rerun_failed":                "POST /pulls/{id}/rerun-failed",
	"pulls.labels":                      "POST /pulls/{id}/labels",
	"issues.close":                      "POST /issues/{id}/close",
	"issues.reopen":                     "POST /issues/{id}/reopen",
	"issues.labels":                     "POST /issues/{id}/labels",
	"runs.rerun_failed":                 "POST /workflows/{id}/rerun-failed",
}

func TestTableRows(t *testing.T) {
	t.Parallel()
	d := derived(t)
	if d.Prefix != "/api" {
		t.Errorf("Prefix = %q, want /api", d.Prefix)
	}
	seen := map[string]bool{}
	for _, ep := range d.Endpoints {
		seen[ep.Name] = true
		if want, ok := rows[ep.Name]; !ok {
			t.Errorf("%s is not a row of the table", ep.Name)
		} else if got := ep.Method + " " + ep.Path; got != want {
			t.Errorf("%s is %s, want %s", ep.Name, got, want)
		}
	}
	for name := range rows {
		if !seen[name] {
			t.Errorf("the table has no %s row", name)
		}
	}
}

// TestRowAccess holds each row to its access: every GET reads, the acts
// operate, connections.check, which tests a token, is admin,
// connections.accept_account is a person's recent session alone, and only
// the API's own description rows are public.
func TestRowAccess(t *testing.T) {
	t.Parallel()
	for _, ep := range derived(t).Endpoints {
		want := httpwire.Access{Class: httpwire.Scoped, Scope: "read", Schemes: []string{"session", "key"}}
		switch {
		case strings.HasPrefix(ep.Name, "api."):
			want = httpwire.Access{Class: httpwire.Public}
		case ep.Name == "connections.check":
			want.Scope = "admin"
		case ep.Name == "connections.accept_account":
			want = httpwire.Access{Class: httpwire.Session, Schemes: []string{"session"}, PersonOnly: true, RecentAuth: httpwire.RecentStepUp}
			if !slices.Equal(ep.PersonActions, []string{"outbound_connect"}) {
				t.Errorf("%s lists PersonActions %v, want [outbound_connect]", ep.Name, ep.PersonActions)
			}
		case ep.Method != http.MethodGet:
			want.Scope = "operate"
		}
		if !reflect.DeepEqual(ep.Access, want) {
			t.Errorf("%s admits %+v, want %+v", ep.Name, ep.Access, want)
		}
		if ep.Keyed {
			t.Errorf("%s is Keyed; no forge-scout row takes an idempotency key", ep.Name)
		}
	}
}

// TestWritesHoldNoOutcomeUnknown keeps outcome_unknown off every union
// until the store owner that answers it joins the table.
func TestWritesHoldNoOutcomeUnknown(t *testing.T) {
	t.Parallel()
	for _, ep := range derived(t).Endpoints {
		if slices.Contains(ep.Errors, "outcome_unknown") {
			t.Errorf("%s's union holds outcome_unknown", ep.Name)
		}
	}
}

// TestListsTakeTheOwnerFilter holds every list of items, repositories,
// mutes and acts to the owner filter, the one narrowing by source.
func TestListsTakeTheOwnerFilter(t *testing.T) {
	t.Parallel()
	exempt := map[string]bool{"owners.list": true, "labels.list": true, "connections.list": true}
	for _, ep := range derived(t).Endpoints {
		if !ep.List || exempt[ep.Name] {
			continue
		}
		f, ok := ownerField(ep.Query)
		if !ok {
			t.Errorf("%s takes no owner filter", ep.Name)
		} else if f.Type != reflect.TypeFor[wire.Owners]() {
			t.Errorf("%s's owner filter is %v, want wire.Owners", ep.Name, f.Type)
		}
	}
	if !(wire.Owners{}).Set() {
		t.Error("the owner filter is not a set")
	}
}

func ownerField(t reflect.Type) (reflect.StructField, bool) {
	for _, f := range reflect.VisibleFields(t) {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name == "owner" {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// TestRowCodesAreForgeScouts keeps each row's own codes to forge-scout's
// set, so each has its remediation, and httpwire's invalid_body and
// action_unresolved; the latter only on the acts that wait for an earlier
// act to settle, which close, reopen and labels never do.
func TestRowCodesAreForgeScouts(t *testing.T) {
	t.Parallel()
	specs := wire.Specs()
	waits := []string{"pulls.arm", "pulls.cancel_auto_merge", "pulls.merge", "pulls.rerun_failed", "runs.rerun_failed"}
	var unresolved []string
	for _, ep := range derived(t).Endpoints {
		for _, c := range ep.Codes {
			if c == httpwire.CodeActionUnresolved {
				unresolved = append(unresolved, ep.Name)
			} else if _, ok := specs[c]; !ok && c != httpwire.CodeInvalidBody {
				t.Errorf("%s answers %s, which is not forge-scout's", ep.Name, c)
			}
		}
	}
	if slices.Sort(unresolved); !slices.Equal(unresolved, waits) {
		t.Errorf("rows answering action_unresolved are %v, want %v", unresolved, waits)
	}
	for c, s := range specs {
		if strings.TrimSpace(s.Remediation) == "" {
			t.Errorf("%s has no remediation", c)
		}
	}
}

// TestEnumDocsNameEachValue holds every enum of package wire, each type
// that declares Values, to a doc comment naming each of its values, which
// the document carries.
func TestEnumDocsNameEachValue(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../wire/*.go")
	if err != nil {
		t.Fatal(err)
	}
	docs := map[string]string{}
	var declared []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok == token.TYPE {
					for _, s := range d.Specs {
						docs[s.(*ast.TypeSpec).Name.Name] = d.Doc.Text()
					}
				}
			case *ast.FuncDecl:
				if d.Name.Name == "Values" && d.Recv != nil {
					declared = append(declared, fmt.Sprint(d.Recv.List[0].Type))
				}
			}
		}
	}
	for _, name := range declared {
		if !slices.ContainsFunc(wire.Enums(), func(t reflect.Type) bool { return t.Name() == name }) {
			t.Errorf("%s declares Values but is not in wire.Enums", name)
		}
	}
	for _, et := range wire.Enums() {
		e, ok := reflect.TypeAssert[interface{ Values() []string }](reflect.Zero(et))
		if !ok {
			t.Errorf("%s has no Values", et.Name())
			continue
		}
		for _, v := range e.Values() {
			if !strings.Contains(docs[et.Name()], strings.TrimPrefix(v, "-")) {
				t.Errorf("%s's doc does not name %q", et.Name(), v)
			}
		}
	}
}
