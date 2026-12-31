package keep

import (
	"context"
	"database/sql"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// ChangedMutes is the kind of a change of the mutes.
const ChangedMutes = "mutes"

// muteLife is how long a mute outlives its reason.
const muteLife = 30 * 24 * time.Hour

// sameLine holds where the mute m is of the reason w, i being w's item.
const sameLine = `m.site = w.site and m.reason = w.reason and m.repository = w.repository and m.kind = coalesce(i.kind, '')
	and m.number = coalesce(i.number, 0) and m.workflow = w.workflow and m.branch = w.branch and m.head = w.head and m.finding = w.finding
	and (m.person is null or w.person is null or m.person = w.person)`

// holds holds where the mute m is everybody's or theirs. A reason can move from one of
// them to everybody, and keeps the mute for who made it.
const holds = `(m.person is null or m.person = @person or @person = ` + everyone + `)`

// Mute mutes the reason with this id for as long as its mark is the same, and
// reports whether it did: not where the reason is gone, was raised anew since person saw
// it, or waits for somebody else. What waits for person alone is muted for them alone.
func (s *Store) Mute(ctx context.Context, person, id int64, mark, by string, at time.Time) (muted bool, _ error) {
	return s.changeMute(ctx, `insert into mutes(site, reason, repository, kind, number, workflow, branch, head, finding, mark, muted_by, muted_at, person)
		select w.site, w.reason, w.repository, coalesce(i.kind, ''), coalesce(i.number, 0), w.workflow, w.branch, w.head, w.finding, w.mark, ?3, ?4, w.person
			from waiting w left join items i on i.id = w.item where w.id = ?1 and w.mark = ?2 and `+forThem+`
		on conflict do update set mark = excluded.mark, muted_by = excluded.muted_by, muted_at = excluded.muted_at, gone_at = null`, id, mark, by, at.UnixMilli(), sql.Named("person", person))
}

// Unmute ends the mute of the reason with this id, where it waits for person.
func (s *Store) Unmute(ctx context.Context, person, id int64) (unmuted bool, _ error) {
	return s.changeMute(ctx, `delete from mutes where id in
		(select m.id from waiting w left join items i on i.id = w.item join mutes m on `+sameLine+` where w.id = ?1 and `+forThem+` and `+holds+`)`, id, sql.Named("person", person))
}

func (s *Store) changeMute(ctx context.Context, query string, args ...any) (changed bool, _ error) {
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if changed = n > 0; err != nil || !changed {
			return err
		}
		_, err = tx.Changed(ctx, ChangedMutes)
		return err
	})
	return changed, err
}

// oneTime are the reasons whose mute ends with them while their item stays: a
// site names nothing that tells their second time from the first.
const oneTime = `('pr_checks_failing', 'review_requested', 'changes_requested', 'assigned')`

// settleMutes ends the mutes at site whose reason was raised anew or has been
// gone for long. One whose reason is only away for a while stays, and so does one in
// a repository, or on a finding, that a person leaves out, however long. After a restore nobody can say
// that a reason is gone before each account at the site was read.
func settleMutes(ctx context.Context, tx *sqlitestore.Tx, site int64, at time.Time) error {
	const waits = ` from waiting w left join items i on i.id = w.item where ` + sameLine
	res, err := tx.ExecContext(ctx, `delete from mutes as m where m.site = ?1 and (m.gone_at < ?2 or exists(select 1`+waits+` and w.mark <> m.mark)
		or m.reason in `+oneTime+` and not exists(select 1`+waits+`)
			and exists(select 1 from items i where i.site = m.site and i.repo_number = m.repository and i.kind = m.kind and i.number = m.number)
			and not exists(select 1 from connections c where c.site = m.site and c.token is not null and not exists(select 1 from reads r where r.connection = c.id
				and r.list = m.kind || iif(m.reason = 'review_requested', ' review', ' assigned') and r.first_whole_at is not null)))`, site, at.Add(-muteLife).UnixMilli())
	if err != nil {
		return err
	}
	ended, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `update mutes as m set gone_at = iif(m.gone_at is null, ?2, null)
		where m.site = ?1 and (m.gone_at is null) = not exists(select 1`+waits+`)
			and not (m.gone_at is null and exists(select 1 from repositories r where r.site = m.site and r.number = m.repository and (r.left_out or m.finding <> ''
				and exists(select 1 from reads l join connections c on c.id = l.connection where c.site = m.site and l.list = 'findings ' || substr(m.finding, 1, instr(m.finding, ' ')) || r.ref and l.cut = ?3))))`, site, at.UnixMilli(), LeftOut); err != nil || ended == 0 {
		return err
	}
	_, err = tx.Changed(ctx, ChangedMutes)
	return err
}
