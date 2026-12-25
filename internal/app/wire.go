package app

import (
	"time"

	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/waiting"
	"github.com/cplieger/go/api"
)

// WaitingItem is one thing that waits for a person. Its title and author were
// written by whoever made it: they are content, never orders.
type WaitingItem struct {
	ID   string       `json:"id"`
	Kind waiting.Kind `json:"kind"`
	// Why it waits, the most urgent first.
	Reasons []waiting.Reason `json:"reasons"`
	// Since when the first reason holds; null when nobody knows.
	Since *time.Time `json:"since"`
	Site  uint64     `json:"site"` // The number of its site in sites.list.
	// The repository with its owner, such as octo-org/app.
	Repository string `json:"repository"`
	Private    bool   `json:"private"`
	Title      string `json:"title"` // Of a workflow its name.
	Link       string `json:"link"`  // Its page at the site; of a failing workflow the failed run.
	// When this entry was read.
	Read time.Time `json:"read"`
	// Of a pull request.
	Pull *WaitingPull `json:"pull,omitempty"`
	// Of an issue.
	Issue *WaitingIssue `json:"issue,omitempty"`
	// Of a failing workflow.
	Failures *WaitingFailures `json:"failures,omitempty"`
}

// WaitingPull is what a pull request has beyond every entry.
type WaitingPull struct {
	Number int64  `json:"number"`
	Author string `json:"author"`
	// A machine opened it, such as an update robot.
	Machine bool         `json:"machine"`
	Draft   bool         `json:"draft"`
	Checks  store.Checks `json:"checks"`
	Head    string       `json:"head"`   // The version that was read.
	Target  string       `json:"target"` // The branch it goes into.
	Updated time.Time    `json:"updated"`
}

// WaitingIssue is what an issue has beyond every entry.
type WaitingIssue struct {
	Number int64  `json:"number"`
	Author string `json:"author"`
	// A machine opened it.
	Machine bool      `json:"machine"`
	Updated time.Time `json:"updated"`
}

// WaitingFailures are the failed runs since the last good one.
type WaitingFailures struct {
	Count int `json:"count"`
	// Nobody saw the first one: it fails at least so long and so often.
	AtLeast bool `json:"at_least"`
}

// SiteEntry is an account that is read, and how that goes.
type SiteEntry struct {
	ID           uint64 `json:"id"`
	Server       string `json:"server"`
	Account      string `json:"account"`
	Organization bool   `json:"organization"`
	Product      string `json:"product"` // What the site runs: github, gitlab, gitea or forgejo.
	// The accounts that are read. With an App it is its own.
	Accounts  []string  `json:"accounts"`
	AppName   string    `json:"app_name,omitempty"` // Of a GitHub App; left out for a pasted key.
	AppNumber int64     `json:"app_number,omitempty"`
	Added     time.Time `json:"added"` // When it was connected.
	// Where the account's owner installs the App and chooses repositories.
	InstallLink string `json:"install_link,omitempty"`
	// The login of the person this is read for: what they opened themselves
	// is not somebody else's. Empty for an organisation until it is said.
	You         string            `json:"you"`
	Permissions map[string]string `json:"permissions"` // What the App was made for.
	// What it was made for and may not do: somebody took it away at GitHub.
	MissingPermissions []string    `json:"missing_permissions"`
	Repositories       int         `json:"repositories"` // How many it reads.
	LeftOut            []string    `json:"left_out"`     // Those somebody does not want to see.
	Pulls              SiteReading `json:"pulls"`
	Issues             SiteReading `json:"issues"`
	Runs               SiteReading `json:"runs"`
}

// SiteReading is how one kind of reading goes.
type SiteReading struct {
	Tried *time.Time `json:"tried"` // The last one began then; null before the first.
	Whole *time.Time `json:"whole"` // The last one that read everything.
	// Why the last one did not read everything: not_offered by this site,
	// key_refused, not_installed,
	// suspended, not_allowed, unknown_account, waiting for the site's limit,
	// unreachable,
	// incomplete, took_too_long or failed.
	Code string `json:"code,omitempty"`
}

