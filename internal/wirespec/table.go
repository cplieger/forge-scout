// Package wirespec declares forge-scout's API table: every row forge-scout
// serves itself, with its access, types and codes. The rows a library
// serves join through that library's adapter.
package wirespec

import (
	"net/http"
	"reflect"
	"slices"

	"github.com/cplieger/access"
	"github.com/cplieger/access/fleet"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
)

// Prefix is the path every row of the table sits under.
const Prefix = "/api"

// sessionCookie is the session cookie's base name, which the account
// service's cookie configuration takes.
const sessionCookie = "forge_scout_session"

// The table's schemes, the guard's: the browser's session cookie and an
// API key sent as a bearer token.
const (
	schemeSession = fleet.SchemeSession
	schemeKey     = fleet.SchemeKey
)

// The key scopes, read below operate below admin.
const (
	scopeRead    = "read"
	scopeOperate = "operate"
	scopeAdmin   = "admin"
)

// outboundConnect is forge-scout's person-only action that gives a
// connection a new outbound account.
const outboundConnect = "outbound_connect"

func scoped(scope string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Scoped, Scope: scope, Schemes: []string{schemeSession, schemeKey}}
}

// Table answers a fresh copy of forge-scout's API table over catalog, the
// app's one catalog.
func Table(catalog *httpwire.Catalog) *httpwire.Table {
	return &httpwire.Table{
		Catalog: catalog,
		Prefix:  Prefix,
		Schemes: []httpwire.Scheme{
			{Name: schemeSession, Kind: httpwire.SchemeAPIKeyCookie, Param: (&access.CookieConfig{Name: sessionCookie}).CookieName()},
			{Name: schemeKey, Kind: httpwire.SchemeBearer},
		},
		Areas:     areas,
		Endpoints: slices.Concat(statusRows(), itemRows(), sourceRows(), frameRows(), connectionRows(), pullActs(), otherActs()),
	}
}

var areas = []httpwire.Area{
	{Name: "api", Description: "This API's own description: its OpenAPI document, its reference and its RFC 9727 catalog."},
	{Name: "status", Description: "The header status every screen draws: each connection's state and conditions, and the counts of what waits."},
	{Name: "needs", Description: "What waits on the person: one row per reason an item holds, most urgent first."},
	{Name: "pulls", Description: "Open pull requests, and the acts forge-scout sends on them."},
	{Name: "issues", Description: "Open issues, and the acts forge-scout sends on them."},
	{Name: "workflows", Description: "CI workflows on each repository's default branch, with their recent runs."},
	{Name: "runs", Description: "Workflow runs, which a re-run acts on."},
	{Name: "alerts", Description: "Code-scanning alerts on GitHub."},
	{Name: "repositories", Description: "The repositories forge-scout reads."},
	{Name: "labels", Description: "Each repository's labels, which a label change picks from."},
	{Name: "owners", Description: "The owners listed in Settings, whose ids every list's `owner` filter takes."},
	{Name: "mutes", Description: "The reasons the person muted."},
	{Name: "actions", Description: "The action log: every act pressed, with its outcome."},
	{Name: "frames", Description: "The charts of the Statistics page, each a chart frame."},
	{Name: "connections", Description: "The forge connections and their tokens' tests."},
}

func typ[T any]() reflect.Type { return reflect.TypeFor[T]() }

func codes(c ...errcode.Code) []errcode.Code { return c }

// read is a GET row at the read scope.
func read(name, path string, resp reflect.Type, summary, desc string) httpwire.Endpoint {
	return httpwire.Endpoint{
		Name: name, Method: http.MethodGet, Path: path, Access: scoped(scopeRead),
		Response: resp, Summary: summary, Description: desc,
	}
}

// list is a List row at the read scope.
func list(name, path string, query, resp reflect.Type, summary, desc string) httpwire.Endpoint {
	ep := read(name, path, resp, summary, desc)
	ep.List, ep.Query = true, query
	return ep
}

