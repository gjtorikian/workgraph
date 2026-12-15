# Workgraph daily guide

Run `workg guide` to read this on the work host, even when the service is offline.

## Start here

One computer owns the checkouts, stores and running work. In this setup it's the MacBook. Keep it awake and reachable. The Mac's LaunchAgent starts `workgraphd` at login. A phone or another laptop only needs Rex and access to that host.

1. Connect Rex to the work host. Join **Workgraph**.
2. Open **Inbox** to see live work. Press **Enter** to inspect, **Esc** to go back, **a** to answer, **h** to include finished work.
3. Open **Command** for an ordinary shell. Try the commands below.

```sh
workg status
workg projects
workg discover
workg inbox
```

**Opening Workgraph** creates or reuses a Rex session. Run `workg rex open` on the host or choose **Workgraph · Inbox** from the palette. Closing the window leaves the daemon running. Open the palette with ⇧⌘P on Mac or from the session on iPhone.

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

## Add or remove a repository

Use **Workgraph · Projects** in Rex, or run these commands in the shell. Replace `demo` with your checkout name.

```sh
cd ~/Developer/demo
workg projects add .
workg projects -f demo
```

Register only trusted checkouts. Use the Git root on the host. The Rex prompt accepts an absolute path or `~/Developer/demo`. Registration starts watching the local store immediately. Existing eligible work can start. GitHub backlog stays on GitHub.

To stop watching, run `workg projects remove demo` and confirm. The project must be idle with no outstanding work or reviews. Removal forgets the project's check override and keeps the checkout, SQLite store and issue history. Automation can pass `--yes` to confirm. Other projects stay online.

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

`review this` resolves the checkout's current branch and origin. **Review this** in Rex uses a focused Workgraph issue or a picker. For new work from text use **New work**. For links use **Import**.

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
- **workgraphd** owns registration, auto-start, imports, discovery, standalone PR reviews, merge rules, API and receipts.
- **workg** owns CLI commands, terminal layout, key bindings and the review input field.
- **workgraph-rex** owns native palette actions, prompts and pickers.
- **gjt-bot-ian** owns Slack messages, emoji, deduplication and schedules.
- **pi-workgraph-ui** is the former dashboard. Keep it stopped when the daemon owns the stores.

For example, edit the merge prompt in `workg/review.go`. Change the required GitHub checks in `workgraphd/server/github.ts`. Put rules shared across clients in the service or the core extension.

After changing installed code, rebuild and reinstall it on the work host. Drain active work before restarting the daemon. For palette changes, follow the bundle and checksum steps in the workgraph-rex README and rerun `workg rex install`.
