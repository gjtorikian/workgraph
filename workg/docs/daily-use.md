# Workgraph daily guide

Run `workg guide` to read this offline. **New machine?** See [Set up Workgraph](setup.md) or run `workg guide setup` on a machine with the CLI.

## Start here

One computer owns the checkouts, stores and running work. In this setup it's the MacBook. Keep it awake and reachable. The Mac's LaunchAgent starts `workgraphd` at login. A phone or another laptop only needs Rex and access to that host.

1. Connect Rex to the work host. Join **Workgraph**.
2. Open **Inbox**. Use **↑↓** to select a task and read it immediately. **Space** pages through the details while the arrows stay on the list. **Enter** moves into the details. **Esc** returns to the list. Use **n** for a new task, **b** to catch up and **h** to show the archive.
3. Open **Command** for an ordinary shell. Try the commands below.

```sh
workg status
workg brief
workg workspaces
workg subscriptions
workg discover
workg inbox
```

**Opening Workgraph** creates or reuses a Rex session. Run `workg rex open` on the host or choose **Workgraph · Inbox** from the palette. Closing the window leaves the daemon running. Open the palette with ⇧⌘P on Mac or from the session on iPhone.

**After a reboot**, log in to the work Mac, open Rex and run `workg status`. If the daemon is active, `workg rex open` brings back the Inbox. For a stopped service or a replacement Mac, see `workg guide setup`.

## What changed while I was away?

On the phone, use **Workgraph · Brief** in the palette. Pick an item to open it. **Linked PRs** and **Quality and cost** are in the same picker. **Mark this brief read** updates the shared position for the work host. Opening a row or cancelling leaves the brief unread.

In the live Inbox press **b** for the brief or **s** for stats. Move with the arrow keys, **Enter** to open a referenced item, **Esc** to return, **m** to mark the displayed brief read.

```sh
workg brief
workg brief --peek
workg brief --since 24h
workg stats
workg prs
workg prs --refresh
```

The host records changes even with no Rex clients connected. The first report starts with current work and leaves existing archives alone. Pending decisions stay visible until resolved. The brief includes local results, verification failures, GitHub activity and recorded model cost. It uses stored facts and makes no calls to a model.

An interactive `workg brief` marks its displayed changes read after printing or finishing the last page with **Enter**. **q** cancels the pager. `--peek`, a time range, JSON and piped output leave the position alone. Use `--mark-read` to acknowledge scripted output. Older clients marking a brief read cannot hide newer changes. The hour range accepts whole hours from 1h through 720h and covers only observed history.

## Start a task anywhere

In Rex, choose **Workgraph · New task** or press **Tab** or **n** in the Inbox. Describe the task or paste a PR URL. Check the proposed workspace and whether Pi can edit files. Pick a checkout if several match. Press **Enter** to start, or **Esc** to leave the task unsubmitted. In the terminal use **←** and **→** for choices and **Esc** to edit the draft.

```sh
workg run "Draft a blog post about SQLite"
workg run "Fix the flaky test in demo"
workg run --preview "Compare demo and demo-js"
```

For a GitHub issue, type `fix https://github.com/example/demo/issues/931` in **New task**, or use `workg run --cwd . "fix https://github.com/example/demo/issues/931"`. When you start the task, the host reads the title, body and comments with `gh` and passes them to the planner alongside your request. **New project issue** and `workg add` work the same way. Preview skips the lookup. If GitHub can’t supply the issue, Workgraph reports the error before creating the task.

You can include up to five distinct issue URLs in a task. Workgraph marks any text it cuts to fit the shared 40,000-character limit. Use **Import** when you want the project to recognize the same source on a later import.

For a question about a PR, try typing this in **New task**.

> Why is https://github.com/example/platform/pull/17 failing?

The host matches the GitHub owner and repository against subscribed checkouts and named workspaces. The folder can have any name. You can name the folder anywhere in a request. For example, `Can you implement https://github.com/example/demo/issues/88? It's at ~/src/projects/frontend/demo`. The planner selects the literal directory even outside the search roots. Check the preview or use `--cwd ~/src/platform` to set the workspace directly. Quote paths with spaces. Use a path on the work host. In the Inbox, changing the draft clears its old lookup error and cancels a lookup in progress. Press **Enter** to preview the new destination, then **Enter** to start.

**Read-only inspection · GitHub checks and failure excerpts** means that starting the task reads the PR's check status and short error excerpts from up to three failed GitHub Actions jobs. This requires one matching GitHub checkout. The preview reads no logs. Pi can inspect local files and receives the checked commit ID when available. Your checkout can be on a different commit.

The two choices of a read-only task are separate. **Read-only** means that the workspace does not change. **Shell** means that Pi can run commands. A question about a PR, other than a question about failed checks, gets a shell, because the PR is on GitHub and not in the files.

For other requests a preview can use your configured Pi model to identify repository names. The same model answers two questions: does the request change files, and does it need commands or Git history. A request that changes no files and needs commands gets **Read-only inspection · shell in a private copy**. The host looks them up locally. Only the text of your request goes into that model prompt. Your checkout inventory stays local. An unknown workspace name stops the request. A preview starts no work. Both inference and execution may incur model charges.

**For an exact destination**, use the following forms. They skip inference and begin immediately. Use `--preview` first to see the destination without starting.

```sh
workg run --scratch "Write a launch checklist"
workg run --cwd . "Fix the flaky test"
workg run --cwd ../api --cwd ../web "Compare login flows"
workg run --read-only --cwd . "Explain the build"
workg run --read-only --shell --cwd . "Run the tests and explain the failures"
```

