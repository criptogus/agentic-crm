# Connect GrokBot to Agentic CRM

**Copy-and-paste installation prompt:** [Ask GrokBot to install, integrate your second brain and validate](prompts/GROKBOT-INSTALL-AND-VALIDATE.md).

Agentic CRM is a single-binary headless CRM built for GrokBot. GrokBot provides the
reasoning model, human chat interface and external connectors; the CRM enforces
evidence, state transitions, unified scheduled actions, the owner's approval mode and
receipts.

## One-command setup (no Go, git or Python required)

```sh
curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/main/scripts/install.sh \
  | sh -s -- --workspace "$HOME/.local/share/agentic-crm" --mode approval
```

The installer downloads the released binary for the machine, verifies it against
`SHA256SUMS` and runs `crm setup`. Setup copies the binary into the workspace,
generates private mode-`0600` credentials, writes standalone `mcp.json` using
`--token-file`, creates the owner approval key (`tokens/owner.token`, never wired to an
agent), starts `crm work` and confirms its heartbeat. Ask the owner which mode they
want before running it: `--mode approval` (they approve each message) or
`--mode autonomous` (agents send on their own within the contact rules). Add
`--language pt-BR` for a Portuguese owner console. To build from source instead:
`go build -trimpath -o bin/crm ./cmd/crm && ./bin/crm setup ...`.

### Complete capability profile

The shared `--profile agent-full` enables all eight modules (20 MCP tools) for
GrokBot, Claude, Codex, Hermes or any other MCP client. It preserves approval mode
and scopes. Use release v0.19.0 or later; the checksum-verified installer supports this flag
without compilation. Follow the
[complete profile guide](docs/AGENT-FULL-PROFILE.md), then run
`crm doctor --workspace "$CRM_WORKSPACE" --require-profile agent-full`.
The default core profile still advertises 17 tools.

### Existing second brain (read-only)

```sh
crm setup \
  --workspace "$HOME/.local/share/agentic-crm" \
  --brain-config /private/path/brain.json \
  --native-tasks
```

Omit `--native-tasks` when `brain.json` configures the read-only external JSON task
bridge (`tasks.mode = "json"`).

### Multi-agent & team visibility

```sh
crm setup \
  --workspace "$HOME/.local/share/agentic-crm" \
  --agents ana_sdr:sdr:Ana:south,ana_sales:sales:Ana:south:own,caio:sales:Caio:north,ops:crm_manager:Gus
```

When `--agents` is supplied, only the requested scoped principals (plus `worker`) are
created — no workspace-wide super-token is generated silently. Register each agent's
`tokens/<id>.mcp.json` with its respective GrokBot teammate.

### Event-driven wake-up (recommended over 60s LLM polling)

Pass `--wake-url http://127.0.0.1:PORT/grokbot/wake` during `crm setup` (or add a
`"wake": {"url": "http://127.0.0.1:PORT/grokbot/wake", "cooldown_seconds": 900}`
block in `config.json`). The zero-LLM `crm work` process monitors conditions every
60 seconds and posts a wake digest **only when open signals, ready actions or
attention items exist**.

## Approval or autonomy

Read `crm_status` (`section: "capabilities"`) `approval_policy`. Full guide:
[docs/APPROVAL-MODES.md](docs/APPROVAL-MODES.md).

- **Approval mode** (`mode: "approval"`, default). GrokBot plans the message with
  `crm_actions` (`op: "plan"`). If it enters `awaiting_approval`, GrokBot does not
  approve it: the owner approves the exact text in the owner console
  (`crm serve`, http://127.0.0.1:7331) with the owner approval key. GrokBot may tell
  the owner in chat that a message is waiting, showing the recipient and exact text,
  but must never ask for the key. After approval, GrokBot calls `op: "dispatch"`, sends
  once on `send_authorized: true` and records `outcome` (`delivered` with
  `receipt_ref`, `failed`, or `unknown`).
- **Autonomous mode** (`mode: "autonomous"`). Planned actions are `ready` at once;
  GrokBot dispatches within the contact rules. Channels in `always_ask` still wait for
  the owner as above.
- **Legacy chat approval** (`allow_chat_approval: true`). GrokBot shows the human the
  exact message in chat and records their answer with `op: "approve"`, `payload_hash`,
  `decision` and a mandatory `note`. The CRM cannot prove a person said yes in this
  flow; `require_separate_approver: true` additionally needs an `approver` principal.

## Discover the installed capabilities

Call `crm_status` once after connecting; its default `section=session` returns
identity, enabled tools, approval policy and communication rules. Request
`section=capabilities` or `section=schema` only for a specific task. A fresh
workspace advertises 17 tools; the `learning`, `revenue` and `marketing` modules (and
their tools `crm_learning`, `crm_revenue`, `crm_marketing`) are off until the owner
turns them on in `config.json` `modules`. Disabled modules reduce the advertised surface. Select the relevant skill from the
[skill kit](skills/README.md); consult the [generated reference](docs/REFERENCE.md)
only for the current operation schema.
External approval authorities are revalidated at dispatch; a prior approval cannot
bypass a revoked authority.

## Keep token consumption purposeful

Use IDs from the wake digest, filtered reads with `limit=5`, and `output.fields`
for the data needed to choose the next action. Reads default to 16 KiB; when
`response_too_large` is returned, narrow the request before increasing
`output.max_bytes`. Never repeat the same oversized read. Read each work item's
context once and keep successful write receipts. Stop when the queue is empty;
resume on worker wakes or `crm_events` with a cursor and `timeout_seconds`.

Do not load every skill, playbook and tool reference at startup. Load only the
instructions for the current task. Report the outcome, blocker and next action.
[Communication protocol, examples and measurement](docs/COMMUNICATION.md).

## Owner report

The owner reads one report, not the agents' tools. Once a week (or when asked), call
`crm_reports` (`kind: "owner"`, optional `days` 1..90, default 7) and send its `text`
to the owner as is: what waits for their approval, what was sent and its outcome, late
promises, promises kept, open pipeline, deals won and lost and next steps due. It is
written in `config.json` `language` (`en` or `pt-BR`). The owner console shows the
same report under Report.

## Validate

```sh
python3 scripts/verify.py
```

## Agent operations activation

Follow the [operating contract](docs/AGENT-OPERATIONS.md) for incremental intake, role-specific
qualification, follow-up, pipeline review and owner reporting. Complete due authorized
intake before declaring an empty CRM idle. Preserve checkpoints only after durable
CRM writes; route actions to roles that hold the actual scopes. An unavailable source
is a blocker, not an empty inbox.

Load `skills/grokbot/SKILL.md` and `skills/crm-ingest/SKILL.md` into the host.
Bind approved sources with a bounded initial history, assign actual agent IDs and
register host triggers with job IDs, timezone and next execution. The optional
`scripts/agent_ops.py` coordinates bounded leases and checkpoints without calling a
model; its template is disabled by default. It does not register or run host crons.
The CRM worker monitors existing CRM state and does not import external sources.
Report runtime activation as pending until a real trigger and pilot journey pass
the operating contract acceptance checks. Configuration/tool discovery alone is
insufficient evidence of an operational agent.
