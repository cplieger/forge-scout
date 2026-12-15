package wirespec_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
)

const (
	itemID = "/abcdefgh"
	head   = `"head_sha":"0123456789abcdef0123456789abcdef01234567"`
)

// fakeCase is one request to a row and the fake's answer: its status and,
// on a refusal, its code; on a success, a JSON member it must hold.
type fakeCase struct {
	row, method, path, body string
	code                    errcode.Code
	member                  string
	status                  int
	// person sends the request as a recent session, not a key.
	person bool
}

var fakeCases = []fakeCase{
	{row: "api.document.get", method: http.MethodGet, path: "/openapi.json", status: http.StatusOK},
	{row: "api.reference.get", method: http.MethodGet, path: "/reference", status: http.StatusOK},
	{row: "api.catalog.get", method: http.MethodGet, path: "/.well-known/api-catalog", status: http.StatusOK, member: `"/api/openapi.json"`},
	{row: "status.get", method: http.MethodGet, path: "/status", status: http.StatusOK, member: `"connections":[]`},
	{row: "status.codes.get", method: http.MethodGet, path: "/status/codes", status: http.StatusOK},
	{row: "needs.list", method: http.MethodGet, path: "/needs?band=broken&owner=b&owner=a", status: http.StatusOK, member: `"primed":false`},
	{row: "pulls.list", method: http.MethodGet, path: "/pulls?checks=failing&sort=-updated", status: http.StatusOK, member: `"total":0`},
	{row: "pulls.get", method: http.MethodGet, path: "/pulls" + itemID, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "issues.list", method: http.MethodGet, path: "/issues?idle=true", status: http.StatusOK, member: `"count_state":{"state":"unread"`},
	{row: "issues.get", method: http.MethodGet, path: "/issues" + itemID, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "workflows.list", method: http.MethodGet, path: "/workflows?state=failing", status: http.StatusOK, member: `"items":[]`},
	{row: "workflows.get", method: http.MethodGet, path: "/workflows" + itemID, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "alerts.list", method: http.MethodGet, path: "/alerts?security_severity=high", status: http.StatusOK, member: `"facets":{}`},
	{row: "repositories.list", method: http.MethodGet, path: "/repositories?q=knell", status: http.StatusOK, member: `"items":[]`},
	{row: "labels.list", method: http.MethodGet, path: "/repositories" + itemID + "/labels", status: http.StatusNotFound, code: wire.CodeRepositoryUnknown},
	{row: "owners.list", method: http.MethodGet, path: "/owners", status: http.StatusOK, member: `"items":[]`},
	{row: "mutes.list", method: http.MethodGet, path: "/mutes?reason=idle", status: http.StatusOK, member: `"items":[]`},
	{row: "actions.list", method: http.MethodGet, path: "/actions?outcome=pending", status: http.StatusOK, member: `"items":[]`},
	{row: "frames.runs_per_day.get", method: http.MethodGet, path: "/frames/runs-per-day?days=7", status: http.StatusOK, member: `"type":"bins"`},
	{row: "frames.failing_repositories.get", method: http.MethodGet, path: "/frames/failing-repositories", status: http.StatusOK, member: `"type":"categories"`},
	{row: "frames.open_items.get", method: http.MethodGet, path: "/frames/open-items?days=90", status: http.StatusOK, member: `"type":"series"`},
	{row: "frames.code_scanning_severity.get", method: http.MethodGet, path: "/frames/code-scanning-severity", status: http.StatusOK, member: `"read":{"state":"unread"`},
	{row: "connections.list", method: http.MethodGet, path: "/connections", status: http.StatusOK, member: `"items":[]`},
	{row: "connections.get", method: http.MethodGet, path: "/connections/github", status: http.StatusNotFound, code: wire.CodeConnectionUnknown},
	{row: "connections.check", method: http.MethodPost, path: "/connections/check", body: `{"id":"github","address":"https://github.com"}`, status: http.StatusNotFound, code: wire.CodeConnectionUnknown},
	{row: "connections.check", method: http.MethodPost, path: "/connections/check", body: `{"token":"t","address":"https://github.com"}`, status: http.StatusBadGateway, code: wire.CodeForgeUnavailable},
	{
		row: "connections.accept_account", method: http.MethodPost, path: "/connections/github/accept-account", body: `{"account":42}`,
		status: http.StatusNotFound, code: wire.CodeConnectionUnknown, person: true,
	},
	{row: "pulls.merge", method: http.MethodPost, path: "/pulls" + itemID + "/merge", body: `{` + head + `,"base_ref":"main","method":"squash"}`, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "pulls.arm", method: http.MethodPost, path: "/pulls" + itemID + "/arm", body: `{` + head + `,"base_ref":"main","latest_head":true}`, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "pulls.cancel_auto_merge", method: http.MethodPost, path: "/pulls" + itemID + "/cancel-auto-merge", body: `{` + head + `,"base_ref":"main"}`, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "pulls.close", method: http.MethodPost, path: "/pulls" + itemID + "/close", status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "pulls.reopen", method: http.MethodPost, path: "/pulls" + itemID + "/reopen", status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "pulls.rerun_failed", method: http.MethodPost, path: "/pulls" + itemID + "/rerun-failed", body: `{` + head + `}`, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "pulls.labels", method: http.MethodPost, path: "/pulls" + itemID + "/labels", body: `{"add":["bug"]}`, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "pulls.labels", method: http.MethodPost, path: "/pulls" + itemID + "/labels", body: `{}`, status: http.StatusBadRequest, code: httpwire.CodeInvalidBody},
	{row: "issues.close", method: http.MethodPost, path: "/issues" + itemID + "/close", status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "issues.reopen", method: http.MethodPost, path: "/issues" + itemID + "/reopen", status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "issues.labels", method: http.MethodPost, path: "/issues" + itemID + "/labels", body: `{"add":["bug"],"remove":"wontfix"}`, status: http.StatusBadRequest, code: httpwire.CodeInvalidBody},
	{row: "issues.labels", method: http.MethodPost, path: "/issues" + itemID + "/labels", body: `{"remove":"wontfix"}`, status: http.StatusNotFound, code: wire.CodeItemUnknown},
	{row: "runs.rerun_failed", method: http.MethodPost, path: "/workflows" + itemID + "/rerun-failed", body: `{"run_id":42}`, status: http.StatusNotFound, code: wire.CodeItemUnknown},
}

