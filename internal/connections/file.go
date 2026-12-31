package connections

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/settingsapi"
)

// inFile is a connection in a file of settings. It has no token and says whether there was
// one, and it names nobody whose account it is, since another machine has other people.
type inFile struct {
	ID          wire.ConnectionID `json:"id"`
	Kind        forgewire.Family  `json:"kind"`
	WebURL      Address           `json:"web_url"`
	APIURL      Address           `json:"api_url"`
	ClientID    string            `json:"client_id"`
	Name        Name              `json:"name"`
	Account     Name              `json:"account"`
	Owners      Owners            `json:"owners"`
	AccountID   int64             `json:"account_id"`
	HomeNetwork bool              `json:"home_network"`
	Everybody   bool              `json:"everybody"`
	SignedIn    bool              `json:"signed_in"`
}

const fieldWeb = "web_url"

// Table has the connections go out and come in with a file of settings.
func (s *Service) Table() settingsapi.Table {
	return settingsapi.Table{
		Name: "connections", Give: given, Take: s.take, ReadRight: access.RightView, SaveRight: access.RightConnections,
		// One that nobody has signed in to reads nothing.
		IsSet: func(ctx context.Context, tx *sqlitestore.Tx) (is bool, err error) {
			err = tx.QueryRowContext(ctx, `select exists(select 1 from connections where token is not null)`).Scan(&is)
			return is, err
		},
	}
}

func given(ctx context.Context, tx *sqlitestore.Tx) (rows []map[string]any, _ error) {
	all, err := keep.ConnectionsIn(ctx, tx)
	for i := range all {
		c := &all[i]
		rows = append(rows, map[string]any{
			"id": c.Key, "kind": c.Kind, fieldWeb: c.Web, "api_url": c.API, "client_id": c.Client, "name": c.Name, "account": c.Account, "account_id": c.AccountID,
			"owners": append([]string{}, c.Owners...), "home_network": c.Home, "everybody": c.Shared, "signed_in": c.Token != "",
		})
	}
	return rows, err
}

// take puts the connections of a file beside those there are. One with the id of one there
// is changes its name and its owners, and is refused where it is another account or
// another site: the token of today would go there. One of somebody else stays as it is, and
// none is removed. A new one waits for somebody to sign in.
func (s *Service) take(ctx context.Context, tx *sqlitestore.Tx, rows []map[string]any) error {
	who, _ := person(ctx)
	var bad errcode.FieldErrors
	for i, row := range rows {
		path := fmt.Sprintf("connections[%d]", i)
		c, field := fromFile(row)
		if field != "" {
			bad = append(bad, errcode.Field{Path: path + "." + field, Code: errcode.FieldMalformed})
			continue
		}
		c.Binding = time.Now().UnixNano()
		differs, err := keep.TakeConnection(ctx, tx, c, who)
		if err != nil {
			return err
		}
		if differs != "" {
			bad = append(bad, errcode.Field{Path: path + "." + differs, Code: errcode.FieldEnum})
		}
	}
	if len(bad) > 0 {
		return bad
	}
	return nil
}

// fromFile is a row of a file, held to what a person can send, or the field that is wrong.
func fromFile(row map[string]any) (c *keep.Connection, wrong string) {
	var f inFile
	for _, name := range slices.Sorted(maps.Keys(row)) { // one by one, so that the wrong one has a name
		b, err := json.Marshal(map[string]any{name: row[name]})
		if err != nil || json.Unmarshal(b, &f) != nil {
			return nil, name
		}
	}
	if _, most := f.Owners.Count(); len(f.Owners) > most {
		return nil, "owners"
	}
	r := &Request{Kind: f.Kind, WebURL: f.WebURL, APIURL: f.APIURL, HomeNetwork: f.HomeNetwork}
	if f.ClientID != "" && r.ClientID.UnmarshalText([]byte(f.ClientID)) != nil {
		return nil, "client_id"
	}
	if f.ID == "" {
		return nil, "id"
	}
	if sites.FamilyOf(string(f.Kind)) == forgeapi.FamilyUnknown {
		return nil, "kind"
	}
	d, err := draftOf(r)
	if err != nil {
		return nil, fieldWeb
	}
	d.Connection.Anonymous = true
	at, err := forgeapi.DestinationOf(d.Connection, forgeapi.WithPrivateAddresses(d.Reach.PrivateAddresses), forgeapi.WithPlaintextHTTP(d.Reach.PlaintextHTTP))
	if err != nil {
		return nil, fieldWeb
	}
	return &keep.Connection{
		Key: string(f.ID), Kind: string(f.Kind), Web: at.Web(), API: string(f.APIURL), Client: f.ClientID, Name: string(f.Name), Account: string(f.Account), AccountID: f.AccountID,
		Owners: f.Owners.each(), Home: f.HomeNetwork, Shared: f.Everybody,
	}, ""
}
