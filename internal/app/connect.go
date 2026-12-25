package app

import (
	"context"
	"errors"
	"net/url"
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

// The refusals of a site that is connected by its key.
var (
	noForge        = api.Code{Name: "not_a_forge", Status: 422, About: "This address answers, but it is no GitHub, GitLab, Gitea or Forgejo. Take the address you open the site at."}
	noAnswer       = api.Code{Name: "site_unreachable", Status: 502, About: "The site does not answer at this address, or its certificate is not known here. Give a certificate of your own along in certificate."}
	siteRefuses    = api.Code{Name: "site_refuses_key", Status: 422, About: "The site does not take this key, or it may not read who you are."}
	unencrypted    = api.Code{Name: "site_unencrypted", Status: 422, About: "Whoever listens on the way would get the key. If you want that all the same, such as within one machine, say unencrypted."}
	unknownAccount = api.Code{Name: "unknown_account", Status: 404, About: "The site knows no such account, or this key cannot see it.", Values: map[string]string{"account": "string"}}
	siteFailed     = api.Code{Name: "site_failed", Status: 502, About: "The site gave no usable answer. Try again."}
)

var connecting = []api.Code{noForge, noAnswer, siteRefuses, unencrypted, unknownAccount, siteFailed, siteTaken}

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
	conn.Account, conn.Owner, conn.Product, conn.Accounts = client.Login, client.ID, client.Product, client.Accounts()
	out := SiteConnected{Server: address, Product: client.Product, Login: client.Login}
	for _, account := range conn.Accounts {
		repos, failed := client.ReposOf(ctx, account)
		if sites.UnknownAccount(failed) {
			refused := api.Refuse(unknownAccount, "")
			refused.Detail = map[string]any{"account": account}
			return SiteConnected{}, refused
		}
		if failed != nil {
			return SiteConnected{}, siteRefusal(failed)
		}
		out.Accounts = append(out.Accounts, SiteAccount{Account: account, Repositories: len(repos)})
	}
	if in.Body.Try {
		return out, nil
	}
	out.ID, err = a.keep(ctx, address, conn, key)
	return out, err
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

// addressOf is the address of a site without what does not belong there.
func addressOf(typed string, plain bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(typed))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", api.Faulty("server", "malformed")
	}
	if u.Scheme == "http" && !plain {
		return "", api.Refuse(unencrypted, "")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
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
