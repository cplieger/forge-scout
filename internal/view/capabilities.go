package view

import (
	"context"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/httpwire"
)

// Feature is something that not every site offers.
type Feature string

// Values lists the features.
func (Feature) Values() []string {
	out := make([]string, len(forge.Features))
	for i, f := range forge.Features {
		out[i] = string(f)
	}
	return out
}

// Offered is how far a connection has a feature.
type Offered string

// The answers. Limited is one that some of its repositories do not have.
const (
	offered    Offered = "offered"
	limited    Offered = "limited"
	notOffered Offered = "not_offered"
	notKnown   Offered = unknown
)

// Values lists the answers.
func (Offered) Values() []string {
	return []string{string(offered), string(limited), string(notOffered), string(notKnown)}
}

// Missing is why a feature is not there.
type Missing string

// The reasons.
const (
	notOnForge        Missing = "not_on_forge"
	forgeVersion      Missing = "forge_version"
	tierRequired      Missing = "tier_required"
	featureOff        Missing = "feature_off"
	roleRequired      Missing = "role_required"
	scopeMissing      Missing = "scope_missing"
	visibilityUnknown Missing = "visibility_unknown"
	schemaRefused     Missing = "schema_refused"
	notProven         Missing = "not_proven"
	notReadYet        Missing = "not_read_yet"
)

// missings are the reasons as the library and the readings call them.
var missings = map[string]Missing{
	forgeapi.CodeTierRequired: tierRequired, forgeapi.CodeFeatureOff: featureOff, forgeapi.CodeRoleRequired: roleRequired, forgeapi.KindForbidden.String(): roleRequired,
	forgeapi.CodeScopeInsufficient: scopeMissing, forgeapi.CodeScopeNotVisible: visibilityUnknown, forgeapi.CodeAnswerAmbiguous: visibilityUnknown,
	forgeapi.CodeSchemaRefused: schemaRefused, forgeapi.CodeCapabilityUnsupported: notOnForge, sites.NotProven: notProven,
}

// Values lists the reasons.
func (Missing) Values() []string {
	return []string{
		string(notOnForge), string(forgeVersion), string(tierRequired), string(featureOff), string(roleRequired), string(scopeMissing), string(visibilityUnknown),
		string(schemaRefused), string(notProven), string(notReadYet),
	}
}

// Lack is one reason, and how many repositories it is about, 0 for the whole site.
type Lack struct {
	Reason       Missing `json:"reason"`
	Repositories Number  `json:"repositories"`
}

// Lacks are several.
type Lacks []Lack

// Count bounds the list.
func (Lacks) Count() (lo, hi int) { return 0, 10 }

// Capability is one feature at one connection.
type Capability struct {
	Connection wire.ConnectionID `json:"connection"`
	Feature    Feature           `json:"feature"`
	State      Offered           `json:"state"`
	// FromVersion is the first version of the site's program that has it, where an
	// older one runs there.
	FromVersion Text  `json:"from_version,omitempty"`
	Lacks       Lacks `json:"lacks"`
	// Repositories is how many repositories it was read of, 0 for a feature of the
	// whole site.
	Repositories Number `json:"repositories"`
}

// listsOf is how the lists of a feature begin that hangs on a repository.
var listsOf = map[forge.Feature]string{
	forge.FeatureRuns: keep.RunsOf(""), forge.FeatureWorkflows: keep.WorkflowsOf(""),
	forge.FeatureCode: keep.FindingsOf(forge.FindingCode, ""), forge.FeatureDependency: keep.FindingsOf(forge.FindingDependency, ""), forge.FeatureSecret: keep.FindingsOf(forge.FindingSecret, ""),
}

// capability is how far a connection has f, from what its site says, unless that is
// not known yet, and from its readings.
func capability(f forge.Feature, offer forge.Offer, said bool, reads map[string]keep.Read) Capability {
	c := Capability{Feature: Feature(f), State: notKnown, Lacks: Lacks{}, FromVersion: Text(offer.Version)}
	lists := listsOf[f]
	switch {
	case !said:
		c.Lacks = append(c.Lacks, Lack{Reason: notReadYet})
	case offer.Has == forge.No && offer.Version != "":
		c.State, c.Lacks = notOffered, append(c.Lacks, Lack{Reason: forgeVersion})
	case offer.Has == forge.No:
		c.State, c.Lacks = notOffered, append(c.Lacks, Lack{Reason: notOnForge})
	case lists != "":
		c.count(lists, reads)
	case offer.Has == forge.Yes && offer.Unproven:
		c.State, c.Lacks = limited, append(c.Lacks, Lack{Reason: notProven})
	case offer.Has == forge.Yes:
		c.State = offered
	}
	return c
}

// count says of c what the lists tell whose names begin with lists.
func (c *Capability) count(lists string, reads map[string]keep.Read) {
	lacks, unread := map[Missing]Number{}, Number(0)
	for name, r := range reads {
		if !strings.HasPrefix(name, lists) || r.Cut == keep.LeftOut {
			continue
		}
		if why := missings[r.Cut]; why != "" {
			lacks[why]++
		} else if r.FirstWhole.IsZero() {
			unread++
		} else {
			c.Repositories++
		}
	}
	for _, why := range slices.Sorted(maps.Keys(lacks)) {
		c.Lacks = append(c.Lacks, Lack{Reason: why, Repositories: lacks[why]})
	}
	if unread > 0 || len(lacks) == 0 && c.Repositories == 0 {
		c.Lacks = append(c.Lacks, Lack{Reason: notReadYet, Repositories: unread})
	}
	switch {
	case len(lacks) == 0 && c.Repositories == 0:
	case len(lacks) == 0:
		c.State = offered
	case c.Repositories == 0 && lacks[notProven] == 0:
		c.State = notOffered
	default:
		c.State = limited
	}
}

// capabilities is the call that lists them.
func (v *View) capabilities() (httpwire.Endpoint, httpwire.Binding) {
	const name = "capabilities.list"
	return httpwire.Endpoint{
		Name: name, Method: http.MethodGet, Path: "/capabilities", Access: wire.Right(access.RightView), List: true, Adapter: adapterName,
		Query: reflect.TypeFor[wire.Query](), Response: reflect.TypeFor[httpwire.List[Capability]](), Summary: "List what each connection offers",
		Description: "One row for each connection and each feature that not every site has. limited says that some repositories lack it, and lacks says why and how many. not_proven is a site that does not say whether its list is whole, or, for merge_queue, that nobody has yet seen it work at a site like this. unknown without a reason is one that the site itself does not tell, such as run_again at GitHub: it can be tried. It is worked out from what the site says of itself and from the last readings.",
	}, httpwire.Bind(name, func(ctx context.Context, c httpwire.Call[none, wire.Query, none, none]) (l httpwire.List[Capability], _ error) {
		all, err := v.Store.Connections(ctx)
		if err != nil {
			return l, err
		}
		rows := []Capability{}
		for i := range all {
			reads, err := v.Store.Reads(ctx, all[i].ID)
			if err != nil {
				return l, err
			}
			offers, said := v.Offers(all[i].ID)
			for _, f := range forge.Features {
				row := capability(f, offers[f], said, reads)
				row.Connection = wire.ConnectionID(all[i].Key)
				rows = append(rows, row)
			}
		}
		return wire.Short(&c, rows, func(r *Capability) string { return string(r.Connection) + " " + string(r.Feature) })
	})
}
