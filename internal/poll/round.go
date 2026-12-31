package poll

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
)

// maxAsked is how many missing items one round asks for.
const maxAsked = 50

// Modules are what a site has beside items and runs.
type Modules struct {
	// Workflows is nil where the site has no workflow definitions.
	Workflows WorkflowSource
	// Findings is nil where nobody wants to know of them.
	Findings FindingSource
	// Queues is nil where the site has none.
	Queues QueueSource
}

// Connection is one connection to a site and where its rows stand.
type Connection struct {
	Reader *sites.Reader
	Store  *keep.Store
	Modules
	// Unread reports a repository nobody wants to read, and NoFindings one whose findings
	// of a kind nobody wants to. Nil reads all.
	Unread     func(r *forge.Repo) bool
	NoFindings func(r *forge.Repo, kind forge.FindingKind) bool
	// Branches are those that count beside a repository's default one. Nil is none.
	Branches func(path string) []string
	// Owners are those whose items are all the person's.
	Owners []string
	Site   int64
	ID     int64
}

var featureOf = map[forge.FindingKind]forge.Feature{forge.FindingCode: forge.FeatureCode, forge.FindingDependency: forge.FeatureDependency, forge.FindingSecret: forge.FeatureSecret}

// offers are what c's site has, its modules included.
func (c *Connection) offers() map[forge.Feature]forge.Offer {
	all := c.Reader.Offers()
	has := func(f forge.Feature, yes bool) {
		all[f] = forge.Offer{Has: forge.No}
		if yes {
			all[f] = forge.Offer{Has: forge.Yes}
		}
	}
	has(forge.FeatureWorkflows, c.Workflows != nil)
	has(forge.FeatureQueue, c.Queues != nil)
	if c.Queues != nil {
		all[forge.FeatureQueue] = forge.Offer{Has: forge.Yes, Unproven: true}
	}
	var kinds []forge.FindingKind
	if c.Findings != nil {
		kinds = c.Findings.Kinds(c.Reader.Client())
	}
	for kind, f := range featureOf {
		has(f, slices.Contains(kinds, kind))
	}
	return all
}

// Told is what one round changed.
type Told struct {
	// Cut names each list that was not read whole, and why.
	Cut map[string]string
	// Empty are the owners that have no repository, as far as the account sees.
	Empty []string
	// Whole is how many lists were read to their end.
	Whole int
	Wrote int
	Left  int
	Asked int
	// Runs is how many runs were new or told something new, RunsAsked how
	// many were asked for by their number.
	Runs      int64
	RunsAsked int
	// Findings is how many findings were new or told something new, Resolved
	// how many ended.
	Findings int
	Resolved int
}

// in reports a repository among repos by its address.
func in(repos []forge.Repo) func(ref string) bool {
	refs := map[string]bool{}
	for i := range repos {
		refs[repos[i].Ref] = true
	}
	return func(ref string) bool { return refs[ref] }
}

// ours reports an item of a repository of one of c's owners: one of repos, or one
// whose owner's repositories were never read whole, so that nobody knows.
func (c *Connection) ours(repos []forge.Repo, reads map[string]keep.Read) func(it *forge.Item) bool {
	held := in(repos)
	return func(it *forge.Item) bool {
		return held(it.RepoRef) || slices.Contains(c.Owners, it.Owner) && reads[keep.RepositoriesOf(it.Owner)].FirstWhole.IsZero()
	}
}

// missed is how many lists whose names begin with of were not read whole and can
// be with another try: a site that has none, will not show them, or cannot prove
// that they are whole has answered.
func (t *Told) missed(of string) (n int) {
	for name, why := range t.Cut {
		if strings.HasPrefix(name, of) && isMissed(why) {
			n++
		}
	}
	return n
}

func isMissed(why string) bool { return why != sites.NotProven && !slices.Contains(refusals, why) }

// mostNamed is how many of the lists that were cut a line in the log names.
const mostNamed = 10

// which names the first of the lists that [Told.missed] counts at a site of kind, each
// with why.
func (t *Told) which(kind string) []string {
	var all []string
	for name, why := range t.Cut {
		if isMissed(why) {
			all = append(all, readable(name, kind)+": "+why)
		}
	}
	slices.Sort(all)
	return all[:min(len(all), mostNamed)]
}

// readable is the name of a list with the path of its repository, where it is the
// list of one.
func readable(list, kind string) string {
	at := strings.LastIndexByte(list, ' ') + 1
	for _, f := range []forgeapi.Family{forgeapi.FamilyGitHub, forgeapi.FamilyGitLab, forgeapi.FamilyGitea} {
		if ref, err := forgeapi.DecodeRepoRef(list[at:], f); err == nil && f.String() == kind {
			return list[:at] + ref.DisplayPath
		}
	}
	return list
}

