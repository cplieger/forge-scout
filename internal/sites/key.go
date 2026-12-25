package sites

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/masked"
)

// errNotOffered is what a site cannot tell, or not in this version of it.
var errNotOffered = errors.New("this site does not offer it")

// OpenKey opens the site of conn with a key somebody pasted, and asks it whose
// key that is. The address may be one of the home network: only somebody who
// may manage sites names it.
func OpenKey(ctx context.Context, site forgeapi.Connection, conn *store.Connection, key masked.Secret, opts ...forgeapi.Option) (*Client, error) { //nolint:gocritic // hugeParam: as Open
	if conn.Certificate != "" {
		site.CABytes = []byte(conn.Certificate)
	}
	if family, known := families[conn.Product]; known {
		site.Family = family
	}
	opts = append([]forgeapi.Option{forgeapi.WithPrivateAddresses(true), forgeapi.WithPlaintextHTTP(conn.Unencrypted)}, opts...)
	source, err := forgeapi.NewStaticSource(site, key, opts...)
	if err != nil {
		return nil, err
	}
	site.Credential = source
	c, err := forgeapi.Open(ctx, site, onlyReading(opts)...)
	if err != nil {
		if NoForge(err) && answersWithoutKey(ctx, site, opts) {
			return nil, errKeyRefused
		}
		return nil, err
	}
	me, err := c.Whoami(ctx)
	if err != nil {
		c.Close()
		return nil, err
	}
	caps := c.Caps()
	out := &Client{c: c, Login: me.Login, ID: me.ID, Product: productOf(caps), hub: caps.Family == forgeapi.FamilyGitHub, accounts: conn.Accounts}
	if len(out.accounts) == 0 {
		out.accounts = []string{me.Login}
	}
	return out, nil
}

// families are the kinds of site by what they run. A site that is known is not
// asked again what it is.
var families = map[string]forgeapi.Family{
	"github": forgeapi.FamilyGitHub, "gitlab": forgeapi.FamilyGitLab, "gitea": forgeapi.FamilyGitea, "forgejo": forgeapi.FamilyGitea,
}

// NoForge reports that the address is of none of the four.
func NoForge(err error) bool {
	fail, ok := errors.AsType[*forgeapi.Error](err)
	return ok && fail.Code == forgeapi.CodeFamilyUndetected
}

// answersWithoutKey reports that the site says what it is when no key is sent.
// Gitea and Forgejo refuse even that question with a wrong one.
func answersWithoutKey(ctx context.Context, site forgeapi.Connection, opts []forgeapi.Option) bool { //nolint:gocritic // hugeParam: as Open
	site.Credential, site.Anonymous = nil, true
	c, err := forgeapi.Open(ctx, site, onlyReading(opts)...)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// productOf is what a site runs, in the words of the calls.
func productOf(caps forgeapi.ConnectionCaps) string { //nolint:gocritic // hugeParam: forgeapi answers it by value
	if caps.Family == forgeapi.FamilyGitHub {
		return "github"
	}
	return caps.Product.String()
}

// onlyReading is opts for a client that changes nothing at the site and leaves
// half of what it allows to others.
func onlyReading(opts []forgeapi.Option) []forgeapi.Option {
	return append([]forgeapi.Option{
		forgeapi.WithMutations(false),
		forgeapi.WithMutationReserve(math.MaxInt32), // more than any allowance: then half of it stays free
		// Gitea and Forgejo are asked for the checks of each pull request: for
		// all of them, not only the first few.
		forgeapi.WithStatusReadsPerInterval(1000), forgeapi.WithStatusTimePerInterval(3 * time.Minute),
	}, opts...)
}

// ReposOf are the repositories of account that the key can see.
func (c *Client) ReposOf(ctx context.Context, account string) ([]forgeapi.Repository, error) {
	return whole(ctx, func(ctx context.Context) ([]forgeapi.Repository, error) {
		return forgeapi.ListAll(ctx, c.c.ListRepos, func(r forgeapi.Repository) int64 { return r.ForgeID }, forgeapi.WithOwner(account)) //nolint:gocritic // hugeParam: ListAll fixes it
	})
}

// UnknownAccount reports that the site does not know the account asked for.
func UnknownAccount(err error) bool {
	fail, ok := errors.AsType[*forgeapi.Error](err)
	return ok && (fail.Code == forgeapi.CodeOwnerUnresolved || fail.Code == forgeapi.CodeListOwnerInvalid)
}

// fullPulls are the open pull requests of the repositories rows name, whole:
// outside GitHub the list of an account lacks their checks and branches. A
// repository that refuses is left out, and err names it. Those done holds were
// asked already.
func (c *Client) fullPulls(ctx context.Context, rows []forgeapi.PullRequest, ours func(repo int64) bool, done map[int64]bool) (out []forgeapi.PullRequest, err error) {
	for i := range rows {
		if done[rows[i].RepoForgeID] || !ours(rows[i].RepoForgeID) {
			continue
		}
		done[rows[i].RepoForgeID] = true
		repo := rows[i].Repo
		full, failed := whole(ctx, func(ctx context.Context) ([]forgeapi.PullRequest, error) {
			return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.PullRequest], error) {
				return c.c.ListPRs(ctx, repo, opts...)
			}, keyOf, forgeapi.WithState(forgeapi.ListStateOpen), forgeapi.WithReviews(false))
		})
		if failed != nil && Ends(failed) {
			return nil, failed
		}
		err = errors.Join(err, failed)
		out = append(out, full...)
	}
	return out, err
}
