// Package keep is forge-scout's own tables and every query on them.
package keep

import (
	"context"
	"database/sql"
	_ "embed" // the tables
	"slices"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/needsapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

//go:embed tables.sql
var tables string

// Part is the app's own tables.
var Part = sqlitestore.Part{
	Name:     "app",
	Steps:    []sqlitestore.Step{{SQL: tables}},
	Secret:   []string{"connections.token"},
	Sealed:   []string{"connections.token"},
	Restored: restored, WentBack: wentBack,
	// What a reading gives again.
	NoBackup: []string{"repositories", "repository_owners", "items", "ended", "item_labels", "kept", "reads", "runs", "run_walks", "workflows", "findings", "waiting", "usage", "queue_places", "refusals"},
}

// File is the name of the app's own file.
const File = "forge-scout"

// Parts are all that [Store] needs in its file: its own tables, those that say which settings
// somebody has confirmed and shortened, and those with what people muted and saw.
func Parts() []sqlitestore.Part {
	return []sqlitestore.Part{Part, settingsapi.Part(), needsapi.Part()}
}

// reserve is how far the file may grow beyond its limit: a full one still takes what a
// person changes.
const reserve = 8 << 20

// Store is the app's own file.
type Store struct {
	db    *sqlitestore.DB
	limit atomic.Int64
	// history is how long the statistics keep what they count, 0 for as long as usual.
	history atomic.Int64
	// actions is how long the log of what was done here is kept, in the same way.
	actions atomic.Int64
}

// New is the store over db, which has Part.
func New(db *sqlitestore.DB) *Store { return &Store{db: db} }

// DB is the file, for its health and its backups.
func (s *Store) DB() *sqlitestore.DB { return s.db }

// Limit sets how large the file may grow by what is read. What else is saved has room
// also where the file is larger already.
func (s *Store) Limit(ctx context.Context, bytes int64) error {
	s.limit.Store(bytes)
	now, err := s.db.State(ctx)
	if err != nil {
		return err
	}
	return s.db.Limit(ctx, max(bytes, now.Bytes)+reserve)
}

// State is how the file is, held against that limit: the one that SQLite holds has the reserve
// beside it.
func (s *Store) State(ctx context.Context) (sqlitestore.State, error) {
	state, err := s.db.State(ctx)
	state.MaxBytes = s.limit.Load()
	ofSize := []string{sqlitestore.CondFull, sqlitestore.CondNearFull}
	state.Conditions = slices.DeleteFunc(state.Conditions, func(c health.Condition) bool { return slices.Contains(ofSize, c.Code) })
	used, most := state.Bytes-state.FreeBytes, state.MaxBytes
	if most == 0 || used < most/5*4 || slices.Contains(state.Unasked, sqlitestore.CondFull) {
		return state, err
	}
	c := health.Condition{Code: sqlitestore.CondNearFull, ID: File, Level: health.LevelWarning}
	if used >= most-most/100 {
		c.Code, c.Level = sqlitestore.CondFull, health.LevelProblem
	}
	c.Facts.SetNumber("in_use_bytes", float64(used))
	c.Facts.SetNumber("max_bytes", float64(most))
	state.Conditions = append(state.Conditions, c)
	return state, err
}

// room is [sqlitestore.ErrFull] where nothing more that is read has room.
func (s *Store) room(ctx context.Context, tx *sqlitestore.Tx) error {
	var used int64
	err := tx.QueryRowContext(ctx, `select (c.page_count - f.freelist_count) * s.page_size from pragma_page_count c, pragma_freelist_count f, pragma_page_size s`).Scan(&used)
	if most := s.limit.Load(); err == nil && most > 0 && used >= most-most/100 {
		return sqlitestore.ErrFull
	}
	return err
}

// millis is t as it is stored, null for a time nobody told.
func millis(t time.Time) sql.NullInt64 {
	return sql.NullInt64{Int64: t.UnixMilli(), Valid: !t.IsZero()}
}

func timeOf(ms sql.NullInt64) time.Time {
	if !ms.Valid {
		return time.Time{}
	}
	return time.UnixMilli(ms.Int64).UTC()
}
