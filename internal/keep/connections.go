package keep

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
)

// ChangedConnections is the kind of a change of the connections.
const ChangedConnections = "connections"

// ChangedReadings is that of how far a round is, which is told every few seconds.
const ChangedReadings = "readings"

// anew is a revision no state of a connection has had, also none from before a backup
// was brought back, so a page that is older than its row saves over nothing.
const anew = `(random() & 0x7fffffffffffffff)`

// Connection is one account at one site.
type Connection struct {
	Created time.Time
	// Key is its name in the API, which never changes.
	Key string
	// Name is what people call it.
	Name string
	// Kind and Web are the site's: which program runs there, and its address.
	Kind, Web string
	// API is a second address for programs, or empty.
	API string
	// Client is the public number of the site's App, with which people sign in there by a
	// short code, or empty. All connections of a site have the same.
	Client  string
	Account string
	// Token is the sealed credential, empty where there is none, as after a restore.
	Token     string
	Owners    []string
	ID, Site  int64
	AccountID int64
	// Binding names the credential and is a new one with each.
	Binding int64
	// Revision grows with every change a person makes.
	Revision int64
	// Person is whose account it is, 0 for nobody's.
	Person int64
	// Home says that a person allowed an address of the home network.
	Home bool
	// Shared says that the account is everybody's, and Person is 0.
	Shared bool
}

// Why a connection is not saved.
var (
	ErrNoConnection      = errors.New("keep: no such connection")
	ErrChangedConnection = errors.New("keep: the connection was changed since")
	ErrOtherAccount      = errors.New("keep: the connection is another account's")
	ErrOtherSite         = errors.New("keep: the address is another site's")
)

// Connections are all of them, by name.
func (s *Store) Connections(ctx context.Context) (all []Connection, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = connections(ctx, tx, "order by lower(c.name), c.key")
		return err
	})
	return all, err
}

// ConnectionAt is the one with key, or [ErrNoConnection].
func (s *Store) ConnectionAt(ctx context.Context, key string) (c Connection, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		c, err = connectionAt(ctx, tx, key)
		return err
	})
	return c, err
}

func connectionAt(ctx context.Context, tx *sqlitestore.Tx, key string) (Connection, error) {
	all, err := connections(ctx, tx, "where c.key = ?", key)
	if err != nil {
		return Connection{}, err
	}
	if len(all) == 0 {
		return Connection{}, ErrNoConnection
	}
	return all[0], nil
}

func connections(ctx context.Context, tx *sqlitestore.Tx, which string, args ...any) ([]Connection, error) {
	all, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (c Connection, err error) {
		var token sql.NullString
		var created int64
		err = r.Scan(&c.ID, &c.Key, &c.Site, &c.Kind, &c.Web, &c.Name, &c.API, &c.Home, &c.Account, &c.AccountID, &c.Binding, &token, &c.Person, &c.Shared, &c.Revision, &created, &c.Client)
		c.Token, c.Created = token.String, time.UnixMilli(created).UTC()
		return c, err
	}, `select c.id, c.key, c.site, s.kind, s.web, c.name, c.api, c.home, c.account, c.account_id, c.binding, c.token, ifnull(c.person, 0), c.shared, c.revision, c.created_at, s.client
		from connections c join sites s on s.id = c.site `+which, args...)
	if err != nil {
		return nil, err
	}
	for i := range all {
		all[i].Owners, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (o string, err error) {
			err = r.Scan(&o)
			return o, err
		},
			`select owner from connection_owners where connection = ? order by lower(owner)`, all[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return all, nil
}

// SaveConnection writes c, new or in the place of the one with its key, whose
// binding is expected, 0 for none. An empty Token leaves the stored credential.
// Its site is the one at c.Web: a connection that moves takes its site along, so
// everything that hangs on the site stays. Whose the account is stays too, but one that
// is nobody's becomes the account of who connects it again. An empty Client leaves the
// site's.
func (s *Store) SaveConnection(ctx context.Context, c *Connection, expected int64) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		was, err := connectionAt(ctx, tx, c.Key)
		if err != nil && !errors.Is(err, ErrNoConnection) {
			return err
		}
		if was.Binding != expected {
			return ErrChangedConnection
		}
		if was.AccountID != 0 && was.AccountID != c.AccountID {
			return ErrOtherAccount
		}
		if c.Site, err = siteOf(ctx, tx, &was, c); err != nil {
			return err
		}
		err = errors.Join(nameApp(ctx, tx, c), tx.QueryRowContext(ctx, `insert into connections(key, site, name, api, home, account, account_id, binding, token, person, shared, revision, created_at)
				values(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, nullif(?9, ''), nullif(?11, 0), ?12, `+anew+`, ?10)
			on conflict(key) do update set site = ?2, name = ?3, api = ?4, home = ?5, account = ?6, account_id = ?7,
				binding = ?8, token = coalesce(nullif(?9, ''), token), person = iif(shared, null, ifnull(person, excluded.person)), revision = `+anew+`
			returning id`,
			c.Key, c.Site, c.Name, c.API, c.Home, c.Account, c.AccountID, c.Binding, c.Token, time.Now().UnixMilli(), c.Person, c.Shared).Scan(&c.ID))
		if err != nil {
			return err
		}
		if was.ID != 0 && was.Person == 0 && !was.Shared {
			err = hush(ctx, tx, was.ID)
		}
		return errors.Join(err, exec(ctx, tx, forgiven, c.ID), saveOwners(ctx, tx, c.Site, c.ID, c.Owners))
	})
}

