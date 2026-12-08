# Immutable commercial facts

Schema 17 adds `crm_revenue op=record_event` and `op=commercial_history` for any
product or service. Existing quote versions and the legacy product-history
projection remain available; they do not become payments or deliveries.

An event records `opportunity_id`, `expected_version`, `customer`, `product`,
`kind` (`requested`, `contracted`, `paid`, `delivered`, `cancelled`, `refunded`),
positive integer `quantity`, explicit `unit_price_minor` (zero is allowed),
`currency`, observed `occurred_at`, opaque `source_ref` and `external_ref`, and
1–4 exact source quotes in `evidence`. Optional `beneficiary` and `audience_ref`
separate the purchasing customer from the recipient/cohort. Buying contacts are
snapshotted from the opportunity. No domain-specific product field is required.

The event stores the configured product metadata at recording time and the
explicit transaction price; it does not infer the original sale price from the
current catalog. A changed catalog cannot rewrite previous events. Historical
catalog versions can be represented by owner-managed product attributes; the
core does not reconstruct unavailable historical metadata.

Only an existing visible opportunity/customer and known catalog product can
create an original fact. Sources must link to that opportunity or customer,
contain the exact quote and use the latest locally ingested source revision.
Later imports of the same external source conservatively invalidate dependent
facts until reconciled; local ingestion order is not proof of provider ordering.
All claims remain agent-reported: provenance checks do not prove a quote's
commercial interpretation, authenticate a payment provider, execute a contract,
collect funds or authorize outreach.

Source namespace plus external event reference is immutable and unique. The same
payload under a new command key returns the original event; changed payloads
conflict. Every retry rechecks current source and historical snapshot identity access before cached
results can be returned. Retrying an obsolete corrected event returns a conflict;
read the current history instead of recovering an outdated cached fact. The caller needs revenue read/write, source read, brain
read and opportunity read permissions. Current ownership, brain projections and
source visibility apply at write and read time.

## Corrections and reversals

- `supersedes` appends a correction to an original fact with the same event kind,
  opportunity, purchaser, product, currency, beneficiary and audience. Its original
  offering snapshot is retained. One direct correction is allowed per event;
  subsequent corrections reference the latest correction. A fresh correction may
  reconcile stale source evidence; the superseded historical evidence must still
  exist, match its quote and remain visible, but need not be the latest revision. Events with existing
  reversals cannot be corrected underneath those reversals.
- `cancelled` requires `related_event_id` referencing a `contracted` event;
  `refunded` references `paid`. Purchaser, offering, currency, beneficiary and
  audience must match. Reversal time must follow the original. Cumulative reversal
  quantities and amounts cannot exceed the original. Reverse the current corrected
  event, never an obsolete version. A retired catalog entry remains reversible.
- Reversal corrections are deliberately rejected. Reconcile a mistaken refund
  with a separate evidenced payment/fact; never rewrite a financial record.

`commercial_history` requires `customer` and returns newest event time first with
an ID tie-break, up to 200 visible events and explicit `truncated`. Originals carry
`superseded_by` when the correction is visible. Hidden, erased, revoked or stale
sources suppress dependent facts and correction/reversal chains. Never sum
requested, contracted, paid and delivered amounts as independent revenue. This
increment is an evidence ledger, not a complete accounting or entitlement system.

Owner subject export/erasure includes these records and command evidence. Privacy
erasure is authoritative even though ordinary commercial writes are append-only.
External second brains remain read-only. No automatic backfill interprets a won
opportunity as a signed, paid or delivered contract.
