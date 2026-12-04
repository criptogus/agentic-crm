# Complete agent profile

`agent-full` explicitly enables intelligence, outbound, tasks, backups, reports,
learning, revenue and marketing. Core setup retains its existing defaults. This
profile enables tools; it does not bypass scopes, approvals, opt-outs or budgets.

The same CRM configuration and second-brain contracts apply to every runtime.
Models and connectors belong to the host. Runtime registration is separate from
profile setup; follow the [adapter guides](../adapters/README.md) or
[Hermes guide](../adapters/hermes/README.md).

## Availability

Available in release **v0.19.0** and later. No Go compiler or git is needed:

```sh
curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/v0.19.0/scripts/install.sh \
  | CRM_VERSION=v0.19.0 sh -s -- --workspace "$CRM_WORKSPACE" --profile agent-full --mode approval
```

Linux and macOS: the installer selects the architecture and verifies SHA256SUMS.
Windows: download the amd64 ZIP and SHA256SUMS from the release, compare the ZIP
with `Get-FileHash -Algorithm SHA256`, extract it and run `crm.exe setup` with the
same flags. Release archives also contain adapter instructions (including Hermes),
skills, templates and guides. Runtime registration is still a separate step.

For an existing brain, prepare the private mapping first and add `--brain-config`
to this command. The native command above deliberately starts with empty memory.
The installed executable is at `$HOME/.local/share/agentic-crm-release/v0.19.0/crm`
(or the directory set by `CRM_INSTALL_DIR`); setup also copies it to the workspace's
`bin/crm`. Use that executable for the commands below, replacing `./bin/crm`.

## Existing second brain

Keep the approved mapping in a private file outside the public repository and the
external vault. Reuse its namespace and identity fields if already integrated;
changing them can create new CRM identities. The generic
[People/Companies template](../examples/agent-full/brain.template.json) maps names
from `title`, prefers explicit `id`, and uses configured stable fields when no ID
exists. Adapt folder/field names for other brains. This is a template, not automatic
proof of compatibility with every brain.

Replace both absolute path placeholders. Use the canonical task system's authorized
exporter to publish the JSON snapshot described in [task authority](TASKS-AND-SCHEDULER.md).
A folder of Markdown tasks is not that snapshot: do not point the bridge at it or
create a second task store. When the brain has no task system, explicitly select
native tasks instead; do not override a configured JSON provider.

```sh
./bin/crm setup --workspace "$CRM_WORKSPACE" --profile agent-full \
  --brain-config "$BRAIN_CONFIG" --mode approval
./bin/crm doctor --workspace "$CRM_WORKSPACE" --require-profile agent-full
```

Setup requires a new or empty workspace and preserves the source configuration file.
Do not rerun it over an installed workspace. For an existing installation, an owner
can back up its configuration, enable the eight known `modules` in that configuration,
preserve all other settings and credentials, restart existing processes once, then
run the same doctor check. In-place upgrade automation is a later roadmap increment.

Do not create IDs or change notes just to make validation pass. If doctor reports
`unstable_path_identity`, the source owner must choose a stable existing identity
field or approve an explicit source-side ID workflow. Emails and phones may change;
prefer a stable source ID where available. Never copy personal identifiers into Git.

## No existing brain

```sh
./bin/crm setup --workspace "$CRM_WORKSPACE" --profile agent-full --mode approval
```

Native knowledge and tasks are created. Empty knowledge is deliberately not ready.
Use the generated agent identity and `crm_save_entity` to create a legitimate first
entity, then run strict doctor. Do not seed fake people into a real workspace to pass.

## Connect and validate

1. Read `setup-report.json`. `profile_readiness.configuration_ready` covers local
   configuration only; `runtime_validation` remains `pending_host_acceptance`.
2. Register `mcp.json` in the selected GrokBot, Claude, Codex, Hermes or other MCP runtime without removing other servers.
   Never register the owner or worker credential. Custom `--agents` retain role scopes. The default principal is named `grokbot`
   for compatibility, but its MCP config works in any client. To use runtime-neutral
   identities, pass e.g. `--agents seller:sales,ops:crm_manager` and register the
   corresponding per-agent configs; do not share tokens across agents.
3. Through the live MCP client, initialize, list tools and call `crm_status`. All 20
   tools should be advertised; tool discovery does not grant execution authority.
4. Read one authorized entity and canonical task. Confirm correct IDs and revisions.
   Confirm external writes are denied. Do not mutate the production brain for testing.
5. Check the worker heartbeat. Configure a wake endpoint only if the runtime actually
   supports it; otherwise use event cursors. Never start duplicate workers or idle LLM loops.
6. Read the relevant learning, revenue and marketing tool schemas; exercise read-only
   forecasts, engagement and insights. Empty datasets mean no evidence, not failure
   and not a prediction of business value. Add real product/consent data only with authority.
7. Keep approval mode unless the owner separately chooses autonomous mode. An agent
   must not read the owner key. Use OS isolation where agents can access the host filesystem.
8. Configure backup location/public key, test restoration, then run the pilot's approved
   sandbox connector journey. Record model/client versions, costs, outcomes and blockers.

From an extracted release archive, run `python3 scripts/verify.py --binary ./crm`
for synthetic CLI/MCP/HTTP tests without Go (Linux/macOS with Python).
A source checkout can also run `python3 scripts/verify.py` for Go tests and builds.
Keep that evidence separate from host acceptance. Do not send real messages as E2E fixtures.

## Ready means what?

- `configuration_ready`: required modules, nonempty clean brain, stable identities and
  a usable canonical task provider at the time of the check.
- `backup_configured` / `wake_configured`: configuration present, not delivery proof.
- Worker heartbeat: worker ran, not proof the agent received or acted on a wake.
- Live MCP acceptance: actual runtime loaded tools with the expected identity.
- Operational acceptance: authorized complete journey with reconciled outcomes.

See [roadmap](ROADMAP.md) for the remaining gates.

## Agent operations activation

Use the [operating contract](AGENT-OPERATIONS.md) for authorized incremental intake,
role-specific decisions/actions, checkpoints, bounded host schedules and deployment
acceptance. The optional `scripts/agent_ops.py` coordinates leases and dependencies
without model calls. Its template is disabled by default; CRM setup and its worker
do not activate source imports or host crons. Live activation remains pending until
a real trigger and pilot journey are verified.
