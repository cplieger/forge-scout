package keep

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedFindings is the kind of a change of the findings.
const ChangedFindings = "findings"

// FindingsOf is how the list of a repository's findings of one kind is called.
func FindingsOf(kind forge.FindingKind, ref string) string {
	return "findings " + string(kind) + " " + ref
}

const findingColumns = `f.repository, f.kind, f.id, f.tool, f.rule, f.title, f.place, f.package, f.url, f.severity, f.rated, f.leaked, f.works, f.created_at, f.updated_at`

func scanFinding(r *sql.Rows, more ...any) (v forge.Finding, err error) {
	var created, updated sql.NullInt64
	err = r.Scan(append([]any{&v.RepoID, &v.Kind, &v.ID, &v.Tool, &v.Rule, &v.Title, &v.Place, &v.Package, &v.URL, &v.Severity, &v.Rated, &v.Leaked, &v.Works, &created, &updated}, more...)...)
	v.Created, v.Updated = timeOf(created), timeOf(updated)
	return v, err
}

// SaveFindings writes which of read, a repository's open findings of one kind,
// are new or tell something new, says how many, and answers the stored ones
// that read lacks. old reports what was there before the app looked, which is
// no news.
func (s *Store) SaveFindings(ctx context.Context, site, repository int64, kind forge.FindingKind, read []forge.Finding, old func(*forge.Finding) bool) (changed int, missing []string, _ error) {
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		known, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Finding, error) { return scanFinding(r) }, `select `+findingColumns+` from findings f where f.site = ? and f.repository = ? and f.kind = ?`, site, repository, kind)
		if err != nil {
			return err
		}
		var write []forge.Finding
		write, missing = findingsApart(known, read)
		if changed = len(write); changed == 0 {
			return nil
		}
		for i := range write {
			if failed := saveFinding(ctx, tx, site, &write[i], old(&write[i])); failed != nil {
				return failed
			}
		}
		_, err = tx.Changed(ctx, ChangedFindings)
		return err
	})
	return changed, missing, err
}

// findingsApart are those of read that known lacks or that tell something new,
// and the numbers of those that read lacks.
func findingsApart(known, read []forge.Finding) (write []forge.Finding, missing []string) {
	held, seen := map[string]*forge.Finding{}, map[string]bool{}
	for i := range known {
		held[known[i].ID] = &known[i]
	}
	for i := range read {
		f := &read[i]
		seen[f.ID] = true
		if was := held[f.ID]; was == nil || !was.Same(stored(f)) {
			write = append(write, *f)
		}
	}
	for i := range known {
		if !seen[known[i].ID] {
			missing = append(missing, known[i].ID)
		}
	}
	return write, missing
}

// stored is f with its times as the store keeps them.
func stored(f *forge.Finding) *forge.Finding {
	out := *f
	out.Created, out.Updated = out.Created.Truncate(time.Millisecond), out.Updated.Truncate(time.Millisecond)
	return &out
}

func saveFinding(ctx context.Context, tx *sqlitestore.Tx, site int64, f *forge.Finding, quiet bool) error {
	_, err := tx.ExecContext(ctx, `insert into findings(site, repository, kind, id, tool, rule, title, place, package, url, severity, rated, leaked, works, created_at, updated_at, quiet)
			select ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17 where exists(select 1 from repositories where site = ?1 and number = ?2)
		on conflict(site, repository, kind, id) do update set tool = excluded.tool, rule = excluded.rule, title = excluded.title, place = excluded.place, package = excluded.package,
			url = excluded.url, severity = excluded.severity, rated = excluded.rated, leaked = excluded.leaked, works = excluded.works, created_at = excluded.created_at, updated_at = excluded.updated_at`,
		site, f.RepoID, f.Kind, f.ID, f.Tool, f.Rule, f.Title, f.Place, f.Package, f.URL, f.Severity, f.Rated, f.Leaked, f.Works, millis(f.Created), millis(f.Updated), quiet)
	return err
}

// LeftOut is why a list was not read that nobody wants to know of.
const LeftOut = "left_out"

// ForgetFindings forgets the findings of one kind in a repository, which nobody wants to know
// of. What a person muted of them stays, and none is news when somebody wants to know again.
// It is written down for connection also where that never read them, as after a restore.
func (s *Store) ForgetFindings(ctx context.Context, site, connection int64, r *forge.Repo, kind forge.FindingKind) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		list := FindingsOf(kind, r.Ref)
		if err := errors.Join(
			exec(ctx, tx, `insert into reads(connection, list, asked_at, cut) values(?, ?, ?, ?) on conflict do nothing`, connection, list, time.Now().UnixMilli(), LeftOut),
			exec(ctx, tx, `update reads set first_whole_at = null, whole_at = null, since_at = null, cut = ? where list = ? and connection in (select id from connections where site = ?)`, LeftOut, list, site),
		); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `delete from findings where site = ? and repository = ? and kind = ?`, site, r.ForgeID, kind)
		if err != nil {
			return err
		}
		if n, failed := res.RowsAffected(); failed != nil || n == 0 {
			return failed
		}
		return errors.Join(
			exec(ctx, tx, `delete from waiting where site = ? and repository = ? and finding like ? || ' %'`, site, r.ForgeID, kind),
			changed(ctx, tx, ChangedFindings, ChangedWaiting),
		)
	})
}

// WantFindings has the findings of one kind in a repository be read again from at on, after
// nobody wanted to know of them. What was there before is no news.
func (s *Store) WantFindings(ctx context.Context, site int64, r *forge.Repo, kind forge.FindingKind, at time.Time) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return exec(ctx, tx, `update reads set since_at = ?, cut = '' where list = ? and cut = ? and connection in (select id from connections where site = ?)`, at.UnixMilli(), FindingsOf(kind, r.Ref), LeftOut, site)
	})
}

// DropFindings ends findings that their site closed, no longer has or no
// longer looks for, with their reason and what a person muted of it: one that
// is opened again is news.
func (s *Store) DropFindings(ctx context.Context, site, repository int64, kind forge.FindingKind, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		ended := over{}
		for _, id := range ids {
			of := Waits{Site: site, RepoID: repository, Finding: string(kind) + " " + id}
			ended.add(of.Thing(), needs.FindingSevere, needs.SecretLeaked)
			for _, q := range []string{
				`delete from findings where site = ? and repository = ? and kind || ' ' || id = ?`,
				`delete from waiting where site = ? and repository = ? and finding = ?`,
			} {
				if _, err := tx.ExecContext(ctx, q, site, repository, of.Finding); err != nil {
					return err
				}
			}
		}
		return errors.Join(ended.forget(ctx, tx), changed(ctx, tx, ChangedFindings, ChangedWaiting))
	})
}
