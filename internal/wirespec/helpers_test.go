package wirespec_test

import (
	"net/http"
	"testing"

	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
)

// testKey is the one key testGuard admits, holding every scope.
const testKey = "Bearer test-key"

// codeNoKey is testGuard's one refusal, a code of these tests alone, so
// they hold no copy of the sign-in library's codes.
const codeNoKey errcode.Code = "test_no_key"

var testSpecs = map[errcode.Code]httpwire.Spec{
	codeNoKey: {Status: http.StatusUnauthorized, Remediation: "Send the test key.", NoEffect: true, PreLookup: true},
}

// testGuard admits testKey on every row that is not Public and refuses
// anything else with codeNoKey.
type testGuard struct{}

func (testGuard) Admit(r *http.Request, _ string, a httpwire.Access, _ bool) httpwire.Admission {
	switch {
	case a.Class == httpwire.Public:
		return httpwire.Admitted(r.Context(), httpwire.Anonymous(), "")
	case r.Header.Get("Authorization") == testKey:
		return httpwire.Admitted(r.Context(), httpwire.KeyPrincipal("key:1", nil), "api_key")
	}
	return httpwire.Refuse(httpwire.Anonymous(), &httpwire.Error{Code: codeNoKey, Message: "no key"}, `Bearer realm="forge-scout"`)
}

func (testGuard) Codes(a httpwire.Access) []errcode.Code {
	if a.Class == httpwire.Public {
		return nil
	}
	return []errcode.Code{codeNoKey}
}

func testCatalog(t *testing.T) *httpwire.Catalog {
	t.Helper()
	c, err := httpwire.NewCatalog(wire.Specs(), testSpecs)
	if err != nil {
		t.Fatalf("NewCatalog: %v", err)
	}
	return c
}

func derived(t *testing.T) *httpwire.Table {
	t.Helper()
	d, err := httpwire.Derive(wirespec.Table(testCatalog(t)), testGuard{}.Codes)
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	return d
}

// testDocument stands in for the committed document, which New serves and
// hashes but never reads.
var testDocument = []byte(`{"openapi":"3.1.0"}`)

func fakeAPI(t *testing.T) *httpwire.API {
	t.Helper()
	l, err := httpserver.NewKeyedRateLimiter(httpserver.KeyedRate{})
	if err != nil {
		t.Fatal(err)
	}
	api, err := httpwire.New(wirespec.Table(testCatalog(t)), wirespec.Fakes(),
		httpwire.WithGuard(testGuard{}), httpwire.WithSchema(testDocument), httpwire.WithKeyRate(l),
		httpwire.WithCursorOwner(func(p httpwire.Principal) string { return p.Credential() }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return api
}
