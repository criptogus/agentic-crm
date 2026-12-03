# Revenue and marketing

Two optional modules (`revenue`, `marketing`, both on by default) close the gaps with
classic CRMs without adding connectors. The agent reads Google Analytics, Amplitude,
ad platforms, email tools and the site form with its own tools and records what it
found; the CRM keeps the numbers, the rules and the proof.

## Products on the opportunity (line items)

`crm_save_opportunity` accepts `line_items`:

```json
{"line_items": [{"product": "keynote", "quantity": 1, "discount_bps": 1000},
                {"product": "seat", "quantity": 25}],
 "close_date": "2027-02-15", "forecast_category": "commit"}
```

- The unit price defaults to the catalog price; `total_minor` is computed per item and
  `amount_minor` becomes the sum. `products` is derived from the items.
- A product priced in another currency than the opportunity is refused.
- Recurring products (`"recurring": true, "interval": "month" | "year"`) produce monthly
  recurring revenue (MRR) in quotes and in the forecast.

## Quotes

`crm_revenue`:

| op | What it does |
|---|---|
| `quote` | Freezes the current line items into a new version (older open versions are superseded). Above `revenue.max_discount_bps` (default 1500 = 15%) the quote waits for approval. |
| `decide_quote` | Records the human's decision for that exact version (`payload_hash` + `note`). With `execution.require_separate_approver` the creator cannot approve. |
| `quote_status` | `sent` (only approved and not expired), then `accepted` or `declined` with `receipt_ref` or `source_id` as proof, or `expired`. |
| `quotes` | Lists versions for an opportunity. |

The agent renders the quote (PDF, document, e-signature) with its own tools.

## Forecast

`crm_revenue op=forecast` (current month plus `months - 1`):

- Per month and currency: open count, pipeline, **weighted** (amount × win chance from
  `crm_learning op=win_score`), **best case** (best_case + commit), **commit**, won,
  quota, attainment, gap and pipeline coverage. Also per owner (`by_owner`).
- `unscheduled`: open opportunities with an amount and no `close_date`.
- `risks`: close date already passed, close date pushed two or more times, commit with a
  low chance, missing close date.
- `monthly_recurring_won_minor`: current MRR from won subscription items.

Quotas live in `config.json`:

```json
{"revenue": {"max_discount_bps": 1500, "quote_valid_days": 30,
  "quotas": [{"month": "2027-01", "currency": "BRL", "amount_minor": 50000000},
             {"owner": "closer", "month": "2027-01", "currency": "BRL", "amount_minor": 20000000}]}}
```

`op=snapshot` freezes the forecast once per ISO week (run it weekly, for example from
the crm_manager agent with all opportunity visibility). `op=accuracy` compares the first snapshot of each finished
month with what was actually won, so declared commits can be checked.

## Where each lead came from (attribution)

### What the CRM stores

- **Touches** (`crm_marketing op=touches`, up to 500 per call): kind (visit, page_view,
  pricing_view, form, demo_request, ad_click, email_open, email_click, event,
  content_download, reply, meeting), time, platform, source, medium, campaign, content,
  term, ad ID and name, click ID, landing page, referrer, page.
- Every touch gets a **channel** with the same rules for every source: paid_search,
  paid_social, display, organic_search, organic_social, email, referral, direct, other.
- People are keyed by a hash of the email or phone. Analytics identities (GA client_id,
  Amplitude device_id or user_id, gclid, fbclid) are stored only as hashes.
- URL query strings are stripped except `utm_*` and hashed click IDs, including in
  relative URLs. URL credentials and fragments are removed; malformed URLs are dropped.
  Never place personal data or secrets in URL paths, UTM values or other free-text fields.

### Capturing a lead from the site

When the site form arrives (webhook, inbox or form tool), the agent calls
`crm_marketing op=capture` with the recipient, title, consent, the attribution of the
submission and the analytics identities sent with the form:

```json
{"op": "capture", "key": "form-8841", "capture": {
  "recipient": "ana@acme.com", "title": "Acme — demo request", "currency": "BRL",
  "consent": {"marketing": true, "text": "I agree to receive emails from ..."},
  "external_ids": [{"platform": "ga4", "id": "1234567.89"}, {"platform": "google_ads", "id": "Cj0KCQ..."}],
  "touch": {"kind": "demo_request", "source": "google", "medium": "cpc", "campaign": "brand",
            "term": "agentic crm", "click_id": "Cj0KCQ...", "landing_page": "https://site/demo?utm_source=google"}}}
```