func (t *Told) cut(list, why string) {
	if t.Cut == nil {
		t.Cut = map[string]string{}
	}
	t.Cut[list] = why
}

// Repositories reads what each owner has, and ends those that are gone.
func (c *Connection) Repositories(ctx context.Context, told *Told) error {
	lists := c.Reader.Repositories(ctx, c.Owners)
	for i := range lists {
		if lists[i].Whole() && len(lists[i].Rows) == 0 {
			told.Empty = append(told.Empty, lists[i].Of)
		}
		for j := range lists[i].Rows {
			c.choose(&lists[i].Rows[j])
		}
		if err := c.Store.SaveRepositories(ctx, c.Site, c.ID, lists[i].Of, lists[i].Asked, lists[i].Rows); err != nil {
			return err
		}
	}
	known, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	gone, former := c.gone(ctx, known, lists)
	if err := c.Store.DropRepositories(ctx, c.Site, c.ID, gone, former); err != nil {
		return err
	}
	for i := range lists {
		if err := c.read(ctx, told, keep.RepositoriesOf(lists[i].Of), lists[i].Asked, lists[i].Whole(), lists[i].Cut); err != nil {
			return err
		}
	}
	return nil
}

// choose puts into r what the person chose for it.
func (c *Connection) choose(r *forge.Repo) {
	r.LeftOut = c.Unread != nil && c.Unread(r)
	if c.Branches != nil {
		r.Branches = strings.Join(c.Branches(r.Path), "\n")
	}
}

// gone are the known repositories that lists, one of each owner, no longer
// hold, and the owners that are none of ours any more. One that its own owner's
// list lacks may stand in another's that was cut: then the site is asked whose
// it is now.
func (c *Connection) gone(ctx context.Context, known []forge.Repo, lists []sites.List[forge.Repo]) (gone []forge.Repo, former []string) {
	held, whole := map[int64]bool{}, map[string]bool{}
	for i := range lists {
		whole[lists[i].Of] = lists[i].Whole()
		for j := range lists[i].Rows {
			held[lists[i].Rows[j].ForgeID] = true
		}
	}
	ask := slices.ContainsFunc(lists, func(l sites.List[forge.Repo]) bool { return !l.Whole() })
	missing := slices.DeleteFunc(inAnyOrder(known), func(r forge.Repo) bool {
		its, ours := whole[r.Owner]
		if !ours && !slices.Contains(former, r.Owner) {
			former = append(former, r.Owner)
		}
		return held[r.ForgeID] || ours && !its
	})
	if !ask {
		return missing, former
	}
	for _, r := range missing[:min(len(missing), maxAsked)] {
		if !c.mayHold(ctx, r.ForgeID) {
			gone = append(gone, r)
		}
	}
	return gone, former
}

// mayHold reports a repository that stands with one of the owners now, or of
// which the site did not say where.
func (c *Connection) mayHold(ctx context.Context, id int64) bool {
	path, err := c.Reader.PathOf(ctx, id)
	return err != nil || slices.ContainsFunc(c.Owners, func(o string) bool {
		return strings.HasPrefix(strings.ToLower(path), strings.ToLower(o)+"/")
	})
}

// Items reads the open items and saves what changed, then asks for those that
// no list holds any more.
func (c *Connection) Items(ctx context.Context, told *Told) error {
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	lists, large := c.pastTheWindow(ctx, repos, c.lists(ctx, repos, nil))
	known, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return err
	}
	leave := leaveUnread(repos, known, lists)
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	ours := c.ours(repos, reads)
	compared := Compare(known, lists, ours)
	quiet(compared.Write, known, lists, reads)
	if failed := c.save(ctx, told, known, compared.Write, leave); failed != nil {
		return failed
	}
	overlooked, err := c.ask(ctx, told, known, compared.Ask, c.outdated(known, lists, compared.Write), repos, ours)
	if err != nil {
		return err
	}
	if err := c.readLists(ctx, told, lists, overlooked); err != nil {
		return err
	}
	for i := range large {
		// Its own list is only read for changes, so those move its time on.
		if l := &large[i]; reads[name(l)].Since.IsZero() {
			if err := c.read(ctx, told, name(l), l.Asked, false, ""); err != nil {
				return err
			}
			lists = append(lists, *l)
		}
	}
	return c.moveOn(ctx, lists)
}

// lists reads the open items, or with a time in since what changed of them.
func (c *Connection) lists(ctx context.Context, repos []forge.Repo, since sites.Since) []sites.ItemList {
	lists := c.Reader.Items(ctx, c.Owners, since)
	if c.Reader.NeedsPullRequests() {
		lists = append(lists, c.Reader.InRepositories(ctx, forge.KindPullRequest, withPulls(repos, lists), since)...)
	}
	return lists
}

