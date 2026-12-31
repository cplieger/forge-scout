// Package connections connects forge-scout to a person's accounts: it keeps each
// with its token, lets forgewire check and save them, and opens them for reading.
package connections

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
)

// Config is what New composes over. Every field but Options is required.
type Config struct {
	Store *keep.Store
	// Keys seals each token.
	Keys   *sealed.Sealer
	Logger *slog.Logger
	// Options are those of the client that reads by itself through a connection, nil for none.
	Options func(connection string) []forgeapi.Option
	// People are the names of all who have an account here.
	People func(ctx context.Context) (map[int64]string, error)
}

// Service is all connections.
type Service struct {
	store     *keep.Store
	keys      *sealed.Sealer
	custody   *creds.Custody
	connector *forgewire.Connector
	options   func(connection string) []forgeapi.Option
	logger    *slog.Logger
	people    func(ctx context.Context) (map[int64]string, error)
	standing  func(connection int64) (poll.Standing, bool)
	judge     func(ctx context.Context, site int64) error
}

// New builds the service over the stored connections. It asks no site.
func New(c *Config) (*Service, error) {
	s := &Service{store: c.Store, keys: c.Keys, people: c.People, logger: c.Logger, options: c.Options}
	s.custody = creds.NewCustody(keeper{s}, creds.WithLogger(c.Logger))
	var err error
	s.connector, err = forgewire.New(forgewire.Config{Custody: s.custody, ClientOptions: []forgeapi.Option{forgeapi.WithLogger(c.Logger)}, Logger: c.Logger})
	if err != nil {
		return nil, fmt.Errorf("connections: %w", err)
	}
	return s, nil
}

// Close ends every sign-in under way and saves the last token a site gave.
func (s *Service) Close(ctx context.Context) error {
	s.connector.Close()
	return s.custody.Shutdown(ctx)
}

// Open opens a client on c that reads by itself, whose token stays the newest its
// site gave.
func (s *Service) Open(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error) {
	var options []forgeapi.Option
	if s.options != nil {
		options = s.options(c.Key)
	}
	return s.client(ctx, c, options...)
}

// reserve is what an action leaves of an account's requests for everybody else.
const reserve = 250

// OpenActing opens a client on c for what a person presses.
func (s *Service) OpenActing(ctx context.Context, c *keep.Connection) (*forgeapi.Client, error) {
	return s.client(ctx, c, forgeapi.WithMutationReserve(reserve))
}

// Ready is why nothing can go out through c, nil where its token opens.
func (s *Service) Ready(c *keep.Connection) error {
	if _, opens := s.open(c); opens {
		return nil
	}
	why := reasonUnreadable
	if c.Token == "" {
		why = forgeapi.CodeReconnectRequired
	}
	return &forgeapi.Error{Kind: forgeapi.KindUnauthorized, Code: why}
}

func (s *Service) client(ctx context.Context, c *keep.Connection, options ...forgeapi.Option) (*forgeapi.Client, error) {
	if err := s.Ready(c); err != nil {
		return nil, err
	}
	conn, reach := address(c)
	options = append(options, forgeapi.WithLogger(s.logger), forgeapi.WithPrivateAddresses(reach.PrivateAddresses), forgeapi.WithPlaintextHTTP(reach.PlaintextHTTP))
	source, err := s.custody.Source(conn, c.Key, c.Binding, options...)
	if err != nil {
		return nil, err
	}
	conn.Credential = source
	return forgeapi.Open(ctx, conn, options...)
}

// keeper gives the custody the stored tokens.
type keeper struct{ s *Service }

var _ creds.Keeper = keeper{}

func (k keeper) Load(ctx context.Context, key string) (creds.Stored, bool, error) {
	c, err := k.s.store.ConnectionAt(ctx, key)
	if errors.Is(err, keep.ErrNoConnection) {
		return creds.Stored{}, false, nil
	}
	if err != nil {
		return creds.Stored{}, false, err
	}
	text, _ := k.s.open(&c)
	return creds.Stored{Binding: c.Binding, Text: text}, true, nil
}

