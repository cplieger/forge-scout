package keep

import (
	"context"
	"database/sql"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedFindings is the kind of a change of the findings.
const ChangedFindings = "findings"

// FindingsOf is how the list of a repository's findings of one kind is called.
func FindingsOf(kind forge.FindingKind, ref string) string {
	return "findings " + string(kind) + " " + ref
}

const findingColumns = `f.repository, f.kind, f.id, f.tool, f.rule, f.title, f.place, f.package, f.url, f.severity, f.rated, f.works, f.created_at, f.updated_at`

func scanFinding(r *sql.Rows) (v forge.Finding, err error) {
	var created, updated sql.NullInt64
	err = r.Scan(&v.RepoID, &v.Kind, &v.ID, &v.Tool, &v.Rule, &v.Title, &v.Place, &v.Package, &v.URL, &v.Severity, &v.Rated, &v.Works, &created, &updated)
	v.Created, v.Updated = timeOf(created), timeOf(updated)
	return v, err
}

// Findings are the open ones of the site's repositories in use.
func (s *Store) Findings(ctx context.Context, site int64) (all []forge.Finding, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = sqlitestore.All(ctx, tx, scanFinding, `select `+findingColumns+` from findings f join repositories p on p.site = f.site and p.number = f.repository and not p.archived
			where f.site = ? order by f.repository, f.kind, f.id limit 100000`, site)
		return err
	})
	return all, err
}

// SaveFindings writes which of read, a repository's open findings of one kind,
// are new or tell something new, says how many, and answers the stored ones
// that read lacks.
func (s *Store) SaveFindings(ctx context.Context, site, repository int64, kind forge.FindingKind, read []forge.Finding) (changed int, missing []string, _ error) {
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		changed, missing = 0, nil
		known, err := sqlitestore.All(ctx, tx, scanFinding, `select `+findingColumns+` from findings f where f.site = ? and f.repository = ? and f.kind = ?`, site, repository, kind)
		if err != nil {
			return err
		}
		held, seen := map[string]*forge.Finding{}, map[string]bool{}
		for i := range known {
			held[known[i].ID] = &known[i]
		}
		for i := range read {
			f := &read[i]
			if seen[f.ID] = true; held[f.ID] != nil && held[f.ID].Same(stored(f)) {
				continue
			}
			changed++
			if err := saveFinding(ctx, tx, site, f); err != nil {
				return err
			}
		}
		for i := range known {
			if !seen[known[i].ID] {
				missing = append(missing, known[i].ID)
			}
		}
		if changed > 0 {
			_, err = tx.Changed(ctx, ChangedFindings)
		}
		return err
	})
	return changed, missing, err
}

// stored is f with its times as the store keeps them.
func stored(f *forge.Finding) *forge.Finding {
	out := *f
	out.Created, out.Updated = out.Created.Truncate(time.Millisecond), out.Updated.Truncate(time.Millisecond)
	return &out
}

func saveFinding(ctx context.Context, tx *sqlitestore.Tx, site int64, f *forge.Finding) error {
	_, err := tx.ExecContext(ctx, `insert into findings(site, repository, kind, id, tool, rule, title, place, package, url, severity, rated, works, created_at, updated_at)
			select ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15 where exists(select 1 from repositories where site = ?1 and number = ?2)
		on conflict(site, repository, kind, id) do update set tool = excluded.tool, rule = excluded.rule, title = excluded.title, place = excluded.place, package = excluded.package,
			url = excluded.url, severity = excluded.severity, rated = excluded.rated, works = excluded.works, created_at = excluded.created_at, updated_at = excluded.updated_at`,
		site, f.RepoID, f.Kind, f.ID, f.Tool, f.Rule, f.Title, f.Place, f.Package, f.URL, f.Severity, f.Rated, f.Works, millis(f.Created), millis(f.Updated))
	return err
}

// DropFinding ends a finding that its site closed or no longer has.
func (s *Store) DropFinding(ctx context.Context, site, repository int64, kind forge.FindingKind, id string) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		if _, err := tx.ExecContext(ctx, `delete from findings where site = ? and repository = ? and kind = ? and id = ?`, site, repository, kind, id); err != nil {
			return err
		}
		_, err := tx.Changed(ctx, ChangedFindings)
		return err
	})
}
