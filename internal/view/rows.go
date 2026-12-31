package view

import (
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/httpwire"
)

// ID names a row: its site's number, its repository's and its own.
type ID string

// Bytes bounds an ID.
func (ID) Bytes() (lo, hi int) { return 1, 400 }

// Texts are several texts.
type Texts []Text

// Count bounds the list.
func (Texts) Count() (lo, hi int) { return 0, 1000 }

// unknown is what a site did not say.
const unknown = "unknown"

// Known is an answer a site may not have given.
type Known string

// Values lists the answers.
func (Known) Values() []string { return []string{"yes", "no", unknown} }

// KnownOf is how k is told.
func KnownOf(k forge.Known) Known {
	switch k {
	case forge.Yes:
		return "yes"
	case forge.No:
		return "no"
	}
	return unknown
}

// Result is how checks or a run ended, or that they have not.
type Result string

// Values lists the results.
func (Result) Values() []string {
	return []string{
		string(forge.VerdictPassing), string(forge.VerdictFailing), string(forge.VerdictPending), string(forge.VerdictNone), string(forge.VerdictUnreadable), string(forge.VerdictNeutral),
		string(forge.VerdictCancelled), string(forge.VerdictSkipped), unknown,
	}
}

// Bytes bounds a Result.
func (Result) Bytes() (lo, hi int) { return 1, 40 }

// Results are several.
type Results []Result

// Count bounds the list.
func (Results) Count() (lo, hi int) { return 0, 20 }

// ResultOf is how v is told.
func ResultOf(v forge.Verdict) Result {
	if v == forge.VerdictUnknown {
		return unknown
	}
	return Result(v)
}

// Kept says why an item is listed.
type Kept struct {
	Owner           bool `json:"owner"`
	Opened          bool `json:"opened"`
	Assigned        bool `json:"assigned"`
	ReviewRequested bool `json:"review_requested"`
}

// Item is what a pull request and an issue have in common.
type Item struct {
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
	// NotSeenSince is from when on the site does not show the item, although
	// nothing says that it ended.
	NotSeenSince *time.Time `json:"not_seen_since,omitempty"`
	ID           ID         `json:"id"`
	Site         Text       `json:"site"`
	Repository   Text       `json:"repository"`
	Title        Text       `json:"title"`
	URL          Text       `json:"url"`
	Author       Text       `json:"author"`
	Robot        Known      `json:"robot"`
	Labels       Texts      `json:"labels"`
	// Reasons are those it waits for, muted ones among them.
	Reasons  Reasons `json:"reasons"`
	Number   Number  `json:"number"`
	Comments Number  `json:"comments"`
	Kept     Kept    `json:"kept"`
	// LeftOut says that a rule of the settings leaves it out.
	LeftOut bool `json:"left_out,omitempty"`
	// LeftOutBy is the number of that rule in the settings, counted from 1.
	LeftOutBy Number `json:"left_out_by,omitempty"`
}

// Issue is an open issue.
type Issue struct {
	// Offers is what the caller can do with it now, or why not.
	Offers httpwire.Offers[IssueOffers] `json:"offers,omitzero"`
	Item
}

// Pull is an open pull request.
type Pull struct {
	// Offers is what the caller can do with it now, or why not.
	Offers           httpwire.Offers[PullOffers] `json:"offers,omitzero"`
	Head             Text                        `json:"head"`
	Target           Text                        `json:"target"`
	Checks           Result                      `json:"checks"`
	Mergeable        Known                       `json:"mergeable"`
	ChangesRequested Known                       `json:"changes_requested"`
	// ByQueue says that a merge queue or a train merges it, and Queued that it stands in
	// one: Queue says where.
	ByQueue Known       `json:"by_queue"`
	Queued  Known       `json:"queued"`
	Queue   *QueuePlace `json:"queue,omitempty"`
	// LeftQueueAt is when it was put out of its queue with the commit it has now.
	LeftQueueAt *time.Time `json:"left_queue_at,omitempty"`
	Item
	Draft bool `json:"draft"`
}

// The names of a row's title and of its repository.
const (
	fieldTitle      = "title"
	fieldRepository = "repository"
)

// Sort is the order of a list of items: a name goes up, and down with - before it.
type Sort string

// Values lists the orders, the one a list has by itself first.
func (Sort) Values() []string {
	return httpwire.Orders("-updated", "-created", fieldTitle, fieldRepository)
}

// Bytes bounds a Sort.
func (Sort) Bytes() (lo, hi int) { return 1, 40 }

