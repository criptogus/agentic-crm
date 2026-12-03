# Implementation status — alpha 0.1

Implemented: native Markdown brain; read-only configurable Markdown provider;
source IDs and SHA-256 revisions; isolated malformed-note diagnostics; no symlink
traversal; people/organizations; SQLite opportunities with optimistic concurrency;
next action/date; immutable local drafts; local API, CLI, responsive browser UI;
JSON export; synthetic contract tests; one-command verification and CI.

This is phase 1 of the PRD, not the complete MVP. Not implemented: MCP server,
Grok hosted-runtime installation, external writer, task-store adapter, FTS index,
background scheduling, email/WhatsApp sender, payload approvals, automated LLM
extraction, restore/import, authentication for remote access, multiuser permissions.
No external actions or automatic task synchronization are enabled.

Markdown IDs fall back to namespace+path when absent. Renames without stable IDs
require manual reconciliation; no automatic identity merge. Full scans run on
request; 1 MiB per note limit. No performance claim for large vaults. External
notes are not persisted in SQLite. Native create is supported; editing notes is
currently via a local editor. Do not expose this owner-local service to networks.

Next increment: source-scoped task references, MCP tools backed by the same domain
validation, incremental index, then approval/execution state machine with crash
and ambiguous-send tests. Use docs/PRD.md as product direction, not release claims.