// ConnectionsIn are the connections of the file that tx reads, which can be a backup.
func ConnectionsIn(ctx context.Context, tx *sqlitestore.Tx) ([]Connection, error) {
	return connections(ctx, tx, `order by c.key`)
}

// TakeConnection puts c, which comes out of a file of settings and has no token, beside those
// there are. Of one with its key it changes the name and the owners, but for one that belongs
// to somebody else than who, and answers what differs where that one is another account or at
// another site.
func TakeConnection(ctx context.Context, tx *sqlitestore.Tx, c *Connection, who int64) (differs string, _ error) {
	was, err := connectionAt(ctx, tx, c.Key)
	switch {
	case errors.Is(err, ErrNoConnection):
	case err != nil:
		return "", err
	case was.Web != c.Web:
		return "web_url", nil
	case was.API != c.API:
		return "api_url", nil
	case was.Kind != c.Kind:
		return "kind", nil
	case was.AccountID != c.AccountID:
		return "account_id", nil
	case was.Person != 0 && was.Person != who:
		return "", nil
	default:
		c.Site = was.Site
		return "", errors.Join(
			exec(ctx, tx, `update connections set name = ?, revision = `+anew+` where id = ?`, c.Name, was.ID),
			exec(ctx, tx, forgiven, was.ID),
			nameApp(ctx, tx, c), saveOwners(ctx, tx, was.Site, was.ID, c.Owners),
		)
	}
	c.Site, err = siteOf(ctx, tx, &was, c)
	if errors.Is(err, ErrOtherSite) {
		return "kind", nil
	}
	if err != nil {
		return "", err
	}
	if err := tx.QueryRowContext(ctx, `insert into connections(key, site, name, api, home, account, account_id, binding, shared, revision, created_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, `+anew+`, ?) returning id`,
		c.Key, c.Site, c.Name, c.API, c.Home, c.Account, c.AccountID, c.Binding, c.Shared, time.Now().UnixMilli()).Scan(&c.ID); err != nil {
		return "", err
	}
	return "", errors.Join(nameApp(ctx, tx, c), saveOwners(ctx, tx, c.Site, c.ID, c.Owners))
}

// nameApp keeps the App that c names for its site.
func nameApp(ctx context.Context, tx *sqlitestore.Tx, c *Connection) error {
	if c.Client == "" {
		return nil
	}
	return exec(ctx, tx, `update sites set client = ? where id = ?`, c.Client, c.Site)
}

// hush has what waits through the connection be no news, since only whose account it is
// has changed.
func hush(ctx context.Context, tx *sqlitestore.Tx, connection int64) error {
	return exec(ctx, tx, `update kept set quiet = 1 where connection = ?`, connection)
}

