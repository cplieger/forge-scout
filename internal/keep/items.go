package keep

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// The kinds of data an open page hears of.
const (
	ChangedPulls  = "pulls"
	ChangedIssues = "issues"
)

// Known is every open item connection knows, for the comparison with what is
// read.
func (s *Store) Known(ctx context.Context, connection int64) (map[forge.Address]*forge.Held, error) {
	known := map[forge.Address]*forge.Held{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		byID := map[int64]*forge.Held{}
		err := sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			h, id, err := scanHeld(r)
			if err == nil {
				known[h.Item.Address()], byID[id] = h, h
			}
			return err
		}, `select i.id, i.repo_ref, i.repo_number, i.repo, i.kind, i.number, i.title, i.author, i.robot, i.url, i.head, i.target, i.draft,
				i.checks, i.mergeable, i.changes_requested, i.by_queue, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
				i.asked_at, k.owner, k.listed, k.opened, k.assigned, k.review, k.lost_at, k.hidden
			from kept k join items i on i.id = k.item where k.connection = ?`, connection)
		if err != nil {
			return err
		}
		return sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			var id int64
			var name string
			if err := r.Scan(&id, &name); err != nil {
				return err
			}
			byID[id].Item.Labels = append(byID[id].Item.Labels, name)
			return nil
		}, `select l.item, l.name from kept k join item_labels l on l.item = k.item where k.connection = ? order by l.item, l.name`, connection)
	})
	return known, err
}

// scanHeld reads an item, and more behind it.
func scanHeld(r *sql.Rows, more ...any) (*forge.Held, int64, error) {
	var h forge.Held
	var id int64
	var created, updated, wordAt, asked, lost sql.NullInt64
	var wordRead bool
	var wordBy string
	it := &h.Item
	err := r.Scan(append([]any{
		&id, &it.RepoRef, &it.RepoID, &it.Repo, &it.Kind, &it.Number, &it.Title, &it.Author, &it.Robot, &it.URL, &it.Head, &it.Target, &it.Draft,
		&it.Checks, &it.Mergeable, &it.ChangesRequested, &it.ByQueue, &it.Queued, &it.Comments, &created, &updated, &wordRead, &wordBy, &wordAt,
		&asked, &it.Owner, &it.Why.Owner, &it.Why.Opened, &it.Why.Assigned, &it.Why.Review, &lost, &h.Hidden,
	}, more...)...)
	it.Created, it.Updated, h.Asked, h.Lost = timeOf(created), timeOf(updated), timeOf(asked), timeOf(lost)
	if wordRead {
		it.LastWord = &forge.Word{By: wordBy, At: timeOf(wordAt)}
	}
	return &h, id, err
}

// Ended is an item that ended, or that nothing keeps any longer, by an answer
// to a request sent at Asked.
type Ended struct {
	Asked time.Time
	forge.Address
	// Closed says that the site called it closed, so it ended for every
	// connection.
	Closed bool
	// LeftOut says that a person leaves it out: its mutes stay.
	LeftOut bool
}

// endedLife is how long an item that ended is remembered, longer than any
// reading takes.
const endedLife = time.Hour

// SaveItems writes what a reading of connection, at site, found: the items
// that are new or changed, and those that leave. An item another connection
// still keeps stays. An answer to an older request than the stored one changes
// only what keeps the item, and brings back none that ended since. Quiet is
// kept until what waits was judged once.
func (s *Store) SaveItems(ctx context.Context, site, connection int64, write []forge.Held, leave []Ended) error {
	if len(write)+len(leave) == 0 {
		return nil
	}
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		named, err := named(ctx, tx, connection)
		if err != nil {
			return err
		}
		changed := map[forge.Kind]bool{}
		for _, h := range wanted(write, named) {
			changed[h.Item.Kind] = true
			if err := saveItem(ctx, tx, site, connection, &h); err != nil {
				return err
			}
		}
		for i := range leave {
			changed[leave[i].Kind] = true
		}
		if err := dropItems(ctx, tx, site, connection, leave); err != nil {
			return err
		}
		return tell(ctx, tx, changed, len(leave) > 0)
	})
}