// senders are the credentials the fake cases send: a key holding every
// scope, and a recent session with the Account-Expect its writes carry.
type senders struct {
	key, person httpwiretest.Credential
	expect      string
}

// request is c's request carrying the credential c names, as a gate
// passes it on.
func (c *fakeCase) request(s senders) *http.Request {
	cred := s.key
	if c.person {
		cred = s.person
	}
	path := wirespec.Prefix + c.path
	if strings.HasPrefix(c.path, "/.well-known/") {
		path = c.path
	}
	r := httptest.NewRequest(c.method, "https://"+testHost+path, strings.NewReader(c.body))
	if c.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.person {
		r.Header.Set("Account-Expect", s.expect)
	}
	return gated(cred.Apply(r))
}

// accountHint is the Account-Hint the API answers cred's session with.
func accountHint(t *testing.T, api *httpwire.API, cred httpwiretest.Credential) string {
	t.Helper()
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, gated(cred.Apply(httptest.NewRequest(http.MethodGet, "https://"+testHost+wirespec.Prefix+"/status", nil))))
	h := rec.Header().Get("Account-Hint")
	if rec.Code != http.StatusOK || h == "" {
		t.Fatalf("GET /status as %s = %d with Account-Hint %q", cred.Name, rec.Code, h)
	}
	return h
}

// TestFakes serves each row's fake once as a key holding every scope and
// checks the answer: its status and code, or a member of its body;
// Contract holds every answer to its row's declared shapes.
func TestFakes(t *testing.T) {
	t.Parallel()
	api := fakeAPI(t)
	s := senders{key: credential(t, httpwiretest.Key, true), person: credential(t, httpwiretest.SessionRecent, true)}
	s.expect = accountHint(t, api, s.person)
	cases := make([]httpwiretest.Case, 0, len(fakeCases))
	served := map[string]bool{}
	for i := range fakeCases {
		c := &fakeCases[i]
		served[c.row] = true
		cases = append(cases, httpwiretest.Case{Row: c.row, Request: c.request(s)})
		t.Run(fmt.Sprintf("%s %d", c.row, i), func(t *testing.T) {
			rec := httptest.NewRecorder()
			api.ServeHTTP(rec, c.request(s))
			if rec.Code != c.status {
				t.Fatalf("status %d, want %d; body %s", rec.Code, c.status, rec.Body)
			}
			if c.code != "" {
				env, err := httpwire.DecodeEnvelope(rec.Body.Bytes())
				if err != nil || env.Code != c.code {
					t.Errorf("envelope %+v (%v), want code %s", env, err, c.code)
				}
			}
			if c.member != "" && !strings.Contains(rec.Body.String(), c.member) {
				t.Errorf("body %s holds no %s", rec.Body, c.member)
			}
		})
	}
	for _, ep := range api.Table().Endpoints {
		if !served[ep.Name] {
			t.Errorf("no case serves %s", ep.Name)
		}
	}
	httpwiretest.Contract(t, api, cases)
}

// TestFakeDocument serves the committed document and reference, byte for
// byte.
func TestFakeDocument(t *testing.T) {
	t.Parallel()
	api := fakeAPI(t)
	for path, file := range map[string]string{"/api/openapi.json": "docs/openapi.json", "/api/reference": "docs/api-reference.html"} {
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://"+testHost+path, nil))
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), committed(t, file)) {
			t.Errorf("GET %s = %d, want 200 and %s byte for byte", path, rec.Code, file)
		}
	}
}

// TestPathsUnderAPI walks the served table: every row's full path starts
// /api/ but the API catalog's, which RFC 9727 puts at
// /.well-known/api-catalog, and a path outside both is no row.
func TestPathsUnderAPI(t *testing.T) {
	t.Parallel()
	api := fakeAPI(t)
	tb := api.Table()
	for _, ep := range tb.Endpoints {
		p := tb.Prefix + ep.Path
		if ep.Name == "api.catalog.get" {
			p = ep.Path
			if p != "/.well-known/api-catalog" {
				t.Errorf("api.catalog.get is at %s", p)
			}
			continue
		}
		if !strings.HasPrefix(p, "/api/") {
			t.Errorf("%s is at %s, outside /api/", ep.Name, p)
		}
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "https://"+testHost+"/status", nil)
	api.ServeHTTP(rec, gated(credential(t, httpwiretest.Key, true).Apply(r)))
	if env, err := httpwire.DecodeEnvelope(rec.Body.Bytes()); rec.Code != http.StatusNotFound || err != nil || env.Code != httpwire.CodeNotFound {
		t.Errorf("GET /status = %d %s, want 404 not_found", rec.Code, rec.Body)
	}
}
