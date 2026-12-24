# workg

**[New machine setup](docs/setup.md)** · **[Daily guide](docs/daily-use.md)** · Read either offline with `workg guide setup` or `workg guide`. Start with `workg status` or the **Workgraph · Status** palette action.

Manage work from a terminal or the Workgraph palette in Rex. Go 1.26 builds one standalone binary. The API client is in `client`. The Lua integration is embedded and checksum-pinned. The server owns execution and keeps running when a terminal closes.

## Start here

In Rex choose **Workgraph · New task** or press **n** in the Inbox. Describe the work and check the workspace. Press **Enter** to start. No action asks you to type `yes`. One-off tasks share the Inbox with project workflows.

Paste a Slack message link into **New task** to preview the PRs in it. The host uses your [Pi Slack connection](docs/setup.md#optional-slack) even if the bot is offline. In a shell, preview several PRs with `workg review "$first" "$second" --preview`. Run the same command with no `--preview` to start separate private reviews. Use `workg review REF --again` to review the latest commit on an existing card.

To have Pi work on a whole Slack discussion, use **Import** or `workg import PROJECT "$link"`. This copies the parent and replies into a project issue and starts work. A private PR review only uses the PR URL from the linked message.

For a frequently used checkout, run `workg workspaces add ~/Developer/platform --name "acme monorepo"`. Use `workg workspaces` to list names. A private PR review can read local source when a single named checkout matches the exact GitHub owner and repository. Naming a checkout adds no subscription or repository polling. See the [daily guide](docs/daily-use.md#name-a-checkout-without-subscribing).

```sh
workg run "Write a launch checklist"
workg run --preview "Find the flaky tests in demo"
workg run --cwd . "Fix the failing tests"
workg run --scratch "Draft a proposal"
workg subscriptions
```

`--cwd` and `--scratch` start directly. Use `--read-only` for file inspection. Add `--shell` to let a read-only task run commands in a private copy of the checkout. For a writable Git checkout, Workgraph uses the committed revision and keeps the implementation in a separate worktree. One-off work uses a private copy. Subscribe with `workg subscribe .` for ongoing monitoring, project check settings and discovery. Use trusted locations because agents and checks can run shell commands on the host. Use `workg unsubscribe NAME` to stop watching. The original `projects` commands still work.


```sh
go build -trimpath -o workg .
./workg demo
./workg doctor
./workg rex install --dry-run
./workg rex install
./workg rex open
```

Demo is local, disposable and independent of Pi, GitHub and the daemon. Try Enter three times on the sample decision, select the failed tool with ↑ and press Enter. Press a to answer or Esc to return. Real work requires a workgraphd v1 profile. On the work host the default is `$XDG_CONFIG_HOME/workgraphd/profile.json`, falling back to `~/.config/workgraphd/profile.json`. Set `WORKG_PROFILE` or pass `--profile FILE` to select another owner-only file. The CLI verifies the host and reads its owner-only token locally. Keep the phone on the Rex side of that connection.

While your usual daemon is an observer, test one real PR with `workgraphd review-pr "$pr" --check` and then `workgraphd review-pr "$pr" --rex` where `pr` is the full GitHub PR URL. The second command runs `workg review` against a temporary host with your Pi credentials. Read the findings in the new Rex session or the launching terminal. The review stays off GitHub.

In a single-PR Rex session, type directly below the findings.

- **Ask Pi** by typing a question or suggestion and pressing **Enter**. Pi revisits the same commit using your model provider. **Esc** clears the draft.
- **Approve & Merge** by typing `/merge` or `merge` and pressing **Enter**. The merge of the displayed PR and commit starts at once. Your GitHub account approves if needed and squash-merges. This requires passing checks. An approval can remain if GitHub blocks the merge.

Use **↑↓** to scroll. **Tab** shows reviewer runs and takes you back to the findings without losing your draft. From a run, press **Enter** to inspect tool calls.

## Follow up on a reviewed or delivered PR

Press **f** on the card and ask for the whole sequence. For example, try `If Greptile is 5/5 and CI is green, merge this and comment "thanks!"`. The Inbox shows the commit, the results of the requested checks, any required approval, the merge method and the exact comment. Press **Enter** once to confirm the sequence or **Esc** to edit the request. You can also use `workg follow REF --preview '…'` or run it interactively without `--preview`.

To turn saved findings into a GitHub review, try `Comment on every medium and low finding and request changes`. Workgraph uses the saved report and the current GitHub diff, including on patch-only reviews. Scroll through the verdict, summary and individual comments with their file and line numbers. **Enter** submits them together as one review. **Esc** returns to the request without submitting. You can also ask to leave a review with comments only or approve with feedback.

The host checks the current commit and your conditions again before approval and merge. It stops on failure and reports completed steps. A comment after a merge is sent only when GitHub confirms the merge. If checks are pending, submit the request again when they finish. There is no background merge.

## Review locally and choose delivery

System One can skip the written plan for low-priority work. A missing score keeps planning on. Checks and independent review still apply. If a one-off repo has no default check, the Inbox asks for one. When the request links one PR in that repo, the host drafts the command. Press **a**, then **Enter** to accept the draft, or edit it first. With no draft, answer with `/check` and a single verification command for that task.

A **verified** result waits locally. Use **v** to view the diff and **f** for changes. Choose **Workgraph · Make a PR** in Rex or press **d** to preview. **Enter** on the preview pushes the reviewed tree to a new branch and opens one PR. A follow-up asking to publish opens the same preview, including in the shell. Press **Esc** to leave the work local, or use `workg close REF` to archive it.

`workg comment REF` posts the PR comment that a worker drafted on your request. Add `--preview` to read it first, or give your own text or `--body-file`. `workg fix REF` starts the edits that a read-only task drafted for its PR, with a push after checks when you asked for one. For an existing linked PR, `workg push REF` requests a verified update to that exact branch. Use `workg status` for host load and queue counts, `workg show REF` for the reason a task is waiting, and `workg reconcile` to check the outcome of an uncertain merge without retrying it.

```sh
workg show REF
workg diff REF
workg deliver REF --preview
workg follow REF "make a PR"
```

## Navigate

Run `workg` or `workg watch`. **Needs you** holds questions and blockers. **Ready** holds completed results and reviewed changes. **Reviewing**, **Working** and **Queued** show what’s in progress and what’s waiting. **↑↓** selects a task and shows its contents immediately. On a phone the details appear under the list. Press **Space** to page through the selection. **Enter** focuses it so the arrows scroll the text and **Tab** replies. **Esc** returns to the list. In the list, **Tab** or **n** starts a new task.

Open a completed review, press **Tab**, and describe what you need. The host uses your planner model to interpret the reply. Questions stay with the reviewer and edit requests start local work. If you ask to push, check the PR and confirm before Workgraph can update its branch. If the planner cannot classify a reply, your draft stays open and the card stays unchanged.

The Inbox shows the edit in place of its review while it’s queued, working or waiting for an answer. Press **e** to switch between them. Both results appear when editing finishes. Press **v** to see the saved diff. With no open edit, **e** looks for a single verified result in the archive before offering a preview of new local edits.

A one-off edit task uses the saved findings and an isolated copy of the reviewed commit from a [named checkout](docs/daily-use.md#name-a-checkout-without-subscribing). To push a verified local edit later, use `workg push REF` with the edit task ID. See [Make changes after a review](docs/daily-use.md#make-changes-after-a-review) for Rex, shell commands and checks.

The details render Markdown. Use **G** for the end, **g** for the top and `workg show REF --json` for source text. Search with **/** and a PR reference such as `example/demo#91` from a Slack alert. Press **?** for actions, **!** for attention, **h** for the archive and **q** to exit.

Press **Ctrl-J** for a new line. The original target stays bound while typing. If the host goes offline, the monitor retries automatically. Press **r** to check now, or **Ctrl-R** while typing. Enter while offline only retries the connection. Review the draft after reconnecting and press Enter again to submit.

Press **b** for the shared brief, **m** to mark it read or **s** for quality and cost. From that report, press **u** for model calls. Use `workg usage --since 24h` or `workg usage PROJECT/ISSUE --json` for [recorded spend and token counts](docs/daily-use.md#inspect-model-calls). In the shell `workg brief` advances after you finish reading interactively. Use `workg brief --peek` to keep the changes unread. JSON and pipes leave them unread by default. See `workg guide` for the metrics, linked PR tracking and reaction-only Slack setup.

```sh
workg inbox --all
workg projects
workg projects -f demo
workg discover --reviews
workg discover --assigned
workg show api/api-42
workg runs api/api-42
workg logs api/api-42 --role implementer --follow
workg tools api/api-42
workg artifact api/api-42 --id ARTIFACT_ID
workg diff api/api-42
workg watch --plain
workg watch --json
```

Bare IDs must be unique. A project name or exact project ID can qualify the issue. A trace can be partial. Tool records, reported model, public summaries and recorded evidence are available only where the executor supplies them. The API retains history across retries and reports gaps.

## Operate

The following examples change work on an active daemon. Run `workg doctor` first. Observer mode announces itself and rejects writes.

```sh
workg add api 'Keep v1 clients compatible'
workg import api https://github.com/example/api/issues/42
workg review this
workg review api/api-42 --again
workg answer api/api-42
workg follow api/api-42 'Preserve compatibility for one release'
workg plan approve api/api-42
workg plan reject api/api-42 --feedback 'Add a regression check'
workg coordinator stop api
workg coordinator start api
```

`review this` uses the current branch and origin. The Rex action uses the focused issue or an explicit picker. Both require an exact open PR and bind the observed head. Review queues a read-only Pi run. `fix` previews a new implementation request. `merge` can approve on GitHub and merge. `delete` removes work and history from the issue store after cancellation. These commands start at once and ask no question. Use `--preview` where a command has it. The `--yes` option has no effect. Use `halt`, `resume`, `retry` and `close` for issue control. Project stops persist until manual start. The optional `ask` and `why` commands pass work data to your configured Pi model with tools and extensions disabled. An action that the model proposes is the one exception: a person must approve it at the terminal.

Machine output uses a single JSON document or newline-delimited watch events. For a previously displayed decision send a complete envelope from stdin to `workg submit --json`, or supply `--version` and `--decision` to `answer` with private text on stdin. The contract and its example payloads are in [workgraphd/contract](../workgraphd/contract). A lost response leaves a command ID in `$XDG_STATE_HOME/workg/pending` or `~/.local/state/workg/pending`. Recover via `workg command UUID`. Reuse the exact original envelope to replay a receipt. Inspect uncertain outcomes before issuing a different command. Exit 0 includes queued work, 1 failed operation, 2 invalid input, 3 unresolved reference, 4 changed state, 5 service or credentials, 6 partial or uncertain effect.

## Rex

Install from the permanent location of the executable. On macOS the CLI detects Rex.app even without a shell shim. `workg rex doctor` checks the installed include. `--interactive` exercises sample prompts. Install writes a managed include in the config reported by Rex and backs up an existing file. `workg rex uninstall` removes the managed include. Reinstall after moving the binary. `workg rex open [PROJECT/ISSUE]` focuses an existing bound block or opens one. Native submissions require the bound Workgraph session. A single inbox owns Activity. Canceling a native prompt submits nothing.

For a disposable device test, run `node --import tsx scripts/rehearse.mjs "$(command -v workg)" --rex` in the [workgraphd](../workgraphd) directory. Join the temporary session and select **Workgraph · Inspect rehearsal** from the iPhone palette. The registered action checks the session and its Inbox against the paused demo host. It has no fallback to the usual profile.

The candidate targets workgraphd 0.1.0, operator API 1, workgraph-rex 0.1.0 and Rex 1.0.2-preview.2 API 37. Verify device handoff and cancellation on the Mac and iPhone before rollout. Run `scripts/release.sh` to test and build macOS and Linux archives, completions, checksums and a draft Homebrew formula. Publishing and signing are separate steps.
