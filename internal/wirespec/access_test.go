package wirespec_test

import (
	"testing"

	"github.com/cplieger/access/fleet/fleettest"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/httpwire/httpwiretest"
)

// TestAccessMatrix serves every row of the table as each of fleettest's
// principals and holds each answer to the code the sign-in library's guard
// gives that principal on that row's Access.
func TestAccessMatrix(t *testing.T) {
	t.Parallel()
	httpwiretest.AccessMatrix(t, wirespec.Table(testCatalog(t)), fleettest.Guard(t, scopes...), fleettest.Credentials(t, scopes...),
		fleettest.Expect, apiOptions(t)...)
}
