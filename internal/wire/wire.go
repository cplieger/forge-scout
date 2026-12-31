// Package wire is what forge-scout's calls have in common: who may make one, and
// the pages of a list.
package wire

import (
	"encoding/binary"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
)

// Right is a call for a person and for an API key that have it.
func Right(name string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Scoped, Scope: name, Schemes: []string{accesswire.SchemeSession, accesswire.SchemeKey}}
}

// Fresh is a call for an API key that has the right, and for a person who has just
// shown who they are.
func Fresh(name string) httpwire.Access {
	a := Right(name)
	a.RecentAuth = httpwire.RecentStepUp
	return a
}

// Person is a call for a person alone, who has the right.
func Person(name string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Session, Scope: name, Schemes: []string{accesswire.SchemeSession}, PersonOnly: true}
}

// Confirmed is a call for a person alone, who has the right and has just shown
// who they are.
func Confirmed(name string) httpwire.Access {
	a := Person(name)
	a.RecentAuth = httpwire.RecentStepUp
	return a
}

// Replacing is a call for a person alone that replaces everything: they have the right
// and have just signed in in full.
func Replacing(name string) httpwire.Access {
	a := Confirmed(name)
	a.RecentAuth = httpwire.RecentFullSignIn
	return a
}

// ListBackups is the live list of the backups and how they stand.
const ListBackups = "backups"

// ListSettings is the live list that moves when a changed setting holds.
const ListSettings = "settings"

// CodeConnectionUnknown refuses the id of a connection there is not.
const CodeConnectionUnknown errcode.Code = "connection_unknown"

// Specs are the codes more than one part answers.
func Specs() map[errcode.Code]httpwire.Spec {
	return map[errcode.Code]httpwire.Spec{
		CodeConnectionUnknown: {Status: http.StatusNotFound, Remediation: "Read connections.list again: no connection has this id.", NoEffect: true},
	}
}

// ConnectionID is a connection's name in the API: whoever connects a site chooses
// it, and it never changes.
type ConnectionID string

const maxID = 64

// Bytes bounds a ConnectionID.
func (ConnectionID) Bytes() (lo, hi int) { return 1, maxID }

// MarshalText is the id.
func (c ConnectionID) MarshalText() ([]byte, error) { return []byte(c), nil }

// UnmarshalText takes lowercase letters, digits, - and _.
func (c *ConnectionID) UnmarshalText(b []byte) error {
	if len(b) == 0 || len(b) > maxID || strings.Trim(string(b), "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		return errors.New("wire: an id has 1 to 64 lowercase letters, digits, - and _")
	}
	*c = ConnectionID(b)
	return nil
}

// Query pages a list.
type Query struct {
	httpwire.Page
}

// Short answers the page of all a call asks for, where all is a list that is
// short enough to be read whole each time. key names a row and is its own: a page
// goes on behind the last row of the one before, also when rows have come or gone
// since.
func Short[P, Q, B, H, T any](c *httpwire.Call[P, Q, B, H], all []T, key func(*T) string) (l httpwire.List[T], err error) {
	pos, back, err := c.OpenCursor(nil)
	if err != nil {
		return l, err
	}
	at := 0
	if len(pos) >= 4 {
		was := int(binary.BigEndian.Uint32(pos))
		at = slices.IndexFunc(all, func(v T) bool { return key(&v) == string(pos[4:]) })
		if at >= 0 && !back {
			at++
		}
		// Where the row is gone, or has moved far, its old place says where to go on.
		if at < 0 || at > was+c.Limit || at < was-c.Limit {
			at = min(was, len(all))
		}
	}
	if back {
		at = max(at-c.Limit, 0)
	}
	end := min(at+c.Limit, len(all))
	l.Items, l.Offset, l.Total = all[at:end], int64(at), int64(len(all))
	place := func(n, row int) []byte {
		pos := binary.BigEndian.AppendUint32(nil, uint32(n)) //nolint:gosec // G115: a short list
		if row < len(all) {
			pos = append(pos, key(&all[row])...)
		}
		return pos
	}
	if end < len(all) {
		if l.NextCursor, err = c.SealNext(place(end, end-1)); err != nil {
			return l, err
		}
	}
	if at > 0 {
		l.PrevCursor, err = c.SealPrev(place(at, at))
	}
	return l, err
}
