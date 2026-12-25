// Package sites asks GitHub, GitLab, Gitea and Forgejo for what forge-scout
// shows, with the key of a GitHub App or with one a person pasted. Everything goes through forgeapi, which counts the
// requests, keeps half of the allowance free, waits when GitHub says so and
// asks only whether something changed where it can.
package sites

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/appsetup"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/actions"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/go/core/masked"
)

// The reasons why something could not be read, as the calls name them.
const (
	CodeKeyRefused   = "key_refused"
	CodeNotInstalled = "not_installed"
	CodeSuspended    = "suspended"
	CodeNotAllowed   = "not_allowed"
	codeWaiting      = "waiting"
	CodeUnreachable  = "unreachable"
	codeIncomplete   = "incomplete"
	codeNoAccount    = "unknown_account"
	codeTooLong      = "took_too_long"
	codeNotOffered   = "not_offered"
	codeFailed       = "failed"
)

var (
	// errNotInstalled is an App nobody installed on its account yet.
	errNotInstalled = errors.New("the App is not installed on its account")
	// ErrNoAccount is an account that was there and is not any more, or that the
	// key may no longer see.
	ErrNoAccount = errors.New("an account cannot be read")
	// ErrIncomplete is a reading that has to be repeated to be whole.
	ErrIncomplete = errors.New("it changed while it was read")
	// errKeyRefused is a site that answers without the key and not with it.
	errKeyRefused = errors.New("the site refuses the key")
	// errSuspended is an App whose owner stopped it.
	errSuspended = errors.New("the App is suspended by its owner")
)

// Code is why err happened, for a person and a program.
func Code(err error) string {
	fail, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case errors.Is(err, errNotInstalled):
		return CodeNotInstalled
	case errors.Is(err, errKeyRefused):
		return CodeKeyRefused
	case errors.Is(err, errSuspended):
		return CodeSuspended
	case errors.Is(err, errNotOffered):
		return codeNotOffered
	case errors.Is(err, ErrNoAccount):
		return codeNoAccount
	case errors.Is(err, ErrIncomplete):
		return codeIncomplete
	case errors.Is(err, context.DeadlineExceeded):
		return codeTooLong
	case !ok:
		return codeFailed
	case fail.Kind == forgeapi.KindUnauthorized, fail.Code == forgeapi.CodeAppKeyInvalid, fail.Code == forgeapi.CodeCredentialChanged:
		return CodeKeyRefused
	case fail.Kind == forgeapi.KindRateLimited, fail.Kind == forgeapi.KindDeferred:
		return codeWaiting
	case fail.Kind == forgeapi.KindForbidden:
		return CodeNotAllowed
	case fail.Code == forgeapi.CodeListIncomplete, fail.Code == forgeapi.CodeListChanged:
		return codeIncomplete
	case fail.Kind == forgeapi.KindTransient, fail.Code == forgeapi.CodeUnreachable, fail.Status >= http.StatusInternalServerError:
		return CodeUnreachable
	}
	return codeFailed
}

// Ends reports that err stands for everything asked with the same key: there
// is no use in asking for the next repository.
func Ends(err error) bool { return OfAll(Code(err)) || errors.Is(err, context.Canceled) }

// NotOffered reports that the site has no such thing to tell. That is no
// fault, and does not change until the site is updated.
func NotOffered(err error) bool { return errors.Is(err, errNotOffered) }

// OfAll reports that code is the trouble of a whole account, and not of one of
// its repositories.
func OfAll(code string) bool {
	switch code {
	case CodeKeyRefused, CodeNotInstalled, CodeSuspended, codeWaiting, CodeUnreachable, codeNotOffered, codeTooLong:
		return true
	}
	return false
}

// Client reads the accounts of one connection.
type Client struct {
	c        *forgeapi.Client
	Login    string // of the App's account, or of whose key it is, as it is today
	Product  string // what the site runs
	ID       int64  // of that account
	accounts []string
	hub      bool // it is a GitHub
	app      bool // it reads with an App's key
	// Missing are the permissions the App was made for and does not have here.
	Missing []string
}

// Open finds the installation of the App of conn on its own account and
// answers a client for it. Its keys can only read, whatever the App may do.
func Open(ctx context.Context, site forgeapi.Connection, conn *store.Connection, key masked.Secret, opts ...forgeapi.Option) (*Client, error) { //nolint:gocritic // hugeParam: forgeapi takes it by value
	app := AppOf(site.WebBaseURL, conn)
	app.Key = key
	places, _, err := appsetup.Places(ctx, site, app, conn.Asked, opts...)
	if err != nil {
		return nil, err
	}
	for i := range places {
		if places[i].Owner.ForgeID == conn.Owner {
			return open(ctx, site, &places[i], conn, key, opts)
		}
	}
	return nil, errNotInstalled
}

