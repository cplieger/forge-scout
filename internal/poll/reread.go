package poll

import (
	"context"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
)

// Reread asks for one item by its number and saves what the site says, after a
// person changed it. One that nobody knew yet is read with the next round.
func (c *Connection) Reread(ctx context.Context, k forge.Address) error {
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	known, err := c.Store.Known(ctx, c.ID)
	if err != nil || known[k] == nil {
		return err
	}
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	_, err = c.ask(ctx, &Told{}, known, nil, []forge.Address{k}, repos, c.ours(repos, reads))
	return err
}

// Judge says anew what waits at a site.
func (r *Rounds) Judge(ctx context.Context, site int64) error {
	all, err := r.c.Store.Connections(ctx)
	if err != nil {
		return err
	}
	s := Site{Store: r.c.Store, ID: site, Choices: r.c.Choices()}
	for i := range all {
		if all[i].Site == site {
			s.Persons = append(s.Persons, all[i].Account)
		}
	}
	_, _, err = s.Judge(ctx, time.Now())
	return err
}
