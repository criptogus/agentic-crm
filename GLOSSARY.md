# Agentic CRM commercial intelligence

## Language

**Product**:
A sellable offering: a physical good, software, subscription, service or project.
Its characteristics and fulfillment depend on the catalog, not on one industry.
_Avoid_: Physical item as the exclusive meaning

**Relationship observation**:
A source-backed statement about a person's communication preferences, interests
or working practices, with an explicit distinction between declaration and inference.
_Avoid_: Personality diagnosis

**Relationship brief**:
A purpose-specific account of visible **Relationship observations**, recent
interactions and commitments that helps an agent prepare relevant contact.

**Product journey**:
The history of products a customer requested, was quoted, accepted, contracted,
received or cancelled; these stages describe different facts.
_Avoid_: Purchase history when only quotations are known

**Product fit**:
The degree to which an offer matches a customer's evidenced objectives and
constraints. It does not express a **Purchase probability**.

**Purchase probability**:
A validated model's estimate that a defined customer will buy a defined product
within a defined future period, accompanied by its statistical basis and uncertainty.
_Avoid_: Fit score, co-purchase confidence

**Next-product recommendation**:
A proposed offer ranked using **Product fit**, **Product journey** and readiness
evidence. It grants no authority to contact the customer or make a commitment.

**Recorded ad spend per new customer**:
A partial-cost period ratio between recorded advertising spend and newly observed
customers. It excludes other acquisition costs and does not establish channel causality.
_Avoid_: Full CAC

**Customer acquisition cost (CAC)**:
Complete attributable sales and marketing acquisition costs divided by acquired
customers for a consistently defined cohort and period.

**Observed customer value**:
Historical recorded revenue or contribution per customer, with the basis stated.
It is distinct from a forecast of lifetime value.

**Lifetime value (LTV)**:
An estimate of a customer's future lifetime contribution under explicit margin,
retention and time-horizon assumptions, with uncertainty.

**Opportunity cohort conversion**:
The share of a defined group of opportunities that has reached a stated outcome
by an observation cutoff; unresolved opportunities remain visible in the denominator.

- **Declared complete CAC snapshot**: immutable, one-currency period-close calculation
  from acquisition-allocated sales/marketing costs and an explicit first-ever customer
  census. External completeness is attested by the caller, not independently audited.
- **Contribution LTV scenario**: finite-horizon discounted contribution using explicit
  revenue, margin and constant retention assumptions; not a calibrated prediction.
- **Acquisition allocation**: the declared share of an expense used to acquire new
  customers, excluding retention/expansion spending from this period CAC numerator.

- **Import-reconciled CAC**: acquisition cost calculated from imported expense rows
  and a daily acquisition census exactly matched to independent export controls.
  Reconciliation does not independently authenticate the external provider.
- **Holdout-calibrated contribution forecast**: finite-horizon prediction fitted on
  earlier fully observed cohorts, interval-calibrated on a separate cohort and
  evaluated on later mature outcomes; publication requires explicit quality gates.
- **Censored customer**: a customer whose full outcome horizon has not elapsed;
  missing future contribution is unknown, not zero or a failed conversion.

- **Frozen LTV monitor**: evaluation of an unchanged baseline model and interval on
  later acquisition cohorts, with drift, support, sample and freshness checks.
- **Retrospective evaluation**: outcome evaluation for cohorts acquired before
  model registration; not evidence that production predictions were served.
