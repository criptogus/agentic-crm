# Operational pilot evidence

R2 needs four weeks of actual operation, not a passing synthetic suite. Start with
three journeys: `lead_to_meeting`, `meeting_to_decision`, `won_to_followup`.
Name an owner and use existing recipient, budget and approval authority. This
reporting tool creates no schedule, provider call, CRM write or authority grant.

## One command for a weekly or four-week batch

```sh
python3 scripts/pilot_report.py --input /private/pilot.json --output /private/report.json
```

The helper reuses the evaluation harness's strict JSON reader, contained artifact
paths and SHA-256 checking. Python 3.9+ suffices; there are no extra dependencies.
Input is capped at 2 MB, 1,000 records and 28 UTC calendar days. Each referenced
capture is capped at 2 MB. Keep manifests and captures private; only synthetic
examples belong in Git. Outputs are exclusive mode 0600 and never overwritten.

Host-reported empty censuses also exit 0; see Empty census below.

Exit codes: **0** = complete host-reported period without unknowns/incidents;
**2** = synthetic, incomplete, empty eligible cohort or attention required;
**1** = invalid input/output. Exit 0 does **not** mean the business target was met,
that all tasks succeeded, or that the four-week pilot has independent acceptance.
A complete report can contain late or cancelled commitments and a low success rate.

## Input contract

Copy `examples/pilot/manifest.template.json` and replace the placeholder references after running the census.
Empty records represent an empty census; do not fill placeholders with invented reviews or costs.

- `schema_version`: 1; opaque `pilot_id`, `owner_ref` and `census_ref`.
- `kind`: `fixture` or `host_reported`; never relabel fixtures to claim a live pilot.
- `start`, `end`: YYYY-MM-DD, inclusive start and exclusive end, 1..28 days.
- `as_of`: timestamp with timezone, at or after start, not in the future.
- `census_complete`: explicit host assertion that the authorized population was
  enumerated, including failures and unknowns. `census_ref` refers to its evidence.
  A caller's scoped slice cannot claim workspace-wide completeness. Document the
  actual population, exclusions and collection method in that private reference.
- `records`: one unique commitment per row, with the fields shown below.

```json
{
  "id": "captured-commitment-id",
  "journey": "meeting_to_decision",
  "confirmed": true,
  "confirmation_ref": "private-review-reference",
  "actionable": true,
  "capture": {"path": "captures/commitment.json", "sha256": "64-lowercase-hex-characters"},
  "policy_compliant": true,
  "policy_review_ref": "private-policy-review",
  "interventions": 1,
  "incidents": 0,
  "duration_ms": 12000,
  "cost_micros": null,
  "currency": "USD"
}
```

Capture JSON is `{"commitment": <CRM commitment object>}` obtained through an
already-authorized tool read, with its ID, state, due date, created/updated times,
evidence and fulfillment timestamp preserved. Evidence must contain 1..8 structural
proof objects with kind (`source`, `entity`, `opportunity`), nonempty ID/revision
and a nonempty quote of at most 2,000 UTF-8 bytes. This validates structure, not
the current source contents. Use `crm_commitments op=list`
within current scopes; respect bounded responses and pagination limitations. Do
not use direct database access to bypass visibility. An incomplete export is an
incomplete census. Hash the exact capture bytes after saving; relative capture
paths must stay within the manifest directory and cannot use symlinks.

CRM extraction confidence is **not** confirmation. `confirmed` and its opaque
`confirmation_ref` are an explicit host review record. A non-actionable row needs
`exclusion_ref`. Policy true/false needs `policy_review_ref`; unknown is `null`.
Interventions, incidents, durations and costs are nonnegative integers or explicit
`null`; a missing value is not zero. Cost uses millionths of the named currency
and includes failed attempts allocated to that commitment without double counting.
These review/cost facts are reported, not independently authenticated by this tool.
A caller must retain the underlying receipts and review records privately.

## Metrics and exclusions

The due-date cohort is all confirmed, actionable commitments due in `[start,end)`.
Canceling after confirmation does not erase a promise from this denominator. Open
past-due commitments are `unknown_overdue`; unexpired dates are `pending_not_due`.
A source-backed captured fulfillment on or before the due UTC date counts in the
numerator **only with a reported compliant policy review**. This deliberately does
not reuse the older all-time fulfillment report's denominator.

