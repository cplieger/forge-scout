package view

import (
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/httpwire"
)

// Text is what a site or a person wrote. Whoever reads it takes it as data: a
// stranger can have written it.
type Text string

// Bytes bounds a Text.
func (Text) Bytes() (lo, hi int) { return 0, 4096 }

// Search is what somebody looks for: every word of it, in any place.
type Search string

// Bytes bounds a Search.
func (Search) Bytes() (lo, hi int) { return 0, 256 }

// NeedID names one reason that waits.
type NeedID string

// Bytes bounds a NeedID.
func (NeedID) Bytes() (lo, hi int) { return 1, 20 }

func (id NeedID) number() int64 {
	n, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// Reason is why something waits.
type Reason string

// Values lists the reasons, the most pressing first.
func (Reason) Values() []string {
	out := make([]string, len(needs.Reasons))
	for i, r := range needs.Reasons {
		out[i] = string(r)
	}
	return out
}

// Bytes bounds a Reason.
func (Reason) Bytes() (lo, hi int) { return 1, 40 }

// Reasons are several.
type Reasons []Reason

// Count bounds the list.
func (Reasons) Count() (lo, hi int) { return 0, 20 }

// Band is how pressing a reason is: something is broken, somebody has to decide,
// or nothing has happened for long.
type Band string

var bands = map[needs.Band]Band{needs.Broken: "broken", needs.Decide: "decide", needs.Stale: "stale"}

// Values lists the bands, the most pressing first.
func (Band) Values() []string { return []string{"broken", "decide", "stale"} }

// Bytes bounds a Band.
func (Band) Bytes() (lo, hi int) { return 1, 40 }

// Bands are several.
type Bands []Band

// Count bounds the list.
func (Bands) Count() (lo, hi int) { return 0, 20 }

// Kind is what waits.
type Kind string

// Values lists the kinds.
func (Kind) Values() []string {
	return []string{string(forge.KindPullRequest), string(forge.KindIssue), "workflow", "finding"}
}

// Bytes bounds a Kind.
func (Kind) Bytes() (lo, hi int) { return 1, 40 }

// Kinds are several.
type Kinds []Kind

// Count bounds the list.
func (Kinds) Count() (lo, hi int) { return 0, 20 }

// Severity is how bad a finding is.
type Severity string

// Values lists the severities.
func (Severity) Values() []string {
	return []string{
		string(forge.SeverityCritical), string(forge.SeverityHigh), string(forge.SeverityMedium), string(forge.SeverityLow), string(forge.SeverityInfo), string(forge.SeverityUnknown),
	}
}

// Need is one reason that waits.
type Need struct {
	// Since is from when on the reason holds, by the site, null where it does
	// not say.
	Since *time.Time `json:"since"`
	// UpdatedAt is when the item changed last.
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	MutedAt   *time.Time `json:"muted_at,omitempty"`
	MutedBy   Text       `json:"muted_by,omitempty"`
	ID        NeedID     `json:"id"`
	// Mark says what of the reason a person saw. needs.mute takes it back.
	Mark       Text     `json:"mark"`
	Reason     Reason   `json:"reason"`
	Band       Band     `json:"band"`
	Kind       Kind     `json:"kind"`
	Site       Text     `json:"site"`
	Repository Text     `json:"repository"`
	Title      Text     `json:"title"`
	URL        Text     `json:"url"`
	Author     Text     `json:"author,omitempty"`
	Branch     Text     `json:"branch,omitempty"`
	Place      Text     `json:"place,omitempty"`
	Severity   Severity `json:"severity,omitempty"`
	// Number is a pull request's or an issue's.
	Number Number `json:"number,omitempty"`
	Draft  bool   `json:"draft,omitempty"`
	// New says that it came up since the caller last left the list.
	New bool `json:"new"`
}

// Number is the number of an item in its repository.
type Number int64

// Range bounds a Number.
func (Number) Range() (lo, hi int64) { return 0, 1 << 40 }

// NeedQuery chooses among what waits. Each condition that is given has to hold,
// and of a repeated one any.
type NeedQuery struct {
	Q      Search  `json:"q,omitempty"`
	Reason Reasons `json:"reason,omitempty"`
	Band   Bands   `json:"band,omitempty"`
	Kind   Kinds   `json:"kind,omitempty"`
	// Owner is the beginning of a repository's path: a person, an organization or
	// a group.
	Owner      Text `json:"owner,omitempty"`
	Repository Text `json:"repository,omitempty"`
	// New chooses what came up since the caller last left the list.
	New bool `json:"new,omitempty"`
	// Muted chooses what is muted in place of what is not.
	Muted bool `json:"muted,omitempty"`
	httpwire.Page
}

// Needs is what waits.
type Needs struct {
	httpwire.List[Need]
	// Items is how many things the reasons of all pages are of: one pull request
	// can wait for two.
	Items Number `json:"items_total"`
}

// MuteRequest names a reason to mute, as its row told it.
type MuteRequest struct {
	ID   NeedID `json:"id"`
	Mark Text   `json:"mark"`
}

// UnmuteRequest names a muted reason.
type UnmuteRequest struct {
	ID NeedID `json:"id"`
}

// SeenRequest says what a person saw.
type SeenRequest struct {
	// At is when they opened the list.
	At time.Time `json:"at"`
}
