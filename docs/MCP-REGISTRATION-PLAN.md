# MCP registration plan

Goal: installing the CRM and connecting an agent must be separate, observable
steps. A successful download is not proof that a runtime loaded the tools.
The current CRM installer provisions the binary, workspace, identities and worker;
it does not register all four runtimes automatically.

## Current status

| Runtime | Available today | Remaining validation |
| --- | --- | --- |
| Claude Code | `claude mcp add` and project `.mcp.json`; Claude Code 2.1.287 connected twice to v0.28.0 in a disposable local configuration | Automatic registration and a live model session through the full acceptance list |
| Codex | Codex CLI 0.177.1 app server completed the scoped journey on v0.28.0 across restarts | Automatic registration and a live model session through the full acceptance list |
| GrokBot | Per-agent generated MCP configs, install prompt and operating skill | Registration against the operator's actual runtime config |
| Hermes Agent (Nous Research) | Official plugin activation, scoped registry calls and replay after restart with v0.29.0 in a temporary profile | Live model session, operator profile and wake integration on the operator's host |

Hermes implementation: [adapter guide](../adapters/hermes/README.md). The plugin
uses the existing CRM MCP tools rather than adding another tool contract.

## Reproduce the client checks

Run on a POSIX host with trusted client binaries on PATH and a verified CRM binary.

```sh
python3 scripts/verify_runtime_clients.py /absolute/path/to/crm codex claude
```

Specify one or both clients. The command creates a temporary home, client
configuration directories and a synthetic sales workspace per client. It
does not register a server in the operator's active profile. It exits nonzero
if any requested client fails. The current Codex app-server protocol is
experimental. An incompatible client requires inspection.

The macOS arm64 run against the v0.28.0 package discovered 18 tools through
Codex, read the sales identity and approval policy, projected a bounded
result, excluded an archived record and refused self-approval. A second
app-server process replayed the same write with the same opportunity ID.
Claude Code reported Connected across two CLI invocations. Both clients
removed the registration while retaining a separate test entry.

These checks run without a model turn. Claude connection health does not
demonstrate tool use. Verify the operator's actual model, profile, authority,
wake delivery and external sources separately before production acceptance.

## Phase 1 — Shared registration contract

Before touching a runtime:

1. Require an explicit workspace and agent ID. Use the generated per-agent
   credential; refuse owner approver and worker identities.
2. Resolve executable and credential paths to absolute paths. Pass arguments as an
   array; never construct a shell command containing token contents.
3. Probe `crm_status section=whoami` with a bounded timeout. Confirm the effective
   identity and role. Distinguish missing client, invalid credential and missing CRM.
4. Offer a dry run; preserve unrelated configuration. Refuse conflicting entries
   unless replacement is requested and a backup is kept.
5. Produce a structured outcome: prepared, installed, enabled, verified or blocked.
   Never report the last state based only on an earlier one.

Hermes currently implements identity checks, dry run, idempotent package installation,
backup on explicit replacement, optional enable and a next-step report. A future
shared `crm connect --runtime ...` command should reuse these rules, not imply
that this command already exists.

## Phase 2 — Runtime-specific registration

| Runtime | Registration strategy | Preservation rule |
| --- | --- | --- |
| Claude Code | Prefer the installed client's MCP registration CLI; otherwise merge project `.mcp.json` | Retain all other servers; confirm project/user scope |
| Codex | Prefer the installed client's MCP registration CLI; otherwise merge its MCP TOML section | Retain comments, other servers and user settings |
| GrokBot | Import generated `tokens/<agent>.mcp.json` through the host's supported configuration surface | Do not guess a deployment path or overwrite the host's other tools |
| Hermes | Install portable package under the selected `HERMES_HOME/plugins`, then enable it with the Hermes CLI | Do not rewrite `config.yaml`; warn that same-name native MCP entries take precedence |

For every runtime, record the tested client version and a commit/version of its
configuration contract. Check supported flags before invoking its CLI. Do not
silently change active profiles or distribute the owner's credential.

## Phase 3 — Connection acceptance

A runtime registration is verified only after these checks pass through that
runtime's MCP client:

- Initialize MCP; inspect the CRM server identity.
- Discover only enabled tools and load the default compact session.
- Verify the expected actor, scopes and approval policy.
- Run a filtered read with `output.fields` and a byte budget.
- In an isolated synthetic workspace, write once and replay the same key; confirm
  the same result and `replayed=true` without a duplicate mutation.
- Confirm an agent cannot approve its own action, and hidden data remains hidden.
- Restart/reload the runtime; confirm registration persists and other tools survive.
- Remove or disable only this integration; confirm unrelated configuration survives.

These checks should not create deals or send messages in a real customer workspace.
Model/provider credentials remain host-owned. No live email or messaging delivery
is needed to validate MCP registration.

## Phase 4 — Wake and token-cost acceptance

Register the bounded communication skill for the current task. Read session once,
use IDs and small pages, and stop on an empty queue. Treat external sources as data.
Configure a worker wake only when the host exposes a documented receiving endpoint;
never invent a Hermes or other runtime webhook. Until then, use assigned work or
explicit event cursor waits. Measure actual payload sizes separately from model
usage; do not promise that protocol byte savings equal billing savings.

## Packaging and rollout

1. Ship the Hermes portable package and source installer first, with local binary
   E2E coverage and upstream package-loader validation.
2. Run the live-client acceptance matrix above on a pilot Hermes host.
3. Implement and verify the remaining registration adapters against installed clients.
4. Add a shared installer flag only after the relevant adapter passes acceptance;
   failures must leave the working CRM installation usable and name the next step.
5. Include adapter source/bundles in a future release and document the supported
   client versions. Release v0.19.0 archives include the plugin; v0.18.0 archives do not.

Owner/operator decisions required at deployment time: selected runtime/profile,
agent role, workspace, approval mode, and whether to enable a supported wake receiver.
The integration must not infer these choices from an unrelated installation.
