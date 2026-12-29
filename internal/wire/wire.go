// Package wire is what forge-scout's calls have in common: who may make one, and
// the pages of a list.
package wire

import (
	"encoding/binary"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/httpwire"
)

// Right is a call for a person and for an API key that have it.
func Right(name string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Scoped, Scope: name, Schemes: []string{accesswire.SchemeSession, accesswire.SchemeKey}}
}

// Confirmed is a call for a person alone, who has the right and has just shown
// who they are.
func Confirmed(name string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Session, Scope: name, Schemes: []string{accesswire.SchemeSession}, PersonOnly: true, RecentAuth: httpwire.RecentStepUp}
}

// Query pages a list.
type Query struct {
	httpwire.Page
}

// Short answers the page of all a call asks for, where all is a list that is
// short enough to be read whole each time.
func Short[P, B, H, T any](c *httpwire.Call[P, Query, B, H], all []T) (l httpwire.List[T], err error) {
	pos, back, err := c.OpenCursor(nil)
	if err != nil {
		return l, err
	}
	at, size := 0, c.Limit
	if len(pos) == 4 {
		at = min(int(binary.BigEndian.Uint32(pos)), len(all))
	}
	if back {
		at = max(at-size, 0)
	}
	end := min(at+size, len(all))
	l.Items, l.Offset, l.Total = all[at:end], int64(at), int64(len(all))
	place := func(n int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) } //nolint:gosec // G115: a short list
	if end < len(all) {
		if l.NextCursor, err = c.SealNext(place(end)); err != nil {
			return l, err
		}
	}
	if at > 0 {
		l.PrevCursor, err = c.SealPrev(place(at))
	}
	return l, err
}