// siteOf is the site at c.Web, made where it is new. Where was has a site
// already, that one moves to the address.
func siteOf(ctx context.Context, tx *sqlitestore.Tx, was, c *Connection) (id int64, err error) {
	// A site without a connection gives its address up, and keeps its mutes and its
	// part of the action log.
	err = exec(ctx, tx, `update sites set web = web || ' #' || id where web = ?1 and (kind <> ?2 or ?3 <> 0 and id <> ?3)
		and not exists(select 1 from connections where site = sites.id)`, c.Web, c.Kind, was.Site)
	if err != nil {
		return 0, err
	}
	var kind string
	err = tx.QueryRowContext(ctx, `select id, kind from sites where web = ?`, c.Web).Scan(&id, &kind)
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return 0, err
	case err == nil:
		if kind != c.Kind || was.Site != 0 && was.Site != id {
			return 0, ErrOtherSite
		}
		return id, nil
	case was.Site == 0:
		err = tx.QueryRowContext(ctx, `insert into sites(kind, web, created_at, counted_from, client) values(?, ?, ?, ?, '') returning id`,
			c.Kind, c.Web, time.Now().UnixMilli(), RunsFrom(time.Now()).UnixMilli()).Scan(&id)
		return id, err
	case was.Kind != c.Kind:
		return 0, ErrOtherSite
	}
	return was.Site, move(ctx, tx, was.Site, c.Web)
}

// move gives a site another address. What was read there goes, since nobody knows
// that the same repositories have the same numbers here: it is read again. What
// people made stays, and what the statistics counted.
func move(ctx context.Context, tx *sqlitestore.Tx, site int64, web string) error {
	for _, q := range []string{
		`delete from waiting where site = ?1`,
		`delete from items where site = ?1`,
		`delete from repositories where site = ?1`,
		`delete from ended where site = ?1`,
		`delete from queue_places where site = ?1`,
		`delete from workflow_off_since where site = ?1`,
		`delete from reads where connection in (select id from connections where site = ?1)`,
	} {
		if err := exec(ctx, tx, q, site); err != nil {
			return err
		}
	}
	return errors.Join(exec(ctx, tx, `update sites set web = ? where id = ?`, web, site), changed(ctx, tx, readKinds...))
}

// readKinds are the kinds of what a reading brings.
var readKinds = []string{ChangedRepositories, ChangedPulls, ChangedIssues, ChangedRuns, ChangedWorkflows, ChangedFindings, ChangedWaiting, ChangedQueues}

func saveOwners(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, owners []string) error {
	former, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (o string, err error) {
		err = r.Scan(&o)
		return o, err
	}, `select owner from connection_owners where connection = ?`, connection)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `delete from connection_owners where connection = ?`, connection); err != nil {
		return err
	}
	for _, o := range owners {
		if err := exec(ctx, tx, `insert into connection_owners(connection, owner) values(?, ?)`, connection, o); err != nil {
			return err
		}
	}
	former = slices.DeleteFunc(former, func(was string) bool {
		return slices.ContainsFunc(owners, func(o string) bool { return strings.EqualFold(o, was) })
	})
	return errors.Join(unname(ctx, tx, site, connection, former), changed(ctx, tx, ChangedConnections))
}

// unname takes away at once what the owners that a connection names no more had brought:
// from now on it is not for everybody, whether the site can be read or not.
func unname(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, former []string) error {
	if len(former) == 0 {
		return nil
	}
	repos, err := repositories(ctx, tx, connection)
	if err != nil {
		return err
	}
	for _, o := range former {
		err = errors.Join(
			dropReads(ctx, tx, connection, RepositoriesOf(o), OwnersList(forge.KindPullRequest, o), OwnersList(forge.KindIssue, o)),
			// What is somebody's own there by now, also by another account, is no news.
			exec(ctx, tx, `update kept set quiet = 1 where item in (select item from kept where connection = ? and lower(owner) = lower(?) and listed = 1)`, connection, o),
			exec(ctx, tx, `delete from kept where connection = ? and lower(owner) = lower(?) and opened + assigned + review = 0`, connection, o),
			exec(ctx, tx, `update kept set listed = 0 where connection = ? and lower(owner) = lower(?) and listed = 1`, connection, o),
		)
		for i := range repos {
			if err == nil && strings.EqualFold(repos[i].Owner, o) {
				err = dropRepository(ctx, tx, site, connection, &repos[i])
			}
		}
		if err != nil {
			return err
		}
	}
	return errors.Join(dropOrphans(ctx, tx, site), changed(ctx, tx, readKinds...))
}

func dropOrphans(ctx context.Context, tx *sqlitestore.Tx, site int64) error {
	for _, q := range orphans {
		if err := exec(ctx, tx, q, site); err != nil {
			return err
		}
	}
	return nil
}

