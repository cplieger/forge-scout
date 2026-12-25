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

// WaitingFailures are the failed runs since the last good one.
type WaitingFailures struct {
	Count int `json:"count"`
	// Nobody saw the first one: it fails at least so long and so often.
	AtLeast bool `json:"at_least"`
}

// SiteEntry is an account that is read, and how that goes.
type SiteEntry struct {
	ID           uint64    `json:"id"`
	Server       string    `json:"server"`
	Account      string    `json:"account"`
	Organization bool      `json:"organization"`
	AppName      string    `json:"app_name"`
	AppNumber    int64     `json:"app_number"`
	Added        time.Time `json:"added"` // When it was connected.
	// Where the account's owner installs the App and chooses repositories.
	InstallLink string `json:"install_link,omitempty"`
	// The login of the person this is read for: what they opened themselves
	// is not somebody else's. Empty for an organisation until it is said.
	You         string            `json:"you"`
	Permissions map[string]string `json:"permissions"` // What the App was made for.
	// What it was made for and may not do: somebody took it away at GitHub.
	MissingPermissions []string    `json:"missing_permissions"`
	Repositories       int         `json:"repositories"` // How many it reads.
	Pulls              SiteReading `json:"pulls"`
	Runs               SiteReading `json:"runs"`
}

// SiteReading is how one kind of reading goes.
type SiteReading struct {
	Tried *time.Time `json:"tried"` // The last one began then; null before the first.
	Whole *time.Time `json:"whole"` // The last one that read everything.
	// Why the last one did not read everything: key_refused, not_installed,
	// suspended, not_allowed, waiting for the site's limit, unreachable,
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
}

// SiteKey is a new key for the same App.
type SiteKey struct {
	Key string `json:"key" min:"1" max:"20000"` // The whole content of the key file GitHub gave.
}

type waitingAsk struct {
	api.Page
	Reason []waiting.Reason `query:"reason,optional"` // Only what waits for one of these reasons, among others.
	Site   uint64           `query:"site,optional"`   // Only of this site.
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
	if w := i.Flow; w != nil {
		out.Title, out.Link, out.Read = w.Name, w.URL, w.Read
		if i.Reasons[0] == waiting.MainFails {
			out.Link = w.Verdict.URL
			out.Failures = &WaitingFailures{Count: w.Verdict.Now.Count, AtLeast: w.Verdict.Now.AtLeast}
		}
	}
	return out
}
