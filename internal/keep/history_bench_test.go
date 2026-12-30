package keep_test

import (
	"context"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// BenchmarkTallies counts 90 days of a large account: 3,000 runs a day in 100
// repositories, ten days of them not put away yet.
func BenchmarkTallies(b *testing.B) {
	s, now := busy(b)
	bounds := make([]time.Time, 91)
	for i := range bounds {
		bounds[i] = now.Add(time.Duration(i-90) * 24 * time.Hour)
	}
	for b.Loop() {
		if all, err := s.Tallies(b.Context(), bounds); err != nil || len(all) < 9000 {
			b.Fatalf("%d tallies, %v", len(all), err)
		}
	}
}

func fill(ctx context.Context, tx *sqlitestore.Tx, now time.Time) error {
	for _, q := range []string{
		`with recursive n(i) as (select 1 union all select i + 1 from n where i < 100)
			insert into repositories(site, number, ref, path, default_branch, methods, url, archived, left_out, fork, private, asked_at) select 1, i, 'r' || i, 'me/app' || i, 'main', '', '', 0, 0, 0, 0, 0 from n`,
		`with recursive n(i) as (select 1 union all select i + 1 from n where i < 240000)
			insert into past_runs(site, repository, id, started_at, verdict, judges)
			select 1, 1 + i % 100, i, ?1 - 864000000 - i * 28800, iif(i % 20 = 0, 'failing', 'passing'), i % 3 = 0 from n`,
		`with recursive n(i) as (select 1 union all select i + 1 from n where i < 30000)
			insert into runs(site, repository, id, workflow, name, branch, head, url, started_by, verdict, waiting, version, started_at, judged, asked_at)
			select 1, 1 + i % 100, 1000000 + i, 'ci', 'CI', 'main', 'a1', '', 'other', 'passing', 0, 0, ?1 - i * 28800, '', 0 from n`,
	} {
		if _, err := tx.ExecContext(ctx, q, now.UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

func busy(b *testing.B) (*keep.Store, time.Time) {
	b.Helper()
	s, now := keep.New(storetest.DB(b, keep.Part)), time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	if err := s.SaveConnection(b.Context(), &keep.Connection{Key: "home", Kind: "github", Web: "https://github.com"}, 0); err != nil {
		b.Fatal(err)
	}
	if err := s.DB().Save(b.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error { return fill(ctx, tx, now) }); err != nil {
		b.Fatal(err)
	}
	return s, now
}