func open(ctx context.Context, site forgeapi.Connection, place *appsetup.Place, conn *store.Connection, key masked.Secret, opts []forgeapi.Option) (*Client, error) { //nolint:gocritic // hugeParam: as Open
	if place.Suspended {
		return nil, errSuspended
	}
	appKey, err := creds.ParseAppKeyPEM(strconv.FormatInt(conn.App, 10), []byte(key.Reveal()))
	if err != nil {
		return nil, err
	}
	site.Family = forgeapi.FamilyGitHub
	site.Credential, err = creds.NewAppSource(site, appKey, creds.AppSourceConfig{
		Installation: creds.InstallationByID(place.ID),
		Grant:        creds.AppGrant{Permissions: readOnly(conn.Asked, place.Missing)},
	}, opts...)
	if err != nil {
		return nil, err
	}
	c, err := forgeapi.Open(ctx, site, onlyReading(opts)...)
	if err != nil {
		return nil, err
	}
	return &Client{
		c: c, Login: place.Owner.Login, ID: place.Owner.ForgeID, Product: productOf(c.Caps()), Missing: place.Missing,
		accounts: []string{place.Owner.Login}, hub: true, app: true,
	}, nil
}

// readOnly is asked without what is missing altogether, all of it to read.
func readOnly(asked map[string]string, missing []string) map[string]string {
	out := map[string]string{"metadata": "read"}
	for name := range asked {
		out[name] = "read"
	}
	for _, m := range missing {
		for name := range asked {
			if m == name+": read" {
				delete(out, name)
			}
		}
	}
	return out
}

// AppOf is conn as appsetup knows it, without the key.
func AppOf(address string, conn *store.Connection) appsetup.App {
	return appsetup.App{
		ID: conn.App, ClientID: conn.ClientID, Name: conn.AppName, InstallURL: conn.InstallURL, WebBaseURL: address,
		OwnerID: conn.Owner, OwnerLogin: conn.Account, OwnerIsOrg: conn.Org,
	}
}

// Accounts are the accounts the client reads.
func (c *Client) Accounts() []string { return c.accounts }

// Close lets go of the client's lines.
func (c *Client) Close() { c.c.Close() }

// Repos are the repositories the connection reads, the archived ones left out:
// those the App was given, or all of its accounts that the key can see. gaps
// are the accounts that could not be read, by name; the others are whole.
func (c *Client) Repos(ctx context.Context) (out []forgeapi.Repository, gaps []string, err error) {
	var all []forgeapi.Repository
	if c.app {
		all, err = c.given(ctx)
	}
	for _, account := range c.accounts {
		if c.app {
			break
		}
		some, failed := c.ReposOf(ctx, account)
		if failed != nil && Ends(failed) {
			return nil, nil, failed
		}
		if failed != nil {
			gaps = append(gaps, account)
		}
		all = append(all, some...)
	}
	for i := range all {
		if !all[i].Archived {
			out = append(out, all[i])
		}
	}
	return out, gaps, err
}

// given are the repositories an App's installation may see.
func (c *Client) given(ctx context.Context) ([]forgeapi.Repository, error) {
	return whole(ctx, func(ctx context.Context) ([]forgeapi.Repository, error) {
		return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Repository], error) {
			return apps.ListInstallationRepos(ctx, c.c, opts...)
		}, func(r forgeapi.Repository) int64 { return r.ForgeID }) //nolint:gocritic // hugeParam: ListAll fixes it
	})
}

type pullKey struct {
	repo   int64
	number int
}

func keyOf(p forgeapi.PullRequest) pullKey { //nolint:gocritic // hugeParam: ListAll fixes it
	return pullKey{p.RepoForgeID, p.Ref.Number}
}

// each lists for one account after another. After an err that does not end
// everything gaps are the accounts that are not whole, and the rest is there.
func each[T any](accounts []string, list func(account string) ([]T, error)) (out []T, gaps []string, err error) {
	for _, account := range accounts {
		rows, failed := list(account)
		if failed != nil && Ends(failed) {
			return nil, nil, failed
		}
		if failed != nil {
			gaps, err = append(gaps, account), errors.Join(err, failed)
		}
		out = append(out, rows...)
	}
	return out, gaps, err
}

// Pulls are the open pull requests of the accounts in the repositories ours
// takes: the list of an account also names public ones nobody chose.
func (c *Client) Pulls(ctx context.Context, ours func(repo int64) bool) (out []forgeapi.PullRequest, gaps []string, err error) {
	done := map[int64]bool{}
	return each(c.accounts, func(account string) ([]forgeapi.PullRequest, error) {
		rows, err := whole(ctx, func(ctx context.Context) ([]forgeapi.PullRequest, error) {
			opts := []forgeapi.ListOption{forgeapi.WithOwner(account)}
			if c.hub {
				opts = append(opts, forgeapi.WithReviews(false))
			}
			return forgeapi.ListAll(ctx, c.c.ListMyPRs, keyOf, opts...)
		})
		if err == nil && !c.hub {
			rows, err = c.fullPulls(ctx, rows, ours, done)
		}
		return slices.DeleteFunc(rows, func(p forgeapi.PullRequest) bool { return !ours(p.RepoForgeID) }), err //nolint:gocritic // hugeParam: slices fixes it
	})
}

