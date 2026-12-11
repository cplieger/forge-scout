package forge

import "testing"

func TestItemKey_RepoKey_drops_the_number(t *testing.T) {
	k := ItemKey{Connection: "c1", Repo: "v1.R_1", Number: 7}
	if got := k.RepoKey(); got != (RepoKey{Connection: "c1", Repo: "v1.R_1"}) {
		t.Errorf("RepoKey() = %+v, want connection c1 and repository v1.R_1", got)
	}
}
