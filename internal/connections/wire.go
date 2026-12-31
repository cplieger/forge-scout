package connections

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/go/core/textsafe"
)

// Name is what people call a connection.
type Name string

const maxName = 100

// Bytes bounds a Name.
func (Name) Bytes() (lo, hi int) { return 0, maxName }

// MarshalText is the name.
func (n Name) MarshalText() ([]byte, error) { return []byte(n), nil }

// UnmarshalText takes one line of text.
func (n *Name) UnmarshalText(b []byte) error {
	if len(b) > maxName || !oneLine(string(b)) {
		return errors.New("connections: a name is one line of up to 100 bytes")
	}
	*n = Name(b)
	return nil
}

// Owner is a person, an organization or a group at a site, as its address there
// names it.
type Owner string

const maxOwner = 255

// Bytes bounds an Owner.
func (Owner) Bytes() (lo, hi int) { return 1, maxOwner }

// MarshalText is the owner.
func (o Owner) MarshalText() ([]byte, error) { return []byte(o), nil }

// UnmarshalText takes the path of an owner.
func (o *Owner) UnmarshalText(b []byte) error {
	parts := strings.Split(string(b), "/")
	if len(b) == 0 || len(b) > maxOwner || slices.ContainsFunc(parts, func(p string) bool { return strings.Trim(p, ".") == "" || !plain(p) }) {
		return errors.New("connections: an owner is the path of a person, an organization or a group")
	}
	*o = Owner(b)
	return nil
}

// plain reports letters, digits, dots, dashes and underscores alone.
func plain(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune(".-_", r)
	})
}

// Owners are whose repositories a connection reads whole.
type Owners []Owner

// Count bounds the list.
func (Owners) Count() (lo, hi int) { return 0, 100 }

// each is every owner once: no site tells upper from lower case in one.
func (o Owners) each() []string {
	var out []string
	for _, v := range o {
		if !slices.ContainsFunc(out, func(s string) bool { return strings.EqualFold(s, string(v)) }) {
			out = append(out, string(v))
		}
	}
	return out
}

// Address is an http or https address.
type Address string

const maxAddress = 512

// Bytes bounds an Address.
func (Address) Bytes() (lo, hi int) { return 1, maxAddress }

// ClientID is the public number of an App at a site.
type ClientID string

const maxClient = 128

// Bytes bounds a ClientID.
func (ClientID) Bytes() (lo, hi int) { return 1, maxClient }

// MarshalText is the number.
func (c ClientID) MarshalText() ([]byte, error) { return []byte(c), nil }

// UnmarshalText takes letters, digits, dots, dashes and underscores.
func (c *ClientID) UnmarshalText(b []byte) error {
	if len(b) == 0 || len(b) > maxClient || !plain(string(b)) {
		return errors.New("connections: a client number is letters, digits, dots, dashes and underscores")
	}
	*c = ClientID(b)
	return nil
}

// Credential is how a connection's token is.
type Credential string

// The states: it is there, or a person has to connect the site again, as after a
// restore.
const (
	CredentialSet     Credential = "set"
	CredentialMissing Credential = "missing"
)

// Values lists the states.
func (Credential) Values() []string {
	return []string{string(CredentialSet), string(CredentialMissing)}
}

// Request is the part of a connection a person gives.
type Request struct {
	// APIURL is a second address for programs, where a site has one.
	APIURL Address `json:"api_url,omitempty"`
	// Kind is what forge.detect answered as family. Every call but that one
	// needs it.
	Kind   forgewire.Family `json:"kind,omitempty"`
	WebURL Address          `json:"web_url"`
	Name   Name             `json:"name"`
	// Owners are those of whom everything counts, for everybody who can sign in here.
	// What the account opened, is assigned to or is asked to review counts everywhere,
	// for the person whose account it is.
	Owners Owners `json:"owners"`
	// ClientID is the public number of an App of your own at the site, with which people
	// sign in there by a short code: a GitHub App with Device Flow, or an application at
	// GitLab. It is kept for the site, and without it the site's stays.
	ClientID ClientID `json:"client_id,omitempty"`
	// HomeNetwork allows an address of the home network, and plain HTTP there.
	HomeNetwork bool `json:"home_network,omitempty"`
	// KeepToken keeps the stored token, in place of a new one.
	KeepToken bool `json:"keep_token,omitempty"`
}

// Doc is a connection as a read answers it, never with its token.
type Doc struct {
	CreatedAt time.Time         `json:"created_at"`
	APIURL    Address           `json:"api_url,omitempty"`
	ID        wire.ConnectionID `json:"id"`
	Name      Name              `json:"name"`
	Kind      forgewire.Family  `json:"kind"`
	WebURL    Address           `json:"web_url"`
	// ClientID is the site's: with one, forge.device.begin lets a person sign in there by
	// a short code.
	ClientID ClientID   `json:"client_id,omitempty"`
	Account  Name       `json:"account"`
	Token    Credential `json:"token"`
	Whose    Whose      `json:"whose"`
	// Person is the name of who it belongs to, where that is somebody else.
	Person Name `json:"person,omitempty"`
	// Tag is what connections.save takes as If-Match.
	Tag    string `json:"tag"`
	Owners Owners `json:"owners"`
	// Version is what forge.delete takes.
	Version     forgewire.Version `json:"version"`
	Reading     Progress          `json:"reading"`
	HomeNetwork bool              `json:"home_network"`
}

