// Package accounts is the one place forge-scout composes the access library.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/access/accesswire/signin"
	"github.com/cplieger/access/account"
	"github.com/cplieger/access/ratelimit"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/reachapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

// appName is the app in the words of an authenticator app.
const appName = "forge-scout"

// hashMemory is what all password checks may use at once.
const hashMemory = 76 << 20

var cookies = access.CookieConfig{Name: "forge_scout_session"}

// SessionCookie is the name of the session cookie as a request carries it.
func SessionCookie() string { return cookies.CookieName() }

// CookieNames is the name of every cookie the service sets.
func CookieNames() []string { return cookies.Names() }

// Each key the service needs is derived from the app's one key file for one use.
// A rotation of that file resets every count of wrong sign-ins, and asks for each
// authenticator app anew.
const (
	labelFailures sealed.Label = "forge-scout/internal/accounts/failures"
	labelTOTP     sealed.Label = "forge-scout/internal/accounts/totp"
)

// Config is what New composes over. Every field is required.
type Config struct {
	// DB is the file of the accounts, which has accessdb.Part.
	DB   *sqlitestore.DB
	Keys *sealed.Sealer
	// Keyless says that Keys end with this run, since the key file is missing: who has an
	// authenticator app cannot sign in with it then, and nobody sets one up.
	Keyless bool
	// SignIn is what [SignIn] built, whose part DB has too.
	SignIn *signin.Set
	// Client says where a request comes from, and whether its visitor came over HTTPS.
	Client func(*http.Request) access.ClientAddr
	Logger *slog.Logger
}

// WayIn is what the settings of the sign-in and of the ports ask the app for.
type WayIn struct {
	// Copied reports a backup, whose people a new forge-scout must not be set up over without
	// its owner.
	Copied func(context.Context) bool
	// Renamed hears that people call forge-scout by other names, also of a change that no page
	// has made.
	Renamed func()
	// File is the open file of the accounts, nil for a command that only opens the store.
	File   func() (*sqlitestore.DB, error)
	Logger *slog.Logger
}

// SignIn builds the settings of the sign-in: the address people open forge-scout by, what they
// need to sign in, and how long they stay. With them comes the section of the ports: the proxies
// they trust, a certificate that another program renews, and the names for monitoring. It lies
// beside the accounts, so its proxies count on the day the app's own file does not open.
func SignIn(w *WayIn) (*signin.Set, *reachapi.Section, error) {
	if w.File == nil {
		w = &WayIn{Copied: w.Copied, Renamed: func() {}, Logger: w.Logger, File: func() (*sqlitestore.DB, error) { return nil, errNoFile }}
	}
	var set *signin.Set
	names := func(ctx context.Context) (address, further []string, err error) {
		db, err := w.File()
		if err != nil {
			return nil, nil, err
		}
		return Names(ctx, db, set)
	}
	reach, err := reachapi.New(&reachapi.Config{File: w.File, Names: names, Logger: w.Logger, Save: httpwire.Access{
		Class: httpwire.Session, Schemes: []string{accesswire.SchemeSession}, Scope: access.RightOwner, PersonOnly: true, RecentAuth: httpwire.RecentFullSignIn,
	}})
	if err != nil {
		return nil, nil, wrong(err)
	}
	set, err = signin.New(signin.Config{
		App: appName, Title: appName, ReadRight: access.RightSettings, Logger: w.Logger,
		Sections: []settings.Definition{reach.Definition()}, Rows: []settingsapi.Row{reach.Row()}, Landed: reach.Apply,
		Named: func(signin.Address) { w.Renamed() },
		Rules: account.Rules{
			SetupTokenRequired: account.Locality{Forwarder: httpserver.NewForwarderCheck().IsForwarder, Copy: w.Copied}.TokenRequired,
			KeyPrefix:          "forge_scout_",
		},
	})
	if err != nil {
		return nil, nil, wrong(err)
	}
	return set, reach, nil
}

var errNoFile = errors.New("accounts: their file is not open")

// Names are the address people open forge-scout by, and its further names.
func Names(ctx context.Context, db *sqlitestore.DB, set *signin.Set) (address, further []string, err error) {
	err = db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		at, err := set.Address(ctx, tx)
		if at.Address != "" {
			address = []string{string(at.Address)}
		}
		for _, a := range at.Aliases {
			further = append(further, string(a))
		}
		return err
	})
	return address, further, err
}

