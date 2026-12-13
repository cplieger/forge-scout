package wire_test

import (
	"regexp"
	"testing"

	"github.com/cplieger/forge-scout/internal/wire"
)

var (
	shaText  = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	connText = regexp.MustCompile(`^[a-z0-9-]*$`)
)

// FuzzUnmarshalText_grammar holds each text id to its grammar: accepted
// exactly when the grammar admits it, and decoded unchanged.
func FuzzUnmarshalText_grammar(f *testing.F) {
	f.Add("0123456789abcdef0123456789abcdef01234567")
	f.Add("github-2")
	f.Add("A\x00/..")
	f.Fuzz(func(t *testing.T, in string) {
		var s wire.SHA
		if err := s.UnmarshalText([]byte(in)); (err == nil) != shaText.MatchString(in) || err == nil && string(s) != in {
			t.Errorf("SHA %q: err %v, decoded %q", in, err, s)
		}
		var id wire.ConnectionID
		if err := id.UnmarshalText([]byte(in)); (err == nil) != connText.MatchString(in) || err == nil && string(id) != in {
			t.Errorf("ConnectionID %q: err %v, decoded %q", in, err, id)
		}
	})
}