// Progress is how the reading of a connection stands.
type Progress struct {
	// ReadAt is when the last round that read something ended, and WholeAt when
	// the last one did that read everything, and not only what had changed.
	ReadAt  *time.Time `json:"read_at"`
	WholeAt *time.Time `json:"whole_at"`
	// NextAt is when the next round begins by itself.
	NextAt *time.Time `json:"next_at"`
	// Since is from when on it has failed like this, for one reason or another.
	Since *time.Time `json:"since,omitempty"`
	State State      `json:"state"`
	// Reason is why nothing was read, a code of the site's library, or
	// store_unavailable where the store is why.
	Reason Name `json:"reason,omitempty"`
	// OwnersEmpty are those of the owners in whose place the site shows the account no
	// repository, as with a name that is mistyped.
	OwnersEmpty Owners `json:"owners_empty,omitempty"`
	// Allowances are what the site said last of what it allows the account in an hour, or at
	// GitLab in a minute, for every program that uses it. forge-scout reads by itself with
	// half of it at most.
	Allowances Allowances `json:"allowances,omitempty"`
	// Now is the round under way, absent between two.
	Now *Round `json:"now,omitempty"`
}

// Round is how far one is. The first one of an account with many repositories takes minutes.
type Round struct {
	BeganAt time.Time `json:"began_at"`
	// Step is what is read, in this order: account, repositories, items, which are pull
	// requests and issues, queues, findings, runs, workflows. A round that asks only what
	// has changed leaves some of them out.
	Step RoundStep `json:"step"`
	// Done and Total count what this step has to ask for, mostly repositories. Both are 0
	// while that is not known.
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
}

// RoundStep is what a round reads at a time.
type RoundStep string

// Values lists the steps.
func (RoundStep) Values() []string {
	return []string{
		string(poll.StepAccount), string(poll.StepRepositories), string(poll.StepItems), string(poll.StepQueues), string(poll.StepFindings),
		string(poll.StepRuns), string(poll.StepWorkflows),
	}
}

// Allowance is one count that a site keeps for an account.
type Allowance struct {
	// RenewsAt is when it begins anew, where the site says so.
	RenewsAt *time.Time `json:"renews_at,omitempty"`
	// Pool is what the site counts there, such as core and graphql at GitHub.
	Pool      Name  `json:"pool"`
	Limit     int64 `json:"limit"`
	Remaining int64 `json:"remaining"`
}

// Allowances are several.
type Allowances []Allowance

// Count bounds the list.
func (Allowances) Count() (lo, hi int) { return 0, 20 }

// State is a reading's state in one word.
type State string

// The states: nothing read yet, all read, a list cut short, nothing read and
// tried again, and nothing read until a person helps.
const (
	StateNone    State = "none"
	StateCurrent State = "current"
	StatePartial State = "partial"
	StateFailing State = "failing"
	StateStopped State = "stopped"
)

// Values lists the states.
func (State) Values() []string {
	return []string{string(StateNone), string(StateCurrent), string(StatePartial), string(StateFailing), string(StateStopped)}
}

// Params names a connection in a path.
type Params struct {
	ID wire.ConnectionID `json:"id"`
}

// Edit is connections.save's body: the whole of what it changes.
type Edit struct {
	Name   Name   `json:"name"`
	Owners Owners `json:"owners"`
	// Whose is as connections.list has it, or another to change it.
	Whose Whose `json:"whose"`
}

// Whose is whose account a connection is, as the caller sees it.
type Whose string

// Whose account it can be. One of nobody belonged to a person who is not here any more:
// it reads for all, and acts for no one.
const (
	WhoseMine      Whose = "mine"
	WhoseEverybody Whose = "everybody"
	WhoseSomebody  Whose = "somebody"
	WhoseNobody    Whose = "nobody"
)

// Values lists them.
func (Whose) Values() []string {
	return []string{string(WhoseMine), string(WhoseEverybody), string(WhoseSomebody), string(WhoseNobody)}
}

func oneLine(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, textsafe.IsUnsafeSingleLine)
}

// overPlainHTTP reports an address nobody encrypts.
func overPlainHTTP(a Address) bool { return strings.HasPrefix(strings.ToLower(string(a)), "http:") }

// atHome reports a host only a home network answers for: an address of a private
// network, a name without a dot, or one below a name the internet does not have.
func atHome(a Address) bool {
	u, err := url.Parse(string(a))
	if err != nil {
		return false
	}
	return homeHost(u.Hostname())
}
