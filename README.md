# Agentic CRM

**A CRM that AI agents operate, and that proves what was promised got done.**
One Go binary + SQLite, self-hosted, Apache-2.0, alpha `0.16`. Works with any MCP
client: GrokBot, Claude Code, Codex and others ([adapters](adapters/README.md)).

- **Follow-through with proof** — promises from meetings become commitments backed by
  exact quotes; messages need approval of the exact text, are sent once, and close
  with a receipt (or an honest *unknown*).
- **Many agents, many people** — roles, opportunity owners, handoffs, own/team/all
  visibility, per-agent slices of the brain, read audit and LGPD requests.
- **Outbound that learns** — contact rules, opt-outs and human takeover enforced at
  send time; list checks, A/B tests, ideal customer profile and conversation coaching.
- **Know where to focus** — chance of winning each open deal, next best offer for
  existing customers and NPS with automatic human follow-up for detractors.
- **Revenue and marketing** — line items, quotes with discount approval, weighted
  forecast with commit, quotas and accuracy; lead capture with consent, where each lead
  came from (channel, campaign, ad) from your analytics, ROAS, MQL scoring and journeys.
- **No connectors inside.** Your agent reads meetings and sends messages with its own
  tools; the CRM keeps state, evidence and rules.

## Install

Download a [release](https://github.com/criptogus/agentic-crm/releases) for your
system (check `SHA256SUMS`) or build with Go 1.27+: `go build -o bin/crm ./cmd/crm`.

## Three commands

```sh
crm setup --workspace ~/crm --agents leads:lead_gen,sdr:sdr:Ana:sales,closer:sales:Ana:sales,ops:crm_manager:Gus
crm doctor --workspace ~/crm          # brain, identities, modules and policy health
crm call --workspace ~/crm --token-file ~/crm/tokens/ops.token --tool crm_status < /dev/null
```

A fresh native brain is empty: `doctor` reports this and exits nonzero until you
create the first entity or connect an existing brain.

`setup` creates the workspace, one token file and MCP config per agent
(`tokens/<agent>.mcp.json`), and starts the worker. Register that config in your agent
runtime and call `crm_status` first. Setup already starts the worker; do not launch a
second copy. If you used `setup --no-worker` or have stopped the existing worker,
start it with `crm work --workspace ~/crm --token-file ~/crm/tokens/worker.token`.

## Starting permissions

| Need | Role preset | Can |
|---|---|---|
| Read only | A principal without a role, with explicit read scopes | Grant only needed scopes, such as `brain:read`, `opportunities:read`, `health:read` and `analytics:read`; there is no wildcard scope |
| Find leads | `lead_gen` | Read core context and create/update entities, opportunities, sources and contact rules; no analytics reports or sending |
| Write | `sdr`, `sales` | Opportunities, sources, commitments, plan and send actions, learning |
| Manage | `crm_manager` | Reassign, approve, audit and manage backups; cannot dispatch |
| Approve only | `approver` | Read actions, opportunities and commitments, and approve; cannot reassign, audit or manage backups |

Finer control (scopes, person/team visibility, brain projections) lives in
`policy.json` — see [people and teams](docs/PEOPLE-AND-TEAMS.md) and
[privacy](docs/PRIVACY-AND-ISOLATION.md).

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

## Agent templates

Use the [skill kit](skills/README.md), [company playbook templates](playbooks/README.md),
[workflow patterns](playbooks/WORKFLOWS.md) and [guardrail scenarios](playbooks/GUARDRAIL-SCENARIOS.md)
to tailor qualification, follow-through, analytics and handoffs to your agents.

## Verify and contribute

```sh
go test ./... && python3 scripts/verify.py
```

[Security](SECURITY.md) · [Contributing](CONTRIBUTING.md) · [PRD](docs/PRD.md)
