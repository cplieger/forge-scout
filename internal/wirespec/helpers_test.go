package wirespec_test

import (
	"cmp"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/cplieger/access/fleet"
	"github.com/cplieger/access/fleet/fleettest"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
)

// scopes are the key scopes the table's rows name.
var scopes = []string{"read", "operate", "admin"}

func testCatalog(t *testing.T) *httpwire.Catalog {
	t.Helper()
	c, err := httpwire.NewCatalog(wire.Specs(), fleet.Specs())
	if err != nil {
		t.Fatalf("NewCatalog: %v", err)
	}
	return c
}

func derived(t *testing.T) *httpwire.Table {
	t.Helper()
	d, err := httpwire.Derive(wirespec.Table(testCatalog(t)), (*fleet.Guard)(nil).Codes)
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	return d
}

// committed reads a file cmd/wiregen writes, from the module root.
func committed(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// apiOptions are the options New takes beside the guard and the reference
// page: the committed document, a key rate and the cursor owner.
func apiOptions(t *testing.T) []httpwire.Option {
	t.Helper()
	l, err := httpserver.NewKeyedRateLimiter(httpserver.KeyedRate{})
	if err != nil {
		t.Fatal(err)
	}
	return []httpwire.Option{
		httpwire.WithSchema(committed(t, "docs/openapi.json")),
		httpwire.WithKeyRate(l), httpwire.WithCursorOwner(func(p httpwire.Principal) string { return cmp.Or(p.Hint(), p.Credential()) }),
	}
}

func fakeAPI(t *testing.T) *httpwire.API {
	t.Helper()
	api, err := httpwire.New(wirespec.Table(testCatalog(t)), wirespec.Fakes(),
		append(apiOptions(t), httpwire.WithGuard(fleettest.Guard(t, scopes...)),
			httpwire.WithReference(committed(t, "docs/api-reference.html")))...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return api
}

// credential is fleettest's credential of kind holding scopes, every scope
// when scopes is nil.
func credential(t *testing.T, kind httpwiretest.CredentialKind, every bool) httpwiretest.Credential {
	t.Helper()
	for _, c := range fleettest.Credentials(t, scopes...) {
		if c.Kind == kind && (len(c.Scopes) == len(scopes)) == every {
			return c
		}
	}
	t.Fatalf("fleettest has no credential of kind %d", kind)
	return httpwiretest.Credential{}
}

// testHost is the authority a gate would have matched for every request.
const testHost = "forge-scout.example"

// gated marks r as a gate's, which the API holds every write to.
func gated(r *http.Request) *http.Request {
	return r.WithContext(httpserver.WithTestAuthority(r.Context(), testHost))
}
