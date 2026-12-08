---
name: verify-integration
description: Validate a reviewed external-brain import and canonical task adapter without duplicating records or modifying source notes.
---

Read `docs/INTEGRATION-VERIFICATION.md` and the source system's operating contract.
Use an authorized private workspace; never put real data, credentials, logs or
absolute deployment paths into the product repository.

1. Confirm the canonical source, stable identifiers and scope. Distinguish the
   actual authority from a stale copy or synthetic fixture. Back up before mutation.
2. Run doctor. Repair malformed YAML only through the source's supported writer,
   preserving original bytes, conflicting values and optimistic revision guards.
   No heuristic identity merge or automatic external-note rewrite.
3. Review `import-suggest` output: schema, stages, ownership, amounts/currency and
   source namespace. Unknown financial values remain unknown, not verified zeros.
4. Run `scripts/verify_integration.py` with explicit binary, workspace, reviewed
   plan and a new private output directory. Use `--apply` only within the user's
   import authorization. Inspect report and command logs on failure. Do not call
   an empty or divergent run successful, and never blindly restore after partial apply.
5. If needed, configure `scripts/task_bridge.py` against the actual canonical
   SQLite table and explicit state mapping. Never create a competing native store.
   Validate ID/revision stability, completion and failure behavior through real
   CRM calls. The bridge cannot prove evidence truth or source business freshness.
6. For code changes run `python3 scripts/verify.py`. Report tests, counts, excluded
   data, unchanged source hashes, backup location and deployment limitations.
   Synthetic E2E is not acceptance of a live GrokBot/Claude/Codex/Hermes deployment.

Reuse these scripts rather than copying instance-specific shell commands. No
scheduler, messaging authorization or production deployment is implied.