// Of are the conditions every list has: whose repository, which one, and words to
// find.
type Of struct {
	Q httpwire.Search `json:"q,omitempty"`
	// Owner is the beginning of a repository's path.
	Owner      Text `json:"owner,omitempty"`
	Repository Text `json:"repository,omitempty"`
}

func (o *Of) covers(repository Text, in ...Text) bool {
	fields := append(make([]string, 0, len(in)+1), string(repository))
	for _, t := range in {
		fields = append(fields, string(t))
	}
	return (o.Repository == "" || same(o.Repository, repository)) && below(repository, o.Owner) && o.Q.Finds(fields...)
}

// ItemQuery chooses among issues. Of a repeated condition any has to hold, but an
// item has to have every label.
type ItemQuery struct {
	Of
	Author Text    `json:"author,omitempty"`
	Label  Texts   `json:"label,omitempty"`
	Reason Reasons `json:"reason,omitempty"`
	Sort   Sort    `json:"sort,omitempty"`
	// LeftOut chooses what a rule leaves out in place of what it does not.
	LeftOut bool `json:"left_out,omitempty"`
	httpwire.AskOffers
	httpwire.Page
}

// PullQuery chooses among pull requests, as ItemQuery does.
type PullQuery struct {
	Draft *bool `json:"draft,omitempty"`
	// Queued chooses those in a merge queue, or those in none.
	Queued *bool   `json:"queued,omitempty"`
	Check  Results `json:"checks,omitempty"`
	ItemQuery
}

// Run is a run of a workflow.
type Run struct {
	CreatedAt *time.Time `json:"created_at"`
	// StartedAt is the start of its latest attempt.
	StartedAt  *time.Time `json:"started_at"`
	ID         ID         `json:"id"`
	Site       Text       `json:"site"`
	Repository Text       `json:"repository"`
	Workflow   Text       `json:"workflow"`
	Name       Text       `json:"name"`
	Branch     Text       `json:"branch"`
	Head       Text       `json:"head"`
	URL        Text       `json:"url"`
	Result     Result     `json:"result"`
	StartedBy  Trigger    `json:"started_by"`
	// Waiting says that it goes on only after a person did something.
	Waiting bool `json:"waiting"`
	// Repaired says that it failed and then passed when it ran again.
	Repaired bool `json:"repaired"`
	// Number is its place in the repository's own counting, as its site shows it.
	Number Number `json:"number,omitempty"`
	// TookMS is how long its latest attempt ran, where the site says so.
	TookMS Number `json:"took_ms,omitempty"`
	// Offers is what the caller can do with it now, or why not.
	Offers httpwire.Offers[RunOffers] `json:"offers,omitzero"`
}

// Trigger is what started a run.
type Trigger string

// Values lists the triggers.
func (Trigger) Values() []string {
	return []string{
		string(forge.TriggerPush), string(forge.TriggerPullRequest), string(forge.TriggerMergeQueue), string(forge.TriggerSchedule), string(forge.TriggerManual), string(forge.TriggerOther),
	}
}

// RunQuery chooses among runs.
type RunQuery struct {
	Of
	Workflow Text    `json:"workflow,omitempty"`
	Branch   Text    `json:"branch,omitempty"`
	Result   Results `json:"result,omitempty"`
	Waiting  *bool   `json:"waiting,omitempty"`
	Repaired *bool   `json:"repaired,omitempty"`
	httpwire.AskOffers
	httpwire.Page
}

// Workflow is a workflow with its newest run on the default branch.
type Workflow struct {
	OffSince *time.Time `json:"off_since,omitempty"`
	// FailingSince is from when on its newest judged run on the default branch
	// fails.
	FailingSince *time.Time `json:"failing_since,omitempty"`
	LastRunAt    *time.Time `json:"last_run_at,omitempty"`
	ID           ID         `json:"id"`
	Site         Text       `json:"site"`
	Repository   Text       `json:"repository"`
	Name         Text       `json:"name"`
	Path         Text       `json:"path"`
	URL          Text       `json:"url"`
	State        Switch     `json:"state"`
	LastResult   Result     `json:"last_result"`
	LastRunURL   Text       `json:"last_run_url,omitempty"`
	Failing      bool       `json:"failing"`
	// Failures is how many runs in a row have failed there.
	Failures Number `json:"failures,omitempty"`
	// Offers is what the caller can do with it now, or why not.
	Offers httpwire.Offers[WorkflowOffers] `json:"offers,omitzero"`
}

// Switch is whether a workflow runs.
type Switch string

