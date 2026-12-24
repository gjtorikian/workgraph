# workgraphd

Local TypeScript supervisor for pi-workgraph. The workg CLI, the Rex actions and the optional bot adapter use the same authenticated v1 API. Run one supervisor on the machine with the repositories, Pi, Git and provider credentials. Rex connects clients to that machine. Keep HTTP on loopback.

## First run

Use Node 22.16 or newer. From a source checkout run `npm ci`, `npm run typecheck` and `npm test`. Prepend `bin/` to PATH or install the packed npm module. A standalone install needs no dashboard checkout.

```sh
# Use either a staged copy of the old registry or a fresh registration.
workgraphd config stage "$HOME/.config/pi-workgraph-ui"
# For a fresh registry instead, use workgraphd project add /absolute/repo Project
workgraphd serve --observer
```

In a second terminal, use `workg doctor`, `workg inbox --all` and `workg rex install`. The observer opens project databases read-only and maintains a private index. It does no migrations, child launches, automatic reviews or write commands. It sees changes to issue stores. The registry and PR cache are snapshots, and coordinator status refers to this process. Use the original owner for live control during migration.

Configuration defaults to `~/.config/workgraphd` and service state defaults to `~/.local/state/workgraphd`, respecting XDG directories. Override with WORKGRAPHD_CONFIG_DIR and WORKGRAPHD_STATE_DIR. The daemon creates profile.json, a local token, a stable host identity and a SQLite journal. Protect these directories. The profile contains the token path. Never copy credentials to a phone or a public repo. Configuration can include a private .env file. Preserve WORKGRAPH_STORE, PI_CODING_AGENT_DIR and the original Git and Pi settings.

## Host tasks and subscriptions

The active host resolves a free-form task through `POST /api/v1/task-plans`. The operator chooses an exact plan and submits it through the normal receipt API. A subscribed checkout uses the existing issue workflow. Standalone tasks are addressed as `tasks/ID` in the same Inbox. No synthetic repository is added. The command `workg subscriptions` shows only watched repositories.

For a request like `fix https://github.com/example/demo/issues/931`, the host reads the issue title, body and paginated comments with `gh` when the operator submits `run` or `create`. Preview makes no issue lookup. Up to five distinct issue URLs share 40,000 characters of quoted reference text. Longer excerpts are marked. The host never follows links in that text or uses it to grant permissions. A lookup failure rejects the command before creating work. A repeated command ID returns the saved receipt. Explicit GitHub issue imports include comments within the existing import size limit.

For a task about one GitHub PR, the host can match a subscription by its Git origin or use a named checkout. Multiple matches appear as separate choices. Paths supplied by the operator take precedence. A read-only question such as `Why is https://github.com/example/platform/pull/17 failing?` shows a GitHub checks preview when the checkout matches. Only starting that task fetches check status and a bounded error excerpt from up to three failed Actions jobs. The host checks the job repository, run, job ID and PR commit. Pi receives that evidence as untrusted data and has file inspection tools only. No polling subscription is created.

A plan request has two separate options for a task that changes nothing. `readOnly` keeps the workspace unchanged. `shell` gives the task a shell. The plan of such a task has `mode: inspect` and `shell: true`. The host then copies the committed revision of the checkout into `tasks/ID/copy` in the state directory and gives Pi just the `inspect_shell` tool. Commands run offline with a clean environment in that copy or an empty scratch directory. macOS requires `sandbox-exec`. Linux requires `/usr/bin/bwrap` and working user namespaces. The host refuses the run if isolation fails. The copy has no remote. The archive of the card removes the copy. A plan with no `shell` gets file tools in the checkout itself. A request that names the PR list of a repository (`https://github.com/OWNER/REPO/pulls`) and asks for a review gives a `review-batch` with one item for each open PR that has no review of its current commit. If the request has words that can select PRs, the host asks the Pi model for PR numbers and accepts only numbers of the open list. The start makes the plan again for the items of the preview. It does not ask the model a second time.

For a writable, unsubscribed Git checkout the plan pins the committed HEAD, current branch and GitHub origin when present. The host makes a private local clone under its task directory, removes the remote and runs a coordinator on one private issue. A user can continue that result without subscribing. A missing check prompts for `/check COMMAND` through the versioned decision mechanism before any model work. Only supply a trusted single-line verification command.

The host can draft that command. A draft needs one PR link in the request, in the repository of the checkout. The words of the request select the kinds of check: format, lint, types, build and test. A request that refers to CI also uses the names of the failed checks on the PR. The PR file list selects the packages. The draft runs only script names from each package manifest, and it prefers a script that reports over a script that writes. The decision carries the draft as `suggestedAnswer`. The host applies a draft only when it arrives in an answer command. When the evidence is not sufficient, the host asks the plain question.

For a direct PR fix such as `fix PR_URL` or `get PR_URL green`, Workgraph checks that the checkout belongs to the PR's repository. On submission it reads the open PR and pins the head commit. A link used for reference, such as `see PR_URL`, leaves the checkout's revision in place.

