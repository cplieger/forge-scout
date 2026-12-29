package act

import (
	"errors"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
)

func TestThePartsOfAnID(t *testing.T) {
	for id, want := range map[string]struct {
		site, number int64
		repository   string
	}{"1.11.412": {1, 412, "11"}, "2.v1.a.b.7": {2, 7, "v1.a.b"}} {
		if site, repository, number, err := at(id); err != nil || site != want.site || repository != want.repository || number != want.number {
			t.Errorf("at(%s) = %d, %s, %d, %v", id, site, repository, number, err)
		}
	}
	for _, id := range []string{"", "1", "1.2", ".2.3", "1.2.", "1.2.x", "x.2.3", "1.2.0", "1.2.-3", ".."} {
		if _, _, _, err := at(id); !errors.Is(err, keep.ErrNoTarget) {
			t.Errorf("at(%q) = %v, want no target", id, err)
		}
	}
}

func TestWhyASiteDidNotDoIt(t *testing.T) {
	if refusal(nil) != nil {
		t.Error("no error is a refusal")
	}
	for name, tc := range map[string]struct {
		err    error
		code   errcode.Code
		reason string
		wait   time.Duration
	}{
		"refused":         {err: &forgeapi.Error{Kind: forgeapi.KindForbidden}, code: codeSiteRefused, reason: "forbidden"},
		"with a code":     {err: &forgeapi.Error{Kind: forgeapi.KindNotMergeable, Code: "x_y"}, code: codeSiteRefused, reason: "x_y"},
		"a wrong label":   {err: &forgeapi.Error{Kind: forgeapi.KindUpstream, Code: "validation", Status: 422}, code: codeSiteRefused, reason: "validation"},
		"a broken site":   {err: &forgeapi.Error{Kind: forgeapi.KindUpstream, Status: 502}, code: codeSiteUnreachable, reason: "upstream"},
		"too much":        {err: &forgeapi.Error{Kind: forgeapi.KindRateLimited, RetryAfter: time.Hour}, code: codeSiteUnreachable, reason: "rate_limited", wait: time.Hour},
		"held back":       {err: &forgeapi.Error{Kind: forgeapi.KindDeferred, RetryAfter: time.Second}, code: codeSiteUnreachable, reason: "deferred", wait: time.Second},
		"away":            {err: &forgeapi.Error{Kind: forgeapi.KindTransient, Code: forgeapi.CodeUnreachable}, code: codeSiteUnreachable, reason: forgeapi.CodeUnreachable},
		"the answer lost": {err: &forgeapi.Error{Kind: forgeapi.KindTransient, Code: forgeapi.CodeOutcomeUnknown}, code: httpwire.CodeOutcomeUnknown},
		"anything else":   {err: errors.New("secret text"), code: codeSiteUnreachable, reason: "stopped"},
	} {
		if e := refusal(tc.err); e.Code != tc.code || e.Reason != tc.reason || e.RetryAfter != tc.wait {
			t.Errorf("%s = %+v, want %s, %q, %v", name, e, tc.code, tc.reason, tc.wait)
		}
	}
}
