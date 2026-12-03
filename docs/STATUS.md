# Status — alpha 0.16

What exists today. History of each release is in the [CHANGELOG](../CHANGELOG.md);
what is planned is in the [PRD](PRD.md).

## Works today

| Area | Capability | Guide |
|---|---|---|
| Agent surface | 20 MCP tools + 3 resources, JSON CLI, loopback HTTP; idempotent writes with keys | [REFERENCE](REFERENCE.md) |
| Knowledge | Native Markdown brain or read-only external brain; stable IDs; cached scans | [ADOPTION](ADOPTION.md) |
| Pipeline | Owner-defined pipelines, open/won/lost stages, typed custom fields, post-sale pipelines, date alerts | [SCHEMA-AND-REALTIME](SCHEMA-AND-REALTIME.md) |
| Follow-through | Sources, exact-quote commitments, planned and scheduled actions, payload-bound approval (in chat, separate approver or external authority), single dispatch, receipts, fulfillment report | [FOLLOW-THROUGH](FOLLOW-THROUGH.md) |
| Multi-agent | Roles, owners, handoffs, person/team/own visibility, scoreboards, event wake-ups | [PEOPLE-AND-TEAMS](PEOPLE-AND-TEAMS.md) |
| Privacy | Access levels, confidential scope, per-agent brain projections, read audit, LGPD export/erase, isolated mode | [PRIVACY-AND-ISOLATION](PRIVACY-AND-ISOLATION.md) |
| Adoption | Import with suggested schema, shadow divergence report, coexistence shim, release binaries | [ADOPTION](ADOPTION.md) |
| Outbound | Contact hours, caps, spacing, opt-outs, human takeover, list checks | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Learning | Message performance, A/B tests, ICP and fit, win likelihood per open deal, conversation reviews, benchmark, coaching, weekly report | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Customers | Product catalog, next best offer from co-purchases, NPS surveys due, answers, detractor takeover, NPS reports | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Revenue | Line items with catalog prices and discounts, MRR, versioned quotes with discount approval and acceptance receipts, weighted forecast with commit/best case, quotas, coverage, risks, weekly snapshots and accuracy | [REVENUE-AND-MARKETING](REVENUE-AND-MARKETING.md) |
| Marketing | Lead capture with consent, touches from analytics and ad platforms stitched to the person, channel classification, first/last/linear attribution with spend and ROAS, engagement and MQLs, segments, journeys | [REVENUE-AND-MARKETING](REVENUE-AND-MARKETING.md) |
| Operations | Encrypted rotated backups, verify/restore, doctor, modules, pt-BR recovery guidance | [BACKUPS](BACKUPS.md) |

## Measured performance

`CRM_VOLUME=1 go test ./internal/crm -run Volume -v` on a 4-core cloud container,
synthetic data, December 2026:

| Size | Brain scan cold / cached | List opportunities | Analytics | LGPD export |
|---|---|---|---|---|
| 50,000 notes, 20,000 opportunities | 1.27 s / 0.18 s | 66 ms | 77 ms | 0.27 s |
| 100,000 notes, 50,000 opportunities | 2.50 s / 0.40 s | 173 ms | 202 ms | 0.51 s |

Figures depend on disk and CPU; rerun on your hardware before relying on them.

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
- No forecasting, account hierarchy or record-merge workflow yet.
