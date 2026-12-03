# GrokBot installation and live validation prompt

Copy the prompt below into GrokBot. No personal paths or secrets need to be pasted.
It works for an existing supported second brain or a new native workspace. This is
an execution request, not a claim that installation or live validation already ran.

---

Install and activate Agentic CRM for me from
https://github.com/criptogus/agentic-crm, using the latest stable `main` commit.
This is a CRM for AI agents: you are its primary operator. Complete the work in
your actual runtime, integrate my existing second brain when available, and
validate the complete journey end to end. Do not stop at a plan or instructions.

## 1. Discover the environment and preserve existing state

- Inspect your available shell, filesystem, MCP configuration, model, heartbeat,
  service supervisor and already-authorized knowledge integrations. Use existing
  context to locate my second brain; do not assume another user's path or format.
- Locate any existing CRM installation before creating one. Record its version,
  workspace and running processes. Preserve unrelated tools and user changes.
- Read the repository's AGENTS.md, README.md, GROKBOT.md, docs/STATUS.md,
  docs/FOLLOW-THROUGH.md, docs/TASKS-AND-SCHEDULER.md,
  docs/INTELLIGENCE-AND-ANALYTICS.md and skills/grokbot/SKILL.md. Follow current
  tool schemas rather than inventing arguments or assuming a fixed tool count.
- Keep source code, private CRM state and the second brain in separate locations.
  Never publish private notes, credentials, databases, logs or machine paths to Git.
- Use already-authorized access. Ask one concise batch of questions only for
  genuinely unresolved paths, ambiguous canonical sources, credentials or authority.
  Continue independent installation and synthetic checks while waiting.
- Do not buy services, broaden permissions, expose a public HTTP port, rotate
  credentials or send messages to real recipients as part of installation.

## 2. Choose the knowledge and task authorities

Inspect a small representative sample of the existing brain, read-only. Identify
entity IDs, person/company folders, metadata fields, frontmatter, links and task
ownership. Do not copy the entire brain into model context or rewrite its format.

For supported Markdown, create a private adapter configuration outside Git using
examples/second-brain/config.json and examples/alternate/config.json as references.
Map observed folders and fields, preserve stable IDs and use require_type in mixed
folders when appropriate. Do not merge people by name. Run the real binary's
`doctor` against this configuration. A nonempty brain yielding zero entities is
an integration failure to investigate, not a successful connection.

If the brain is remote, database-backed or otherwise unsupported, do not claim
universal compatibility. Use an existing authorized read-only export/adapter if
available; establish its provenance, freshness and stable identifiers. Otherwise
report the precise adapter gap and ask for the minimal missing access or decision.
Do not silently substitute a native brain for an existing unavailable source.

If I have no second brain, initialize the native provider. An intentionally empty
new native brain is a valid production state; do not populate it with fake contacts.

Tasks have their own canonical authority. If my existing system owns tasks, use
its supported read-only JSON bridge and validate namespaces, revisions and
freshness. Do not silently create competing native tasks. If there is no existing
task system, explicitly select native tasks. If that decision is ambiguous, ask.
External brain and task files must remain unchanged by this installation.

## 3. Install and configure

Check dependencies against go.mod and GROKBOT.md. Reuse installed tools. Clone into
a stable path, or fast-forward an existing clean checkout; never discard local
changes. Record the exact commit SHA. Do not merge unreviewed pull requests.

For a new workspace, use the repository's installer rather than inventing one:

```sh
python3 scripts/bootstrap.py --workspace "$CRM_WORKSPACE"
```

For an existing supported brain:

```sh
python3 scripts/bootstrap.py --workspace "$CRM_WORKSPACE" \
  --brain-config "$CRM_BRAIN_CONFIG"
```

Set these variables to discovered private paths first. Add `--native-tasks` only
when the external brain has no task authority. For multiple agents, use
`--agents leads:lead_gen,sdr:sdr,closer:sales,ops:crm_manager` or the actual desired
agent identities. Keep a separate identity per agent. Do not give an approver
token to a reasoning agent that plans actions. For person/team isolation use
`id:role:person:team[:visibility]` and register each generated agent-specific MCP
configuration. Verify identity and cross-team denial; do not give restricted agents
the legacy workspace-wide `grokbot` token.

Bootstrap refuses to overwrite existing state. For an upgrade, first stop only
verified CRM writers, back up the entire private workspace and configuration,
build and validate the new binary in isolation, then perform the documented
upgrade with existing data and credentials preserved. Do not rerun bootstrap over
live state or downgrade a migrated database. If no safe upgrade path is documented,
prepare the backup and explain the specific remaining decision.

Merge the generated mcpServers entry into your actual host configuration without
replacing other tools. Retain mode-0600 token files and use scripts/launch.py;
never paste tokens into chat, process arguments or logs. Reload only the relevant
host integration. If this runtime cannot register MCP, validate the documented
JSON CLI fallback and explicitly report MCP registration as blocked.

If encrypted backups are available, discover the owner's chosen sync folder or
approved upload destination and public age recipient. Configure only those choices;
never choose a cloud provider or request a production private key. Use the documented
bootstrap backup flags for a new workspace. Confirm backup tool scopes, scheduled
worker behavior and local encrypted status. Test restore only with a disposable
synthetic key/workspace. Report remote upload verification separately from local
creation and never sync the live workspace. See docs/BACKUPS.md.

## 4. Activate ongoing operation