// wanted are those of write that something keeps still: somebody can have taken an owner off
// while the site answered.
func wanted(write []forge.Held, named func(owner string) bool) []forge.Held {
	out := slices.Clone(write)
	for i := range out {
		out[i].Item.Why.Owner = out[i].Item.Why.Owner && named(out[i].Item.Owner)
	}
	return slices.DeleteFunc(out, func(h forge.Held) bool { return h.Item.Why == (forge.Why{}) })
}

// tell names the lists that changed. What waited on an item that leaves goes
// with it.
func tell(ctx context.Context, tx *sqlitestore.Tx, changed map[forge.Kind]bool, leaves bool) error {
	if leaves {
		if _, err := tx.Changed(ctx, ChangedWaiting); err != nil {
			return err
		}
	}
	for kind := range changed {
		list := ChangedPulls
		if kind == forge.KindIssue {
			list = ChangedIssues
		}
		if _, err := tx.Changed(ctx, list); err != nil {
			return err
		}
	}
	return nil
}

// late reports an item that ended after the request behind h was sent, unless
// connection keeps it for all that.
func late(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, h *forge.Held) (late bool, err error) {
	it := &h.Item
	err = tx.QueryRowContext(ctx, `select exists(select 1 from ended where site = ?1 and repo_ref = ?2 and kind = ?3 and number = ?4 and asked_at >= ?5)
			and not exists(select 1 from items i join kept k on k.item = i.id and k.connection = ?6 where i.site = ?1 and i.repo_ref = ?2 and i.kind = ?3 and i.number = ?4)`,
		site, it.RepoRef, it.Kind, it.Number, h.Asked.UnixMilli(), connection).Scan(&late)
	return late, err
}

// saveItem writes an item. What this answer does not tell and another
// connection's did stays, checks and merge state only for the same commit.
func saveItem(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, h *forge.Held) error {
	if skip, err := late(ctx, tx, site, connection, h); err != nil || skip {
		return err
	}
	it := &h.Item
	word := forge.Word{}
	if it.LastWord != nil {
		word = *it.LastWord
	}
	if _, err := tx.ExecContext(ctx, `insert into items(site, repo_ref, repo_number, repo, kind, number, title, author, robot, url, head, target, draft,
			checks, mergeable, changes_requested, queued, comments, created_at, updated_at, word_read, word_by, word_at, asked_at, by_queue)
		values(?1, ?2, coalesce(nullif(?3, 0), (select number from repositories where site = ?1 and ref = ?2), 0), ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13,
			?14, ?15, ?16, ?17, ?18, ?19, ?20, ?21, ?22, ?23, ?24, ?25)
		on conflict(site, repo_ref, kind, number) do update set repo_number = excluded.repo_number, repo = excluded.repo, title = excluded.title,
			author = excluded.author, robot = iif(excluded.robot = 0, robot, excluded.robot), url = excluded.url,
			head = iif(excluded.head = '', head, excluded.head), target = excluded.target, draft = excluded.draft,
			checks = iif(excluded.checks = '' and excluded.head in ('', head), checks, excluded.checks),
			mergeable = iif(excluded.mergeable = 0 and excluded.head in ('', head), mergeable, excluded.mergeable),
			changes_requested = iif(excluded.changes_requested = 0 and excluded.head in ('', head), changes_requested, excluded.changes_requested),
			by_queue = iif(excluded.by_queue = 0 and excluded.head in ('', head), by_queue, excluded.by_queue),
			queued = iif(excluded.queued = 0 and excluded.head in ('', head), queued, excluded.queued),
			comments = excluded.comments, created_at = excluded.created_at, updated_at = excluded.updated_at,
			word_by = iif(excluded.word_read, excluded.word_by, word_by), word_at = iif(excluded.word_read, excluded.word_at, word_at),
			word_read = max(word_read, excluded.word_read), asked_at = excluded.asked_at
		where excluded.asked_at >= asked_at`,
		site, it.RepoRef, it.RepoID, it.Repo, it.Kind, it.Number, it.Title, it.Author, it.Robot, it.URL, it.Head, it.Target, it.Draft,
		it.Checks, it.Mergeable, it.ChangesRequested, it.Queued, it.Comments, millis(it.Created), millis(it.Updated), it.LastWord != nil, word.By, millis(word.At),
		h.Asked.UnixMilli(), it.ByQueue); err != nil {
		return err
	}
	var id, asked int64
	if err := tx.QueryRowContext(ctx, `select id, asked_at from items where site = ? and repo_ref = ? and kind = ? and number = ?`,
		site, it.RepoRef, it.Kind, it.Number).Scan(&id, &asked); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `insert into kept(connection, item, owner, listed, opened, assigned, review, lost_at, hidden, quiet) values(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9,
			?10 or not exists(select 1 from kept where connection = ?1 and item = ?2) and exists(select 1 from repositories where site = ?11 and number = ?12 and chosen_at >= ?13
				and not exists(select 1 from reads where connection = ?1 and list glob ?14 || ' *' and whole_at > chosen_at)))
		on conflict(connection, item) do update set owner = excluded.owner, listed = excluded.listed, opened = excluded.opened,
			assigned = excluded.assigned, review = excluded.review, lost_at = excluded.lost_at, hidden = excluded.hidden,
			quiet = iif(excluded.quiet = 1, 1, quiet)`,
		connection, id, it.Owner, it.Why.Owner, it.Why.Opened, it.Why.Assigned, it.Why.Review, millis(h.Lost), h.Hidden, h.Quiet, site, it.RepoID, millis(it.Created), it.Kind); err != nil {
		return err
	}
	if asked > h.Asked.UnixMilli() {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `delete from item_labels where item = ?`, id); err != nil {
		return err
	}
	for _, name := range it.Labels {
		if _, err := tx.ExecContext(ctx, `insert into item_labels(item, name) values(?, ?) on conflict do nothing`, id, name); err != nil {
			return err
		}
	}
	return nil
}

