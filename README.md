<div align="center">

# Agentic CRM

### The open-source CRM your AI agents run, with proof that every promise was kept.

Sales, SDR, lead generation and CRM manager agents share one self-hosted CRM.
They work the pipeline through MCP. You approve what goes out. Every commitment
is tracked from the exact words in the meeting to the receipt that proves it was done.

[![Verify](https://github.com/criptogus/agentic-crm/actions/workflows/verify.yml/badge.svg)](https://github.com/criptogus/agentic-crm/actions/workflows/verify.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)
![MCP](https://img.shields.io/badge/MCP-20%20tools-111111)
![Status](https://img.shields.io/badge/status-alpha%200.16-orange)

[Quickstart](#quickstart) · [How it works](#how-it-works) · [Features](#what-your-agents-get) · [Guides](#guides) · [Product overview (PDF)](https://zeroagency.ai/files/agentic-crm-overview.pdf) · [Project page](https://zeroagency.ai/products/agentic-crm)

</div>

---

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
| Outbound messages | Sent by whoever has access | Approved against a hash of the exact text, sent once |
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

- **Follow-through with proof.** Promises from meetings become commitments backed by
  exact quotes. Messages need approval of the exact text, are sent once, and close with a
  receipt or an honest *unknown*.
- **Many agents, many people.** Roles, opportunity owners, handoffs, own/team/all
  visibility, per-agent slices of the knowledge base, read audit and LGPD/GDPR requests.
- **Context in one call.** Opportunity, contacts, recent meetings and messages, open
  promises and timeline before the agent acts.
- **Outbound that learns.** Contact hours, caps, opt-outs and human takeover enforced at
  send time; list checks, A/B tests, ideal customer profile and conversation coaching.
- **Know where to focus.** Chance of winning each open deal, next best offer for existing
  customers, and NPS with automatic human follow-up for detractors.
- **Revenue and marketing.** Line items, quotes with discount approval, weighted forecast
  with commit, quotas and accuracy; lead capture with consent, attribution to channel,
  campaign and ad from your analytics, ROAS, MQL scoring and journeys.
- **Wakes up only when needed.** A worker with no model inside watches for due actions and
  signals, and wakes your agent with a digest instead of burning tokens on idle polling.
- **Your data, your backups.** Encrypted snapshots to your own Dropbox, OneDrive or Google
  Drive folder, with verified restore.

## How it works

```mermaid
flowchart LR
    subgraph Runtime["Your agent runtime: GrokBot, Claude Code, Codex..."]
        A1[Lead gen agent]
        A2[SDR agent]
        A3[Sales agent]
        A4[CRM manager agent]
        C[(Email, WhatsApp,<br/>calendar, analytics)]
    end
    subgraph CRM["Agentic CRM: one Go binary"]
        T[20 MCP tools<br/>JSON CLI, local HTTP]
        P{{Policy: roles, scopes,<br/>visibility, approvals}}
        D[(SQLite +<br/>Markdown brain)]
        W[Worker: schedules,<br/>signals, wake-ups, backups]
    end
    H((You))
    A1 & A2 & A3 & A4 -- MCP --> T
    T --> P --> D
    W -- wake digest --> A4
    A3 -- asks you to approve the exact message --> H
    A3 -- sends with its own tools --> C
```

The CRM keeps state, evidence and rules. Your agent brings the model and the connectors:
it reads meetings, sends messages with its own tools, and reports the outcome back.

**Every promise follows the same path:**

```
meeting or message → commitment (exact quote) → planned action → your approval
→ single dispatch → receipt (delivered · failed · unknown) → fulfillment report
```

A retry never opens a second send. An *unknown* outcome blocks blind resends until it is
reconciled. External approval authorities are checked again at send time.

## Quickstart

### Option 1: let your agent install it

Paste the [install-and-validate prompt](prompts/GROKBOT-INSTALL-AND-VALIDATE.md) into
GrokBot or any agent with a terminal and MCP. It builds, verifies, creates one identity
per role, registers the MCP server and reports back.

### Option 2: three commands

Build with Go 1.27+ (there is no tagged binary release yet):

```sh
git clone https://github.com/criptogus/agentic-crm.git && cd agentic-crm
go build -trimpath -o bin/crm ./cmd/crm
```

```sh
./bin/crm setup --workspace ~/crm --agents leads:lead_gen,sdr:sdr:Ana:sales,closer:sales:Ana:sales,ops:crm_manager:Gus
./bin/crm doctor --workspace ~/crm          # brain, identities, modules and policy health
./bin/crm call --workspace ~/crm --token-file ~/crm/tokens/ops.token --tool crm_status < /dev/null
```

`setup` creates the workspace, one private token file and MCP config per agent
(`tokens/<agent>.mcp.json`), and starts the worker. Register that config in your agent
runtime and call `crm_status` first. A fresh native brain is empty: `doctor` reports
this and exits nonzero until you create the first entity or connect an existing brain.

Setup already starts the worker; do not launch a second copy. If you used
`setup --no-worker` or stopped it, run
`crm work --workspace ~/crm --token-file ~/crm/tokens/worker.token`.

### Works with any MCP client

| Runtime | How |
|---|---|
| GrokBot | Primary integration: [GROKBOT.md](GROKBOT.md) · [operating skill](skills/grokbot/SKILL.md) |
| Claude Code | Project `.mcp.json` or `claude mcp add` · [adapter](adapters/README.md#claude-code) |
| Codex | `~/.codex/config.toml` · [adapter](adapters/README.md#codex) |
| Any other MCP client | Isolated mode with a token file · [adapter](adapters/README.md#isolated-mode-any-runtime) |

Already have a Markdown second brain, such as an Obsidian vault? Connect it read-only
with `--brain-config` instead of copying your notes. See [ADOPTION](docs/ADOPTION.md).

## Starting permissions

| Need | Role preset | Can |
|---|---|---|
| Read only | A principal without a role, with explicit read scopes | Grant only needed scopes, such as `brain:read`, `opportunities:read`, `health:read` and `analytics:read`; there is no wildcard scope |
| Find leads | `lead_gen` | Read core context and create/update entities, opportunities, sources and contact rules; no analytics reports or sending |
| Write | `sdr`, `sales` | Opportunities, sources, commitments, plan and send actions, learning |
| Manage | `crm_manager` | Reassign, approve, audit and manage backups; cannot dispatch |
| Approve only | `approver` | Read actions, opportunities and commitments, and approve; cannot reassign, audit or manage backups |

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
| Follow-through, approvals, receipts | [FOLLOW-THROUGH](docs/FOLLOW-THROUGH.md) |
| Pipelines, fields, real-time events, history | [SCHEMA-AND-REALTIME](docs/SCHEMA-AND-REALTIME.md) |
| People, teams, visibility | [PEOPLE-AND-TEAMS](docs/PEOPLE-AND-TEAMS.md) |
| Privacy, LGPD, isolated mode | [PRIVACY-AND-ISOLATION](docs/PRIVACY-AND-ISOLATION.md) |
| Import, shadow mode, coexistence | [ADOPTION](docs/ADOPTION.md) |
| Outbound rules and learning | [OUTBOUND-AND-LEARNING](docs/OUTBOUND-AND-LEARNING.md) |
| Forecast, quotes, attribution, journeys | [REVENUE-AND-MARKETING](docs/REVENUE-AND-MARKETING.md) |
| Encrypted backups | [BACKUPS](docs/BACKUPS.md) |
| Every tool, op and scope | [REFERENCE](docs/REFERENCE.md) (generated) |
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
