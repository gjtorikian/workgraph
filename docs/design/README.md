# Workgraph from Rex

**Implementation specification · 14 December 2026**

> **Design record.** This document is the implementation specification of 14 December 2026. It is a record and it does not change. Where it differs from the code, the code and the [OpenAPI document](../../workgraphd/contract/openapi.yaml) are correct. Two decisions changed later. First, `workg`, `workgraphd` and the Rex bundle now share this repository. Second, the CLI embeds the bundle from the `rex` directory and has no fixed checksum. The delivery plan and the status report of the design package are not in this repository.

**Target workflow.** From your phone, scan 30 repositories, open a stalled task, see what the worker tried, answer its question and return to the inbox. Open the laptop later and find the answer and the next attempt. Closing a terminal leaves execution alone.

The first release should make that journey work on a MacBook hosting everything, with Rex on macOS and iPhone. The same client must work when the execution host moves. The web dashboard can retire once its useful operations have replacements.

**First milestone.** Run the new supervisor in observer mode against a copied registry and fixture stores. One pending worker decision should appear in the inbox. A different issue whose PR already merged should stay out. Starting the observer twice must launch zero agents. This proves the first API response before any live work changes hands.

| Read this to… | Document |
| --- | --- |
| Understand the design and what to build first | [System boundaries](#system-boundaries) · [Operator experience](#operator-experience) · [History](#durable-execution-history) · [Rex](#rex-is-a-release-requirement) |
| Implement a client or server | [API rules](contract.md) · [OpenAPI 3.1](../../workgraphd/contract/openapi.yaml) · [Worked example](contract.md#one-decision-from-two-devices) |

**Scope.** This is a design package. All `workg` and `workgraphd` commands below describe the proposed release. The existing read-only `workgraph-terminal-demo` experiment is an input to the design. Its hard-coded paths and imports from a sibling checkout must disappear before distribution.

## Decisions already made

- Build a publishable `workg` client in Go with Bubble Tea. Give each independently released component its own repository.
- Make the common operations deterministic. Use a model when asked to interpret prose. The 80/20 split guides which commands deserve shortcuts.
- Keep Rex integration in the supported release and test it from the first executable. Make small screens a design target.
- Capture execution detail early. Present the overview first, with history and live inspection behind it.
- Start with one awake MacBook. Use Rex to reach that host. Keep the existing bot for Slack intake, scheduling and alerts. Retire the dashboard after the migration tests pass.

**Proposed defaults.** Use one local supervisor, bearer-authenticated loopback access, and a 30-day or 1 GiB limit on detailed history. A manual project stop survives restart and blocks automatic relaunch. Deletion waits for cancellation confirmation. These defaults and the test thresholds can be revised independently of the repository boundaries.

## System boundaries

```text
iPhone Rex ───┐
              ├── Rex server on the work host ── Workgraph palette actions
Mac Rex ──────┘               │                              │
                              └────── workg ◄────────────────┘
                                        │   CLI / TUI / JSON
                               HTTP + WebSocket
                                        │
Slack ── gjt-bot-ian ────────────── workgraphd ── GitHub / Linear / Slack imports
                                        │
                      ┌─────────────────┴──────────────────┐
                      │                                    │
           Pi RPC coordinator per active repo      PR review queue
                      │                             (one-shot Pi)
               pi-workgraph
                      │
           leases · gates · executors · worktrees
```

The **unit of navigation is an issue**. A terminal pane displays a view. Only a workgraph operation changes the work. A user may close a pane during a review, open the same issue on another device or reconnect after sleep without creating a worker.

| Repository | Owns | Implementation boundary |
| --- | --- | --- |
| `pi-workgraph` · existing TypeScript | Graph, dependencies, store discovery, lease epochs, legal lifecycle transitions, planning and judgment gates, evidence and retained workspaces | Keep Pi tools and `workgraph:v1:*` compatible. Expose narrowly scoped guarded operations where the daemon needs the same transition. No Rex imports. |
| `workgraphd` · new TypeScript | One supervisor, registry, launch policy, one-shot reviews, external imports, PR tracking, commands, attention projection, execution history | Extract the existing server and pure helpers with their tests. Own the versioned API, examples and compatibility fixtures here after adoption. |
| `workg` · new Go | Command resolution, API client, terminal rendering, Bubble Tea, scripting, demo and Rex installation commands | One Go client package serves all views. Provide a single executable per supported platform. No Node runtime or local source checkout required on the client. |
| `workgraph-rex` · new Lua | Native actions, prompts, session focus, compatibility tests against Rex | Release a versioned Lua bundle. Pin and embed that bundle in `workg`. The CLI emits program status, and Lua invokes the CLI. |
| `gjt-bot-ian` · existing TypeScript | User allowlist, Slack threads, reactions, notification receipts, scheduled statements and conversational delegation | Use the same versioned commands as the CLI. Only this process sends Slack notifications or runs its schedules. |
| `pi-workgraph-ui` · transitional | Existing browser and a known rollback version | Feature freeze during extraction. Its server remains the sole live supervisor until cutover. Archive after parity and rollback tests. |

Use released artifacts across repositories. Keep the initial Go client inside `workg`. Generate types or validate against the contract shipped by `workgraphd`. No shared runtime checkout or seventh library repository is necessary.

### Durable data and authority

| Data | Authority and placement |
| --- | --- |
| Issue, dependency, plan, decision, claim, verdict, finalization, outcome | The existing per-repository workgraph database and audit trail. Resolve an existing local store first, then the configured central store. Preserve its schema and proof directory. |
| Working files and branches | Git and the workspace manifest in the common Git directory. Keep old and new checkout locations readable. A later run may deliberately reuse an earlier checkout. |
| Projects, steps, checks, launch defaults, cached PR observations | Daemon-managed configuration. Read the existing registry and `pull-requests.json` during migration. Tier settings remain in Pi's existing user and repository settings. |
| Operator stop, command receipt, execution index, redacted events and import correlation | Daemon SQLite at `$XDG_STATE_HOME/workgraphd/state.db`, defaulting under `~/.local/state`. Persist manual project stops across daemon restarts. This improves the current in-memory pause set. |
| Selection, filters, activity badges, open windows | Client presentation. Keep selection by full issue identity. Losing this state must have no effect on execution. |
| Slack delivery, schedule runs and conversational context | Existing bot files and session directory. Preserve them at cutover. Acknowledging a notification never resolves the underlying issue. |

One process holds the supervisor lock. Pi coordinators still own claims across processes. The daemon serializes human operations for one issue and uses guarded store mutations for races with Pi. A process-local queue alone cannot fence another writer. Use the original issue, workflow run and lease epoch checks on every worker result. History and terminal activity have no authority to pass a gate.

## Operator experience

### First session

```sh
workg demo                       # local simulation, no accounts or network
workg doctor                     # server version, credentials and capabilities
workg rex install                # explain and install the bundled integration
workg rex doctor                 # validate the Rex path and status protocol
workg rex open                   # focus or create the Workgraph session
workg inbox                      # decisions, results and failures
workg show api/api-42            # get context and possible actions
workg logs api/api-42 --follow   # inspect the current attempt
workg review this                # resolve an exact PR and queue a review
```

`workg demo` supplies a deterministic, isolated event source including two repositories with the same issue ID, an old merged escalation, a pending decision, a failed tool and an interrupted stream. Actions modify disposable in-memory fixtures only. Mark sample data on every screen, prompt and status record.

### The command vocabulary

| Intent | Proposed interface | Rule |
| --- | --- | --- |
| Observe | `inbox`, `watch`, `show REF`, `runs REF` | Inbox includes attention and diagnostic notices. Show includes the durable timeline, current attempt, review findings and applicable actions. |
| Inspect | `logs REF [--run ID] [--execution ID] [--role ROLE] [--follow]`, `tools REF`, `diff REF` | Select the latest attempt by default and print its ID. Following a selected execution ends at settlement. A retry gets its own identity. |
| Delegate | `add PROJECT TEXT`, `import PROJECT URL…`, `review URL`, `review REF`, `review this` | Add starts work. An issue import starts work. A PR import follows the configured review policy. An explicit review queues a read-only review even when automatic review is off. |
| Direct | `answer REF`, `follow REF TEXT`, `fix REF`, `halt REF`, `resume REF`, `retry REF` | Answer binds to a decision. Follow-up can interrupt work. Fix previews a follow-up using review findings and excludes merge and public comments. Retry is a guarded resume of an eligible failed issue. |
| Decide | `plan approve REF`, `plan reject REF --feedback TEXT`, `close REF`, `merge REF`, `delete REF` | Separate operations. Require exact plan or PR revision where applicable. Show external effects and require explicit confirmation for merge and delete. |
| Manage | `projects`, `coordinator start PROJECT`, `coordinator stop PROJECT`, `command ID`, `doctor` | Distinguish stopping a project from halting one issue. Command lookup recovers a lost response. |
| Interpret | `ask "…"`, `why REF` | Explicit Pi entry point using the same command schema. Explain the resolved operations and ask before ambiguous or consequential actions. `why` explains recorded evidence and links back to events. No silent fallback from failed parsing. |

**Reference resolution.** `REF` is `projectId/issueId`, an exact unique `projectName/issueId` or a unique issue ID in the current host profile. Resolve exact IDs first and never guess a prefix. A noninteractive caller receives the candidate references on ambiguity. A picker stores the resolved IDs and version even when it displays a short name.

**What “review this” means.** In a focused issue view the operand is the selected issue's own PR. In an ordinary shell resolve the Git checkout and branch to one registered repository and one open GitHub PR, including its base repository and head SHA. With an explicit URL resolve that URL. In a Rex action without a bound issue, use a picker. If a selected issue lacks a PR, or a fork, branch or duplicate repository makes resolution ambiguous, show the candidates and make zero writes. Never use the most recent item in a global inbox. Exact `review this` typed in a future command prompt routes through the same parser. A chat model may interpret free prose. Its proposed operation still goes through this resolver.

The routing step requires no LLM. The review itself can use the configured reviewer. Show the canonical repository, PR number and result of queueing. An existing review for the same head returns its status. Use `--again` for an intentional repeat. No implicit fixes, comments, approvals or merges.

### Terminal behavior

`workg` opens the overview on a TTY and prints help without a TTY. `workg watch` opens a live view, `--plain` prints changes without screen control, and `--json` streams newline-delimited JSON. A one-shot command with `--json` emits one JSON document. Keep diagnostics on stderr, make prompts impossible in machine mode, and suppress color, spinners and OSC in pipes. Accept private text from stdin. Persist a pending command ID before transport so an interrupted client can look it up.

```text
WORKGRAPH        2 need you    1 notice

  NEEDS YOU
> api · api-42      Decision
  Keep v1 clients working?
  docs · pr-81      Review ready

  RUNNING
  web · ui-18       Implementing
  Tests · active 12s ago

  SUPERVISOR
  site              Waiting for input

Enter inspect   / filter   ? keys
```

At 38×18 cells, stack views, wrap the selected question, reserve room for status and return controls, and scroll long answers. At 100×30 or wider, show list and detail side by side. Use measured cell widths. Provide a palette equivalent for every essential shortcut. Enter drills into issue → attempt → execution → tool result. Escape returns to the same selected identity and scroll position. Live output follows the tail until the user scrolls away. Freeze the target while composing. If the selected item disappears, show that it resolved and require a new selection.

**Shared input for automation.** `workg submit --json` reads one [command envelope](../../workgraphd/contract/examples/answer.json) from stdin and returns one receipt or problem. Use this for native actions and scripts that already hold the versioned target. `workg answer REF` looks up the pending decision, displays the full question and captures the response. A noninteractive answer must bind the previously displayed version and decision ID. A failed lookup or empty answer sends no command. `workg ask` can propose these same operations through a dispatch-disabled Pi session. Limit the interpreter to read-only context and proposals, with the CLI validating and executing approved commands.

**Exit codes.** `0` means the requested query or command succeeded, including a queued request. `1` means an operation failed, `2` invalid input, `3` missing or ambiguous target, `4` stale state or conflict, `5` unavailable service, authentication or version mismatch, and `6` partial or uncertain effect. On a pending receipt print its ID and `pending`, then return `0` for accepted submission. Scripts needing completion must check the receipt and run state separately. Ctrl-C exits a watch without sending a work command.

## Durable execution history

An issue can have many attempts. One attempt can run several roles and repeat a role. Treat live tailing and historical inspection as two reads over the same records.

| Identity | Purpose |
| --- | --- |
| `hostId` | Identifies the authority. Bind local preferences, pending requests and Rex destinations to it. |
| `projectId + issueId` | Stable within that authority. A bare issue ID works only if unambiguous. Project names are labels. |
| `workflowRunId + executionId` within the issue | Separates a retry from its predecessor and each role invocation from the next. Preserve the actual lease epoch when present. |
| `traceId` | Daemon-assigned opaque handle for one execution's events. Includes one-shot PR reviews, which have their own attempt ID and no invented core lease. |
| `traceId + seq` | Immutable, increasing per-trace cursor for replay. A tool call ID pairs a start with its result within the execution. |

### Recording an execution

1. **Allocate early.** On a workgraph request, persist the issue, run, execution, role and executor mapping before relying on completion. Classify accepted, queued, starting and observed activity separately. Use the actual reported model. Associate child sessions by the adapter's request mapping and stable upstream run and child index when reported. Never join by role, issue title, current directory or timestamp alone.
2. **Ingest once.** Extend the existing observer so it can attach a trusted session or transcript reference to the matching execution when the adapter exposes one. Verify the actual `subagent:slash:update` payload against the installed runtime first. The current bridge takes ten bounded lines and a tool note. Upstream session references are optional. Track source identity and byte offset or stable event ID, commit checkpoints and normalized events together, hold incomplete lines and deduplicate after restart.
3. **Cover all execution paths.** Capture foreground workers, background outcome jobs, in-session execution, verification receipts and one-shot PR reviews. The latter currently use `pi -p --no-session`. Instrument their structured events separately while preserving read-only review tools and no coordinator dispatch. If a source provides only milestones, mark the trace `partial` with the reason. Never attribute unrelated coordinator tools to a child.
4. **Record useful evidence.** Save tool name, time, safe argument preview, result status, duration, bounded output, public messages, provider-supplied reasoning summaries when available, and links to existing plans, checks and artifacts. Record the configured thinking level separately. Private reasoning is outside the contract. Missing detail must be visible. A phase change cannot be reconstructed from the last line of text.
5. **Reconcile.** On startup read the store and audit trail, reattach trustworthy sources, then resume from saved offsets. Reconcile interrupted or missing attempts against leases and coordinator state. Mark any unrecoverable gap. Backfill historical milestones and verified artifacts only. Never replay a finalizer to recover a missing transcript.

The supervisor indexes executions, source checkpoints, events, registered artifacts, stop flags, command receipts and reconciliation records in its own database. Enforce unique source-event keys and `(traceId, seq)`. Index issue and attempt lookups. Readers page from a sequence cursor. Give each ingestion queue a finite bound. On overload, preserve lifecycle markers, emit a gap and resume from the last durable checkpoint where possible. A failed history write raises a visible health notice. Keep core dispatch independent of the observer. If command receipts cannot be persisted, refuse new mutations before performing effects.

**Privacy defaults.** Keep these files private to the account. Register only verified files under known session, proof or workspace roots. Resolve and validate symlinks and file ownership before reading. Expose opaque IDs to clients. Store allowlisted fields, redact credentials before persistence, bound each visible excerpt to 4 KiB and omit raw environments and binary contents. Strip terminal controls and direction overrides from displayed content. Treat imported text, tool results and PR titles as data. Never interpolate them into shell or Lua source.

Start with 30 days or 1 GiB of redacted detail per host, whichever binds first. Prune oldest completed traces first, retaining summaries, original event sequence bounds and a visible expiry marker. For active runs over budget retain bounded milestones and mark gaps. Keep command deduplication keys, issue history, proof, branches and retained checkouts outside trace pruning. Provide a per-project metadata-only policy. No historical detail is uploaded to an external service by the monitor.

## Rex is a release requirement

The MacBook runs the daemon, Rex server and `workg`. Pair the phone with the Mac's [Pair Device with QR Code action](https://www.superlogical.com/rex/docs/reference/mac-actions) and open the Workgraph session. Use [View Activity on iOS](https://www.superlogical.com/rex/docs/reference/ios-actions) to return to a waiting issue. The same workflow must pass on both devices before release. Keep Slack alerts while away. Rex's [program status documentation](https://www.superlogical.com/rex/docs/build/program-status) describes mobile push as future work.

| Surface | Required behavior |
| --- | --- |
| `workg rex install` | Resolve the active config, show the proposed managed include, back up changes and validate a staged config before reloading. Support `--dry-run`, idempotent updates and `uninstall` that removes only owned entries. Pin the Lua version and checksum in the binary. Preserve custom bindings and restore the previous config on failure. |
| `workg rex doctor` | Report CLI, server, host identity, installed bundle, config diagnostics, daemon compatibility and Activity support. An explicit interactive test uses fake data to verify pick, cancel, input and status clearing. Report untested capabilities honestly. |
| `workg rex open [REF]` | Reuse or create the Workgraph session with an inbox tab and command tab. Focus or open an issue view by host and full issue identity. Record opaque session and block IDs. Validate a saved binding before reuse. Opening a second view launches no coordinator. |
| Palette | Offer Inbox, New work, Import, Review this, Inspect run, Answer decision and Follow up. Request eligible targets from the CLI. Preserve the exact IDs and version the user saw. Disable writes if the host or contract cannot be verified. |
| Notifications and handoff | One designated watch pane per host publishes Activity. Other panes stay silent. On reconnect, re-read a full snapshot, focus the saved identity where valid and reconcile badges. An open question remains in the inbox until the server resolves it. |

**Native prompts.** Implement a registered Lua action using `rex.ui.pick` and `rex.ui.input`. An event handler may update status but cannot open the prompt. A prompt can reach multiple connected clients. The first response wins. Cancellation, timeout, a busy client or no compatible client causes zero writes. Use a dedicated issue view for long or sensitive content. See [Rex Custom UI](https://www.superlogical.com/rex/docs/customize/custom-ui).

Use the [Lua command API](https://www.superlogical.com/rex/docs/reference/lua) with an argv array, bounded timeouts and JSON via stdin for private input. A Lua command can run where its configuration lives. Verify `hostId` against the intended Workgraph session before a write. On a future remote host, install the bundle on that host and run the trusted local CLI there. If host-local execution cannot be verified, open the remote terminal and let the user act there. Do not type synthesized commands into an arbitrary focused shell.

### Activity mapping

| Workgraph fact | OSC 7501 report |
| --- | --- |
| Worker needs an answer | `blocked` with `kind=question` |
| Human plan approval pending | `blocked` with `kind=permission` |
| Live coordinator input | Separate `blocked` diagnostic with no issue reply action |
| Recent observed execution or running one-shot review | `working`, no invented percentage |
| Escalation, failed review, confirmed interruption or unconfirmed halt | `error` with a short reason |
| Review result or delivered work awaiting inspection | `done`, subject to current PR status |
| Ready, queued, starting, quiet, unknown, deliberately paused | Show the precise state in the inbox. Clear any obsolete working indicator. |
| Resolved or archived | Clear that record only |

Follow the [OSC 7501 record and encoding rules](https://www.superlogical.com/rex/docs/build/program-status). Use `app=workg` and `workg/<24 hex digits>` derived from host, target and attention occurrence or execution ID. Hash long project IDs. Sanitize before base64 encoding. Default to short references and reason codes in badges. Emit changes only and clear the owned subtree on exit. Reserve one of 64 records for overflow. Prioritize decisions and failures, and expose the complete list in the inbox. If offline, show stale state and one connection warning. A disconnection never counts as resolution.

### Publication

Build the CLI with Go, [Bubble Tea](https://github.com/charmbracelet/bubbletea) and composable terminal widgets. Keep network operations outside the render loop and process resize, command result and refresh messages through one model. Publish native macOS and Linux builds for arm64 and amd64, checksums, shell completions, a Homebrew formula and a compatibility matrix for daemon, CLI and Rex bundle. Ship the daemon separately with its Node and Pi requirements. Test clean installs without a developer checkout, private accounts or Slack. Keep private paths, custom skill names and example credentials out of releases.
