package poll

import (
	"context"
	"slices"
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

// ReadFindings reads each repository's open findings. One that a whole list
// lacks is asked for by itself before it leaves.
func (c *Connection) ReadFindings(ctx context.Context, told *Told) error {
	if c.Findings == nil {
		return nil
	}
	asks, err := c.findingsAsks(ctx)
	if err != nil {
		return err
	}
	type missing struct {
		id  string
		ask sites.FindingsAsk
	}
	var lacking []missing
	for i, l := range c.Findings.List(ctx, c.Reader, asks) {
		a := asks[i]
		changed, without, err := c.Store.SaveFindings(ctx, c.Site, a.Repo.ForgeID, a.Kind, l.Rows)
		if err != nil {
			return err
		}
		told.Findings += changed
		if l.Whole() {
			for _, id := range without {
				lacking = append(lacking, missing{id, a})
			}
		}
		if err := c.read(ctx, told, keep.FindingsOf(a.Kind, a.Repo.Ref), l.Asked, l.Whole(), l.Cut); err != nil {
			return err
		}
	}
	lacking = inAnyOrder(lacking)
	for _, m := range lacking[:min(len(lacking), maxAsked)] {
		ended, err := c.Findings.Ended(ctx, c.Reader, m.ask, m.id)
		if err != nil || !ended {
			continue
		}
		if err := c.Store.DropFinding(ctx, c.Site, m.ask.Repo.ForgeID, m.ask.Kind, m.id); err != nil {
			return err
		}
		told.Resolved++
	}
	return nil
}

func (c *Connection) findingsAsks(ctx context.Context) ([]sites.FindingsAsk, error) {
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	kinds := c.Findings.Kinds(c.Reader.Client())
	var asks []sites.FindingsAsk
	for i := range repos {
		if repos[i].Archived || repos[i].Fork && !c.ForksFindings {
			continue
		}
		for _, kind := range kinds {
			last := reads[keep.FindingsOf(kind, repos[i].Ref)]
			if time.Since(last.Asked) >= refusedFor || !slices.Contains(refusals, last.Cut) {
				asks = append(asks, sites.FindingsAsk{Repo: repos[i], Kind: kind})
			}
		}
	}
	return inAnyOrder(asks), nil
}
