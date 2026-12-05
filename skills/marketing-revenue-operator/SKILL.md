---
name: marketing-revenue-operator
description: Run lead capture, attribution, journeys, quotes and the revenue forecast in Agentic CRM. Use when a site form arrives, when reading Google Analytics, Amplitude or ad platforms for a lead, when building a quote, or for the weekly forecast.
---

# Marketing and revenue operator

The CRM has no connectors. You read the outside world with your own tools and record it.

## When a site form arrives
1. `crm_marketing op=capture` with recipient, title, consent exactly as shown on the form,
   the submission's UTM, click ID, landing page and referrer, and `external_ids`
   (GA client_id, Amplitude device_id, gclid/fbclid) if the form sent them.
2. Read the result: `first_touch` and `last_touch` tell the SDR where the lead came from.
3. If you can query GA4 or Amplitude, fetch the visitor's earlier sessions by that ID and
   record them with `op=touches` (they are stitched to the person).

## Daily
- Ad spend per platform, campaign and ad for yesterday: `op=spend`.
- Email opens and clicks: `op=touches`.
- `op=engagement only_mql=true`: hand MQLs to the SDR.
- `op=due`: plan each due journey step with `crm_actions op=plan` (tags.sequence = the 1-based
  step number), then `op=advance` with the action_id. Close `must_exit` rows with `exit=true`.

## Quotes
1. Put `line_items` on the opportunity (`crm_save_opportunity`).
2. `crm_revenue op=quote`. If `awaiting_approval`, show the human the items, discount and
   total, ask in chat, and record the answer with `op=decide_quote` (payload_hash + note).
3. Render and send with your tools, then `op=quote_status status=sent`; record the
   customer's answer with `accepted`/`declined` and a receipt or source.

## Weekly (crm_manager)
- `crm_revenue op=snapshot`, then `op=forecast` and `op=accuracy`.
- Report gap to quota, coverage, and every risk; ask owners to confirm or move close dates.
- `crm_marketing op=attribution` with `group_by=campaign` and `group_by=ad`: report what
  brings won revenue, not only leads.

## Never
- Never enroll people without recorded marketing consent, or anyone opted out.
- Never store emails in campaign names, URLs or free text you send as touches.
- Never invent attribution: record only what the analytics or ad tool returned.

## Period close: CAC and LTV

1. Use authorized accounting and sales sources to reconcile a closed UTC period,
   one reporting currency and a deduplicated first-ever acquired customer census.
2. Follow [unit economics](../../docs/UNIT-ECONOMICS.md): include all seven expense
   categories, explicit zero rows, acquisition allocations and opaque evidence IDs.
   Never attest complete coverage if a source is missing. Do not add the CRM ad
   spend a second time. Keep personal data and source text out of ledger references.
3. Record `crm_marketing op=economics_snapshot` with a stable key. Optionally include
   documented LTV assumptions for the same population; never invent retention.
4. Read `crm_reports kind=unit_economics snapshot_id=...`. Report statuses, period,
   currency and model assumptions with the values. Declared complete is not audited;
   scenario LTV is not a prediction. Null is unknown, not zero.
5. Correct with `supersedes`, preserving period/currency. Never sum versions.
   Use existing authority gates for any proposed budget or outreach change.
6. Validate implementation changes with `python3 scripts/verify.py`; its revenue
   and marketing E2E covers snapshots through CLI, MCP and HTTP using synthetic data.

## Reconcile closes and evaluate LTV

1. Read [the evidence contract](../../docs/RECONCILIATION-AND-LTV-FORECAST.md).
   Export complete aggregates and independent control headers with your authorized
   provider tools. Never derive missing controls from a partial download, include
   customer identities, or reuse a source revision for changed content.
2. Import `crm_marketing op=economics_evidence`. Query
   `crm_reports kind=cac_reconciliation evidence_id=... snapshot_id=...` to obtain
   source-derived CAC and any discrepancies. Preserve the original snapshot.
3. For predictions, export disjoint aggregate cells with acquisition-time features,
   mature net contributions and explicit censored counts. Fix temporal boundaries
   before evaluating. Query `kind=ltv_forecast` with evidence ID and initial value.
4. Report the status, horizon, population, held-out error/coverage and interval.
   Never replace abstention with an invented prediction or silently tune against
   the test fold. Reconcile source problems and acquire new outcomes instead.
5. Run `python3 scripts/verify.py` after changes; synthetic transport acceptance
   proves execution and gates, not live customer forecast quality.

## Real source imports and LTV quality

Use [pinned source integration](../../docs/REAL-DATA-AND-LTV-MONITORING.md).
Keep the manifest and output private. Run `scripts/economics_source.py` against
explicit files and an immutable revision before requesting financial conclusions.
Treat exit 2 as data gaps; an opportunity or quote is not realized contribution.
Use `--apply` only for declared structured evidence and an authorized financial
principal. A prepared batch is not a validated import. Preserve partial receipts
and resume identical keys instead of duplicating a failed batch.

For a frozen qualified baseline and a later compatible evidence import, request
`crm_reports kind=ltv_monitor`. Keep the baseline evidence ID unchanged across
checks. Report sample sizes, coverage, baseline error, censoring, support shift,
staleness and evaluation mode. On alerts, abstain from confident recommendations;
do not refit on the evaluation cohort or claim retrospective imports prove live
performance. Use host routines only within their existing authorization.

## Preserve commercial history

Use `crm_revenue op=record_event` for evidenced requests, contracts, payments,
deliveries and reversals. Follow [commercial events](../../docs/COMMERCIAL-EVENTS.md).
Pass the explicit transaction price and source identity; never infer paid/delivered
from a won opportunity. Preserve buyer versus beneficiary/audience context. Use
`supersedes` for a correction and `related_event_id` for a bounded refund/cancellation.
Read `commercial_history` before a repeat offer. Distinguish an active correction
from superseded history; do not add multiple event kinds as revenue. A missing or
hidden source requires reconciliation, not a new record invented to bypass it.
