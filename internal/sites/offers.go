package sites

import (
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
)

// Offers are what the site says of itself, for the features that do not hang on a
// repository.
func (r *Reader) Offers() map[forge.Feature]forge.Offer {
	caps := r.c.Caps()
	offer := func(s forgeapi.Support, e forgeapi.Evidence) forge.Offer {
		return forge.Offer{Has: knownOf(s), Version: e.Floor}
	}
	return map[forge.Feature]forge.Offer{
		forge.FeatureRuns:        {Has: forge.Yes},
		forge.FeatureRunDates:    offer(caps.Field(forgeapi.FieldRunCreatedAt)),
		forge.FeatureWaitingRuns: offer(caps.Field(forgeapi.FieldRunWaitingOn)),
		forge.FeatureRunAgain:    offer(caps.Support(forgeapi.CapRerunChecks)),
		forge.FeatureOneCommit:   offer(caps.Field(forgeapi.FieldArmPinsHead)),
	}
}
