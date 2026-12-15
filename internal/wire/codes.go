package wire

import (
	"net/http"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
)

// forge-scout's own refusal codes.
const (
	CodeItemUnknown          errcode.Code = "item_unknown"
	CodeRepositoryUnknown    errcode.Code = "repository_unknown"
	CodeConnectionUnknown    errcode.Code = "connection_unknown"
	CodeHeadMoved            errcode.Code = "head_moved"
	CodeStackChanged         errcode.Code = "stack_changed"
	CodeItemChanged          errcode.Code = "item_changed"
	CodeMergeRefused         errcode.Code = "merge_refused"
	CodeMergeMethodOff       errcode.Code = "merge_method_off"
	CodeTokenForbidden       errcode.Code = "token_forbidden"
	CodeQueueRequired        errcode.Code = "queue_required"
	CodeBaseChanged          errcode.Code = "base_changed"
	CodeLatestHeadRequired   errcode.Code = "latest_head_required"
	CodeRepoArchived         errcode.Code = "repo_archived"
	CodeRepoMoved            errcode.Code = "repo_moved"
	CodeLabelUnknown         errcode.Code = "label_unknown"
	CodeChecksNotRead        errcode.Code = "checks_not_read"
	CodeForgeUnsupported     errcode.Code = "forge_unsupported"
	CodeForgeUnavailable     errcode.Code = "forge_unavailable"
	CodeConnectionNotRunning errcode.Code = "connection_not_running"
	CodeTokenForAddress      errcode.Code = "token_required_for_address"
	CodeRefreshUnavailable   errcode.Code = "refresh_unavailable"
	CodeAccountNotHeld       errcode.Code = "account_not_held"
)

// Specs are forge-scout's own codes, its set of the app's one catalog.
func Specs() map[errcode.Code]httpwire.Spec {
	conflict := func(remedy string) httpwire.Spec {
		return httpwire.Spec{Status: http.StatusConflict, Remediation: remedy, NoEffect: true}
	}
	return map[errcode.Code]httpwire.Spec{
		CodeItemUnknown:       {Status: http.StatusNotFound, Remediation: "Read the list again; forge-scout no longer holds an item with this id.", NoEffect: true},
		CodeRepositoryUnknown: {Status: http.StatusNotFound, Remediation: "Read repositories.list again; forge-scout no longer reads a repository with this id.", NoEffect: true},
		CodeConnectionUnknown: {Status: http.StatusNotFound, Remediation: "Read connections.list again; no connection has this id.", NoEffect: true},
		CodeHeadMoved:         conflict("Read the pull request again and review its new head before acting."),
		CodeStackChanged:      conflict("The pull request sits in a stack now; merge it on its forge."),
		CodeItemChanged:       conflict("Read the item again; it changed on its forge."),
		CodeMergeRefused:      conflict("The forge refused the merge; open the pull request on its forge to see why."),
		CodeMergeMethodOff:    conflict("Merge with a method the repository allows, or with none where a queue picks it."),
		CodeTokenForbidden:    {Status: http.StatusForbidden, Remediation: "Replace the connection's token in Settings with one that can do this.", NoEffect: true},
		CodeQueueRequired:     conflict("Read the pull request again and confirm the merge queue or train form."),
		CodeBaseChanged:       conflict("Read the pull request again and review its new base before merging."),
		CodeLatestHeadRequired: {
			Status: http.StatusUnprocessableEntity, NoEffect: true,
			Remediation: "Confirm that the merge takes the latest commit once checks pass, then send latest_head true.",
		},
		CodeRepoArchived:     conflict("The repository is archived on its forge; nothing can change in it."),
		CodeRepoMoved:        conflict("Send the request again with the same id once forge-scout has read the repository's new path."),
		CodeLabelUnknown:     {Status: http.StatusUnprocessableEntity, Remediation: "Pick a label from labels.list for the item's repository.", NoEffect: true},
		CodeChecksNotRead:    conflict("Wait for the next read of the item's checks, then send it again."),
		CodeForgeUnsupported: conflict("This forge cannot do this; do it on the forge itself."),
		CodeForgeUnavailable: {Status: http.StatusBadGateway, Remediation: "The forge is not answering; send the request again later.", NoEffect: true},
		CodeConnectionNotRunning: {
			Status: http.StatusConflict, NoEffect: true,
			Remediation: "Clear the condition that stops the item's connection, shown in status.get, then send the request again.",
		},
		CodeRefreshUnavailable: conflict("Add a connection in Settings, or clear what stops the ones there."),
		CodeAccountNotHeld:     conflict("Read the connection again; it is not waiting for that account to be accepted."),
		CodeTokenForAddress: {
			Status: http.StatusUnprocessableEntity, NoEffect: true,
			Remediation: "Send a token with the check: a stored token is tested only at its stored address.",
		},
	}
}
