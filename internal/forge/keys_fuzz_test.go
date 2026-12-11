package forge_test

import (
	"regexp"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
)

var forgeKeyPattern = regexp.MustCompile(`^[a-z2-7]{10}$`)

func FuzzNewKey_shape(f *testing.F) {
	for _, s := range []string{"https://github.com", "https://h/gitea/", "http://h:3000/a/b", "https://u@h", "h/x", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, webBase string) {
		k, err := forge.NewKey(webBase)
		if err != nil {
			return
		}
		if !forgeKeyPattern.MatchString(k.String()) {
			t.Fatalf("NewKey(%q) = %q, want 10 lowercase base32 characters", webBase, k)
		}
		if again, err := forge.NewKey(webBase + "/"); err == nil && again != k {
			t.Fatalf("NewKey(%q) = %q, with a trailing slash %q", webBase, k, again)
		}
	})
}
