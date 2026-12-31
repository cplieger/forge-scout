// Package keeptest mutes in a test what waits, as a person does by the calls of the API.
package keeptest

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/needsapi"
)

// Mute mutes a reason that waits.
func Mute(t testing.TB, s *keep.Store, w *keep.Waits) {
	t.Helper()
	e := w.Entry()
	if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `insert into needs_mutes(code, id, mark, muted_at, muted_by, person) values(?, ?, ?, ?, 'me', ?)`, e.Code, e.ID, e.Mark, time.Now().UnixMilli(), e.Person)
		return err
	}); err != nil {
		t.Fatalf("mute %+v: %v", e, err)
	}
}

// Muted reports whether a reason is muted under its own name.
func Muted(t testing.TB, s *keep.Store, w *keep.Waits) bool {
	t.Helper()
	e := w.Entry()
	return slices.ContainsFunc(among(t, s, needsapi.MutedEntries), func(m needsapi.Entry) bool {
		return m.Code == e.Code && m.ID == e.ID && m.Mark == e.Mark && m.Person == e.Person
	})
}

// Entries are all that waits for whomever, with the mutes that go on without it.
func Entries(t testing.TB, s *keep.Store) []needsapi.Entry {
	t.Helper()
	return among(t, s, keep.Entries)
}

func among(t testing.TB, s *keep.Store, read func(context.Context, *sqlitestore.Tx) ([]needsapi.Entry, error)) (all []needsapi.Entry) {
	t.Helper()
	if err := s.DB().Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		all, err = read(ctx, tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return all
}
