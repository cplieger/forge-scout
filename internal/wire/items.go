package wire

import (
	"time"

	"github.com/cplieger/go/httpwire"
)

// Checks is a head commit's checks verdict: passing, failing, running,
// pending (queued, not started), none (no check ran) or not_read (the
// checks of the stored head are not read yet).
type Checks string

// The checks verdicts.
const (
	ChecksPassing Checks = "passing"
	ChecksFailing Checks = "failing"
	ChecksRunning Checks = "running"
	ChecksPending Checks = "pending"
	ChecksNone    Checks = "none"
	ChecksNotRead Checks = "not_read"
)

// Bytes bounds a Checks in a query.
func (Checks) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the checks verdicts.
func (Checks) Values() []string {
	return []string{string(ChecksPassing), string(ChecksFailing), string(ChecksRunning), string(ChecksPending), string(ChecksNone), string(ChecksNotRead)}
}

// ChecksFilter is a checks filter.
type ChecksFilter []Checks

// Count bounds the filter.
func (ChecksFilter) Count() (lo, hi int) { return 0, 6 }

// Set marks the filter's order and repeats as meaningless.
func (ChecksFilter) Set() bool { return true }

// Merge is what stands between a pull request and its merge: clean,
// nothing; conflicts; behind, its base moved on; blocked, a branch rule;
// checks_running; checks_failing; draft; unknown, the forge has not said.
type Merge string

// The merge states.
const (
	MergeClean         Merge = "clean"
	MergeConflicts     Merge = "conflicts"
	MergeBehind        Merge = "behind"
	MergeBlocked       Merge = "blocked"
	MergeChecksRunning Merge = "checks_running"
	MergeChecksFailing Merge = "checks_failing"
	MergeDraft         Merge = "draft"
	MergeUnknown       Merge = "unknown"
)

// Bytes bounds a Merge in a query.
func (Merge) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the merge states.
func (Merge) Values() []string {
	return []string{
		string(MergeClean), string(MergeConflicts), string(MergeBehind), string(MergeBlocked),
		string(MergeChecksRunning), string(MergeChecksFailing), string(MergeDraft), string(MergeUnknown),
	}
}

// MergeFilter is a merge-state filter.
type MergeFilter []Merge

// Count bounds the filter.
func (MergeFilter) Count() (lo, hi int) { return 0, 8 }

// Set marks the filter's order and repeats as meaningless.
func (MergeFilter) Set() bool { return true }

// From is who wrote an item: you, the account a connection acts as;
// someone_else; bot.
type From string

// The authors.
const (
	FromYou         From = "you"
	FromSomeoneElse From = "someone_else"
	FromBot         From = "bot"
)

// Bytes bounds a From in a query.
func (From) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the authors.
func (From) Values() []string {
	return []string{string(FromYou), string(FromSomeoneElse), string(FromBot)}
}

// FromFilter is an author filter.
type FromFilter []From

// Count bounds the filter.
func (FromFilter) Count() (lo, hi int) { return 0, 3 }

// Set marks the filter's order and repeats as meaningless.
func (FromFilter) Set() bool { return true }

// QueueState is a pull request's place in a merge queue or train: none,
// queued, or merging (the queue is merging it now).
type QueueState string

// The queue states.
const (
	QueueNone    QueueState = "none"
	QueueQueued  QueueState = "queued"
	QueueMerging QueueState = "merging"
)

// Values lists the queue states.
func (QueueState) Values() []string {
	return []string{string(QueueNone), string(QueueQueued), string(QueueMerging)}
}

// Queue is a pull request's merge queue or train.
type Queue struct {
	// LeftAt is when it last left the queue on its current head.
	LeftAt *time.Time `json:"left_at"`
	// Position is its place in the queue, 1 first; null outside one.
	Position *Tally     `json:"position"`
	State    QueueState `json:"state"`
	// Required is true where its target merges only through the queue.
	Required bool `json:"required"`
}

// Stacked says whether a pull request sits in a GitHub stack: yes or no.
type Stacked string

// The stack answers.
const (
	StackedYes Stacked = "yes"
	StackedNo  Stacked = "no"
)

// Values lists the stack answers.
func (Stacked) Values() []string { return []string{string(StackedYes), string(StackedNo)} }

