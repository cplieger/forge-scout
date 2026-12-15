package forge_test

import (
	"bytes"
	"encoding/base32"
	"regexp"
	"strings"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
)

// idPattern is the wire id alphabet: lowercase base32 with no padding.
var idPattern = regexp.MustCompile(`^[a-z2-7]+$`)

func forgeKey(t *testing.T, webBase string) forge.Key {
	t.Helper()
	k, err := forge.NewKey(webBase)
	if err != nil {
		t.Fatalf("NewKey(%q): %v", webBase, err)
	}
	return k
}

// repository is what a forge answers for one repository: the key reads only
// its forge and forge id, never its path, owner or serving connection.
type repository struct {
	webBase    string
	path       string
	connection string
	forgeID    int64
}

func (r repository) key(t *testing.T) forge.RepoKey {
	t.Helper()
	return forge.RepoKey{Forge: forgeKey(t, r.webBase), ForgeID: r.forgeID}
}

func (r repository) item(t *testing.T, kind forge.Kind, number int) forge.ItemKey {
	t.Helper()
	return forge.ItemKey{Forge: forgeKey(t, r.webBase), ForgeID: r.forgeID, Kind: kind, Number: number}
}

func TestNewKey(t *testing.T) {
	t.Parallel()
	// Expected keys are the first 10 lowercase base32 characters of
	// SHA-256 over host[:port] and mount path, computed outside this code.
	for _, tc := range []struct {
		name, webBase, want string
	}{
		{"root of a host", "https://github.com", "hlvqajdaha"},
		{"mount path", "https://h/gitea", "x5puoutwzp"},
		{"trailing slash dropped", "https://h/gitea/", "x5puoutwzp"},
		{"scheme takes no part", "http://h/gitea", "x5puoutwzp"},
		{"port other than the default", "https://git.example.com:3000/forgejo", "dvxubqbht3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := forgeKey(t, tc.webBase).String(); got != tc.want {
				t.Errorf("NewKey(%q) = %q, want %q", tc.webBase, got, tc.want)
			}
		})
	}
	for _, tc := range []struct{ name, webBase string }{
		{"no scheme", "h/gitea"},
		{"another scheme", "ftp://h/gitea"},
		{"no host", "https:///gitea"},
		{"userinfo", "https://user:token@h/gitea"},
		{"query", "https://h/gitea?x=1"},
		{"fragment", "https://h/gitea#x"},
		{"empty query", "https://h?"},
		{"empty fragment", "https://h#"},
		{"does not parse", "https://h/%zz"},
	} {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			t.Parallel()
			if k, err := forge.NewKey(tc.webBase); err == nil {
				t.Errorf("NewKey(%q) = %q, want an error", tc.webBase, k)
			}
		})
	}
}

func TestIDs_distinct(t *testing.T) {
	t.Parallel()
	a := repository{webBase: "https://github.com", path: "cplieger/a", forgeID: 101}
	b := repository{webBase: "https://github.com", path: "cplieger/b", forgeID: 102}
	ids := map[string]string{
		"pull request #1 in a": a.item(t, forge.KindPullRequest, 1).ID(),
		"issue #1 in a":        a.item(t, forge.KindIssue, 1).ID(),
		"pull request #1 in b": b.item(t, forge.KindPullRequest, 1).ID(),
		"issue #1 in b":        b.item(t, forge.KindIssue, 1).ID(),
		"repository a":         a.key(t).ID(),
		"repository b":         b.key(t).ID(),
		"owner 101":            forge.OwnerKey{Forge: forgeKey(t, a.webBase), ForgeID: a.forgeID}.ID(),
		"owner 102":            forge.OwnerKey{Forge: forgeKey(t, b.webBase), ForgeID: b.forgeID}.ID(),
	}
	seen := map[string]string{}
	for name, id := range ids {
		if !idPattern.MatchString(id) {
			t.Errorf("%s id %q is not lowercase base32 with no padding", name, id)
		}
		if other, dup := seen[id]; dup {
			t.Errorf("%s and %s share the id %q", name, other, id)
		}
		seen[id] = name
	}
}

