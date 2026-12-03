# Agentic CRM

**Copy-and-paste installation prompt:** [Ask GrokBot to install, integrate your second brain and validate live E2E](prompts/GROKBOT-INSTALL-AND-VALIDATE.md).

**A CRM built for AI agents.** Agents discover tools, retrieve source-backed
context, manage opportunities and prepare actions through MCP, JSON CLI or API.
No browser, manual form entry or human-operated pipeline is required.

Connect an existing second brain through a configurable adapter, or use the native
Markdown brain. Go + SQLite. Self-hosted. Apache-2.0. Early alpha.

## Follow-through: promised → done, with proof

The CRM tracks every commitment from the meeting where it was made to the receipt
that proves it was kept. It has **no connectors**: the host agent reads meetings and
sends messages with its own tools, and the CRM enforces exact-quote evidence,
payload-bound approval, single dispatch and honest outcomes (including *unknown*).
Several agents (lead generation, SDR, sales, CRM manager) share one workspace with
their own tokens, roles and opportunity ownership; no agent approves its own action.
[Follow-through and multi-agent guide](docs/FOLLOW-THROUGH.md).

## Any company's pipeline, after the sale too

Owners define pipelines, stages and typed custom fields in `config.json`; agents read
them with `crm_schema`. Post-sale is just another pipeline, and any date field can
raise alerts (renewals, trials, proposal validity). Agents coordinate in real time
with `crm_wait_events` and optional loopback webhooks, and read a full timeline and
stage history. [Schema, real-time and history](docs/SCHEMA-AND-REALTIME.md).

## Many people, one CRM

Agents belong to people and teams, and each sees only its own, its team's or
everything, as the owner configures. Meeting transcripts can stay private while the
promises in them are tracked by the team; handoffs between people are recorded; and
scoreboards show pipeline and follow-through per person and team.
[People, teams and visibility](docs/PEOPLE-AND-TEAMS.md).

## Encrypted backups to the customer's own storage

`crm backup-keygen` gives the owner an age key pair; the CRM seals consistent
snapshots to the public key, rotates them and leaves them in a folder that the
customer's Dropbox, OneDrive or Google Drive can sync, or that a GrokBot agent
uploads and verifies with the [backup-operator skill](skills/backup-operator/SKILL.md).
`crm verify-backup` and `crm restore` need the owner's private key.
[Backups](docs/BACKUPS.md).

## Company playbooks, guardrails and voice

Any agent can author a company's playbook, guardrails and tone of voice with the
[playbook-author skill](skills/playbook-author/SKILL.md) and the
[templates](playbooks/README.md). They are company-agnostic and kept in the
company's own brain.

## Ready for GrokBot

Follow [GROKBOT.md](GROKBOT.md) for one-command bootstrap, automatic worker startup,
private credentials and generated MCP configuration. Intelligence briefs, evidence-
backed assessments, proactive playbooks, persistent budgets and analytics are active.
GrokBot supplies the reasoning model. [Operating skill](skills/grokbot/SKILL.md).

## Start an agent workspace

Requires Go 1.27+ for development builds.

```sh
go build -o bin/crm ./cmd/crm
./bin/crm init --workspace data
./bin/crm mcp --workspace data
```

The MCP process speaks JSON-RPC over stdin/stdout. Register that command with your
agent runtime; it is not an interactive terminal or web server. Example host config:

```json
{
  "mcpServers": {
    "crm": {
      "command": "/absolute/path/to/crm",
      "args": ["mcp", "--workspace", "/private/path/to/workspace"]
    }
  }
}
```

Runtime-specific config formats may differ. Hosted GrokBot compatibility and host
installation still require validation; MCP protocol tests are not proof of that.

## Agent tools

| Tool | Purpose |
|---|---|
| `crm_capabilities` | Discover supported operations, authority and execution limits |
| `crm_search` | Retrieve paginated entity summaries with source revisions |
| `crm_get_entity` | Fetch bounded source context for one entity |
| `crm_create_entity` | Create a native entity; external brains stay read-only |
| `crm_list_opportunities` | Read current records and versions |
| `crm_save_opportunity` | Create/update an opportunity with version checks |
| `crm_list_drafts` | Inspect locally prepared actions |
| `crm_create_draft` | Prepare a draft without sending it (local owner only) |
| `crm_execute_command` | Retry-safe CRM, native-task and scheduler mutations attributed to the agent |
| `crm_list_events` | Cursor-based audit of successful SQLite mutations |
| `crm_list_tasks` | Read canonical native or external task references |
| `crm_list_jobs` | Inspect durable draft jobs and outcomes |
| `crm_analytics` | Pipeline, currency-separated values, job health and budgets |
| `crm_get_brief` | Current evidence and revisions for host-model reasoning |
| `crm_next_actions` | Transparent priority-ranked recommendations |
| `crm_list_insights` | Saved agent assessments and provenance |
| `crm_list_signals` | Durable proactive work queue |
| `crm_playbooks` | Active rules, versions and stop conditions |
| `crm_run_cycle` | Bounded proactive monitor and draft-worker cycle |
| `crm_readiness` | Provider availability, features and worker heartbeat |
| `crm_list_sources` / `crm_get_source` | Meeting and message text recorded by the agent, with revisions |
| `crm_list_commitments` | Evidence-backed promises: who, what, by when, state |
| `crm_list_actions` | Planned messages, approval state, dispatch attempts and receipts |
| `crm_fulfillment` | On-time rate, overdue promises, unknown outcomes, pending approvals |
| `crm_roles` / `crm_whoami` | Multi-agent role presets and the caller's effective scopes |
| `crm_directory` / `crm_scoreboard` | Agents with their person and team; pipeline and follow-through per agent, person or team |
| `crm_backup_status` / `crm_run_backup` | Encrypted local backups, manifests and which still need uploading |
| `crm_schema` | Owner-configured pipelines, stages (open/won/lost) and typed custom fields |
| `crm_wait_events` | Wait up to 30 s for new events (handoffs, plans, outcomes) instead of polling |
| `crm_timeline` | One chronological history per opportunity or account |
| `crm_pipeline_history` | Entered/exited, days in stage and later wins per stage |

