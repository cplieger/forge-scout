package view

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forgeapi/v3"
)

func TestHowFarASiteHasAFeature(t *testing.T) {
	whole := keep.Read{FirstWhole: time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)}
	cut := func(why string) keep.Read { return keep.Read{Cut: why} }
	late := whole
	late.Cut = "timeout"
	runs, code := keep.RunsOf("app"), func(ref string) string { return keep.FindingsOf(forge.FindingCode, ref) }
	yes, no := forge.Offer{Has: forge.Yes}, forge.Offer{Has: forge.No}
	for name, tc := range map[string]struct {
		feature forge.Feature
		offer   forge.Offer
		unsaid  bool
		reads   map[string]keep.Read
		state   Offered
		lacks   Lacks
		read    Number
	}{
		"nobody has asked yet":       {feature: forge.FeatureRuns, unsaid: true, state: notKnown, lacks: Lacks{{Reason: notReadYet}}},
		"not at this kind of site":   {feature: forge.FeatureWorkflows, offer: no, state: notOffered, lacks: Lacks{{Reason: notOnForge}}},
		"from a newer version on":    {feature: forge.FeatureRunDates, offer: forge.Offer{Has: forge.No, Version: "28.0"}, state: notOffered, lacks: Lacks{{Reason: forgeVersion}}},
		"of the whole site":          {feature: forge.FeatureRunAgain, offer: yes, state: offered, lacks: Lacks{}},
		"the site does not say":      {feature: forge.FeatureOneCommit, state: notKnown, lacks: Lacks{}},
		"no list read yet":           {feature: forge.FeatureRuns, offer: yes, reads: map[string]keep.Read{code("app"): whole}, state: notKnown, lacks: Lacks{{Reason: notReadYet}}},
		"every list read":            {feature: forge.FeatureRuns, offer: yes, reads: map[string]keep.Read{runs: whole, keep.RunsOf("b"): late}, state: offered, lacks: Lacks{}, read: 2},
		"one that failed so far":     {feature: forge.FeatureRuns, offer: yes, reads: map[string]keep.Read{runs: whole, keep.RunsOf("b"): {Cut: "timeout"}}, state: offered, lacks: Lacks{{notReadYet, 1}}, read: 1},
		"all failed so far":          {feature: forge.FeatureRuns, offer: yes, reads: map[string]keep.Read{runs: {Cut: "timeout"}}, state: notKnown, lacks: Lacks{{notReadYet, 1}}},
		"switched off in some":       {feature: forge.FeatureCode, offer: yes, reads: map[string]keep.Read{code("a"): whole, code("b"): cut(forgeapi.CodeFeatureOff), code("c"): cut(forgeapi.CodeFeatureOff), code("d"): cut(forgeapi.CodeRoleRequired)}, state: limited, lacks: Lacks{{featureOff, 2}, {roleRequired, 1}}, read: 1},
		"not in this plan":           {feature: forge.FeatureCode, offer: yes, reads: map[string]keep.Read{code("a"): cut(forgeapi.CodeTierRequired)}, state: notOffered, lacks: Lacks{{tierRequired, 1}}},
		"there, but never proven":    {feature: forge.FeatureCode, offer: yes, reads: map[string]keep.Read{code("a"): cut("not_proven")}, state: limited, lacks: Lacks{{notProven, 1}}},
		"another kind's list is not": {feature: forge.FeatureSecret, offer: yes, reads: map[string]keep.Read{code("a"): whole}, state: notKnown, lacks: Lacks{{Reason: notReadYet}}},
	} {
		c := capability(tc.feature, tc.offer, !tc.unsaid, tc.reads)
		if c.State != tc.state || !slices.Equal(c.Lacks, tc.lacks) || c.Repositories != tc.read || c.FromVersion != Text(tc.offer.Version) {
			t.Errorf("%s: %+v, want %s, %v, %d read", name, c, tc.state, tc.lacks, tc.read)
		}
	}
}
