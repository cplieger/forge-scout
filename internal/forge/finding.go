package forge

import "time"

// FindingKind is what a security finding is about.
type FindingKind string

// The FindingKind members.
const (
	FindingCode       FindingKind = "code"
	FindingDependency FindingKind = "dependency"
	FindingSecret     FindingKind = "secret"
)

// FindingKinds are all of them.
var FindingKinds = []FindingKind{FindingCode, FindingDependency, FindingSecret}

// Severity is how bad a finding is.
type Severity string

// The Severity members.
const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
	SeverityInfo     Severity = "info"
	SeverityUnknown  Severity = "unknown"
)

// Finding is one open security finding of a repository. What a site does not
// tell is empty. A leaked secret itself is never read.
type Finding struct {
	Created time.Time
	Updated time.Time
	Kind    FindingKind
	// ID is the site's own, one of its kind in the repository.
	ID   string
	Tool string
	Rule string
	// Title is the rule in words, empty for a leaked secret, of which Rule says
	// what kind it is.
	Title string
	// Place is the file with its line, or the manifest or image that brings
	// Package in.
	Place    string
	Package  string
	URL      string
	Severity Severity
	RepoID   int64
	// Rated says that Severity is a security severity and not only how a tool
	// rates its rule.
	Rated bool
	// Leaked is a secret somebody can read, whichever tool found it.
	Leaked bool
	// Works is whether a leaked secret still works.
	Works Known
}

// Same reports two answers that tell the same.
func (f *Finding) Same(o *Finding) bool {
	a, b := *f, *o
	if !a.Created.Equal(b.Created) || !a.Updated.Equal(b.Updated) {
		return false
	}
	a.Created, a.Updated = b.Created, b.Updated
	return a == b
}