// get is a read of one item by its {id}.
func get(name, path string, resp reflect.Type, summary, desc string) httpwire.Endpoint {
	ep := read(name, path, resp, summary, desc)
	ep.Params, ep.Codes = typ[wire.IDParams](), codes(wire.CodeItemUnknown)
	return ep
}

func statusRows() []httpwire.Endpoint {
	return []httpwire.Endpoint{
		httpwire.DocumentEndpoint("api.document.get"),
		httpwire.ReferenceEndpoint("api.reference.get"),
		httpwire.APICatalogEndpoint("api.catalog.get"),
		read("status.get", "/status", typ[wire.StatusAnswer](), "Read the header status",
			"Each connection with its account, token kind, owners, conditions, read record per family, cycle times and forge; "+
				"the app's own conditions; the waiting reasons by band; the items the exclusion rules leave out; and Refresh now's offer."),
		read("status.codes.get", "/status/codes", typ[wire.ConditionCodes](), "List the condition codes",
			"The closed list of condition codes status.get can answer, each with its level, subject, urgency and facts. It changes only with a release."),
	}
}

func itemRows() []httpwire.Endpoint {
	return []httpwire.Endpoint{
		list("needs.list", "/needs", typ[wire.NeedsQuery](), typ[wire.NeedsList](), "List what waits on you",
			"One row per waiting reason, an item holding two being two rows: by band, then by how long the reason has held, oldest first. "+
				"q searches titles and repository paths, and new keeps the reasons raised since the person last left Needs you."),
		list("pulls.list", "/pulls", typ[wire.PullQuery](), typ[wire.PullList](), "List open pull requests",
			"Open pull requests with their checks, merge state, queue, stack, reasons, offers and unresolved act. q searches titles and repository paths."),
		get("pulls.get", "/pulls/{id}", typ[wire.PullDetail](), "Read one pull request",
			"A pull request as pulls.list gives it, with its description and its checks counted by verdict."),
		list("issues.list", "/issues", typ[wire.IssueQuery](), typ[wire.IssueList](), "List open issues",
			"Open issues with their labels, comments, reasons and offers. idle keeps the issues past the idle setting's days."),
		get("issues.get", "/issues/{id}", typ[wire.IssueDetail](), "Read one issue", "An issue as issues.list gives it, with its description."),
		list("workflows.list", "/workflows", typ[wire.WorkflowQuery](), typ[wire.WorkflowList](), "List workflows",
			"Workflows by state, each with its failing streak, failing since and its last 10 judged runs; a merge-queue run is never judged."),
		get("workflows.get", "/workflows/{id}", typ[wire.WorkflowDetail](), "Read one workflow",
			"A workflow as workflows.list gives it, with its 10 newest merge-queue runs apart."),
		list("alerts.list", "/alerts", typ[wire.AlertQuery](), typ[wire.AlertList](), "List code-scanning alerts",
			"Open code-scanning alerts on GitHub, with the security and problem severities as GitHub sent them."),
	}
}

func sourceRows() []httpwire.Endpoint {
	labels := list("labels.list", "/repositories/{id}/labels", typ[wire.LabelQuery](), typ[wire.LabelList](), "List a repository's labels",
		"The labels of one repository, which a label change picks from.")
	labels.Params, labels.Codes = typ[wire.IDParams](), codes(wire.CodeRepositoryUnknown)
	return []httpwire.Endpoint{
		list("repositories.list", "/repositories", typ[wire.RepositoryQuery](), typ[wire.RepositoryList](), "List repositories",
			"The repositories forge-scout reads, each with its owner, current path, open counts, the families its token cannot read and its Refresh offer."),
		labels,
		list("owners.list", "/owners", typ[wire.OwnerQuery](), typ[wire.OwnerList](), "List owners",
			"Each owner listed in Settings, with the connections listing it and its counts. Its ids are the values of every list's owner filter; "+
				"an owner that never resolved is in no filter's choices, and a filter naming it answers no rows."),
		list("mutes.list", "/mutes", typ[wire.MuteQuery](), typ[wire.MuteList](), "List mutes",
			"The muted reasons, newest first, each with its item and the item's repository path."),
		list("actions.list", "/actions", typ[wire.ActionQuery](), typ[wire.ActionList](), "List the action log",
			"Every act pressed, newest first, with its target, its outcome and, for a forge write, its bound. id answers one row by its id, or no row."),
	}
}