// dropItems ends what connection keeps no longer, with the mutes of what ended.
func dropItems(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, leave []Ended) error {
	gone, leftOut := over{}, false
	for i := range leave {
		if err := drop(ctx, tx, site, connection, &leave[i], gone); err != nil {
			return err
		}
		leftOut = leftOut || leave[i].LeftOut
	}
	err := gone.forget(ctx, tx)
	if err == nil && leftOut {
		err = exec(ctx, tx, unasked, site)
	}
	return err
}

// drop ends what keeps the item for connection, and the item with it where no
// other connection keeps it. What ends with its reason ends with the item too.
func drop(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, k *Ended, gone over) error {
	of := Waits{Site: site, Item: k.Address}
	if k.Closed {
		// Another connection has seen it open since that answer was asked for.
		var newer bool
		if err := tx.QueryRowContext(ctx, `select exists(select 1 from items where site = ? and repo_ref = ? and kind = ? and number = ? and asked_at > ?)`,
			site, k.Repo, k.Kind, k.Number, k.Asked.UnixMilli()).Scan(&newer); err != nil || newer {
			return err
		}
	}
	const where = ` where site = ?1 and repo_ref = ?2 and kind = ?3 and number = ?4`
	if err := exec(ctx, tx, `delete from kept where (connection = ?5 or ?6) and item = (select id from items`+where+`)`, site, k.Repo, k.Kind, k.Number, connection, k.Closed); err != nil {
		return err
	}
	switch err := tx.QueryRowContext(ctx, `delete from items`+where+` and not exists(select 1 from kept where item = items.id) returning repo_number`, site, k.Repo, k.Kind, k.Number).Scan(&of.RepoID); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	case k.Closed: // opened again it is news, whatever it waits for
		gone.add(of.Thing(), needs.Reasons...)
	case !k.LeftOut:
		gone.add(of.Thing(), oneTime...)
	}
	return errors.Join(
		exec(ctx, tx, `insert into ended(site, repo_ref, kind, number, asked_at) values(?, ?, ?, ?, ?)
			on conflict do update set asked_at = max(asked_at, excluded.asked_at)`, site, k.Repo, k.Kind, k.Number, k.Asked.UnixMilli()),
		exec(ctx, tx, `delete from ended where site = ? and asked_at < ?`, site, k.Asked.Add(-endedLife).UnixMilli()),
	)
}