func (k keeper) Update(ctx context.Context, key string, next creds.Stored) (bool, error) {
	token, err := k.s.seal(key, &next)
	if err != nil {
		return false, err
	}
	return k.s.store.SaveToken(ctx, key, next.Binding, token)
}

// purpose binds a sealed token to its connection and its binding, so it opens
// nowhere else.
func purpose(key string, binding int64) sealed.Purpose {
	return sealed.Purpose("forge-scout/internal/connections/token " + strconv.Itoa(len(key)) + " " + key + " " + strconv.FormatInt(binding, 10))
}

func (s *Service) seal(key string, c *creds.Stored) (string, error) {
	return s.keys.SealAtRest(purpose(key, c.Binding), []byte(c.Text.Reveal()))
}

// open is c's token, and false where there is none or no key of today opens it.
func (s *Service) open(c *keep.Connection) (masked.Secret, bool) {
	if c.Token == "" {
		return masked.Secret{}, false
	}
	text, _, err := s.keys.OpenAtRest(purpose(c.Key, c.Binding), c.Token)
	if err != nil {
		return masked.Secret{}, false
	}
	return masked.NewSecret(string(text)), true
}

// The reasons forge-scout refuses a connection for.
const (
	reasonPlainHTTP    = "plain_http"
	reasonOtherAccount = "account_differs"
	reasonOtherSite    = "site_differs"

	// reasonUnreadable is why nothing goes out under a token that no key of today opens. The
	// site has not refused it, so it is tried again: the key file can come back.
	reasonUnreadable = "token_unreadable"
)

var families = map[string]forgeapi.Family{
	forgeapi.FamilyGitHub.String(): forgeapi.FamilyGitHub, forgeapi.FamilyGitLab.String(): forgeapi.FamilyGitLab, forgeapi.FamilyGitea.String(): forgeapi.FamilyGitea,
}

func (s *Service) draft(ctx context.Context, key string, r *Request) (*forgewire.Draft, error) {
	if key != "" {
		if err := new(wire.ConnectionID).UnmarshalText([]byte(key)); err != nil {
			return nil, fmt.Errorf("%w: %w", forgewire.ErrDraftInvalid, err)
		}
	}
	if err := s.mayDraft(ctx, key, r); err != nil {
		return nil, err
	}
	if s.keys.KeyIDs().Current == "" {
		return nil, &httpwire.Error{Code: codeKeyless, Message: "the key file is missing, so no token can be kept"}
	}
	return draftOf(r)
}

func draftOf(r *Request) (*forgewire.Draft, error) {
	d := &forgewire.Draft{
		Connection: forgeapi.Connection{WebBaseURL: string(r.WebURL), APIBaseURL: string(r.APIURL), Family: families[string(r.Kind)]},
		Reach:      forgewire.Reach{PrivateAddresses: r.HomeNetwork},
		Keep:       forgewire.Keep{Credential: r.KeepToken},
	}
	for _, a := range []Address{r.WebURL, r.APIURL} {
		if !overPlainHTTP(a) {
			continue
		}
		if !r.HomeNetwork || !atHome(a) {
			return nil, &forgewire.RefusedError{Reason: reasonPlainHTTP}
		}
		d.Reach.PlaintextHTTP = true
	}
	return d, nil
}

// scopes are what a sign-in by a short code asks for at a site of each kind: to read and
// do what forge-scout offers. A GitHub App takes no notice of them, since it has its own
// permissions.
var scopes = map[string][]string{
	forgeapi.FamilyGitHub.String(): {"repo", "workflow", "read:org"}, forgeapi.FamilyGitLab.String(): {"api"},
}