// Stack is a pull request's GitHub stack.
type Stack struct {
	// Below counts the open pull requests a merge of this one takes with
	// it: 0 outside a stack, null until the stack is read.
	Below   *Tally  `json:"below"`
	Stacked Stacked `json:"stacked"`
}

// LabelNames lists an item's labels.
type LabelNames []LabelName

// Count bounds the list.
func (LabelNames) Count() (lo, hi int) { return 0, 100 }

// Item is what every item row carries.
type Item struct {
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Owner     OwnerRef  `json:"owner"`
	ID        ID        `json:"id"`
	// Repo is the repository's current path.
	Repo    RepoPath `json:"repo"`
	Title   Text     `json:"title"`
	Author  Text     `json:"author"`
	WebURL  URL      `json:"web_url"`
	From    From     `json:"from"`
	Reasons Reasons  `json:"reasons"`
	Offers  Offers   `json:"offers"`
	Number  Number   `json:"number"`
}

// Pull is a pull request row.
type Pull struct {
	// Unresolved is the act the pull request waits on, or null.
	Unresolved *Unresolved `json:"unresolved"`
	Stack      Stack       `json:"stack"`
	HeadSHA    SHA         `json:"head_sha"`
	BaseRef    Ref         `json:"base_ref"`
	Checks     Checks      `json:"checks"`
	Merge      Merge       `json:"merge"`
	Queue      Queue       `json:"queue"`
	Labels     LabelNames  `json:"labels"`
	Item
	Draft bool `json:"draft"`
}

// CheckCounts counts a head commit's checks by verdict.
type CheckCounts struct {
	Passing Tally `json:"passing"`
	Failing Tally `json:"failing"`
	Running Tally `json:"running"`
	Pending Tally `json:"pending"`
	Skipped Tally `json:"skipped"`
}

// PullDetail is pulls.get's answer.
type PullDetail struct {
	Body Body `json:"body"`
	Pull
	CheckCounts CheckCounts `json:"check_counts"`
}

// sortRepo orders a list by repository path, which reads one owner's rows
// together.
const sortRepo = "repo"

// orders lists each key of a sort, then the key descending with '-'.
func orders(keys ...string) []string {
	out := make([]string, 0, 2*len(keys))
	for _, k := range keys {
		out = append(out, k, "-"+k)
	}
	return out
}

// PullSort orders pulls.list: updated, created, repo (path order) or idle
// (longest idle first), each descending with a leading '-'.
type PullSort string

// Bytes bounds a PullSort in a query.
func (PullSort) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the pull request orders.
func (PullSort) Values() []string {
	return orders("updated", "created", sortRepo, "idle")
}

// ItemFilters are the filters every family list takes.
type ItemFilters struct {
	Repo *RepoPath `json:"repo,omitempty"`
	Q    *Search   `json:"q,omitempty"`
	Muted
	Owner Owners `json:"owner,omitempty"`
}

// PullQuery is pulls.list's query.
type PullQuery struct {
	Sort    *PullSort    `json:"sort,omitempty"`
	Draft   *bool        `json:"draft,omitempty"`
	Author  *Text        `json:"author,omitempty"`
	From    FromFilter   `json:"from,omitempty"`
	Label   Labels       `json:"label,omitempty"`
	Checks  ChecksFilter `json:"checks,omitempty"`
	Merge   MergeFilter  `json:"merge,omitempty"`
	Waiting ReasonCodes  `json:"waiting,omitempty"`
	ItemFilters
	httpwire.Page
}

// PullList is pulls.list's answer; its facets are waiting, checks, merge,
// from, owner, repo and label.
type PullList struct {
	ListMeta
	httpwire.List[Pull]
}

// Issue is an issue row.
type Issue struct {
	Labels LabelNames `json:"labels"`
	Item
	Comments Tally `json:"comments"`
}

// IssueDetail is issues.get's answer.
type IssueDetail struct {
	Body Body `json:"body"`
	Issue
}

// IssueSort orders issues.list: updated, created, repo (path order), idle
// (longest idle first) or comments (most first), each descending with a
// leading '-'.
type IssueSort string

// Bytes bounds a IssueSort in a query.
func (IssueSort) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the issue orders.
func (IssueSort) Values() []string {
	return orders("updated", "created", sortRepo, "idle", "comments")
}

