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
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
)

// guardSpecs are the refusals a guard over the table's Access answers,
// named as access's guard names them, until the table derives under it.
var guardSpecs = map[errcode.Code]httpwire.Spec{
	"auth_required":       {Status: http.StatusUnauthorized, Remediation: "Sign in, or send an API key.", NoEffect: true, PreLookup: true},
	"auth_key_invalid":    {Status: http.StatusUnauthorized, Remediation: "Send a key that is valid.", NoEffect: true, PreLookup: true},
	"auth_scope_required": {Status: http.StatusForbidden, Remediation: "Send a key with the row's scope.", NoEffect: true, PreLookup: true},
	"auth_forbidden":      {Status: http.StatusForbidden, Remediation: "Ask the owner for access.", NoEffect: true, PreLookup: true},
}

func guardCodes(a httpwire.Access) []errcode.Code {
	if a.Class == httpwire.Public {
		return nil
	}
	return []errcode.Code{"auth_required", "auth_key_invalid", "auth_scope_required", "auth_forbidden"}
}

func derived(t *testing.T) *httpwire.Table {
	t.Helper()
	c, err := httpwire.NewCatalog(wire.Specs(), guardSpecs)
	if err != nil {
		t.Fatalf("NewCatalog: %v", err)
	}
	d, err := httpwire.Derive(wirespec.Table(c), guardCodes)
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	return d
}

// rows are every row the table declares, by name: forge-scout's own,
// each in its place.
var rows = map[string]string{
	"openapi.get":                       "GET /openapi.json",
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

// TestRowAccess holds each row to its scope: every GET and
// connections.check's test of a token reads, the acts operate, and only
// the document is public.
func TestRowAccess(t *testing.T) {
	t.Parallel()
	for _, ep := range derived(t).Endpoints {
		want := httpwire.Access{Class: httpwire.Scoped, Scope: "read", Schemes: []string{"session", "api_key"}}
		switch {
		case ep.Name == "openapi.get":
			want = httpwire.Access{Class: httpwire.Public}
		case ep.Name == "connections.check":
			want.Scope = "admin"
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
	exempt := map[string]bool{"owners.list": true, "labels.list": true}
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
// set, invalid_body aside, so each has its remediation.
func TestRowCodesAreForgeScouts(t *testing.T) {
	t.Parallel()
	specs := wire.Specs()
	for _, ep := range derived(t).Endpoints {
		for _, c := range ep.Codes {
			if _, ok := specs[c]; !ok && c != "invalid_body" {
				t.Errorf("%s answers %s, which is not forge-scout's", ep.Name, c)
			}
		}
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
		if !slices.ContainsFunc(enums, func(e enumCase) bool { return e.name == name }) {
			t.Errorf("%s declares Values but is not in enums", name)
		}
	}
	for _, e := range enums {
		for _, v := range e.values {
			if !strings.Contains(docs[e.name], strings.TrimPrefix(v, "-")) {
				t.Errorf("%s's doc does not name %q", e.name, v)
			}
		}
	}
}

type enumCase struct {
	name   string
	values []string
}

func of[T interface{ Values() []string }]() enumCase {
	var v T
	return enumCase{name: reflect.TypeFor[T]().Name(), values: v.Values()}
}

var enums = []enumCase{
	of[wire.OwnerKind](), of[wire.OfferAction](), of[wire.MergeMethod](), of[wire.ActedRow](), of[wire.WaitingFor](),
	of[wire.ItemKind](), of[wire.ReasonCode](), of[wire.Band](), of[wire.Checks](), of[wire.Merge](), of[wire.From](),
	of[wire.QueueState](), of[wire.Stacked](), of[wire.PullSort](), of[wire.IssueSort](), of[wire.RunState](),
	of[wire.Trigger](), of[wire.WorkflowState](), of[wire.WorkflowFilter](), of[wire.WorkflowSort](),
	of[wire.SecuritySeverity](), of[wire.ProblemSeverity](), of[wire.AlertSort](), of[wire.Family](), of[wire.Product](),
	of[wire.Outcome](), of[wire.ActionRow](), of[wire.WatchEndReason](), of[wire.Credential](), of[wire.TokenState](),
	of[wire.Capability](), of[wire.MergePath](), of[wire.FrameDays](),
}
