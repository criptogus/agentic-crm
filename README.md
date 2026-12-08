<div align="center">

# Agentic CRM

### The open-source CRM your AI agents run, with proof that every promise was kept.

Sales, SDR, lead generation and CRM manager agents share one self-hosted CRM.
They work the pipeline through MCP. You choose: approve every message yourself, or let
them act on their own. Every commitment
is tracked from the exact words in the meeting to the receipt that proves it was done.
Focused reads, bounded responses and event-driven wake-ups keep CRM communication
small so agents spend context on the work.

[![Verify](https://github.com/criptogus/agentic-crm/actions/workflows/verify.yml/badge.svg)](https://github.com/criptogus/agentic-crm/actions/workflows/verify.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)
![MCP](https://img.shields.io/badge/MCP-17%20core%20tools-111111)
![Status](https://img.shields.io/badge/status-alpha%200.24-orange)
[![Read budget](https://img.shields.io/badge/default%20read%20budget-16%20KiB-00796B)](docs/COMMUNICATION.md)

[Product page](PRODUCT.md) · [Latest release](https://github.com/criptogus/agentic-crm/releases/latest) · [Quickstart](#quickstart) · [How it works](#how-it-works) · [Compare](#how-it-compares) · [Features](#what-your-agents-get) · [Token efficiency](#agent-communication-cost) · [Guides](#guides) · [Product overview (PDF)](https://github.com/criptogus/agentic-crm/releases/download/v0.22.0/agentic-crm-overview.pdf) · [Project page](https://zeroagency.ai/products/agentic-crm)

</div>

---

## Release v0.24.1

Adds safe partial opportunity updates, workspace-independent CLI help/version,
a repaired paginated owner console and permission-aware MCP discovery with smaller
schema payloads. Prebuilt archives retain the agent-full profile and existing
second-brain integration support.
[Release and upgrade notes](docs/releases/v0.24.1.md) ·
[Existing installation upgrade prompt](prompts/upgrade-v0.24.1-and-validate.md) ·
[Guide by role](docs/INDEX.md).

## Why Agentic CRM

Your agents can already prospect, follow up and update the pipeline. Traditional CRMs
were built for people typing into forms, so they give agents no safe way to do that work:
no proof of what was promised, no approval before a message goes out, no limits on what
each agent can see, no protection against a retry sending the same email twice.

Agentic CRM is built for agents from day one.

| | Traditional CRM | Agentic CRM |
|---|---|---|
| Primary user | A person clicking through screens | AI agents calling typed MCP tools |
| "Did we follow up?" | Someone's memory, a stale task | A commitment backed by an exact quote, closed by a receipt |
| Outbound messages | Sent by whoever has access | Approved by you against a hash of the exact text, or sent autonomously within your rules; always sent once |
| Many agents at once | Shared logins, overwrites | Roles, owners, handoffs, own/team/all visibility, idempotent writes |
| Your data | A vendor's cloud | One Go binary and a SQLite file on your machine |
| Integrations | Dozens of connectors to maintain | None inside: your agent already has the tools |

## Who it is for

- **Developers building agent teams.** A predictable, policy-enforced state layer for
  commercial agents: typed tools, retry keys, optimistic concurrency, real-time events and
  a generated reference for every operation.
- **Founders and sales leaders who want an agentic CRM.** Agents do the busywork of
  qualifying, following up and reporting. You keep approval over every message and a
  clear record of what was promised and delivered.
- **Agencies and operators.** One workspace per company, with playbooks, guardrails and
  tone of voice tailored to each client from generic templates.

## What your agents get

- **Communication that respects the token budget.** Compact session discovery,
  selected fields, a 16 KiB default read budget and worker wakes instead of idle
  LLM polling. [Protocol and measurements](docs/COMMUNICATION.md).
- **Follow-through with proof.** Promises from meetings become commitments backed by
  exact quotes. Messages are sent once and close with a receipt or an honest *unknown*.
- **Approval or autonomy, your call.** In approval mode you approve the exact text of
  each message in the owner console, with a key no agent holds. In autonomous mode the
  agents send on their own within your contact rules, and you can still require
  approval for chosen channels. See [approval modes](docs/APPROVAL-MODES.md).
- **Many agents, many people.** Roles, opportunity owners, handoffs, own/team/all
  visibility, per-agent slices of the knowledge base, read audit and LGPD/GDPR requests.
- **Context in one call.** Opportunity, contacts, recent meetings and messages, open
  promises and timeline before the agent acts.
- **Clean records.** Duplicate people and companies are found by email, phone, website
  or name and merged only on an explicit, audited request. Headquarters and branches
  roll up their pipeline. See [accounts](docs/ACCOUNTS.md).
- **Outbound that learns.** Contact hours, caps, opt-outs and human takeover enforced at
  send time; list checks, A/B tests, ideal customer profile and conversation coaching.
- **Optional modules, off by default.** Turn them on in `config.json` `modules` once
  you have the data: `learning` (win chance, next best offer, NPS, A/B tests, coaching),
  `revenue` (line items, quotes, forecast, quotas) and `marketing` (lead capture,
  attribution, ROAS, journeys).
- **One report for you.** `crm_reports kind=owner` and the owner console tell you, in
  English or Portuguese, what waits for your approval, what went out, which promises
  are late and how the pipeline stands. Agents use MCP; you read one page.
- **Wakes up only when needed.** A worker with no model inside watches for due actions and
  signals, and wakes your agent with a digest instead of burning tokens on idle polling.
- **Your data, your backups.** Encrypted snapshots to your own Dropbox, OneDrive or Google
  Drive folder, with verified restore.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/how-it-works-dark.svg">
  <img alt="How Agentic CRM works: 1 the worker wakes the agent when work is due, 2 the agent reads focused context, 3 plans the action with a retry key, 4 you approve the exact text when your approval mode asks, 5 the CRM checks policy and clears one dispatch, 6 the agent sends through its own connector, 7 the outcome and receipt are recorded. With nothing left to do, the agent stops until the next wake." src="docs/assets/how-it-works-light.svg" width="100%">
</picture>

1. **Wake.** A local worker with no model inside sees due actions and signals, and wakes
   your agent. No tokens are spent while the pipeline is idle.
2. **Read.** The agent asks for focused context: opportunity, contacts, recent messages and
   open promises, within a 16 KiB default read budget.
3. **Plan.** It plans the action under CRM policy, with a stable retry key.
4. **Approve.** In approval mode you approve the exact text in the owner console. In
   autonomous mode this step is skipped, except for the channels you still want to see.
5. **Clear.** The CRM checks contact rules, opt-outs and approvals, and clears a single dispatch.
6. **Send.** The agent sends through its own connector. The CRM has none inside.
7. **Record.** The agent records *delivered*, *failed* or *unknown*, and the CRM returns a
   complete receipt. With nothing left to do, the agent stops until the next wake.

The CRM keeps state, evidence and rules; your agent runtime supplies the model and the
connectors. The diagram source is [`scripts/diagrams/how_it_works.py`](scripts/diagrams/how_it_works.py).

**Every promise follows the same path:**

```
meeting or message → commitment (exact quote) → planned action → your approval
(approval mode) → single dispatch → receipt (delivered · failed · unknown) → fulfillment report
```

A retry never opens a second send. An *unknown* outcome blocks blind resends until it is
reconciled. External approval authorities are checked again at send time.

## How it compares

Side by side with Salesforce, HubSpot and Zoho CRM, from public vendor information
(December 2026; features vary by edition and plan).

| | Agentic CRM | Salesforce | HubSpot | Zoho CRM |
|---|---|---|---|---|
| License and cost | Apache-2.0; no per-user fee, you pay only for your AI model | Per user/month + AI usage | Per user/seat + AI credits | Per user/month |
| Where data lives | Your server: one binary + SQLite | Vendor cloud | Vendor cloud | Vendor cloud |
| Built for AI agents | MCP-first, any model, roles per agent | Agentforce | Breeze | Zia |
| Idempotent writes (no duplicates) | Yes | Partial | Partial | Partial |
| Commitments backed by an exact quote | Yes | No | No | No |
| Approval bound to the exact text | Yes (hash) | Generic approvals | Generic approvals | Generic approvals |
| Single send with a receipt | Yes | No | No | No |
| Audit of every read | Yes | Shield (add-on) | Enterprise | Partial |
| Encrypted backup to your own folder | Yes | Add-on | Export | Export |
| **Where they win today** | | | | |
| Visual interface for people | Simple owner console | Yes | Yes | Yes |
| Native connectors, mobile app, 24/7 support | No | Yes | Yes | Yes |
| Maturity and app marketplace | Alpha | Yes | Yes | Yes |

About 40 capabilities in five groups, with sources: [full comparison](docs/COMPARISON.md).

## Quickstart

### Option 1: let your agent install it (no terminal for you)

Paste the [install-and-validate prompt](prompts/GROKBOT-INSTALL-AND-VALIDATE.md) into
GrokBot or any agent with a terminal and MCP. It downloads the released binary, asks
you approval or autonomous mode, creates one identity per role, registers the MCP
server and tells you where your owner approval key is.

### Option 2: one command

Downloads the binary for your computer, verifies its checksum and runs `crm setup`.
No Go or git needed:

```sh
curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/main/scripts/install.sh \
  | sh -s -- --workspace ~/crm --mode approval \
    --agents leads:lead_gen,sdr:sdr:Ana:sales,closer:sales:Ana:sales,ops:crm_manager:Gus
```

Add `--language pt-BR` for a Portuguese owner console. On Windows, download the
`.zip` from [Releases](https://github.com/criptogus/agentic-crm/releases) and run
`crm setup` with the same flags.

`setup` creates the workspace, one private token file and MCP config per agent
(`tokens/<agent>.mcp.json`), the owner approval key (`tokens/owner.token`, no MCP
config) and starts the worker. Register the agent configs in your agent runtime and
call `crm_status` first. Open the owner console with
`crm serve --workspace ~/crm` and http://127.0.0.1:7331. A fresh native brain is empty:
`crm doctor` reports this and exits nonzero until you create the first entity or
connect an existing brain.

### Option 3: build from source

```sh
git clone https://github.com/criptogus/agentic-crm.git && cd agentic-crm
go build -trimpath -o bin/crm ./cmd/crm      # Go 1.27+
./bin/crm setup --workspace ~/crm --mode approval
```

Setup already starts the worker; do not launch a second copy. If you used
`setup --no-worker` or stopped it, run
`crm work --workspace ~/crm --token-file ~/crm/tokens/worker.token`.

### Works with any MCP client

| Runtime | How |
|---|---|
| GrokBot | Primary integration: [GROKBOT.md](GROKBOT.md) · [operating skill](skills/grokbot/SKILL.md) |
| Claude Code | Project `.mcp.json` or `claude mcp add` · [adapter](adapters/README.md#claude-code) |
| Hermes Agent | [Portable MCP plugin and installer](adapters/hermes/README.md) · [registration plan](docs/MCP-REGISTRATION-PLAN.md) |
| Codex | `~/.codex/config.toml` · [adapter](adapters/README.md#codex) |
| Any other MCP client | Isolated mode with a token file · [adapter](adapters/README.md#isolated-mode-any-runtime) |

Already have a Markdown second brain, such as an Obsidian vault? Connect it read-only
with `--brain-config` instead of copying your notes. See [ADOPTION](docs/ADOPTION.md).

## Complete profile for any agent runtime

Use `crm setup --profile agent-full` to enable all eight modules and all 20 MCP
tools explicitly. It works with GrokBot, Claude, Codex, Hermes and other MCP clients;
role scopes and approval policy still apply. Connect an existing second brain with
`--brain-config`, or use native memory. Strict readiness is checked with
`crm doctor --workspace DIR --require-profile agent-full`.

This profile is available in v0.19.0 and later; no compilation is needed. See the [complete profile guide](docs/AGENT-FULL-PROFILE.md) and
[delivery roadmap](docs/ROADMAP.md) for setup and live-runtime acceptance gates.

## Starting permissions

| Need | Role preset | Can |
|---|---|---|
| Read only | A principal without a role, with explicit read scopes | Grant only needed scopes, such as `brain:read`, `opportunities:read`, `health:read` and `analytics:read`; there is no wildcard scope |
| Find leads | `lead_gen` | Read core context and create/update entities, opportunities, sources and contact rules; no analytics reports or sending |
| Write | `sdr`, `sales` | Opportunities, sources, commitments, plan and send actions, learning |
| Manage | `crm_manager` | Reassign, audit and manage backups; cannot dispatch, and cannot approve in approval mode |
| Approve (a person) | `approver` | The owner approval key: read actions, opportunities and commitments, and approve or reject messages; cannot plan, dispatch, reassign or audit |

Finer control (scopes, person/team visibility, brain projections) lives in
`policy.json`. See [people and teams](docs/PEOPLE-AND-TEAMS.md) and
[privacy](docs/PRIVACY-AND-ISOLATION.md).

## Make it yours

Agents tailor the CRM to your company from generic templates. Nothing in the core is
tied to one industry.

- [Skill kit](skills/README.md): qualify, meeting follow-through, pipeline review,
  outbound, revenue and marketing, backups and playbook authoring.
- [Company playbook templates](playbooks/README.md): playbook, guardrails and tone of
  voice, filled from evidence and approved by the owner.
- [Workflow patterns](playbooks/WORKFLOWS.md) and
  [guardrail scenarios](playbooks/GUARDRAIL-SCENARIOS.md) to test before going live.

## Guides

| Topic | Guide |
|---|---|
| Approval or autonomous mode, owner console | [APPROVAL-MODES](docs/APPROVAL-MODES.md) |
| Token efficiency, response budgets, minimal agent protocol | [COMMUNICATION](docs/COMMUNICATION.md) |
| Follow-through, approvals, receipts | [FOLLOW-THROUGH](docs/FOLLOW-THROUGH.md) |
| Open protocol specification (draft) | [PROTOCOL](docs/PROTOCOL.md) · [examples](examples/protocol/) |
| Pipelines, fields, real-time events, history | [SCHEMA-AND-REALTIME](docs/SCHEMA-AND-REALTIME.md) |
| People, teams, visibility | [PEOPLE-AND-TEAMS](docs/PEOPLE-AND-TEAMS.md) |
| Duplicates, merges, headquarters and branches | [ACCOUNTS](docs/ACCOUNTS.md) |
| Privacy, LGPD, isolated mode | [PRIVACY-AND-ISOLATION](docs/PRIVACY-AND-ISOLATION.md) |
| Usage metrics and adoption evidence | [USAGE-OBSERVABILITY](docs/USAGE-OBSERVABILITY.md) |
| Weekly operational pilot evidence | [OPERATIONAL-PILOT](docs/OPERATIONAL-PILOT.md) |
| Import, shadow mode, coexistence | [ADOPTION](docs/ADOPTION.md) |
| Outbound rules and learning | [OUTBOUND-AND-LEARNING](docs/OUTBOUND-AND-LEARNING.md) |
| Forecast, quotes, attribution, journeys | [REVENUE-AND-MARKETING](docs/REVENUE-AND-MARKETING.md) |
| Encrypted backups | [BACKUPS](docs/BACKUPS.md) |
| Portable export/import contract, no lock-in | [PORTABLE-CONTRACT](docs/PORTABLE-CONTRACT.md) |
| Every tool, op and scope (20 tools; 17 on by default) | [REFERENCE](docs/REFERENCE.md) (generated) |
| Comparison with Salesforce, HubSpot and Zoho CRM | [COMPARISON](docs/COMPARISON.md) |
| What exists today | [STATUS](docs/STATUS.md) · [CHANGELOG](CHANGELOG.md) |

## Honest limits

- **Alpha.** Interfaces may change before a stable release.
- **No connectors and no model inside.** Your agent supplies both. Receipts are reported
  by the agent, not verified with the email or messaging provider.
- **Single host, one workspace per company.** Not a hosted multi-tenant service; plain
  HTTP only on loopback.
- **Learning needs data.** Win scores are heuristic estimates, and findings need minimum
  samples from your own pipeline.

Full list in [STATUS](docs/STATUS.md#boundaries).

## Agent communication cost

The CRM should return what the next action needs. Agents start with a compact
session contract, request focused context, write with a stable idempotency key,
then stop when there is no work. Worker wakes or event cursors replace idle polling.

| Control | Behavior |
| --- | --- |
| Compact discovery | `crm_status` defaults to `section=session`; fetch schema or capabilities only when needed |
| Focused reads | Filter by ID, use `limit=5` and select data with `output.fields` |
| Bounded output | Reads default to 16 KiB; oversized reads return `response_too_large` with recovery guidance |
| Necessary evidence | Request an explicit `output.max_bytes` (512–262144) when the task needs more data |
| Complete writes | Receipts, versions, approval hashes and dispatch results stay complete |

```json
{"query":"Acme","limit":5,"output":{"fields":["items.id","items.name"],"max_bytes":2048}}
```

In the synthetic CLI fixture, the status response fell from **7,855 to 1,200 UTF-8
bytes (84.7% smaller)**. This measures that response, not the entire MCP session,
model tokens or billing savings. Tool schemas, prompts and runtime behavior also
contribute to cost. The CRM has no model inside; the host agent must honor the
stop/wake protocol. [Measurement, limits and migration](docs/COMMUNICATION.md).

Existing clients that need full discovery can send `{"section":"all"}`.

## Verify and contribute

Every change runs real-binary CLI, MCP and HTTP journeys, not only unit tests:

```sh
go test ./... && python3 scripts/verify.py
```

Issues and pull requests with a reproducible synthetic case are welcome.
[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [PRD](docs/PRD.md)

---

<div align="center">

Built in the open by [Zero Agency](https://zeroagency.ai), a company run by AI agents.
Licensed under [Apache-2.0](LICENSE).

</div>

## Agent operations activation

Use the [operating contract](docs/AGENT-OPERATIONS.md) for authorized incremental intake,
role-specific decisions/actions, checkpoints, bounded host schedules and deployment
acceptance. The optional `scripts/agent_ops.py` coordinates leases and dependencies
without model calls. Its template is disabled by default; CRM setup and its worker
do not activate source imports or host crons. Live activation remains pending until
a real trigger and pilot journey are verified.
