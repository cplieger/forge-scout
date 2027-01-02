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
// which make and remove them. standing says how the reading of one stands, and judge says
// anew what waits at a site.
func (s *Service) Calls(standing func(connection int64) (poll.Standing, bool), judge func(ctx context.Context, site int64) error) ([]*httpwire.Adapter, error) {
	s.standing, s.judge = standing, judge
	looks := wire.Right(access.RightView)
	forge, err := forgewire.Adapter(s.connector, forgewire.Rows[Request]{
		Access: looks, Change: looks, Caller: caller, Draft: s.draft, Grant: s.grant, Save: s.save, Remove: s.remove,
		// A draft or a key can show that it takes more than the right to look.
		DraftCodes: []errcode.Code{access.CodeRightRequired, codeNotYours, codeKeyless, codeKeyGone}, RemoveCodes: []errcode.Code{access.CodeRightRequired},
	})
	if err != nil {
		return nil, err
	}
	const name = "connections"
	own := &httpwire.Adapter{
		Name:   name,
		Specs:  whoseSpecs,
		Owners: []*httpwire.Owner{storewire.Owner()},
		Areas:  []httpwire.Area{{Name: name, Description: "The accounts forge-scout reads and acts as, each at one site."}},
		Endpoints: []httpwire.Endpoint{
			{
				Name: "connections.list", Method: http.MethodGet, Path: "/connections", Access: wire.Right(access.RightView), List: true, Adapter: name, Changes: []string{keep.ChangedConnections, keep.ChangedReadings},
				Query: reflect.TypeFor[wire.Query](), Response: reflect.TypeFor[httpwire.List[Doc]](),
				Summary: "List the connections", Description: "Every connected account by name, with its site, whose repositories it reads whole and whose account it is. What it brings from a repository of an owner that no connection names is for that person alone, and it acts for them alone. Of a token it says only whether it is there: with `missing`, a person has to connect the site again. forge.connect makes and changes one, forge.delete removes it. Where a site has a client_id, forge.device.begin lets a person sign in there by a short code, without a token.",
			},
			{
				Name: "connections.get", Method: http.MethodGet, Path: "/connections/{id}", Access: wire.Right(access.RightView), Adapter: name, Changes: []string{keep.ChangedConnections, keep.ChangedReadings},
				Params: reflect.TypeFor[Params](), Response: reflect.TypeFor[Doc](), Codes: []errcode.Code{wire.CodeConnectionUnknown},
				Summary: "Read a connection", Description: "One connection as connections.list has it. Send tag as If-Match to connections.save, and version to forge.delete.",
			},
			{
				Name: "connections.save", Method: http.MethodPut, Path: "/connections/{id}", Access: wire.Right(access.RightView), IfMatch: true, Adapter: name,
				Params: reflect.TypeFor[Params](), Request: reflect.TypeFor[Edit](), Response: reflect.TypeFor[Doc](), Codes: []errcode.Code{wire.CodeConnectionUnknown, codeNotYours, access.CodeRightRequired},
				Summary: "Change a connection", Description: "Gives a connection another name and other owners, both whole, and says whose account it is: one that is mine or nobody's can become everybody's, for a robot, and that is final until it is removed. Everybody who can sign in here sees the repositories of the owners. An account of somebody else stays theirs, and only they name another owner on it. Without the permission for connections a person changes the name of their own account alone. Its address and its token are changed with forge.test and forge.connect.",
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
	names, err := s.people(ctx)
	if err != nil {
		return nil, err
	}
	docs := make([]Doc, len(all))
	for i := range all {
		docs[i] = s.doc(ctx, &all[i], names)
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
	return s.told(ctx, &v)
}

// told is c for the caller.
func (s *Service) told(ctx context.Context, c *keep.Connection) (Doc, error) {
	names, err := s.people(ctx)
	if err != nil {
		return Doc{}, err
	}
	return s.doc(ctx, c, names), nil
}

func (s *Service) change(ctx context.Context, c httpwire.Call[Params, none, Edit, none]) (Doc, error) {
	revision, err := strconv.ParseInt(c.IfMatch, 10, 64)
	if err != nil {
		revision = 0
	}
	was, err := s.store.ConnectionAt(ctx, string(c.Params.ID))
	if err != nil {
		return Doc{}, answer(err)
	}
	to := was
	to.Revision, to.Name, to.Owners = revision, string(c.Body.Name), c.Body.Owners.each()
	if refused := give(ctx, &was, &to, c.Body.Whose); refused != nil {
		return Doc{}, refused
	}
	v, err := s.store.ChangeConnection(ctx, &to)
	if err != nil {
		return Doc{}, answer(err)
	}
	if v.Person != was.Person || v.Shared != was.Shared {
		s.logger.Info("connection.person.changed", "connection", v.Key, "from", whose(ctx, &was), "to", whose(ctx, &v), "by", nameOf(ctx))
	}
	s.judged(ctx, v.Site)
	return s.told(ctx, &v)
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

func (s *Service) doc(ctx context.Context, c *keep.Connection, names map[int64]string) Doc {
	d := Doc{
		CreatedAt: c.Created, APIURL: Address(c.API), ID: wire.ConnectionID(c.Key), Name: Name(c.Name), Kind: forgewire.Family(c.Kind), WebURL: Address(c.Web), ClientID: ClientID(c.Client), Account: Name(c.Account),
		Token: CredentialMissing, Tag: strconv.FormatInt(c.Revision, 10), Owners: make(Owners, len(c.Owners)), Version: forgewire.VersionOf(c.Binding), HomeNetwork: c.Home,
	}
	for i, o := range c.Owners {
		d.Owners[i] = Owner(o)
	}
	if d.Whose = whose(ctx, c); d.Whose == WhoseSomebody {
		d.Person = Name(names[c.Person])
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
	for _, o := range at.Empty {
		r.OwnersEmpty = append(r.OwnersEmpty, Owner(o))
	}
	for _, p := range at.Budget.Pools {
		if len(r.Allowances) < 20 {
			r.Allowances = append(r.Allowances, Allowance{Pool: Name(p.Name), Limit: int64(p.Limit), Remaining: int64(p.Remaining), RenewsAt: told(p.Reset)})
		}
	}
	if n := at.Now; n != nil {
		r.Now = &Round{BeganAt: n.Began.UTC(), Step: RoundStep(n.Step), Done: n.Done, Total: n.Total}
	}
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
