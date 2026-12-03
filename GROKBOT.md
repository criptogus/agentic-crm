# Connect GrokBot to Agentic CRM

**Copy-and-paste installation prompt:** [Ask GrokBot to install, integrate your second brain and validate live E2E](prompts/GROKBOT-INSTALL-AND-VALIDATE.md).

This repository is a headless CRM for AI agents. Native storage, intelligence tools,
analytics, proactive playbooks, persistent budgets, and the local draft worker are
implemented and enabled. GrokBot provides the reasoning model and host heartbeat;
the CRM supplies evidence, state, guardrails and durable local execution.

## Install and activate

Requires Git, Python 3.9+ and Go 1.27.1+. Use a stable clone path:

```sh
git clone https://github.com/criptogus/agentic-crm.git "$HOME/agentic-crm"
cd "$HOME/agentic-crm"
python3 scripts/bootstrap.py --workspace "$HOME/.local/share/agentic-crm"
```

The bootstrap builds the binary, initializes a native workspace, creates a private
scoped GrokBot credential, writes `mcp.json`, starts the proactive worker, and checks
readiness and its heartbeat. It refuses to overwrite existing state. No token is
printed or placed in Git. No source-code edits or CRM-specific model API key are
needed. `--binary /path/to/crm` can use a prebuilt binary instead of building.

For an existing second brain, supply its approved configuration:

```sh
python3 scripts/bootstrap.py \
  --workspace "$HOME/.local/share/agentic-crm" \
  --brain-config /private/path/brain.json
```

A connected configuration must specify the canonical task provider for full
activation. Configure the read-only JSON task bridge if the brain already owns
tasks. If it has **no task system**, explicitly add `--native-tasks`. The installer
will not silently create a competing task authority. The knowledge adapter maps
approved Markdown folders/fields and does not modify the source. See
[task configuration](docs/TASKS-AND-SCHEDULER.md) and the `examples/` mappings.

For multiple agents, add `--agents leads:lead_gen,sdr:sdr,closer:sales,ops:crm_manager`
to bootstrap. Each gets a separate credential and MCP configuration; the approver
and worker identities are created automatically. Before outbound work, follow the
[operating skill](skills/grokbot/SKILL.md), including approved company playbooks,
guardrails and voice. Connected second brains remain read-only.

For people/team isolation, use `id:role:person:team[:visibility]`, for example
`--agents ana:sales:Ana:south,bia:sales:Bia:north`. Register each agent's generated
MCP configuration with its own host agent. The legacy `grokbot` identity retains
workspace-wide visibility; do not share it with agents intended to be restricted.
Verify `crm_whoami` and cross-team denial before using real records. See
[people and teams](docs/PEOPLE-AND-TEAMS.md).

## Register with the host

Load the generated `~/.local/share/agentic-crm/mcp.json` into the host's MCP
configuration. It launches a private stdio process through `scripts/launch.py`;
credentials are read from a mode-0600 file into the child environment. Host config
formats differ, so merge the `mcpServers.agentic-crm` entry into the host's supported
MCP configuration rather than overwriting its existing tools.

MCP initialization also delivers the core operating instructions automatically.
Read and follow [the GrokBot operating skill](skills/grokbot/SKILL.md). Start with:

- `crm_capabilities`: tools, enabled features, scopes, budgets and execution limits.
- `crm_readiness`: provider availability and last background-worker cycle.
- `crm_playbooks`: active triggers and stop conditions.
- `crm_analytics`: pipeline/job health, per-currency values and budget consumption.
- `crm_list_signals` / `crm_next_actions`: the proactive work queue and ranked pipeline.
- `crm_get_brief`: evidence and current revisions for host-model reasoning.

On each host heartbeat (recommended every 60 seconds), process open signals through
brief → reserve_reasoning → host inference → save_insight → authorized local action
→ ack_signal. The local worker independently monitors conditions and finishes due
scheduled drafts. **The worker does not call an LLM.** The reasoning loop becomes
live when GrokBot follows this contract with its configured model. A healthy empty
workspace has no invented leads, signals or insights.

