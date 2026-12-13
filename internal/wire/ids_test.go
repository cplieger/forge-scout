package wire_test

import (
	"strings"
	"testing"

	"github.com/cplieger/forge-scout/internal/wire"
)

func TestSHAUnmarshalText(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		in string
		ok bool
	}{
		"sha1":            {strings.Repeat("0a", 20), true},
		"sha256":          {strings.Repeat("f9", 32), true},
		"short":           {strings.Repeat("a", 39), false},
		"between lengths": {strings.Repeat("a", 41), false},
		"uppercase":       {strings.Repeat("A", 40), false},
		"not hex":         {strings.Repeat("g", 40), false},
		"empty":           {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var s wire.SHA
			err := s.UnmarshalText([]byte(tc.in))
			if (err == nil) != tc.ok {
				t.Fatalf("UnmarshalText(%q) = %v, want accepted %v", tc.in, err, tc.ok)
			}
			if tc.ok && string(s) != tc.in {
				t.Errorf("decoded %q, want %q", s, tc.in)
			}
		})
	}
}

func TestConnectionIDUnmarshalText(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		in string
		ok bool
	}{
		"letters digits dash": {"github-2", true},
		"uppercase":           {"GitHub", false},
		"dot":                 {"..", false},
		"slash":               {"a/b", false},
		"underscore":          {"a_b", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var id wire.ConnectionID
			if err := id.UnmarshalText([]byte(tc.in)); (err == nil) != tc.ok {
				t.Errorf("UnmarshalText(%q) = %v, want accepted %v", tc.in, err, tc.ok)
			}
		})
	}
}
