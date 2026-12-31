package view

import (
	"cmp"
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/needsapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

// Waiting is how many rows needs.list has when no filter is given.
type Waiting struct {
	Broken Number `json:"broken"`
	Decide Number `json:"decide"`
	Stale  Number `json:"stale"`
	// New is how many of them came up since the person has last seen the list.
	New Number `json:"new"`
}

// Status is how it stands, in a few numbers.
type Status struct {
	// Version is forge-scout's own.
	Version Text    `json:"version"`
	Waiting Waiting `json:"waiting"`
	// Connections is how many sites are connected, and Troubled how many of them
	// answer nothing now or refuse their token. Both are left out while the file that has
	// them does not open.
	Connections *Number `json:"connections,omitempty"`
	Troubled    *Number `json:"troubled,omitempty"`
	// TimeZone is where forge-scout's days begin and its nightly work runs, left out where
	// the server has no name for it.
	TimeZone Text `json:"time_zone,omitempty"`
	// What is wrong now. status.codes.all says what each code means.
	httpwire.Conditions[status.ConditionCode]
}

// OwnerRow is an account, an organisation or a group whose repositories are read.
type OwnerRow struct {
	Site         Text   `json:"site"`
	Owner        Text   `json:"owner"`
	Repositories Number `json:"repositories"`
	Pulls        Number `json:"pulls"`
	Issues       Number `json:"issues"`
	Findings     Number `json:"findings"`
}

func (v *View) status(ctx context.Context, _ httpwire.Call[none, none, none, none]) (s Status, _ error) {
	s.Version = Text(v.Version)
	wrong, err := v.wrong(ctx)
	if err != nil {
		return s, err
	}
	s.Conditions, s.TimeZone = httpwire.ConditionsOf[status.ConditionCode](ctx, wrong), Text(settingsapi.ZoneName(v.Zone()))
	rows, err := v.rows(ctx, wrong)
	if err != nil {
		return s, err
	}
	for i := range rows {
		if rows[i].MutedAt != nil {
			continue
		}
		switch rows[i].Level {
		case needsapi.Broken:
			s.Waiting.Broken++
		case needsapi.Decide:
			s.Waiting.Decide++
		case needsapi.Stale:
			s.Waiting.Stale++
		}
		if rows[i].New {
			s.Waiting.New++
		}
	}
	if v.Store == nil {
		return s, nil
	}
	all, err := v.Store.Connections(ctx)
	if err != nil {
		return s, err
	}
	s.Connections, s.Troubled = new(Number(len(all))), new(Number)
	for i := range all {
		if v.Trouble(all[i].ID) != "" {
			*s.Troubled++
		}
	}
	return s, nil
}

func owners(all []keep.ListedRepository) []OwnerRow {
	at := map[string]int{}
	out := []OwnerRow{}
	for i := range all {
		r := &all[i]
		if r.Unread() {
			continue
		}
		key := r.Web + " " + strings.ToLower(r.Owner)
		n, ok := at[key]
		if !ok {
			n = len(out)
			at[key] = n
			out = append(out, OwnerRow{Site: Text(r.Web), Owner: Text(r.Owner)})
		}
		o := &out[n]
		o.Repositories++
		o.Pulls += Number(r.Pulls)
		o.Issues += Number(r.Issues)
		o.Findings += Number(r.Findings)
	}
	slices.SortFunc(out, func(a, b OwnerRow) int { return cmp.Or(alphabetic(a.Owner, b.Owner), alphabetic(a.Site, b.Site)) })
	return out
}

func codes(context.Context, httpwire.Call[none, none, none, none]) (health.Codes, error) {
	return status.Codes, nil
}

// overview are the calls that count.
func (v *View) overview() ([]httpwire.Endpoint, []httpwire.Binding) {
	return []httpwire.Endpoint{
		{
			Name: callStatus, Method: http.MethodGet, Path: "/status", Access: wire.Right(access.RightView), Personal: true, Adapter: adapterName,
			Response: reflect.TypeFor[Status](), Summary: "Read how it stands", Description: "How much waits, how much of it is new, and what is wrong with forge-scout or with a site it reads.",
		}, {
			Name: "status.codes.all", Method: http.MethodGet, Path: "/status/codes/all", Access: wire.Right(access.RightView), Adapter: adapterName,
			Response: reflect.TypeFor[health.Codes](), Summary: "List what can be wrong", Description: "Every code a condition can have, with how bad it is, what its id names and what its facts mean. A client that meets a code it does not know shows it by this.",
		}, {
			Name: "owners.list", Method: http.MethodGet, Path: "/owners", Access: wire.Right(access.RightView), List: true, Adapter: adapterName,
			Query: reflect.TypeFor[wire.Query](), Response: reflect.TypeFor[httpwire.List[OwnerRow]](), Summary: "List the owners",
			Description: "Everybody whose repositories are read, with how much is open there. The owner of any other list takes these names.",
		},
	}, []httpwire.Binding{
		httpwire.Bind(callStatus, v.status),
		httpwire.Bind("status.codes.all", codes),
		httpwire.Bind("owners.list", func(ctx context.Context, c httpwire.Call[none, wire.Query, none, none]) (l httpwire.List[OwnerRow], _ error) {
			all, err := v.Store.AllRepositories(ctx)
			if err != nil {
				return l, err
			}
			return wire.Short(&c, owners(all), func(o *OwnerRow) string { return string(o.Site) + " " + string(o.Owner) })
		}),
	}
}