- Earlier anonymous touches with the same analytics ID are stitched to the person.
- The same person again joins the existing open opportunity instead of creating another.
- The result returns the first and last touch, so the SDR knows the context at once.

### Reading it

- `op=path opportunity_id=...`: every touch that led to the opportunity, first and last.
- `op=attribution model=first|last|linear group_by=channel|source|campaign|ad|landing_page`:
  leads, opportunities, won deals and credited revenue per group, with ad spend, cost per
  lead and ROAS when spend is recorded (`op=spend`, daily rows per platform, campaign and ad).

### Getting the data with connectors (the agent's side)

The CRM never calls these services. Typical agent routines (Composio or native connectors):

| Question | Where the agent reads it | What it records |
|---|---|---|
| How did the visitor arrive (ad, organic, direct, referral)? | GA4 Data API: `sessionSource`, `sessionMedium`, `sessionCampaignName`, `firstUserSource`, `landingPage`, dimension `clientId` (custom dimension) or BigQuery export | `touches` with `external_id {platform: "ga4"}` |
| Which ad and keyword? | Google Ads: click view by `gclid` → campaign, ad group, ad, keyword; Meta Ads: `ad_id` from `utm_content` or `fbclid`; LinkedIn: `li_fat_id` | `ad_id`, `ad_name`, `term`, `click_id` |
| What did they do on the site or app? | Amplitude: user lookup / event segmentation by `device_id` or `user_id`; initial UTM user properties (`initial_utm_source`...) and `initial_referrer` | `page_view`, `pricing_view`, `event` touches |
| How much did each campaign cost? | Google Ads, Meta, LinkedIn reporting APIs | `op=spend` rows per day |
| Did they open or click our emails? | Email platform events | `email_open`, `email_click` touches |

For the join to work, the **site form must send the identifiers**: hidden fields with
`utm_*`, `gclid`/`fbclid`, the GA `client_id` (from the `_ga` cookie or `gtag('get', ...,
'client_id')`) and the Amplitude `device_id`. GA4 does not expose people by email, so
without the `client_id` on the form only the submission's own UTM values are known.

Respect consent: only read analytics for visitors who accepted the analytics cookies,
and only enroll people with recorded marketing consent.

## Engagement and MQLs

`op=engagement` scores each person by touches with a half-life decay
(`marketing.half_life_days`, default 30). Default points: demo_request 40, meeting 30,
reply 25, form 20, content_download 15, event 15, pricing_view 10, email_click 5,
ad_click 3, visit/page_view 2, email_open 1 (override in `marketing.points`). At
`marketing.mql_threshold` (default 50) the lead is an MQL, ready for the SDR.

## Segments

`op=segment` saves a filter; `op=segment_run` lists matching opportunities: category,
pipeline, stage, owner, bought / not bought products, latest NPS category, first-touch
channel, minimum engagement, created within N days, marketing consent. Always check the
list with `crm_contacts op=check_list` before outreach.

## Journeys (nurturing)

`op=journey` defines steps (`wait_days`, `channel`, `purpose`). `op=enroll` requires
recorded marketing consent (unless `marketing.require_consent=false`), no opt-out and no
human takeover. `op=due` lists steps due now and enrollments that must exit (opt-out,
reply, opportunity won or lost). For each due step the agent plans the message with
`crm_actions op=plan` (tag `sequence` = the 1-based step number) — the normal approval, contact rules
and single dispatch apply — then calls `op=advance` with the `action_id`.

## Privacy

`crm subject-export` includes touches, consents and journey enrollments;
`crm subject-erase` deletes them.

### Historical aggregate access

Snapshots and accuracy require all opportunity visibility. Historical aggregates cannot
be safely filtered using current ownership after handoffs. Snapshot weights exclude
source-derived and NPS signals, so private evidence cannot enter shared historical
aggregates; live forecasts use the evidence visible to their caller. Monetary overflow
is rejected rather than wrapping or silently truncating.

Journey due steps and advancement recheck consent and suppression. Advancing with an
action requires the same recipient, opportunity and channel. A conflicting analytics
identity binding is rejected; the CRM does not silently merge people.
