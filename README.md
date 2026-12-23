# Workgraph

Workgraph runs coding agents on a work host. You give it tasks and review the results from a terminal or from Rex. It builds on [pi-workgraph](https://github.com/gjtorikian/pi-workgraph).

| Directory | Part | Language |
| --- | --- | --- |
| [workgraphd](workgraphd) | The daemon. It owns host tasks, workspaces, checks, reviews, PR delivery and the operator API. | TypeScript |
| [workg](workg) | The CLI and the terminal Inbox. | Go |
| [rex](rex) | The palette actions for Rex. The CLI embeds this file and installs it. | Lua |

The operator contract is [workgraphd/contract/openapi.yaml](workgraphd/contract/openapi.yaml). The CLI embeds the palette and the contract examples from these directories, so each file has one copy.

pi-workgraph stays in its own repository. It is a published Pi package with its own releases.

You can [load your own Pi skills and context](workg/docs/setup.md#personalize-the-assistant) for PR reviews, follow-ups, comment drafts, one-off tasks and delivery. Run `workg assistant` to see what your host uses. The default setup needs no personal files.

## Check a change

```sh
make test
```

This command runs the Go checks for the CLI, the Lua suite for the palette, and the type check and the tests for the daemon. It needs Go 1.26.5 or newer, Node 22.16 or newer, and Lua. A Workgraph host finds `make test` as the check of this repository.

## Install on the work host

```sh
make install
```

This command does these steps:

1. It builds the client and packs the daemon.
2. It checks for project coordinators, host tasks and active PR reviews before replacing the installation. It installs `workg` in `~/.local/bin`.
3. It puts a packed copy of the daemon in `~/.local/lib/workgraphd`.
4. It starts the service again, if the service runs that copy.
5. It installs the palette with `workg rex install`.

Run `scripts/install.sh --no-restart --no-rex` to change only the files. Set `PREFIX` to use a different install root. For a new host, follow the [setup guide](workg/docs/setup.md).

## Read more

- [Daily use](workg/docs/daily-use.md)
- [Setup](workg/docs/setup.md)
- [Daemon operation](workgraphd/README.md#operation)
- [Rex actions](rex/README.md)
- [Design record](docs/design/README.md) and [API rules](docs/design/contract.md) of December 2026
