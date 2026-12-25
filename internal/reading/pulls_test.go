package reading

import (
	"testing"

	"github.com/cplieger/forge-scout/internal/store"
)

// TestChecksThatWereNotRead holds that a known failure stays when a site did
// not tell the checks of the same version this time.
func TestChecksThatWereNotRead(t *testing.T) {
	failed := &store.Pull{Head: "a", Checks: store.ChecksFailing}
	for name, c := range map[string]struct {
		now, was *store.Pull
		want     store.Checks
	}{
		"not read, the same version": {&store.Pull{Head: "a", Checks: store.ChecksUnread}, failed, store.ChecksFailing},
		"not read, a new version":    {&store.Pull{Head: "b", Checks: store.ChecksUnread}, failed, store.ChecksUnknown},
		"not read, never seen":       {&store.Pull{Head: "a", Checks: store.ChecksUnread}, &store.Pull{}, store.ChecksUnknown},
		"read":                       {&store.Pull{Head: "a", Checks: store.ChecksPassing}, failed, store.ChecksPassing},
		"read, and none can be told": {&store.Pull{Head: "a", Checks: store.ChecksUnknown}, failed, store.ChecksUnknown},
	} {
		if got := withChecks(c.now, c.was).Checks; got != c.want {
			t.Errorf("%s = %s, want %s", name, got, c.want)
		}
	}
}
