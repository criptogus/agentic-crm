# Hermes Agent plugin

For **Nous Research Hermes Agent** with portable Agent Plugins v1 support. Provides
one scoped stdio MCP server (`agentic-crm`) and an on-demand `crm-operator` skill.
It reuses the real CRM binary and adds no model, polling loop or duplicate tools.

The package follows the [official portable-plugin contract](https://github.com/NousResearch/hermes-agent/blob/main/website/docs/developer-guide/plugins/index.md#portable-agent-plugins-v1-packages).
An older Hermes without this support needs an upgrade or a manually configured
native `mcp_servers` entry. This is a local package in this repository, not a Nous
catalog listing. It is included in release archives starting with v0.19.0.

## Prepare an agent identity

For a **new** CRM workspace, the published installer can provision Hermes' identity:

```sh
curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/v0.29.0/scripts/install.sh \
  | CRM_VERSION=v0.29.0 sh -s -- --workspace "$HOME/agentic-crm" --agents hermes:sales --profile agent-full --mode approval
```

For an existing workspace, select an already-issued agent with the appropriate
role using `--agent ID`. Do not rerun setup over an existing workspace or copy the
owner's token. The helper checks the authenticated actor and rejects approver and
worker roles, including renamed approver token files.

## Install the bundled plugin

Extract the v0.29.0 release archive for your platform and run from its directory
(or use a repository checkout). No compilation is required:

```sh
python3 adapters/hermes/install.py --workspace "$HOME/agentic-crm" --agent hermes --dry-run
python3 adapters/hermes/install.py --workspace "$HOME/agentic-crm" --agent hermes --enable
```

The helper requires Python 3.10+ and an existing CRM setup. `python3` must also be
available to the Hermes MCP subprocess. Set `--hermes-home /absolute/profile/path`
for the profile you intend to use; otherwise `HERMES_HOME` or `~/.hermes` is used.
It installs under `<home>/plugins/agentic-crm` without editing `config.yaml`.
`--enable` invokes `hermes -p default plugins enable agentic-crm` with the chosen
`HERMES_HOME`. Without `--enable`, installation is prepared but not activated.
If the Hermes CLI is missing or rejects activation, the helper returns nonzero,
keeps the package and reports the command to finish activation.

Repeated identical installation is a no-op. Different content/settings require
`--replace`; the old directory is retained as a hidden `.agentic-crm.backup-*`
sibling so Hermes does not discover it as a second plugin. Restart Hermes after
installing or replacing the package.

## What is installed

- `plugin.json`: portable package manifest, version 0.1.0.
- `mcp.json`: one stdio entry using `python3` and `${PLUGIN_ROOT}/bridge.py`.
- `bridge.py`: checks the effective CRM identity and execs the real `crm mcp` process.
- `connection.json`: generated absolute binary/workspace/token-file paths and agent
  ID, never token contents; local settings, not a file to commit or share.
- `skills/crm-operator/SKILL.md`: focused-read, approval and stop/wake rules.

Plugin files are private. The bridge emits MCP only on stdout, does not use a
shell, and never loads the owner's token by default. Hermes names MCP tools using
its own server prefix; always use discovered names. Authorization and auditing
remain in the CRM. Enabling a plugin executes trusted local code; CRM policy is
still the boundary for what that agent can read and write.

## Verify in Hermes

With `HERMES_HOME` set to the selected profile:

```sh
hermes -p default plugins list
/path/to/hermes-python adapters/hermes/verify.py --agent hermes --role sales
```

Use your actual expected role. Run the probe from a checkout containing it,
with the Hermes Python environment and its MCP dependencies. It reads
the portable registration and calls the session and capabilities tools via
the Hermes registry. A same-name native entry can mask the plugin. The
native MCP test command may report a missing server even when the portable
plugin works. Do not add a duplicate registration to silence that message.

Start a new session, discover the CRM tools and call `crm_status`. Confirm
`whoami.actor` matches the selected agent. Load the plugin's `crm-operator` skill
only when handling CRM tasks.

A native `config.yaml` MCP server named `agentic-crm` takes precedence over a
portable package. Inspect it before declaring the integration verified; the helper
preserves this configuration rather than silently replacing it.

This plugin does not create a Hermes webhook or schedule an idle LLM loop. Configure
worker wakes only against a receiving endpoint supported by the deployed runtime.

## Disable or remove

Use `hermes -p default plugins disable agentic-crm` for the selected home. This
leaves the CRM workspace and unrelated Hermes plugins intact. Remove only the
`<home>/plugins/agentic-crm` package if no longer wanted; local backups can be
retained or removed separately. CRM data and credentials stay in the CRM workspace.

## Evidence and remaining validation

`scripts/e2e_hermes.py` provisions a temporary CRM identity, installs this package,
launches its real stdio MCP server, verifies discovery, compact session, focused
reads, mutation replay and denied agent approval, and tests credential guards,
dry run, idempotency and replacement backups. It does **not** run a model session.

The official Hermes portable package loader is checked separately against the
upstream source; this checks package translation and skill discovery, not live
agent reasoning, profile reload behavior or channel delivery. Those remain pilot
acceptance work in the [registration plan](../../docs/MCP-REGISTRATION-PLAN.md).

Package-loader evidence: checked against Hermes source commit
`455e3b1c64e263753c7f4c87c5c6bd7bee1d0b02`. To repeat the optional upstream check,
use a Python environment with Hermes' dependencies installed:

```sh
CRM_HERMES_SOURCE=/absolute/path/to/hermes-agent \
  /absolute/path/to/hermes-python scripts/e2e_hermes.py /absolute/path/to/crm
```

This loads the package with Hermes' actual portable loader and launches the
translated server configuration against the real CRM binary. Default project CI
runs the standalone protocol journey without cloning Hermes or calling a model.


## Disposable runtime check

From a trusted checkout run the following with the official Hermes Python,
its installed CLI and MCP dependencies. Enabling the temporary profile can
download Hermes-managed dependencies. Use a local POSIX test machine.

```sh
/path/to/hermes-python scripts/verify_hermes_runtime.py /absolute/path/to/crm
```

This creates a synthetic approval-mode workspace and a disposable home,
enables the package through Hermes and starts two separate registry processes.
The macOS arm64 check used Hermes commit
`07ff4c21706bff404d6de7fc4d7b8bdd932e4e21` and the official CRM v0.29.0
binary. The sales identity discovered 18 CRM tools and two resource helpers.
It replayed the same opportunity after restart, projected only the requested
ID and could not approve its own action. No model turn or external send ran.
The probe uses Hermes internal Python interfaces. Recheck them on upgrades.