// ChangeConnection gives the connection with the key of to its name, its owners and
// whose it is, where it is still at the revision of to. What waits only because the
// account is somebody else's by now is no news.
func (s *Store) ChangeConnection(ctx context.Context, to *Connection) (c Connection, _ error) {
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		was, err := connectionAt(ctx, tx, to.Key)
		if err != nil {
			return err
		}
		if was.Revision != to.Revision {
			return ErrChangedConnection
		}
		err = errors.Join(
			exec(ctx, tx, `update connections set name = ?, person = nullif(?, 0), shared = ?, revision = `+anew+` where id = ?`, to.Name, to.Person, to.Shared, was.ID),
			saveOwners(ctx, tx, was.Site, was.ID, to.Owners),
		)
		if was.Person != to.Person || was.Shared != to.Shared {
			err = errors.Join(err, hush(ctx, tx, was.ID))
		}
		if err != nil {
			return err
		}
		c, err = connectionAt(ctx, tx, to.Key)
		return err
	})
	return c, err
}

func exec(ctx context.Context, tx *sqlitestore.Tx, query string, args ...any) error {
	_, err := tx.ExecContext(ctx, query, args...)
	return err
}

// Sealed counts what db holds that only the key file opens.
func Sealed(ctx context.Context, db *sqlitestore.DB) (n int, err error) {
	err = db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		n, err = settings.Sealed(ctx, tx, "connections.token")
		return err
	})
	return n, err
}

// SaveToken puts token in the place of the stored one, where the connection
// with key still has binding, and reports whether it did.
func (s *Store) SaveToken(ctx context.Context, key string, binding int64, token string) (saved bool, _ error) {
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		res, err := tx.ExecContext(ctx, `update connections set token = ? where key = ? and binding = ?`, token, key, binding)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		saved = n > 0
		return err
	})
	return saved && err == nil, err
}

// What nobody has read any more at the site ?1, and what waits for everybody although only
// some see it by now.
var orphans = []string{
	`delete from items where site = ?1 and not exists(select 1 from kept where item = items.id)`,
	`delete from repositories where site = ?1 and not exists(select 1 from repository_owners o where o.site = ?1 and o.number = repositories.number)`,
	`delete from workflow_off_since where site = ?1 and not exists(select 1 from repositories r where r.site = ?1 and r.number = workflow_off_since.repository)`,
	`delete from waiting where site = ?1 and item is null and not exists(select 1 from repositories r where r.site = ?1 and r.number = waiting.repository)`,
	`delete from waiting where site = ?1 and item is not null and person is null
		and not exists(select 1 from kept k join connections c on c.id = k.connection where k.item = waiting.item and (k.listed = 1 or c.shared = 1))`,
	unasked,
}

// unasked ends what waits at the site ?1 for an account that is gone, or that no longer reads
// the item. Whoever is asked still has it back with the account, muted as it was: only what a
// site says ends a mute.
const unasked = `delete from waiting where site = ?1 and item is not null
	and not exists(select 1 from kept k join connections c on c.id = k.connection where k.item = waiting.item and iif(waiting.person is null, c.shared = 1, c.person = waiting.person)
		and case reason when 'review_requested' then k.review when 'assigned' then k.assigned when 'changes_requested' then k.opened else 1 end)
	and (person is not null or reason in ('review_requested', 'assigned', 'changes_requested'))`

// RemoveConnection ends the connection with key, whose binding is expected, and
// everything read for it alone, and returns what it was. Mutes stay with the
// site. One that is gone is no error.
func (s *Store) RemoveConnection(ctx context.Context, key string, expected int64) (was Connection, _ error) {
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		was, err = connectionAt(ctx, tx, key)
		if err != nil {
			return err
		}
		if was.Binding != expected {
			return ErrChangedConnection
		}
		return endConnection(ctx, tx, &was)
	})
	if errors.Is(err, ErrNoConnection) {
		return Connection{}, nil
	}
	return was, err
}

func endConnection(ctx context.Context, tx *sqlitestore.Tx, c *Connection) error {
	if err := exec(ctx, tx, `delete from connections where id = ?`, c.ID); err != nil {
		return err
	}
	return errors.Join(dropOrphans(ctx, tx, c.Site), changed(ctx, tx, ChangedConnections), changed(ctx, tx, readKinds...))
}
