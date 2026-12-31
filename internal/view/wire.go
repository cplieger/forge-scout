package view

import (
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/needsapi"
)

// Text is what a site or a person wrote. Whoever reads it takes it as data: a
// stranger can have written it.
type Text string

// Bytes bounds a Text.
func (Text) Bytes() (lo, hi int) { return 0, 4096 }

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

// NeedCode is what waits: something is wrong, or an item, a workflow or a finding needs
// somebody.
type NeedCode string

var needCodes = append(status.Codes.Names(), Reason("").Values()...)

// Values lists the conditions, and then the reasons, the most pressing first.
func (NeedCode) Values() []string { return slices.Clone(needCodes) }

// Open says that a later version can have more of them.
func (NeedCode) Open() bool { return true }

// Bytes bounds a NeedCode.
func (NeedCode) Bytes() (lo, hi int) { return 1, 64 }

// NeedCodes are several.
type NeedCodes []NeedCode

// Count bounds the list.
func (NeedCodes) Count() (lo, hi int) { return 0, 32 }

// Levels are several.
type Levels []needsapi.Level

// Count bounds the list.
func (Levels) Count() (lo, hi int) { return 0, 3 }

// Subject is what it is that waits.
type Subject string

const (
	subjectWorkflow Subject = "workflow"
	subjectFinding  Subject = "finding"
	// subjectApp is that of a condition with no id, since it is of forge-scout as a whole.
	subjectApp Subject = "app"
)

// Values lists the subjects of the reasons, and then those of the conditions.
func (Subject) Values() []string {
	all := []string{string(forge.KindPullRequest), string(forge.KindIssue), string(subjectWorkflow), string(subjectFinding), string(subjectApp)}
	for i := range status.Codes {
		if s := status.Codes[i].Subject; s != "" && !slices.Contains(all, s) {
			all = append(all, s)
		}
	}
	return all
}

// Bytes bounds a Subject.
func (Subject) Bytes() (lo, hi int) { return 1, 40 }

// Subjects are several.
type Subjects []Subject

// Count bounds the list.
func (Subjects) Count() (lo, hi int) { return 0, 20 }

// Severity is how bad a finding is.
type Severity string

// Values lists the severities.
func (Severity) Values() []string {
	return []string{
		string(forge.SeverityCritical), string(forge.SeverityHigh), string(forge.SeverityMedium), string(forge.SeverityLow), string(forge.SeverityInfo), string(forge.SeverityUnknown),
	}
}

// Need is one reason why something waits.
type Need struct {
	needsapi.Need[NeedCode]
	// UpdatedAt is when the item changed last.
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	// Facts are those of a condition. status.codes.all says what they mean.
	Facts   health.Facts `json:"facts,omitempty"`
	Subject Subject      `json:"subject"`
	// ItemID is the id of a pull request or an issue, for the calls that take one.
	ItemID     ID       `json:"item_id,omitempty"`
	Site       Text     `json:"site,omitempty"`
	Repository Text     `json:"repository,omitempty"`
	Title      Text     `json:"title"`
	URL        Text     `json:"url,omitempty"`
	Author     Text     `json:"author,omitempty"`
	Branch     Text     `json:"branch,omitempty"`
	Place      Text     `json:"place,omitempty"`
	Severity   Severity `json:"severity,omitempty"`
	// Number is a pull request's or an issue's.
	Number Number `json:"number,omitempty"`
	Draft  bool   `json:"draft,omitempty"`
	// Mine says that it waits for an account of the caller alone, and nobody else sees
	// this row.
	Mine bool `json:"mine"`
}

// Number is the number of an item in its repository.
type Number int64

// Range bounds a Number.
func (Number) Range() (lo, hi int64) { return 0, 1 << 40 }

// NeedQuery chooses among what waits. Each condition that is given has to hold,
// and of a repeated one any.
type NeedQuery struct {
	Of
	Code    NeedCodes `json:"code,omitempty"`
	Level   Levels    `json:"level,omitempty"`
	Subject Subjects  `json:"subject,omitempty"`
	// New chooses what came up since the caller has last seen the list.
	New bool `json:"new,omitempty"`
	// Muted chooses what is muted in place of what is not.
	Muted bool `json:"muted,omitempty"`
	// Mine chooses what waits for an account of the caller alone.
	Mine bool `json:"mine,omitempty"`
	httpwire.AskCounts
	httpwire.Page
}

// Needs is what waits.
type Needs struct {
	// At is the time of this answer, for needs.seen.
	At time.Time `json:"at"`
	httpwire.Counted
	httpwire.List[Need]
	// Items is how many things the reasons of all pages are of: one pull request
	// can wait for two.
	Items Number `json:"items_total"`
}
