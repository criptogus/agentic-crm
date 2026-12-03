---
name: outbound-operator
description: Run prospecting and outbound with Agentic CRM as the learning brain while using your own tools (Apollo, Clay, LinkedIn, WhatsApp, email) for data and delivery. Use for list building, first-touch sequences, follow-ups, A/B tests and the weekly review.
---
# Outbound operator

The CRM has no connectors. You find people and send messages with your own tools; the
CRM tells you who not to contact, when you may send, what has worked and records
everything. Read the active PLAYBOOK, GUARDRAILS and VOICE first (playbook-author).

## 1. Who to target
1. `crm_learning op=icp`. If `icp` is empty, the sample is too small: follow the
   playbook's ideal customer and say so in your report.
2. Turn `search_hints` into filters in Apollo, Clay or your data source. Never filter
   on protected characteristics.
3. Enrich each company or person with your tools and store attributes the CRM learns
   from as opportunity fields or entity metadata (the keys in
   `learning.icp_attributes`), with the source noted.

## 2. Before any outreach
1. `crm_contacts op=check_list` with the whole list (500 rows per call).
2. Keep only `ok`. `open_opportunity` → tell the owner agent. `customer` → never
   prospect. `opted_out` → remove for good.
3. `crm_learning op=fit` on what remains; start with the highest scores.

## 3. Writing and sending
1. If an experiment is running for this segment: `crm_learning op=assign` per
   recipient and write the assigned variant. Never pick the variant yourself.
2. `crm_actions op=plan` with `tags` (hook, cta, personalization, segment, sequence)
   and `recipient_timezone` when known.
3. `dispatch`. On `contact_rule`, schedule with `scheduled_for` inside the allowed
   window; do not retry in a loop. On `opted_out` or `human_takeover`, stop.
4. Send exactly the approved text with your connector; `outcome` with the provider
   receipt.

## 4. After sending
1. When someone answers, record the message as a source and
   `crm_learning op=record_response` (`reply`, `positive`, `meeting`, `negative`,
   `optout`, `bounce`). Any request to stop is `optout`, in any wording or language.
2. When a person takes the conversation over, `crm_contacts op=takeover`; release only
   when they hand it back.
3. After meetings and real conversations: `crm_learning op=review` with exact quotes,
   then `op=coach` and use the top gap in your next contact.

## 5. Customers you already have
1. Prioritize your book with `crm_learning op=win_score`: work the highest scores first
   and read their reasons; for low scores, fix the negative signals (overdue promises,
   stalled stages) before pushing.
2. `op=nps_due` daily: send the survey through your channel, record answers with
   `op=record_nps`. A detractor goes to a human; never sell to them until released.
3. `op=offers`: offer only `ready` items without `blocked`, starting with promoters, and
   say why the product fits using the customer's own history.

## 6. Weekly
`crm_learning op=weekly`. Report in plain language: rates vs last week, what to keep
and stop, experiment decisions (`op=decide` when `winner` or `no_difference`), ICP
changes. Propose at most one playbook change per week with its evidence. Never present
a finding below the minimum sample, and say "associated with", not "causes".
