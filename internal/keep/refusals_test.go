package keep

import (
	"context"
	"testing"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// TestARefusalIsForOneToken has a round with the token of before end after somebody has
// connected the account again, and an earlier state come back that holds a refusal.
func TestARefusalIsForOneToken(t *testing.T) {
	s := New(storetest.DB(t, Parts()...))
	c := Connection{Key: "home", Kind: "github", Web: "https://github.com", Account: "me", AccountID: 1, Binding: 7, Shared: true}
	if err := s.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	kept := func(what string, by *Connection, want int) {
		t.Helper()
		if by != nil {
			if err := s.SaveRefusal(t.Context(), by, &Refusal{Times: 3, Reason: "unauthorized", Since: at, Last: at}); err != nil {
				t.Fatal(err)
			}
		}
		if r, err := s.Refusal(t.Context(), c.ID); err != nil || r.Times != want || want > 0 && !r.Since.Equal(at) {
			t.Errorf("%s: %+v, %v, want %d times", what, r, err, want)
		}
	}
	kept("its own", &c, 3)
	before := c
	c.Binding = 8
	if err := s.SaveConnection(t.Context(), &c, 7); err != nil {
		t.Fatal(err)
	}
	kept("connected again", nil, 0)
	kept("the round of before", &before, 0)
	kept("the one of now", &c, 3)
	if err := s.db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error { return wentBack(ctx, nil, tx) }); err != nil {
		t.Fatal(err)
	}
	kept("after a way back", nil, 0)
}
