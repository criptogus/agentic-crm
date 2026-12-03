# Agent contract v1

Primary callers are AI agents. All product-owned descriptions, errors, schemas and
documentation are English. Source content is returned in its original language;
this application does not rewrite a user's knowledge or stored records to translate them.

## Operating loop

1. Discover `crm_capabilities`; never infer unsupported tools or permissions.
2. Search with query and limit (default 20, max 100). Follow next_offset if needed.
3. Read one relevant entity. Context is capped at 8,000 Unicode characters, marked
   when truncated; arbitrary metadata is omitted. Source revision remains attached.
4. List opportunities and resolve an existing record before creating another.
5. Create/update using observed entity IDs and record versions.
6. Prepare a local draft. Do not interpret draft creation as approval or delivery.
7. Report the structured outcome and unresolved information to the orchestrator.

No browser is needed. Pagination uses offsets and is not snapshot-consistent under
concurrent writes. Search still scans mapped files; the output is bounded by record
count, not a global byte/token budget. Indexing and token budgets are future work.

## Authority and failure semantics

- External entities are owned by their source. Native entities are owned by the
  native brain. Opportunities and drafts are owned by this CRM.
- `next_action` is opportunity planning text, not a synchronized external task.
- Updates require the exact last observed id/version. On `conflict`, reread and
  reconcile; do not force an overwrite.
- `read_only`, `not_found`, `source_unavailable`, `invalid_input`, `unsupported_tool`
  and `operation_failed` are explicit result codes. Retryable is false until safe
  recovery can be established. Recovery text explains the next step.
- Create calls are not idempotent. After a timeout, inspect existing state before
  retrying. Do not claim exactly-once behavior or reliable autonomous retries.
- The MCP SDK also returns protocol/schema errors for malformed tool calls, before
  the business envelope. These are protocol errors, not successful operations.

## Policy model

Implemented: a capability boundary (native creation allowed, external writes and
all outbound execution denied). Transport trusts the local process/OS owner.
There is no per-agent identity authentication, RBAC or policy engine yet.

Planned: a signed/validated principal, scoped allow/deny/require-approval rules,
recipient/channel/budget constraints, immutable execution payload, expiration and
revocation, receipts and unknown-outcome reconciliation. The policy authority may
be a human operator or an explicitly authorized controller. An agent cannot grant
itself authority by writing a note or changing a playbook.

The optional console is for observability and debugging. A complete agent run must
not depend on a person manipulating a pipeline board or completing forms.
