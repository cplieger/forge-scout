# forge-scout 4

Wire version\: `bb3d8f2d6a790fde`

- [Overview](#overview)
- [Shared concepts](#shared-concepts)
  - [The error envelope](#the-error-envelope)
  - [The wire version](#the-wire-version)
  - [Request ids](#request-ids)
  - [Accounts](#accounts)
  - [Request bodies](#request-bodies)
  - [Pages](#pages)
  - [Caching, waits and HTTP versions](#caching-waits-and-http-versions)
  - [How the TypeScript client reads an answer](#how-the-typescript-client-reads-an-answer)
- [Area `actions`](#area-actions)
  - [`GET /api/actions` actions.list](#get-apiactions-actionslist)
- [Area `alerts`](#area-alerts)
  - [`GET /api/alerts` alerts.list](#get-apialerts-alertslist)
- [Area `api`](#area-api)
  - [`GET /api/.well-known/api-catalog` api.catalog.get](#get-apiwell-knownapi-catalog-apicatalogget)
  - [`GET /api/openapi.json` api.document.get](#get-apiopenapijson-apidocumentget)
  - [`GET /api/reference` api.reference.get](#get-apireference-apireferenceget)
- [Area `connections`](#area-connections)
  - [`POST /api/connections/{id}/accept-account` connections.accept\_account](#post-apiconnectionsidaccept-account-connectionsaccept_account)
  - [`POST /api/connections/check` connections.check](#post-apiconnectionscheck-connectionscheck)
  - [`GET /api/connections/{id}` connections.get](#get-apiconnectionsid-connectionsget)
  - [`GET /api/connections` connections.list](#get-apiconnections-connectionslist)
- [Area `frames`](#area-frames)
  - [`GET /api/frames/code-scanning-severity` frames.code\_scanning\_severity.get](#get-apiframescode-scanning-severity-framescode_scanning_severityget)
  - [`GET /api/frames/failing-repositories` frames.failing\_repositories.get](#get-apiframesfailing-repositories-framesfailing_repositoriesget)
  - [`GET /api/frames/open-items` frames.open\_items.get](#get-apiframesopen-items-framesopen_itemsget)
  - [`GET /api/frames/runs-per-day` frames.runs\_per\_day.get](#get-apiframesruns-per-day-framesruns_per_dayget)
- [Area `issues`](#area-issues)
  - [`POST /api/issues/{id}/close` issues.close](#post-apiissuesidclose-issuesclose)
  - [`GET /api/issues/{id}` issues.get](#get-apiissuesid-issuesget)
  - [`POST /api/issues/{id}/labels` issues.labels](#post-apiissuesidlabels-issueslabels)
  - [`GET /api/issues` issues.list](#get-apiissues-issueslist)
  - [`POST /api/issues/{id}/reopen` issues.reopen](#post-apiissuesidreopen-issuesreopen)
- [Area `labels`](#area-labels)
  - [`GET /api/repositories/{id}/labels` labels.list](#get-apirepositoriesidlabels-labelslist)
- [Area `mutes`](#area-mutes)
  - [`GET /api/mutes` mutes.list](#get-apimutes-muteslist)
- [Area `needs`](#area-needs)
  - [`GET /api/needs` needs.list](#get-apineeds-needslist)
- [Area `owners`](#area-owners)
  - [`GET /api/owners` owners.list](#get-apiowners-ownerslist)
- [Area `pulls`](#area-pulls)
  - [`POST /api/pulls/{id}/arm` pulls.arm](#post-apipullsidarm-pullsarm)
  - [`POST /api/pulls/{id}/cancel-auto-merge` pulls.cancel\_auto\_merge](#post-apipullsidcancel-auto-merge-pullscancel_auto_merge)
  - [`POST /api/pulls/{id}/close` pulls.close](#post-apipullsidclose-pullsclose)
  - [`GET /api/pulls/{id}` pulls.get](#get-apipullsid-pullsget)
  - [`POST /api/pulls/{id}/labels` pulls.labels](#post-apipullsidlabels-pullslabels)
  - [`GET /api/pulls` pulls.list](#get-apipulls-pullslist)
  - [`POST /api/pulls/{id}/merge` pulls.merge](#post-apipullsidmerge-pullsmerge)
  - [`POST /api/pulls/{id}/reopen` pulls.reopen](#post-apipullsidreopen-pullsreopen)
  - [`POST /api/pulls/{id}/rerun-failed` pulls.rerun\_failed](#post-apipullsidrerun-failed-pullsrerun_failed)
- [Area `repositories`](#area-repositories)
  - [`GET /api/repositories` repositories.list](#get-apirepositories-repositorieslist)
- [Area `runs`](#area-runs)
  - [`POST /api/workflows/{id}/rerun-failed` runs.rerun\_failed](#post-apiworkflowsidrerun-failed-runsrerun_failed)
- [Area `status`](#area-status)
  - [`GET /api/status/codes` status.codes.get](#get-apistatuscodes-statuscodesget)
  - [`GET /api/status` status.get](#get-apistatus-statusget)
- [Area `workflows`](#area-workflows)
  - [`GET /api/workflows/{id}` workflows.get](#get-apiworkflowsid-workflowsget)
  - [`GET /api/workflows` workflows.list](#get-apiworkflows-workflowslist)
- [Shapes](#shapes)
  - [Shape `AcceptRequest`](#shape-acceptrequest)
  - [Shape `Account`](#shape-account)
  - [Shape `ActedRow`](#shape-actedrow)
  - [Shape `Action`](#shape-action)
  - [Shape `ActionConnection`](#shape-actionconnection)
  - [Shape `ActionList`](#shape-actionlist)
  - [Shape `ActionRow`](#shape-actionrow)
  - [Shape `ActionUnresolved`](#shape-actionunresolved)
  - [Shape `Alert`](#shape-alert)
  - [Shape `AlertList`](#shape-alertlist)
  - [Shape `AlertSort`](#shape-alertsort)
  - [Shape `ArmRequest`](#shape-armrequest)
  - [Shape `Band`](#shape-band)
  - [Shape `BandCounts`](#shape-bandcounts)
  - [Shape `BinsFrame`](#shape-binsframe)
  - [Shape `Capability`](#shape-capability)
  - [Shape `CategoriesFrame`](#shape-categoriesframe)
  - [Shape `CheckAnswer`](#shape-checkanswer)
  - [Shape `CheckCounts`](#shape-checkcounts)
  - [Shape `CheckOwner`](#shape-checkowner)
  - [Shape `CheckRequest`](#shape-checkrequest)
  - [Shape `Checks`](#shape-checks)
  - [Shape `Code`](#shape-code)
  - [Shape `CodeScanning`](#shape-codescanning)
  - [Shape `Condition`](#shape-condition)
  - [Shape `ConditionCodes`](#shape-conditioncodes)
  - [Shape `Connection`](#shape-connection)
  - [Shape `ConnectionList`](#shape-connectionlist)
  - [Shape `ConnectionRef`](#shape-connectionref)
  - [Shape `ConnectionStatus`](#shape-connectionstatus)
  - [Shape `Count`](#shape-count)
  - [Shape `Credential`](#shape-credential)
  - [Shape `Envelope.account_mismatch`](#shape-envelopeaccount_mismatch)
  - [Shape `Envelope.action_unresolved`](#shape-envelopeaction_unresolved)
  - [Shape `Envelope.base_changed`](#shape-envelopebase_changed)
  - [Shape `Envelope.checks_not_read`](#shape-envelopechecks_not_read)
  - [Shape `Envelope.connection_not_running`](#shape-envelopeconnection_not_running)
  - [Shape `Envelope.forge_unsupported`](#shape-envelopeforge_unsupported)
  - [Shape `Envelope.head_moved`](#shape-envelopehead_moved)
  - [Shape `Envelope.item_changed`](#shape-envelopeitem_changed)
  - [Shape `Envelope.merge_method_off`](#shape-envelopemerge_method_off)
  - [Shape `Envelope.merge_refused`](#shape-envelopemerge_refused)
  - [Shape `Envelope.queue_required`](#shape-envelopequeue_required)
  - [Shape `Envelope.repo_archived`](#shape-enveloperepo_archived)
  - [Shape `Envelope.repo_moved`](#shape-enveloperepo_moved)
  - [Shape `Envelope.stack_changed`](#shape-envelopestack_changed)
  - [Shape `Envelope.token_forbidden`](#shape-envelopetoken_forbidden)
  - [Shape `Envelope.wire_mismatch`](#shape-envelopewire_mismatch)
  - [Shape `EnvelopeField`](#shape-envelopefield)
  - [Shape `EnvelopeRange`](#shape-enveloperange)
  - [Shape `FacetCounts`](#shape-facetcounts)
  - [Shape `Facets`](#shape-facets)
  - [Shape `FactKind`](#shape-factkind)
  - [Shape `FactSpec`](#shape-factspec)
  - [Shape `Facts`](#shape-facts)
  - [Shape `Family`](#shape-family)
  - [Shape `FamilyRead`](#shape-familyread)
  - [Shape `ForgeInfo`](#shape-forgeinfo)
  - [Shape `FrameAxis`](#shape-frameaxis)
  - [Shape `FrameDays`](#shape-framedays)
  - [Shape `FrameEventKind`](#shape-frameeventkind)
  - [Shape `FrameNote`](#shape-framenote)
  - [Shape `FrameRef`](#shape-frameref)
  - [Shape `FrameSeries`](#shape-frameseries)
  - [Shape `FrameType`](#shape-frametype)
  - [Shape `From`](#shape-from)
  - [Shape `HeadRequest`](#shape-headrequest)
  - [Shape `Issue`](#shape-issue)
  - [Shape `IssueDetail`](#shape-issuedetail)
  - [Shape `IssueList`](#shape-issuelist)
  - [Shape `IssueSort`](#shape-issuesort)
  - [Shape `ItemKind`](#shape-itemkind)
  - [Shape `ItemRef`](#shape-itemref)
  - [Shape `Label`](#shape-label)
  - [Shape `LabelList`](#shape-labellist)
  - [Shape `LabelsRequest`](#shape-labelsrequest)
  - [Shape `Level`](#shape-level)
  - [Shape `Merge`](#shape-merge)
  - [Shape `MergeMethod`](#shape-mergemethod)
  - [Shape `MergePath`](#shape-mergepath)
  - [Shape `MergeRequest`](#shape-mergerequest)
  - [Shape `Mute`](#shape-mute)
  - [Shape `MuteList`](#shape-mutelist)
  - [Shape `Need`](#shape-need)
  - [Shape `NeedsList`](#shape-needslist)
  - [Shape `Offer`](#shape-offer)
  - [Shape `OfferAction`](#shape-offeraction)
  - [Shape `OpenCounts`](#shape-opencounts)
  - [Shape `Outcome`](#shape-outcome)
  - [Shape `Owner`](#shape-owner)
  - [Shape `OwnerConditions`](#shape-ownerconditions)
  - [Shape `OwnerItems`](#shape-owneritems)
  - [Shape `OwnerKind`](#shape-ownerkind)
  - [Shape `OwnerList`](#shape-ownerlist)
  - [Shape `OwnerRef`](#shape-ownerref)
  - [Shape `PinRequest`](#shape-pinrequest)
  - [Shape `ProblemSeverity`](#shape-problemseverity)
  - [Shape `Product`](#shape-product)
  - [Shape `Progress`](#shape-progress)
  - [Shape `Pull`](#shape-pull)
  - [Shape `PullDetail`](#shape-pulldetail)
  - [Shape `PullList`](#shape-pulllist)
  - [Shape `PullSort`](#shape-pullsort)
  - [Shape `Queue`](#shape-queue)
  - [Shape `QueueState`](#shape-queuestate)
  - [Shape `RangeUnit`](#shape-rangeunit)
  - [Shape `Read`](#shape-read)
  - [Shape `ReadState`](#shape-readstate)
  - [Shape `Reason`](#shape-reason)
  - [Shape `ReasonCode`](#shape-reasoncode)
  - [Shape `Repository`](#shape-repository)
  - [Shape `RepositoryList`](#shape-repositorylist)
  - [Shape `Run`](#shape-run)
  - [Shape `RunRequest`](#shape-runrequest)
  - [Shape `RunState`](#shape-runstate)
  - [Shape `SecuritySeverity`](#shape-securityseverity)
  - [Shape `SeriesFrame`](#shape-seriesframe)
  - [Shape `Stack`](#shape-stack)
  - [Shape `Stacked`](#shape-stacked)
  - [Shape `StatusAnswer`](#shape-statusanswer)
  - [Shape `TokenState`](#shape-tokenstate)
  - [Shape `Trigger`](#shape-trigger)
  - [Shape `Unresolved`](#shape-unresolved)
  - [Shape `Upstream`](#shape-upstream)
  - [Shape `WaitingFor`](#shape-waitingfor)
  - [Shape `WatchEndReason`](#shape-watchendreason)
  - [Shape `WatchEnded`](#shape-watchended)
  - [Shape `Workflow`](#shape-workflow)
  - [Shape `WorkflowDetail`](#shape-workflowdetail)
  - [Shape `WorkflowFilter`](#shape-workflowfilter)
  - [Shape `WorkflowList`](#shape-workflowlist)
  - [Shape `WorkflowSort`](#shape-workflowsort)
  - [Shape `WorkflowState`](#shape-workflowstate)

## Overview

The pull requests, issues, failing workflows and code-scanning alerts that wait on you across your forges, and the acts forge-scout sends on them.

## Shared concepts

### The error envelope

Every refusal is one JSON object of at most 65,536 bytes (`MaxEnvelopeBytes` in Go, `MAX_ENVELOPE_BYTES` in TypeScript), decoded from its bytes by the same rules in Go (`DecodeEnvelope`) and TypeScript (`decodeEnvelope`)\: UTF-8 text with no byte order mark, nested at most 10,000 deep, naming no member twice in any object ([RFC 7493](https://www.rfc-editor.org/rfc/rfc7493) section 2.3), and each integer member written as that integer, so `1.00000000000000001` is no `retry_after_ms`. A reader reads an error body to that budget at most and treats a longer one as a failed read; the binder cuts a refusal's `fields` to fit it. The budget is apart from any download limit.

Its members are\:

- `code`\: required, one or more lowercase ASCII letters, digits and `_`.
- `message`\: required, at most 4 KiB.
- `remediation`\: required, at most 4 KiB.
- `request_id`\: required, this request's id, except that a replayed answer keeps the first request's.
- `reason`\: optional, the same grammar as `code`, at most 64 bytes.
- `fields`\: optional, at most 100 entries of `path`, `code`, `message` and, only on code `range`, `range`\: `of` (`value`, `characters`, `bytes` or `items`) with optional `min` and `max`, integers within ±(2^53 - 1) and `min` at most `max`. The writer writes a `path` in errcode's grammar (dotted members, each an ASCII letter then letters, digits and `_` in the case the row declares, each with optional `[...]` elements of 1 to 128 bytes), a `code` that is one of errcode's eight field codes or a code of the row's union, and the `message` itself\: one fixed sentence per field code, or the row code's remediation.
- `retry_after_ms`\: optional, an integer from 0 to 2^53 - 1; `idempotency_in_flight` always carries it.
- `upstream`\: optional, `service` in the same grammar, `status` from 100 to 599, `message` at most 512 bytes.
- `detail`\: optional, the code's typed detail\: a JSON object with at most 100 members per object and 100 items per array, nested at most 8 deep (the detail itself is 1), at most 4 KiB as RFC 8785 encodes it, and every string, member names included, one line of at most 512 bytes.

A member present as `null` breaks its rule, and an unknown member is ignored. `internal_error` carries the message `internal error` and nothing else. A fault before a row's handler was called (a store lookup that panicked, a wiring bug, a reader's panic) answers `internal_not_run` (500, `no_effect`) instead, so `internal_error` always means the request may have run. A code answered before the binder read a `Keyed` row's idempotency slot carries `pre_lookup` beside `no_effect` in the document's `x-error-codes`\: it reports nothing about the key, so a resend under the same key may run. Until the binder reads the slot, a code without `pre_lookup` answers `internal_not_run`, and a row's own code is never `pre_lookup`. `upstream.message` is another service's text\: no code or remediation depends on it.

`outcome_unknown` (502) answers a write whose effect is not known\: it may have run, so the person reads its result before sending it again. A row's union holds it exactly when the row can answer it. On a `Keyed` row the binder answers it to a run whose outcome the store does not establish, and a resend under the key replays the record that run committed or runs once more; it is httpwire's own code, never kept from a handler. Whether a `Keyed` client resends under the same `Idempotency-Key` is the client's choice. Any other write answers it through an `Owners` mapping that sends a store's unknown-commit error to it. A row that records an outside write's state answers a success naming that state, never `outcome_unknown`.

`action_unresolved` (409, `no_effect`) is a handler's refusal of a press while an earlier act on the same object has no settled outcome (app API layer guide 4.7); httpwire never answers it on its own. Its detail, `ActionUnresolved` in Go, carries `action_id`, the row that holds that act's state, and `since`, the time of the press it waits on. The code has no fixed delay\: an answer carries `retry_after_ms` and `Retry-After` when the handler sets `Error.RetryAfter` to the time left in the act's bound. An app's catalog set may give it other words but not another detail type. A `Keyed` row's handler that answers it keeps it, so a resend under the key replays it.

### The wire version

Every answer carries `Wire-Version`, whatever a handler set. A write may send it too\: a write that names another one answers `wire_mismatch` (409), and so does a `Keyed` write naming none; any other request naming none passes. The binder answers `wire_mismatch` before any handler, so a client reads it as a refusal with `no_effect` and `pre_lookup` whatever the document says; any other answer to a write under another version is unknown to it.

The wire version is the first 16 lowercase hex characters of the SHA-256 of the committed document's bytes. Any edit to them moves it, a description's or the layout's included, so a docs-only release makes an open client reload once.

### Request ids

`X-Request-Id` goes both ways. An answer's id is the context's id, else a valid inbound one, else a fresh one; a `Keyed` row's request always gets a fresh one, never the inbound one. Every answer carries this request's id, whatever a handler set, and a refusal's `request_id` is the same id, except that a replayed answer keeps the first request's.

### Accounts

`Account-Expect` is a request header\: one sf-string naming the account the request was built for, `""` signed out. A malformed one, two field lines, one naming another account than the principal's, `""` from a principal that is not signed out (an API key included), any value from a principal with no account hint, or none on a session's write or on any write to a row that signs a principal in or out, answers `account_mismatch` (409); any other request naming none passes.

`Account-Hint` is an answer header\: an sf-string naming a protected row's session account, `""` for a key, on every answer written once the principal is resolved, a replay, the guard's refusal and `account_mismatch` included, whatever a handler set. A sign-in or sign-out answer names the account it leaves signed in. A `Public` row reads no account, so its other answers carry none, and the client keeps the hint it last read; so does an answer written before the principal is resolved (the client floor, routing, the cross-origin check) and `accounts_unavailable`.

### Request bodies

A row takes no request body, a JSON body or a bytes body of the media types its operation's `requestBody` lists. A bytes body is required\: an empty one answers `bad_body` (400) before the handler runs. One sent as another media type, or with two `Content-Type` field lines, answers `unsupported_media_type` (415); one declaring a length over the row's cap answers `body_too_large` (413) before the handler runs, and one that passes the cap while the handler reads it `upload_over_cap` (413, which may have run).

A JSON body is sent with `Content-Type: application/json` (a charset, if given, is `utf-8`); anything else answers `unsupported_media_type` (415). It must be one JSON value of UTF-8 text naming no member twice ([RFC 8259](https://www.rfc-editor.org/rfc/rfc8259) sections 4 and 8\: an unpaired surrogate escape is refused too), else `bad_body`; a Unicode noncharacter, literal or escaped, is admitted as sent. It is then decoded into the row's type, which admits no member the type does not declare, and a refusal there answers `invalid_body` (400). A path value outside its type answers `invalid_path` (404).

### Pages

A List row's query takes `cursor` (at most 1,416 bytes) and `limit` (1 to 200, 50 when absent). Its answer is\:

```json
{"items": [{"id": "j1"}, {"id": "j2"}], "offset": 2, "total": 5, "next_cursor": "...", "prev_cursor": "..."}
```

`offset` is the count of items before the page's first and `total` the count matching the query at this read, at most 999,999,999,999,999. `prev_cursor` is absent exactly when `offset` is 0, and `next_cursor` exactly when the page ends at `total`. A `prev_cursor` answers the `limit` items before the page in list order, or the first page when fewer precede it. The server refuses, as `internal_error`, a page that breaks these rules, a page holding more items than the request's `limit`, and a page with no items that names a `next_cursor`, which a client following cursors would read forever.

A cursor is a [go/sealed](https://github.com/cplieger/go/tree/main/sealed) value that expires in 24 hours\: its payload is a direction byte and a position of at most 1,024 bytes, so a cursor is at most `sealed.ExpiringLen(1 + 1,024)`, 1,416 bytes, and a URI holding one stays under the 8,000 octets RFC 9110 section 4.1 asks every recipient to support. A longer value is refused before it is opened. Its purpose binds it to the row, the values of the row's path wildcards, the query parameters other than the page's and the request headers the row declares, each as the request sent it, and the owner `WithCursorOwner` names, so every session of one person opens it on the same list and nobody else does. The sealer is `Derive("httpwire/v1")` of `WithSealer`'s, such as a key file's `Sealer`, so cursors outlive a restart, and the key file's `WithLongestTTL` bound needs no entry for them; without it, `New` derives from `sealed.NewEphemeral`, and cursors stop opening at a restart. A cursor that does not open answers `cursor_invalid`, and the client reads the list again from its first page. The derived sealer holds no previous key, so after a key rotation every open cursor answers `cursor_invalid`. A sealer that holds no key, such as the `Sealer` of a key file not yet created or already closed, answers every list read `sealing_key_unavailable` (503) before its handler runs, with a 5 s `Retry-After`; the code is `no_effect` and `pre_lookup`, and every `List` row's union holds it. No other row holds it\: a key lost after the check is a handler failure, `internal_error`.

`Seal` and `Open` use the same sealer for a handle bound to one purpose and one credential, which opens until the ttl `Seal` was given.

### Caching, waits and HTTP versions

Every answer carries `Cache-Control: no-store`, refusals, replays and bodiless answers included, whatever a handler set.

A refusal that carries a wait carries `Retry-After` in whole seconds, rounded up; the envelope's `retry_after_ms` gives the exact wait. A code whose catalog entry has a delay always carries that one\: 5 seconds for `store_unavailable`, `accounts_unavailable` and `sealing_key_unavailable`, 60 for `idempotency_store_full`.

A row may also take request headers of its own, each an `in: header` parameter of its operation. A header name matches in any case. Each takes one value, and a required one missing, one sent twice, or a value outside its schema answers `bad_header` (400) with no `fields`, since a header name is never a field path. No row takes `Wire-Version`, `Account-Expect`, `X-Request-Id`, `Idempotency-Key`, `If-Match`, `If-None-Match`, a credential, body framing or connection header, or the client version header as its own.

A `Raw` row answers over HTTP/1.1 or HTTP/2 only\: an HTTP/1.0 request to one answers `http11_required` (426, `no_effect` and `pre_lookup`) with `Upgrade: HTTP/1.1` and `Connection: Upgrade, close`, since HTTP/1.0 reads a closed connection as the answer's end and a cut download would read as whole. Every other row serves HTTP/1.0.

### How the TypeScript client reads an answer

`clientRequest` answers by the first of these rules that applies, and a failure is returned, never thrown.

#### Rule 1

`invalid`, with nothing sent\: an `undefined` spec; a spec whose method and path, as URL parsing resolves it with its dot segments, do not match its `route` (a HEAD matches its GET row's route, each `{name}` one non-empty segment, the path on the page's origin without userinfo); an `answers` status outside 2xx, `ifNoneMatch` on a method other than GET, a header `Headers` refuses, one named twice in any case, or one the transport sets; `replay` on a GET or HEAD, beside `setsAccount` or `ifNoneMatch`, or with a bytes body or answer; a spec with `replay` and no `opts.key` or one that is not 22 to 255 base64url characters, or without `replay` and with an `opts.key`; a `wire` that is not 16 lowercase hex digits; and an `opts.expect` that is no sf-string.

#### Rule 2

`network`, `timeout`, `cancelled`\: `network` and `timeout` mean no answer arrived; `cancelled` is the caller's signal firing, or an answer discarded because the signed-in account changed during the call (any answer to a read, or a write's 2xx or 3xx). `sent` is false only when the signal or the timeout had already fired before `fetch` was called; on a write, `sent: true` leaves the outcome unknown.

#### Rule 3

A redirect, either the browser's opaque one (the status-0 answer with no headers that is all `redirect: "manual"` lets a script see) or the 301, 302, 303, 307 or 308 itself in a runtime that does not filter it, such as Node\: `unexpected`, status 0.

#### Rule 4

Authority, before any success, 304 or envelope. Rules 5 to 7 read only an answer carrying a well-formed `Wire-Version`, which on a write must equal the spec's `wire` it sent. An answer with none, a malformed one, two combined (`a, b`), or on a write one other than the spec's `wire`, is `unexpected` with its status, a 304 or an envelope included. The one exception is a write's JSON 409 under another well-formed version whose envelope's code is `wire_mismatch`\: the binder answers it before any handler under every version, so it is `http` and the write ran nothing. A well-formed other version on a GET or HEAD is accepted and tells the page a new API version is out.

#### Rule 5

304 to a spec carrying `ifNoneMatch` (sent as `If-None-Match`)\: `{ok: true, status: 304, notModified: true, headers}`, before any success check or body read. A 304 to any other spec is `decode`.

#### Rule 6

A 2xx in `spec.answers`\: its body is decoded with `decode(body, response.status)`, read as `answers` declares for that status\: a `Blob` for `bytes`, the parsed JSON for `json`, `undefined` for `none`, which must be empty. A `types` entry carries no parameters, and the transport compares a media type by type and subtype alone. JSON is read as UTF-8 with a fatal decoder and refused when it names a member twice or holds a number token that rounds onto an integer it does not spell (`9007199254740993`). A wrong media type or a `decode` that throws is `decode`.

#### Rule 7

A 4xx or 5xx envelope\: `http` when `spec.codes` lists its code and `refused` otherwise, keeping its status, code and envelope. An `http` result also carries the envelope's `upstream` and `detail` when the envelope has them, and never invents one it lacks.

#### Rule 8

Any other 4xx or 5xx\: `unexpected`, with its status.

#### Rule 9

Anything else, such as an undeclared 2xx or a 300\: `decode`.

#### Body reads that fail

A body read that fails after the headers, under rule 6 or 7, is `truncated`, or `cancelled` or `timeout` when the caller's signal or the timeout aborted it.

## Area `actions`

The action log\: every act pressed, with its outcome.

### `GET /api/actions` actions.list

List the action log

Every act pressed, newest first, with its target, its outcome and, for a forge write, its bound. id answers one row by its id, or no row.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of actions.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | query | no | string | `1` to `512` bytes | |
| `q` | query | no | string | `1` to `256` bytes | |
| `outcome` | query | no | array of [`Outcome`](#shape-outcome) | `0` to `5` items; unique items; one name=value per element | |
| `by` | query | no | array of string | `0` to `50` items; unique items; one name=value per element | |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of actions.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ActionList`](#shape-actionlist) |

Errors of actions.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `alerts`

Code-scanning alerts on GitHub.

### `GET /api/alerts` alerts.list

List code-scanning alerts

Open code-scanning alerts on GitHub, with the security and problem severities as GitHub sent them.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of alerts.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `sort` | query | no | [`AlertSort`](#shape-alertsort) | | |
| `security_severity` | query | no | array of [`SecuritySeverity`](#shape-securityseverity) | `0` to `5` items; unique items; one name=value per element | |
| `problem_severity` | query | no | array of [`ProblemSeverity`](#shape-problemseverity) | `0` to `4` items; unique items; one name=value per element | |
| `tool` | query | no | array of string | `0` to `20` items; unique items; one name=value per element | |
| `repo` | query | no | string | `1` to `1024` bytes | |
| `q` | query | no | string | `1` to `256` bytes | |
| `muted` | query | no | boolean | | |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of alerts.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`AlertList`](#shape-alertlist) |

Errors of alerts.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `api`

This API's own description\: its OpenAPI document, its reference and its RFC 9727 catalog.

### `GET /api/.well-known/api-catalog` api.catalog.get

Read the API catalog

Answers the RFC 9727 API catalog, which links this API's document and reference.

Access\: public\: no credential

Answers of api.catalog.get

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `application/linkset+json` |

Errors of api.catalog.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 426 | `http11_required` | yes | yes | | [the error envelope](#the-error-envelope) | Retry over HTTP/1.1 or HTTP/2. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |

### `GET /api/openapi.json` api.document.get

Read the API document

Answers the OpenAPI document this API checks its requests and answers against.

Access\: public\: no credential

Answers of api.document.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON any JSON value |

Errors of api.document.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 426 | `http11_required` | yes | yes | | [the error envelope](#the-error-envelope) | Retry over HTTP/1.1 or HTTP/2. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |

### `GET /api/reference` api.reference.get

Read the API reference

Answers the reference page rendered from this API's OpenAPI document.

Access\: public\: no credential

Answers of api.reference.get

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `text/html` |

Errors of api.reference.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 426 | `http11_required` | yes | yes | | [the error envelope](#the-error-envelope) | Retry over HTTP/1.1 or HTTP/2. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |

## Area `connections`

The forge connections and their tokens' tests.

### `POST /api/connections/{id}/accept-account` connections.accept\_account

Use this account

Makes the account the connection's new token acts as, which account\_changed shows, its recorded account. Only a person with a recent sign-in may\: an API key never accepts another outbound account. A repeat finds no account waiting and answers `account_not_held`, changing nothing.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-forge_scout_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; never by an API key. Actions\: `outbound_connect`.

Request body\: JSON [`AcceptRequest`](#shape-acceptrequest)

Parameters of connections.accept\_account

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `64` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.accept\_account

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Connection`](#shape-connection) |

Errors of connections.accept\_account

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_recent_auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Confirm it is you to continue. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `person_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs a person's signed-in session. |
| 404 | `connection_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read connections.list again; no connection has this id. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `account_not_held` | yes | no | | [the error envelope](#the-error-envelope) | Read the connection again; it is not waiting for that account to be accepted. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `POST /api/connections/check` connections.check

Test a connection

Tests an address with a new token, or a stored entry's token at its stored address, and answers the product, the account, the token kind, the owners it reaches and what it can do. It saves nothing, so a repeat only tests again.

Access\: an API key with scope `admin`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `admin` or `key` (HTTP bearer) with scope `admin`

Request body\: JSON [`CheckRequest`](#shape-checkrequest)

Parameters of connections.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CheckAnswer`](#shape-checkanswer) |

Errors of connections.check

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `connection_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read connections.list again; no connection has this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `token_forbidden` | yes | no | | [the error envelope](#the-error-envelope) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 422 | `token_required_for_address` | yes | no | | [the error envelope](#the-error-envelope) | Send a token with the check\: a stored token is tested only at its stored address. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/connections/{id}` connections.get

Read one connection

A connection as connections.list gives it.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of connections.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `64` bytes | |

Answers of connections.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Connection`](#shape-connection) |

Errors of connections.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `connection_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read connections.list again; no connection has this id. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/connections` connections.list

List connections

Each connection's settings entry\: its name, address, owners and code-scanning options, its account and token kind, and its token as `set`, `unreadable` or `not_set`, never its value.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of connections.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of connections.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ConnectionList`](#shape-connectionlist) |

Errors of connections.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `frames`

The charts of the Statistics page, each a chart frame.

### `GET /api/frames/code-scanning-severity` frames.code\_scanning\_severity.get

Chart code-scanning severity

Open code-scanning alerts by security severity.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Answers of frames.code\_scanning\_severity.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CategoriesFrame`](#shape-categoriesframe) |

Errors of frames.code\_scanning\_severity.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/frames/failing-repositories` frames.failing\_repositories.get

Chart the failing repositories

The 10 repositories with the most failed default-branch runs over the last 7, 30 or 90 days, as days names (30 when absent).

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of frames.failing\_repositories.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `days` | query | no | [`FrameDays`](#shape-framedays) | | |

Answers of frames.failing\_repositories.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CategoriesFrame`](#shape-categoriesframe) |

Errors of frames.failing\_repositories.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/frames/open-items` frames.open\_items.get

Chart open items

Open items per kind and the waiting reasons over the last 7, 30 or 90 days, as days names (30 when absent).

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of frames.open\_items.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `days` | query | no | [`FrameDays`](#shape-framedays) | | |

Answers of frames.open\_items.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SeriesFrame`](#shape-seriesframe) |

Errors of frames.open\_items.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/frames/runs-per-day` frames.runs\_per\_day.get

Chart runs per day

Runs finished per day by result, in the time zone the days were cut in, over the last 7, 30 or 90 days, as days names (30 when absent).

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of frames.runs\_per\_day.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `days` | query | no | [`FrameDays`](#shape-framedays) | | |

Answers of frames.runs\_per\_day.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`BinsFrame`](#shape-binsframe) |

Errors of frames.runs\_per\_day.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

## Area `issues`

Open issues, and the acts forge-scout sends on them.

### `POST /api/issues/{id}/close` issues.close

Close an issue

Closes the issue. A repeat changes nothing on any forge.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Parameters of issues.close

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of issues.close

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of issues.close

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `connection_not_running` | yes | no | | [the error envelope](#the-error-envelope) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `item_changed` | yes | no | | [the error envelope](#the-error-envelope) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [the error envelope](#the-error-envelope) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [the error envelope](#the-error-envelope) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [the error envelope](#the-error-envelope) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/issues/{id}` issues.get

Read one issue

An issue as issues.list gives it, with its description.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of issues.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |

Answers of issues.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`IssueDetail`](#shape-issuedetail) |

Errors of issues.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `POST /api/issues/{id}/labels` issues.labels

Change an issue's labels

Adds 1 to 20 labels or removes one, in one write. A repeat changes nothing; naming both or neither answers `invalid_body`.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Request body\: JSON [`LabelsRequest`](#shape-labelsrequest)

Parameters of issues.labels

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of issues.labels

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of issues.labels

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `connection_not_running` | yes | no | | [the error envelope](#the-error-envelope) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `item_changed` | yes | no | | [the error envelope](#the-error-envelope) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [the error envelope](#the-error-envelope) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [the error envelope](#the-error-envelope) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [the error envelope](#the-error-envelope) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 422 | `label_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Pick a label from labels.list for the item's repository. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/issues` issues.list

List open issues

Open issues with their labels, comments, reasons and offers. idle keeps the issues past the idle setting's days.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of issues.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `sort` | query | no | [`IssueSort`](#shape-issuesort) | | |
| `idle` | query | no | boolean | | |
| `author` | query | no | string | at most `4096` bytes | |
| `from` | query | no | array of [`From`](#shape-from) | `0` to `3` items; unique items; one name=value per element | |
| `label` | query | no | array of string | `0` to `50` items; unique items; one name=value per element | |
| `waiting` | query | no | array of [`ReasonCode`](#shape-reasoncode) | `0` to `7` items; unique items; one name=value per element | |
| `repo` | query | no | string | `1` to `1024` bytes | |
| `q` | query | no | string | `1` to `256` bytes | |
| `muted` | query | no | boolean | | |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of issues.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`IssueList`](#shape-issuelist) |

Errors of issues.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

### `POST /api/issues/{id}/reopen` issues.reopen

Reopen an issue

Reopens a closed issue. A repeat changes nothing on any forge.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Parameters of issues.reopen

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of issues.reopen

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of issues.reopen

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `connection_not_running` | yes | no | | [the error envelope](#the-error-envelope) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `item_changed` | yes | no | | [the error envelope](#the-error-envelope) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [the error envelope](#the-error-envelope) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [the error envelope](#the-error-envelope) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [the error envelope](#the-error-envelope) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

## Area `labels`

Each repository's labels, which a label change picks from.

### `GET /api/repositories/{id}/labels` labels.list

List a repository's labels

The labels of one repository, which a label change picks from.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of labels.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of labels.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`LabelList`](#shape-labellist) |

Errors of labels.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 404 | `repository_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read repositories.list again; forge-scout no longer reads a repository with this id. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `mutes`

The reasons the person muted.

### `GET /api/mutes` mutes.list

List mutes

The muted reasons, newest first, each with its item and the item's repository path.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of mutes.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `reason` | query | no | array of [`ReasonCode`](#shape-reasoncode) | `0` to `7` items; unique items; one name=value per element | |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of mutes.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`MuteList`](#shape-mutelist) |

Errors of mutes.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `needs`

What waits on the person\: one row per reason an item holds, most urgent first.

### `GET /api/needs` needs.list

List what waits on you

One row per waiting reason, an item holding two being two rows\: by band, then by how long the reason has held, oldest first. q searches titles and repository paths, and new keeps the reasons raised since the person last left Needs you.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of needs.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `new` | query | no | boolean | | |
| `band` | query | no | array of [`Band`](#shape-band) | `0` to `3` items; unique items; one name=value per element | |
| `kind` | query | no | array of [`ItemKind`](#shape-itemkind) | `0` to `4` items; unique items; one name=value per element | |
| `repo` | query | no | string | `1` to `1024` bytes | |
| `q` | query | no | string | `1` to `256` bytes | |
| `muted` | query | no | boolean | | |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of needs.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`NeedsList`](#shape-needslist) |

Errors of needs.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `owners`

The owners listed in Settings, whose ids every list's `owner` filter takes.

### `GET /api/owners` owners.list

List owners

Each owner listed in Settings, with the connections listing it and its counts. Its ids are the values of every list's owner filter; an owner that never resolved is in no filter's choices, and a filter naming it answers no rows.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of owners.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of owners.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`OwnerList`](#shape-ownerlist) |

Errors of owners.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `pulls`

Open pull requests, and the acts forge-scout sends on them.

### `POST /api/pulls/{id}/arm` pulls.arm

Merge when checks pass

Sets the pull request to merge once its checks pass, at the confirmed head and base. A repeat after a lost answer meets the act's own row.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Request body\: JSON [`ArmRequest`](#shape-armrequest)

Parameters of pulls.arm

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of pulls.arm

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of pulls.arm

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [`Envelope.account_mismatch`](#shape-envelopeaccount_mismatch) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `action_unresolved` | yes | no | | [`Envelope.action_unresolved`](#shape-envelopeaction_unresolved) | An earlier action on this object has not settled. Read the action the detail names, then act again once it settles. |
| 409 | `base_changed` | yes | no | | [`Envelope.base_changed`](#shape-envelopebase_changed) | Read the pull request again and review its new base before merging. |
| 409 | `checks_not_read` | yes | no | | [`Envelope.checks_not_read`](#shape-envelopechecks_not_read) | Wait for the next read of the item's checks, then send it again. |
| 409 | `connection_not_running` | yes | no | | [`Envelope.connection_not_running`](#shape-envelopeconnection_not_running) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `forge_unsupported` | yes | no | | [`Envelope.forge_unsupported`](#shape-envelopeforge_unsupported) | This forge cannot do this; do it on the forge itself. |
| 409 | `head_moved` | yes | no | | [`Envelope.head_moved`](#shape-envelopehead_moved) | Read the pull request again and review its new head before acting. |
| 409 | `item_changed` | yes | no | | [`Envelope.item_changed`](#shape-envelopeitem_changed) | Read the item again; it changed on its forge. |
| 409 | `merge_method_off` | yes | no | | [`Envelope.merge_method_off`](#shape-envelopemerge_method_off) | Merge with a method the repository allows, or with none where a queue picks it. |
| 409 | `merge_refused` | yes | no | | [`Envelope.merge_refused`](#shape-envelopemerge_refused) | The forge refused the merge; open the pull request on its forge to see why. |
| 409 | `queue_required` | yes | no | | [`Envelope.queue_required`](#shape-envelopequeue_required) | Read the pull request again and confirm the merge queue or train form. |
| 409 | `repo_archived` | yes | no | | [`Envelope.repo_archived`](#shape-enveloperepo_archived) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [`Envelope.repo_moved`](#shape-enveloperepo_moved) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `stack_changed` | yes | no | | [`Envelope.stack_changed`](#shape-envelopestack_changed) | The pull request sits in a stack now; merge it on its forge. |
| 409 | `token_forbidden` | yes | no | | [`Envelope.token_forbidden`](#shape-envelopetoken_forbidden) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [`Envelope.wire_mismatch`](#shape-envelopewire_mismatch) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 422 | `latest_head_required` | yes | no | | [the error envelope](#the-error-envelope) | Confirm that the merge takes the latest commit once checks pass, then send latest\_head true. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `POST /api/pulls/{id}/cancel-auto-merge` pulls.cancel\_auto\_merge

Cancel merge when checks pass

Cancels the armed merge at the head and base the row showed armed; a cancel the forge finds nothing armed for changes nothing.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Request body\: JSON [`PinRequest`](#shape-pinrequest)

Parameters of pulls.cancel\_auto\_merge

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of pulls.cancel\_auto\_merge

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of pulls.cancel\_auto\_merge

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [`Envelope.account_mismatch`](#shape-envelopeaccount_mismatch) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `action_unresolved` | yes | no | | [`Envelope.action_unresolved`](#shape-envelopeaction_unresolved) | An earlier action on this object has not settled. Read the action the detail names, then act again once it settles. |
| 409 | `base_changed` | yes | no | | [`Envelope.base_changed`](#shape-envelopebase_changed) | Read the pull request again and review its new base before merging. |
| 409 | `connection_not_running` | yes | no | | [`Envelope.connection_not_running`](#shape-envelopeconnection_not_running) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `forge_unsupported` | yes | no | | [`Envelope.forge_unsupported`](#shape-envelopeforge_unsupported) | This forge cannot do this; do it on the forge itself. |
| 409 | `head_moved` | yes | no | | [`Envelope.head_moved`](#shape-envelopehead_moved) | Read the pull request again and review its new head before acting. |
| 409 | `item_changed` | yes | no | | [`Envelope.item_changed`](#shape-envelopeitem_changed) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [`Envelope.repo_archived`](#shape-enveloperepo_archived) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [`Envelope.repo_moved`](#shape-enveloperepo_moved) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [`Envelope.token_forbidden`](#shape-envelopetoken_forbidden) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [`Envelope.wire_mismatch`](#shape-envelopewire_mismatch) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `POST /api/pulls/{id}/close` pulls.close

Close a pull request

Closes the pull request. A repeat changes nothing on any forge.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Parameters of pulls.close

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of pulls.close

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of pulls.close

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `connection_not_running` | yes | no | | [the error envelope](#the-error-envelope) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `item_changed` | yes | no | | [the error envelope](#the-error-envelope) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [the error envelope](#the-error-envelope) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [the error envelope](#the-error-envelope) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [the error envelope](#the-error-envelope) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/pulls/{id}` pulls.get

Read one pull request

A pull request as pulls.list gives it, with its description and its checks counted by verdict.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of pulls.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |

Answers of pulls.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PullDetail`](#shape-pulldetail) |

Errors of pulls.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `POST /api/pulls/{id}/labels` pulls.labels

Change a pull request's labels

Adds 1 to 20 labels or removes one, in one write. A repeat changes nothing; naming both or neither answers `invalid_body`.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Request body\: JSON [`LabelsRequest`](#shape-labelsrequest)

Parameters of pulls.labels

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of pulls.labels

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of pulls.labels

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `connection_not_running` | yes | no | | [the error envelope](#the-error-envelope) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `item_changed` | yes | no | | [the error envelope](#the-error-envelope) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [the error envelope](#the-error-envelope) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [the error envelope](#the-error-envelope) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [the error envelope](#the-error-envelope) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 422 | `label_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Pick a label from labels.list for the item's repository. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/pulls` pulls.list

List open pull requests

Open pull requests with their checks, merge state, queue, stack, reasons, offers and unresolved act. q searches titles and repository paths.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of pulls.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `sort` | query | no | [`PullSort`](#shape-pullsort) | | |
| `draft` | query | no | boolean | | |
| `author` | query | no | string | at most `4096` bytes | |
| `from` | query | no | array of [`From`](#shape-from) | `0` to `3` items; unique items; one name=value per element | |
| `label` | query | no | array of string | `0` to `50` items; unique items; one name=value per element | |
| `checks` | query | no | array of [`Checks`](#shape-checks) | `0` to `6` items; unique items; one name=value per element | |
| `merge` | query | no | array of [`Merge`](#shape-merge) | `0` to `8` items; unique items; one name=value per element | |
| `waiting` | query | no | array of [`ReasonCode`](#shape-reasoncode) | `0` to `7` items; unique items; one name=value per element | |
| `repo` | query | no | string | `1` to `1024` bytes | |
| `q` | query | no | string | `1` to `256` bytes | |
| `muted` | query | no | boolean | | |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of pulls.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PullList`](#shape-pulllist) |

Errors of pulls.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

### `POST /api/pulls/{id}/merge` pulls.merge

Merge a pull request

Merges at the head and base the person confirmed, or adds the pull request to its merge queue or train when path names it. A repeat after a lost answer meets the act's own row\: forge-scout re-reads and never sends it twice.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Request body\: JSON [`MergeRequest`](#shape-mergerequest)

Parameters of pulls.merge

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of pulls.merge

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of pulls.merge

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [`Envelope.account_mismatch`](#shape-envelopeaccount_mismatch) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `action_unresolved` | yes | no | | [`Envelope.action_unresolved`](#shape-envelopeaction_unresolved) | An earlier action on this object has not settled. Read the action the detail names, then act again once it settles. |
| 409 | `base_changed` | yes | no | | [`Envelope.base_changed`](#shape-envelopebase_changed) | Read the pull request again and review its new base before merging. |
| 409 | `checks_not_read` | yes | no | | [`Envelope.checks_not_read`](#shape-envelopechecks_not_read) | Wait for the next read of the item's checks, then send it again. |
| 409 | `connection_not_running` | yes | no | | [`Envelope.connection_not_running`](#shape-envelopeconnection_not_running) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `forge_unsupported` | yes | no | | [`Envelope.forge_unsupported`](#shape-envelopeforge_unsupported) | This forge cannot do this; do it on the forge itself. |
| 409 | `head_moved` | yes | no | | [`Envelope.head_moved`](#shape-envelopehead_moved) | Read the pull request again and review its new head before acting. |
| 409 | `item_changed` | yes | no | | [`Envelope.item_changed`](#shape-envelopeitem_changed) | Read the item again; it changed on its forge. |
| 409 | `merge_method_off` | yes | no | | [`Envelope.merge_method_off`](#shape-envelopemerge_method_off) | Merge with a method the repository allows, or with none where a queue picks it. |
| 409 | `merge_refused` | yes | no | | [`Envelope.merge_refused`](#shape-envelopemerge_refused) | The forge refused the merge; open the pull request on its forge to see why. |
| 409 | `queue_required` | yes | no | | [`Envelope.queue_required`](#shape-envelopequeue_required) | Read the pull request again and confirm the merge queue or train form. |
| 409 | `repo_archived` | yes | no | | [`Envelope.repo_archived`](#shape-enveloperepo_archived) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [`Envelope.repo_moved`](#shape-enveloperepo_moved) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `stack_changed` | yes | no | | [`Envelope.stack_changed`](#shape-envelopestack_changed) | The pull request sits in a stack now; merge it on its forge. |
| 409 | `token_forbidden` | yes | no | | [`Envelope.token_forbidden`](#shape-envelopetoken_forbidden) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [`Envelope.wire_mismatch`](#shape-envelopewire_mismatch) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `POST /api/pulls/{id}/reopen` pulls.reopen

Reopen a pull request

Reopens a closed pull request that was not merged. A repeat changes nothing on any forge.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Parameters of pulls.reopen

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of pulls.reopen

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of pulls.reopen

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `connection_not_running` | yes | no | | [the error envelope](#the-error-envelope) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `item_changed` | yes | no | | [the error envelope](#the-error-envelope) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [the error envelope](#the-error-envelope) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [the error envelope](#the-error-envelope) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [the error envelope](#the-error-envelope) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `POST /api/pulls/{id}/rerun-failed` pulls.rerun\_failed

Re-run failed checks

Re-runs the failed checks of the head the row showed. A repeat after a lost answer meets the act's own row.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Request body\: JSON [`HeadRequest`](#shape-headrequest)

Parameters of pulls.rerun\_failed

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of pulls.rerun\_failed

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of pulls.rerun\_failed

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [`Envelope.account_mismatch`](#shape-envelopeaccount_mismatch) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `action_unresolved` | yes | no | | [`Envelope.action_unresolved`](#shape-envelopeaction_unresolved) | An earlier action on this object has not settled. Read the action the detail names, then act again once it settles. |
| 409 | `checks_not_read` | yes | no | | [`Envelope.checks_not_read`](#shape-envelopechecks_not_read) | Wait for the next read of the item's checks, then send it again. |
| 409 | `connection_not_running` | yes | no | | [`Envelope.connection_not_running`](#shape-envelopeconnection_not_running) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `forge_unsupported` | yes | no | | [`Envelope.forge_unsupported`](#shape-envelopeforge_unsupported) | This forge cannot do this; do it on the forge itself. |
| 409 | `head_moved` | yes | no | | [`Envelope.head_moved`](#shape-envelopehead_moved) | Read the pull request again and review its new head before acting. |
| 409 | `item_changed` | yes | no | | [`Envelope.item_changed`](#shape-envelopeitem_changed) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [`Envelope.repo_archived`](#shape-enveloperepo_archived) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [`Envelope.repo_moved`](#shape-enveloperepo_moved) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [`Envelope.token_forbidden`](#shape-envelopetoken_forbidden) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [`Envelope.wire_mismatch`](#shape-envelopewire_mismatch) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

## Area `repositories`

The repositories forge-scout reads.

### `GET /api/repositories` repositories.list

List repositories

The repositories forge-scout reads, each with its owner, current path, open counts, the families its token cannot read and its Refresh offer.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of repositories.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `q` | query | no | string | `1` to `256` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of repositories.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RepositoryList`](#shape-repositorylist) |

Errors of repositories.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Area `runs`

Workflow runs, which a re-run acts on.

### `POST /api/workflows/{id}/rerun-failed` runs.rerun\_failed

Re-run failed jobs

Re-runs the failed jobs of the workflow's newest judged run, which run\_id names. A repeat after a lost answer meets the act's own row.

Access\: an API key with scope `operate`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `operate` or `key` (HTTP bearer) with scope `operate`

Request body\: JSON [`RunRequest`](#shape-runrequest)

Parameters of runs.rerun\_failed

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of runs.rerun\_failed

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Action`](#shape-action) |

Errors of runs.rerun\_failed

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [`Envelope.account_mismatch`](#shape-envelopeaccount_mismatch) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 409 | `action_unresolved` | yes | no | | [`Envelope.action_unresolved`](#shape-envelopeaction_unresolved) | An earlier action on this object has not settled. Read the action the detail names, then act again once it settles. |
| 409 | `connection_not_running` | yes | no | | [`Envelope.connection_not_running`](#shape-envelopeconnection_not_running) | Clear the condition that stops the item's connection, shown in status.get, then send the request again. |
| 409 | `forge_unsupported` | yes | no | | [`Envelope.forge_unsupported`](#shape-envelopeforge_unsupported) | This forge cannot do this; do it on the forge itself. |
| 409 | `item_changed` | yes | no | | [`Envelope.item_changed`](#shape-envelopeitem_changed) | Read the item again; it changed on its forge. |
| 409 | `repo_archived` | yes | no | | [`Envelope.repo_archived`](#shape-enveloperepo_archived) | The repository is archived on its forge; nothing can change in it. |
| 409 | `repo_moved` | yes | no | | [`Envelope.repo_moved`](#shape-enveloperepo_moved) | Send the request again with the same id once forge-scout has read the repository's new path. |
| 409 | `token_forbidden` | yes | no | | [`Envelope.token_forbidden`](#shape-envelopetoken_forbidden) | Replace the connection's token in Settings with one that can do this. |
| 409 | `wire_mismatch` | yes | yes | | [`Envelope.wire_mismatch`](#shape-envelopewire_mismatch) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 502 | `forge_unavailable` | yes | no | | [the error envelope](#the-error-envelope) | The forge is not answering; send the request again later. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

## Area `status`

The header status every screen draws\: each connection's state and conditions, and the counts of what waits.

### `GET /api/status/codes` status.codes.get

List the condition codes

The closed list of condition codes status.get can answer, each with its level, subject, urgency and facts. It changes only with a release.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Answers of status.codes.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ConditionCodes`](#shape-conditioncodes) |

Errors of status.codes.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/status` status.get

Read the header status

Each connection with its account, token kind, owners, conditions, read record per family, cycle times and forge; the app's own conditions; the waiting reasons by band; the items the exclusion rules leave out; and Refresh now's offer.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Answers of status.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`StatusAnswer`](#shape-statusanswer) |

Errors of status.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

## Area `workflows`

CI workflows on each repository's default branch, with their recent runs.

### `GET /api/workflows/{id}` workflows.get

Read one workflow

A workflow as workflows.list gives it, with its 10 newest merge-queue runs apart.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of workflows.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | `1` to `512` bytes | |

Answers of workflows.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`WorkflowDetail`](#shape-workflowdetail) |

Errors of workflows.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `item_unknown` | yes | no | | [the error envelope](#the-error-envelope) | Read the list again; forge-scout no longer holds an item with this id. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |

### `GET /api/workflows` workflows.list

List workflows

Workflows by state, each with its failing streak, failing since and its last 10 judged runs; a merge-queue run is never judged.

Access\: an API key with scope `read`

Credentials\: `session` (cookie `__Host-forge_scout_session`) with scope `read` or `key` (HTTP bearer) with scope `read`

Parameters of workflows.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `state` | query | no | [`WorkflowFilter`](#shape-workflowfilter) | | |
| `sort` | query | no | [`WorkflowSort`](#shape-workflowsort) | | |
| `repo` | query | no | string | `1` to `1024` bytes | |
| `q` | query | no | string | `1` to `256` bytes | |
| `muted` | query | no | boolean | | |
| `owner` | query | no | array of string | `0` to `100` items; unique items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of workflows.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`WorkflowList`](#shape-workflowlist) |

Errors of workflows.list

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `auth_bad_request` | yes | yes | | [the error envelope](#the-error-envelope) | The request is malformed. |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `cursor_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 401 | `auth_invalid_credentials` | yes | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| 401 | `auth_key_invalid` | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| 401 | `auth_required` | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| 401 | `auth_session_expired` | yes | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| 403 | `auth_forbidden` | yes | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| 403 | `auth_scope_required` | yes | yes | | [the error envelope](#the-error-envelope) | The key lacks the required scope. |
| 403 | `host_not_allowed` | yes | no | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `account_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| 429 | `rate_limited` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `auth_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| 503 | `sealing_key_unavailable` | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |

## Shapes

### Shape `AcceptRequest`

A member not listed here is refused.

Members of AcceptRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `account` | integer | yes | `1` to `9007199254740991` |

### Shape `Account`

An answer may carry members not listed here; a client ignores them.

Members of Account

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `login` | string | yes | at most `4096` bytes |

### Shape `ActedRow`

Type\: one of `"pulls.merge"`, `"pulls.arm"`, `"pulls.cancel_auto_merge"`, `"pulls.rerun_failed"`, `"runs.rerun_failed"`

### Shape `Action`

An answer may carry members not listed here; a client ignores them.

Members of Action

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `action` | [`ActionRow`](#shape-actionrow) | yes | |
| `blocking` | boolean | yes | |
| `bound_at` | string or null | yes | format `"date-time"` |
| `bound_passed` | boolean | yes | |
| `by` | string | yes | `1` to `64` bytes |
| `by_label` | string | yes | at most `4096` bytes |
| `connection` | [`ActionConnection`](#shape-actionconnection) or null | yes | |
| `id` | string | yes | `1` to `512` bytes |
| `next_check_at` | string or null | yes | format `"date-time"` |
| `outcome` | [`Outcome`](#shape-outcome) | yes | |
| `path_then` | string or null | yes | `1` to `1024` bytes |
| `sent_at` | string | yes | format `"date-time"` |
| `target` | [`ItemRef`](#shape-itemref) or null | yes | |
| `watch_ended` | [`WatchEnded`](#shape-watchended) or null | yes | |

### Shape `ActionConnection`

An answer may carry members not listed here; a client ignores them.

Members of ActionConnection

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `id` | string | yes | `1` to `64` bytes |
| `name_then` | string | yes | at most `4096` bytes |

### Shape `ActionList`

An answer may carry members not listed here; a client ignores them.

Members of ActionList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count_state` | [`Read`](#shape-read) | yes | |
| `facets` | [`Facets`](#shape-facets) or null | yes | |
| `items` | array of [`Action`](#shape-action) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `ActionRow`

Type\: one of `"pulls.merge"`, `"pulls.arm"`, `"pulls.cancel_auto_merge"`, `"pulls.close"`, `"pulls.reopen"`, `"pulls.rerun_failed"`, `"pulls.labels"`, `"issues.close"`, `"issues.reopen"`, `"issues.labels"`, `"runs.rerun_failed"`, `"connections.accept_account"`

### Shape `ActionUnresolved`

An answer may carry members not listed here; a client ignores them.

Members of ActionUnresolved

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `action_id` | string | yes | |
| `since` | string | yes | format `"date-time"` |

### Shape `Alert`

An answer may carry members not listed here; a client ignores them.

Members of Alert

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `description` | string | yes | at most `4096` bytes |
| `file` | string | yes | at most `4096` bytes |
| `id` | string | yes | `1` to `512` bytes |
| `line` | integer | yes | `0` to `1073741824` |
| `number` | integer | yes | `1` to `9007199254740991` |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `opened_at` | string | yes | format `"date-time"` |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `problem_severity` | [`ProblemSeverity`](#shape-problemseverity) | yes | |
| `reasons` | array of [`Reason`](#shape-reason) or null | yes | `0` to `7` items |
| `repo` | string | yes | `1` to `1024` bytes |
| `rule` | string | yes | at most `4096` bytes |
| `security_severity` | [`SecuritySeverity`](#shape-securityseverity) | yes | |
| `tool` | string | yes | at most `4096` bytes |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `AlertList`

An answer may carry members not listed here; a client ignores them.

Members of AlertList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count_state` | [`Read`](#shape-read) | yes | |
| `facets` | [`Facets`](#shape-facets) or null | yes | |
| `items` | array of [`Alert`](#shape-alert) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `AlertSort`

Type\: one of `"severity"`, `"-severity"`, `"age"`, `"-age"`, `"repo"`, `"-repo"`, `"rule"`, `"-rule"`

### Shape `ArmRequest`

A member not listed here is refused.

Members of ArmRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `base_ref` | string | yes | `1` to `255` bytes |
| `head_sha` | string | yes | `40` to `64` bytes |
| `latest_head` | boolean | no | |
| `method` | [`MergeMethod`](#shape-mergemethod) | no | |
| `path` | [`MergePath`](#shape-mergepath) | no | |

### Shape `Band`

Type\: one of `"broken"`, `"decide"`, `"stale"`

### Shape `BandCounts`

An answer may carry members not listed here; a client ignores them.

Members of BandCounts

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `broken` | [`Count`](#shape-count) | yes | |
| `decide` | [`Count`](#shape-count) | yes | |
| `stale` | [`Count`](#shape-count) | yes | |

### Shape `BinsFrame`

An answer may carry members not listed here; a client ignores them.

Members of BinsFrame

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `axis` | [`FrameAxis`](#shape-frameaxis) | yes | |
| `domain` | array of number | no | |
| `name` | string | yes | |
| `notes` | array of [`FrameNote`](#shape-framenote) | no | |
| `open` | boolean | no | |
| `read` | [`Read`](#shape-read) | no | |
| `refs` | array of [`FrameRef`](#shape-frameref) | no | |
| `resets` | array of integer | no | |
| `series` | array of [`FrameSeries`](#shape-frameseries) or null | yes | |
| `type` | `"bins"` | yes | |
| `unit` | string | yes | |
| `x1` | array of number or null | yes | |
| `x2` | array of number or null | yes | |

### Shape `Capability`

Type\: one of `"read"`, `"merge"`, `"rerun_checks"`, `"labels"`, `"code_scanning"`, `"workflows"`

### Shape `CategoriesFrame`

An answer may carry members not listed here; a client ignores them.

Members of CategoriesFrame

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `name` | string | yes | |
| `names` | array of string or null | yes | |
| `notes` | array of [`FrameNote`](#shape-framenote) | no | |
| `read` | [`Read`](#shape-read) | no | |
| `refs` | array of [`FrameRef`](#shape-frameref) | no | |
| `series` | array of [`FrameSeries`](#shape-frameseries) or null | yes | |
| `type` | `"categories"` | yes | |
| `unit` | string | yes | |

### Shape `CheckAnswer`

An answer may carry members not listed here; a client ignores them.

Members of CheckAnswer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `account` | [`Account`](#shape-account) | yes | |
| `can` | array of [`Capability`](#shape-capability) or null | yes | `0` to `6` items |
| `credential` | [`Credential`](#shape-credential) | yes | |
| `owners` | array of [`CheckOwner`](#shape-checkowner) or null | yes | |
| `product` | [`Product`](#shape-product) | yes | |

### Shape `CheckCounts`

An answer may carry members not listed here; a client ignores them.

Members of CheckCounts

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `failing` | integer | yes | `0` to `1073741824` |
| `passing` | integer | yes | `0` to `1073741824` |
| `pending` | integer | yes | `0` to `1073741824` |
| `running` | integer | yes | `0` to `1073741824` |
| `skipped` | integer | yes | `0` to `1073741824` |

### Shape `CheckOwner`

An answer may carry members not listed here; a client ignores them.

Members of CheckOwner

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `kind` | [`OwnerKind`](#shape-ownerkind) | yes | |
| `login` | string | yes | at most `4096` bytes |

### Shape `CheckRequest`

A member not listed here is refused.

Members of CheckRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `address` | string | yes | `1` to `2048` bytes |
| `allow_private` | boolean | no | |
| `id` | string | no | `1` to `64` bytes |
| `token` | string | no | `1` to `4096` bytes |

### Shape `Checks`

Type\: one of `"passing"`, `"failing"`, `"running"`, `"pending"`, `"none"`, `"not_read"`

### Shape `Code`

An answer may carry members not listed here; a client ignores them.

Members of Code

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `facts` | array of [`FactSpec`](#shape-factspec) or null | yes | |
| `level` | [`Level`](#shape-level) | yes | |
| `meaning` | string | yes | |
| `name` | string | yes | |
| `seen` | boolean | yes | |
| `subject` | string | no | |
| `urgent` | boolean | yes | |

### Shape `CodeScanning`

An answer may carry members not listed here; a client ignores them.

Members of CodeScanning

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `skip` | array of string or null | yes | `0` to `256` items |
| `skip_forks` | boolean | yes | |
| `skip_private` | boolean | yes | |

### Shape `Condition`

An answer may carry members not listed here; a client ignores them.

Members of Condition

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `facts` | [`Facts`](#shape-facts) | no | |
| `id` | string | yes | |
| `level` | [`Level`](#shape-level) | yes | |
| `seen` | string | no | format `"date-time"` |
| `since` | string | yes | format `"date-time"` |

### Shape `ConditionCodes`

An answer may carry members not listed here; a client ignores them.

Members of ConditionCodes

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `codes` | array of [`Code`](#shape-code) or null | yes | |

### Shape `Connection`

An answer may carry members not listed here; a client ignores them.

Members of Connection

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `account` | [`Account`](#shape-account) or null | yes | |
| `address` | string | yes | `1` to `2048` bytes |
| `code_scanning` | [`CodeScanning`](#shape-codescanning) | yes | |
| `conditions` | array of [`Condition`](#shape-condition) or null | yes | `0` to `256` items |
| `credential` | [`Credential`](#shape-credential) or null | yes | |
| `id` | string | yes | `1` to `64` bytes |
| `name` | string | yes | at most `4096` bytes |
| `owners` | array of string or null | yes | `0` to `256` items |
| `token` | [`TokenState`](#shape-tokenstate) | yes | |

### Shape `ConnectionList`

An answer may carry members not listed here; a client ignores them.

Members of ConnectionList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`Connection`](#shape-connection) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `ConnectionRef`

An answer may carry members not listed here; a client ignores them.

Members of ConnectionRef

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `forge` | [`Product`](#shape-product) | yes | |
| `id` | string | yes | `1` to `64` bytes |
| `name` | string | yes | at most `4096` bytes |

### Shape `ConnectionStatus`

An answer may carry members not listed here; a client ignores them.

Members of ConnectionStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `account` | [`Account`](#shape-account) or null | yes | |
| `conditions` | array of [`Condition`](#shape-condition) or null | yes | `0` to `256` items |
| `credential` | [`Credential`](#shape-credential) or null | yes | |
| `cycle_ms` | integer | yes | `0` to `31536000000` |
| `deadline` | string or null | yes | format `"date-time"` |
| `forge` | [`ForgeInfo`](#shape-forgeinfo) | yes | |
| `id` | string | yes | `1` to `64` bytes |
| `last_pass_at` | string or null | yes | format `"date-time"` |
| `name` | string | yes | at most `4096` bytes |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `owners` | array of [`OwnerConditions`](#shape-ownerconditions) or null | yes | `0` to `256` items |
| `reads` | array of [`FamilyRead`](#shape-familyread) or null | yes | `0` to `6` items |

### Shape `Count`

An answer may carry members not listed here; a client ignores them.

Members of Count

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `as_of` | string or null | yes | format `"date-time"` |
| `reason` | string | no | |
| `state` | [`ReadState`](#shape-readstate) | yes | |
| `value` | number or null | yes | |

### Shape `Credential`

Type\: one of `"token"`, `"fine_grained_token"`

### Shape `Envelope.account_mismatch`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.account\_mismatch

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"account_mismatch"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.action_unresolved`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.action\_unresolved

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"action_unresolved"` | yes | |
| `detail` | [`ActionUnresolved`](#shape-actionunresolved) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.base_changed`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.base\_changed

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"base_changed"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.checks_not_read`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.checks\_not\_read

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"checks_not_read"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.connection_not_running`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.connection\_not\_running

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"connection_not_running"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.forge_unsupported`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.forge\_unsupported

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"forge_unsupported"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.head_moved`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.head\_moved

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"head_moved"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.item_changed`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.item\_changed

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"item_changed"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.merge_method_off`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.merge\_method\_off

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"merge_method_off"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.merge_refused`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.merge\_refused

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"merge_refused"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.queue_required`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.queue\_required

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"queue_required"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.repo_archived`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.repo\_archived

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"repo_archived"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.repo_moved`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.repo\_moved

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"repo_moved"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.stack_changed`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.stack\_changed

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"stack_changed"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.token_forbidden`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.token\_forbidden

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"token_forbidden"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.wire_mismatch`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.wire\_mismatch

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"wire_mismatch"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `EnvelopeField`

An answer may carry members not listed here; a client ignores them.

Members of EnvelopeField

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `message` | string | yes | |
| `path` | string | yes | |
| `range` | [`EnvelopeRange`](#shape-enveloperange) | no | |

### Shape `EnvelopeRange`

An answer may carry members not listed here; a client ignores them.

Members of EnvelopeRange

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `max` | integer | no | `-9007199254740991` to `9007199254740991` |
| `min` | integer | no | `-9007199254740991` to `9007199254740991` |
| `of` | [`RangeUnit`](#shape-rangeunit) | yes | |

### Shape `FacetCounts`

Type\: map of string to [`Count`](#shape-count)

### Shape `Facets`

Type\: map of string to [`FacetCounts`](#shape-facetcounts) or null

### Shape `FactKind`

Type\: one of `"number"`, `"text"`, `"instant"`

### Shape `FactSpec`

An answer may carry members not listed here; a client ignores them.

Members of FactSpec

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `kind` | [`FactKind`](#shape-factkind) | yes | |
| `meaning` | string | yes | |
| `name` | string | yes | |
| `optional` | boolean | no | |
| `reading` | boolean | no | |
| `values` | array of string | no | |

### Shape `Facts`

Type\: map of string to any JSON value

### Shape `Family`

Type\: one of `"items"`, `"runs"`, `"repositories"`, `"alerts"`, `"workflows"`, `"labels"`

### Shape `FamilyRead`

An answer may carry members not listed here; a client ignores them.

Members of FamilyRead

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `family` | [`Family`](#shape-family) | yes | |
| `last_whole_at` | string or null | yes | format `"date-time"` |
| `next_at` | string or null | yes | format `"date-time"` |
| `progress` | [`Progress`](#shape-progress) | no | |
| `reason` | string | no | at most `4096` bytes |
| `skipped` | integer | yes | `0` to `1073741824` |
| `unsupported` | integer | yes | `0` to `1073741824` |

### Shape `ForgeInfo`

An answer may carry members not listed here; a client ignores them.

Members of ForgeInfo

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `product` | [`Product`](#shape-product) | yes | |
| `version` | string | yes | at most `4096` bytes |
| `version_state` | string | yes | at most `4096` bytes |

### Shape `FrameAxis`

Type\: one of `"time"`, `"value"`

### Shape `FrameDays`

Type\: one of `"7"`, `"30"`, `"90"`

### Shape `FrameEventKind`

Type\: one of `"append"`, `"replace"`, `"reset"`, `"set"`

### Shape `FrameNote`

An answer may carry members not listed here; a client ignores them.

Members of FrameNote

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | number | yes | |
| `key` | string | yes | |

### Shape `FrameRef`

An answer may carry members not listed here; a client ignores them.

Members of FrameRef

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `key` | string | yes | |
| `value` | number | yes | |

### Shape `FrameSeries`

An answer may carry members not listed here; a client ignores them.

Members of FrameSeries

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `key` | string | yes | |
| `values` | array of number or null or null | yes | |

### Shape `FrameType`

Type\: one of `"series"`, `"bins"`, `"categories"`, `"boxes"`, `"points"`, `"grid"`, `"calendar"`, `"tree"`, `"flow"`, `"events"`, `"states"`, `"value"`

### Shape `From`

Type\: one of `"you"`, `"someone_else"`, `"bot"`

### Shape `HeadRequest`

A member not listed here is refused.

Members of HeadRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `head_sha` | string | yes | `40` to `64` bytes |

### Shape `Issue`

An answer may carry members not listed here; a client ignores them.

Members of Issue

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `author` | string | yes | at most `4096` bytes |
| `comments` | integer | yes | `0` to `1073741824` |
| `created_at` | string | yes | format `"date-time"` |
| `from` | [`From`](#shape-from) | yes | |
| `id` | string | yes | `1` to `512` bytes |
| `labels` | array of string or null | yes | `0` to `100` items |
| `number` | integer | yes | `1` to `9007199254740991` |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `reasons` | array of [`Reason`](#shape-reason) or null | yes | `0` to `7` items |
| `repo` | string | yes | `1` to `1024` bytes |
| `title` | string | yes | at most `4096` bytes |
| `updated_at` | string | yes | format `"date-time"` |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `IssueDetail`

An answer may carry members not listed here; a client ignores them.

Members of IssueDetail

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `author` | string | yes | at most `4096` bytes |
| `body` | string | yes | at most `262144` bytes |
| `comments` | integer | yes | `0` to `1073741824` |
| `created_at` | string | yes | format `"date-time"` |
| `from` | [`From`](#shape-from) | yes | |
| `id` | string | yes | `1` to `512` bytes |
| `labels` | array of string or null | yes | `0` to `100` items |
| `number` | integer | yes | `1` to `9007199254740991` |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `reasons` | array of [`Reason`](#shape-reason) or null | yes | `0` to `7` items |
| `repo` | string | yes | `1` to `1024` bytes |
| `title` | string | yes | at most `4096` bytes |
| `updated_at` | string | yes | format `"date-time"` |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `IssueList`

An answer may carry members not listed here; a client ignores them.

Members of IssueList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count_state` | [`Read`](#shape-read) | yes | |
| `facets` | [`Facets`](#shape-facets) or null | yes | |
| `items` | array of [`Issue`](#shape-issue) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `IssueSort`

Type\: one of `"updated"`, `"-updated"`, `"created"`, `"-created"`, `"repo"`, `"-repo"`, `"idle"`, `"-idle"`, `"comments"`, `"-comments"`

### Shape `ItemKind`

Type\: one of `"pull_request"`, `"issue"`, `"workflow"`, `"alert"`

### Shape `ItemRef`

An answer may carry members not listed here; a client ignores them.

Members of ItemRef

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `id` | string | yes | `1` to `512` bytes |
| `kind` | [`ItemKind`](#shape-itemkind) | yes | |
| `number` | integer or null | yes | `1` to `9007199254740991` |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `repo` | string | yes | `1` to `1024` bytes |
| `title` | string | yes | at most `4096` bytes |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `Label`

An answer may carry members not listed here; a client ignores them.

Members of Label

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `color` | string | yes | at most `4096` bytes |
| `description` | string | yes | at most `4096` bytes |
| `name` | string | yes | `1` to `255` bytes |

### Shape `LabelList`

An answer may carry members not listed here; a client ignores them.

Members of LabelList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`Label`](#shape-label) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `LabelsRequest`

A member not listed here is refused.

Members of LabelsRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `add` | array of string or null | no | `0` to `20` items; unique items |
| `remove` | string | no | `1` to `255` bytes |

### Shape `Level`

Type\: one of `"problem"`, `"warning"`

### Shape `Merge`

Type\: one of `"clean"`, `"conflicts"`, `"behind"`, `"blocked"`, `"checks_running"`, `"checks_failing"`, `"draft"`, `"unknown"`

### Shape `MergeMethod`

Type\: one of `"merge"`, `"squash"`, `"rebase"`

### Shape `MergePath`

Type\: one of `"queue"`, `"train"`

### Shape `MergeRequest`

A member not listed here is refused.

Members of MergeRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `base_ref` | string | yes | `1` to `255` bytes |
| `head_sha` | string | yes | `40` to `64` bytes |
| `method` | [`MergeMethod`](#shape-mergemethod) | no | |
| `path` | [`MergePath`](#shape-mergepath) | no | |

### Shape `Mute`

An answer may carry members not listed here; a client ignores them.

Members of Mute

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | [`ReasonCode`](#shape-reasoncode) | yes | |
| `item` | [`ItemRef`](#shape-itemref) | yes | |
| `muted_at` | string | yes | format `"date-time"` |
| `muted_by` | string | yes | `1` to `64` bytes |
| `raised_at` | string | yes | format `"date-time"` |

### Shape `MuteList`

An answer may carry members not listed here; a client ignores them.

Members of MuteList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`Mute`](#shape-mute) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Need`

An answer may carry members not listed here; a client ignores them.

Members of Need

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `item` | [`ItemRef`](#shape-itemref) | yes | |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `reason` | [`Reason`](#shape-reason) | yes | |
| `unresolved` | [`Unresolved`](#shape-unresolved) or null | yes | |

### Shape `NeedsList`

An answer may carry members not listed here; a client ignores them.

Members of NeedsList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count_state` | [`Read`](#shape-read) | yes | |
| `counts` | [`BandCounts`](#shape-bandcounts) | yes | |
| `facets` | [`Facets`](#shape-facets) or null | yes | |
| `items` | array of [`Need`](#shape-need) or null | yes | |
| `new_count` | integer | yes | `0` to `1073741824` |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `primed` | boolean | yes | |
| `raised_head` | string | yes | format `"date-time"` |
| `seen_at` | string or null | yes | format `"date-time"` |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Offer`

An answer may carry members not listed here; a client ignores them.

Members of Offer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `action` | [`OfferAction`](#shape-offeraction) | yes | |
| `blocked` | string | no | |
| `methods` | array of [`MergeMethod`](#shape-mergemethod) | no | `0` to `3` items |
| `queue` | boolean | no | |

### Shape `OfferAction`

Type\: one of `"merge"`, `"arm"`, `"cancel_auto_merge"`, `"close"`, `"reopen"`, `"rerun_failed"`, `"labels"`, `"mute"`, `"unmute"`, `"refresh"`

### Shape `OpenCounts`

An answer may carry members not listed here; a client ignores them.

Members of OpenCounts

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `issues` | [`Count`](#shape-count) | yes | |
| `pull_requests` | [`Count`](#shape-count) | yes | |

### Shape `Outcome`

Type\: one of `"pending"`, `"unknown"`, `"ok"`, `"observed"`, `"refused"`

### Shape `Owner`

An answer may carry members not listed here; a client ignores them.

Members of Owner

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `conditions` | array of [`Condition`](#shape-condition) or null | yes | `0` to `256` items |
| `connections` | array of [`ConnectionRef`](#shape-connectionref) or null | yes | `0` to `64` items |
| `excluded` | [`Count`](#shape-count) | yes | |
| `id` | string | yes | `1` to `512` bytes |
| `kind` | [`OwnerKind`](#shape-ownerkind) | yes | |
| `login` | string | yes | at most `4096` bytes |
| `open` | [`OwnerItems`](#shape-owneritems) | yes | |
| `repositories` | [`Count`](#shape-count) | yes | |
| `resolved` | boolean | yes | |
| `waiting` | [`Count`](#shape-count) | yes | |
| `web_url` | string or null | yes | `1` to `2048` bytes |

### Shape `OwnerConditions`

An answer may carry members not listed here; a client ignores them.

Members of OwnerConditions

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `conditions` | array of [`Condition`](#shape-condition) or null | yes | `0` to `256` items |
| `id` | string | yes | `1` to `512` bytes |

### Shape `OwnerItems`

An answer may carry members not listed here; a client ignores them.

Members of OwnerItems

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `alerts` | [`Count`](#shape-count) | yes | |
| `issues` | [`Count`](#shape-count) | yes | |
| `pull_requests` | [`Count`](#shape-count) | yes | |
| `workflows` | [`Count`](#shape-count) | yes | |

### Shape `OwnerKind`

Type\: one of `"user"`, `"org"`, `"unknown"`

### Shape `OwnerList`

An answer may carry members not listed here; a client ignores them.

Members of OwnerList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`Owner`](#shape-owner) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `OwnerRef`

An answer may carry members not listed here; a client ignores them.

Members of OwnerRef

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `id` | string | yes | `1` to `512` bytes |
| `kind` | [`OwnerKind`](#shape-ownerkind) | yes | |
| `login` | string | yes | at most `4096` bytes |

### Shape `PinRequest`

A member not listed here is refused.

Members of PinRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `base_ref` | string | yes | `1` to `255` bytes |
| `head_sha` | string | yes | `40` to `64` bytes |

### Shape `ProblemSeverity`

Type\: one of `"error"`, `"warning"`, `"note"`, `"none"`

### Shape `Product`

Type\: one of `"github"`, `"gitlab"`, `"gitea"`, `"forgejo"`

### Shape `Progress`

An answer may carry members not listed here; a client ignores them.

Members of Progress

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `done` | integer | yes | `0` to `1073741824` |
| `total` | integer | yes | `0` to `1073741824` |

### Shape `Pull`

An answer may carry members not listed here; a client ignores them.

Members of Pull

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `author` | string | yes | at most `4096` bytes |
| `base_ref` | string | yes | `1` to `255` bytes |
| `checks` | [`Checks`](#shape-checks) | yes | |
| `created_at` | string | yes | format `"date-time"` |
| `draft` | boolean | yes | |
| `from` | [`From`](#shape-from) | yes | |
| `head_sha` | string | yes | `40` to `64` bytes |
| `id` | string | yes | `1` to `512` bytes |
| `labels` | array of string or null | yes | `0` to `100` items |
| `merge` | [`Merge`](#shape-merge) | yes | |
| `number` | integer | yes | `1` to `9007199254740991` |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `queue` | [`Queue`](#shape-queue) | yes | |
| `reasons` | array of [`Reason`](#shape-reason) or null | yes | `0` to `7` items |
| `repo` | string | yes | `1` to `1024` bytes |
| `stack` | [`Stack`](#shape-stack) | yes | |
| `title` | string | yes | at most `4096` bytes |
| `unresolved` | [`Unresolved`](#shape-unresolved) or null | yes | |
| `updated_at` | string | yes | format `"date-time"` |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `PullDetail`

An answer may carry members not listed here; a client ignores them.

Members of PullDetail

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `author` | string | yes | at most `4096` bytes |
| `base_ref` | string | yes | `1` to `255` bytes |
| `body` | string | yes | at most `262144` bytes |
| `check_counts` | [`CheckCounts`](#shape-checkcounts) | yes | |
| `checks` | [`Checks`](#shape-checks) | yes | |
| `created_at` | string | yes | format `"date-time"` |
| `draft` | boolean | yes | |
| `from` | [`From`](#shape-from) | yes | |
| `head_sha` | string | yes | `40` to `64` bytes |
| `id` | string | yes | `1` to `512` bytes |
| `labels` | array of string or null | yes | `0` to `100` items |
| `merge` | [`Merge`](#shape-merge) | yes | |
| `number` | integer | yes | `1` to `9007199254740991` |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `queue` | [`Queue`](#shape-queue) | yes | |
| `reasons` | array of [`Reason`](#shape-reason) or null | yes | `0` to `7` items |
| `repo` | string | yes | `1` to `1024` bytes |
| `stack` | [`Stack`](#shape-stack) | yes | |
| `title` | string | yes | at most `4096` bytes |
| `unresolved` | [`Unresolved`](#shape-unresolved) or null | yes | |
| `updated_at` | string | yes | format `"date-time"` |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `PullList`

An answer may carry members not listed here; a client ignores them.

Members of PullList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count_state` | [`Read`](#shape-read) | yes | |
| `facets` | [`Facets`](#shape-facets) or null | yes | |
| `items` | array of [`Pull`](#shape-pull) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `PullSort`

Type\: one of `"updated"`, `"-updated"`, `"created"`, `"-created"`, `"repo"`, `"-repo"`, `"idle"`, `"-idle"`

### Shape `Queue`

An answer may carry members not listed here; a client ignores them.

Members of Queue

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `left_at` | string or null | yes | format `"date-time"` |
| `position` | integer or null | yes | `0` to `1073741824` |
| `required` | boolean | yes | |
| `state` | [`QueueState`](#shape-queuestate) | yes | |

### Shape `QueueState`

Type\: one of `"none"`, `"queued"`, `"awaiting_checks"`, `"unmergeable"`, `"merging"`

### Shape `RangeUnit`

Type\: one of `"value"`, `"characters"`, `"bytes"`, `"items"`

### Shape `Read`

An answer may carry members not listed here; a client ignores them.

Members of Read

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `as_of` | string or null | yes | format `"date-time"` |
| `reason` | string | no | |
| `state` | [`ReadState`](#shape-readstate) | yes | |

### Shape `ReadState`

Type\: one of `"complete"`, `"partial"`, `"blind"`, `"unread"`, `"unsupported"`, `"excluded"`

### Shape `Reason`

An answer may carry members not listed here; a client ignores them.

Members of Reason

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `band` | [`Band`](#shape-band) | yes | |
| `baseline` | boolean | yes | |
| `code` | [`ReasonCode`](#shape-reasoncode) | yes | |
| `fact` | string | yes | at most `4096` bytes |
| `facts` | [`Facts`](#shape-facts) | no | |
| `muted` | boolean | yes | |
| `muted_at` | string | no | format `"date-time"` |
| `muted_by` | string | no | `1` to `64` bytes |
| `new` | boolean | yes | |
| `raised_at` | string | yes | format `"date-time"` |
| `since` | string | yes | format `"date-time"` |

### Shape `ReasonCode`

Type\: one of `"workflow_failing"`, `"alert_severe"`, `"pr_checks_failing"`, `"pr_ready"`, `"from_someone_else"`, `"idle"`, `"workflow_disabled_inactivity"`

### Shape `Repository`

An answer may carry members not listed here; a client ignores them.

Members of Repository

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `id` | string | yes | `1` to `512` bytes |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `open` | [`OpenCounts`](#shape-opencounts) | yes | |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `path` | string | yes | `1` to `1024` bytes |
| `unsupported` | array of [`Family`](#shape-family) or null | yes | `0` to `6` items |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `RepositoryList`

An answer may carry members not listed here; a client ignores them.

Members of RepositoryList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count_state` | [`Read`](#shape-read) | yes | |
| `facets` | [`Facets`](#shape-facets) or null | yes | |
| `items` | array of [`Repository`](#shape-repository) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Run`

An answer may carry members not listed here; a client ignores them.

Members of Run

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `head_sha` | string | yes | `40` to `64` bytes |
| `number` | integer | yes | `1` to `9007199254740991` |
| `run_id` | integer | yes | `1` to `9007199254740991` |
| `started_at` | string | yes | format `"date-time"` |
| `state` | [`RunState`](#shape-runstate) | yes | |
| `trigger` | [`Trigger`](#shape-trigger) | yes | |
| `updated_at` | string | yes | format `"date-time"` |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `RunRequest`

A member not listed here is refused.

Members of RunRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `run_id` | integer | yes | `1` to `9007199254740991` |

### Shape `RunState`

Type\: one of `"success"`, `"failure"`, `"cancelled"`, `"skipped"`, `"running"`, `"queued"`

### Shape `SecuritySeverity`

Type\: one of `"critical"`, `"high"`, `"medium"`, `"low"`, `"none"`

### Shape `SeriesFrame`

An answer may carry members not listed here; a client ignores them.

Members of SeriesFrame

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `domain` | array of number | no | |
| `name` | string | yes | |
| `notes` | array of [`FrameNote`](#shape-framenote) | no | |
| `open` | boolean | no | |
| `read` | [`Read`](#shape-read) | no | |
| `refs` | array of [`FrameRef`](#shape-frameref) | no | |
| `resets` | array of integer | no | |
| `series` | array of [`FrameSeries`](#shape-frameseries) or null | yes | |
| `type` | `"series"` | yes | |
| `unit` | string | yes | |
| `x` | array of number or null | yes | |

### Shape `Stack`

An answer may carry members not listed here; a client ignores them.

Members of Stack

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `below` | integer or null | yes | `0` to `1073741824` |
| `stacked` | [`Stacked`](#shape-stacked) | yes | |

### Shape `Stacked`

Type\: one of `"yes"`, `"no"`

### Shape `StatusAnswer`

An answer may carry members not listed here; a client ignores them.

Members of StatusAnswer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `conditions` | array of [`Condition`](#shape-condition) or null | yes | `0` to `256` items |
| `connections` | array of [`ConnectionStatus`](#shape-connectionstatus) or null | yes | `0` to `64` items |
| `counts` | [`BandCounts`](#shape-bandcounts) | yes | |
| `excluded` | [`Count`](#shape-count) | yes | |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |

### Shape `TokenState`

Type\: one of `"set"`, `"unreadable"`, `"not_set"`

### Shape `Trigger`

Type\: one of `"push"`, `"pull_request"`, `"schedule"`, `"manual"`, `"merge_queue"`, `"other"`

### Shape `Unresolved`

An answer may carry members not listed here; a client ignores them.

Members of Unresolved

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `action` | [`ActedRow`](#shape-actedrow) | yes | |
| `action_id` | string | yes | `1` to `512` bytes |
| `blocking` | boolean | yes | |
| `bound_at` | string | yes | format `"date-time"` |
| `by` | string | yes | `1` to `64` bytes |
| `next_check_at` | string or null | yes | format `"date-time"` |
| `sent_at` | string | yes | format `"date-time"` |
| `waiting_for` | [`WaitingFor`](#shape-waitingfor) | yes | |

### Shape `Upstream`

An answer may carry members not listed here; a client ignores them.

Members of Upstream

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `message` | string | yes | |
| `service` | string | yes | |
| `status` | integer | no | `100` to `599` |

### Shape `WaitingFor`

Type\: one of `"merged"`, `"queued"`, `"armed"`, `"disarmed"`, `"rerun_running"`

### Shape `WatchEndReason`

Type\: one of `"head_moved"`, `"state_left"`

### Shape `WatchEnded`

An answer may carry members not listed here; a client ignores them.

Members of WatchEnded

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | string | yes | format `"date-time"` |
| `reason` | [`WatchEndReason`](#shape-watchendreason) | yes | |

### Shape `Workflow`

An answer may carry members not listed here; a client ignores them.

Members of Workflow

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `branch` | string | yes | `1` to `255` bytes |
| `failing_since` | string or null | yes | format `"date-time"` |
| `id` | string | yes | `1` to `512` bytes |
| `name` | string | yes | at most `4096` bytes |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `reasons` | array of [`Reason`](#shape-reason) or null | yes | `0` to `7` items |
| `repo` | string | yes | `1` to `1024` bytes |
| `runs` | array of [`Run`](#shape-run) or null | yes | `0` to `10` items |
| `state` | [`WorkflowState`](#shape-workflowstate) | yes | |
| `streak` | integer | yes | `0` to `1073741824` |
| `unresolved` | [`Unresolved`](#shape-unresolved) or null | yes | |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `WorkflowDetail`

An answer may carry members not listed here; a client ignores them.

Members of WorkflowDetail

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `branch` | string | yes | `1` to `255` bytes |
| `failing_since` | string or null | yes | format `"date-time"` |
| `id` | string | yes | `1` to `512` bytes |
| `name` | string | yes | at most `4096` bytes |
| `offers` | array of [`Offer`](#shape-offer) or null | yes | `0` to `16` items |
| `owner` | [`OwnerRef`](#shape-ownerref) | yes | |
| `queue_runs` | array of [`Run`](#shape-run) or null | yes | `0` to `10` items |
| `reasons` | array of [`Reason`](#shape-reason) or null | yes | `0` to `7` items |
| `repo` | string | yes | `1` to `1024` bytes |
| `runs` | array of [`Run`](#shape-run) or null | yes | `0` to `10` items |
| `state` | [`WorkflowState`](#shape-workflowstate) | yes | |
| `streak` | integer | yes | `0` to `1073741824` |
| `unresolved` | [`Unresolved`](#shape-unresolved) or null | yes | |
| `web_url` | string | yes | `1` to `2048` bytes |

### Shape `WorkflowFilter`

Type\: one of `"failing"`, `"disabled"`, `"all"`

### Shape `WorkflowList`

An answer may carry members not listed here; a client ignores them.

Members of WorkflowList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count_state` | [`Read`](#shape-read) | yes | |
| `facets` | [`Facets`](#shape-facets) or null | yes | |
| `items` | array of [`Workflow`](#shape-workflow) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `WorkflowSort`

Type\: one of `"since"`, `"-since"`, `"streak"`, `"-streak"`, `"repo"`, `"-repo"`, `"last_run"`, `"-last_run"`

### Shape `WorkflowState`

Type\: one of `"passing"`, `"failing"`, `"disabled"`

Generated by wiregen from the OpenAPI document; wire version `bb3d8f2d6a790fde`.
