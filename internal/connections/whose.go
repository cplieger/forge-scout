package connections

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
)

// codeNotYours answers whoever wants an account that belongs to somebody else.
const codeNotYours errcode.Code = "connection_belongs_to_somebody"

// codeKeyless answers whoever wants to connect an account without the right key file.
const codeKeyless errcode.Code = "key_file_missing"

// codeKeyGone answers them while the file went away and forge-scout still has its key.
const codeKeyGone errcode.Code = "secret_key_file_gone"

var whoseSpecs = map[errcode.Code]httpwire.Spec{
	codeNotYours: {Status: http.StatusForbidden, Remediation: "Send whose as connections.list has it. Whoever has a token of that account connects it as their own. An account for everybody is one until somebody removes it.", NoEffect: true},
	codeKeyless:  {Status: http.StatusServiceUnavailable, Remediation: "Put the right key file back, or mount the disk it is on, and start forge-scout again: without it no token can be kept.", NoEffect: true},
	codeKeyGone:  {Status: http.StatusConflict, Remediation: "Put the right key file back, or mount the disk it is on. Do not stop forge-scout before that: it alone still has the key, and every token would be lost.", NoEffect: true},
}

// person is who asks, or whose key does, and whether they may change the connections of
// everybody.
func person(ctx context.Context) (id int64, all bool) {
	p, ok := accesswire.Principal(ctx)
	if !ok || p.User == nil {
		return 0, false
	}
	return p.User.ID, p.May(access.RightConnections)
}

// nameOf is what who asks is called.
func nameOf(ctx context.Context) string {
	if p, ok := accesswire.Principal(ctx); ok && p.User != nil {
		return p.User.Username
	}
	return ""
}

// may reports whether who asks may change c, which is new where it has no owner of its
// own yet. A person changes their own account. A key does what was ticked for it.
func may(ctx context.Context, c *keep.Connection) bool {
	id, all := person(ctx)
	p, _ := accesswire.Principal(ctx)
	return all || id != 0 && !p.IsAPIKey() && c.Person == id
}

func refused() error {
	e := access.RightRequired(access.RightConnections, nil)
	return &httpwire.Error{Code: e.Code, Message: e.Detail}
}

// mayDraft refuses a draft of an account that belongs to somebody else who is here: whoever
// leads its token to another address has it. It also refuses what only somebody with the
// right to change the connections may send. Without that a person connects accounts of
// their own where a site is connected already, and names no owner: else whoever may only
// look could have forge-scout ask any machine of the home network, and show everybody what
// one account reads.
func (s *Service) mayDraft(ctx context.Context, key string, r *Request) error {
	id, all := person(ctx)
	conns, err := s.store.Connections(ctx)
	if err != nil {
		return err
	}
	it, known := &keep.Connection{Person: id}, false
	for i := range conns {
		c := &conns[i]
		if c.Key == key {
			it = c
		}
		known = known || at(c, r) && c.API == string(r.APIURL) && c.Home == r.HomeNetwork && (r.ClientID == "" || c.Client == string(r.ClientID))
	}
	if it.Person != 0 && it.Person != id {
		return notYours()
	}
	if all {
		return nil
	}
	if !known || !may(ctx, it) || !alike(it.Owners, r.Owners.each()) {
		return refused()
	}
	return nil
}

// at reports that c is at the address of r.
func at(c *keep.Connection, r *Request) bool {
	return c.Web == strings.TrimSuffix(string(r.WebURL), "/")
}

// mayChange refuses a change of the connection with key by somebody who may not.
func (s *Service) mayChange(ctx context.Context, key string) error {
	if _, all := person(ctx); all {
		return nil
	}
	c, err := s.store.ConnectionAt(ctx, key)
	if errors.Is(err, keep.ErrNoConnection) {
		return nil // it is gone already
	}
	if err != nil {
		return refusal(err)
	}
	if !may(ctx, &c) {
		return refused()
	}
	return nil
}

// shows reports an owner that is not named yet on an account of somebody else: naming
// one shows everybody what only that person sees, so it is theirs to do.
func shows(id int64, c *keep.Connection, owners []string) bool {
	return c.Person != 0 && c.Person != id && slices.ContainsFunc(owners, func(o string) bool {
		return !slices.ContainsFunc(c.Owners, func(v string) bool { return strings.EqualFold(o, v) })
	})
}

func notYours() error {
	return &httpwire.Error{Code: codeNotYours, Message: "the account belongs to somebody else, or to everybody"}
}

func alike(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(o string) bool {
		return !slices.ContainsFunc(b, func(v string) bool { return strings.EqualFold(o, v) })
	})
}

func whose(ctx context.Context, c *keep.Connection) Whose {
	id, _ := person(ctx)
	switch {
	case c.Shared:
		return WhoseEverybody
	case c.Person == 0:
		return WhoseNobody
	case c.Person == id:
		return WhoseMine
	}
	return WhoseSomebody
}

// give makes to, which has the new name and owners of was, the account of whom the caller
// says, where they may do all that. An account of somebody who is here stays theirs, and
// one for everybody stays that: all have seen what it brought, and may be acting with it.
func give(ctx context.Context, was, to *keep.Connection, by Whose) error {
	id, all := person(ctx)
	is := whose(ctx, was)
	if !all && (!may(ctx, was) || by != is || !alike(was.Owners, to.Owners)) {
		return refused()
	}
	switch {
	case shows(id, was, to.Owners):
		return notYours()
	case by == is:
	case by == WhoseEverybody && is != WhoseSomebody:
		to.Person, to.Shared = 0, true
	case by == WhoseMine && is == WhoseNobody:
		to.Person = id
	default:
		return notYours()
	}
	return nil
}
