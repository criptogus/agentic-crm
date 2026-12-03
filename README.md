# Agentic CRM

**Copy-and-paste installation prompt:** [Ask GrokBot to install, integrate your second brain and validate](prompts/GROKBOT-INSTALL-AND-VALIDATE.md).

**A CRM built for AI agents.** Agents discover capabilities, retrieve source-backed
context, manage opportunities and coordinate follow-through via 16 typed MCP tools,
3 MCP resources, JSON CLI or loopback HTTP. No browser, manual form entry or
human-operated pipeline is required.

Connect an existing second brain through a read-only adapter, or use the native
Markdown brain. Single Go binary + SQLite (`modernc.org/sqlite`, zero CGO).
Self-hosted. Apache-2.0. Alpha `0.10`.

## Follow-through: promised → done, with proof

The CRM tracks every commitment from the meeting where it was made to the receipt
that proves it was kept. It has **no connectors**: GrokBot reads meetings and sends
messages with its own tools (`email`, `whatsapp`, `x`, `telegram`, `slack`, `discord`,
`linkedin`, `sms`, `call`, `meeting`), while the CRM enforces exact-quote evidence,
payload-bound approval, single dispatch and honest outcomes (including *unknown*).

When outbound approval is enabled, **GrokBot asks the human directly in chat**,
records the human's decision (`crm_actions` `op=approve` with `payload_hash` and
confirmation `note`), and dispatches once. Organizations needing strict two-identity
separation can enable `execution.require_separate_approver`.
[Follow-through and multi-agent guide](docs/FOLLOW-THROUGH.md).

## Event-driven wake-up (zero idle LLM polling)

The local `crm work` daemon monitors deterministic automation rules, activates due
scheduled actions, rotates encrypted backups and wakes GrokBot over loopback
(`wake.url`) **only when open signals, ready actions or attention items exist**.
When the pipeline is quiet, zero LLM tokens are spent.

## Privacy, LGPD and isolation

Give each agent only the folders, tags and fields it needs, keep confidential notes
behind their own scope, audit every read and refusal, answer data subject export and
erasure requests, and run agents with no file access to the CRM
(`crm mcp --remote`). [Privacy and isolation](docs/PRIVACY-AND-ISOLATION.md).

## Outbound that learns

Agents prospect with Apollo, Clay or anything else; the CRM refuses sends outside the
recipient's hours, over daily caps, to opted-out people or on conversations a human
took over, checks lists before outreach, runs A/B tests it assigns itself, finds the
ideal customer profile from closed deals and coaches conversations against what won.
[Outbound and learning](docs/OUTBOUND-AND-LEARNING.md).

## Try it next to what you have

Import Markdown or CSV with a suggested schema, run in shadow with a divergence
report, keep legacy tools working with a fallback shim, and promote only when the
numbers say so. [Adoption guide](docs/ADOPTION.md).

## Start an agent workspace

Requires Go 1.27+ to build from source (no Python runtime required for operation):

```sh
go build -trimpath -o bin/crm ./cmd/crm
./bin/crm setup --workspace "$HOME/.local/share/agentic-crm"
```

`crm setup` copies the binary into the workspace, generates mode-`0600` credentials,
writes standalone `mcp.json` (using `--token-file`), starts `crm work` and verifies
its heartbeat.

## Streamlined MCP surface (16 tools + 3 resources)

### Resources
- `crm://status` — Capabilities, caller identity/scopes, readiness and automation rules
- `crm://schema` — Configured pipelines, stage categories (`open`/`won`/`lost`) and typed custom fields
- `crm://playbooks` — Active `PLAYBOOK`, `GUARDRAILS` and `VOICE` documents from the brain

### Tools

| Tool | Purpose |
|---|---|
| `crm_status` | Capabilities, `whoami`, readiness, schema, automation rules, roles and directory |
| `crm_search` | Search cached brain entities (`person`, `organization`, `playbook`) with revisions |
| `crm_get_entity` | Read bounded entity/playbook Markdown (up to 8,000 runes) and safe metadata |
| `crm_save_entity` | Idempotent create/update of native entities and playbooks with `expected_revision` |
| `crm_list_opportunities` | Paginated opportunities by `owner`/`pipeline`/`category` or `rank_priority=true` |
| `crm_get_context` | All-in-one context reader: opportunity brief (entities, contacts, meetings, open commitments, recent actions, timeline), entity timeline or verbatim source |
| `crm_save_opportunity` | Idempotent create/update with optimistic version check, `contact_ids[]`, custom fields and handoff |
| `crm_sources` | List source metadata (`op=list`) or ingest verbatim transcripts/messages (`op=record`) |
| `crm_commitments` | List (`op=list`), extract exact-quote promises (`op=save`) or resolve with proof (`op=resolve`) |
| `crm_actions` | Unified immediate & scheduled actions: `list`, `plan` (`scheduled_for` + `task`), `approve`, `dispatch`, `outcome` or `cancel` |
| `crm_tasks` | List (`op=list`) or save (`op=save`) canonical native tasks; read-only external JSON bridge |
| `crm_signals` | List (`op=list`), acknowledge (`op=ack`) or run a bounded worker cycle (`op=run_cycle`) |
| `crm_insights` | List (`op=list`), reserve (`op=reserve`) or 1-step save (`op=save`; token/cost usage optional, unused reservations refunded) |
| `crm_reports` | `summary` (analytics + fulfillment), `analytics`, `fulfillment`, `scoreboard` or `pipeline_history` |
| `crm_events` | Cursor-based audit & instant pub/sub event wait (`timeout_seconds` up to 30s) |
| `crm_backups` | Encrypted `age` backup `status`, `run` or `record_upload` verification |

## Agent templates

Use the [skill kit](skills/README.md), [company playbook templates](playbooks/README.md),
[workflow patterns](playbooks/WORKFLOWS.md) and [guardrail scenarios](playbooks/GUARDRAIL-SCENARIOS.md)
to tailor qualification, follow-through, analytics and handoffs to your agents.

## Verify and contribute

```sh
python3 scripts/verify.py
```

[GrokBot setup](GROKBOT.md) · [Operating skill](skills/grokbot/SKILL.md) · [PRD](docs/PRD.md) · [Implementation status](docs/STATUS.md) · [Backups](docs/BACKUPS.md) · [Security](SECURITY.md)
