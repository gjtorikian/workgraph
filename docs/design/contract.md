# Workgraph operator API v1

[Design](README.md) · [OpenAPI 3.1](../../workgraphd/contract/openapi.yaml)

> **Design record.** These API rules come from the design package of December 2026. They give the reasons for the operator contract. Where they differ from the code, the code and the [OpenAPI document](../../workgraphd/contract/openapi.yaml) are correct. The delivery plan of the design package is not in this repository.

This contract covers the public operator interface. Ship the [OpenAPI document](https://spec.openapis.org/oas/v3.1.0.html) and example payloads in `workgraphd` releases. Pin a tested revision in `workg`, `workgraph-rex` and `gjt-bot-ian`. The core executor protocol, Pi RPC, the old board routes and this interface have separate versions and different consumers.

## Connection and compatibility

- The initial profile uses `http://127.0.0.1:4517/api/v1` on the execution host. Serve only loopback, verify Host and Origin on requests and upgrades, deny browser cross-origin access and require the per-user bearer token on v1 HTTP and WebSocket requests. Create it owner-only under `$XDG_CONFIG_HOME/workgraphd` or `~/.config/workgraphd`. Keep it out of URLs, logs, process arguments, Lua source and terminal records. CLI and bot read it locally. Treat possession as operator access.
- A profile names the endpoint, expected persistent `hostId` and a local token reference. Establish the host binding through explicit setup. Check the returned host and API major before accepting input. Generate a new `instanceId` on process start. A restart prompts a resync. A different host requires an explicit switch. In v1 the phone uses the host's Rex session. Direct remote API access and multi-user authorization are deferred.
- `GET /meta` advertises supported commands and capabilities. A missing capability disables its action. Additive fields are fine. Unknown response values render as unavailable. Unknown command fields fail validation. A major mismatch disables writes and explains which component to upgrade.
- Legacy `/api/*` and `/ws` exist only in the temporary compatibility profile, with their current response shapes. Scope that profile to the trusted local machine. Restrict Host and Origin to the explicit local allowlist, keep v1 credentials out of legacy code and serve the prior static build only while needed. Legacy clients lack command receipts. Drain them before disabling the profile.
- Use JSON, UTC RFC 3339 timestamps, opaque case-sensitive identifiers and independently URL-encoded path segments. The server supplies URL-safe trace and artifact handles. Never use a worker-provided filename as an API path. Treat all response prose as untrusted display content.

## Read path

| Request, relative to `/api/v1` | Semantics |
| --- | --- |
| `GET /meta` | Live host, API version, instance and enabled operations. |
| `GET /work` | Compact snapshot of registered projects, supervisor notices, open issues and completed items still requiring attention. `?include=all` adds terminal history. Resolve ambiguous IDs across the complete set. |
| `GET /projects/{projectId}/issues/{issueId}` | Current issue, description, criteria, current plan or review detail when available, attempt summaries and linked artifacts. |
| `GET /projects/{projectId}/issues/{issueId}/timeline` | Durable issue history, ordered oldest first. Supports cursor paging. Fall back to the core audit record when there is no trace. |
| `GET /traces/{traceId}/events` | Page of redacted events for one execution. Use `after` for strictly newer sequence numbers. |
| `GET /artifacts/{artifactId}` | Verified, bounded text for a patch, plan, check tail or review. Include its source revision and truncation status when applicable. |
| `GET /changes`, WebSocket upgrade | Invalidation hints with a host, instance, topic and optional scope. Never use these frames to infer audit history or authorize actions. |
| `GET /workspaces` | List explicitly named Git checkouts and their eligibility for on-demand review. Search roots confer no review permissions. A subscription takes precedence. |
| `GET /review-targets` | Resolve an exact GitHub PR URL or a branch with its canonical head repository. Return project, head SHA and existing target when present. A `tasks` candidate with `workspaceVersion` binds an eligible named checkout. An unbound URL candidate uses the patch alone. No work is queued. |
| `POST /commands` · `GET /commands/{commandId}` | Submit a typed intent or look up its durable receipt. |

The `named-workspaces` capability enables `workspace-add` with a host path and name and `workspace-remove` with that name and its current version. These commands only change aliases. For a named review the client echoes the opaque `workspaceVersion` from the preview. The host validates checkout identity and stores the commit available to the three read-only Git tools as `task.reviewContext`. It prefers the PR head, then the PR base, then local HEAD. Follow-ups keep that choice. The diff always uses the pinned PR revision.

**Resolution.** With `url` alone, return only open matches for that exact PR. With `headRepository` and `branch`, use both to disambiguate forks. An optional `projectId` narrows either query. Require exactly one query form or return 400. The CLI reads its current branch and sanitized remote identity locally. The daemon uses GitHub credentials on the work host and validates the head again on submission. A related issue reference must belong to the selected project and PR. Zero or multiple matches require explicit resolution.

**Snapshot semantics.** Compute attention, effective display state and allowed actions at one server time using a single collected view. Preserve the raw lifecycle phase separately. Repository reads can have different freshness. Include failed-store notices and stale flags. Suppress writes on unreadable targets. A stale cached project must never appear as a healthy empty repository. Use the prior board's `attentionFor`, `columnForIssue`, `executionForIssue` and `executionView` rules as the initial implementation.

A merged escalation can be effectively done. A follow-up can make a merged issue active again. Leases establish ownership. A working indicator needs an actual report. Mark a previously working or starting worker quiet after 90 seconds without activity. Show queued position where known. An expired held lease in active lifecycle work is interrupted. A stopped coordinator with no demand is ordinary. A failed start, an unconfirmed halt or a coordinator waiting on an input deserves attention.

**Two kinds of question.** A pending issue decision has a durable `decisionId` and can offer `answer`. A coordinator tool call has a process-local `toolCallId` and appears under `notices`. The existing supervisor has no response channel for it and current coordinator guidance blocks such prompts. Show diagnostic information and explicit recovery actions. Never convert a live tool prompt into an issue decision. If legacy metadata signals a question but lacks a usable decision ID, surface a diagnostic with no write action. Keep the incomplete record visible in the timeline.

**Attention identity.** Each occurrence has a stable `attentionId`. Incorporate the host, full issue reference, reason and source occurrence, such as the decision ID or review receipt. When no durable occurrence marker exists, assign a persisted generation on entry and retire it on resolution. A newly issued question with the same wording is new. Store delivery state per consumer. Opening a view affects no other consumer.

**Subscription algorithm.** Connect and wait for `ready`, fetch a snapshot, then refresh for any change observed during that read. If the socket is unavailable, start with HTTP immediately. Coalesce bursts for 150 ms and keep one fetch plus a dirty flag. Repeat after reconnect, instance change or wake. Refresh every 15 seconds for clock-dependent transitions and missed events. Retry transport failures with jitter and a 30-second ceiling. Preserve the last good view with an offline marker and disable submission while freshness is unknown.

A trace page starts at `after=0` and defaults to 100 events, maximum 500. Resume using `nextAfter`, including across reconnections. If `hasMore` is true, drain the next page without waiting for a frame. Deduplicate by `(traceId, seq)`. An expired cursor returns `410 history_expired` and the earliest retained sequence, if any. Show a gap and explicitly resume from the retained boundary. End the follow after a settled trace has no more events. Keep missing or partial coverage visible.

## One decision from two devices

The examples below use fictional IDs. The complete [snapshot](../../workgraphd/contract/examples/work.json) includes the worker decision and a separate diagnostic. A picker saves the exact target, version and decision ID before showing the question.

**1.** The iPhone selects `api/api-42` and answers “Keep v1 working through the next release.” The CLI creates one identifier and submits this [request](../../workgraphd/contract/examples/answer.json).

```json
{
  "hostId": "host-a",
  "commandId": "550e8400-e29b-41d4-a716-446655440001",
  "action": {
    "kind": "answer",
    "target": {"projectId": "api", "issueId": "api-42", "version": "v17"},
    "decisionId": "d17",
    "instructions": "Keep v1 working through the next release."
  }
}
```

**2.** The daemon checks the target, persists the decision and returns [the receipt](../../workgraphd/contract/examples/applied.json). `applied` means the decision took effect. The next workflow attempt can still be waiting for dispatch. If the phone disconnects, it reads the receipt by ID. A duplicate submission with that same ID and payload returns the same outcome.

**3.** The laptop submits a different answer from its old view, with a new command ID. Return [HTTP 409](../../workgraphd/contract/examples/stale.json). The conflict invalidates the form. Reload the issue and let the person decide what to do. Never swap in a new question ID or apply the old text to it.

**4.** The next attempt receives a fresh run identity. Its [execution page](../../workgraphd/contract/examples/events.json) pairs the check command with its result. A failed tool alone cannot fail or close the issue. Follow the canonical workgraph verdict.

## Mutation rules

With `review-edit-push`, the operator can request one verified push to the reviewed branch. For a private review, preview with `reviewTarget` and submit the returned `review-edits` action. For a project review, use `follow-up`. In either case a direct operator reply requesting edits and publication adds `pushReviewedHead` with the displayed commit. The host validates the version, repository and branch, records the push target in the receipt and rechecks the PR before updating it. Only the exact tree with passing checks and independent review can be pushed. A local preview, worker report or Slack reaction grants no publication authority.

The Inbox can represent a delivered review by its queued, running or waiting edit when `task.editSource.issueId` and `task.editSource.headSha` match. Keep both records in the API. Show both results when editing finishes, and keep new commits and independent decisions visible.

A request contains `hostId`, a caller-generated UUID `commandId` and an `action`. Normalize aliases before submission. The target's opaque `version` covers facts relevant to acting, including phase, status, decision, plan, lease holder and epoch, cancellation state, and relevant PR revision. Exclude pure heartbeats and unrelated activity. Check time-sensitive guards against the clock on every write. Both the displayed action list and execution guards come from the same server rules.

| Action | Required semantics |
| --- | --- |
| `run` · `create` | Resolve explicit GitHub issue URLs in the original request on submission. Supply title, body and comments as untrusted context before triage and dispatch. Keep the preview, workspace choice and authorization tied to the operator’s words. A failed lookup creates no task. Receipt replay reuses the result. |
| `create` | Resolve the configured check and triage before insertion. Preserve immediate-ready creation, planned fallback, independent review, risk defaults, configured skill routing and the existing auto-plan launch policy. |
| `import` | One project and 1–100 valid URLs. Resolve all links before creation, deduplicate canonical source references including closed cards and use a per-project transaction for the insert set. Apply instructions only to new PRs. Report every created, existing, skipped and started target. If post-insert work fails, return partial results. Allow intentional duplicate creation only via an explicitly confirmed `--force` that sets `force: true`. Normal retries always retain their command ID. |
| `review` | Validate the open GitHub PR and its observed head. A subscribed project takes precedence. Otherwise use a matching named checkout for a private task or review the patch alone. For a subscribed project, reuse the review card or create one, serialize with automatic queueing, and run the read-only reviewer. Return existing results for the same head. If a prior card has become ordinary work, report the conflict. `review-again` requires an eligible target and explicit repeat. Store the reviewed SHA with findings, recheck it when a queued review runs, and label outdated results if the head moves during review. Require the target, URL and project ID to agree whenever supplied together. |
| `answer` · `follow-up` | Check version and pending decision inside the guarded write. Require the exact `decisionId` for an answer. Reject ordinary follow-up while a decision is pending. Require nonblank instructions of at most 20,000 characters. Preserve the original request, review findings, branch and retained checkout. A fresh run gets a new fence. |
| `halt` · `resume` | Halt first advances the epoch and records the stop, then cancels only that issue. A late worker result is stale. Missing cancellation proof leaves a visible paused state. Resume requires a confirmed stop, no live lease, no pending decision and an approvable phase. Recheck the repository's proof command. |
| `approve-plan` · `reject-plan` | Require the displayed plan reference in the parked phase. Invoke the same core transition as the Pi plan gate. Rejection needs feedback. Until the guarded transition is available advertise inspection only. |
| `close` · `merge` · `delete` | Close only eligible unheld accepted work. Merge is a separate human action on an eligible review card. Show that it can also approve the PR, bind the exact head SHA and distinguish queued from merged. Delete requires confirmation and confirmed cancellation. An uncertain merge outcome demands remote reconciliation. |
| `start-coordinator` · `stop-coordinator` | Bind the observed project control version. Manual stop persists until explicit start. While stopped, new work can be ready with a warning. Never silently unpause on follow-up. |

The final two safety rules on deletion and persistently stopped projects intentionally tighten the old UI's behavior. Keep legacy wire formats during overlap and surface a conflict or warning to those clients.

### Receipts, contention and recovery

1. Validate the request, authenticate and check the host. Insert a unique command receipt with a canonical payload hash in the daemon database. Reuse a matching receipt **before** rechecking a stale target. Reject reuse of an ID with different content as `409 id_conflict`. Persist a minimal deduplication tombstone after receipt pruning. Never keep plaintext instructions in diagnostic logs.
2. Serialize operations per issue and per import source or review target. Re-read the authoritative state, recompute allowed actions and enforce expected values in the database transaction. Use guarded core operations or short SQLite compare-and-set writes. Do not hold a transaction while waiting for Pi, GitHub or cancellation. Recheck after each wait.
3. Associate the operation with a durable mutation marker in the target store where possible, committed with the change. For external effects persist a pending intent before the call and reconcile against the provider afterwards. The daemon database, work store and GitHub share no atomic transaction.
4. Return `202 pending` during processing or `200 applied` when the requested change has landed. Include target references, warnings and per-item outcomes. `partial` means some effects occurred. For example, instructions may be saved to activity while a failed cancellation prevents the new execution. `unknown` means an effect cannot be established. Show `workg command ID` and block blind retries. Record the resolving evidence before releasing a conflicting intent.
5. On restart reconcile incomplete receipts against durable markers, source refs, workflow identities and verified PR state. Reconstruct success only from evidence. An unprovable effect remains unknown for inspection. A lost response never creates a new ID automatically. This is deliberately conservative about cross-system effects.

**Machine-mode result.** Both the HTTP API and `workg submit --json` return the [receipt shape](../../workgraphd/contract/examples/applied.json) for accepted commands and a [problem object](../../workgraphd/contract/examples/stale.json) for a rejected submission. A fresh read always determines the current state. A receipt describes the original request. Map command aliases such as `fix` and `retry` before computing the hash so each entry point sends the same action.

**Errors.** Return a stable code, a human message, optional receipt and recovery information. Use 400 for malformed input, 401/403 for access failures, 404 for absent references, 409 for changed state or host, 410 for expired history, 422 for a known but invalid operation and 503 for unavailable dependencies. A 409 can carry a partial receipt. In that case the CLI reports partial effects and exits 6. The result must make existing side effects clear.
