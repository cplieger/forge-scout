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
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/httpwire"
)

// Waiting is how many rows needs.list has without a condition.
type Waiting struct {
	Broken Number `json:"broken"`
	Decide Number `json:"decide"`
	Stale  Number `json:"stale"`
	// New is how many of them came up since the person last left the list.
	New Number `json:"new"`
}

// Status is how it stands, in a few numbers.
type Status struct {
	// Version is forge-scout's own.
	Version Text    `json:"version"`
	Waiting Waiting `json:"waiting"`
	// Connections is how many sites are connected, and Troubled how many of them
	// answer nothing now or refuse their token.
	Connections Number `json:"connections"`
	Troubled    Number `json:"troubled"`
}

// Owner is an account, an organisation or a group whose repositories are read.
type Owner struct {
	Site         Text   `json:"site"`
	Owner        Text   `json:"owner"`
	Repositories Number `json:"repositories"`
	Pulls        Number `json:"pulls"`
	Issues       Number `json:"issues"`
	Findings     Number `json:"findings"`
}

func (v *View) status(ctx context.Context, _ httpwire.Call[none, none, none, none]) (s Status, _ error) {
	s.Version = Text(v.Version)
	rows, _, err := v.rows(ctx, &NeedQuery{})
	if err != nil {
		return s, err
	}
	for i := range rows {
		switch rows[i].Band {
		case "broken":
			s.Waiting.Broken++
		case "decide":
			s.Waiting.Decide++
		case "stale":
			s.Waiting.Stale++
		}
		if rows[i].New {
			s.Waiting.New++
		}
	}
	all, err := v.Store.Connections(ctx)
	if err != nil {
		return s, err
	}
	s.Connections = Number(len(all))
	for i := range all {
		if v.Trouble(all[i].ID) != "" {
			s.Troubled++
		}
	}
	return s, nil
}

func owners(all []keep.ListedRepository) []Owner {
	at := map[string]int{}
	out := []Owner{}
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
			out = append(out, Owner{Site: Text(r.Web), Owner: Text(r.Owner)})
		}
		o := &out[n]
		o.Repositories++
		o.Pulls += Number(r.Pulls)
		o.Issues += Number(r.Issues)
		o.Findings += Number(r.Findings)
	}
	slices.SortFunc(out, func(a, b Owner) int { return cmp.Or(alphabetic(a.Owner, b.Owner), alphabetic(a.Site, b.Site)) })
	return out
}

// overview are the calls that count.
func (v *View) overview() ([]httpwire.Endpoint, []httpwire.Binding) {
	return []httpwire.Endpoint{
		{
			Name: "status.get", Method: http.MethodGet, Path: "/status", Access: wire.Right(access.RightView), Adapter: adapterName,
			Response: reflect.TypeFor[Status](), Summary: "Read how it stands", Description: "How much waits, how much of it is new, and whether every connected site answers. connections.list says what is wrong with one.",
		}, {
			Name: "owners.list", Method: http.MethodGet, Path: "/owners", Access: wire.Right(access.RightView), List: true, Adapter: adapterName,
			Query: reflect.TypeFor[wire.Query](), Response: reflect.TypeFor[httpwire.List[Owner]](), Summary: "List the owners",
			Description: "Everybody whose repositories are read, with how much is open there. The owner of any other list takes these names.",
		},
	}, []httpwire.Binding{
		httpwire.Bind("status.get", v.status),
		httpwire.Bind("owners.list", func(ctx context.Context, c httpwire.Call[none, wire.Query, none, none]) (l httpwire.List[Owner], _ error) {
			all, err := v.Store.AllRepositories(ctx)
			if err != nil {
				return l, err
			}
			return wire.Short(&c, owners(all), func(o *Owner) string { return string(o.Site) + " " + string(o.Owner) })
		}),
	}
}
