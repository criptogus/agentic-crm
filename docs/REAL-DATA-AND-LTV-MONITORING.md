# Pinned financial sources and frozen LTV monitoring

This increment supports any product or service. The source remains read-only;
GitHub authentication belongs to the host (`gh`), not the CRM binary. Private
manifests, source records, reports, financial payloads and tokens stay outside the
public repository. A Git commit proves provenance, not financial completeness.

## Explicit source adapter

Run `python3 scripts/economics_source.py --manifest /private/source.json
--output /private/new-report.json`. The manifest uses schema version 1, a
`repository` in owner/name format, an immutable 40-character commit `revision`, and
a nonempty `documents` list. No moving branch, repository scan or source write.
`--local-root /private/brain` reads the pinned Git objects from an existing clone.

Each document names an explicit relative `path` and one mode:

- `audit_markdown`: `required_fields` inventories frontmatter field names. Even if
  all names exist, the result is `data_gaps`: field presence cannot prove values,
  payments, margin, first-ever acquisition or independent control totals.
- `evidence_json`: an optional RFC 6901 `pointer` selects an object containing
  exactly `cac` or `ltv`, with the contracts in
  [reconciliation and forecasts](RECONCILIATION-AND-LTV-FORECAST.md). The exporter
  must explicitly assert the required completeness flags. Unknowns are never zero.
  The adapter assigns opaque source references and the pinned revision, prepares
  retry-stable commands and leaves authoritative validation to the CRM.

Add `--apply --binary /path/crm --workspace /private/crm --token-file
/private/finance.token` to import through the normal scoped CLI. The token file
must have mode 0600. A Markdown audit or missing completeness declaration prevents
all imports in that batch. An invalid structured import can leave earlier valid
imports committed: the report records successful receipts and `incomplete_import`.
Resume with the identical manifest and a new report path; immutable source IDs and
command keys prevent duplicates. This is an explicit financial importer, not a
Markdown-to-payment inference engine or provider-confirmed reconciliation.

Outputs use exclusive creation and mode 0600; existing files and symlinks fail
before imports. Exit 0 means a nonempty batch prepared/imported, 2 means data gaps,
1 means a source/configuration/CRM failure or incomplete import. `prepared` is not
`validated` or `imported`. The private report includes commands for review and
receipts for actual imports. Never publish it without deliberate sanitization.

Example (synthetic source; replace the commit with a real immutable revision):

```json
{
  "schema_version": 1,
  "repository": "example/brain",
  "revision": "0123456789012345678901234567890123456789",
  "documents": [{"path": "Finance/closed-period.json", "mode": "evidence_json", "pointer": "/crm"}]
}
```

Opportunity amounts, accepted quotes, operational mirrors and account balances
are not sufficient CAC/LTV evidence. Required additions commonly include a
complete first-ever customer census, acquisition cost allocations by category,
payments/refunds/delivery costs and fixed-horizon contribution, including zero,
negative and censored outcomes. A host adapter should derive these from its actual
source of record with explicit currency and independent controls.

## Monitor later cohorts without retraining

Call `crm_reports` through CLI, MCP or HTTP:

```json
{"kind":"ltv_monitor","evidence_id":"<baseline import>","evaluation_evidence_id":"<later import>"}
```

Both imports must describe the same population, currency and horizon; evaluation
must have a later observation cutoff. The baseline must pass its original
training/calibration/holdout gates. Its coefficients, training-mean comparator,
interval width and feature support remain frozen. New labels never refit the model.
Only acquisitions on or after the baseline observation cutoff are eligible;
overlap is counted and excluded. Out-of-support customers are excluded and counted
before censoring; `censored_customers` counts in-support immature customers. The
three counts sum to eligible customers. The source exporter is responsible for
stable first-acquisition dates and disjoint customers; aggregate records cannot
independently verify identity or prevent fabricated/relabelled histories.

Reports include model/evidence IDs, sample counts, MAE versus frozen training mean,
interval coverage, descriptive Wilson lower bound, relative bias and data ages.
Quality requires 20 mature in-support outcomes, MAE no worse than baseline,
coverage >= 0.9, coverage lower bound >= 0.7 and relative bias <= 0.1. More than 20%
outside feature support alerts on shift; model/evaluation age above 90 days alerts
on staleness. `within_gates` means these descriptive checks pass for this import,
not permission to deploy or a guarantee for future customers. Bounds assume
independent outcomes; repeated checks are not a sequential significance test.

A cohort acquired before baseline import is `retrospective`. Acquisitions strictly
after the import timestamp are `post_registration_cohorts`; date-only acquisitions
on registration day remain retrospective. Mixed populations are labelled. Neither
label proves predictions were actually served in production. No automatic model
activation, retraining, outreach or spend occurs. A host can save reports privately
and invoke the operation from its existing approved routine.

The full-workspace financial permissions, module gates, projection exclusions,
response budgets and read auditing match other economics reports.