// grant is the App with which a person signs in by a short code: the one of the request,
// or the site's. One without a number says that the site has none.
func (s *Service) grant(ctx context.Context, _ string, r *Request) (creds.GrantRequest, error) {
	g := creds.GrantRequest{ClientID: string(r.ClientID), Scopes: scopes[string(r.Kind)]}
	if g.ClientID != "" {
		return g, nil
	}
	all, err := s.store.Connections(ctx)
	if err != nil {
		return g, err
	}
	for i := range all {
		if at(&all[i], r) {
			g.ClientID = all[i].Client
		}
	}
	return g, nil
}

func (s *Service) save(ctx context.Context, v *forgewire.Saving, r *Request) error {
	// The site has taken its time, and another save may have changed whose it is.
	if err := s.mayDraft(ctx, v.Key, r); err != nil {
		return err
	}
	c := &keep.Connection{
		Key: v.Key, Name: string(r.Name), Kind: v.Record.Family.String(), Web: v.Record.WebBaseURL, API: v.Connection.APIBaseURL,
		Client: string(r.ClientID), Home: v.Reach.PrivateAddresses, Account: v.Record.Account, AccountID: v.Record.AccountID, Binding: v.Record.Binding, Owners: r.Owners.each(),
	}
	var all bool
	if c.Person, all = person(ctx); !all {
		c.Client = "" // the site's stays, whatever it is by now
	}
	if v.Stored != nil {
		token, err := s.seal(v.Key, v.Stored)
		if err != nil {
			return fmt.Errorf("%w: %w", forgewire.ErrNothingSaved, err)
		}
		c.Token = token
	}
	err := s.store.SaveConnection(ctx, c, v.Expected)
	if err == nil {
		s.judged(ctx, c.Site)
	}
	return refusal(err)
}

// judged has what waits said anew after a change of whose an account or an owner is, so
// that nobody reads what is not for them any more. The next reading does it where this
// one fails.
func (s *Service) judged(ctx context.Context, site int64) {
	if err := s.judge(context.WithoutCancel(ctx), site); err != nil {
		s.logger.Warn("connection.judge.failed", "site", site, "error", err)
	}
}

func (s *Service) remove(ctx context.Context, v *forgewire.Removing) error {
	if err := s.mayChange(ctx, v.Key); err != nil {
		return err
	}
	was, err := s.store.RemoveConnection(ctx, v.Key, v.Expected)
	if err != nil {
		return refusal(err)
	}
	s.judged(ctx, was.Site)
	v.Connection, v.Reach = address(&was)
	return nil
}

// address is where c's token goes.
func address(c *keep.Connection) (forgeapi.Connection, forgewire.Reach) {
	return forgeapi.Connection{WebBaseURL: c.Web, APIBaseURL: c.API, Family: families[c.Kind]},
		forgewire.Reach{PrivateAddresses: c.Home, PlaintextHTTP: overPlainHTTP(Address(c.Web)) || overPlainHTTP(Address(c.API))}
}

// refusal tells forgewire why nothing was saved, or that nobody knows.
func refusal(err error) error {
	switch {
	case err == nil, errors.Is(err, sqlitestore.ErrUnknown):
		return err
	case errors.Is(err, keep.ErrChangedConnection):
		return fmt.Errorf("%w: %w", forgewire.ErrConnectionChanged, err)
	case errors.Is(err, keep.ErrOtherAccount):
		return &forgewire.RefusedError{Reason: reasonOtherAccount}
	case errors.Is(err, keep.ErrOtherSite):
		return &forgewire.RefusedError{Reason: reasonOtherSite}
	}
	return fmt.Errorf("%w: %w", forgewire.ErrNothingSaved, err)
}

// caller is the person behind a request.
func caller(ctx context.Context) (forgewire.Caller, error) {
	p, ok := accesswire.Principal(ctx)
	if !ok || p.User == nil {
		return forgewire.Caller{}, errors.New("connections: a request nobody admitted")
	}
	return forgewire.Caller{Principal: strconv.FormatInt(p.User.ID, 10), Session: p.SessionID}, nil
}
