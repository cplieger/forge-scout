// Package wire holds forge-scout's API wire types and its code catalog,
// which every table forge-scout serves shares. It imports no other
// forge-scout package.
package wire

import (
	"errors"
	"time"
)

// ID is an opaque id in a path or a body: a pull request's, an issue's, a
// workflow's, an alert's, a repository's, an owner's or an action-log row's
// store key in lowercase base32 with no padding. It holds no login, path or
// connection, so it survives a rename, a transfer and a move to another
// connection on the same forge.
type ID string

// Bytes bounds an id; an unresolved owner's, the longest, holds a login.
func (ID) Bytes() (lo, hi int) { return 1, 512 }

// Members several enums share, each spelled once.
const (
	wordUnknown = "unknown"
	wordMerge   = "merge"
	wordLabels  = "labels"
	wordQueued  = "queued"
	wordFailing = "failing"
	wordNone    = "none"
)

// IDParams is the {id} path value of a row that names one resource.
type IDParams struct {
	ID ID `json:"id"`
}

// ConnectionID is a connection's id in the settings document: lowercase
// letters, digits and '-', kept across a rename.
type ConnectionID string

// Bytes bounds a connection id.
func (ConnectionID) Bytes() (lo, hi int) { return 1, 64 }

var errConnectionID = errors.New("a connection id is lowercase letters, digits and '-'")

// UnmarshalText refuses anything but [a-z0-9-].
func (id *ConnectionID) UnmarshalText(b []byte) error {
	for _, c := range b {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return errConnectionID
		}
	}
	*id = ConnectionID(b)
	return nil
}

// ConnectionParams is the {id} path value of a connection row.
type ConnectionParams struct {
	ID ConnectionID `json:"id"`
}

// Number is an item's number on its forge: a pull request's, an issue's,
// an alert's or a run's.
type Number int64

// Range bounds a number to JavaScript's safe integers.
func (Number) Range() (lo, hi int64) { return 1, 1<<53 - 1 }

// ForgeID is a forge's own numeric id of a run or an account.
type ForgeID int64

// Range bounds a forge id to JavaScript's safe integers.
func (ForgeID) Range() (lo, hi int64) { return 1, 1<<53 - 1 }

// Tally is a small count an answer carries whole, such as a position in a
// merge queue.
type Tally int32

// Range bounds a tally.
func (Tally) Range() (lo, hi int64) { return 0, 1 << 30 }

// Millis is a duration in milliseconds.
type Millis int64

// Range bounds a duration to a year.
func (Millis) Range() (lo, hi int64) { return 0, int64(365 * 24 * time.Hour / time.Millisecond) }

// Text is a forge's own text in an answer, such as a title, a login or a
// branch name, cut to 4 KiB.
type Text string

// Bytes bounds a forge's text.
func (Text) Bytes() (lo, hi int) { return 0, 4096 }

// Body is a pull request's or an issue's description, cut to 256 KiB.
type Body string

// Bytes bounds a description.
func (Body) Bytes() (lo, hi int) { return 0, 256 << 10 }

// URL is an absolute https or http link to a page on a forge.
type URL string

// Bytes bounds a link.
func (URL) Bytes() (lo, hi int) { return 1, 2048 }

// RepoPath is a repository's path on its forge, such as cplieger/knell or
// a GitLab group's nested path.
type RepoPath string

// Bytes bounds a repository path.
func (RepoPath) Bytes() (lo, hi int) { return 1, 1024 }

// Search is a list's q: a case-folded substring the list's searched fields
// must hold.
type Search string

// Bytes bounds a search.
func (Search) Bytes() (lo, hi int) { return 1, 256 }

// SHA is a commit id, 40 or 64 lowercase hex characters.
type SHA string

// Bytes bounds a commit id.
func (SHA) Bytes() (lo, hi int) { return 40, 64 }

var errSHA = errors.New("a commit id is 40 or 64 lowercase hex characters")

// UnmarshalText refuses anything but 40 or 64 lowercase hex characters.
func (s *SHA) UnmarshalText(b []byte) error {
	if len(b) != 40 && len(b) != 64 {
		return errSHA
	}
	for _, c := range b {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return errSHA
		}
	}
	*s = SHA(b)
	return nil
}

// Ref is a branch name.
type Ref string

// Bytes bounds a branch name.
func (Ref) Bytes() (lo, hi int) { return 1, 255 }

// LabelName is a label's name on its repository.
type LabelName string

// Bytes bounds a label name.
func (LabelName) Bytes() (lo, hi int) { return 1, 255 }
