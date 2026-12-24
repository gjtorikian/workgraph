# Workgraph for Rex

The native operator actions for workg. Run the terminal and daemon on the work host. Use the same Workgraph session from your Mac and iPhone. Only the host needs Pi, workg and the service profile.

## Install on the host

```sh
workg doctor
workg rex install --dry-run
workg rex install
workg rex doctor
workg rex open
```

Join **Workgraph** in Rex. On the Mac open the palette with ⇧⌘P and enter Workgraph. On the iPhone open the palette in the same session. Try **Test prompts with sample data** to exercise the picker and text field without sending an answer. Escape may clear the field first. Cancel again to dismiss it.

- **Status** shows the work host, Inbox, Rex session and Slack bot contact. See the [daily guide](../workg/docs/daily-use.md) or run `workg guide` in Command.
- **Review PRs shared in Slack** by choosing **New task** and pasting the message link. Tap **Preview** and verify each PR and commit. A batch creates a separate private task per PR, up to 20. The host uses your [Pi Slack login](../workg/docs/setup.md#optional-slack) even when the bot is offline. **Esc** queues nothing.
- In **Inspect run**, choose **Review latest commit** when new commits arrive on a private review, or **Approve plan** to accept a pending implementation plan.
- **Import** a Slack link to start project work from the whole discussion. Choose the project, paste a parent or reply link, then choose **Copy full thread and start work**. Pi reads the thread once. The project saves its text as one issue and can share it with the implementation agents.
- **Post comment…** on a card with a drafted PR comment opens the Inbox, where you read and change the text before you post it.
- **Start edits…** on a card with drafted edit instructions opens the Inbox in the same way.
- **New task** accepts a text request or a PR URL. Pick among matching checkouts when needed. When the host finds one workspace, a list with one row shows the workspace and run mode. **Enter** starts the task. The choice of a checkout from a list starts the task at once. One-off Git changes start from the selected commit in a private checkout. System One may skip the written plan. Checks and independent review still apply. Scratch and non-Git work use one Pi agent. Use trusted folders because agents and checks have host shell access. Multiple workspaces use read-only inspection. A read-only request that needs commands or GitHub shows **Read-only inspection · shell in a private copy**. A review request with the link of a PR list, for example `review https://github.com/example/demo/pulls`, shows one private review for each open PR. Press **n** in the Inbox for the terminal version.
- **Make a PR** shows eligible verified results. You can also type **make a PR** in **New task** or **Follow up**. Check the repository, base and new branch. Scroll through the commit message and PR description that Pi drafted for the verified change. **Push branch and open PR** is the first row and publishes the exact reviewed change. **Esc** leaves the result local. In the Inbox use **v** for the diff, **f** to request changes or **d** for the PR preview.
- For an existing PR, **Inspect run → Push verified change** updates the linked branch at once. The planner interprets follow-ups in your own words. A request to push needs confirmation. Without a linked PR, a request to publish opens the new PR preview when the result is verified. During a run it leaves the work alone and queues no push.
- On a reviewed or delivered PR, **Follow up** can combine a condition, approval, merge and a literal comment. You can also ask for a GitHub review with inline comments on selected findings and a verdict. Check the commit, conditions and steps in the list. **Confirm GitHub actions** runs the displayed sequence once. **Esc** cancels it.
- If a merge reply was lost, open **Status → Reconcile merge**. The host reads GitHub’s state and records a verified outcome locally without retrying the merge.
- **Answer decision** also handles missing checks in one-off repos. When prompted, type `/check` and the verification command for this task. The answer goes to the host when you send the text. Send only commands you trust to run on the host.
- To diagnose a failing PR, try **New task** and type `Why is https://github.com/example/platform/pull/17 failing?`. Append `dir is at ~/src/platform` to choose the checkout. Check the directory and the preview before starting. A matching checkout lets the host include GitHub checks and short failure excerpts in a read-only task.
- **Subscriptions** lists watched checkouts. Select **Subscribe to a checkout…** and enter a trusted Git root on the work host, such as `~/Developer/demo`. The subscription starts when you send the path, and existing work may start. Select a project to see **Unsubscribe and forget check override**. That row removes the subscription and keeps its files and history.
- **Discover** searches for review requests or assigned GitHub issues. Select a result to preview it. The one row of the preview queues a private review or imports an issue for implementation. **Esc** leaves the result on GitHub.
- **Inbox** reuses the open Inbox. **↑↓** shows the selected task immediately. Press **Space** to page through the result, **e** to view existing edits or preview new ones, **a** to answer a question or **Enter** to focus the details. **Tab** there replies to the task. **Esc** returns to the list. Press **/** to find an ID from a Slack alert and **h** to include completed work.
- For a repository you use on request, run `workg workspaces add ~/Developer/platform --name "acme monorepo"` in **Command**. A PR URL in **New task** can use a unique matching named checkout for read-only context without a subscription. The preview indicates when only the patch is available.
- **Brief** shows current requests and changes since the last read on this work host. Open an item to inspect it or choose **Mark this brief read** to update both devices. **Linked PRs** and **Quality and cost** are in the same picker. The terminal shortcuts are **b** and **s**.
- **Inspect run → View edits** opens the separate task for this review and commit. If the only verified edit was archived, choose **View saved edit** and press **v** to see its diff. The review can be **Ready** while its edits are still **Working**. **Needs you** is for decisions and blockers. Run **Inbox** to see **Reviewing** and **Queued** separately.
- **Inspect run → Start local edits** uses the selected review findings. For a one-off review, check the request, PR, commit and source checkout, then choose **Start local edits** to create a separate task. A named checkout of the repository is enough. The host fetches the PR head into the private copy when the checkout does not have it. The original review stays read-only. No subscription or publication is required. For a project issue, edits use that issue's implementation workflow.
- **Inspect run → Ask or request edits** accepts requests to edit locally or edit and push. Confirm a push to update the reviewed PR after checks and independent review. The PR head must stay unchanged. For local work, say `make the edits locally` or use **Start local edits**. Questions go to the read-only reviewer.
- **Inspect run** lets you pick an issue, an attempt and a recorded event. **Open pull request** opens the linked PR on this device. **Open original link** goes to the request that started the task, including a specific comment or Slack thread. These options appear when the links are available and distinct. Choose **Open terminal** to follow the issue live.
- **Inspect rehearsal** works only in a temporary session launched by `scripts/rehearse.mjs` in workgraphd. It shows the pending sample decision and its simulated failed check. All other actions keep using your installed profile.
- **New project issue**, **Import**, **Review this**, **Answer decision** and **Follow up** require a writable host and the matching session. Review uses the focused issue when available. Otherwise choose the issue. Review is bound to the observed PR revision.
- No list has a **Cancel** row, and no action asks a second question. An action that you choose by its name, or a text that you send, goes to the host at once. A list with one row shows a plan that the host made. **Enter** starts the plan and **Esc** cancels. A stale selection requires a fresh pick. After a lost response look up the command ID before resubmitting.

The Lua module calls the installed binary with an argument array and passes private input over stdin. The CLI owns the authenticated connection, resolves targets and publishes Activity from one inbox. The optional Slack consumer owns away notifications. Run `workg rex uninstall` to remove the managed include. The Workgraph session and the daemon have independent lifetimes.

## Development

Run `lua test.lua` in this directory for the in-memory action suite. The release pair is workgraph-rex 0.1.0 and workg 0.1.0. The CLI embeds workgraph.lua from this directory, so a new bundle needs only a new build of workg. The installer names the bundle by its SHA-256, refuses to replace a bundle that has local changes, backs up an existing init.lua, validates the candidate and reloads Rex. Reinstall if the binary or host profile moves.

Mac verification used Rex 1.0.2-preview.2 and control API 37. Before public release use a disposable project on both devices to verify selection, Activity, input, cancellation, a single committed answer, reconnection and handoff. The workgraphd checkout includes scripts/rehearse.mjs for that exercise.

The implementation uses the [Rex Lua API](https://www.superlogical.com/rex/docs/reference/lua) for dispatch, [Custom UI](https://www.superlogical.com/rex/docs/customize/custom-ui) for prompts and [Program Status](https://www.superlogical.com/rex/docs/build/program-status) for Activity.