The generated configuration is exercised by real stdio MCP E2E tests. The repository
cannot register itself in a hosted GrokBot account or verify that host's model
credentials. Confirm host tool discovery and a synthetic reasoning round trip there.

If the host has shell tools but no MCP, use the same structured contract:

```sh
printf '%s' '{}' | python3 scripts/launch.py \
  --workspace "$HOME/.local/share/agentic-crm" call --tool crm_capabilities
```

## Keep the worker running after reboot

Bootstrap starts a detached worker immediately. For a Linux VM, install the provided
user service to supervise it. The example assumes the clone and workspace paths
shown above. Inspect `worker.pid` against the running process before stopping the
bootstrap worker; then enable a single supervised worker:

```sh
mkdir -p "$HOME/.config/systemd/user"
cp deploy/agentic-crm-worker.service "$HOME/.config/systemd/user/"
systemctl --user daemon-reload
systemctl --user enable --now agentic-crm-worker
```

Stop the bootstrap process before enabling supervision. Multiple workers are
fenced by SQLite leases, but unnecessary duplicate processes waste polling work.
User services may require operator-configured lingering to run after logout.
Use `journalctl --user -u agentic-crm-worker` for the supervised worker, or private
`worker.log` for the detached bootstrap process. Policy changes require restarting
the worker and MCP processes. Run `scripts/launch.py --workspace WORKSPACE work
--once` for a bounded diagnostic cycle.

## Active capabilities and precise boundaries

All listed local capabilities are enabled by the generated policy; no feature flags
need changing. Evidence validation checks source identity, revision and exact quote,
not the truth of a model conclusion. Reasoning budgets reserve daily ceilings;
actual provider usage is reported and enforced by the host. No model-vendor lock-in.

Scheduled actions create **local drafts** with durable receipts. This release has
no outbound connector or external task writer. Follow-through supports sources,
commitments, payload-bound approval grants, dispatch authorization and host-reported
receipts. GrokBot sends through its own connectors only after a fresh
`begin_dispatch` response with `send_authorized: true`; replay is reconciliation
only. A separate approver identity relays the owner’s decision and must not be
shared with the planning agent. See [follow-through](docs/FOLLOW-THROUGH.md).
GrokBot must not mistake a draft for a delivered message or invent authority.
The JSON task bridge requires the source to publish fresh canonical snapshots;
it is not a preinstalled ops_store connector. The complete PRD contains further
release work; see [status](docs/STATUS.md).

## Validate before using real records

```sh
python3 scripts/verify.py
```

The suite runs real CLI, HTTP and generated MCP configurations; bootstrap; automatic
worker activity; budgets and evidence validation; permission failures; concurrent
claims; hard restart recovery; native and external providers. All mutable test data
is synthetic. Native/external source compatibility is distinct from a live GrokBot
model or real recipient delivery. Back up the whole workspace before upgrading.

## Optional encrypted backup setup

For an owner-selected sync folder, add `--backup-dir /private/sync/agentic-crm`
and `--backup-recipient age1...` to a new bootstrap installation. Keep the owner's
private key off this machine; the public recipient is sufficient for creation.
The folder must be outside the workspace. Do not sync the live database.
If a recipient is omitted, bootstrap temporarily generates a private key that the
owner must move off the machine; do not claim key separation until that is done.

The generated GrokBot identity can inspect/run backups and record upload receipts;
the worker's scheduled backups enforce `backups:run`. Follow
[backup setup and restore](docs/BACKUPS.md) and the
[backup operator skill](skills/backup-operator/SKILL.md). Verify a synthetic round
trip locally, then confirm the provider's remote receipt separately. The CRM never
uploads or verifies the cloud provider itself. Do not handle a production restore
key merely to complete onboarding.