// IssueQuery is issues.list's query.
type IssueQuery struct {
	Sort    *IssueSort  `json:"sort,omitempty"`
	Idle    *bool       `json:"idle,omitempty"`
	Author  *Text       `json:"author,omitempty"`
	From    FromFilter  `json:"from,omitempty"`
	Label   Labels      `json:"label,omitempty"`
	Waiting ReasonCodes `json:"waiting,omitempty"`
	ItemFilters
	httpwire.Page
}

// IssueList is issues.list's answer; its facets are waiting, from, idle,
// owner, repo and label.
type IssueList struct {
	ListMeta
	httpwire.List[Issue]
}

// RunState is a judged run's outcome: success, failure, cancelled or
// skipped; or a run not judged yet: running or queued.
type RunState string

// The run states.
const (
	RunSuccess   RunState = "success"
	RunFailure   RunState = "failure"
	RunCancelled RunState = "cancelled"
	RunSkipped   RunState = "skipped"
	RunRunning   RunState = "running"
	RunQueued    RunState = "queued"
)

// Values lists the run states.
func (RunState) Values() []string {
	return []string{string(RunSuccess), string(RunFailure), string(RunCancelled), string(RunSkipped), string(RunRunning), string(RunQueued)}
}

// Trigger is what started a run: push, pull_request, schedule, manual,
// merge_queue (a candidate merge on a queue's own ref, never judged for
// the branch) or other.
type Trigger string

// The triggers.
const (
	TriggerPush        Trigger = "push"
	TriggerPullRequest Trigger = "pull_request"
	TriggerSchedule    Trigger = "schedule"
	TriggerManual      Trigger = "manual"
	TriggerMergeQueue  Trigger = "merge_queue"
	TriggerOther       Trigger = "other"
)

// Values lists the triggers.
func (Trigger) Values() []string {
	return []string{string(TriggerPush), string(TriggerPullRequest), string(TriggerSchedule), string(TriggerManual), string(TriggerMergeQueue), string(TriggerOther)}
}

// Run is one workflow run.
type Run struct {
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	HeadSHA   SHA       `json:"head_sha"`
	WebURL    URL       `json:"web_url"`
	Trigger   Trigger   `json:"trigger"`
	State     RunState  `json:"state"`
	RunID     ForgeID   `json:"run_id"`
	Number    Number    `json:"number"`
}

// Runs lists runs, newest first.
type Runs []Run

// Count bounds the list.
func (Runs) Count() (lo, hi int) { return 0, 10 }

// WorkflowState is a workflow's standing: passing, failing (its newest
// judged run on the default branch failed) or disabled.
type WorkflowState string

// The workflow states.
const (
	WorkflowPassing  WorkflowState = "passing"
	WorkflowFailing  WorkflowState = "failing"
	WorkflowDisabled WorkflowState = "disabled"
)

// Values lists the workflow states.
func (WorkflowState) Values() []string {
	return []string{string(WorkflowPassing), string(WorkflowFailing), string(WorkflowDisabled)}
}

// Workflow is a workflow row.
type Workflow struct {
	// FailingSince is the first failed run of the streak; null when not
	// failing.
	FailingSince *time.Time `json:"failing_since"`
	// Unresolved is the re-run the workflow waits on, or null.
	Unresolved *Unresolved   `json:"unresolved"`
	Owner      OwnerRef      `json:"owner"`
	Branch     Ref           `json:"branch"`
	Repo       RepoPath      `json:"repo"`
	Name       Text          `json:"name"`
	ID         ID            `json:"id"`
	WebURL     URL           `json:"web_url"`
	State      WorkflowState `json:"state"`
	Reasons    Reasons       `json:"reasons"`
	Offers     Offers        `json:"offers"`
	// Runs are the last 10 judged runs, newest first.
	Runs   Runs  `json:"runs"`
	Streak Tally `json:"streak"`
}

// WorkflowDetail is workflows.get's answer.
type WorkflowDetail struct {
	// QueueRuns are the 10 newest merge-queue runs, apart from the judged
	// ones.
	QueueRuns Runs `json:"queue_runs"`
	Workflow
}

// WorkflowFilter is workflows.list's state: failing, disabled or all.
type WorkflowFilter string