// Values lists the states: it runs, its site switched it off because nothing happened, a
// person switched it off, it is a fork's that nobody has switched on, it is deleted, or its
// site has a word that forge-scout does not know.
func (Switch) Values() []string {
	return []string{
		string(forge.WorkflowOn), string(forge.WorkflowOffInactivity), string(forge.WorkflowOffByPerson), string(forge.WorkflowOffFork), string(forge.WorkflowDeleted), string(forge.WorkflowOther),
	}
}

// Bytes bounds a Switch.
func (Switch) Bytes() (lo, hi int) { return 1, 40 }

// Switches are several.
type Switches []Switch

// Count bounds the list.
func (Switches) Count() (lo, hi int) { return 0, 20 }

// WorkflowQuery chooses among workflows.
type WorkflowQuery struct {
	Of
	State   Switches `json:"state,omitempty"`
	Failing *bool    `json:"failing,omitempty"`
	httpwire.AskOffers
	httpwire.Page
}

// FindingKind is what a finding is about.
type FindingKind string

// Values lists the kinds.
func (FindingKind) Values() []string {
	return []string{string(forge.FindingCode), string(forge.FindingDependency), string(forge.FindingSecret)}
}

// Bytes bounds a FindingKind.
func (FindingKind) Bytes() (lo, hi int) { return 1, 40 }

// FindingKinds are several.
type FindingKinds []FindingKind

// Count bounds the list.
func (FindingKinds) Count() (lo, hi int) { return 0, 20 }

// Bytes bounds a Severity.
func (Severity) Bytes() (lo, hi int) { return 1, 40 }

// Severities are several.
type Severities []Severity

// Count bounds the list.
func (Severities) Count() (lo, hi int) { return 0, 20 }

// Finding is an open security finding. A leaked secret itself is never read.
type Finding struct {
	CreatedAt  *time.Time  `json:"created_at"`
	UpdatedAt  *time.Time  `json:"updated_at"`
	ID         ID          `json:"id"`
	Site       Text        `json:"site"`
	Repository Text        `json:"repository"`
	Kind       FindingKind `json:"kind"`
	Severity   Severity    `json:"severity"`
	Tool       Text        `json:"tool"`
	Rule       Text        `json:"rule"`
	Title      Text        `json:"title"`
	Place      Text        `json:"place"`
	Package    Text        `json:"package"`
	URL        Text        `json:"url"`
	// Works says whether a leaked secret still works.
	Works Known `json:"works"`
	// Rated says that the severity is one of security and not only how a tool
	// rates its rule.
	Rated bool `json:"rated"`
	// Leaked is a secret somebody can read, whichever tool found it.
	Leaked bool `json:"leaked"`
}

// FindingQuery chooses among findings.
type FindingQuery struct {
	Of
	Kind     FindingKinds `json:"kind,omitempty"`
	Severity Severities   `json:"severity,omitempty"`
	Tool     Text         `json:"tool,omitempty"`
	Leaked   *bool        `json:"leaked,omitempty"`
	httpwire.Page
}

// Method is how a merge puts the commits on the target branch.
type Method string

// Values lists the methods of all sites.
func (Method) Values() []string { return forge.MergeMethods }

// Methods are those a repository allows.
type Methods []Method

// Count bounds the list.
func (Methods) Count() (lo, hi int) { return 0, 5 }

// MethodsOf are those of a stored repository.
func MethodsOf(r *forge.Repo) Methods {
	out := Methods{}
	for m := range strings.FieldsSeq(r.Methods) {
		out = append(out, Method(m))
	}
	return out
}

// Repository is a repository with how much is open there.
type Repository struct {
	ID            ID    `json:"id"`
	Site          Text  `json:"site"`
	Path          Text  `json:"path"`
	Owner         Text  `json:"owner"`
	DefaultBranch Text  `json:"default_branch"`
	URL           Text  `json:"url"`
	Push          Known `json:"push"`
	// MergeMethods are the ways to merge that a person can choose from, empty where
	// there is nothing to choose, as at GitLab, or nobody knows.
	MergeMethods Methods `json:"merge_methods"`
	Pulls        Number  `json:"pulls"`
	Issues       Number  `json:"issues"`
	Findings     Number  `json:"findings"`
	Archived     bool    `json:"archived"`
	// LeftOut says that it is not read, by a rule or because it is a fork.
	LeftOut bool `json:"left_out"`
	Fork    bool `json:"fork"`
	Private bool `json:"private"`
}

// RepositoryQuery chooses among repositories.
type RepositoryQuery struct {
	Of
	Archived *bool `json:"archived,omitempty"`
	Fork     *bool `json:"fork,omitempty"`
	LeftOut  *bool `json:"left_out,omitempty"`
	httpwire.Page
}
