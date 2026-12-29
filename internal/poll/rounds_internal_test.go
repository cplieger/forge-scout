package poll

import (
	"errors"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
)

func TestWhyARoundReadNothing(t *testing.T) {
	refused := forgeapi.KindUnauthorized.String()
	for name, tc := range map[string]struct {
		told Told
		err  error
		want string
	}{
		"all read":               {told: Told{Whole: 3}},
		"nothing to read":        {},
		"a list cut":             {told: Told{Whole: 1, Cut: map[string]string{"a": "timeout"}}},
		"every list cut":         {told: Told{Cut: map[string]string{"a": "timeout", "b": "half_used"}}, want: "half_used"},
		"the token refused once": {told: Told{Whole: 1, Cut: map[string]string{"a": refused}}, want: refused},
		"the site is away":       {err: &forgeapi.Error{Code: forgeapi.CodeUnreachable}, want: forgeapi.CodeUnreachable},
		"the store":              {err: errors.New("x"), want: "stopped"},
	} {
		if got := trouble(&tc.told, tc.err); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestAListThatASiteDoesNotHaveIsNotMissed(t *testing.T) {
	told := Told{Cut: map[string]string{"a": forgeapi.CodeFeatureOff, "b": "timeout", "c": forgeapi.CodeTierRequired, "d": sites.NotProven}}
	if n := told.missed(""); n != 1 {
		t.Errorf("%d lists are missed, want the one that timed out", n)
	}
}

func TestHowLongARoundWaits(t *testing.T) {
	const minute = time.Minute
	d := &reader{r: NewRounds(&Config{Choices: func() Choices { return Choices{Every: 10 * minute} }})}
	for i, step := range []struct {
		why      string
		err      error
		from, to time.Duration
	}{
		{"", nil, 9 * minute, 11 * minute},
		{"timeout", nil, minute, minute},
		{"timeout", nil, 2 * minute, 2 * minute},
		{"timeout", nil, 4 * minute, 4 * minute},
		{"timeout", nil, 8 * minute, 8 * minute},
		{"timeout", nil, 15 * minute, 15 * minute},
		{"timeout", nil, 15 * minute, 15 * minute},
		{"rate_limited", &forgeapi.Error{RetryAfter: 40 * minute}, 40 * minute, 40 * minute},
		{"", nil, 9 * minute, 11 * minute},
		{"timeout", nil, minute, minute},
		{forgeapi.CodeReconnectRequired, nil, 5 * minute, 5 * minute},
		{forgeapi.CodeReconnectRequired, nil, 30 * minute, 30 * minute},
		{forgeapi.CodeReconnectRequired, nil, 0, 0},
		{"", nil, 9 * minute, 11 * minute},
		{forgeapi.CodeReconnectRequired, nil, 5 * minute, 5 * minute},
	} {
		if got := d.wait(step.why, step.err); got < step.from || got > step.to {
			t.Errorf("step %d, %q: waits %v, want %v to %v", i, step.why, got, step.from, step.to)
		}
	}
}