One-off tasks fetch missing commits into a private clone. For subscribed projects the host fetches `refs/pull/N/head` into the repository's object database without updating branches, tags, the index or `FETCH_HEAD`. It verifies the exact commit before making the issue ready. Pi starts its isolated worktree there, so checks and review cover the worker's edits. An edit from a completed review uses the reviewed commit. Later replies preserve the existing worktree.

Only start edits on code you trust to run on this host. Results stay local until you request a push. The PR head must still match and the destination must be a non-base branch. This also works with forks.

Scratch work, non-Git folders, comparisons and patch-only reviews use the existing single-agent paths.

### Review and delivery

New implementations use `planned` unless System One reports at least 60% probability of low priority. That shortcut selects `reviewed` and skips the written plan. Both paths stop locally. `PWUI_TRIAGE=0` disables the shortcut. The daemon suppresses automatic finalization and outcome jobs even when an older registry or environment includes them. `workgraph_delivery=manual` carries the same boundary to the core. Existing historical issues keep their previous state.

The Inbox projects a closed, accepted issue with matching proof as **verified**. `workg diff REF` compares the reviewed Git tree with its base. `workg close REF` archives it locally.

`workg deliver REF --preview` asks Pi to draft a commit message, PR title and Markdown summary. Pi receives the host’s configured Deliver skills and extra instructions, the request, recent commit subjects, file statistics and up to 64 KiB of the reviewed diff. The draft can incur model charges. Pi runs without tools, extensions, MCP, project context or session storage. A missing configured skill or an invalid response stops delivery before signing or pushing. A push to an existing PR uses the same drafting step for the commit message when the host needs to create a commit.

The host keeps up to 100 previews in memory and reuses a draft for the same version, destination, tree and delivery settings. A restart or eviction requires a fresh preview. The operator starts delivery from that preview or with `workg deliver REF`. The versioned `deliver` command compares the exact text with the preview, checks the proof and GitHub destination again, verifies the branch is unused and the remote base matches, creates a commit from the reviewed tree, pushes a new branch and opens one pull request with `gh`. It never merges. An uncertain response leaves a receipt for inspection and blocks another publication attempt for the issue.

Delivery honors `commit.gpgSign` in the original checkout, including repository-specific signing keys for one-off tasks. A required signature must succeed before the push. If Git cannot sign, the verified change stays local and can be retried. The preview never signs. A remote using SSH may also require separate approval to read or push. For example, a locked 1Password vault can block either step even when the app remembers a previous approval.

Private reviews and file-only tasks cannot reach GitHub directly. When the current request names other PRs as links or as `OWNER/REPO#N`, the host reads each one. It adds the state, title, description, changed files and patch or `unavailable` to `mentionedPulls`. The worker treats them as untrusted data.

For a private review or a one-off task with one PR link, the planner can classify a follow-up as `draft-comment`. A worker with no tools writes a private Markdown draft from saved results, even after an interrupted follow-up. It skips the patch fetch and the review. Other workers can offer a draft at the end of a report by placing the text after a `WORKGRAPH_COMMENT:` line.

Both paths give the card a `commentDraft` and a `comment` action. An explicit `comment` command posts that draft to GitHub. It sends the text the operator supplied in `instructions` to the PR bound to the draft.

A read-only task can draft edits when it has one checkout of the repository of that PR. When the operator asks for a fix, the worker ends its result with a line `WORKGRAPH_EDITS:` (or `WORKGRAPH_EDITS: push`) and the instructions. The card then has `editDraft` and the action `pull-edits`. A `pull-edits` command starts a separate workflow at the head of the PR in a private clone, also for the checkout of a subscribed project. The new task has the title of the first task, `change` has the name of the change, its detail starts with the turns of the first task, and the first task is archived. The operator thus sees one card for one piece of work. With `push`, the host binds one update of that PR to the command and pushes after checks and independent review.

The Inbox, Rex and `workg follow` use `POST /follow-up-plans`. A tool-free Pi call uses the planner model and thinking level for the selected workspace. The planner has up to three minutes to respond. Timeouts, malformed replies and provider failures leave the card unchanged and return a diagnostic. It receives the follow-up, card, saved results and discussion. The host budgets 32,000 characters each for task history and discussion. Long threads favor the latest exchanges, the opening request and passages matching words in the question. Selection runs locally on saved data. A private task can recall discussions linked by earlier follow-ups since its last fresh review. Other cards use the current version only. The planner can respond in the conversation, propose an action or route the full request to a worker with an optional push proposal. The host renders that combination as `edit-push` for existing clients. Investigation, conditional fixes, testing and reporting can all belong to one request. It verifies the card version again and reuses the decision for 90 seconds for the same input and settings. This may incur model charges. Unclear, failed or malformed responses leave the task unchanged.