// Service is the account service and what it stands on.
type Service struct {
	account *account.Service
	store   account.Store
	limiter *ratelimit.Limiter
	// unfollow ends that the service follows the settings of the sign-in.
	unfollow func()
	logger   *slog.Logger
}

// New builds the service. What it runs in the background goes on after ctx
// ends, until Close.
func New(ctx context.Context, c *Config) (_ *Service, err error) {
	ctx = context.WithoutCancel(ctx)
	s := &Service{logger: c.Logger}
	if s.unfollow, err = c.SignIn.Open(ctx, c.DB); err != nil {
		return nil, wrong(err)
	}
	defer func() {
		if err != nil {
			s.unfollow()
		}
	}()
	budget, err := access.NewHashBudget(hashMemory)
	if err != nil {
		return nil, wrong(err)
	}
	hasher, err := access.NewHasher(access.HasherConfig{Budget: budget})
	if err != nil {
		return nil, wrong(err)
	}
	keys, err := deriveKeys(c.Keys)
	if err != nil {
		return nil, wrong(err)
	}
	store := accessdb.New(c.DB)
	s.store = store
	authn, err := access.New(account.AuthStore(store), access.Config{
		Cookie: cookies, TimeoutSource: c.SignIn.Timeouts, ClientAddr: c.Client, ActivityThrottle: time.Minute, Logger: c.Logger,
	})
	if err != nil {
		return nil, wrong(err)
	}
	limits := ratelimit.DefaultConfig()
	limits.Logger = c.Logger
	if s.limiter, err = ratelimit.New(ctx, limits); err != nil {
		return nil, wrong(err)
	}
	codes := account.TOTPConfig{Sealer: keys.codes, Issuer: appName}
	if c.Keyless {
		codes.Sealer, codes.Away = nil, true
	}
	s.account, err = account.New(ctx, account.Config{
		Store: store, Policy: account.RightsPolicy{}, Rights: Rights(),
		Authenticator: authn, Hasher: hasher, Limiter: s.limiter,
		TOTP:       codes,
		Rules:      c.SignIn.Rules,
		FirstOwner: c.SignIn.FirstOwner(),
		Logger:     c.Logger,
		FailureKey: keys.failures,
	})
	if err != nil {
		return nil, errors.Join(wrong(err), s.limiter.Shutdown(ctx))
	}
	return s, nil
}

type derived struct {
	codes    *access.Sealer
	failures []byte
}

func sealer(from *sealed.Sealer, label sealed.Label) (*access.Sealer, error) {
	_, key, err := from.MAC(label, nil)
	if err != nil {
		return nil, err
	}
	return access.NewSealer(key)
}

func deriveKeys(from *sealed.Sealer) (d derived, err error) {
	if d.codes, err = sealer(from, labelTOTP); err != nil {
		return d, err
	}
	_, d.failures, err = from.MAC(labelFailures, nil)
	return d, err
}

func wrong(err error) error { return fmt.Errorf("accounts: %w", err) }

// Account is access's service, for its guard and its commands.
func (s *Service) Account() *account.Service { return s.account }

// People are the names of all who have an account.
func (s *Service) People(ctx context.Context) (map[int64]string, error) {
	names := map[int64]string{}
	return names, s.store.View(ctx, func(tx account.Tx) error {
		all, err := tx.ListUsers(ctx)
		for i := range all {
			names[all[i].ID] = all[i].Username
		}
		return err
	})
}

// Note writes into the security log what the person behind ctx, or whoever sets forge-scout up,
// asks for about something. Where it cannot, nobody may go on.
func (s *Service) Note(ctx context.Context, asks, about string) error {
	by := account.OutOfBand("setup")
	if p, is := accesswire.Principal(ctx); is {
		by = account.As(p)
	}
	return s.store.Update(ctx, func(tx account.Tx) error {
		_, err := s.account.AppendLog(ctx, tx, account.AppEntry{Kind: "forge_scout." + asks, Detail: about, Actor: by})
		return err
	})
}

// Close ends what the service runs in the background.
func (s *Service) Close(ctx context.Context) error {
	s.unfollow()
	return errors.Join(s.account.Shutdown(ctx), s.limiter.Shutdown(ctx))
}
