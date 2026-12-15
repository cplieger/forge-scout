package wire

import "github.com/cplieger/go/httpwire"

// TokenState is how a connection's stored token reads back: set,
// unreadable (the sealing key cannot open it) or not_set. A token is never
// read back as a value.
type TokenState string

// The token states.
const (
	TokenSet        TokenState = "set"
	TokenUnreadable TokenState = "unreadable"
	TokenNotSet     TokenState = "not_set"
)

// Values lists the token states.
func (TokenState) Values() []string {
	return []string{string(TokenSet), string(TokenUnreadable), string(TokenNotSet)}
}

// Logins lists owner logins.
type Logins []Text

// Count bounds the list.
func (Logins) Count() (lo, hi int) { return 0, 256 }

// RepoPaths lists repository paths.
type RepoPaths []RepoPath

// Count bounds the list.
func (RepoPaths) Count() (lo, hi int) { return 0, 256 }

// CodeScanning is a connection's code-scanning options.
type CodeScanning struct {
	// Skip names repositories left out.
	Skip        RepoPaths `json:"skip"`
	SkipForks   bool      `json:"skip_forks"`
	SkipPrivate bool      `json:"skip_private"`
}

// Connection is one connection's settings entry.
type Connection struct {
	// Account and Credential are null before the token's first check.
	Account      *Account     `json:"account"`
	Credential   *Credential  `json:"credential"`
	ID           ConnectionID `json:"id"`
	Name         Text         `json:"name"`
	Address      URL          `json:"address"`
	Token        TokenState   `json:"token"`
	Owners       Logins       `json:"owners"`
	Conditions   Conditions   `json:"conditions"`
	CodeScanning CodeScanning `json:"code_scanning"`
}

// ConnectionQuery is connections.list's query.
type ConnectionQuery struct {
	httpwire.Page
}

// ConnectionList is connections.list's answer.
type ConnectionList struct {
	httpwire.List[Connection]
}

// Token is a forge token a request sends, never answered back.
type Token string

// Bytes bounds a token.
func (Token) Bytes() (lo, hi int) { return 1, 4096 }

// CheckRequest is connections.check's body: an address with a new token,
// or the stored token of the entry ID names at its stored address.
type CheckRequest struct {
	ID      *ConnectionID `json:"id,omitempty"`
	Token   *Token        `json:"token,omitempty"`
	Address URL           `json:"address"`
	// AllowPrivate admits an address on a private network.
	AllowPrivate bool `json:"allow_private,omitempty"`
}

// Capability is what a token can do on its forge: read (pull requests,
// issues and runs), merge, rerun_checks, labels, code_scanning or
// workflows.
type Capability string

// Values lists the capabilities.
func (Capability) Values() []string {
	return []string{"read", "merge", "rerun_checks", "labels", "code_scanning", "workflows"}
}

// Capabilities lists capabilities.
type Capabilities []Capability

// Count bounds the list.
func (Capabilities) Count() (lo, hi int) { return 0, 6 }

// CheckOwner is an owner a checked token reaches.
type CheckOwner struct {
	Login Text      `json:"login"`
	Kind  OwnerKind `json:"kind"`
}

// CheckAnswer is connections.check's answer; it saves nothing.
type CheckAnswer struct {
	Account    Account      `json:"account"`
	Product    Product      `json:"product"`
	Credential Credential   `json:"credential"`
	Owners     []CheckOwner `json:"owners"`
	Can        Capabilities `json:"can"`
}