For a completed review or a published result, the planner can also propose an ordered sequence of PR actions. The host resolves the PR and commit from the selected card. It reads current GitHub checks and the Greptile app's score for that commit when requested. Conditions support all checks passing and an exact or minimum Greptile score. Steps support approval, merge using the repository's preferred method and a literal conversation comment copied from the operator's message. A merge that needs approval includes that step in the preview.

A review step can compose feedback from a saved PR review, including an approval, a request for changes or a comment-only review. The host runs the configured planner model with the PR review profile and minimal thinking for this writing pass. It records the call under `pr-review-draft`. The writer reads the full saved findings for the current revision and selects inline locations from numbered GitHub diff lines. The host resolves file names and sides, checks the diff and commit again on confirmation, and sends the approved summary, verdict and comments together in a [single GitHub review](https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request). A missing or changed location stops submission.

A client that can display this preview sends `X-Workgraph-Features: pr-actions` on the planning request. An older Inbox gets a prompt to reopen Workgraph. The client must display the proposal and submit a separate `pr-actions` command with `confirmed: true`, the original request, target and unchanged proposal. Each preview expires after ten minutes or a restart and works once. The host checks conditions again before each open-PR write, pins approval and merge to the displayed SHA, and only posts a trailing comment after a confirmed merge. It records completed steps in the command receipt. Reusing a command ID returns that receipt. The host never retries a write automatically. Slack and isolated review sessions cannot submit these commands.

A preview does not save a reply. A confirmed `follow-up` with `replyOnly` can only save a reply in the host's command journal. It cannot launch work or publish anything. Replies remain in receipts after a card changes. The current discussion is unavailable to Slack, isolated review sessions and projects that retain only metadata.