// Pull is one pull request, and whether it is still open. One that is not
// there any more is not open.
func (c *Client) Pull(ctx context.Context, repo forgeapi.RepoRef, number int) (pull forgeapi.PullRequest, open bool, err error) {
	pull, err = c.c.ReadPR(ctx, repo, forgeapi.PRRef{Number: number}, forgeapi.WithReviews(false))
	if notThere(err) {
		return pull, false, nil
	}
	return pull, pull.State == forgeapi.PRStateOpen, err
}

// Issues are the open issues of the accounts.
func (c *Client) Issues(ctx context.Context) (out []forgeapi.Issue, gaps []string, err error) {
	return each(c.accounts, func(account string) ([]forgeapi.Issue, error) {
		return whole(ctx, func(ctx context.Context) ([]forgeapi.Issue, error) {
			return forgeapi.ListAll(ctx, c.c.ListMyIssues, func(i forgeapi.Issue) int64 { return i.ForgeID }, forgeapi.WithOwner(account)) //nolint:gocritic // hugeParam: ListAll fixes it
		})
	})
}

// Issue is one issue, and whether it is still open there. One that was deleted
// or moved to another repository is not.
func (c *Client) Issue(ctx context.Context, repo forgeapi.RepoRef, number int) (issue forgeapi.Issue, open bool, err error) {
	issue, err = c.c.ReadIssue(ctx, repo, forgeapi.IssueRef{Number: number})
	if notThere(err) {
		return issue, false, nil
	}
	// One that moved is read where it is now.
	return issue, issue.State == forgeapi.IssueStateOpen && issue.Repo.ID == repo.ID, err
}

func notThere(err error) bool {
	fail, ok := errors.AsType[*forgeapi.Error](err)
	return ok && fail.Kind == forgeapi.KindNotFound
}

// Run is one run, which the site may have deleted.
func (c *Client) Run(ctx context.Context, repo forgeapi.RepoRef, id int64) (run forgeapi.Run, found bool, err error) {
	run, err = c.c.ReadRun(ctx, repo, forgeapi.RunRef{ID: id})
	if notThere(err) {
		return run, false, nil
	}
	return run, err == nil, err
}

// Workflows are the workflows of repo. listed is false where the site has no
// such list: then only the runs tell of them.
func (c *Client) Workflows(ctx context.Context, repo forgeapi.RepoRef) (flows []actions.Workflow, listed bool, err error) {
	if !c.hub {
		return nil, false, nil
	}
	flows, err = whole(ctx, func(ctx context.Context) ([]actions.Workflow, error) {
		return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[actions.Workflow], error) {
			return actions.ListWorkflows(ctx, c.c, repo, opts...)
		}, func(w actions.Workflow) int64 { return w.ID }) //nolint:gocritic // hugeParam: ListAll fixes it
	})
	return flows, true, err
}

// Runs are the runs of repo created since since. A repository that has them
// switched off, as its record or the missing list says, has none now: off.
func (c *Client) Runs(ctx context.Context, repo *forgeapi.Repository, since time.Time) (runs []forgeapi.Run, off bool, err error) {
	if has, _ := repo.Affordances.Support(forgeapi.CapHasRuns); has == forgeapi.SupportNo {
		return nil, true, nil
	}
	runs, err = whole(ctx, func(ctx context.Context) ([]forgeapi.Run, error) {
		return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Run], error) {
			return c.c.ListRuns(ctx, repo.Ref, opts...)
		}, func(r forgeapi.Run) int64 { return r.Ref.ID }, forgeapi.WithSince(since)) //nolint:gocritic // hugeParam: ListAll fixes it
	})
	fail, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case ok && (fail.Code == forgeapi.CodeCapabilityUnsupported || fail.Code == forgeapi.CodeRunUndated):
		return nil, false, errors.Join(errNotOffered, err)
	case !c.hub && notThere(err):
		return nil, true, nil
	}
	return runs, false, err
}

// whole asks once more for a list that changed while it was read, or came with
// a hole in it. A list is answered whole or not at all.
func whole[T any](ctx context.Context, list func(context.Context) ([]T, error)) ([]T, error) {
	rows, err := list(ctx)
	if err != nil && Code(err) == codeIncomplete {
		rows, err = list(ctx)
	}
	return rows, err
}

// ChecksOf is what p's checks say.
func ChecksOf(p *forgeapi.PullRequest) store.Checks {
	if p.Partial != nil {
		if p.Partial.Reason == forgeapi.PartialForbidden {
			return store.ChecksNotAllowed
		}
		if p.Action.Checks != forgeapi.CheckFailing { // a failed one stays failed, whatever was not read
			return store.ChecksUnread
		}
	}
	switch p.Action.Checks {
	case forgeapi.CheckFailing:
		return store.ChecksFailing
	case forgeapi.CheckPending:
		return store.ChecksPending
	case forgeapi.CheckPassing:
		return store.ChecksPassing
	case forgeapi.CheckNeutral, forgeapi.CheckSkipped:
		return store.ChecksPassing
	case forgeapi.CheckUnknown:
		if p.Action.ChecksTotal == 0 {
			return store.ChecksNone
		}
	case forgeapi.CheckCancelled:
	}
	return store.ChecksUnknown
}
