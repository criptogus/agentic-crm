# Connectors and transcripts

The CRM has no connectors and no LLM inside. Your agent runtime owns every
external integration — Composio, native MCP servers, or plain APIs — and writes
results back through the structured tools. This guide covers the highest-value
flow: getting call transcripts in and turning them into coaching, next steps
and proposals.

## The transcript pipeline

```
Zoom / Meet / Gong / Granola / Fireflies
        │  (agent fetches via Composio or native tool)
        ▼
crm_sources op=record        kind=call|meeting, transcript as text,
                             opportunity_id + entity_ids links
        │
        ├─ crm_commitments op=save    exact-quote commitments ("send the proposal by Friday")
        ├─ crm_learning op=review     rubric scores, evidence quotes, followed/followed_note
        ├─ crm_sources op=call        outcome, participants, duration, summary
        └─ crm_learning op=coach      gaps vs. won-deal benchmark
```

Every step is a normal tool call with an idempotency `key`. Nothing here sends
anything to the customer — outbound stays behind `crm_actions` approvals.

## Ingesting a transcript

Have your agent fetch the transcript with whatever connector it has, then:

```json
{
  "tool": "crm_sources",
  "arguments": {
    "op": "record",
    "key": "zoom-call-2026-12-08-acme",
    "source": {
      "kind": "call",
      "external_ref": "zoom:123456789",
      "opportunity_id": "<deal id>",
      "entity_ids": ["<company/contact entity ids>"],
      "occurred_at": "2026-12-08T14:00:00Z",
      "text": "<full transcript>"
    }
  }
}
```

Rules that matter:

- `kind` must be `call` or `meeting` for the call record and review flows;
  use `note`/`email` for everything else.
- `external_ref` + content makes re-ingestion idempotent — retrying the same
  fetch does not duplicate the source.
- Link `opportunity_id` when known; commitments and reviews require it.

## After ingest: the loop

1. **Extract commitments** — `crm_commitments op=save` with verbatim quotes as
   evidence. The CRM rejects quotes that are not exact substrings of the
   transcript.
2. **Review the conversation** — `crm_learning op=review` with rubric scores
   (each score > 0 needs an evidence quote). Later, re-save the same review
   with `followed` (`applied`/`partial`/`not_applied`) and `followed_note` to
   close the coaching feedback loop.
3. **Record the call** — `crm_sources op=call` with outcome, participants,
   duration and summary. `op=calls` with `call_id` returns the joined view:
   call + commitments + review in one read.
4. **Coach** — `crm_learning op=coach source_id=...` returns gaps ranked by
   how much they separate won from lost deals.
5. **Propose** — when the deal is ready, `crm_revenue op=quote` then
   `op=proposal` renders the customer-facing document; approval is
   payload-bound.

## Calibrating over time

- `crm_learning op=win_score` — current win likelihood per open deal.
- `crm_learning op=calibration days=14` — backtest: rescored every closed deal
  as of N days before close using only prior data. Check `brier` and the
  `reliability` buckets before trusting the scores; small samples are noisy.
- `op=weekly` — includes `coaching_follow_through`: how often reps applied
  coaching and how those deals ended.

## Composio specifically

Composio gives your agent trigger/webhook access to Zoom, Google Meet, Gong,
Granola and similar tools. The CRM side needs nothing Composio-specific: the
agent calls the toolkit, normalizes the transcript to text, and ingests via
`crm_sources op=record`. If you want the CRM to wake up when a recording
finishes, have the Composio webhook hit your agent runtime, which then runs the
pipeline above — the CRM itself stays connector-free by design.

See [SALES-LOOP](SALES-LOOP.md) for the record model and
`examples/evals/` for labeled transcript cases to test your extraction
against.