func TestIDs_kept_across_rename_and_transfer(t *testing.T) {
	t.Parallel()
	before := repository{webBase: "https://h/gitea", path: "alice/tool", connection: "c1", forgeID: 5}
	for _, tc := range []struct {
		name  string
		after repository
	}{
		{"rename", repository{webBase: before.webBase, path: "alice/tool-ng", connection: "c1", forgeID: 5}},
		{"transfer to another owner", repository{webBase: before.webBase, path: "acme/tool", connection: "c1", forgeID: 5}},
		{"another connection on the same forge", repository{webBase: before.webBase, path: "acme/tool", connection: "c2", forgeID: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got, want := tc.after.key(t).ID(), before.key(t).ID(); got != want {
				t.Errorf("repository id after %s = %q, want %q", tc.name, got, want)
			}
			for _, kind := range []forge.Kind{forge.KindPullRequest, forge.KindIssue} {
				if got, want := tc.after.item(t, kind, 1).ID(), before.item(t, kind, 1).ID(); got != want {
					t.Errorf("%s #1 id after %s = %q, want %q", kind, tc.name, got, want)
				}
			}
		})
	}
}

func TestIDs_two_forges_under_one_host(t *testing.T) {
	t.Parallel()
	gitea := repository{webBase: "https://h/gitea", path: "alice/tool", forgeID: 5}
	forgejo := repository{webBase: "https://h/forgejo", path: "alice/tool", forgeID: 5}
	if gitea.key(t).ID() == forgejo.key(t).ID() {
		t.Errorf("repository 5 under /gitea and /forgejo share the id %q", gitea.key(t).ID())
	}
	if g, f := gitea.item(t, forge.KindIssue, 1).ID(), forgejo.item(t, forge.KindIssue, 1).ID(); g == f {
		t.Errorf("issue #1 under /gitea and /forgejo share the id %q", g)
	}
	fk := forgeKey(t, gitea.webBase)
	o1 := forge.OwnerKey{Forge: fk, ForgeID: 9}.ID()
	o2 := forge.OwnerKey{Forge: forgeKey(t, forgejo.webBase), ForgeID: 9}.ID()
	if o1 == o2 {
		t.Errorf("owner 9 under /gitea and /forgejo share the id %q", o1)
	}
}

func TestItemKey_RepoKey(t *testing.T) {
	t.Parallel()
	r := repository{webBase: "https://github.com", forgeID: 101}
	if got, want := r.item(t, forge.KindIssue, 7).RepoKey(), r.key(t); got != want {
		t.Errorf("RepoKey() = %+v, want %+v", got, want)
	}
}

func TestOwnerKey_ID(t *testing.T) {
	t.Parallel()
	fk := forgeKey(t, "https://github.com")
	resolved := forge.OwnerKey{Forge: fk, ForgeID: 1, Login: "Alice"}.ID()
	unresolved := forge.OwnerKey{Forge: fk, Login: "Alice"}.ID()
	t.Run("an unresolved login ignores case", func(t *testing.T) {
		t.Parallel()
		if got := (forge.OwnerKey{Forge: fk, Login: "alice"}).ID(); got != unresolved {
			t.Errorf("ID of alice = %q, want %q (Alice)", got, unresolved)
		}
	})
	t.Run("a resolved owner reads its forge id, not its login", func(t *testing.T) {
		t.Parallel()
		if got := (forge.OwnerKey{Forge: fk, ForgeID: 1, Login: "renamed"}).ID(); got != resolved {
			t.Errorf("ID after a login change = %q, want %q", got, resolved)
		}
	})
	t.Run("resolved and unresolved forms differ", func(t *testing.T) {
		t.Parallel()
		if resolved == unresolved {
			t.Errorf("resolved and unresolved Alice share the id %q", resolved)
		}
		// Forge id 1 is the varint byte 0x02; a login of that byte must
		// still not collide with it.
		if got := (forge.OwnerKey{Forge: fk, Login: "\x02"}).ID(); got == resolved {
			t.Errorf("unresolved login 0x02 shares the id %q with forge id 1", got)
		}
	})
	t.Run("owner ids are lowercase base32", func(t *testing.T) {
		t.Parallel()
		if !idPattern.MatchString(resolved) || !idPattern.MatchString(unresolved) {
			t.Errorf("owner ids %q, %q are not lowercase base32", resolved, unresolved)
		}
	})
	// A condition id is at most 128 bytes (health's grammar), and
	// "owner:" takes 6 of them.
	t.Run("an unresolved id keeps one length and holds no login", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("group/", 700)
		id := forge.OwnerKey{Forge: fk, Login: long}.ID()
		if len(id) != len(unresolved) || len(id) > 122 {
			t.Errorf("unresolved ids are %d and %d bytes, want one length of at most 122", len(id), len(unresolved))
		}
		for _, k := range []struct{ id, login string }{{id, long}, {unresolved, "alice"}} {
			b, err := base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding).DecodeString(k.id)
			if err != nil || bytes.Contains(b, []byte(k.login)) {
				t.Errorf("the unresolved id of a %d-byte login holds the login (decode err %v)", len(k.login), err)
			}
		}
	})
}
