# Set up Workgraph

**Adding a phone or laptop?** Follow the first section only. **Rebooted the work Mac?** Skip to “After a restart”. Use “Fresh Mac host” only for the machine that will run Pi and hold your repositories. To keep existing work, read “Replacing a host” first.

## Connect another device

1. [Install Rex](https://www.superlogical.com/rex/docs/installation) on the new device. In Rex, connect to the existing work Mac using your [Rex remote connection](https://www.superlogical.com/rex/docs/linux/remote-access), such as SSH or Tailscale. Pick the work Mac in the host list.
2. Join **Workgraph**. If the session is missing, run `workg rex open` in a shell **on the work Mac**.
3. Open **Inbox** or choose **Workgraph · Status** in the palette. **Command** is a shell on the host. Run `workg status` there to check the projects.

Keep the work Mac logged in, awake and reachable. Only that Mac needs the daemon, CLI, Pi, checkouts and credentials. Leave the service on loopback. Never copy its token or profile to a client.

## Personalize the assistant

Workgraph works without a profile. To add one, create `assistant.json` beside the host's `registry.json`. The directory defaults to `~/.config/workgraphd` and respects `XDG_CONFIG_HOME` and `WORKGRAPHD_CONFIG_DIR`. Keep your profile on the work host, outside the repositories you review.

For example, if you have a global Pi instructions file and an installed Pi skill named `team-review`, you can use this profile.

```json
{
  "contextFiles": ["~/.pi/agent/AGENTS.md"],
  "steps": {
    "prReview": {
      "skills": ["team-review"],
      "instructions": "Flag missing migration tests."
    },
    "comment": {
      "instructions": "Use a short paragraph and cite the affected line."
    }
  }
}
```

Use the names and files on your host. For a local skill, put its instructions in `~/.pi/agent/skills/team-review/SKILL.md`. Workgraph also checks Pi's configured skill folders and packages. The host reads the selected `SKILL.md` text. It does not run bundled scripts or load referenced files automatically.

| Step | When the host uses it |
| --- | --- |
| `prReview` | Private and subscribed project PR reviews |
| `followUp` | The planner answers a question or chooses an action |
| `comment` | A worker drafts a private PR comment |
| `task` | A worker runs a one-off task outside a pi-workgraph workflow |
| `deliver` | Pi drafts commit messages and PR text |

Top-level `contextFiles` apply to all five steps. Each step can add its own `contextFiles` and `instructions`. Use absolute paths, `~/` or paths relative to the profile directory. The host accepts Markdown and plain text files (`.md` and `.txt`) up to 64 KiB combined per step and up to 128 KiB of skill text. A step's `skills` replaces the list for that step. Omit the key to keep the host's existing selection or set it to `[]` to clear the selection. pi-workgraph continues to use its own role settings for planning, implementation, independent review and revision.

When the profile includes `prReview`, a general inspection that mentions a PR uses the planner to choose between `prReview` and `task`. For instance, a request to review a PR and run tests in a private copy can use review guidance. A request to diagnose CI on the same PR can use task guidance. This extra model call leaves the chosen workspace and tools unchanged.

Run `workg assistant` to validate the profile and see the effective skill names and file counts. It makes no model call. Changes apply on the next request. A missing skill or context file stops the affected request. To restore the defaults, remove the profile.

The model provider receives the selected text and may charge for it. Use only trusted files without secrets. Skills do not grant tools, permission to publish, or access to other repositories. Review generated text before you share it.

## After a restart

Log in to the work Mac and open Rex. The LaunchAgent below starts `workgraphd` at login. Run `workg status`, then `workg rex open`. An active host with zero running coordinators is healthy when idle.

If the service is unavailable, check it on the host.

```sh
launchctl print "gui/$(id -u)/com.workgraph.workgraphd"
tail -n 30 "${XDG_STATE_HOME:-$HOME/.local/state}/workgraphd/service.err"
```

For a loaded but stopped job, use `launchctl kickstart "gui/$(id -u)/com.workgraph.workgraphd"`. For a missing job with an existing plist, use the `launchctl bootstrap` command below. Check `workg doctor` again. Keep a single active owner of the stores. Leave the old dashboard server stopped.

## After a Pi upgrade

If a worker fails immediately with `Cannot read properties of undefined (reading 'create')` after a Homebrew upgrade, an old coordinator may still be looking for the version of Pi that Homebrew removed. Check `pi --version` and `node --version` on the host. Let any running jobs in the affected project finish before stopping its coordinator.

Use `workg projects` to find the project and `workg show REF` to check what the failed task requested. For a coding task that still needs work, replace `PROJECT` and `REF` below with the project name and issue ID.

```sh
workg coordinator stop PROJECT
workg coordinator start PROJECT
workg resume REF
```

If the request was to push or merge, check the PR in GitHub first. Resuming an implementation starts another worker. See `workg guide` for delivery and PR review.

## Fresh Mac host

These steps create an **empty** host under your login. Run the blocks in order in one shell. Stop if a command fails. Existing settings, subscriptions and history need the transfer steps below.

### 1. Install the tools and get the matching source

Install [Rex for Mac](https://www.superlogical.com/rex/docs/installation), open it once and leave it running. With Homebrew, install Git, the GitHub CLI, Node with npm, Go, Python 3 and Pi. Use Node 22.16+ and Go 1.26.5+. These examples use the default Workgraph paths. If your Pi configuration lives in dotfiles, export `PI_CODING_AGENT_DIR` with its absolute path before installing the extensions and generating the plist.

```sh
brew install git gh node go python pi-coding-agent
mkdir -p "$HOME/.local/bin" "$HOME/Developer"
export PATH="$HOME/.local/bin:$PATH"
cd "$HOME/Developer"
```

Keep the PATH line in your shell startup file so the Rex **Command** window finds `workg`. Place matching `pi-workgraph` and `workgraph` source directories here. Choose one source below.

**Local build.** For the current unreleased version, copy `workgraph-host-source.tar.gz` and its `.sha256` file to Downloads on the new Mac. Start with both destination directories absent. The snapshot contains the software. Your projects, credentials and history stay on the original host.

```sh
(cd "$HOME/Downloads" && shasum -a 256 -c workgraph-host-source.tar.gz.sha256)
tar -xkzf "$HOME/Downloads/workgraph-host-source.tar.gz" -C "$HOME/Developer"
```

**Public build.** Use these clones only when the desired changes are on GitHub. Skip this block if you used the snapshot.

```sh
git clone https://github.com/gjtorikian/pi-workgraph.git
git clone https://github.com/gjtorikian/workgraph.git
```

### 2. Install the CLI, daemon and Pi extensions

```sh
cd "$HOME/Developer"
(cd workgraph && go build -trimpath -o "$HOME/.local/bin/workg" ./workg)
(cd workgraph/workgraphd && npm ci --omit=dev)
ln -s "$HOME/Developer/workgraph/workgraphd/bin/workgraphd" "$HOME/.local/bin/workgraphd"
pi install "$HOME/Developer/pi-workgraph"
pi install npm:pi-subagents@0.90.0
pi list
workg demo --json
```

Keep these directories in place. Pi loads the local extension, and this installation runs the daemon from its checkout. The CLI embeds the Rex palette. The web dashboard and a separate Lua checkout are unnecessary.

For GitHub work, configure your Git name, email and push access. Run `gh auth login` and `gh auth status`. In Pi, sign in with `/login`, choose a default model and check `pi --list-models`. Use credentials available at login. A LaunchAgent does not run your interactive shell startup files.

**Signing from Rex** uses the Mac running the work. In the original checkout, check `git config --get --bool commit.gpgSign`. When enabled, delivery requires a signature. An SSH remote may need its own approval even if the GitHub CLI is signed in.

For fewer 1Password prompts, open **Settings → Developer** and expand the SSH agent's advanced settings. Choose approval per application and a duration that fits your workday. [Remembering approval](https://www.1password.dev/ssh/agent/authorization) for 4, 12 or 24 hours still requires an unlock when the vault locks. [Auto-lock](https://support.1password.com/unlock-auto-lock/) is a separate setting under **Security**. Keep the Mac protected when you step away. Workgraph can hold a verified result until you're ready to sign.

### 3. Configure planning and independent review

Use your Pi settings directory, normally `~/.pi/agent`. Preserve your existing agent profiles and model choices.

The pinned package includes `worker` and `reviewer`. For a fresh Pi home, create a read-only `planner` if missing.

```sh
agent="${PI_CODING_AGENT_DIR:-$HOME/.pi/agent}"
mkdir -p "$agent/agents"
if [ ! -e "$agent/agents/planner.md" ] && [ ! -L "$agent/agents/planner.md" ]; then
  cat > "$agent/agents/planner.md" <<'PLAN'
---
name: planner
description: Plan an implementation and its verification before editing
tools: read, grep, find, ls
acceptanceRole: read-only
---
Inspect the relevant code. Return the requested structured plan with
specific changes, tests and risks. Leave all files unchanged.
PLAN
fi
```

In `$agent/workgraph.json`, set `tiers` using exact IDs from `pi --list-models`. Replace both example IDs. Use a different model for independent review than for implementation and revision. Merge this block with any existing settings.

```json
{
  "tiers": {
    "planner": "provider/review-model",
    "implementer": "provider/build-model",
    "revision": "provider/build-model",
    "reviewer": "provider/review-model"
  }
}
```

System One is optional. If Pi has access to Clef, a low-priority score of at least 60% skips the written plan. Without a score, Workgraph plans first. Git implementations still need a check and independent review.

### 4. Create the empty registry and start at login

This registry enables the Pi subagents executor for the headless coordinator. Run this once on a fresh host. The file creation steps refuse to overwrite an existing registry or plist.

**For .NET projects**, check `"$HOME/.dotnet/dotnet" --list-sdks` first. If it lists the SDK you need, include `--dotnet-root "$HOME/.dotnet"` in the `launch-agent.py` command below. Use your SDK's directory if you installed it elsewhere. The service checks for an SDK at setup and uses that installation for all projects. This avoids a runtime-only `dotnet` earlier on the Mac's default search path.

**For Ruby projects**, include `--ruby-shims "$HOME/.rbenv/shims"` when rendering the LaunchAgent if you use rbenv. Without it, a check such as `bundle exec rake` finds the Ruby of macOS, which has an old Bundler, and it fails at once. A shim selects the Ruby that the `.ruby-version` file of each checkout names. Install that Ruby version and the Bundler version of `Gemfile.lock` first. Test with `PATH="$HOME/.rbenv/shims:$PATH" bundle --version` inside the checkout.

**For Rust projects**, include `--rustup-bin "$HOME/.cargo/bin"` when rendering the LaunchAgent if that directory contains rustup, cargo and rustc. For Homebrew’s rustup, use `--rustup-bin "$(brew --prefix rustup)/bin"`. This lets Workgraph honor the checkout’s `rust-toolchain.toml` even if another Cargo is on the system path. Test with `PATH="$(brew --prefix rustup)/bin:$PATH" cargo --version` inside the checkout if using Homebrew.

**Queue settings** are automatic. Run `workg status` for CPU, memory and active tasks. Set `WORKGRAPHD_REVIEW_CONCURRENCY` or `WORKGRAPHD_SCRATCH_CONCURRENCY` in the service environment only if you want smaller limits for those tasks. The host stops a task when Pi reports no activity for 30 minutes. Set `WORKGRAPHD_TASK_IDLE_MS` to a number of milliseconds to change that time. A review that reads a checkout gets a wrap-up notice after 12 minutes. Set `WORKGRAPHD_REVIEW_WRAPUP_MS` to a number of milliseconds to change that time. See [Why a task is queued](daily-use.md#why-a-task-is-queued).

```sh
cfg="${XDG_CONFIG_HOME:-$HOME/.config}/workgraphd"
state="${XDG_STATE_HOME:-$HOME/.local/state}/workgraphd"
plist="$HOME/Library/LaunchAgents/com.workgraph.workgraphd.plist"
(
  set -e
  set -o noclobber
  umask 077
  mkdir -p "$cfg" "$state" "$HOME/Library/LaunchAgents"
  cat > "$cfg/registry.json" <<'JSON'
{
  "version": 1,
  "projects": [],
  "workgraphDefaults": {
    "compatInSession": false,
    "subagentsExecutor": { "enabled": true }
  }
}
JSON
  workgraphd config export
  python3 "$HOME/Developer/workgraph/workgraphd/scripts/launch-agent.py" \
    --node "$(brew --prefix)/bin/node" \
    --daemon "$HOME/.local/bin/workgraphd" \
    --config "$cfg" --state "$state" --active --port 4517 > "$plist"
  plutil -lint "$plist"
)
```

Once validation passes, load the job. The daemon creates a private host ID, token and profile on first startup. Give it a few seconds. The LaunchAgent runs at standard priority so the Inbox can refresh while the workers run builds.

```sh
launchctl bootstrap "gui/$(id -u)" "$HOME/Library/LaunchAgents/com.workgraph.workgraphd.plist"
```

### 5. Check the host and open Rex

```sh
workg doctor
workg status
workg run --preview --scratch "Draft a checklist"
workg rex install
workg rex doctor
workg rex open
```

Expect **active**, zero projects initially, **Pi in private task directory** and a **Workgraph** session with **Inbox** and **Command**. The preview submits nothing. The Rex installer records the CLI and profile locations. Rerun it if either moves.

Try `workg run --preview --cwd . "Check the test suite"` inside a trusted Git checkout with a commit. To watch it permanently, use `workg subscribe .`. Existing eligible work can start immediately. For a new checkout, configure a test command that works in a clean worktree. For one-off work, answer a missing-check prompt with `/check COMMAND`, or accept the draft that the host offers when the request links one PR. A real task can incur model charges.

For a checkout you use on request, run `workg workspaces add ~/Developer/example --name "example app"`, then `workg workspaces`. This gives a private PR review read-only file tools when exactly one named checkout matches the GitHub owner and repo. Naming a checkout leaves subscriptions and repository polling alone.

The daemon keeps names and optional search roots in `workspaces.json` beside `profile.json`. For instance, `{"roots":["~/Developer"],"aliases":{"example app":"~/Developer/example"}}`. Existing aliases work immediately. Search roots help find destinations for tasks. A search root alone never grants a PR review local file access. An explicit `--cwd` works without aliases. Check paths with `workg workspaces --json` after moving hosts.

### Optional Slack

**Pasted links in Rex or the CLI** use the work host's existing Pi login. This covers both private PR reviews and full thread imports. The Slack bot is independent. Configure Pi's global `slack` MCP server at `https://mcp.slack.com/mcp`, enable `slack_read_thread` and sign in as the account that can read the message. Use the same Pi agent directory and Pi installation as the daemon. No Slack token belongs in the Workgraph profile.

```sh
pi mcp list
pi mcp login slack
link='https://example.slack.com/archives/C0123/p1700000000000001'
workg run --preview "review $link"
```

Use the login command only when needed. Replace `link` with a Slack message permalink containing one or several open GitHub PRs. A successful preview shows the targets and current commits without queuing work. Reserve `workg import` for a discussion you want copied to a project and acted on. Workgraph uses the MCP modules shipped with Pi, tested with Pi 1.6.0 on macOS. If Pi changes its package layout, use GitHub PR URLs while updating the host.

**Reactions and notifications** use the optional Slack bot. Skip this part if you only paste links.

On the work host, follow the bot's [connection instructions](https://github.com/gjtorikian/gjt-bot-ian#connect-to-workgraphd). Run `npm ci` in that checkout. Configure the Slack app from its manifest, enable Socket Mode, subscribe to `reaction_added` and invite the bot to channels you want to use. Keep Slack tokens in a private `.env` (mode 600). Set `SLACK_ALLOWED_USERS` to your own member ID and `WORKG_PROFILE` to the absolute path to the host's `profile.json`. Set at least one trigger in that file. Use a Slack emoji name with or without colons.

| Variable | Trigger |
| --- | --- |
| `BOT_BOARD_REVIEW_EMOJI` | Review a PR privately |
| `BOT_BOARD_WORK_EMOJI` | Start work |

There are no default emoji. A blank or missing variable disables that trigger. Choose different names when using both. Restart the listener after changes.

Run only one listener. For an optional preview, start `npm run reactions -- --preview`. In a channel the bot has joined, add your review reaction directly to an existing message or thread reply containing one open GitHub PR link. A teammate or the GitHub app can have posted it. No DM or @mention is needed. Confirm the proposed command in the terminal and stop the preview with Ctrl-C.

For live use, run `npm start` for the full bot with chat, notifications and schedules, or `npm run reactions` for reactions only. If the full bot is already configured and running, just add a fresh reaction. Check **Rex → Workgraph → Inbox** or `workg inbox` for the result and the listener terminal for a receipt or refusal. The standalone listener also reports the active triggers and last outcome to `workg status`. Keep the chosen listener running on the host and start it again after login. Rex works while the bot is stopped.

## Replacing a host

A fresh installation starts new history. To keep your existing projects and runs, plan a transfer before activating the replacement.

1. On the old host, pause intake and the bot. Record `workg doctor --json`, `workg subscriptions --json` and `workg inbox --all --json` privately. Resolve running work and uncertain commands. Stop the old LaunchAgent with `launchctl bootout "gui/$(id -u)/com.workgraph.workgraphd"` before an offline backup.
2. Run `workgraphd backup NEW_DIRECTORY` using a new private destination. Also preserve the daemon config and state, Pi settings, repository stores, proof logs, attachments, Git objects and refs, worktrees and their manifests, standalone task directories and bot state. The database backup alone cannot restore unpublished changes.
3. Follow the [daemon operations guide](https://github.com/gjtorikian/workgraph/blob/main/workgraphd/README.md#operation). Keep paths stable where possible. Verify absolute paths, aliases, credentials, host identity and store locations before starting a writer. Use an observer to compare subscriptions, archived issues and pending decisions. A changed home directory can invalidate saved paths.
4. Stop the observer before activating the replacement. Keep the previous owner stopped. Reinstall the palette on the new host and reconnect clients. Resume the bot last.

For everyday commands, run `workg guide` or read the [daily guide](daily-use.md).
