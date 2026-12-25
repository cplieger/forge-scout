package reading

import (
	"context"
	"errors"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

// What pull requests and issues share: both have a number in their repository,
// are listed for a whole account, and are kept while they are open.

// unnamed asks with one for each stored entry of repos that now does not name,
// since the list comes from a search at GitHub, Gitea and Forgejo, which can
// lag behind. It puts what is open into now, and nil for what is not. What it
// could not ask stays as it is stored: one bad answer keeps nobody else back.
func unnamed[V any](ctx context.Context, r *Reader, table *bolttable.Table[store.NumberID, V], repos map[store.RepoID]forgeapi.Repository, now map[store.NumberID]*V, one func(repo forgeapi.RepoRef, number int) (*V, error)) error {
	var ids []store.NumberID
	err := r.DB.View(ctx, func(tx *bolttable.ReadTx) error {
		return table.Scan(tx, bolttable.Range{}, func(id store.NumberID, _ *V) (bool, error) {
			if _, ours := repos[id.RepoID]; ours && now[id] == nil {
				ids = append(ids, id)
			}
			return true, nil
		})
	})
	if err != nil {
		return err
	}
	var bad []error
	if len(ids) > oneByOne {
		ids, bad = ids[:oneByOne], append(bad, sites.ErrIncomplete)
	}
	for _, id := range ids {
		entry, err := one(repos[id.RepoID].Ref, int(id.Number))
		switch {
		case err != nil && sites.Ends(err):
			return errors.Join(append(bad, err)...)
		case err != nil:
			bad = append(bad, err)
		default:
			now[id] = entry
		}
	}
	return errors.Join(bad...)
}

// saveOpen writes what now names, as with makes it of the new and the stored
// one, and deletes what it holds nil for. Between the reading and now its
// repository can have been taken from the key, or a later reading been quicker:
// then that stands.
func saveOpen[V any](tx *bolttable.Tx, p *pass, table *bolttable.Table[store.NumberID, V], now map[store.NumberID]*V, kind string, read func(*V) time.Time, with func(now, was *V) *V) error {
	for id, entry := range now {
		repo, _, err := store.Repositories.Get(tx.Read(), id.RepoID)
		if err != nil {
			return err
		}
		was, _, err := table.Get(tx.Read(), id)
		if err != nil {
			return err
		}
		if repo.Connection != p.id || read(&was).After(p.began) {
			continue
		}
		if entry == nil {
			err = store.Drop(tx, table, id, id.Name(kind))
		} else {
			err = table.Put(tx, id, with(entry, &was))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