// pastTheWindow reads the items of an owner who has more than one list answers
// repository by repository, in place of the owner's list. Of that it answers
// what is left to say: how new its newest item is.
func (c *Connection) pastTheWindow(ctx context.Context, repos []forge.Repo, lists []sites.ItemList) (all, large []sites.ItemList) {
	for i := range lists {
		l := lists[i]
		if !l.For.Owner || l.Repo != "" || l.Cut != sites.ResultWindow && l.Cut != sites.TooManyRows {
			all = append(all, l)
			continue
		}
		// Where the long lists tell too little, they are read already.
		if l.Kind != forge.KindPullRequest || !c.Reader.NeedsPullRequests() {
			theirs := slices.DeleteFunc(slices.Clone(repos), func(r forge.Repo) bool { return r.Unread() || r.Owner != l.Of })
			all = append(all, c.Reader.InRepositories(ctx, l.Kind, theirs, nil)...)
		}
		large = append(large, sites.ItemList{Kind: l.Kind, For: l.For, Of: l.Of, Asked: l.Asked, Newest: l.Newest})
	}
	return all, large
}

func (c *Connection) readLists(ctx context.Context, told *Told, lists []sites.ItemList, overlooked []forge.Item) error {
	for i := range lists {
		l := &lists[i]
		cut := l.Cut
		if l.Whole() && slices.ContainsFunc(overlooked, func(it forge.Item) bool { return tells(l, &it) }) {
			cut = cutOverlooked
		}
		if err := c.read(ctx, told, name(l), l.Asked, l.Whole(), cut); err != nil {
			return err
		}
	}
	return nil
}

// cutOverlooked is why a list read whole is none: the site's search lost an
// item that is open and belongs to it.
const cutOverlooked = "overlooked"

// save writes what lists told, here and in known.
func (c *Connection) save(ctx context.Context, told *Told, known map[forge.Address]*forge.Held, write []forge.Held, leave []keep.Ended) error {
	if err := c.Store.SaveItems(ctx, c.Site, c.ID, write, leave); err != nil {
		return err
	}
	told.Wrote += len(write)
	told.Left += len(leave)
	for i := range write {
		known[write[i].Item.Address()] = &write[i]
	}
	for i := range leave {
		delete(known, leave[i].Address)
	}
	return nil
}

// ask asks for known items by their number, at most [maxAsked]: those missing
// from the lists that should hold them, and the outdated ones. It answers the
// missing ones that are open after all.
func (c *Connection) ask(ctx context.Context, told *Told, known map[forge.Address]*forge.Held, missing, outdated []forge.Address, repos []forge.Repo, ours func(it *forge.Item) bool) ([]forge.Item, error) {
	byRef, lacks := map[string]forge.Repo{}, map[forge.Address]bool{}
	for i := range repos {
		byRef[repos[i].Ref] = repos[i]
	}
	for _, k := range missing {
		lacks[k] = true
	}
	for _, k := range outdated {
		if !lacks[k] {
			missing = append(missing, k)
		}
	}
	asks := make([]sites.ItemAsk, 0, min(len(missing), maxAsked))
	for _, k := range inAnyOrder(missing) {
		if len(asks) == maxAsked {
			break
		}
		repo, ok := byRef[k.Repo]
		if !ok {
			repo = forge.Repo{Ref: k.Repo, Path: known[k].Item.Repo}
		}
		asks = append(asks, sites.ItemAsk{Kind: k.Kind, Repo: repo, Number: k.Number})
	}
	if len(asks) == 0 {
		return nil, nil
	}
	told.Asked += len(asks)
	answers := slices.DeleteFunc(c.Reader.Ask(ctx, asks), func(a sites.Answer) bool {
		if a.Fate != sites.FateUnread {
			return false
		}
		told.cut("items by their number", a.Reason)
		// Only a missing item is in doubt, and only where the site was asked.
		return a.Reason == sites.HalfUsed || !lacks[forge.Address{Repo: a.Ask.Repo.Ref, Kind: a.Ask.Kind, Number: a.Ask.Number}]
	})
	settled := Settle(known, answers, ours)
	told.Wrote += len(settled.Write)
	told.Left += len(settled.Leave)
	overlooked := slices.DeleteFunc(settled.Overlooked, func(it forge.Item) bool { return !lacks[it.Address()] })
	return overlooked, c.Store.SaveItems(ctx, c.Site, c.ID, settled.Write, settled.Leave)
}

func (c *Connection) read(ctx context.Context, told *Told, list string, asked time.Time, whole bool, cut string) error {
	if cut != "" {
		told.cut(list, cut)
	}
	if whole {
		told.Whole++
	}
	return c.Store.SaveRead(ctx, c.ID, list, asked, whole, cut)
}