- **Scratch** gives a standalone task its own directory on the work host. The name describes where it runs. The result, files and conversation survive for follow-ups. Use `workg show REF` to find them.
- **One unsubscribed Git checkout** gets a private copy of the selected commit for this task. Your staged, untracked and uncommitted files stay in the source checkout. The task appears as `tasks/ID`. No subscription or store is added to your repo.
- **A folder outside Git** runs Pi directly in the selected directory. Like scratch work, it has no Git review or PR step.
- **One subscribed checkout** sends changes through the usual Pi Workgraph workflow, with its planning, review and check rules.
- **`--read-only`** keeps the workspace unchanged. Pi gets file inspection tools only. It reads the checkout as it is, with the files that are not committed. **Multiple workspaces** always work this way. To change code in several repositories, submit a task for each.
- **`--read-only --shell`** also gives Pi a shell. The preview shows **Read-only inspection · shell in a private copy**. The host copies the committed revision of one Git checkout. Pi can run offline commands and tests in that copy. The host supplies the metadata and patch of PRs you name and tries to fetch a matching PR head into a new copy. Your checkout does not change. Files that are not committed are not in the copy. The copy stays for follow-ups until you archive the card. With no workspace, the task runs in a private directory.
- **A PR URL** pasted into New task or passed to `workg review` starts a private review. In New task, the short reference `review example/demo#12` names the same PR. When you include a request with the link, the planner interprets it. Workgraph checks the target against your text, fetches the diff and verifies the PR commit. A subscribed project or a unique [named checkout](#name-a-checkout-without-subscribing) gives Pi read-only tools. Other reviews use the patch alone. GitHub checks and approvals refresh separately, so **GitHub status pending** can appear after the review is ready.
- **A PR list** such as `review https://github.com/example/demo/pulls`, `review every open PR in example/demo` or `review all open PRs in ~/src/demo as separate cards` starts one private review for each open PR that needs one. Each review has its own card. See [Review each open PR of a repository](#review-each-open-pr-of-a-repository).
- **A Slack message link** can identify one or several GitHub PRs. Use the link alone or type `review` before it. See [Status and Slack](#status-and-slack).

Writable standalone runs have the work host's permissions, including shell access. Read-only shell commands use macOS `sandbox-exec` or Linux Bubblewrap with user namespaces. They have access to system tools and a writable private directory, without the host environment or network. If isolation fails, the task stops. Commands that need to download dependencies may fail. `workg run` starts a task in a single inferred workspace at once and prints the workspace. Use `--preview` to see the workspace first. Multiple matches always require selection.

### Why a task is queued

Open the card or use `workg show REF` to see its position, prerequisites or reason for waiting. A worker is one running task. A standalone task can run alongside private reviews and other tasks in their own directories. Read-only inspections share capacity with private reviews. Each one-off Git workflow has a private checkout. Edits for different PRs in the same repository can run together. Tasks that write directly to the same directory or a directory inside it take turns. A task with `--after` waits for its prerequisite. Follow-ups join the queue at the time you send them.

**Quiet** means the worker has gone at least 90 seconds without reporting activity. A build or model call could still be running. **No worker report** (`unknown` in JSON) means the host has no report for this attempt. Neither state confirms a failure. Use **Enter** to inspect runs before deciding to retry.

`workg status` shows running and queued host tasks and recent CPU and memory use across the machine. The host starts at most one task per half second. It stops starting tasks when either reading reaches 80%. Each busy resource must fall to 70% before starts resume. Existing builds keep running and can exceed that threshold. The worker count also scales with the available CPUs. A host with 14 logical CPUs allows 11 host tasks. Subscribed projects run their own coordinators, so the Inbox working count can differ from the host task count.

A single-agent host task has no limit on its total time. The host stops it when Pi reports no activity for 30 minutes: no part of a model answer and no tool step. Use **Stop work** to stop a task that must not continue. Checkout reviews get a wrap-up notice in tool results after 12 minutes of work. This includes private shell inspections that the planner identifies as PR reviews. The reminder lets the reviewer finish a pending check. The reviewer then returns the findings that it verified and names the areas that it did not read. The run log shows the line “The host asked the reviewer for its result after 12 minutes.” Other work has a time limit. The clock starts when a worker starts. Queue time doesn’t count against it. Project implementation and revision attempts default to 90 minutes each. In Pi, use `/workgraph implementation-timeout` inside a project to check its limit, append a number of minutes to change it, or append `default` to reset it. This applies to future attempts. Private Git workflows also have a two-hour overall limit.

## Archive a card

Run `workg archive REF` (also called `workg close REF`) to remove a finished result or a stopped task from the Inbox. This keeps the history and checkout, even for a failed run. It leaves the PR open on GitHub. In the Inbox, press **?** and choose the archive action when available. The Inbox sends it at once and does not ask again. To open an archived card again, press **h**, select the card and send a follow-up.

To move an archived task back to the Inbox with no new run, press **h**, select the card and press **u**, or run `workg unarchive REF` (also called `workg reopen REF`). The card comes back as it was. This works for host tasks, the cards under **Tasks**. A follow-up on an archived card also opens it again, and starts a worker.

Use `workg halt REF` first if you intend to stop a running task. Wait until the card shows that the worker stopped before archiving. `workg delete` removes history at once and asks no question. To read an archived card, press **h**, or run `workg inbox --all` and `workg show REF`.

## From a local change to a PR

A Git implementation starts from a committed revision. The planner usually runs first. If System One (Clef) gives low priority a probability of at least 60%, Workgraph skips the written plan. No score means plan first. Either way, the implementation needs checks and an independent review. `workg show REF` shows the planning path and any recorded score.

For a one-off checkout without a detected check, the Inbox asks for one before starting Pi. Use **Answer decision** or `workg answer REF`. Reply with `/check` followed by the exact command, for example `/check make test`. It runs in a clean checkout on the host, so include required setup on that line and leave out secrets. Close the task if you don't want to run a command.

The host can draft the command for you. Put one PR link from the same repository in the request, for example `fix the lint errors on PR_URL`. The host reads your words to select the kinds of check: format, lint, types, build and test. If you refer to CI, it also reads the names of the failed checks on the PR. The PR file list selects the packages. The card then shows **Draft answer**. Press **a** to put the draft in the answer field, then **Enter** to accept it. Edit the text first to change it, or press **Ctrl+U** to clear it. In a shell, `workg answer REF` shows the draft, and **Enter** accepts it. The host runs a draft only after you accept it.

To change an existing PR, name the PR as the place of the work: `fix the lint errors on PR_URL`, `address the review comments on PR_URL` or `get PR_URL green`. The preview then shows **head of PR #N**. The task starts from the PR head, not from the branch that your checkout has. You do not have to fetch the PR. The host fetches the head into its private copy, and your checkout does not change. After **verified locally**, type **push** or run `workg push REF` to update the PR branch. This works for forks too. Only start edits on code you trust to run on your host. A link in any other position, for example `see PR_URL`, is a reference only. That task starts from the commit of your checkout.

**Verified** means the change is local. Substitute the reference from the Inbox for `REF`.

- **Inspect** with **v** or `workg diff REF`.
- **Request changes** with **f**, **Follow up**, or `workg follow REF "Add a regression test"`. The next version gets another review.
- **Keep it local** with **?** then **Keep local and archive**, or `workg close REF`. This archives the result.
- **Preview** with **Make a PR** then **Esc**, or `workg deliver REF --preview`.
- **Open a PR** by confirming the preview in **Make a PR**. In a shell, `workg deliver REF` publishes immediately.

Use **Workgraph · New task** and type **make a PR** to choose among eligible results. Pressing **d** in the terminal opens the same preview. Check the repo, base, branch, commit message, PR title and description. **Push branch and open PR** in Rex, or **Enter** on the terminal preview, publishes. **Esc** keeps the result local. `workg deliver REF` publishes at once, and `workg deliver REF --preview` only shows the plan.

Pi drafts the text from the verified change using the work host’s Deliver skills. A preview may use model credits. It never pushes or opens a PR. Workgraph reuses the draft for the same reviewed change while it remains in the host’s preview cache. If drafting fails, the verified work stays local and you can retry.

Use your own words in **Follow up** or `workg follow REF`. Your planner model receives your question, the card, excerpts from saved results and discussion, plus any [personal instructions](setup.md#personalize-the-assistant). This may incur model charges.

Try `workg follow REF "Why does the first finding matter?"`. When the saved evidence is enough, the planner can answer directly. This leaves the run, findings and verification intact. The Inbox and `workg show REF` show recent exchanges for the current card version. On a private task, the planner can also recall earlier discussions linked by follow-ups, even after a restart. A fresh review starts a new conversation. If a thread is long, naming the topic in your question helps Workgraph find older passages. A question that needs fresh evidence may start a read-only investigation.

A delivery request on a card without a linked PR opens a preview only, even in the shell. During a run, wait for **verified locally** and press **d**. A delivery request leaves the run alone and queues no push. If the planner cannot interpret the reply, nothing starts. Try a more specific request or choose an action.

After publication, Workgraph tracks checks and reviews for the linked PR. Fixes, replies and merges need a separate request.

Delivery creates a new branch with the exact reviewed tree. Later edits in the worktree stay out of it. An existing PR, an empty change, mismatched GitHub origins, a missing proof or a changed base prevent publication. A new review invalidates old previews. Approval and merge are separate operations. If a push or PR response is uncertain, check GitHub and `workg command UUID` before doing anything else.

**If delivery needs your signature**, unlock the signer on the work host. Workgraph follows `commit.gpgSign` in the original checkout. If it reports that signing failed and nothing was pushed, the verified result is still available. Retry delivery after unlocking. Previewing the change requires no signature.

**To update an existing PR**, use `workg push REF` or **Push verified change** in Rex. You can also ask for a push in a follow-up and confirm the proposed action. If work is still running, the host waits for checks and independent review. Ask to cancel a pending push to withdraw it. A changed PR head, the default branch or missing verification stops the push. For a fork, you need write access to the fork or upstream write access with maintainer edits enabled. Workgraph targets the PR author's branch. If access is missing, the card explains why and keeps your verified edits. You can retry with `workg push REF` once you have access. Signing can still require you at the host. Pushing may trigger a repository’s auto-merge rules.

A push authorizes the update to that branch only. For a new PR, use **Make a PR**. For approval or merge, use the separate review actions.

**To merge from Rex**, run `workgraphd review-pr "PR_URL" --rex` on the host and join the dedicated **Review** session. Read the review, then type `/merge` and press **Enter**. This publishes your approval if needed and squash-merges the PR at once. Typing `merge it` on an implementation card leaves the task unchanged.

## Follow a task

Standalone tasks appear alongside project issues. Copy a task reference from the Inbox and substitute it below.

```sh
workg show tasks/t-123
workg runs tasks/t-123
workg tools tasks/t-123
workg follow tasks/t-123 "Add an example"
workg answer tasks/t-123
workg run --scratch --after tasks/t-123 "Summarize the result"
workg close tasks/t-123
```

Results stay in the Inbox until you close them. Highlight a task to read the result and earlier requests. Press **f** to follow up or **a** to answer a question. Use `workg halt REF` to stop an attempt and `workg resume REF` to run it again. Inspect changes before resuming. A daemon restart marks an active attempt interrupted. Queued work survives.

Use `--after` with a standalone task ID to wait for its result. Repeat the flag to combine prerequisites. A task waiting for a decision must receive an answer first. History is stored on the host. Closed tasks are visible with **h** or `workg inbox --all`.

### Read the Inbox

The list in `workg` and the output of `workg inbox` use the same sections. Empty sections stay hidden.

| Section | What it means |
| --- | --- |
| **Needs you** | A question, plan approval, failure, stale review or stopped task needs a decision. |
| **Ready** | A review, answer or verified change is available to read. A PR can still have failing CI. |
| **Reviewing** | A PR review, independent code review or verification is running. |
| **Working** | A worker is planning, investigating or editing. |
| **Queued** | The task is waiting to start or retry. Select it to see why. |
| **Archive** | Press **h** to show completed or closed cards. |

Read the section to see where the task is now. For example, **Reviewing changes** with **Last run · implementer finished** means the edit is waiting for its verdict. It moves to **Ready** once review and checks pass, or back to **Working** if it needs revisions.

For subscribed projects and one-off workflows, the row and focused details show the current step and elapsed time. **Running checks**, **checking base**, **independent review** and **rechecking blockers** each have their own timer. A temporary refusal shows the reason while the task waits to retry. If the isolated checkout changed branches, the card moves to **Needs you**. Inspect the checkout and preserve edits before restoring the managed branch and resuming.

While a one-off edit is queued, working or waiting for an answer, its row represents the original review in the Inbox. Press **e** to cycle through the edits and original findings. Search for the review ID, press **h** or use `workg inbox --all` to see the review separately. Both results appear as soon as editing finishes. New PR commits and decisions on the review always stay visible.

Press **v** on a verified edit to see the reviewed diff. If there is one verified edit for this review and commit in the archive and no open edit, **e** on the review opens that saved task. Press **e** again to return, or **v** on either card to read the diff. Neither shortcut starts work. For a new request, use **Tab** on the review or **? → Local edits** to preview it first.

In Rex, select **View saved edit**. If you have several saved results, press **h** in the terminal and choose one. You can also use `workg diff tasks/ID`. Delivery stays disabled on archived tasks.

If you pasted a GitHub files tab URL such as `can you review https://github.com/example/demo/pull/17/changes ?`, a new preview shows **Private review**, the canonical PR URL and the commit. Earlier read-only inspections keep their original access. **Reading local files** means the worker can inspect files in the selected directory and has no pinned PR patch.

### Ask about a specific item

A question can name a different PR, for example `does https://github.com/example/demo/pull/19 supersede this?` or `compare this with example/demo#19`. A reviewer cannot open links, so the host reads each PR that your request names. The reviewer gets its state, title, description, changed files and patch as data. A bare number such as `#2` is not read as a PR, because it can be the number of a finding. A task that has a shell reads GitHub by itself.

Highlight a task to see the latest request and result. During a review, look for the start time, last update and tool count. To read the tool output, press **Enter** to focus the details and **Enter** again to choose a run.

In the focused view, **p** opens the numbered plan. **o** opens the full context, including the original request and saved reports. **Space** pages down, **g** jumps to the top, **G** jumps to the end and **Esc** returns to your place. A plan awaiting approval stays on the main screen. Pi may have shortened individual steps when saving the plan.

**Local work only** means the worker prepares changes and runs checks. The host handles any explicit request to publish after review.

**Quiet** means the host has received no worker update for at least 90 seconds. A build, test suite or model request may still be running. Check the last update time and press **Enter** on the open task to see recorded activity.

The detail pane shows **PR** for the linked pull request and **Source** for the original link when it differs. A task can start at a review comment on one PR and deliver a fix on another. The source link keeps the comment anchor. On a narrow screen the list sits above the result. Press **G** to reach links and GitHub activity at the end.

In Rex, choose **Workgraph · Inspect run**, pick the task, then choose **Open pull request** or **Open original link**. The link opens on the device you’re using. If the client can’t open it, copy the URL from the field. In a shell, `workg show REF` prints the PR URL near the top.

Press **Enter** on an item. **Tab** focuses the field below the details. Its label shows whether you're answering a decision, asking Pi about review findings, suggesting a plan change or requesting follow-up work. Use **Ctrl-J** for a newline and **Esc** to discard. The field has the keys of a shell prompt. **Option-←/→** or **Ctrl-←/→** move by one word. **Option-Backspace** and **Ctrl-W** remove a word. **Ctrl-A** and **Ctrl-E** go to the start and the end. **Ctrl-K** removes the rest of the line and **Ctrl-U** clears the field. The New task field has the same keys. Press **?** for actions available on that item. **More options** includes filters, host status and administrative actions.

For an explanation of a failure, run `workg why REF`. Pi reads the card and its timeline without tools and can only return an explanation. This uses model credits. Use `workg show REF` to read the saved evidence directly. On an implementation card, **Follow up** can start another worker and change the checkout, even when you phrase the request as a question.

When a plan is waiting for you, use **p** to read it. Choose **Approve plan** or press **Tab** and type `approve` to accept the displayed version. Other feedback requests a revised plan. In the Rex palette use **Workgraph · Inspect run → Approve plan**.

If a diff guard asks you to accept a change after a revision, read the finding before answering. For example, a regression test added to an already fixed PR can pass on the PR head. Check that it fails on the earlier, broken code. Reply with just `allow` to accept the named guard exception for the rest of this task, or describe the revision you want. The verification command and independent review still run. Typing `allow` gives no permission to push.

### Post a comment on a PR

On a completed private review or a task with one PR link, ask **What would posting this look like?** in a follow-up. The planner routes the request to a worker that drafts a comment from the saved results. The Inbox shows **drafting comment** while it writes. The worker has no tools and cannot post to GitHub.

1. The row of the card shows **comment ready to post**, and the result starts with the line “Not posted.” Press **c**, or open the action list with **?** and select **Post comment**. The draft opens in the text field.
2. Change the text if necessary. The arrows move between the lines, and **Ctrl-J** makes a new line.
3. Press **Enter**. The host posts the text of the field to that PR in your name. **Esc** closes the field and keeps the draft of the worker.

```sh
workg comment tasks/t-123 --preview
workg comment tasks/t-123
workg comment tasks/t-123 --body-file reply.md
```

- The host posts only the text that the command carries, and only to the PR of your request. The worker cannot select a different PR.
- A new follow-up removes the draft.
- If GitHub does not confirm the comment, the draft stays. Look at the PR before you post again.
- In Rex, **Post comment** opens the Inbox with the draft.

### Fix a PR from a question

A read-only task cannot change code. Ask for the fix in a follow-up on a card whose request has one PR link and one checkout of that repository, for example `can you fix and push to that branch?`. The worker writes instructions for the change, and the card gets the action **Start edits**.

1. The row of the card shows **edits ready to start**, and the result starts with the line “Not started.” Nothing runs until you start it. Press **e**, or open the action list with **?** and select **Start edits**. The instructions open in the text field.
2. Read the first key hint. It tells whether the host pushes: **Edit and push to example/demo#12 after checks**, or **Edit example/demo#12 · no push**.
3. Change the text if necessary and press **Enter**.

The card then continues as the edit. It keeps the title of your question, and the line below shows the name of the change and the state. Its detail has the full story: your question, the answer, the instructions and the progress of the edit. The work starts at the head of the PR in a private clone, and your checkout does not change. With a push request, the host pushes to the branch of the PR after the check and the independent review pass. With no push request, use `workg push REF` on the card.

Inside the host, the edit is a second task with a new ID, because a read-only task and an edit have different files and permissions. The question goes to the archive with its history, and a follow-up opens it again.

```sh
workg fix tasks/t-123 --preview
workg fix tasks/t-123
```

- The push request comes from your follow-up. To change it, send a new follow-up, for example `fix it, but do not push`.
- The checkout can be a subscribed project. The edit then uses the saved check of that project. A check with a setup step stays a question on the card.
- The host checks fork access after verification. A blocked push leaves the edit on the card.
- A private review has its own action for this: **Ask or request edits**.

### Make changes after a review

Open a completed review, press **Tab** and type what you want. Press **Enter** to interpret the reply. Check the proposed PR and commit before confirming a push.

| Your reply | What happens |
| --- | --- |
| `can you push the suggested changes` | Confirm **Edit and push** to apply the findings and update the PR after checks and independent review. |
| `make the edits locally` | **Start local edits** keeps the verified result on the host. |
| `Handle all the MEDIUM/LOW work` | **Start local edits** sends that exact scope and the saved findings to the implementer. |
| `Fix the failing test` | **Start local edits** starts a local task with checks and independent review. |
| `How should I handle the MEDIUM findings?` | **Ask (read-only)** asks the reviewer to explain. |
| `Review again` | Workgraph checks GitHub for the latest commit and starts a private review. |

In the Rex palette, choose **Workgraph · Inspect run → Ask or request edits**. To preview local work first, choose **Start local edits** or press **e** on a review with no existing edits. A saved request never grants a push. Press **Esc** to revise it, **Enter** to start, or **a** to ask the reviewer instead.

In a shell, `workg follow REF "make the edits locally"` starts local work. Add `--preview` to inspect the action first. You can combine investigation, conditional fixes and a push request in one reply. Confirm the proposed push in the Inbox. A shell follow-up starts the local work and leaves the push for you to authorize with `workg push REF`. If you already have a verified edit, use `workg push tasks/EDIT_ID`. Workgraph checks the repository, branch and PR head again before pushing the verified tree. If the PR has moved, review the latest commit first. Workgraph never pushes to the default branch. Approval and merge are separate actions.

To check a fix against another repository, name its checkout root in the reply. For example, `Fix the findings, check behavior against ~/src/backend and push to this branch` shows a confirmation with the PR commit and the reference commit. A one-off review edit can consult up to four committed snapshots. Use absolute paths or `~/` and quote paths with spaces. Local edits and untracked files in those repositories stay out of the snapshots.

A one-off review needs a matching checkout. The original conversation stays read-only. Workgraph selects a separate task with a copy of that commit. Repeating the same request for the same review and commit returns to the existing open task, including one waiting for input or verified locally. After you archive that task, another request starts fresh. For a project PR, edits use that issue’s worktree and configured checks. Local edit requests leave GitHub alone.

If a one-off review has no configured or root check, Workgraph looks for a test script in each changed package. It supports Rush projects and independent npm packages with lockfiles. If the file list is incomplete or any package lacks a usable check, answer with `/check COMMAND`. On older review edit tasks already waiting for a command, `/check auto` retries detection against the same PR commit and keeps your original instruction.

In a shell, use `workg follow REF "Handle all the MEDIUM/LOW work"` to start directly. Add `--preview` to inspect the request without starting it. Use `workg fix REF "Fix the failing test"` to start the same edits. The command prints the plan and asks no question. With no text, `workg fix REF` uses the most recent matching edit request on a one-off review or asks for all findings to be addressed.

If a PR changed, choose **Review latest commit**. Edits from a one-off review need a matching checkout of the repository. If the card says **Patch only**, name the checkout and start a new review. The checkout does not need the PR head. If the card shows **Source · PR base**, the host could not fetch the PR head for the review. The edit still starts from the PR head. The host fetches the head into the private copy of the edit, and your checkout does not change. The host rechecks the PR on GitHub when you start edits.

## Why keep finished issues?

The normal Inbox hides completed items with no outstanding request. Press **h** to include them and **h** again to hide them. `workg inbox --all` includes that same history. **Merged** means the host recorded a merge on GitHub. The PR tracker skips merged links. An older attempt can still show an unknown outcome in its run history.

The issue keeps the source ID so a repeated import can find the existing record. Use `workg show REF` for the findings or plan, `workg runs REF` for attempts and `workg tools REF` for recorded events. A follow-up can use that context. Detailed event previews age out after 30 days or sooner at the 1 GiB limit.

Closing a verified result keeps it local. Deleting a project issue loses its comments and duplicate-import protection. It leaves any separate Git worktrees on disk. They may contain the only copy of an unpublished change.

### What happens to a worktree after merge?

As soon as the host sees the linked delivery merge, it checks whether it can remove Pi's temporary checkout. This includes one-off implementations. Your original checkout, branches, private task base and issue history stay in place. A follow-up can reopen the retained branch at the recorded commit.

Open the archived item in Rex or run `workg show REF` for the cleanup result. The host keeps active or locked checkouts, uncertain matches, local changes, untracked files and even ignored files. A published change can still be staged locally. Inspect it with `git -C <path> status --ignored` before doing anything with those files. Once a checkout is clean, the next PR check retries cleanup. Run `workg prs --refresh` to check now.

## Answer a question in Rex

Use **↑↓** in **Inbox** to select the task. Read the question and press **a** to answer directly. For the original request and earlier reports, press **Enter** to focus the task and **o** to open full context. Press **Esc** to return to the question and **Tab** to answer.

| To do this | Press |
| --- | --- |
| Page through the selected task | **Space** or **Page Down**, **Page Up**, **g** for the top, **G** for the end |
| Scroll a line at a time | **Enter** to focus, then **↑↓** or **j/k** |
| Type an answer in the open task | **Tab** or **a** |
| Read the numbered plan or full context | **p** for the plan, **o** for the request and saved reports. Press **Esc** to return to your place. |
| Send the typed answer | **Enter**. Use **Ctrl-J** for a new line or **Esc** to cancel. |
| Run an action from the action list | **?**, select the action, then **Enter**. The action starts at once. No action asks you to type `yes`. |
| Inspect recorded tool calls | **Enter** on the open task, then **Enter** on a run and again on an event |
| Go back one level | **Esc** |

The range at the top of a long task, for example `1–17/44`, means you're seeing lines 1 through 17 of 44. In the Inbox **Tab** starts a new task. In the focused details **Tab** replies to the selected task.

## Reading on a phone

The Inbox detail pane renders Markdown in results, questions, plans and reviews. Press **Enter** once on a task to read it. The range at the top shows your position. Press **Space** to page through the saved **Implementation report**. A second **Enter** opens the list of runs. **Esc** takes you back to your place in the report.

The Inbox keeps activity summaries short. If Pi no longer has a matching public report, the task labels the remaining text as a preview. Code blocks keep their indentation. File paths, diffs, tool output and text you type stay literal. Use `workg show REF` to read the report outside the Inbox or `workg show REF --json` for the original Markdown in `result`.

Long lists open a page at a time. Press **Return** or **Space** for more, **b** to go back, **j** or **k** for one line and **q** to quit. Return at the end closes the list. Short results stay in terminal history. Use `--plain` for scrollback or `--json` for scripts. Piped output never opens a pager.

```sh
workg projects -f node
workg projects -f backend
workg projects --ids
workg inbox --all
```

The filter matches project, group or GitHub repository. Use a unique project name in commands. Use the full project ID when names collide. A work reference like `demo/api-42` is a project and issue ID. An issue ID alone works if unique.

**Idle** means no coordinator is running. This is normal for an empty project. **Paused** means someone stopped automatic coordinator starts. Use `workg coordinator start demo` to launch again. **Unavailable** means the host couldn't read the store. Check the checkout and `workg inbox` for notices.

## Name a checkout without subscribing

Name a trusted Git checkout when you use it often but only want Workgraph to act on request. Run these commands on the work host.

```sh
workg workspaces add ~/Developer/platform --name "acme monorepo"
workg workspaces
workg run --preview "Explain the build in the acme monorepo"
```

This saves a nickname. It starts no coordinator, creates no project store and adds no repository polling. You can use the nickname in **New task**. The usual one-off rules still apply to implementation. Use `workg workspaces remove "acme monorepo"` to forget the name and keep the files. `workg workspaces --json` shows paths and review eligibility.

For a private review from Slack, Rex or the CLI, the host first checks subscriptions. Otherwise it compares the PR's GitHub owner and repository with the `origin` of explicitly named checkouts. An exact match to one checkout gives Pi the PR title, description, patch and tools to list, search and read files in a single Git commit. Only name repositories you trust with the model.

**Source** in Rex shows which commit the named review can read. A new review reads the PR head. If your checkout does not have that commit, the host fetches it from GitHub into a private clone of the review. Your checkout does not change. If the host cannot fetch the commit, the review reads the PR base, then the checkout's current commit, and **Source** shows which one. The patch determines what changed. Follow-ups use the same source commit. These tools skip staged edits, untracked files and other changes in your working directory. When the exact PR commit is available, reviewers can also run focused tests with `inspect_shell`. Its first command prepares a separate disposable checkout of that commit. Commands run offline without host credentials. They can write temporary files there. The host removes the test checkout when the review finishes. Tests that need downloads, unavailable dependencies or a working network can still be blocked. If isolation is unavailable, commands fail closed. A base or local fallback commit only supports reading source.

If there is no match or several different named checkouts match, Pi gets the pinned patch alone with tools disabled. A PR URL alone never grants access to search roots. For a single review with no configured match you can name the checkout separately, as in `review https://github.com/example/demo/pull/17 for example/demo`. Workgraph checks for a unique `example/demo` path under the search roots with the matching GitHub origin. The host sets no limit on the size of the patch. A patch that is larger than the context of your model fails at the model. Workgraph still checks the status of individual PRs linked to tasks. No review posts to GitHub.

## Subscribe to a repository

Subscribe for ongoing monitoring, GitHub discovery, shared issue history and project check settings. A one-off task needs no subscription. In Rex open the command palette, choose **Workgraph · Subscriptions → Subscribe to a checkout…**, and enter the folder on the host. The subscription starts when you send the path. From the shell, replace `demo` with your checkout name.

```sh
cd ~/Developer/demo
workg subscribe .
workg subscriptions -f demo
```

Register only trusted checkouts. Use the Git root on the host. The Rex prompt accepts an absolute path or `~/Developer/demo`. Registration starts watching the local store immediately. Existing eligible work can start. GitHub backlog stays on GitHub.

The older commands `workg projects`, `workg projects add .` and `workg projects remove demo` still work. To stop watching, run `workg unsubscribe demo`. The command asks no question. The project must be idle with no outstanding work or reviews. Removal forgets the project's check override and keeps the checkout, SQLite store and issue history. Other projects stay online.

## Find work on GitHub

```sh
workg discover
workg discover --reviews
workg discover --assigned
workg discover --reviews -f demo
```

Use `-f` to narrow results by project, title or URL. Each search runs once using the host's signed-in GitHub CLI account. Reviews are open PRs requesting your review. Assigned items are open issues assigned to you. Each category checks up to 100 recently updated matches across GitHub, then keeps registered GitHub origins. A warning tells you if a search hit its limit or failed.

Choose **Workgraph · Discover** on the phone to filter, select a result and preview it. Press **Esc** to leave it on GitHub. Choose the one row of the preview to queue a private PR review or start work on an issue. Those actions can use paid models.

The Inbox watches local stores about once a second. Roughly every ten minutes, the work host checks PRs linked to project issues, private patch reviews and one-off deliveries. `workg prs --refresh` requests a sweep now. Use `workg prs --all` to include history. Merges are final. A closed PR may reopen. A failed lookup leaves the last good observation and its timestamp in place.

The Inbox and brief show new commits, failing checks, approval status, conflicts, discussion activity and merges. The tracker stores counts of PR comments and reviews. It never starts an implementation, approves, comments or merges. Run discovery explicitly to look for new requests.

## Read the quality report

`workg stats` uses available history, including archived issues and private Git workflows. It counts a first pass only when the first independent review has a recorded verdict. It groups by the observed implementation and review models, and counts distinct revision executions per reviewed workflow. Read the sample size beside each combination before drawing conclusions. Private PR reviews have a separate count.

The System One section looks at the original decision to skip a written plan. A rejected review, revision, failed verification, escalation, request for a decision or recorded fix after delivery flags that case for inspection. Each case counts once. This is evidence of extra work. It cannot tell you whether adding a plan would have helped. The intervention count covers recorded answers, plan decisions and follow-ups.

Costs include priced usage reported by observed agents. Missing prices remain unknown. The merged-change average covers priced implementation runs on recorded deliveries, with the number of covered changes and partial records alongside it. Other model activity and provider adjustments may be missing. Keep using the provider's invoice for billing.

## Inspect model calls

Press **s** in the Inbox to see spend by stage and model. Press **u** within that report to see recent calls. **Model calls** is also available in the Rex reports menu. Select an entry with a card reference to open it.

```sh
workg usage --since 24h
workg usage tasks/TASK_ID
workg usage --stage planner --limit 50
workg usage --run RUN_ID --json
```

Filter with `--project`, `--stage`, `--model`, or `--run`. The summary covers every matching record, even when the list shows only the newest 30. Use the returned `--before` cursor for older entries. Time windows use the recording time. The displayed time uses the call timestamp when available. Token counts include input, output, cache reads and cache writes.

A **call** is an observed assistant turn. One worker can make many calls and switch models. A **run total** is the best available aggregate when individual turns are missing or incomplete. Workgraph counts the aggregate once. **Unpriced** means Pi did not supply a positive cost. Estimates exclude those amounts. Host-level planners can run before a card exists, so those calls appear under `host`. Calls from `pi-workgraph` workers typically arrive when the stage finishes. Cached answers make no new call. The ledger cannot recover missing historical usage or see provider-internal retries.

## Start and inspect work

Replace the quoted placeholders with actual URLs. These commands can start work immediately.

```sh
workg review "PR_URL"
workg review "SLACK_MESSAGE_LINK"
workg review this
workg import demo "ISSUE_URL"
workg add demo "Add a regression test"
```

`review this` resolves the checkout's current branch and origin. **Review this** in Rex uses a focused Workgraph issue or a picker. Use **New task** to review a pasted link or describe work. Use **New project issue** or **Import** to create work in a subscribed project.

```sh
workg watch
workg show demo/api-42
workg runs demo/api-42
workg tools demo/api-42
workg logs demo/api-42
workg follow demo/api-42 "Check old callers"
```

**Inspect run** lets you drill into attempts and recorded tool events. **Answer decision** responds to a pending question. **Follow up** sends new instructions. In the live Inbox press **/** to search or **!** for work needing attention.

For a dedicated PR screen with feedback input, run `workgraphd review-pr "PR_URL" --rex`. Keep the launcher open and join its separate **Review** session. That session uses a temporary store. Closing the launcher removes its temporary history. `/merge` there publishes an approval if needed and squash-merges on GitHub at once.

## If the Inbox stops updating

**Refresh timed out** means the host didn't return a snapshot within five seconds. **Offline** means the refresh failed for another reason. The time of the last successful update is shown in the host's local time. Tasks can still be running. The Inbox retries automatically and keeps your draft. Press **Ctrl-R** to retry immediately.

On the host, run `workg status` to check active workers. If a response to a submitted command was lost, check `workg command UUID` before trying again. Restarting the daemon interrupts active workers. On macOS, check `~/Library/LaunchAgents/com.workgraph.workgraphd.plist` and look for timer delays in `~/.local/state/workgraphd/service.err`.

## Status and Slack

| Goal | In Rex | In the terminal | What enters Workgraph |
| --- | --- | --- | --- |
| Check which PR a message links to | **New task** → **Preview** → **Esc** | `workg run --preview "review $link"` | No new task |
| Review that PR privately | **New task** → **Queue private review** | `workg review "$link"` | A review of the GitHub PR at the displayed commit |
| Start project work from a conversation | **Import** → choose the project → **Copy full thread and start work** | `workg import demo "$link"` | One issue with the parent and all replies, even from a reply link |

**Paste a link from Slack.** Copy the link to the exact message or reply with the PR. In **Rex → Workgraph · New task**, paste it and tap **Preview**. Check the repository, PR number and commit. **Queue private review** starts work. **Esc** leaves the Inbox unchanged. You can do this even in a channel the bot hasn't joined.

```sh
link='https://example.slack.com/archives/C0123/p1700000000000001'
workg run --preview "review $link"
workg review "$link"
```

Pi’s Slack MCP reads the linked message under your Slack account. The host resolves the GitHub links and pins each PR to its current commit. The lookup uses no model. Reviewers receive the PRs without the Slack conversation or Slack tools. Explicit `--scratch`, `--cwd` and `--after` requests skip the lookup.

**Review several PRs.** Paste up to 20 distinct PR URLs into **New task** or use `workg review "$first" "$second" --preview`. Check the list and any dependencies, then run the same command with no `--preview` to queue it. Each PR gets a separate private review. If one PR targets another PR’s branch, its review waits for the parent. A preview spends no model credits. A review can use credits for every PR.

### Review each open PR of a repository

Give the link of the PR list, the short name of the repository or the path to a checkout on the work host. Type the request in **New task** or use the command.

```sh
workg review https://github.com/example/demo/pulls --preview
workg run --preview "review all open PRs in ~/src/demo as separate cards"
workg run "add a task for each PR in https://github.com/example/demo/pulls and review each for correctness"
```

The host reads the open PRs and shows one line for each PR. Each PR gets its own card, in the order of the PR numbers. The words of your request go to each reviewer as review criteria.

For a checkout, use `~/` or an absolute path to the repository root. Quote a path with spaces. Workgraph reads the GitHub `origin` at preview and checks it again when you start. The folder can have any name. Reviewers can read local files only through a subscription or a unique [named checkout](#name-a-checkout-without-subscribing).

With the short name, the request must start a review and must name a set of PRs.

```sh
workg run "review every open PR in example/demo"
workg run "review all example/demo PRs that are not release PRs"
```

The host uses a short name only when GitHub has that repository. Words such as `src/utils` then start an ordinary task. A request that names two repositories, or one PR, is also an ordinary task.

Your words can also select PRs.

```sh
workg run "review all the PRs in https://github.com/example/demo/pulls except 189 and 236"
workg run "review only the fixes in https://github.com/example/demo/pulls"
```

For such a request the host asks your Pi model which PRs the words select. The model gets your request and the number, title, author, labels and draft state of each open PR. The host accepts only numbers of the open list. The preview shows the PRs that the request left out, for example **without #189, #236**. Check the list before you start. A request with no selection, such as `review LINK`, uses no model.

- The host leaves out a PR that already has a review of its current commit. This includes a review in progress and a card that you archived. The preview shows the number of PRs that it left out.
- A PR with a new commit gets a new review. To review the same commit again, use `workg review tasks/t-123 --again`.
- A batch has 20 PRs at most. The host reads a list of up to 100 open PRs. In a larger repository, supply the PR links.
- A link with a filter, for example `/pulls?q=author%3Aname`, is not supported.
- The start uses the PRs of the preview and makes no second selection. If one of them has a new commit, is closed or got a review after the preview, the host queues nothing. Preview again. A PR that opens after the preview is not in the batch.

Only a request for a review starts a batch. A question such as `how many PRs in LINK need a review?` is an ordinary task.

A “PR changed before review” message means the patch moved before Pi started. Retrying the old request would fetch the same outdated commit, so the card hides **Resume**. Your earlier results remain in the history.

If Workgraph couldn’t verify the review workspace, run `workg workspaces` to check the named checkout and its GitHub repository. When the original checkout is available again, choose **Resume** on that card or run `workg resume tasks/t-123`. The host checks the workspace and PR commit again. To use a different checkout, preview a new review.

When the PR changes, choose **Review latest commit** or run `workg review tasks/t-123 --again` with the card’s reference. You can also type `review again` in the follow-up field. An ordinary question still refers to the earlier findings. To require a specific commit, type a follow-up like `please re-review commit 0123456`. The host checks the prefix against the latest commit on GitHub before starting.

If Slack access fails, check [Pi on the work host](setup.md#optional-slack) or use exact GitHub PR URLs. A failed lookup leaves the task unsubmitted.

**Import a thread for implementation.** In **Workgraph · Import**, choose a subscribed project and paste either the parent link or a reply link. The import starts when you send the link, so first make sure that you want the entire conversation stored in the project and shared with its agents. Running `workg import PROJECT "$link"` starts work immediately. The host uses Pi to fetch the thread text and authors, including later pages. It stops if it cannot verify the complete thread. Attachments stay in Slack.

The project keeps a snapshot. Later Slack replies won't update it. Importing a link to the same thread in that project returns the existing issue. Use a follow-up for new instructions. `--force` explicitly creates a duplicate.

**Check the bot separately.** `workg status` and **Workgraph · Status** show projects, Inbox counts, Rex session state and the Slack bot's last contact since the daemon started. The bot timestamp records an Inbox read or heartbeat. **Slack links · Pi MCP on demand** means the host supports the lookup. Try a PR preview to check your personal Pi login.

**React right in the channel.** Find an existing post or thread reply with one open GitHub PR link in a channel the app has joined. Add your review reaction to that exact message, even if a teammate or the GitHub app wrote it. You don't need to copy the link, DM the bot or @mention it. Check **Rex → Workgraph → Inbox** or `workg inbox`. The reaction handler stays silent in Slack.

On the work host, run **one** listener in `gjt-bot-ian`. The full `npm start` handles reactions alongside chat, notifications and scheduled jobs. For reactions alone, use `npm run reactions`. Its preview mode (`npm run reactions -- --preview`) shows the command without starting work. See `workg guide setup` for the Slack app and your member ID.

The bot's private `.env` sets `BOT_BOARD_REVIEW_EMOJI` and `BOT_BOARD_WORK_EMOJI`. Neither has a default. Restart the listener after edits. Both listeners log accepted work and refusal reasons in the terminal. The standalone listener also reports active emoji and the last reaction outcome to `workg status`.

The full bot's board watcher sends a short private alert such as `The board needs you: Review example/demo#91 (demo-9xc)`. Open **Rex → Workgraph → Inbox** for details. Press **/** and search for the ID in parentheses or a reference like `example/demo#91`. The watcher batches up to five task names and counts any others.

| Your reaction | Message | Result |
| --- | --- | --- |
| Review | One or more GitHub PR links | Immediately queue a private review per distinct PR, up to 20. A subscription or unique named checkout supplies read-only context. |
| Work | One issue link in a subscribed repo | Start the issue through the project's normal workflow. A repeat import keeps existing work. |
| Work | One PR link in a subscribed repo | Work locally on the PR, carrying existing review findings forward when available. |
| Work | Your own `demo: fix the flaky test` | Start work in the matching subscribed project. An exact `owner/repo: request` works too. |
| Work | Plain text | Start a private scratch task. Another author's plain text gets a tool-free answer. Your own scratch task can run tools on the host. |

Use one target for the work reaction. Work on a busy or changed review waits for you to inspect it. A live reaction can incur model charges. No reaction authorizes publication. Removing an emoji leaves existing work alone. Use the Inbox to stop it.

If something looks wrong, run `workg doctor` to check the service and `workg rex doctor` to check the palette. If a submission loses its response, use `workg command UUID` with the printed command ID before trying again.

### If the outcome of a merge is unclear

Read the host notice and use `workg command UUID` for the original receipt. Press **R** in the Inbox, choose **Reconcile merge** in Rex’s **Status** view, or run `workg reconcile UUID`. If only one merge notice is eligible, `workg reconcile` is enough. The host checks the recorded PR and commit against GitHub and records a confirmed merge or a confirmed refusal locally. If the evidence is incomplete, it keeps the notice. Reconciliation never sends another approval or merge request.

## Where to make changes

- **pi-workgraph** owns how agents claim, plan, implement, verify and close work.
- **workgraphd** owns host tasks, workspace selection, subscriptions, auto-start, imports, discovery, Pi's Slack message lookup, standalone PR reviews, merge rules, PR delivery, API and receipts.
- **workg** owns CLI commands, terminal layout, key bindings and the review input field.
- **rex** owns native palette actions, prompts and pickers.
- **gjt-bot-ian** owns Slack reactions, bot messages, notifications, deduplication and schedules.
- **pi-workgraph-ui** is the former dashboard. Keep it stopped when the daemon owns the stores.

The `workgraph` repository holds `workgraphd`, `workg` and `rex` as directories. The other components have their own repositories.

For example, edit the merge prompt in `workg/review.go`. Change the required GitHub checks in `workgraphd/server/github.ts`. Put rules shared across clients in the service or the core extension.

After changing installed code, rebuild and reinstall it on the work host. Drain active work before restarting the daemon. In the `workgraph` repository, `make install` does these steps for the packed daemon, the CLI and the palette. It stops when work is in progress.

### Start a new development session

Give the agent this guide, a concrete example of what went wrong and the outcome you want. A short Markdown note next to your private working files can hold the task reference, the expected commit, the checkout path, what you already tried and which actions you want to keep manual. Keep private review text, host profiles, credentials and database snapshots out of public repositories.

A starting prompt you can adapt is

> Read the Workgraph daily guide under “Where to make changes” and my attached note. Check the branch and local changes in each relevant repository. Compare the source with what the host is running. Tell me which component owns the problem, what you verified and the smallest test that would reproduce it. Start with read-only inspection. Leave the Inbox, services and remote repositories unchanged.

On the work host, `workg status` shows availability and task capacity. `workg inbox --all` includes the archive. `workg show REF` reads one card without starting an agent. An archived result describes a past run. Check the current branch and PR before using it.

When changing the software, run the checks in each affected checkout.

| Checkout | Checks |
| --- | --- |
| workgraph | `make test` |
| pi-workgraph, gjt-bot-ian | `npm run typecheck` and `npm test` |

`make test` runs `go vet` and `go test` for the CLI, `lua test.lua` for the palette, and `npm run typecheck` and `npm test` for the daemon. The CLI embeds the palette and the contract examples from their source files. There is no copy to compare and no checksum to update. Test the installed pair with `workg rex doctor`. An open terminal session keeps using its original binary until you reopen it.
