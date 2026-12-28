package keep

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// The kinds of data an open page hears of.
const (
	ChangedPulls  = "pulls"
	ChangedIssues = "issues"
)

// Site is the number of the site at web, made where it is new.
func (s *Store) Site(ctx context.Context, kind, web string) (id int64, err error) {
	err = s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return tx.QueryRowContext(ctx, `insert into sites(kind, web, created_at) values(?, ?, ?)
			on conflict(web) do update set kind = excluded.kind returning id`, kind, web, time.Now().UnixMilli()).Scan(&id)
	})
	return id, err
}

// Connection makes a connection to site.
func (s *Store) Connection(ctx context.Context, site int64) (id int64, err error) {
	err = s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return tx.QueryRowContext(ctx, `insert into connections(site, created_at) values(?, ?) returning id`, site, time.Now().UnixMilli()).Scan(&id)
	})
	return id, err
}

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
				i.checks, i.mergeable, i.changes_requested, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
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

func scanHeld(r *sql.Rows) (*forge.Held, int64, error) {
	var h forge.Held
	var id int64
	var created, updated, wordAt, asked, lost sql.NullInt64
	var wordRead bool
	var wordBy string
	it := &h.Item
	err := r.Scan(&id, &it.RepoRef, &it.RepoID, &it.Repo, &it.Kind, &it.Number, &it.Title, &it.Author, &it.Robot, &it.URL, &it.Head, &it.Target, &it.Draft,
		&it.Checks, &it.Mergeable, &it.ChangesRequested, &it.Queued, &it.Comments, &created, &updated, &wordRead, &wordBy, &wordAt,
		&asked, &it.Owner, &it.Why.Owner, &it.Why.Opened, &it.Why.Assigned, &it.Why.Review, &lost, &h.Hidden)
	it.Created, it.Updated, h.Asked, h.Lost = timeOf(created), timeOf(updated), timeOf(asked), timeOf(lost)
	if wordRead {
		it.LastWord = &forge.Word{By: wordBy, At: timeOf(wordAt)}
	}
	return &h, id, err
}

// SaveItems writes what a reading of connection, at site, found: the items
// that are new or changed, and those that ended or that nothing keeps for it
// any longer. An item another connection still keeps stays. An answer to an
// older request than the stored one changes only what keeps the item. Quiet
// counts for an item new to connection.
func (s *Store) SaveItems(ctx context.Context, site, connection int64, write []forge.Held, leave []forge.Address) error {
	if len(write)+len(leave) == 0 {
		return nil
	}
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		changed := map[forge.Kind]bool{}
		for i := range write {
			changed[write[i].Item.Kind] = true
			if err := saveItem(ctx, tx, site, connection, &write[i]); err != nil {
				return err
			}
		}
		for _, k := range leave {
			changed[k.Kind] = true
			if err := drop(ctx, tx, site, connection, k); err != nil {
				return err
			}
		}
		return tell(ctx, tx, changed)
	})
}

func tell(ctx context.Context, tx *sqlitestore.Tx, changed map[forge.Kind]bool) error {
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

func saveItem(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, h *forge.Held) error {
	it := &h.Item
	word := forge.Word{}
	if it.LastWord != nil {
		word = *it.LastWord
	}
	if _, err := tx.ExecContext(ctx, `insert into items(site, repo_ref, repo_number, repo, kind, number, title, title_folded, author, robot, url, head, target, draft,
			checks, mergeable, changes_requested, queued, comments, created_at, updated_at, word_read, word_by, word_at, asked_at)
		values(?1, ?2, coalesce(nullif(?3, 0), (select number from repositories where site = ?1 and ref = ?2), 0), ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14,
			?15, ?16, ?17, ?18, ?19, ?20, ?21, ?22, ?23, ?24, ?25)
		on conflict(site, repo_ref, kind, number) do update set repo_number = excluded.repo_number, repo = excluded.repo, title = excluded.title,
			title_folded = excluded.title_folded, author = excluded.author, robot = excluded.robot, url = excluded.url, head = excluded.head,
			target = excluded.target, draft = excluded.draft, checks = excluded.checks, mergeable = excluded.mergeable,
			changes_requested = excluded.changes_requested, queued = excluded.queued, comments = excluded.comments, created_at = excluded.created_at,
			updated_at = excluded.updated_at, word_read = excluded.word_read, word_by = excluded.word_by, word_at = excluded.word_at, asked_at = excluded.asked_at
		where excluded.asked_at >= asked_at`,
		site, it.RepoRef, it.RepoID, it.Repo, it.Kind, it.Number, it.Title, strings.ToLower(it.Title), it.Author, it.Robot, it.URL, it.Head, it.Target, it.Draft,
		it.Checks, it.Mergeable, it.ChangesRequested, it.Queued, it.Comments, millis(it.Created), millis(it.Updated), it.LastWord != nil, word.By, millis(word.At),
		h.Asked.UnixMilli()); err != nil {
		return err
	}
	var id, asked int64
	if err := tx.QueryRowContext(ctx, `select id, asked_at from items where site = ? and repo_ref = ? and kind = ? and number = ?`,
		site, it.RepoRef, it.Kind, it.Number).Scan(&id, &asked); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `insert into kept(connection, item, owner, listed, opened, assigned, review, lost_at, hidden, quiet) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict(connection, item) do update set owner = excluded.owner, listed = excluded.listed, opened = excluded.opened,
			assigned = excluded.assigned, review = excluded.review, lost_at = excluded.lost_at, hidden = excluded.hidden`,
		connection, id, it.Owner, it.Why.Owner, it.Why.Opened, it.Why.Assigned, it.Why.Review, millis(h.Lost), h.Hidden, h.Quiet); err != nil {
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

// drop ends what keeps the item for connection, and the item with it where no
// other connection keeps it.
func drop(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, k forge.Address) error {
	if _, err := tx.ExecContext(ctx, `delete from kept where connection = ?1 and item =
		(select id from items where site = ?2 and repo_ref = ?3 and kind = ?4 and number = ?5)`, connection, site, k.Repo, k.Kind, k.Number); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `delete from items where site = ? and repo_ref = ? and kind = ? and number = ?
		and not exists(select 1 from kept where item = items.id)`, site, k.Repo, k.Kind, k.Number)
	return err
}