func frameRows() []httpwire.Endpoint {
	day := func(name, path string, resp reflect.Type, summary, desc string) httpwire.Endpoint {
		ep := read(name, path, resp, summary, desc)
		ep.Query = typ[wire.FrameQuery]()
		return ep
	}
	return []httpwire.Endpoint{
		day("frames.runs_per_day.get", "/frames/runs-per-day", typ[chartdata.BinsFrame](), "Chart runs per day",
			"Runs finished per day by result, in the time zone the days were cut in, over the last 7, 30 or 90 days, as days names (30 when absent)."),
		day("frames.failing_repositories.get", "/frames/failing-repositories", typ[chartdata.CategoriesFrame](), "Chart the failing repositories",
			"The 10 repositories with the most failed default-branch runs over the last 7, 30 or 90 days, as days names (30 when absent)."),
		day("frames.open_items.get", "/frames/open-items", typ[chartdata.SeriesFrame](), "Chart open items",
			"Open items per kind and the waiting reasons over the last 7, 30 or 90 days, as days names (30 when absent)."),
		read("frames.code_scanning_severity.get", "/frames/code-scanning-severity", typ[chartdata.CategoriesFrame](), "Chart code-scanning severity",
			"Open code-scanning alerts by security severity."),
	}
}

func connectionRows() []httpwire.Endpoint {
	one := read("connections.get", "/connections/{id}", typ[wire.Connection](), "Read one connection",
		"A connection as connections.list gives it.")
	one.Params, one.Codes = typ[wire.ConnectionParams](), codes(wire.CodeConnectionUnknown)
	return []httpwire.Endpoint{
		list("connections.list", "/connections", typ[wire.ConnectionQuery](), typ[wire.ConnectionList](), "List connections",
			"Each connection's settings entry: its name, address, owners and code-scanning options, its account and token kind, "+
				"and its token as `set`, `unreadable` or `not_set`, never its value."),
		one,
		{
			Name: "connections.check", Method: http.MethodPost, Path: "/connections/check", Access: scoped(scopeAdmin),
			Request: typ[wire.CheckRequest](), Response: typ[wire.CheckAnswer](),
			Codes:   codes(wire.CodeConnectionUnknown, wire.CodeTokenForAddress, wire.CodeTokenForbidden, wire.CodeForgeUnavailable),
			Summary: "Test a connection",
			Description: "Tests an address with a new token, or a stored entry's token at its stored address, and answers the product, the account, " +
				"the token kind, the owners it reaches and what it can do. It saves nothing, so a repeat only tests again.",
		},
		{
			Name: "connections.accept_account", Method: http.MethodPost, Path: "/connections/{id}/accept-account",
			Access: httpwire.Access{
				Class: httpwire.Session, Schemes: []string{schemeSession}, PersonOnly: true, RecentAuth: httpwire.RecentStepUp,
			},
			PersonActions: []string{outboundConnect},
			Params:        typ[wire.ConnectionParams](), Request: typ[wire.AcceptRequest](), Response: typ[wire.Connection](),
			Codes:   codes(wire.CodeConnectionUnknown, wire.CodeAccountNotHeld),
			Summary: "Use this account",
			Description: "Makes the account the connection's new token acts as, which account_changed shows, its recorded account. " +
				"Only a person with a recent sign-in may: an API key never accepts another outbound account. " +
				"A repeat finds no account waiting and answers `account_not_held`, changing nothing.",
		},
	}
}

// The codes every act on an item may answer.
var actCodes = codes(
	wire.CodeItemUnknown, wire.CodeItemChanged, wire.CodeTokenForbidden, wire.CodeRepoArchived, wire.CodeRepoMoved,
	wire.CodeForgeUnavailable, wire.CodeConnectionNotRunning,
)