// Bytes bounds a WorkflowFilter in a query.
func (WorkflowFilter) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the workflow filters.
func (WorkflowFilter) Values() []string { return []string{"failing", "disabled", "all"} }

// WorkflowSort orders workflows.list: since (failing longest first),
// streak, repo or last_run, each descending with a leading '-'.
type WorkflowSort string

// Bytes bounds a WorkflowSort in a query.
func (WorkflowSort) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the workflow orders.
func (WorkflowSort) Values() []string {
	return orders("since", "streak", sortRepo, "last_run")
}

// WorkflowQuery is workflows.list's query.
type WorkflowQuery struct {
	State *WorkflowFilter `json:"state,omitempty"`
	Sort  *WorkflowSort   `json:"sort,omitempty"`
	ItemFilters
	httpwire.Page
}

// WorkflowList is workflows.list's answer; its facets are state, owner
// and repo.
type WorkflowList struct {
	ListMeta
	httpwire.List[Workflow]
}

// SecuritySeverity is a code-scanning alert's security severity as GitHub
// sent it: critical, high, medium, low, or none for a rule with none.
type SecuritySeverity string

// Bytes bounds a SecuritySeverity in a query.
func (SecuritySeverity) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the security severities.
func (SecuritySeverity) Values() []string {
	return []string{"critical", "high", "medium", "low", "none"}
}

// SecurityFilter is a security severity filter.
type SecurityFilter []SecuritySeverity

// Count bounds the filter.
func (SecurityFilter) Count() (lo, hi int) { return 0, 5 }

// Set marks the filter's order and repeats as meaningless.
func (SecurityFilter) Set() bool { return true }

// ProblemSeverity is a code-scanning alert's rule severity as GitHub sent
// it: error, warning, note, or none.
type ProblemSeverity string

// Bytes bounds a ProblemSeverity in a query.
func (ProblemSeverity) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the problem severities.
func (ProblemSeverity) Values() []string { return []string{"error", "warning", "note", "none"} }

// ProblemFilter is a problem severity filter.
type ProblemFilter []ProblemSeverity

// Count bounds the filter.
func (ProblemFilter) Count() (lo, hi int) { return 0, 4 }

// Set marks the filter's order and repeats as meaningless.
func (ProblemFilter) Set() bool { return true }

// Tools is a code-scanning tool filter.
type Tools []Text

// Count bounds the filter.
func (Tools) Count() (lo, hi int) { return 0, 20 }

// Set marks the filter's order and repeats as meaningless.
func (Tools) Set() bool { return true }

// Alert is a code-scanning alert row.
type Alert struct {
	OpenedAt        time.Time        `json:"opened_at"`
	Owner           OwnerRef         `json:"owner"`
	Tool            Text             `json:"tool"`
	Repo            RepoPath         `json:"repo"`
	Rule            Text             `json:"rule"`
	Description     Text             `json:"description"`
	ID              ID               `json:"id"`
	File            Text             `json:"file"`
	WebURL          URL              `json:"web_url"`
	SecuritySev     SecuritySeverity `json:"security_severity"`
	ProblemSeverity ProblemSeverity  `json:"problem_severity"`
	Reasons         Reasons          `json:"reasons"`
	Offers          Offers           `json:"offers"`
	Number          Number           `json:"number"`
	Line            Tally            `json:"line"`
}

// AlertSort orders alerts.list: severity (security, then problem, then
// oldest), age, repo or rule, each descending with a leading '-'.
type AlertSort string

// Bytes bounds a AlertSort in a query.
func (AlertSort) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the alert orders.
func (AlertSort) Values() []string {
	return orders("severity", "age", sortRepo, "rule")
}

// AlertQuery is alerts.list's query.
type AlertQuery struct {
	Sort     *AlertSort     `json:"sort,omitempty"`
	Security SecurityFilter `json:"security_severity,omitempty"`
	Problem  ProblemFilter  `json:"problem_severity,omitempty"`
	Tool     Tools          `json:"tool,omitempty"`
	ItemFilters
	httpwire.Page
}

// AlertList is alerts.list's answer; its facets are security_severity,
// problem_severity, tool, owner and repo.
type AlertList struct {
	ListMeta
	httpwire.List[Alert]
}