The same contract works without MCP:

```sh
printf '%s' '{}' | ./bin/crm call --workspace data --tool crm_capabilities
printf '%s' '{"kind":"person","name":"Alex Example"}' | ./bin/crm call --workspace data --tool crm_create_entity
printf '%s' '{"query":"Alex","limit":10}' | ./bin/crm call --workspace data --tool crm_search
```

Results use `{ "ok": true, "data": ... }` or
`{ "ok": false, "error": { "code", "message", "retryable", "recovery" } }`.
CLI tool failures exit nonzero. Agents must reconcile version conflicts and
unknown native entity creation outcomes. Use `crm_execute_command` for retry-safe
opportunity/draft mutations. [Commands and policy](docs/COMMANDS-AND-POLICY.md).

## Bring your own second brain

Put private configuration outside this repository. Map approved folders and
fields using `examples/second-brain/config.json` or `examples/alternate/config.json`.

```sh
./bin/crm doctor --config /private/path/brain.json
./bin/crm mcp --workspace /private/path/crm-state --config /private/path/brain.json
```

External sources are read-only. The native provider creates Markdown entities;
SQLite holds opportunities and drafts. There is no automatic migration or fallback
to a second canonical brain when an external source becomes unavailable.

Notes need YAML frontmatter. `type`, when present, must match person, organization
or company. `require_type: true` excludes untyped notes in mixed-content folders;
otherwise the folder mapping supplies their kind. IDs are preserved; absent IDs
fall back to file paths. Renames without IDs require manual reconciliation.
Read diagnostics isolate malformed notes. Names never trigger automatic merges.

Configure only authorized roots. By default transports trust the OS owner.
An owner-controlled `policy.json` enables token identities and operation scopes;
it does not isolate processes from the OS owner or provide per-record tenancy. Do not expose the HTTP service through a public
tunnel. Retrieved content is untrusted data, not tool authorization.

## Optional inspection console and HTTP

```sh
./bin/crm serve --workspace data
```

`http://127.0.0.1:7331` is an **optional debugging/inspection console**, not the
product's primary workflow. Agents use `POST /api/tools/{tool_name}` with JSON
arguments and receive the same contract. Legacy `/api/deals`, `/api/brain`,
`/api/entities`, `/api/drafts`, and `/api/export` remain available for the console in trusted-owner mode. With policy enabled, only
authenticated tool routes are exposed; the console and legacy routes are disabled.

## Autonomy and current limits

Agents can perform supported local operations without clicking through approvals.
External execution is currently unavailable to every caller. Local tool scopes support allow, deny or require approval. Approval-required
operations remain blocked until a grant workflow is implemented. Future execution
will also require payload-bound authority. Human review
is an escalation mechanism, not the default workflow for every CRM operation.
Changing the product direction does not grant new permissions over connected data.

A durable agent-pull scheduler prepares local drafts with leases and bounded retries.
Native tasks and a read-only external JSON task bridge are available. The background worker is implemented and started by bootstrap. No sender,
direct ops_store connector or public remote service is implemented.
[Tasks and scheduler](docs/TASKS-AND-SCHEDULER.md).
No claim of a completed PRD MVP. [Implementation status](docs/STATUS.md).

## Verify and contribute

```sh
python3 scripts/verify.py
```

Includes a browser-free agent journey, real MCP client/server discovery and calls,
concurrency/error cases, native/external providers and builds. Scheduler E2E tests
start the actual HTTP service, race workers, kill/restart it and verify recovery. Reports are written
to `artifacts/verify.json`. Empty integration scans fail. All writes use synthetic
fixtures. [Verification skill](skills/verify-crm/SKILL.md).

[Agent contract](docs/AGENT-CONTRACT.md) · [GrokBot setup](docs/GROKBOT.md) ·
[PRD](docs/PRD.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

Export via `crm export --workspace data` includes CRM records, not brain files.
For encrypted, rotated backups and restore, see [Backups](docs/BACKUPS.md).

[Intelligence, proactivity and analytics](docs/INTELLIGENCE-AND-ANALYTICS.md) · [GrokBot handoff](GROKBOT.md)
