---
name: review-crm
description: Audit and fix a batch of Agentic CRM pull requests, preserving stacked dependencies and validating exact commits with E2E and CI.
---
# Review CRM deliveries

Use when the owner requests PR audits or corrections. This skill does not grant
merge authority or install a background monitor.

1. Run `python3 scripts/pr_readiness.py --repo OWNER/REPO` (repeat `--pr N` to select
   a batch). Read its aggregate report. Exit 1 means CI is pending/failing; exit 2
   means discovery failed or the batch is empty. Passing CI is not review approval.
2. Read repository instructions and each PR's spec. Pin its head and base; process
   stacked PRs in dependency order. Use isolated worktrees, preserving unrelated work.
3. Review requirements and standards separately. Prioritize authorization, privacy,
   idempotency, source authority, honest outcomes and economic controls. Verify each
   finding; model-generated findings alone are not proof.
4. Fix on the corresponding branch. Add meaningful regressions and real-binary
   CLI/MCP/HTTP journeys using synthetic fixtures. Extend existing scripts and the
   verify-crm skill rather than creating a second validation framework.
5. Run `python3 scripts/verify.py`. Inspect every failure. Propagate parent fixes to
   stacked branches, resolve conflicts deliberately and rerun their affected suites.
6. Commit and push authorized fixes; confirm CI against the exact published head
   with the readiness helper. If the head changed, review the additional changes.
   Report tested commits, residual findings and limitations. Merge only when authorized.

Never use private brain data as fixtures, send real messages for tests, or equate
local protocol tests with validation of GrokBot's deployed environment.
