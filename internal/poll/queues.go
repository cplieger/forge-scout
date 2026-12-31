package poll

import (
	"context"
	"slices"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

// QueueSource reads where pull requests stand that are merged through a queue.
type QueueSource interface {
	// Doubts says that the site does not say of every pull request whether a queue merges it.
	Doubts(r *sites.Reader) bool
	Places(ctx context.Context, r *sites.Reader, asks []forge.InQueue) []sites.List[forge.Place]
}

// ReadQueues reads where the pull requests stand that a queue merges, and which have
// left theirs. A reading that was cut takes nothing away. With repository it reads that
// one alone.
func (c *Connection) ReadQueues(ctx context.Context, told *Told, repository int64) error {
	if c.Queues == nil {
		return nil
	}
	all, err := c.Store.InQueues(ctx, c.ID, c.Queues.Doubts(c.Reader))
	if err != nil {
		return err
	}
	if repository != 0 {
		all = slices.DeleteFunc(all, func(q forge.InQueue) bool { return q.Repo.ForgeID != repository })
	}
	for i, l := range c.Queues.Places(ctx, c.Reader, all) {
		if !l.Whole() {
			told.cut(keep.QueueOf(l.Of), l.Cut)
			continue
		}
		if err := c.Store.SavePlaces(ctx, c.Site, c.ID, l.Asked, &all[i], l.Rows); err != nil {
			return err
		}
	}
	return nil
}
