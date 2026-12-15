package forge

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"net/url"
	"strings"
)

// idEncoding writes a stored key as a wire id: lowercase base32 with no
// padding, so an id holds only [a-z2-7] and never a dot or a slash.
var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// forgeKeyLen is how many characters of the digest a forge key keeps.
const forgeKeyLen = 10

// The kind bytes after the forge key, so a repository and an owner with
// the same forge id never share a key.
const (
	kindRepo  = 'r'
	kindOwner = 'o'
)

// Key is a forge key, naming one forge instance by its host, port and mount
// path, so two forges mounted under one host are two forges. Its zero value
// names none.
type Key struct{ s string }

// NewKey answers the key of the forge at webBase, the canonical web base
// the forge library answers for a connection (scheme, lowercase host, a port
// other than the scheme's default, the mount path). The key is the first 10
// lowercase base32 characters of SHA-256 over the host, the port and the
// mount path without trailing slashes; the scheme takes no part. It refuses
// a base that is not an http or https URL with a host and a path alone, an
// empty query or fragment included.
func NewKey(webBase string) (Key, error) {
	u, err := url.Parse(webBase)
	switch {
	case err != nil:
		return Key{}, errors.New("forge: the web base does not parse")
	case u.Scheme != "http" && u.Scheme != "https", u.Host == "":
		return Key{}, errors.New("forge: the web base is not an http or https URL with a host")
	case u.User != nil, u.RawQuery != "", u.ForceQuery, strings.Contains(webBase, "#"), u.Opaque != "":
		return Key{}, errors.New("forge: the web base carries more than a host and a path")
	}
	sum := sha256.Sum256([]byte(u.Host + strings.TrimRight(u.EscapedPath(), "/")))
	return Key{s: idEncoding.EncodeToString(sum[:])[:forgeKeyLen]}, nil
}

// String is the key's 10 characters, empty for the zero key.
func (k Key) String() string { return k.s }

// RepoKey names one repository: its forge and the forge's own numeric id of
// it, which a rename and a transfer keep, so neither changes the key.
type RepoKey struct {
	Forge   Key
	ForgeID int64
}

// ID is the repository's wire id.
func (k RepoKey) ID() string { return idEncoding.EncodeToString(k.appendKey(nil)) }

// appendKey appends the stored key: the forge key, the repository kind
// byte, then the forge id as a varint. A varint is self-delimiting, so a
// repository's key is never a prefix of another repository's, and its
// items' keys extend it.
func (k RepoKey) appendKey(b []byte) []byte {
	return binary.AppendVarint(append(append(b, k.Forge.s...), kindRepo), k.ForgeID)
}

// ItemKey names one pull request or one issue: its repository, its kind,
// since GitLab numbers pull requests and issues separately, and its number,
// which a transfer keeps.
type ItemKey struct {
	Forge   Key
	Kind    Kind
	ForgeID int64
	Number  int
}

// RepoKey is the key of the repository k belongs to.
func (k ItemKey) RepoKey() RepoKey { return RepoKey{Forge: k.Forge, ForgeID: k.ForgeID} }

// ID is the item's wire id.
func (k ItemKey) ID() string {
	b := k.RepoKey().appendKey(nil)
	b = binary.AppendVarint(b, int64(len(k.Kind)))
	b = append(b, k.Kind...)
	return idEncoding.EncodeToString(binary.AppendVarint(b, int64(k.Number)))
}

// OwnerKey names one owner: its forge and the forge's own id of it, or, for
// an owner that never resolved (ForgeID 0), its login without case.
type OwnerKey struct {
	Forge   Key
	Login   string
	ForgeID int64
}

// ID is the owner's wire id: the forge key and the owner kind byte, then,
// for a resolved owner, the forge id as a varint, whose first byte is zero
// only for id 0, or, for an unresolved owner, a zero byte and the first 16
// bytes of SHA-256 over the lowercased login, so the two forms never collide
// and an unresolved id has one length and holds no login.
func (k OwnerKey) ID() string {
	b := append([]byte(k.Forge.s), kindOwner)
	if k.ForgeID != 0 {
		return idEncoding.EncodeToString(binary.AppendVarint(b, k.ForgeID))
	}
	sum := sha256.Sum256([]byte(strings.ToLower(k.Login)))
	return idEncoding.EncodeToString(append(append(b, 0), sum[:16]...))
}

// Kind is what an item is. Its value is the kind label a metric carries.
type Kind string

// The Kind members.
const (
	KindPullRequest Kind = "pull_request"
	KindIssue       Kind = "issue"
)
