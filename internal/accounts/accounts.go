// Package accounts is the one place forge-scout composes the access library.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/access/account"
	"github.com/cplieger/access/ratelimit"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
)

// appName is the app in the words of an authenticator app.
const appName = "forge-scout"

// How long a session lasts unused, on a device its user called trusted and on
// another.
const (
	idle        = 30 * time.Minute
	trustedIdle = 7 * 24 * time.Hour
)

// hashMemory is what all password checks may use at once.
const hashMemory = 76 << 20

var cookies = access.CookieConfig{Name: "forge_scout_session"}

// SessionCookie is the name of the session cookie as a request carries it.
func SessionCookie() string { return cookies.CookieName() }

// CookieNames is the name of every cookie the service sets.
func CookieNames() []string { return cookies.Names() }

// Each key the service needs is derived from the app's one key file for one use.
// A rotation of that file resets every count of wrong sign-ins, makes every
// browser a new one, and asks for each authenticator app anew.
const (
	labelFailures sealed.Label = "forge-scout/internal/accounts/failures"
	labelDevices  sealed.Label = "forge-scout/internal/accounts/devices"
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
	// Copy reports a backup, whose people a new forge-scout must not be set up
	// over without its owner.
	Copy   func(context.Context) bool
	Logger *slog.Logger
}

// Service is the account service and what it stands on.
type Service struct {
	account *account.Service
	store   account.Store
	limiter *ratelimit.Limiter
	logger  *slog.Logger
}

// New builds the service. What it runs in the background goes on after ctx
// ends, until Close.
func New(ctx context.Context, c *Config) (*Service, error) {
	ctx = context.WithoutCancel(ctx)
	s := &Service{logger: c.Logger}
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
	var store account.Store = accessdb.New(c.DB)
	if c.Keyless {
		store = withoutCodes{store}
	}
	s.store = store
	authn, err := access.New(account.AuthStore(store), access.Config{
		Cookie: cookies, IdleTimeout: idle, TrustedIdleTimeout: trustedIdle, ActivityThrottle: time.Minute, Logger: c.Logger,
	})
	if err != nil {
		return nil, wrong(err)
	}
	limits := ratelimit.DefaultConfig()
	limits.Devices, limits.Logger = keys.devices, c.Logger
	if s.limiter, err = ratelimit.New(ctx, limits); err != nil {
		return nil, wrong(err)
	}
	rules := account.Rules{
		SetupTokenRequired: account.Locality{Forwarder: httpserver.NewForwarderCheck().IsForwarder, Copy: c.Copy}.TokenRequired,
		ForbiddenWords:     []string{appName},
		KeyPrefix:          "forge_scout_",
		MaxSessionsPerUser: 50,

		RevokeKeysOnCredentialChange: true,
	}
	s.account, err = account.New(ctx, account.Config{
		Store: store, Policy: account.RightsPolicy{}, Rights: Rights(),
		Authenticator: authn, Hasher: hasher, Limiter: s.limiter,
		TOTP:       account.TOTPConfig{Sealer: keys.codes, Issuer: appName},
		Rules:      func() account.Rules { return rules },
		Logger:     c.Logger,
		FailureKey: keys.failures,
	})
	if err != nil {
		return nil, errors.Join(wrong(err), s.limiter.Shutdown(ctx))
	}
	return s, nil
}

// withoutCodes stores no secret of an authenticator app: sealed with a key that ends with this
// run, it would lock its owner out after the next start.
type withoutCodes struct{ account.Store }

func (s withoutCodes) Update(ctx context.Context, fn func(tx account.Tx) error) error {
	return s.Store.Update(ctx, func(tx account.Tx) error { return fn(noCodes{tx}) })
}

type noCodes struct{ account.Tx }

func (noCodes) SetTOTP(context.Context, access.TOTP) error {
	return errors.New("accounts: the key file is missing, so no authenticator app is set up")
}

type derived struct {
	devices, codes *access.Sealer
	failures       []byte
}

func sealer(from *sealed.Sealer, label sealed.Label) (*access.Sealer, error) {
	_, key, err := from.MAC(label, nil)
	if err != nil {
		return nil, err
	}
	return access.NewSealer(key)
}

func deriveKeys(from *sealed.Sealer) (d derived, err error) {
	if d.devices, err = sealer(from, labelDevices); err != nil {
		return d, err
	}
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

// Codes counts the authenticator secrets in db, which only the key file opens.
func Codes(ctx context.Context, db *sqlitestore.DB) (int, error) {
	n := 0
	err := accessdb.New(db).View(ctx, func(tx account.Tx) error {
		all, err := tx.ListTOTP(ctx, 0, math.MaxInt32)
		n = len(all)
		return err
	})
	return n, err
}

// Audit writes one event of the sign-in into the log.
func (s *Service) Audit(_ *http.Request, e access.AuditEvent) {
	s.logger.Info("auth.event", "kind", e.Kind, "success", e.Success, "username", e.Username, "unknown_name", e.UnknownName, "user", e.UserID,
		"ip", e.IP, "method", string(e.Method), "reason", e.Reason, "session", e.SessionID, "key", e.KeyID)
}

// Close ends what the service runs in the background.
func (s *Service) Close(ctx context.Context) error {
	return errors.Join(s.account.Shutdown(ctx), s.limiter.Shutdown(ctx))
}
