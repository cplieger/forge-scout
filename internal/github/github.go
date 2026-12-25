// Package github asks GitHub, with the key of a GitHub App, for what
// forge-scout shows. Everything goes through forgeapi, which counts the
// requests, keeps half of the allowance free, waits when GitHub says so and
// asks only whether something changed where it can.
package github

import (
	"context"
	"errors"
	"math"
	"net/http"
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
	codeTooLong      = "took_too_long"
	codeFailed       = "failed"
)

var (
	// errNotInstalled is an App nobody installed on its account yet.
	errNotInstalled = errors.New("the App is not installed on its account")
	// ErrIncomplete is a reading that has to be repeated to be whole.
	ErrIncomplete = errors.New("it changed while it was read")
	// errSuspended is an App whose owner stopped it.
	errSuspended = errors.New("the App is suspended by its owner")
)

// Code is why err happened, for a person and a program.
func Code(err error) string {
	fail, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case errors.Is(err, errNotInstalled):
		return CodeNotInstalled
	case errors.Is(err, errSuspended):
		return CodeSuspended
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

// OfAll reports that code is the trouble of a whole account, and not of one of
// its repositories.
func OfAll(code string) bool {
	switch code {
	case CodeKeyRefused, CodeNotInstalled, CodeSuspended, codeWaiting, CodeUnreachable, codeTooLong:
		return true
	}
	return false
}

// Client reads one account.
type Client struct {
	c     *forgeapi.Client
	Login string // the account's login today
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
	opts = append([]forgeapi.Option{
		forgeapi.WithMutations(false),
		forgeapi.WithMutationReserve(math.MaxInt32), // more than any allowance: then half of it stays free
	}, opts...)
	c, err := forgeapi.Open(ctx, site, opts...)
	if err != nil {
		return nil, err
	}
	return &Client{c: c, Login: place.Owner.Login, Missing: place.Missing}, nil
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

// Close lets go of the client's lines.
func (c *Client) Close() { c.c.Close() }

// Repos are the repositories the installation may see, the archived ones left
// out.
func (c *Client) Repos(ctx context.Context) ([]forgeapi.Repository, error) {
	all, err := whole(ctx, func(ctx context.Context) ([]forgeapi.Repository, error) {
		return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Repository], error) {
			return apps.ListInstallationRepos(ctx, c.c, opts...)
		}, func(r forgeapi.Repository) int64 { return r.ForgeID }) //nolint:gocritic // hugeParam: ListAll fixes it
	})
	out := all[:0]
	for i := range all {
		if !all[i].Archived {
			out = append(out, all[i])
		}
	}
	return out, err
}

type pullKey struct {
	repo   int64
	number int
}

// Pulls are the open pull requests of the account, also of repositories that
// are public but not chosen for the App: the caller leaves those out.
func (c *Client) Pulls(ctx context.Context) ([]forgeapi.PullRequest, error) {
	return whole(ctx, func(ctx context.Context) ([]forgeapi.PullRequest, error) {
		return forgeapi.ListAll(ctx, c.c.ListMyPRs, func(p forgeapi.PullRequest) pullKey { //nolint:gocritic // hugeParam: ListAll fixes it
			return pullKey{p.RepoForgeID, p.Ref.Number}
		}, forgeapi.WithOwner(c.Login), forgeapi.WithReviews(false))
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

// Workflows are the workflows of repo.
func (c *Client) Workflows(ctx context.Context, repo forgeapi.RepoRef) ([]actions.Workflow, error) {
	return whole(ctx, func(ctx context.Context) ([]actions.Workflow, error) {
		return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[actions.Workflow], error) {
			return actions.ListWorkflows(ctx, c.c, repo, opts...)
		}, func(w actions.Workflow) int64 { return w.ID }) //nolint:gocritic // hugeParam: ListAll fixes it
	})
}

// Runs are the runs of repo created since since.
func (c *Client) Runs(ctx context.Context, repo forgeapi.RepoRef, since time.Time) ([]forgeapi.Run, error) {
	return whole(ctx, func(ctx context.Context) ([]forgeapi.Run, error) {
		return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Run], error) {
			return c.c.ListRuns(ctx, repo, opts...)
		}, func(r forgeapi.Run) int64 { return r.Ref.ID }, forgeapi.WithSince(since)) //nolint:gocritic // hugeParam: ListAll fixes it
	})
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
			return store.ChecksUnknown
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
