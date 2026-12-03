# Responsible outbound and learning

Alpha 0.13 makes the CRM the learning brain of the agents without adding any
connector. Agents find leads with Apollo, Clay or anything else, send through their
own channels and record what happened; the CRM enforces contact rules and computes
what works, with sample sizes and 95% intervals.

## Responsible contact (`config.json` → `contact`)

```json
"contact": {"timezone": "America/Sao_Paulo", "start_hour": 9, "end_hour": 18,
            "weekdays": [1,2,3,4,5], "daily_per_agent": 50,
            "min_hours_per_contact": 72, "max_per_contact_week": 2,
            "exempt_replied_within_hours": 48}
```

Permanent opt-out/takeover protections apply to every plan and dispatch, including
meetings. Time windows and caps are checked for immediate plans and again at
`dispatch`. Scheduling future work defers time-dependent checks until dispatch, in the recipient's time zone
(`plan.recipient_timezone` or `contact.timezone`). A refusal returns `contact_rule`
with the reason: schedule the action instead of retrying. Spacing rules do not apply
while a recipient is in an active reply thread (`exempt_replied_within_hours`).

Always on, even without `contact`:

- **Opt-out** — `crm_contacts op=optout` or a response of kind `optout`. Blocks every
  agent and channel, cancels pending actions to that recipient. Emails and phones are
  normalized before matching; a suppression hash is stored instead of the address.
  Separate addresses for the same person are not automatically linked. Reasons and
  source references are stored too: keep personal details out of reason text.
- **Human takeover** — `crm_contacts op=takeover {opportunity_id, person}`. No agent
  may plan or send on that opportunity until `release: true`.

## Before outbound: list check

`crm_contacts op=check_list` with up to 500 rows (`email`, `phone`, `handle`,
`company`, `ref`) returns per row: `opted_out`, `customer` (a won deal),
`open_opportunity` (with its owner when visible to you), `recently_contacted` (30
days) or `ok`. Contact only `ok` rows; hand open opportunities to their owner.

## Learning what converts (`crm_learning`)

1. **Tag every message** in `plan.tags`: `hook`, `cta`, `personalization`, `segment`,
   `sequence`. Tags never change the message or its approval hash.
2. **Record responses**: `op=record_response {action_id, kind}` with `reply`,
   `positive`, `meeting`, `negative`, `optout` or `bounce` (a meeting implies a
   positive reply). Link the message as a source when you have it.
3. **Message performance**: `op=messages` groups sends by tag, channel, weekday and
   hour. Groups need `learning.min_sample` sends (default 30); `leading`/`lagging`
   only when the 95% interval does not overlap the rest.
4. **A/B tests**: `op=experiment` defines 2–4 variants and a metric; `op=assign` gives
   each recipient a random, sticky variant chosen by the CRM (the agent cannot pick);
   plan with the returned tags. `op=experiments` reports per variant with p-values
   (pairwise Bonferroni-corrected); a winner must outperform every alternative. It reports `winner`, `no_difference` or `collecting`;
   `op=decide` closes it.
5. **Ideal customer profile**: set `learning.icp_attributes` (opportunity field keys or
   entity metadata, e.g. `segment`, `size`, `region`, `role`). `op=icp` compares win
   rates of closed deals per value: `icp`, `anti_icp`, lift, and `search_hints` to turn
   into Apollo or Clay filters. `op=fit` scores a lead 0–100 (50 = average) with the
   reasons. Protected characteristics (race, religion, health, gender, age and
   similar) are refused as ICP attributes.
6. **Conversations**: after a meeting, WhatsApp thread or email exchange is recorded
   as a source, `op=review` stores the agent's rubric scores (0–2 per criterion:
   pain, decision maker, budget/priority, objections, value in their words, dated next
   step — configurable in `learning.rubric`), each above 0 backed by an exact quote.
   The CRM adds deterministic metrics (turns, questions, talk share when
   `learning.our_speakers` is set, next-step phrases). `op=benchmark` compares won and
   lost deals per criterion; `op=coach {source_id}` lists the gaps that most separate
   won from lost deals, with a suggestion for the next contact.
7. **Weekly**: `op=weekly` — reply and meeting rates vs the previous week, what to keep
   and stop doing, experiment results, ICP and anti-ICP, conversation drivers. Use it
   to propose playbook changes, one variable at a time.

Everything respects visibility: agents learn only from opportunities they can see.
All findings are associations within your data, not causes. Reviews judge the
conversation, never the person. Recording calls needs the participants' consent.

Module: `learning` (and `outbound` for `crm_contacts`) can be turned off in `modules`.
Scopes: `contacts:read|write`, `learning:read|write`; role presets include them.
