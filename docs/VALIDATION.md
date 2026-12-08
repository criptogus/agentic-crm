# Alpha validation

Validated on macOS arm64 with Go 1.27.1. `scripts/verify.py` runs race-enabled
unit/contract tests, go vet, native build, synthetic second-brain/alternate schemas,
native initialization, an expected empty-scan failure and Linux amd64 cross-build.
Actual aggregate report is local at artifacts/verify.json (not committed).

Rendered browser checks: native person creation, linked opportunity, amount edit,
stage movement and draft persistence. Checked 1440/768/360 px layouts, no horizontal
overflow at 1440/360, keyboard Enter/Tab/Escape and dialog focus return on cancel.
Fixed hidden stats appearing on other views. No full accessibility audit performed.

Real local Markdown integration was checked read-only with private config and
private diagnostic report outside this repository. Counts and paths are omitted
from public artifacts. This did not validate hosted GrokBot or external writes.

Semantic scope review used Jev on a short synthetic implementation summary only;
no vault content was sent. Advisory findings do not replace tests or runtime checks.


## Agent-first revision

New coverage: headless entity → search → opportunity → update → draft journey;
MCP initialize/list/call with structured results; conflict, invalid pagination,
external read-only rejection and unknown-reference rejection. Browser-free operation
is the primary acceptance surface. The PRD and product-owned console are English;
external records retain their original language. See current verification output
for actual results rather than treating this document as a test receipt.

Agent-first revision actual result: 9 verification checks passed locally, including
real stdio process initialize/list/call and a CLI-created entity/opportunity/draft.
English pipeline, drafts and provider diagnostics were inspected in the rendered
console. No hosted GrokBot session or outbound action was executed.

## Reliable command revision

Actual local result: all 9 verification checks passed, including scoped CLI and
real stdio MCP calls. Tests cover concurrent duplicate commands across SQLite
connections, restart replay, changed payload rejection, stale updates, rollback
after injected audit failure, v1 migration, future-version rejection, denied and
approval-required scopes, token rejection and removed legacy HTTP routes.

Jev 1.14.0 reviewed a minimal code/documentation bundle: support probabilities
0.74 for atomic retry claims, 1.00 for documented limits and 0.97 for identity
claims (4,026 input / 123 output tokens). This was advisory; transactional tests
and transport inspection establish the implemented behavior. The local report
retains full distributions and evidence. No private brain data was included.
Native file idempotency, full audit coverage and live GrokBot remain unvalidated.

## Task and scheduler revision

Actual local result: all 10 aggregate checks passed. The HTTP/CLI scheduler suite
reported 26 passing scenarios across native and external JSON task modes; the
separate real stdio MCP journey also scheduled, claimed and finished a draft job.
Coverage includes due times, concurrent authenticated workers, hard process restart,
expired/stale lease fencing, one-draft creation, command replay, bounded retries,
canonical completion, snapshot freshness/regression, malformed-source preservation,
permission revocation and no implicit native task fallback. Race-enabled Go tests
add transactional rollback after an injected audit failure and deterministic
lease/backoff checks. The final artifact is artifacts/verify.json, excluded from Git.

Jev 1.14.0 reviewed minimal task/scheduler source: support probabilities 1.00 for
canonical-task authority preservation, 1.00 for lease ownership checks, and 0.96
for the limitation that snapshot reads are not atomic with remote task changes.
Usage: 4,808 input / 125 output tokens. Full distributions and evidence remain in
local artifacts. This review is advisory; no private task or vault content was sent.

No outbound delivery, live ops_store adapter, hosted GrokBot polling loop or
external task write was exercised. All mutable E2E data was synthetic and isolated.

## GrokBot handoff, intelligence and activation revision

Actual local result: all 11 aggregate checks passed. The scheduler suite reports
26 E2E scenarios; the bootstrap/worker/intelligence suite reports 15 more, including
a real running worker and the exact generated MCP configuration. Separate real
stdio smoke tests and race-enabled unit/contract tests also pass. The suites cover
private-token setup, native and connected activation, active playbooks, automatic
drafts, restarts, persistent budgets, exact citation validation, source-scope
rechecks, currency-separated analytics and denied calls. Intelligence assessments
in tests are synthetic host outputs; no live GrokBot inference is claimed.

Jev 1.14.0 reviewed minimal implementation/documentation evidence. It supported
worker activation, clear host-model boundaries and absence of a false live-host
claim with 1.00 probability each (6,495 input / 123 output tokens). Advisory
results, evidence and complete distributions remain in local artifacts. No
private vault or customer content was supplied to that review.

## PR 1 review hardening

Review reproduced failures for completed handoff replay and dispatch after approval
expiry before applying fixes. The expanded follow-through E2E uses fresh CLI
processes for handoff replay, rejects revoked scopes and unsafe agent paths,
validates a manager's full scheduled-job lifecycle, and confirms that dispatch
replays authorize reconciliation only. Isolated SQLite fixtures move approval
deadlines into the past to test first-attempt/retry expiry without waiting hours.
No real connector or recipient is used. Actual local verification: 12 checks passed.
