package app

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/reading"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/api"
	"github.com/cplieger/go/core/masked"
)

// accountWord is what a refusal names the account under.
const accountWord = "account"

// The refusals of a site that is connected by its key.
var (
	noForge        = api.Code{Name: "not_a_forge", Status: 422, About: "This address answers, but it is no GitHub, GitLab, Gitea or Forgejo. Take the address you open the site at."}
	noAnswer       = api.Code{Name: "site_unreachable", Status: 502, About: "The site does not answer at this address, or its certificate is not known here. Give a certificate of your own along in certificate."}
	siteRefuses    = api.Code{Name: "site_refuses_key", Status: 422, About: "The site does not take this key, or it may not read who you are."}
	unencrypted    = api.Code{Name: "site_unencrypted", Status: 422, About: "Whoever listens on the way would get the key. If you want that all the same, such as within one machine, say unencrypted."}
	unknownAccount = api.Code{Name: "unknown_account", Status: 404, About: "The site knows no such account, or this key cannot see it.", Values: map[string]string{accountWord: "string"}}
	accountRefuses = api.Code{Name: "account_refuses_key", Status: 422, About: "The site takes this key, but the key may not see the repositories of this account.", Values: map[string]string{accountWord: "string"}}
	siteFailed     = api.Code{Name: "site_failed", Status: 502, About: "The site gave no usable answer. Try again."}
)

var connecting = []api.Code{noForge, noAnswer, siteRefuses, unencrypted, unknownAccount, accountRefuses, siteFailed, siteTaken}

// connect asks a site with the key and then keeps both. Nothing is kept when
// something does not fit.
func (a *App) connect(ctx context.Context, in struct{ Body SiteConnect }) (SiteConnected, error) {
	address, err := addressOf(in.Body.Server, in.Body.Unencrypted)
	if err != nil {
		return SiteConnected{}, err
	}
	key := masked.NewSecret(strings.TrimSpace(in.Body.Key))
	conn := &store.Connection{Added: time.Now(), Accounts: in.Body.Accounts, You: in.Body.You, Certificate: in.Body.Certificate, Unencrypted: in.Body.Unencrypted}
	site, opts := a.Reader.Site(address)
	client, err := sites.OpenKey(ctx, site, conn, key, opts...)
	if err != nil {
		return SiteConnected{}, siteRefusal(err)
	}
	defer client.Close()
	conn.Account, conn.Owner, conn.Product = client.Login, client.ID, client.Product
	out := SiteConnected{Server: address, Product: client.Product, Login: client.Login}
	for _, account := range client.Accounts() {
		repos, failed := client.ReposOf(ctx, account)
		if failed != nil {
			return SiteConnected{}, accountRefusal(failed, account)
		}
		out.Accounts = append(out.Accounts, SiteAccount{Account: account, Repositories: len(repos)})
	}
	if in.Body.Try {
		return out, nil
	}
	out.ID, err = a.keep(ctx, address, conn, key)
	return out, err
}

// accountRefusal is what a person reads when one of the accounts cannot be
// read.
func accountRefusal(err error, account string) error {
	code := unknownAccount
	if !sites.UnknownAccount(err) {
		if sites.Code(err) != sites.CodeNotAllowed {
			return siteRefusal(err)
		}
		code = accountRefuses
	}
	refused := api.Refuse(code, "")
	refused.Detail = map[string]any{accountWord: account}
	return refused
}

// keep stores a connection with its key, sealed, and begins to read it.
func (a *App) keep(ctx context.Context, address string, conn *store.Connection, key masked.Secret) (id uint64, err error) {
	err = a.Reader.DB.Update(ctx, func(tx *bolttable.Tx) error {
		if conn.Server, err = store.ServerNumber(tx, address); err != nil {
			return err
		}
		if conn.Key, err = a.Reader.Sealer.Seal(reading.Purpose(conn), []byte(key.Reveal())); err != nil {
			return err
		}
		if id, err = store.Connections.NextID(tx); err != nil {
			return err
		}
		return store.Connections.Insert(tx, id, conn)
	})
	if errors.Is(err, bolttable.ErrConflict) {
		return 0, api.Refuse(siteTaken, "")
	}
	if err != nil {
		return 0, err
	}
	a.Sites.Changed()
	a.read(ctx, id)
	return id, nil
}

// addressOf is the address of a site without what does not belong there, in
// one spelling, so that nothing is read twice.
func addressOf(typed string, plain bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(typed))
	usual, known := map[string]string{"https": "443", "http": "80"}[schemeOf(u)]
	if err != nil || !known || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !rightPort(u.Port()) {
		return "", api.Faulty("server", "malformed")
	}
	if u.Scheme != "https" && !plain {
		return "", api.Refuse(unencrypted, "")
	}
	u.Host = strings.TrimSuffix(strings.ToLower(u.Host), ":"+usual)
	return strings.TrimSuffix(u.String(), "/"), nil
}

func schemeOf(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.Scheme
}

func rightPort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return port == "" || err == nil && n > 0
}

// siteRefusal is what a person reads when a site cannot be opened.
func siteRefusal(err error) error {
	fail, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case sites.Code(err) == sites.CodeKeyRefused:
		return api.Refuse(siteRefuses, "")
	case !ok:
		return err
	case sites.NoForge(err):
		return api.Refuse(noForge, "")
	case fail.Code == forgeapi.CodeConnectionInvalid:
		return api.Faulty("certificate", "malformed") // the address was looked at before
	case fail.Code == forgeapi.CodeTLSRefused:
		return api.Refuse(noAnswer, "")
	}
	switch sites.Code(err) {
	case sites.CodeNotAllowed:
		return api.Refuse(siteRefuses, "")
	case sites.CodeUnreachable:
		return api.Refuse(noAnswer, "")
	}
	return api.Refuse(siteFailed, "")
}
