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
