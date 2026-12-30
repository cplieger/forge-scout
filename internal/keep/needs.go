package keep

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// Need is one reason with what it is of.
type Need struct {
	Waits
	Updated time.Time
	// Kind is the item's, or workflow or finding.
	Kind string
	// SiteKind and Web are the site's.
	SiteKind, Web string
	// Repo is the path of the repository.
	Repo string
	// Title is what the site calls it, and URL where it is there.
	Title, URL string
	Author     string
	// Robot is whether a robot opened it.
	Robot forge.Known
	// Place is where a finding is.
	Place    string
	Severity forge.Severity
	Labels   []string
	Site     int64
	Draft    bool
}

// Needs is what waits for person at every site, the most pressing first and the oldest
// before the others, and of two of one age the more pressing reason.
func (s *Store) Needs(ctx context.Context, person int64) (all []Need, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (v Need, err error) {
			var since, up, muted, updated sql.NullInt64
			var labels string
			err = r.Scan(&v.ID, &v.Reason, &v.RepoID, &v.Workflow, &v.Branch, &v.Commit, &v.Finding, &v.Run, &since, &up, &v.Mark, &muted, &v.MutedBy,
				&v.Site, &v.SiteKind, &v.Web, &v.Repo, &v.Kind, &v.Item.Repo, &v.Item.Number, &v.Author, &v.Draft, &updated, &v.Title, &v.URL, &v.Severity, &v.Place, &labels, &v.Person, &v.Robot)
			v.Since, v.Up, v.MutedAt, v.Updated = timeOf(since), timeOf(up), timeOf(muted), timeOf(updated)
			v.Labels = parts(labels)
			if v.Item.Number != 0 {
				v.Item.Kind = forge.Kind(v.Kind)
			}
			return v, err
		}, `select w.id, w.reason, coalesce(i.repo_number, w.repository), w.workflow, w.branch, w.head, w.finding, w.run, w.since_at, w.up_at, w.mark, m.muted_at, coalesce(m.muted_by, ''),
				s.id, s.kind, s.web, coalesce(p.path, i.repo, ''),
				coalesce(i.kind, iif(w.finding <> '', 'finding', 'workflow')), coalesce(i.repo_ref, ''), coalesce(i.number, 0), coalesce(i.author, ''), coalesce(i.draft, 0), i.updated_at,
				coalesce(i.title, nullif(f.title, ''), f.rule, nullif(l.name, ''), nullif(r.name, ''), w.workflow), coalesce(i.url, f.url, r.url, l.url, p.url, s.web),
				coalesce(f.severity, ''), coalesce(nullif(f.package, ''), f.place, ''),
				coalesce((select group_concat(name, char(31)) from item_labels where item = i.id), ''), ifnull(w.person, 0), ifnull(i.robot, 0)
			from waiting w join sites s on s.id = w.site
				left join items i on i.id = w.item
				left join mutes m on m.id = (select max(m.id) from mutes m where `+sameLine+` and `+holds+`)
				left join repositories p on p.site = w.site and p.number = coalesce(i.repo_number, w.repository)
				left join findings f on f.site = w.site and f.repository = w.repository
					and f.kind = substr(w.finding, 1, instr(w.finding, ' ') - 1) and f.id = substr(w.finding, instr(w.finding, ' ') + 1)
				left join runs r on r.site = w.site and r.repository = w.repository and r.id = w.run
				left join workflows l on l.site = w.site and l.repository = w.repository
					and l.id = (select max(id) from workflows where site = w.site and repository = w.repository and path = w.workflow and w.workflow <> '')
			where `+concerns+` order by w.id`, sql.Named("person", person))
		return err
	})
	slices.SortStableFunc(all, func(a, b Need) int {
		return cmp.Or(cmp.Compare(a.Reason.Band(), b.Reason.Band()), a.Since.Compare(b.Since), cmp.Compare(slices.Index(needs.Reasons, a.Reason), slices.Index(needs.Reasons, b.Reason)))
	})
	return all, err
}

// Seen is when the person last left the list, zero for never.
func (s *Store) Seen(ctx context.Context, person int64) (at time.Time, _ error) {
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		var ms int64
		switch err := tx.QueryRowContext(ctx, `select seen_at from marks where person = ?`, person).Scan(&ms); {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		at = time.UnixMilli(ms).UTC()
		return nil
	})
	return at, err
}

// See keeps that the person saw at at what waits, never an earlier time than
// before. No open page hears of it, since it is nobody else's business.
func (s *Store) See(ctx context.Context, person int64, at time.Time) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return exec(ctx, tx, `insert into marks(person, seen_at) values(?1, ?2) on conflict do update set seen_at = max(seen_at, ?2)`, person, at.UnixMilli())
	})
}

// changed says that this save changes data of kinds.
func changed(ctx context.Context, tx *sqlitestore.Tx, kinds ...string) error {
	for _, k := range kinds {
		if _, err := tx.Changed(ctx, k); err != nil {
			return err
		}
	}
	return nil
}
