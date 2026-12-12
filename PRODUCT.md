<div align="center">

# Agentic CRM

### Your agents run the pipeline. Your context budget stays focused on the work.

A self-hosted, open-source CRM for AI sales teams, with evidence-backed follow-through,
owner-controlled approvals and bounded communication over MCP, CLI and HTTP.

[![Version](https://img.shields.io/badge/release-v0.27.0-00796B)](https://github.com/criptogus/agentic-crm/releases/latest)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Read budget](https://img.shields.io/badge/default%20read%20budget-16%20KiB-111111)](docs/COMMUNICATION.md)

[Download latest release](https://github.com/criptogus/agentic-crm/releases/latest) ·
[Install](#start-with-your-agent) · [Communication protocol](docs/COMMUNICATION.md) ·
[Source and guides](README.md) · [Commercial overview (PDF)](https://github.com/criptogus/agentic-crm/releases/download/v0.22.0/agentic-crm-overview.pdf)

</div>

---

## Make each CRM call earn its place in the context

An agent should receive the facts needed for its next decision. Loading every
schema, record and transcript at startup consumes context before useful work begins.
Repeatedly polling an empty queue adds calls without advancing a task.

Agentic CRM starts with a compact session, serves selected fields and bounds read
responses. Agents work one item, keep the receipt, and stop until the next wake.

| Available in v0.27.0 | What it does |
| --- | --- |
| Sales loop records | Calls linked to sources, versioned playbooks, exact-payload proposal approval and recorded coaching follow-through |
| Safe partial updates | Change selected opportunity fields with version checks, preserving omitted data |
| Scoped MCP discovery | Advertise tools relevant to the current identity and enabled modules |
| Historical evidence | Import prior actions without send authority; reconcile unknowns with version checks and supporting evidence |
| Compact session discovery | Returns identity, tool names, approval policy and operating rules; detailed schemas are requested when needed |
| Focused reads | Select data with `output.fields`, IDs, filters and small pages |
| Enforced read budgets | Defaults to 16 KiB of compact JSON; oversized reads return a clear error instead of flooding context |
| Explicit evidence retrieval | Allows a deliberate byte override for necessary source evidence |
| Complete write receipts | Retains versions, approval hashes and dispatch results |
| Event-driven operation | A local worker runs without a model and can wake the host agent when attention is needed |

### A measured reduction, with a clear scope

| Synthetic CLI status response | UTF-8 bytes |
| --- | ---: |
| Full discovery | 7,855 |
| Compact session | 1,200 |
| Reduction for this response | **84.7%** |

This measures one status response. It is not an 84.7% reduction in total model
usage or cost. Model tokenizers, tool schemas, prompts and agent behavior also
contribute. [Reproduce the measurement](docs/COMMUNICATION.md#measurement-and-limits).

## One workflow for commercial agents

```mermaid
flowchart LR
    W[Worker wake or assigned task] --> S[Read compact session once]
    S --> C[Fetch focused context]
    C --> A[Act within owner policy]
    A --> R[Keep the receipt]
    R --> Q{More actionable work?}
    Q -->|Yes| C
    Q -->|No| I[Stop until next wake]
```

Every call should resolve an uncertainty, advance a state transition or produce a
necessary report. The protocol asks agents to report the outcome, blocker and next
action, rather than narrating every request.

## More than a smaller response

- **Pipeline and account context.** Opportunities, owners, next actions, account
  hierarchies, duplicate detection and explicit record merges.
- **Promises with evidence.** Commitments carry exact source quotes and close with
  a receipt or an honest unknown outcome.
- **Approval or autonomy.** The owner chooses approval mode or autonomous operation
  within contact rules; selected channels can still require approval.
- **Boundaries for many agents.** Individual identities, scopes, visibility,
  record exclusions and optional fail-closed read audit.
- **Your storage.** One Go binary, SQLite and native Markdown memory, with read-only
  adapters for an existing second brain and encrypted backups.

The host runtime supplies the model and external connectors. The CRM keeps state,
evidence and rules; it does not send messages through its own email connector.

## New in v0.22.0

Follow-ups close with evidence or a recorded archive reason. A scoped triage queue
tracks an owner, question and SLA without silently merging identities. One panel
combines pipeline, follow-ups and triage; unavailable sources never become fake zeros.
Opt-in deadline checks report missed host routines with stable alert IDs; the host
must schedule checks and deliver alerts. Missing brain storage stops business
operations and healthy worker heartbeats until the original source returns.

Generic relationship observations, catalog rules, commercial events, CAC and LTV
support any product or service. Recommendations remain evidence-based associations;
missing financial data stays unknown and uncalibrated scores are not probabilities.
Evaluation and pilot tools distinguish synthetic checks from real operational proof.

## Start with your agent

Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/v0.22.0/scripts/install.sh \
  | CRM_VERSION=v0.22.0 sh -s -- --workspace "$HOME/agentic-crm" --profile agent-full --mode approval --language en
```

The installer verifies the release checksum and runs setup. Register the generated
per-agent MCP configuration in your runtime. Keep `tokens/owner.token` with the
owner; it must never become an agent credential.

Windows: download the ZIP from the [release assets](https://github.com/criptogus/agentic-crm/releases/latest).
GrokBot: use the [install-and-validate prompt](prompts/GROKBOT-INSTALL-AND-VALIDATE.md).
Other MCP clients: see the [adapters](adapters/README.md).

### Ask for only the useful fields

Start with `crm_status` and `{}` once. Then issue a focused tool call:

```json
{
  "query": "Acme",
  "limit": 5,
  "output": {
    "fields": ["items.id", "items.name"],
    "max_bytes": 2048
  }
}
```

Use those IDs to read the relevant context and act. If a read exceeds its budget,
narrow the request; increase `output.max_bytes` only when the task needs the
additional evidence. Never repeat the unchanged oversized query.

## Fit and boundaries

Built for developers running agent teams, founders who want delegated commercial
operations, and agencies maintaining a separate workspace for each client.

This is an **early alpha**, deployed on a single host with one workspace per company.
Response budgets do not cap the host model's reasoning or billing and cannot force
an external runtime to stop polling. Entity text retains its existing content cap;
byte overrides do not remove that cap. Interfaces can change between alpha releases.

## Explore the product

| Next step | Link |
| --- | --- |
| Release changes and upgrade notes | [Latest release notes](https://github.com/criptogus/agentic-crm/releases/latest) |
| What is implemented today | [Status](docs/STATUS.md) |
| Communication contract and limits | [Communication](docs/COMMUNICATION.md) |
| Tool arguments and scopes | [Generated reference](docs/REFERENCE.md) |
| Human approval boundaries | [Approval modes](docs/APPROVAL-MODES.md) |
| Installation and operation | [GrokBot guide](GROKBOT.md) |
| License | [Apache 2.0](LICENSE) |

Existing installations: use the [v0.22.0 upgrade procedure](prompts/upgrade-v0.22.0-and-validate.md). Schema 19 requires a matching pre-upgrade database/config backup for rollback.