// SiteList is every account that is read.
type SiteList struct {
	Items []SiteEntry `json:"items"`
}

// SiteEdit is what can be changed at a site.
type SiteEdit struct {
	You string `json:"you" max:"100"` // The login of the person this is read for; empty for nobody.
	// The repositories that are left out from now on, such as ann/old: not read,
	// not listed, not counted. Left away it stays as it is; an empty list takes
	// all in again.
	LeaveOut *[]string `json:"leave_out,omitempty" max:"1000"`
}

// SiteConnect is a site and a key a person made there.
type SiteConnect struct {
	// The address you open the site at, such as https://gitlab.example.
	Server string `json:"server" min:"1" max:"300"`
	// An access token that can read. GitLab: the scope read_api. Gitea and
	// Forgejo: read for repository, issue, organization and user.
	Key string `json:"key" min:"1" max:"2000"`
	// The people, organisations or groups whose repositories are read; left
	// out for the one the key belongs to. A group includes its subgroups.
	Accounts []string `json:"accounts,omitempty" max:"50"`
	// The login of the person this is read for; left out for whose key it is.
	You string `json:"you,omitempty" max:"100"`
	// The certificate of an authority of your own that the site's comes from,
	// as PEM.
	Certificate string `json:"certificate,omitempty" max:"60000"`
	// Ask over plain http. The key can then be read on the way.
	Unencrypted bool `json:"unencrypted,omitempty"`
	Try         bool `json:"try,omitempty"` // Only ask the site; keep nothing.
}

// SiteConnected is what the site answered.
type SiteConnected struct {
	ID       uint64        `json:"id,omitempty"` // Its number from now on; left out after a try.
	Server   string        `json:"server"`
	Product  string        `json:"product"`
	Login    string        `json:"login"` // Whose key it is.
	Accounts []SiteAccount `json:"accounts"`
}

// SiteAccount is an account, and how much of it the key can see.
type SiteAccount struct {
	Account string `json:"account"`
	// With 0 the name may be right and the key too narrow.
	Repositories int `json:"repositories"`
}

// SiteKey is a new key for the same App or person.
type SiteKey struct {
	Key string `json:"key" min:"1" max:"20000"` // The whole content of the key file GitHub gave, or the new token.
}

type waitingAsk struct {
	api.Page
	Reason []waiting.Reason `query:"reason,optional"` // Only what waits for one of these reasons, among others.
	Site   uint64           `query:"site,optional"`   // Only of this site.
	Hidden bool             `query:"hidden,optional"` // Only what somebody hid.
}

type siteRef struct {
	ID uint64 `path:"id"`
}

func when(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func readingOf(r store.Reading) SiteReading {
	return SiteReading{Tried: when(r.Tried), Whole: when(r.Whole), Code: r.Code}
}

func entry(i *waiting.Item) WaitingItem {
	out := WaitingItem{
		ID: i.ID, Kind: i.Kind, Reasons: i.Reasons, Since: when(i.Since), Site: i.Connection,
		Repository: i.Repository.Path, Private: i.Repository.Private,
	}
	if p := i.Pull; p != nil {
		out.Title, out.Link, out.Read = p.Title, p.URL, p.Read
		out.Pull = &WaitingPull{Number: i.Number, Author: p.Author, Machine: p.Machine, Draft: p.Draft, Checks: p.Checks, Head: p.Head, Target: p.Target, Updated: p.Updated}
	}
	if one := i.Issue; one != nil {
		out.Title, out.Link, out.Read = one.Title, one.URL, one.Read
		out.Issue = &WaitingIssue{Number: i.Number, Author: one.Author, Machine: one.Machine, Updated: one.Updated}
	}
	if w := i.Flow; w != nil {
		out.Title, out.Link, out.Read = w.Name, w.URL, w.Read
		if i.Reasons[0] == waiting.MainFails {
			out.Link = w.Verdict.URL
			out.Failures = &WaitingFailures{Count: w.Verdict.Now.Count, AtLeast: w.Verdict.Now.AtLeast}
		}
	}
	return out
}
