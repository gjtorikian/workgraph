# Workgraph daily guide

Run `workg guide` to read this on the work host, even when the service is offline.

## Start here

One computer owns the checkouts, stores and running work. In this setup it's the MacBook. Keep it awake and reachable. The Mac's LaunchAgent starts `workgraphd` at login. A phone or another laptop only needs Rex and access to that host.

1. Connect Rex to the work host. Join **Workgraph**.
2. Open **Inbox** to see live work. Press **Enter** to inspect, **Esc** to go back, **a** to answer, **h** to include finished work.
3. Open **Command** for an ordinary shell. Try the commands below.

```sh
workg status
workg subscriptions
workg discover
workg inbox
```

**Opening Workgraph** creates or reuses a Rex session. Run `workg rex open` on the host or choose **Workgraph · Inbox** from the palette. Closing the window leaves the daemon running. Open the palette with ⇧⌘P on Mac or from the session on iPhone.

## Start a task anywhere

In Rex, choose **Workgraph · New task** or press **n** in the Inbox. Describe the task. Check the proposed workspace and whether Pi can edit files. Pick a checkout if several match. Confirm to start, or cancel to leave the task unsubmitted. In the terminal use **←** and **→** for choices and **Esc** to edit the draft.

```sh
workg run "Draft a blog post about SQLite"
workg run "Fix the flaky test in demo"
workg run --preview "Compare demo and demo-js"
```

A preview can use your configured Pi model to identify repository names. The host looks them up locally. Only the text of your request goes into that model prompt. Your checkout inventory stays local. An unknown workspace name stops the request. A preview starts no work. Both inference and execution may incur model charges.

**For an exact destination**, use the following forms. They skip inference and begin immediately. Use `--preview` first to see the destination without starting.

```sh
workg run --scratch "Write a launch checklist"
workg run --cwd . "Fix the flaky test"
workg run --cwd ../api --cwd ../web "Compare login flows"
workg run --read-only --cwd . "Explain the build"
```

- **Scratch** creates a private directory under the host's state directory. It survives for follow-ups. Use `workg show REF` to find it.
- **One unsubscribed checkout** runs Pi directly in that directory. It can edit your working files. Use a trusted checkout. This is a single agent run without the project's coordinated verification gates.
- **One subscribed checkout** sends changes through the usual Pi Workgraph workflow, with its planning, review and check rules.
- **Multiple workspaces** or `--read-only` give Pi only file inspection tools. To change code in several repositories, submit a task for each.
- **A PR URL** pasted into New task or passed to `workg review` starts a private review. Outside subscriptions it reviews only the pinned patch, up to 100 KB, with no tools. Use the dedicated review session below for checkout context and merge controls.

Writable standalone runs have the work host's permissions, including shell access. A working directory does not sandbox the agent. Review inferred destinations before confirming them. In scripts, `--yes` confirms a single inference. Multiple matches always require selection.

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

Results stay in the Inbox until you close them. **Enter** opens the result and earlier requests. Press **f** to follow up or **a** to answer a question. Use `workg halt REF` to stop an attempt and `workg resume REF` to run it again. Inspect changes before resuming. A daemon restart marks an active attempt interrupted. Queued work survives.

Use `--after` with a standalone task ID to wait for its result. Repeat the flag to combine prerequisites. A task waiting for a decision must receive an answer first. History is stored on the host. Closed tasks are visible with **h** or `workg inbox --all`.

## Reading on a phone

Long lists open a page at a time. Press **Return** or **Space** for more, **b** to go back, **j** or **k** for one line and **q** to quit. Return at the end closes the list. Short results stay in terminal history. Use `--plain` for scrollback or `--json` for scripts. Piped output never opens a pager.

```sh
workg projects -f node
workg projects -f backend
workg projects --ids
workg inbox --all
```

The filter matches project, group or GitHub repository. Use a unique project name in commands. Use the full project ID when names collide. A work reference like `demo/api-42` is a project and issue ID. An issue ID alone works if unique.

**Idle** means no coordinator is running. This is normal for an empty project. **Paused** means someone stopped automatic coordinator starts. Use `workg coordinator start demo` to launch again. **Unavailable** means the host couldn't read the store. Check the checkout and `workg inbox` for notices.

## Subscribe to a repository

