// Package wirespec is forge-scout's API: every call, with who may make it, what
// it takes and answers, and the refusals.
package wirespec

import (
	"slices"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/reachapi"
)

// Prefix is where the calls lie.
const Prefix = "/api"

// names are what holds those that forge-scout answers for.
const names = "the names under Sign-in in the settings"

// Catalog has every code forge-scout answers.
var Catalog = mustCatalog()

// mustCatalog panics on a refusal: its input is constant, so every test finds it.
func mustCatalog() *httpwire.Catalog {
	c, err := httpwire.NewCatalog(wire.Specs(), reachapi.Specs(), accesswire.Specs(), accesswire.RouteSpecs(), httpwire.PlainSpecs(httpserver.HostRefusalSpecs(names)))
	if err != nil {
		panic(err)
	}
	return c
}

// Table is a fresh copy of the API: calls, each part's own, and auth, those for
// the accounts. A nil auth leaves those out.
func Table(auth *httpwire.Adapter, calls ...*httpwire.Adapter) *httpwire.Table {
	description := httpwire.DescriptionAdapter()
	t := &httpwire.Table{
		Catalog: Catalog,
		Prefix:  Prefix,
		Version: httpwire.APIVersion{Major: 1},
		Schemes: []httpwire.Scheme{
			{Name: accesswire.SchemeSession, Kind: httpwire.SchemeAPIKeyCookie, Param: accounts.SessionCookie()},
			{Name: accesswire.SchemeKey, Kind: httpwire.SchemeBearer},
		},
	}
	if len(calls) > 0 {
		t.Lists = wire.Right(access.RightView) // the calls for the accounts name no list
		t.Schemes = append(t.Schemes, accesswire.SetupScheme())
	}
	for _, a := range append([]*httpwire.Adapter{&description}, calls...) {
		t.Adapters = append(t.Adapters, httpwire.AdapterUse{Adapter: a, Mount: rows(a), Skip: left(a)})
	}
	if auth != nil {
		t.Adapters = append(t.Adapters, httpwire.AdapterUse{Adapter: auth, Mount: rows(auth), Admits: true})
	}
	return t
}

// needless is a call that has nothing to say: a file changes nothing of the sign-in.
const needless = "signin.import.check"

// rows names all of a's calls but needless.
func rows(a *httpwire.Adapter) []string {
	names := make([]string, 0, len(a.Endpoints))
	for i := range a.Endpoints {
		if name := a.Endpoints[i].Name; name != needless {
			names = append(names, name)
		}
	}
	return names
}

func left(a *httpwire.Adapter) []string {
	if slices.ContainsFunc(a.Endpoints, func(e httpwire.Endpoint) bool { return e.Name == needless }) {
		return []string{needless}
	}
	return nil
}
