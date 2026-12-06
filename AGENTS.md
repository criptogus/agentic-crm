# Agentic CRM

Read README.md and docs/STATUS.md before changing behavior. No private vault data,
absolute personal paths, credentials, logs or databases may enter Git.

Use `python3 scripts/verify.py` for changes. Fixtures belong in examples/ and must
be synthetic. External brains are read-only in alpha. Do not add a sender without
payload-bound authorization, idempotency/reconciliation and failure tests.

Keep domain behavior in internal/crm and transport/UI in internal/web. Do not
change external task authority or implement silent entity merges. Never describe
fixture tests as validation of a user's live GrokBot environment.

The primary users are AI agents, not human CRM operators. English is mandatory for
product-owned code-facing descriptions, examples and documentation. Owner-facing
surfaces (the owner console and agent recovery guidance) follow config.json
`language`: English by default, pt-BR as an option; tool names and error codes stay
English. Approval mode is the default; never let an agent role approve its own work.
Preserve the language/content of external sources. New core flows must be possible
through structured tools without browser interaction. The console is optional.
Authorization is explicit policy; do not assume every operation requires a human
click, and do not interpret agent-first as permission to bypass existing controls.

User requirement: continue validating end to end for every implementation increment.
Run the real-binary CLI/MCP/HTTP journeys through scripts/verify.py; unit tests alone
are insufficient. Use isolated synthetic fixtures, report actual outcomes and
keep runtime installation claims separate from protocol E2E evidence.

## Unbreakable operating rules

These rules bind every agent that operates or extends this CRM, in any
deployment. The full operating contract is in
[docs/AGENT-OPERATIONS.md](docs/AGENT-OPERATIONS.md); adoption guidance for a
new business is in [docs/ADOPTION.md](docs/ADOPTION.md).

1. Nothing is deleted without a per-item recorded reason; redundant records
   become superseded with a link to the canonical record, never disappear.
2. No identity merge on a similar name alone — only when email, phone or
   source content proves it is the same person or company, through the
   explicit audited merge.
3. No outbound send outside the owner-selected approval mode: in approval
   mode the owner approves the exact text; in autonomous mode agents send
   only within the configured contact rules, and `always_ask` channels still
   wait for the owner. An agent never approves its own work.
4. Message excerpts, phone numbers and conversation bodies stay out of
   canonical notes, digests and heartbeats — counts, dates and paths only.
5. No invented numbers: anything unverified is reported as unverified, with
   the reason. Unknown outcomes stay unknown until reconciled.
6. No silent failure: if the digest or heartbeat did not happen, the alert
   goes out the same day. A tool without a valid base fails with a clear
   error, never returns zeros as success.

Nothing specific to one deployment — its people, companies, agent names,
schedules or folder layout — belongs in this repository. Examples are
fictional or generic; instance configuration lives in the operator's private
workspace.
