package connections

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
)

type none = httpwire.None

// Calls are the calls that read and change the connections, and forgewire's,
// which make and remove them. standing says how the reading of one stands.
func (s *Service) Calls(standing func(connection int64) (poll.Standing, bool)) ([]*httpwire.Adapter, error) {
	s.standing = standing
	confirmed := wire.Confirmed(access.RightConnections)
	forge, err := forgewire.Adapter(s.connector, forgewire.Rows[Request]{
		Access: confirmed, Change: confirmed, Caller: caller, Draft: draft, Save: s.save, Remove: s.remove,
	})
	if err != nil {
		return nil, err
	}
	const name = "connections"
	own := &httpwire.Adapter{
		Name:   name,
		Owners: []*httpwire.Owner{storewire.Owner()},
		Areas:  []httpwire.Area{{Name: name, Description: "The accounts forge-scout reads and acts as, each at one site."}},
		Endpoints: []httpwire.Endpoint{
			{
				Name: "connections.list", Method: http.MethodGet, Path: "/connections", Access: wire.Right(access.RightView), List: true, Adapter: name, Changes: []string{keep.ChangedConnections},
				Query: reflect.TypeFor[wire.Query](), Response: reflect.TypeFor[httpwire.List[Doc]](),
				Summary: "List the connections", Description: "Every connected account by name, with its site and whose repositories it reads whole. Of a token it says only whether it is there: with `missing`, a person has to connect the site again. forge.connect makes and changes one, forge.delete removes it.",
			},
			{
				Name: "connections.get", Method: http.MethodGet, Path: "/connections/{id}", Access: wire.Right(access.RightView), Adapter: name, Changes: []string{keep.ChangedConnections},
				Params: reflect.TypeFor[Params](), Response: reflect.TypeFor[Doc](), Codes: []errcode.Code{wire.CodeConnectionUnknown},
				Summary: "Read a connection", Description: "One connection as connections.list has it. Send tag as If-Match to connections.save, and version to forge.delete.",
			},
			{
				Name: "connections.save", Method: http.MethodPut, Path: "/connections/{id}", Access: wire.Right(access.RightConnections), IfMatch: true, Adapter: name,
				Params: reflect.TypeFor[Params](), Request: reflect.TypeFor[Edit](), Response: reflect.TypeFor[Doc](), Codes: []errcode.Code{wire.CodeConnectionUnknown},
				Summary: "Change a connection", Description: "Gives a connection another name and other owners, both whole. Its address and its token are changed with forge.check and forge.connect.",
			},
		},
		Bindings: []httpwire.Binding{
			httpwire.Bind("connections.list", s.list), httpwire.Bind("connections.get", s.get), httpwire.Bind("connections.save", s.change),
		},
	}
	return []*httpwire.Adapter{own, forge}, nil
}

// Docs are the connections as connections.list has them.
func (s *Service) Docs(ctx context.Context) ([]Doc, error) {
	all, err := s.store.Connections(ctx)
	if err != nil {
		return nil, err
	}
	docs := make([]Doc, len(all))
	for i := range all {
		docs[i] = s.doc(&all[i])
	}
	return docs, nil
}

func (s *Service) list(ctx context.Context, c httpwire.Call[none, wire.Query, none, none]) (l httpwire.List[Doc], err error) {
	docs, err := s.Docs(ctx)
	if err != nil {
		return l, err
	}
	return wire.Short(&c, docs, func(d *Doc) string { return string(d.ID) })
}

func (s *Service) get(ctx context.Context, c httpwire.Call[Params, none, none, none]) (Doc, error) {
	v, err := s.store.ConnectionAt(ctx, string(c.Params.ID))
	if err != nil {
		return Doc{}, answer(err)
	}
	return s.doc(&v), nil
}

func (s *Service) change(ctx context.Context, c httpwire.Call[Params, none, Edit, none]) (Doc, error) {
	revision, err := strconv.ParseInt(c.IfMatch, 10, 64)
	if err != nil {
		revision = 0
	}
	v, err := s.store.ChangeConnection(ctx, string(c.Params.ID), revision, string(c.Body.Name), c.Body.Owners.each())
	if err != nil {
		return Doc{}, answer(err)
	}
	return s.doc(&v), nil
}

func answer(err error) error {
	switch {
	case errors.Is(err, keep.ErrNoConnection):
		return &httpwire.Error{Code: wire.CodeConnectionUnknown, Message: "no connection has this id"}
	case errors.Is(err, keep.ErrChangedConnection):
		return &httpwire.Error{Code: httpwire.CodeStaleVersion, Message: "the connection was changed since you read it"}
	}
	return err
}

func (s *Service) doc(c *keep.Connection) Doc {
	d := Doc{
		CreatedAt: c.Created, APIURL: Address(c.API), ID: wire.ConnectionID(c.Key), Name: Name(c.Name), Kind: forgewire.Family(c.Kind), WebURL: Address(c.Web), Account: Name(c.Account),
		Token: CredentialMissing, Tag: strconv.FormatInt(c.Revision, 10), Owners: make(Owners, len(c.Owners)), Version: forgewire.VersionOf(c.Binding), HomeNetwork: c.Home,
	}
	for i, o := range c.Owners {
		d.Owners[i] = Owner(o)
	}
	if at, ok := s.standing(c.ID); ok {
		d.Reading = reading(&at)
	} else {
		d.Reading.State = StateNone
	}
	if _, ok := s.open(c); ok {
		d.Token = CredentialSet
	}
	if d.Name == "" {
		d.Name = Name(strings.TrimPrefix(c.Web, "https://"))
	}
	return d
}

func reading(at *poll.Standing) Progress {
	told := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return new(t.UTC())
	}
	r := Progress{ReadAt: told(at.Read), WholeAt: told(at.Whole), NextAt: told(at.Next), Reason: Name(at.Trouble), State: StateCurrent}
	switch {
	case at.Trouble != "":
		r.State, r.Since = StateFailing, told(at.Since)
		if at.Next.IsZero() {
			r.State = StateStopped
		}
	case at.Read.IsZero():
		r.State = StateNone
	case at.Cut > 0:
		r.State = StatePartial
	}
	return r
}
