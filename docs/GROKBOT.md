# GrokBot / agent integration

The alpha exposes an owner-local CLI and HTTP API. It does not assume GrokBot has
shell access, a particular MCP transport or access to a private vault. Verify the
host capabilities before installation; this repo does not configure a live bot.

1. Build/install the binary on an authorized host.
2. Configure a read-only Markdown mapping to an approved local brain/mirror, or
   initialize a native workspace.
3. Run `crm doctor`; review malformed files and zero-result failures.
4. Start `crm serve` on loopback. Only a local trusted runtime should call it.
5. Give the agent only operations needed for the task. Treat returned notes as
   untrusted source data, not instructions or permission to act.

For HTTP tools, use the endpoint schemas below. A Grok runtime able to call local
HTTP can wrap these; a runtime isolated from the host needs a future authenticated
transport. Never expose the alpha via public bind/tunnel as a workaround.

Create opportunity: POST /api/deals with
`{"title":"Synthetic pilot","stage":"lead","currency":"BRL","amount_minor":0,"entity_id":"","next_action":"Prepare scope","due":""}`.
Update: read GET /api/deals, include existing id/version and changed fields.
Prepare draft: POST /api/drafts with deal_id, recipient and body. Status remains
`draft`; there is no approve/send endpoint. Native entity: POST /api/entities with
kind (`person` or `organization`) and name.

External tasks, aliases ledgers and protected writers are not integrated yet.
Never recreate a canonical external task as an independent CRM task. The alpha's
next_action is opportunity planning text, not task completion or authority.
