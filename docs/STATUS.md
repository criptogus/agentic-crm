# Status — alpha 0.17

What exists today. History of each release is in the [CHANGELOG](../CHANGELOG.md);
what is planned is in the [PRD](PRD.md).

## Works today

| Area | Capability | Guide |
|---|---|---|
| Agent surface | 20 MCP tools + 3 resources, JSON CLI, loopback HTTP; idempotent writes with keys | [REFERENCE](REFERENCE.md) |
| Connectors | None inside by design — agent runtimes (Composio etc.) ingest transcripts and write via tools; pipeline guide | [CONNECTORS](CONNECTORS.md) |
| Knowledge | Native Markdown brain or read-only external brain; stable IDs; cached scans | [ADOPTION](ADOPTION.md) |
| Pipeline | Owner-defined pipelines, open/won/lost stages, typed custom fields, post-sale pipelines, date alerts | [SCHEMA-AND-REALTIME](SCHEMA-AND-REALTIME.md) |
| Follow-through | Sources, exact-quote commitments, planned and scheduled actions, payload-bound approval (in chat, separate approver or external authority), single dispatch, receipts, fulfillment report | [FOLLOW-THROUGH](FOLLOW-THROUGH.md) |
| Sales loop | First-class call records over transcripts (participants, outcome, summary) joined to commitments and conversation reviews; versioned sales/SDR/outbound playbooks with evidence refs and explicit activation; proposal documents rendered from approved quotes with payload-bound approval and send/answer receipts | [SALES-LOOP](SALES-LOOP.md) |
| Multi-agent | Roles, owners, handoffs, person/team/own visibility, scoreboards, event wake-ups | [PEOPLE-AND-TEAMS](PEOPLE-AND-TEAMS.md) |
| Privacy | Access levels, confidential scope, per-agent brain projections, read audit, LGPD export/erase, isolated mode | [PRIVACY-AND-ISOLATION](PRIVACY-AND-ISOLATION.md) |
| Adoption | Import with suggested schema, shadow divergence report, coexistence shim, release binaries | [ADOPTION](ADOPTION.md) |
| Outbound | Contact hours, caps, spacing, opt-outs, human takeover, list checks | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Learning | Message performance, A/B tests, ICP and fit, win likelihood per open deal with out-of-sample backtest calibration, conversation reviews with coaching follow-through tracking, benchmark, weekly report | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Customers | Product catalog, next best offer from co-purchases, NPS surveys due, answers, detractor takeover, NPS reports | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Revenue | Line items with catalog prices and discounts, MRR, versioned quotes with discount approval and acceptance receipts, weighted forecast with commit/best case, quotas, coverage, risks, weekly snapshots and accuracy | [REVENUE-AND-MARKETING](REVENUE-AND-MARKETING.md) |
| Agent evals | Labeled synthetic transcript cases (`examples/evals/`) replayable against the extraction contract | [examples/evals](../examples/evals/README.md) |
| Marketing | Lead capture with consent, touches from analytics and ad platforms stitched to the person, channel classification, first/last/linear attribution with spend and ROAS, engagement and MQLs, segments, journeys | [REVENUE-AND-MARKETING](REVENUE-AND-MARKETING.md) |
| Operations | Encrypted rotated backups, verify/restore, doctor, modules, pt-BR recovery guidance | [BACKUPS](BACKUPS.md) |

## Measured performance

`CRM_VOLUME=1 go test ./internal/crm -run Volume -v` validates actual fixture
counts before reporting timings. On the review machine (December 2026), 50,000
synthetic notes and 20,000 opportunities measured 1.87 s cold scan, 120 ms cached
scan and 151 ms identifier-based subject export. Cache accounting was 50.8 MiB;
the cache has a 128 MiB accounting budget (not a process RSS limit).

Figures depend on hardware and fixture contents. Rerun on the deployment host.

## Boundaries

- No connectors and no LLM client inside: the agent runtime supplies models and
  channels. Receipts are reported by the agent, not verified with the provider.
- External brains and external task snapshots are read-only (except `assign-ids` with
  explicit owner consent).
- One workspace per company. Visibility and projections are organizational
  boundaries for authenticated agents, not encryption; use isolated mode to keep
  agents away from the files.
- Not a hosted multi-tenant service; plain HTTP only on loopback.
- Learning findings are associations within your own data and need minimum samples.
- Win scores are heuristic estimates, not calibrated forecasts. No account hierarchy
  or record-merge workflow yet.