The optional [host profile](../workg/docs/setup.md#personalize-the-assistant) supplies skills and instructions to the assistant. `GET /assistant` checks the effective settings without returning private text or paths. When a PR review uses skills, the host fetches the PR description, up to 100 changed paths, up to 50 commit subjects, review summaries and inline comments for the selected PR, then checks the head. It supplies up to 30 entries from the first 100 of each discussion type and flags missing or limited data. The review stays read-only.

On an existing project PR, `workg push REF` or a confirmed push in the Inbox or Rex grants permission to fast-forward the linked PR’s exact head. The client sets the explicit `operation` field on the versioned follow-up for a push, an edit and push, or a cancellation. Free text never grants permission. A request during implementation waits for successful verification and independent review. The worker keeps its changes local. The host checks the verified tree, target repository and branch, ancestry and remote head before updating GitHub. A changed head, default branch or missing proof blocks publication. The PR can come from a fork. GitHub must report write access to that fork or both upstream write access and permission for maintainer edits. The host uses the exact head repository and branch returned by GitHub. The same branch name on the upstream repository is never a fallback. Slack reactions cannot grant a push. A new PR uses the delivery preview.

### Local archive

The v1 `close` action archives a result on the host. An unclaimed, escalated failure or a confirmed halt can be archived without changing its original phase or recording a successful check. The host retains the checkout and linked PR. An open PR alone does not bring an explicitly archived result back to the Inbox. Check the card's current actions before submitting. An active lease, unanswered decision or unconfirmed cancellation on stopped work requires separate handling.

### Workspace search

Run `workg workspaces add ~/Developer/platform --name "acme monorepo"` to name a trusted Git checkout without subscribing. Use `workg workspaces` to list names or `workg workspaces remove "acme monorepo"` to forget a name. The CLI uses the host's authenticated `/workspaces` read and versioned command API. The resolver reads `workspaces.json` beside the service profile at preview time. The default search roots are `~/Developer`, `~/src` and `~/code`.

```json
{
  "roots": ["~/Developer", "~/src"],
  "aliases": {"example monorepo": "~/src/example"}
}
```

Roots replace the defaults. A bounded search checks up to three directory levels, skipping symlinks, hidden folders and checkout contents. Explicit `--cwd` paths skip workspace inference. The configured planner identifies aliases, repository names and literal directories in free-form text. The host accepts a direct path only when the operator supplied it. A literal directory can be deeper than the search roots. The host resolves local paths, returns choices for ambiguity and rechecks workspace identity before launching work.

### Reading implementation reports

Inbox rows carry a short activity preview. Opening the issue or running `workg show REF` reads the public Markdown output for its current successful implementation or revision. The host checks the project session directory, recorded execution and output preview before opening the report in the client. Missing, expired, oversized (over 1 MiB) or mismatched reports leave the preview available. Metadata-only projects omit the report. For an accepted change, the detail also includes any saved findings from the review recorded for that tree.

### On-demand PR reviews

A bare GitHub PR link or short reference identifies a review directly. When the operator includes instructions, a tool-free call to the configured planner distinguishes private reviews from other tasks. The host extracts candidate PRs and repository names from the request. Only those targets can enter a review plan. The client checks the PR and commit before submitting the action. A filtered list can require a second planner call to select from the open PR numbers.

With the `slack-review-links` capability, `POST /api/v1/task-plans` accepts a Slack message permalink alone or after `review`. The host uses Pi’s `slack_read_thread`, verifies the channel and timestamp, then resolves the GitHub PRs in that message. The preview includes `via: "slack"`. Reviewers receive pinned GitHub targets. Slack text, permalinks and MCP credentials stay out of their prompts. Missing or inaccessible links stop before workspace inference.

With `review-batches`, preview 2 to 20 distinct PR links in one request. The server validates each head, matches any stacked branches in the same repository and creates separate private review tasks in one transaction. A new review on an existing task pins the latest head and starts a fresh conversation. Questions about an earlier result use its saved findings.

The host uses the installed Pi package's MCP runtime and OAuth store in a short-lived process. This integration was tested with Pi 1.6.0 from Homebrew. Pi's CLI currently has no command to invoke one MCP tool. A package layout or Slack response format change can make lookups unavailable. Use `pi mcp list` and, if needed, `pi mcp login slack` on the work host. The global server must be named `slack`, use `https://mcp.slack.com/mcp` and permit `slack_read_thread`. The lookup ignores project configuration and never calls a model or a Slack write tool.

Task workers still use `--no-mcp`. An allowlist of built-in file tools alone can leave additional MCP tools available, including tools that post messages. The separate Slack reaction client supplies GitHub links or explicit work requests. Its bot token and channel membership play no role in the operator's permalink lookup.

### Slack thread imports

With `slack-thread-imports`, an explicit `workg import PROJECT "$link"` uses the same Pi connection to copy the full discussion into a project issue and start work. The link can point to the parent or any reply. The host follows Slack pagination, verifies the parent and linked message and rejects incomplete results before creating issues. The description holds the thread text and author labels returned by Slack, including text beyond the usual 10,000-character import limit. No attachments are downloaded.

The parent timestamp and channel identify the thread within each project. Existing issues imported from a reply are recognized by their saved Slack URL. Repeated imports keep the original snapshot unless you explicitly request a duplicate. Workgraph never polls Slack for subsequent replies. Personal lookups use Pi's OAuth store. Keep any bot credentials in the independent reaction client.

### Queue capacity

`GET /api/v1/work` reports `taskCapacity`. Host tasks share a ceiling of 80% of available logical CPUs, rounded down with a minimum of one worker. Read-only inspections and private reviews share the review limit. Independent scratch tasks and isolated Git workflows can run at the same time, even if multiple PRs share a source. Each workflow has its own coordinator, checkout and cancellation signal. Direct writes to the same directory or an ancestor or descendant must take turns. Set `WORKGRAPHD_REVIEW_CONCURRENCY` or `WORKGRAPHD_SCRATCH_CONCURRENCY` to a positive integer to lower that group’s limit.

The scheduler staggers starts and checks CPU and memory use across the machine. At 80% use of either resource it holds new starts until each pressured resource falls to 70%. Existing processes keep running. Project coordinators have their own limits and contribute to the measured host load. Inspect `task.queuePosition`, `task.waitingFor`, `task.queueReason` and `task.runningTasks` for the reason a particular card is waiting.

For a running private workflow, `phase` comes from the coordinator. Use `displayState` to group work. Review and verification both report `reviewing`, and revisions report `working`. The most recent worker in `current` may have already finished while the next step starts. Wait for `task.state` to reach `verified` before treating a change as ready.

### Review context and standalone tasks

For a single review, the operator can name the checkout separately from the PR link, as in `review https://github.com/example/demo/pull/17 for example/demo`. If the PR has no subscription or named checkout, the host checks for a unique `example/demo` under its search roots with the same GitHub origin. The link alone grants no access to search roots. The host checks the match again at submission.

A subscription takes precedence. Otherwise the host matches the base repository against the GitHub `origin` of explicitly named checkout roots with a commit. Exactly one matching checkout gives a requested review the PR title, description, pinned patch and three tools for committed files. A new review reads the PR head. If the checkout does not have that commit, the host fetches `refs/pull/N/head` from the GitHub remote of the checkout into `tasks/ID/source` in the state directory. This private clone has no working tree and no remote. If the fetch is not possible, the host uses the first available local commit in this order: PR base, checkout HEAD. The review records the commit and its place, and reuses them on follow-up. The patch determines what changed.

The reviewer reads committed source through `repo_read`, `repo_list` and `repo_search`. Both subscribed and one-off reviews can use `inspect_shell` for focused tests at the exact PR head. The first check creates an independent shallow checkout in a temporary directory. The inspection sandbox gives commands a writable test directory and blocks host credentials and network access. It requires macOS sandbox-exec or Linux Bubblewrap. The source tools keep reading the original pinned commit even after tests write files. If the head is unavailable, the reviewer gets no shell. Patch-only reviews get no tools. Treat committed files and test results as data shared with the selected model.

### Start edits from a completed review

A reply such as `Handle all the MEDIUM/LOW work` starts a separate local workflow on **Enter** in the Inbox or on submission in Rex. The operator can preview edits first with **e** in the Inbox, **Inspect run → Start local edits** in Rex or `workg fix REF "Fix the test" --preview` in a shell. The original review keeps its read-only tools. A named checkout containing the reviewed PR commit is sufficient. No repository subscription is created.

Send `reviewTarget` and the request as `description` to `POST /api/v1/task-plans` with the host ID. The host supplies the checkout and returns a `review-edits` action. Previewing has no side effects. The client submits the action unchanged in a command envelope when the operator requests local edits. The host rechecks the card version, workspace and open PR head, then queues a task in a detached copy at that commit. If the checkout does not have the commit, the host fetches `refs/pull/N/head` from the GitHub remote of the checkout into the copy. The checkout does not change. The initial findings and latest exchange on the reviewed revision travel as reference material. The new task runs checks and independent review locally.

A completed shell inspection can also expose `review-edits` when it has one checkout and a pinned PR. For older reports, the host can recover a candidate from a single PR URL in the operator’s request and a single full commit ID in the first result. It verifies the checkout’s origin and the current GitHub head before offering edits and again at submission.

A one-off `review-edits` request can name up to four additional Git checkout roots in the operator’s instructions. The preview lists each path and commit in `references`. The host checks these against the request and checkout versions again at submission. The worker receives shallow bare snapshots of the pinned commits outside the editable checkout. They contain no working files or configured remotes. The worker is instructed to use them only as evidence. The implementation process retains its usual host permissions.

With `review-edit-push`, confirming a proposed edit and push authorizes the client to add `pushReviewedHead` with the displayed commit to that action or a project review follow-up. The host records the PR URL and approved commit, along with any observed branch and repository details. It checks push access at delivery so that local work can proceed independently. A fresh project worktree starts at the reviewed commit when the object is available locally and the executor supports `workgraph_start_commit`. The host resolves the destination from GitHub and checks it again after preparing the verified commit. A blocked push leaves the verified diff available with a reason on the card. A verified local edit can also receive `workg push tasks/EDIT_ID`. A Slack reaction, saved instruction or worker report cannot grant a push. Approval, merge and PR creation remain separate.

Each task created from a review exposes `task.editSource.issueId` and `task.editSource.headSha`. Clients can navigate between an open review and its edits without parsing titles. The read-only diff endpoint still verifies the saved proof for an archived task. Archiving disables delivery.

Repeated requests on the same review, workspace, PR commit and instruction reuse an open active, waiting or verified edit task. Workgraph preserves the original scope when resolving a verification question. When configured checks and root detection yield nothing, a complete PR file list can select the affected Rush or npm packages in the isolated checkout. Before testing, Workgraph checks each package in the edit checkout and installs missing dependencies using the repository’s Rush wrapper or a package lockfile. Temporary checkouts used to test against the base commit get their own setup. It asks for an explicit `/check COMMAND` if it cannot cover every file. A reply of `/check auto` on a waiting review edit task rechecks the PR head and retries detection.

The host binds the checkout identity to the preview and checks it again before starting Pi. Unknown and ambiguous matches get the patch alone with tools disabled. An existing patch-only conversation keeps those permissions. Naming a checkout starts no coordinator, discovery or repository polling. Linked PR status still refreshes independently.

Each standalone task has its own directory. Scratch directories are under `$WORKGRAPHD_STATE_DIR/tasks` and persisted requests, results, and trace events are in `state.db`. Protect these as private data. Writable Pi runs have shell access with the operator's permissions. Only use trusted paths. Multi-workspace comparisons use inspection tools. A single-agent host task has no limit on its total time. The host stops an attempt when Pi reports no activity for 30 minutes. Set `WORKGRAPHD_TASK_IDLE_MS` in the service environment to change that time. One-off checkout reviews get a wrap-up notice in tool results after 12 minutes of work. This includes private shell inspections that the planner identifies as PR reviews. The reminder lets the reviewer finish a pending check. From that time, each tool result tells the reviewer to return its result and to name the areas that it did not read. The notice does not stop the worker. Set `WORKGRAPHD_REVIEW_WRAPUP_MS` to change that time. Subscribed PR reviews with tools get a notice after 80% of their deadline. Their hard limit defaults to 15 minutes and is configurable with `PWUI_REVIEW_TIMEOUT_MS`. Private Git workflows get two hours overall. Pi Workgraph sets its own implementation and revision limits, which default to 90 minutes per attempt. After an interruption, inspect the workspace before resuming. See the [daily guide](../workg/docs/daily-use.md) for examples.

## Test one real pull request

Use this from any directory on the work host with Git, an authenticated `gh`, Pi and `workg` on PATH. The installed observer can stay running.

```sh
pr='https://github.com/OWNER/REPO/pull/123'
workgraphd review-pr "$pr" --check
workgraphd review-pr "$pr" --rex
```

`--check` reads GitHub metadata and the patch, prints the open PR's URL, head SHA and byte count, and exits before invoking Pi. The patch must be nonempty. The host sets no limit on its size.

`--rex` starts a real Pi review with your provider credentials and may incur model charges. It fetches the base commit into a temporary directory and supplies the PR changes as a patch. The launcher invokes `workg review` against a temporary host restricted to that URL and head. Coordinators and automatic reviews stay disabled. Pi has read-only tools. Findings print in the launching terminal and stay off GitHub.

Join the **Review OWNER/REPO PR #123 …** session in Rex. Scroll with the arrow keys. **Tab** shows reviewer runs and **Enter** opens tool events.

- **Ask Pi** by typing a question or suggestion and pressing **Enter**. Each message starts a read-only Pi run with the patch and previous findings and may incur model charges.
- **Approve & Merge** by typing `/merge` or `merge` and pressing **Enter** after a completed review. The merge of the displayed PR and commit starts at once. Check the PR and commit before you type the command.

Only the merge command can write to GitHub in this session. It uses the host's `gh` account to approve when needed and squash-merge the reviewed commit. It requires successful checks and a repository that allows squash merges. Missing checks, unfinished checks and failed checks stop the action. If the revision changes, start a fresh review. GitHub may retain an approval even if the merge fails. No merge is queued for later.

Leave the launcher open while you work. It prints the first review. Revised findings appear in Rex. After you finish, press Return at the launcher's final prompt to close the monitor and remove the temporary checkout and history. Omit `--rex` to print a single review and exit without opening a monitor.

## macOS service

Run after initializing the directories. Use the permanent absolute location of the daemon.

```sh
plist="$HOME/Library/LaunchAgents/com.workgraph.workgraphd.plist"
umask 077
python3 scripts/launch-agent.py --node "$(command -v node)" \
  --daemon "$HOME/.local/lib/workgraphd/bin/workgraphd" \
  --config "$HOME/.config/workgraphd" --state "$HOME/.local/state/workgraphd" \
  --port 4520 > "$plist"
plutil -lint "$plist"
launchctl bootstrap "gui/$(id -u)" "$plist"
launchctl print "gui/$(id -u)/com.workgraph.workgraphd"
# Stop before offline administration or replacement
launchctl bootout "gui/$(id -u)/com.workgraph.workgraphd"
```

The agent uses the standard macOS scheduling policy so the API can answer Rex while workers run builds. It writes `service.log` and `service.err` under the state directory. Reconnect via Rex after login. Closing the terminal leaves the service running.

For .NET checks, run `"$HOME/.dotnet/dotnet" --list-sdks` or use the location of your SDK. Pass `--dotnet-root "$HOME/.dotnet"` to `launch-agent.py` if that installation lists the required SDK. The generator checks the installation and puts it first on the service's `PATH` for `dotnet test`. It also sets `DOTNET_ROOT` for app hosts. This affects every project on that Workgraph host. The interactive shell keeps its own tool selection. Generate a replacement plist in a temporary file, validate it and reload the service when idle.

For Rust projects with a pinned toolchain, use `--rustup-bin "$HOME/.cargo/bin"` or `--rustup-bin "$(brew --prefix rustup)/bin"` when rendering the LaunchAgent. The selected directory must include executable rustup, cargo and rustc proxies. Confirm the intended version with `cargo --version` from the project using the same path.

If Rex shows a timeout, check `workg status` and the two logs before restarting. A delayed snapshot can leave the previous task state on screen while workers are still running. The Inbox retries on its own. A restart interrupts those workers. After a long pause, `service.err` records the timer delay and how much CPU time the daemon used over that interval. Sleep can also cause a delay.

For an existing LaunchAgent, `plutil -extract ProcessType raw "$plist"` shows the policy on disk. If it says `Background`, use `plutil -replace ProcessType -string Standard "$plist"` and `plutil -lint "$plist"` to keep the same paths, mode and environment. The change takes effect at the next login or when you unload and load the job while it is idle. A kickstart alone reuses the loaded definition.

### Daily operation on the active service

The active host tracks only PRs linked to project issues and private tasks. It records GitHub head, check counts, review status, conflicts, discussion counts and merge state. `workg prs --refresh` requests the same bounded sweep. Only the host's existing approval and delivery commands can write to GitHub. Reads never start reviews or import a backlog.

`GET /api/v1/brief` returns pending requests, observed changes and priced usage. Ordinary Inbox reads and Slack heartbeats leave the shared cursor untouched. Send the displayed cursor and host ID to `POST /api/v1/brief/read` to advance it monotonically. `GET /api/v1/stats` groups recorded implementation evidence by run and observed models. Missing prices stay unknown. The journal retains compact change labels, identifiers and usage counters separately from expiring tool previews.

`GET /api/v1/usage` returns filtered totals, a breakdown by stage and model, and the most recent 30 calls or stage totals. Filter by `projectId`, `issueId`, `stage`, `model`, `runId` or `hours`. Page with `limit` (up to 500) and `before` set to the previous `nextBefore`. The stats endpoint includes the same unfiltered breakdown. The ledger stores counters, identifiers, timing and status separately from prompts and responses. Pi reports a cost estimate in USD. An absent or zero price stays unknown.

The host observes terminal assistant messages, including tool turns and retries. Child calls arrive through the optional pi-workgraph observer. If the supplied calls fail to reconcile with the child total, the total replaces those calls. Older adapters remain usable at execution granularity. Task routing, workspace selection, follow-ups and publication drafts use Pi JSON events so those model calls also appear in the report. A call with no existing card is attributed to the host.

Use `workg usage --project host` for calls made before a card exists. Shared coordinators report at project scope. Use `workg usage --run RUN_ID` for the worker stages of one workflow. The model and cost belong to the turn that Pi reported. Provider retries hidden from Pi and historical calls with no observations are unavailable.

For silent Slack intake, set up the bot's [reaction listener](https://github.com/gjtorikian/gjt-bot-ian#board-reactions). Its authenticated heartbeat reports only configured reactions, mode and the most recent disposition. Restarting the host clears this status until the next heartbeat.

See the [daily guide](../workg/docs/daily-use.md) or run `workg guide`. Register trusted Git roots with `workg projects add .` while the host is running. Eligible local work may launch immediately. `workg projects remove NAME` requires an idle project and asks no question. It keeps the checkout and store. Both operations use authenticated v1 commands and receipts. The offline admin commands below are still available during maintenance.

`workg discover` uses the host's GitHub CLI account for a one-time search. It filters up to 100 recent results in each category to registered GitHub origins and reports limits and partial failures. Discovery never imports work. `workg status` includes last contact from a Slack adapter that identifies itself with `X-Workgraph-Client: slack` on an authenticated Inbox read. This timestamp resets at restart.

### Worktrees after a merge

The active host checks for a clean implementation checkout when it observes a merged delivery, including cached merges at startup. This covers subscribed projects and private implementation tasks. A PR imported for review, a closed PR without a merge and a local result awaiting publication each leave files in place. Observer and temporary PR sessions perform no cleanup.

The host verifies the delivery URL and commit, accepted tree, issue and run identity, Pi manifest, Git registration, branch and checkout path. It skips active work, locks, hidden index entries, submodules, edits, untracked files and ignored files. A delivered tree may still have staged changes because publishing uses the reviewed Git tree. Those files stay put. Run `workg show REF` to see the latest cleanup result. The next linked PR check retries skipped checkouts. Use `workg prs --refresh` for an immediate check.

Removal uses `git worktree remove` without force. The source checkout, private task base, branch, issue history and manifest remain. A receipt beside `workspace.json` pins the retained commit for a later Pi follow-up. Install the matching pi-workgraph adapter with the host to support reattachment. Back up the receipt with the manifest.

### Move an existing board to the active service

1. Stop intake and the Slack scheduler. Drain the old server, disable its restarter and stop the observer. Record intentional coordinator stops. Only one supervisor may own the stores.
2. Compare the staged registry with the original using `workgraphd config check "$HOME/.config/pi-workgraph-ui/registry.json"`. Check that the PR caches agree, the service uses the same Pi directory and store policy, and any required import credentials are in the private daemon environment.
3. Run `workgraphd inspect` and reconcile live work before proceeding. Back up with `workgraphd backup "$backup/sqlite"` under a fresh private directory. Save the other files listed under Operation and the observer plist. Verify the copy with `node --import tsx scripts/verify-restore.mjs "$backup/sqlite" "$legacyCheckout" "$(command -v workg)"`.
4. Run the disposable rehearsal below. After it passes, regenerate the LaunchAgent with `--active --port 4517` in place of `--port 4520`. Keep the original config and state paths. Bootstrap it and compare `workg doctor --json` and `workg inbox --all --json` with the observer. Check the host ID, project IDs, pauses, attention and any active runs. Reopen the Inbox using `workg rex open`.
5. Point the bot's `WORKG_PROFILE` at the absolute path to the daemon's `profile.json`. Retain its seen file, schedules, run history and thread sessions. Resume at most one scheduler.

For rollback, stop intake and drain the active service. Check pending commands and external effects before switching back. Preserve the latest stores and receipts. Restoring the observer plist and bootstrapping it again returns to read-only operation. Verify host identity and issue state before enabling a writer.

## Operation

Run offline commands after draining and stopping this service. Every administrator takes the profile lock.

- `inspect` reports stores, issues and leases. `backup NEW_DIRECTORY` snapshots the registry, PR cache and databases using the SQLite backup API and verifies their integrity. Also preserve service state, Pi settings, proofs, attachments, retained worktrees, refs, manifests and bot state separately.
- `config export`, `config check FILE` and `config apply FILE` validate and replace a registry while preserving the previous copy. The check reports changed sections. Protect exported settings.
- `project add PATH [NAME]`, `project remove ID`, `project group ID NAME`, `project pause ID`, `project unpause ID` and `attachment add ID FILE` manage registrations, coordinator auto-start and images. A coordinator pause does not suspend other automation.
- `serve --active` enables automation and commands on port 4517. Drain and disable the old owner and restarter first. Reconcile stale leases and interrupted effects, test backups, preserve manual coordinator stops and use an isolated single-project registry for the canary. An active service starts automation immediately. `--legacy` additionally enables the old unauthenticated loopback routes for temporary compatibility. Keep it off unless needed.
- In tests only, a different active port requires an explicit WORKGRAPHD_SANDBOX containing every repository and resolved database. Isolate configuration, state, Pi and external executables too. A port number alone does not isolate a project.
- Check a lost reply with `workg command UUID`. Pending receipts become unknown on restart. Use `workg reconcile UUID` on a merge notice to verify the pinned PR on GitHub and record its observed outcome. `workgraphd reconcile UUID --github --preview` shows the evidence without recording it. Neither operation retries delivery or approval. If verification is inconclusive, investigate the work store, Git and the provider before using `workgraphd reconcile UUID EVIDENCE` offline.

## History and tests

The v1 contract lives in [contract](contract). The journal holds redacted event previews for up to 30 days or 1 GiB of event bodies with periodic pruning. Receipt keys, trace identity and expiration markers persist separately. Use WORKGRAPHD_METADATA_ONLY with comma-separated project IDs to suppress new event previews for those projects. Existing history and underlying issue artifacts remain. Redaction is best effort. Treat the journal as private. Public summaries and tool events depend on executor support. Missing data is explicit. The structured Pi review runner uses read-only tools and limits patch size to 100 KB.

Run `node --import tsx scripts/benchmark.mjs /absolute/path/to/workg` to exercise a disposable registry. The supervisor, shared projections and their existing tests originate from pi-workgraph-ui at f12f08f under the included MIT license. The transition module in shared/plan-review.ts is pinned from pi-workgraph. Keep it synchronized when changing plan policy.

For a migration rehearsal, run `node --import tsx scripts/verify-restore.mjs BACKUP_DIRECTORY LEGACY_CHECKOUT /absolute/path/to/workg` from this checkout. It restores the database snapshots into a temporary directory, verifies integrity, reads them with the observer and compares identity, status, column, attention, actionable decisions and PR state with the legacy reader. It exercises neither external providers nor worktree recovery.

## Rehearse implementation and local review

With Pi on the path and a local pi-workgraph development checkout, run the following command. The rehearsal uses the real Pi coordinator, test executors and a simulated System One response. It uses a temporary Pi home, disables network Git, and checks the two planning paths, the missing-check prompt, diff, PR preview and archive. It creates no PR.

```sh
node --import tsx scripts/rehearse-workflow.mjs "$(command -v workg)" "$HOME/Developer/pi-workgraph"
```

## Rehearse the operator flow

Run these commands in the source checkout with the development dependencies installed.

```sh
node --import tsx scripts/rehearse.mjs "$(command -v workg)"
node --import tsx scripts/rehearse.mjs "$(command -v workg)" --rex
```

The first command uses disposable Git and SQLite data, simulated GitHub and Pi processes, and the installed client to test review, tools, answering, restart and receipt replay. The second adds Mac and iPhone checks. Run `workg rex install` after updating the CLI. The legacy argument for an absolute path to workgraph.lua still works when the file matches the installed bundle.

To include [gjt-bot-ian](https://github.com/gjtorikian/gjt-bot-ian), supply its local source checkout. The rehearsal uses the real bot adapters and a simulated Slack client. It verifies that an existing decision stays silent, a new review generates one notification and retrying the same reaction after restart returns the original receipt. Without `--rex` it also names a second checkout, submits a private review through a reaction, checks the one-line DM and removes the name without subscribing.

```sh
WORKGRAPHD_REHEARSAL_BOT="$HOME/Developer/gjt-bot-ian" \
  node --import tsx scripts/rehearse.mjs "$(command -v workg)"
```

1. Keep the launcher open and join the temporary **Workgraph rehearsal** session on both devices. In the iPhone palette, choose **Workgraph · Inspect rehearsal**. Only this action uses the temporary profile. Return in the launcher also requests the picker.
2. Choose **Sample decision → implementer · interrupted → tool-end · check → Answer decision**. The compatibility failure is a fixture. Press **Esc** in the answer field and make sure that the sample still needs a decision. Repeat, type an answer and send it once.
3. Press Return in the launcher if it is waiting. It checks for an existing answer before opening a picker. After restart it verifies the receipt, exactly one answer, and the ready state. Press Esc back to the Inbox on both devices. The separate sample PR can still need attention.
4. Press Return in the launcher to finish. To stop early, type **q** and Return at its prompt. The launcher closes its temporary monitor and stops the test server.

If Rex skips a prompt, the same Inbox stays open. Pressing **a** on the sample decision tests the terminal answer path separately. Record native picker and Activity results on the phone before signing off on device support.