- Verify crm_whoami, crm_capabilities and crm_readiness with the actual host identity.
- Start exactly one supervised CRM worker using the provided service on Linux or
  the runtime's existing supervisor. Adapt paths deliberately. Verify process
  identity before replacing the detached bootstrap worker; never kill by name.
- Confirm heartbeat advancement and recovery after a controlled worker restart.
  Do not reboot the machine just to test reboot persistence; inspect supervisor
  configuration and report what was actually exercised.
- Configure the host's supported recurring loop, recommended every 60 seconds:
  signals → ranked next actions → brief → budget reservation → actual host-model
  inference → evidence-backed insight → authorized action → acknowledgment.
  Prevent overlapping runs and preserve bounded budgets. The CRM worker does not
  invoke an LLM; running the worker alone is not live agent intelligence.
- Discover active playbooks, analytics and supported features from the running
  version. If schema, event and history tools are advertised, validate them too.
- Read approved company PLAYBOOK, GUARDRAILS and VOICE documents. If absent, prepare
  drafts with skills/playbook-author/SKILL.md in an authorized writable location.
  Never modify the connected brain. Await owner publication/approval before
  outbound work; keep analysis and permitted local operations active meanwhile.
- All external actions require current authority. Use plan_action, a separate
  authorized approval relay when required, fresh begin_dispatch with
  send_authorized=true, then record_outcome. Replays never authorize another send.
  Unknown delivery must be reconciled with the provider before retrying.

## 5. Validate in three distinct layers

### A. Repository regression suite in this environment

Run `python3 scripts/verify.py` from the installed commit. Inspect the nonempty
aggregate report and every failed check. Fix environmental issues and rerun affected
checks; do not disable checks or edit expected results to manufacture success.
This exercises actual CLI/MCP/HTTP processes, native and external fixtures,
background worker, permissions, budgets, restarts and follow-through. Keep the
report private. A passing suite is not proof of my live brain or your model.

### B. Actual second-brain and production configuration, read-only

Through the registered host tools, search for a known authorized entity and fetch
its bounded context. Compare ID, mapped fields and revision with the source.
Inspect canonical tasks, provider freshness and readiness. Record redacted evidence
and before/after source checksums or version IDs. If another writer changes the
source concurrently, investigate; do not attribute that automatically to the CRM.
No test entities, opportunities or messages belong in my production workspace.
An empty native workspace needs readiness verification, not an invented entity.

### C. Host-to-CRM synthetic journey with your actual model

Create a separate disposable workspace with synthetic entities, a transcript,
an opportunity and a due task. Register a distinct temporary host tool connection;
verify its workspace/identity before every mutating phase. Never swap the production
connection silently. Use this same installed commit and actual host model:

1. Discover tools and effective scopes; retrieve evidence and reserve a bounded
   reasoning budget. Invoke your real configured model on synthetic evidence,
   save its assessment with exact quotes and real usage. If usage or model access
   is unavailable, report that check blocked; never substitute fabricated usage.
2. Confirm malformed/fabricated evidence is rejected and a valid insight persists.
   Verify analytics, ranked next actions, proactive signal creation and acknowledgment.
3. Schedule a due local draft. Observe the genuinely running worker complete it.
   Restart it and retry the same command; assert one draft and persistent state.
4. Record a synthetic meeting, extract a quoted commitment, plan an action,
   demonstrate self-approval denial, and use only the isolated test approver to
   exercise grant/expiry, fresh dispatch, replay suppression and unknown-outcome
   reconciliation. Synthetic receipts validate protocol only, not real delivery.
5. Exercise distinct agent roles and ownership handoff, stale versions and denied
   scopes. Test native and supported external fixture modes without source writes.
6. If this version exposes configurable schemas, validate a custom pipeline and
   typed fields, invalid input rejection, event cursor/replay, timeline and history.
   Test webhooks only against an isolated loopback receiver with synthetic events.
7. Inspect actual host connector availability without sending. Real provider
   delivery is a separate optional test requiring explicit recipient/channel
   authorization; missing connectors must be reported, not simulated as success.

Stop and remove only temporary connections/processes created by these tests after
capturing evidence. Keep production services and the read-only integration intact.
If a check fails, diagnose and fix within authorized scope, rerun it and its affected
regressions. Preserve useful private failure reports. Do not publish fixes or
private artifacts to GitHub without a separate instruction.

## 6. Deliver an evidence-based handoff

Provide a concise English report containing:

- Repository URL, branch, exact commit and installed binary version if available.
- Knowledge/task modes, why they were selected, and redacted source mapping results.
- Actual host tool discovery, effective role, worker/supervisor and heartbeat status.
- Model identity, real reasoning-round-trip result and measured budget usage.
- A table of checks with PASS / FAIL / BLOCKED / NOT RUN, evidence artifact path,
  actual check counts and any limitations. Never count blocked checks as passes.
- Separate statuses for repository fixtures, live source reads, live host inference,
  MCP registration, scheduled host loop and real external delivery.
- Enabled features, unavailable connectors/approval relay, and any owner decisions
  still required. Do not call the installation fully operational if a required
  live check is blocked.
- Private configuration/report locations, normal restart/update instructions and
  the backup/rollback procedure. For schema upgrades, rollback restores the full
  matching backup; it is not just replacing the executable.

Finish the installation and verification you can actually perform. Ask only for
specific remaining blockers, not confirmation of routine reversible steps already
authorized by this request.