// act is a POST on one item at the operate scope, answering its settled
// action-log row.
func act(name, path string, req reflect.Type, own []errcode.Code, summary, desc string) httpwire.Endpoint {
	return httpwire.Endpoint{
		Name: name, Method: http.MethodPost, Path: path, Access: scoped(scopeOperate),
		Params: typ[wire.IDParams](), Request: req, Response: typ[wire.Action](), Codes: slices.Concat(actCodes, own),
		Summary: summary, Description: desc,
	}
}

func pullActs() []httpwire.Endpoint {
	mergeCodes := codes(httpwire.CodeActionUnresolved, wire.CodeHeadMoved, wire.CodeStackChanged, wire.CodeMergeRefused, wire.CodeMergeMethodOff,
		wire.CodeQueueRequired, wire.CodeBaseChanged, wire.CodeChecksNotRead, wire.CodeForgeUnsupported)
	return []httpwire.Endpoint{
		act("pulls.merge", "/pulls/{id}/merge", typ[wire.MergeRequest](), mergeCodes, "Merge a pull request",
			"Merges at the head and base the person confirmed, or adds the pull request to its merge queue or train when path names it. "+
				"A repeat after a lost answer meets the act's own row: forge-scout re-reads and never sends it twice."),
		act("pulls.arm", "/pulls/{id}/arm", typ[wire.ArmRequest](), slices.Concat(mergeCodes, codes(wire.CodeLatestHeadRequired)), "Merge when checks pass",
			"Sets the pull request to merge once its checks pass, at the confirmed head and base. A repeat after a lost answer meets the act's own row."),
		act("pulls.cancel_auto_merge", "/pulls/{id}/cancel-auto-merge", typ[wire.PinRequest](),
			codes(httpwire.CodeActionUnresolved, wire.CodeHeadMoved, wire.CodeBaseChanged, wire.CodeForgeUnsupported), "Cancel merge when checks pass",
			"Cancels the armed merge at the head and base the row showed armed; a cancel the forge finds nothing armed for changes nothing."),
		act("pulls.close", "/pulls/{id}/close", nil, nil, "Close a pull request", "Closes the pull request. A repeat changes nothing on any forge."),
		act("pulls.reopen", "/pulls/{id}/reopen", nil, nil, "Reopen a pull request",
			"Reopens a closed pull request that was not merged. A repeat changes nothing on any forge."),
		act("pulls.rerun_failed", "/pulls/{id}/rerun-failed", typ[wire.HeadRequest](),
			codes(httpwire.CodeActionUnresolved, wire.CodeHeadMoved, wire.CodeChecksNotRead, wire.CodeForgeUnsupported), "Re-run failed checks",
			"Re-runs the failed checks of the head the row showed. A repeat after a lost answer meets the act's own row."),
		act("pulls.labels", "/pulls/{id}/labels", typ[wire.LabelsRequest](), codes(wire.CodeLabelUnknown, httpwire.CodeInvalidBody), "Change a pull request's labels",
			"Adds 1 to 20 labels or removes one, in one write. A repeat changes nothing; naming both or neither answers `invalid_body`."),
	}
}

func otherActs() []httpwire.Endpoint {
	run := act("runs.rerun_failed", "/workflows/{id}/rerun-failed", typ[wire.RunRequest](), codes(httpwire.CodeActionUnresolved, wire.CodeForgeUnsupported), "Re-run failed jobs",
		"Re-runs the failed jobs of the workflow's newest judged run, which run_id names. A repeat after a lost answer meets the act's own row.")
	return []httpwire.Endpoint{
		act("issues.close", "/issues/{id}/close", nil, nil, "Close an issue", "Closes the issue. A repeat changes nothing on any forge."),
		act("issues.reopen", "/issues/{id}/reopen", nil, nil, "Reopen an issue", "Reopens a closed issue. A repeat changes nothing on any forge."),
		act("issues.labels", "/issues/{id}/labels", typ[wire.LabelsRequest](), codes(wire.CodeLabelUnknown, httpwire.CodeInvalidBody), "Change an issue's labels",
			"Adds 1 to 20 labels or removes one, in one write. A repeat changes nothing; naming both or neither answers `invalid_body`."),
		run,
	}
}