Subscribe for ongoing monitoring, discovery and automatic coordination. A one-off task needs no subscription. Use **Workgraph · Subscriptions** in Rex, or run these commands in the shell. Replace `demo` with your checkout name.

```sh
cd ~/Developer/demo
workg subscribe .
workg subscriptions -f demo
```

Register only trusted checkouts. Use the Git root on the host. The Rex prompt accepts an absolute path or `~/Developer/demo`. Registration starts watching the local store immediately. Existing eligible work can start. GitHub backlog stays on GitHub.

The older commands `workg projects`, `workg projects add .` and `workg projects remove demo` still work. To stop watching, run `workg unsubscribe demo` and confirm. The project must be idle with no outstanding work or reviews. Removal forgets the project's check override and keeps the checkout, SQLite store and issue history. Automation can pass `--yes` to confirm. Other projects stay online.

## Find work on GitHub

```sh
workg discover
workg discover --reviews
workg discover --assigned
workg discover --reviews -f demo
```

Use `-f` to narrow results by project, title or URL. Each search runs once using the host's signed-in GitHub CLI account. Reviews are open PRs requesting your review. Assigned items are open issues assigned to you. Each category checks up to 100 recently updated matches across GitHub, then keeps registered GitHub origins. A warning tells you if a search hit its limit or failed.

Choose **Workgraph · Discover** on the phone to filter, select a result and preview it. Cancel to leave it on GitHub. Confirm to queue a private PR review or start work on an issue. Those actions can use paid models.

The Inbox watches local stores about once a second. The active service checks already linked PRs roughly every ten minutes. Run discovery again for new requests.

## Start and inspect work

Replace the quoted placeholders with actual URLs. These commands can start work immediately.

```sh
workg review "PR_URL"
workg review this
workg import demo "ISSUE_URL"
workg add demo "Add a regression test"
```

`review this` resolves the checkout's current branch and origin. **Review this** in Rex uses a focused Workgraph issue or a picker. Use **New task** for a free-form request or **New project issue** to choose a subscribed project yourself. For links use **Import**.

```sh
workg watch
workg show demo/api-42
workg runs demo/api-42
workg tools demo/api-42
workg logs demo/api-42
workg follow demo/api-42 "Check old callers"
```

**Inspect run** lets you drill into attempts and recorded tool events. **Answer decision** responds to a pending question. **Follow up** sends new instructions. In the live Inbox press **/** to search or **!** for work needing attention.

For a dedicated PR screen with feedback input, run `workgraphd review-pr "PR_URL" --rex`. Keep the launcher open and join its separate **Review** session. That session uses a temporary store. Closing the launcher removes its temporary history. Confirming `/merge` there can publish an approval and squash-merge on GitHub.

## Status and Slack

`workg status` and **Workgraph · Status** show projects, Inbox counts, Rex session state and the Slack adapter's last contact since the daemon started. An open session can have zero connected devices. The Slack timestamp records a successful Inbox read. It can't verify delivery to Slack.

The optional `gjt-bot-ian` process uses the same host profile through `WORKG_PROFILE`. It can accept requests, watch for decisions and reviews, and run scheduled prompts. Emoji intake needs configured emoji. Starting the bot with `npm start` in its checkout also resumes its schedules. Run one instance. Rex works independently.

If something looks wrong, run `workg doctor` to check the service and `workg rex doctor` to check the palette. If a submission loses its response, use `workg command UUID` with the printed command ID before trying again.

## Where to make changes

- **pi-workgraph** owns how agents claim, plan, implement, verify and close work.
- **workgraphd** owns host tasks, workspace selection, subscriptions, auto-start, imports, discovery, standalone PR reviews, merge rules, API and receipts.
- **workg** owns CLI commands, terminal layout, key bindings and the review input field.
- **workgraph-rex** owns native palette actions, prompts and pickers.
- **gjt-bot-ian** owns Slack messages, emoji, deduplication and schedules.
- **pi-workgraph-ui** is the former dashboard. Keep it stopped when the daemon owns the stores.

For example, edit the merge prompt in `workg/review.go`. Change the required GitHub checks in `workgraphd/server/github.ts`. Put rules shared across clients in the service or the core extension.

After changing installed code, rebuild and reinstall it on the work host. Drain active work before restarting the daemon. For palette changes, follow the bundle and checksum steps in the workgraph-rex README and rerun `workg rex install`.
