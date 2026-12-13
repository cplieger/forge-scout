package wire

import (
	"time"

	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/health/v2"
)

// Credential is a connection token's kind: token, a classic or project
// token; fine_grained_token, a GitHub fine-grained token, which reaches
// only its own account's repositories.
type Credential string

// The credential kinds.
const (
	CredentialToken       Credential = "token"
	CredentialFineGrained Credential = "fine_grained_token"
)

// Values lists the credential kinds.
func (Credential) Values() []string {
	return []string{string(CredentialToken), string(CredentialFineGrained)}
}

// Account is the forge account a connection's token acts as.
type Account struct {
	Login Text `json:"login"`
}

// Progress counts a family's first pass over its repositories.
type Progress struct {
	Done  Tally `json:"done"`
	Total Tally `json:"total"`
}

// FamilyRead is a connection's read record for one family.
type FamilyRead struct {
	// LastWholeAt is the last whole read's end; null before the first.
	LastWholeAt *time.Time `json:"last_whole_at"`
	// NextAt is the next read's start; null while the connection is held
	// or stopped.
	NextAt *time.Time `json:"next_at"`
	// Progress is set until the family's first whole read.
	Progress *Progress `json:"progress,omitempty"`
	// Reason is the code the last read was cut for; absent when it was
	// whole.
	Reason Text   `json:"reason,omitempty"`
	Family Family `json:"family"`
	// Unsupported counts the repositories the token cannot read the family
	// in, and Skipped those the code-scanning options leave out.
	Unsupported Tally `json:"unsupported"`
	Skipped     Tally `json:"skipped"`
}

// FamilyReads lists a connection's read records.
type FamilyReads []FamilyRead

// Count bounds the list.
func (FamilyReads) Count() (lo, hi int) { return 0, 6 }

// ForgeInfo is a connection's forge as its client reads it.
type ForgeInfo struct {
	Version Text `json:"version"`
	// VersionState says how the version was read, as the forge client
	// words it.
	VersionState Text    `json:"version_state"`
	Product      Product `json:"product"`
}

// OwnerConditions are one served owner's conditions.
type OwnerConditions struct {
	ID         ID         `json:"id"`
	Conditions Conditions `json:"conditions"`
}

// OwnersConditions lists served owners.
type OwnersConditions []OwnerConditions

// Count bounds the list.
func (OwnersConditions) Count() (lo, hi int) { return 0, 256 }

// ConnectionStatus is one connection in status.get.
type ConnectionStatus struct {
	NextCycleAt *time.Time `json:"next_cycle_at"`
	LastPassAt  *time.Time `json:"last_pass_at"`
	// Deadline is when the stall watch fires if no pass ends first.
	Deadline   *time.Time       `json:"deadline"`
	Account    *Account         `json:"account"`
	Credential *Credential      `json:"credential"`
	Forge      ForgeInfo        `json:"forge"`
	ID         ConnectionID     `json:"id"`
	Name       Text             `json:"name"`
	Owners     OwnersConditions `json:"owners"`
	Conditions Conditions       `json:"conditions"`
	Reads      FamilyReads      `json:"reads"`
	// Offers holds the connection's Refresh.
	Offers  Offers `json:"offers"`
	CycleMS Millis `json:"cycle_ms"`
}

// ConnectionStatuses lists the connections.
type ConnectionStatuses []ConnectionStatus

// Count bounds the list.
func (ConnectionStatuses) Count() (lo, hi int) { return 0, 64 }

// StatusAnswer is status.get's answer, the header status every screen
// draws.
type StatusAnswer struct {
	Connections ConnectionStatuses `json:"connections"`
	// Conditions are the app's own conditions, derived at this read.
	Conditions Conditions `json:"conditions"`
	Counts     BandCounts `json:"counts"`
	// Excluded counts the distinct items the saved rules leave out.
	Excluded chartdata.Count `json:"excluded"`
	// Offers holds Refresh now.
	Offers Offers `json:"offers"`
}

// ConditionCodes is status.codes.get's answer: the closed list of
// condition codes, each with its level, subject, urgency and facts.
type ConditionCodes struct {
	Codes []health.Code `json:"codes"`
}