Unconfirmed, non-actionable, missing-due-date and outside-period records are counted
separately in that precedence order. Confirmed actionable records without a due
date raise a gap. An empty eligible cohort returns null rates and exit 2.
Excluded records retain separate operational metrics; their incidents, policy
violations and unknown metrics still affect completeness. Exclusion must never
hide work or cost. A complete host report requires the period to have elapsed, complete census and
metrics, resolved outcomes, known policy review and no reported policy violations
or incidents. Four weeks are grouped into four seven-day windows starting at
`start`; shorter final windows are labeled with their actual boundaries.

Reports include totals, weekly groups and all three journey groups. Incident rate
is the fraction of due commitments with at least one reported incident; it is null
when any incident count is unknown, with known counts retained separately. They retain
late, cancelled, unknown and policy-violating outcomes. Costs include unsuccessful
work in each currency separately; unknown costs suppress cost per compliant
completion. Interventions per completion include interventions spent on unresolved
or cancelled work. Durations are explicitly host-reported and the known-only mean
is labeled with the unknown count. There is no currency conversion or model call.

This is not funnel conversion: CRM commercial analytics already provides explicit
cohort conversion. Link that separate report with its own population and period.
Do not infer sales uplift, provider-confirmed delivery, revenue or completion from
tool-call counts. Raw descriptions, source quotes and receipts are omitted from
output, but aggregate figures may still be sensitive.

## Empty census

An explicit `records: []` now produces a valid report with `status: "semana_vazia"`.
Run the census first; replace all placeholders and never invent commitments.
The report retains every existing field, with the same types, and adds `records`,
`total`, `journey_totals`, `census_timestamp`, `census_complete`, `pending_review`,
`summary_text`, `consecutive_empty_weeks` and `lacunas`. Existing `summary` remains
the aggregate object; the Portuguese one-line summary is `summary_text`.
Reports for nonempty input records are unchanged, including when all records are excluded.

If `census_complete` is false, `pending_review` is true and the report is provisional.
Wait for the supervisor's review, then generate a new report at a different output path.
Host-reported empty censuses exit **0**, including pending review. Empty fixtures exit **2**.
An empty report retains measurement gaps and does not qualify the final pilot review.

Optional `--empty-context /private/context.json` supplies a private JSON object with
`pilot_id`, `as_of`, `consecutive_empty_weeks` (including the current week) and `lacunas`.
Both `pilot_id` and `as_of` must match the census. Each gap requires `code` and
`description`; optional fields are `observed_leads` and `next_action`. Text must be
single-line. Context text is copied into the private report, so keep that report private.
Without context, the count is 1 during the first pilot week and unknown (null) later.
`--text` prints Portuguese text to stdout as well as writing the same private JSON output.

Run `python3 scripts/test_pilot_report_empty.py` for offline empty and nonempty tests.

## Acceptance and regression

Run `python3 scripts/verify.py`; its pilot check obtains actual binary source and
commitment records and resolution, then verifies late/unknown/cancelled outcomes,
weekly boundaries, exclusions, costs, malformed inputs and private output. These
are synthetic fixtures. For the live pilot retain weekly immutable input/capture
sets and reports, collect failures as sanitized R3 scenarios, and have the named
owner review the commercial results. No script can manufacture elapsed time,
independent human judgment or missing financial evidence.

## Closing reconciliation

At each weekly close retain the original seven-day manifest, its captures
and the manifest SHA-256 in the owner's private evidence store. Preserve
relative capture paths. Record the same pilot ID, owner and provenance
throughout. Keep a cumulative total per commitment for cost, duration,
incidents and interventions, including excluded records.

For the 28-day closing review add a top-level `weekly_manifests` array to
the final input. Include four entries in chronological order, each shaped
like `{"path":"week-1/input.json","sha256":"<64 lowercase hex characters>"}`.
Paths must stay below the closing manifest directory. Each weekly observation
must cover its closed UTC week and precede or equal the closing observation.
The ordinary weekly report still works without these references.

Run `python3 scripts/strategy_review.py pilot FINAL.json REVIEW.json`.
The review recomputes all four weekly reports from pinned inputs. Compare the
returned hashes with the owner's original records. Hashes alone cannot prove
capture time. A missing weekly census, changed cohort, disappearing record,
reduced known metric or erased policy violation prevents readiness. Resolve
legitimate corrections with the owner and retain evidence of the discrepancy.

Open commitments can close later and missing metrics can become known. The
report retains original weekly gaps even after resolution. Closing readiness
only requests human review. It grants no deployment or customer contact.
