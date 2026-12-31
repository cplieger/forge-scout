package poll

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
)

// FindingSource reads the security findings of the sites that have any.
type FindingSource interface {
	// Kinds are those c's site can have.
	Kinds(c *forgeapi.Client) []forge.FindingKind
	// List reads the open findings of each ask.
	List(ctx context.Context, r *sites.Reader, asks []sites.FindingsAsk) []sites.List[forge.Finding]
	// Ended reports that one finding is closed or gone.
	Ended(ctx context.Context, r *sites.Reader, a sites.FindingsAsk, id string) (bool, error)
}

// refusedFor is how long nobody asks again for what the token, the plan or the
// repository's settings do not allow.
const refusedFor = time.Hour

// refusals are the reasons that another try a few minutes later changes
// nothing about.
var refusals = []string{
	forgeapi.CodeRoleRequired, forgeapi.CodeTierRequired, forgeapi.CodeFeatureOff, forgeapi.CodeAnswerAmbiguous, forgeapi.CodeScopeInsufficient,
	forgeapi.CodeScopeNotVisible, forgeapi.CodeSchemaRefused, forgeapi.CodeCapabilityUnsupported, forgeapi.KindForbidden.String(),
}

// ReadFindings reads each repository's open findings. One that a list lacks is
// asked for by itself before it leaves, and all of a kind leave that the
// repository has switched off.
func (c *Connection) ReadFindings(ctx context.Context, told *Told) error {
	if c.Findings == nil {
		return nil
	}
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err == nil {
		err = forgetFindings(ctx, c.Store, c.Site, c.ID, repos, c.NoFindings, c.Findings.Kinds(c.Reader.Client())) // a fork can be new
	}
	if err != nil {
		return err
	}
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	asks := c.findingsAsks(repos, reads)
	var lacking []lackingFinding
	for i, l := range c.Findings.List(ctx, c.Reader, asks) {
		a := asks[i]
		changed, without, err := c.Store.SaveFindings(ctx, c.Site, a.Repo.ForgeID, a.Kind, l.Rows, before(reads, &a))
		if err != nil {
			return err
		}
		told.Findings += changed
		more, err := c.withoutFindings(ctx, told, &a, &l, without)
		if err != nil {
			return err
		}
		lacking = append(lacking, more...)
		if err := c.read(ctx, told, keep.FindingsOf(a.Kind, a.Repo.Ref), l.Asked, l.Whole(), l.Cut); err != nil {
			return err
		}
	}
	return c.askFindings(ctx, told, lacking)
}

// withoutFindings answers those of without, the stored findings that l lacks,
// that are to be asked for, and ends them where the repository has this kind
// switched off.
func (c *Connection) withoutFindings(ctx context.Context, told *Told, a *sites.FindingsAsk, l *sites.List[forge.Finding], without []string) (ask []lackingFinding, _ error) {
	switch l.Cut {
	case "", sites.NotProven:
		for _, id := range without {
			ask = append(ask, lackingFinding{ask: *a, asked: l.Asked, cut: l.Cut, id: id})
		}
	case forgeapi.CodeFeatureOff:
		told.Resolved += len(without)
		return nil, c.Store.DropFindings(ctx, c.Site, a.Repo.ForgeID, a.Kind, without)
	}
	return ask, nil
}

// lackingFinding is a stored finding that a list of this round did not hold.
type lackingFinding struct {
	asked time.Time
	cut   string
	id    string
	ask   sites.FindingsAsk
}

// askFindings ends those of lacking of which the site says so, and marks a list
// that lacks one which is open.
func (c *Connection) askFindings(ctx context.Context, told *Told, lacking []lackingFinding) error {
	lacking = inAnyOrder(lacking)
	for i := range lacking[:min(len(lacking), maxAsked)] {
		l := &lacking[i]
		ended, err := c.Findings.Ended(ctx, c.Reader, l.ask, l.id)
		switch {
		case err != nil:
			told.cut("findings by their number", sites.Reason(err))
		case ended:
			if err := c.Store.DropFindings(ctx, c.Site, l.ask.Repo.ForgeID, l.ask.Kind, []string{l.id}); err != nil {
				return err
			}
			told.Resolved++
		case l.cut == "":
			if err := c.read(ctx, told, keep.FindingsOf(l.ask.Kind, l.ask.Repo.Ref), l.asked, true, cutOverlooked); err != nil {
				return err
			}
		}
	}
	return nil
}

// before reports which findings of a were there before the app looked, by what
// reads says from before this round: all of the first whole list, but for those
// made since the app has read the repositories and any list of the kind, as in
// a repository that is new itself.
func before(reads map[string]keep.Read, a *sites.FindingsAsk) func(*forge.Finding) bool {
	list := reads[keep.FindingsOf(a.Kind, a.Repo.Ref)]
	since := reads[keep.RepositoriesOf(a.Repo.Owner)].FirstWhole
	var kind time.Time
	for name := range reads {
		if at := reads[name].FirstWhole; !at.IsZero() && strings.HasPrefix(name, keep.FindingsOf(a.Kind, "")) && (kind.IsZero() || at.Before(kind)) {
			kind = at
		}
	}
	if kind.After(since) {
		since = kind
	}
	if list.Since.After(since) { // nobody wanted to know of them until then
		since = list.Since
	}
	known := !list.FirstWhole.IsZero() || list.Cut == sites.NotProven
	return func(f *forge.Finding) bool {
		return !known && (kind.IsZero() && list.Since.IsZero() || !f.Created.After(since))
	}
}

// findingsAsks are the lists to ask for.
func (c *Connection) findingsAsks(repos []forge.Repo, reads map[string]keep.Read) []sites.FindingsAsk {
	kinds := c.Findings.Kinds(c.Reader.Client())
	var asks []sites.FindingsAsk
	for i := range repos {
		if repos[i].Unread() {
			continue
		}
		for _, kind := range kinds {
			if c.NoFindings != nil && c.NoFindings(&repos[i], kind) {
				continue
			}
			last := reads[keep.FindingsOf(kind, repos[i].Ref)]
			if time.Since(last.Asked) >= refusedFor || !slices.Contains(refusals, last.Cut) {
				asks = append(asks, sites.FindingsAsk{Repo: repos[i], Kind: kind})
			}
		}
	}
	return inAnyOrder(asks)
}

// forgetFindings forgets what connection has read of the findings in those of repos that are
// left out, and of those that skip names, of a kind in one of them, which nobody wants to know of, and has those read again that it names no
// more. has are the kinds that the site has, for those that were never read: one that it lacks would
// be waited for in vain.
func forgetFindings(ctx context.Context, s *keep.Store, site, connection int64, repos []forge.Repo, skip func(*forge.Repo, forge.FindingKind) bool, has []forge.FindingKind) error {
	reads, err := s.Reads(ctx, connection)
	for i := range repos {
		for _, kind := range forge.FindingKinds {
			r, read := reads[keep.FindingsOf(kind, repos[i].Ref)]
			switch skips := repos[i].LeftOut || skip != nil && skip(&repos[i], kind); {
			case skips == (r.Cut == keep.LeftOut), !read && !slices.Contains(has, kind):
			case skips:
				err = errors.Join(err, s.ForgetFindings(ctx, site, connection, &repos[i], kind))
			default:
				err = errors.Join(err, s.WantFindings(ctx, site, &repos[i], kind, time.Now()))
			}
		}
	}
	return err
}
