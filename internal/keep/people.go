package keep

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/needsapi"
)

// Everyone stands in the place of a person for what all of them see together, which is
// what is counted.
const Everyone int64 = -1

// What a person sees and acts with. @person is them, and their number is never 0. Where
// it stands before another value of its query, that one has a name too: ?1 would be the
// same value.
const (
	// theirs holds where the connection c is an account of theirs, or everybody's.
	theirs = `(c.shared = 1 or c.person = @person or @person = ` + everyone + `)`
	// shown holds where k, which keeps an item for c, shows it to them: everybody sees
	// what belongs to an owner that a connection names.
	shown = `(k.listed = 1 or ` + theirs + `)`
	// forThem holds where the row w is theirs or everybody's.
	forThem = `(w.person is null or w.person = @person or @person = ` + everyone + `)`
	// concerns holds where the reason w of the item i waits for them: what they opened
	// themselves is not from somebody else, also under an earlier name, and their own word
	// is no answer to everybody.
	concerns = `(` + forThem + ` and not (w.person is null and exists(select 1 from connections c
		where c.site = w.site and (c.person = @person or @person = ` + everyone + `)
			and (lower(c.account) = lower(case w.reason when 'from_someone_else' then i.author when 'answered' then i.word_by end)
				or w.reason = 'from_someone_else' and exists(select 1 from kept k where k.connection = c.id and k.item = i.id and k.opened)))))`

	everyone = `-1`
)

// People are all to whom something belongs here.
func (s *Store) People(ctx context.Context) (all []int64, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		if all, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (person int64, err error) {
			err = r.Scan(&person)
			return person, err
		}, `select distinct person from connections where person is not null`); err != nil {
			return err
		}
		seen, err := needsapi.Persons(ctx, tx) // who has looked at what waits, or muted some of it
		for _, name := range seen {
			if person, failed := strconv.ParseInt(name, 10, 64); failed == nil {
				all = append(all, person)
			}
		}
		slices.Sort(all)
		all = slices.Compact(all)
		return err
	})
	return all, err
}

// Settle takes the connections away from people who are gone, with what they alone had
// muted and seen. Such a connection belongs to nobody then: it goes on reading for all, and acts
// for none.
func (s *Store) Settle(ctx context.Context, gone []int64) error {
	ids, err := json.Marshal(gone)
	if err != nil || len(gone) == 0 {
		return err
	}
	persons := make([]string, len(gone))
	for i := range gone {
		persons[i] = PersonOf(gone[i])
	}
	const theirs = ` where person in (select value from json_each(?))`
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			exec(ctx, tx, `update connections set person = null, revision = `+anew+theirs, ids),
			exec(ctx, tx, `delete from waiting`+theirs, ids), needsapi.ForgetPersons(ctx, tx, persons...),
			exec(ctx, tx, `delete from open_counts`+theirs, ids),
			changed(ctx, tx, ChangedConnections, ChangedWaiting),
		)
	})
}
