package accounts

import (
	"github.com/cplieger/access"
	"github.com/cplieger/access/account"
)

// The rights only forge-scout has. The others are access's.
const (
	RightTriage = "triage"
	RightMerge  = "merge"
)

// Rights is what a person and an API key may do, in the order a form shows it.
func Rights() []account.Right {
	return []account.Right{
		{Name: access.RightView, Allows: "See what waits for you: pull requests, issues, workflows and security findings."},
		{Name: RightTriage, Label: "Close, label and run again", Allows: "Close and reopen pull requests and issues, change their labels, run failed work again, switch a workflow on, and mute what waits."},
		{Name: RightMerge, Label: "Merge", Allows: "Merge pull requests, or have them merged once their checks pass."},
		{Name: access.RightSettings, Allows: "How often your sites are read, what is left out, and backups."},
		{Name: access.RightConnections, Allows: "The sites forge-scout reads, and the accounts it reads and acts as there."},
		{Name: access.RightUsers},
		{Name: access.RightAPIKeys},
	}
}
