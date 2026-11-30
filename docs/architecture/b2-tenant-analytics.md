# B2 Tenant Analytics — Architecture

> **Scope.** A design/spec document: design only, and it may hold broad concepts and scope. It
> carries no status and no acceptance gate, and its existing authorizes nothing — anything binding
> on implementation comes from an ADR or a ticket.
>
> **Runtime:** G (Go core) for computation and storage; client for presentation only.
>
> **Crossrefs:** `adr/ADR-025-tenant-isolated-identity.md` (§2 per-tenant sessions/observability, §6
> anchor doctrine, §8 no cross-tenant correlator), `adr/ADR-004-rbac-rls.md` (§3.1 schema-is-the-boundary),
> `adr/ADR-023-valkey-service-cache.md`, `adr/ADR-009-outbox-pattern.md`, `adr/ADR-007-booking-scheduling-engine.md`
> (§2.3 transition table), `architecture/marketplace-settlement-model.md` (settlement classification,
> provider analytics tier), `architecture/rating-and-reviews.md` (§4.1 aggregate field list, §4.2
> compute-on-read, §4.6 three states + K floor, §6.2 the org:admin-enumerable-list rejection),
> `architecture/account-device-continuity.md` (§2.5 the B1/B2 ruling), `migration-policy.md` §1,
> `tenancy-data.md` §5.

---

## 0. Scope boundary

**Requested:** a B2/tenant-side dashboard — "how many users do we have" plus aggregated data.

**This is a read model over transactional facts. It is not a CRM.** The distinction is the whole design:

| | CRM dossier | This |
| - | ---------- | ---- |
| Subject of the record | a person's characteristics | a transaction |
| New personal data | yes — notes, tags, timeline | **no** |
| Derivable | no | **yes, arithmetically** |
| Consumer visibility | never | n/a — no person-level surface |
| Retention decision | new class + new row | **none needed** |

**Aggregates are not personal data.** A count of 47 is not a person; a ratio of completed to created
bookings is not a person. The one thing that turns an aggregate into a person is **the ability to
isolate one by filtering**, and that is the entire subject of §2.

**Non-goals, stated so they are not smuggled back in:** no notes, no tags, no activity timeline, no
tasks, no custom fields, no per-subject drill-down, no row export, no arbitrary date ranges, no
cross-tenant rollup, no consumer-facing view. Per §3 the cross-tenant rollup is not a cost, it is
impossible (`ADR-025:85`).

---

## 1. The invariant

> **No response from this surface may permit the isolation of an identified person.**

Everything else in this document is machinery for that one sentence. It has three teeth, and dropping
any one of them makes the surface a per-subject projection wearing an aggregate's clothes:

1. **A fixed metric catalog** (§2) — not a parameterized query.
2. **A pre-aggregated store** the dashboard reads (§3) — never a client-supplied `WHERE`.
3. **Small-cell suppression** (§4) — applied at computation, not at read time.

---

## 2. D1 — The metric catalog is fixed and closed

**Decision:** the surface exposes a **named, enumerated set of metrics**. There is no generic
"query analytics" capability, no metric-by-parameter, and no way for a client to request a grouping
the server did not pre-declare.

**Reasoning:** a parameter is a `WHERE` clause with extra steps. If the client can name an axis and a
window, it can construct an isolating slice, and §4's thresholds become decoration. The catalog is the
enforcement point, and it can only be enforced if it is closed.

### 2.1 Tier 1 — derivable from existing tables today

Population (`consumers` = `id, display_name, status, created_at, updated_at`; `providers`):

| Key | Definition |
| --- | ---------- |
| `consumers_total` | cumulative count of `consumers` rows in the tenant |
| `consumers_new` | count where `created_at` in period |
| `consumers_status_active` | count where `status = 'active'` |
| `providers_total` / `providers_new` | same shape on `providers` |

> **Note:** `consumers.updated_at` is **not** an activity signal — it moves on any profile write. Active
> users must be derived from `bookings`, not from it. This is the kind of column that silently produces
> a wrong dashboard.

Booking operations (`bookings` = `status, slot_start, slot_end, confirmed_at, cancelled_at, cancel_reason, provider_id, consumer_id`):

| Key | Definition |
| --- | ---------- |
| `bookings_created` | count created in period |
| `bookings_confirmed` / `_cancelled` / `_no_show` | count by terminal state in period |
| `booking_completion_rate` | `bookings_confirmed / bookings_created`, stored as **n and d separately** (§3.2) |
| `booking_cancellation_rate`, `booking_no_show_rate` | same shape |
| `booked_hours` | Σ (`slot_end` − `slot_start`) over bookings that reached a billable state |
| `lead_time_buckets` | distribution of `created_at → slot_start` in **fixed buckets** (`<24h`, `<72h`, `<7d`, `≥7d`) — **buckets, not a mean** |

**Buckets, not means or standard deviations, for any per-booking distribution.** Same discipline as
`rating-and-reviews.md` §4.1, which exposes `mean`/`buckets` but explicitly *not* min/max/stddev. A raw
mean over a small population is a function of a few values, and a mean of 3 values is a statement
about 3 people.

Retention:

| Key | Definition |
| --- | ---------- |
| `repeat_booking_rate` | bookings from consumers with ≥2 bookings / total bookings |
| `consumers_retained` | consumers with ≥1 booking in this period **and** ≥1 in the prior period |

Utilization (`provider_schedules.weekly_schedule` JSONB, with `valid_from` / `valid_until`):

| Key | Definition |
| --- | ---------- |
| `available_hours` | Σ slots from the schedule **in effect during the period** |
| `utilization_rate` | `booked_hours / available_hours` (n/d) |

> **Historical correctness is a correctness bug, not a nicety.** `provider_schedules` is versioned by
> `valid_from`/`valid_until` with `is_default`. Computing last quarter's utilization from *today's*
> schedule produces a confidently wrong number. The denominator MUST be resolved per-period against
> the schedule that was valid then. This is the single most likely silent failure in the whole feature.

### 2.2 Tier 2 — requires TKT-143 emitters to carry real content

`booking_completed` and the transition events are **reserved but stub-frozen** (TKT-143 is `in-progress`
under a stub-freeze waiver, TKT-150 on HOLD, and the allowlist *content is unwritten*). Until that
lands, these have no trustworthy source and **must not be shown**:

- discovery impression → profile view → booking initiated (the funnel)
- time-to-book, search-to-book conversion
- any event-derived metric

**Rule: a metric is not in the catalog until its source is real.** An empty chart is honest; a chart
fed by stubs is not.

### 2.3 Tier 3 — requires TKT-156 settlement and a ledger

**There is no ledger.** No payment, payout, balance, or settlement model exists among the 14 tenant
tables; TKT-156 is `draft`. So `settled_revenue_provider`, `settled_revenue_platform`, `refunds`, and
`payouts` are **out of the catalog** until that work lands. See §5 for the estimate that ships first.

### 2.4 Tier 4 — ratings, when they ship

Reuse `rating-and-reviews.md` §4.6's aggregate shape **including its K floor and its three states**
(`unrated` / `insufficient` / `rated`) rather than inventing a second one. That document already
solved the display problem and the suppression problem for this exact quantity.

---

## 3. D2 — A pre-aggregated store, not a query endpoint

### 3.1 Decision

**The dashboard reads a rollup table. It never reads `bookings`/`consumers` with a client-supplied
predicate.**

**Reasoning:** this is what makes §2's closed catalog and §4's suppression real rather than cosmetic.
A `GET /stats?from=&to=&provider_id=&group_by=` endpoint is a query interface; the tenant controls the
`WHERE`; every threshold can be evaded by choosing a narrower slice, and the surface becomes an
`org:admin`-enumerable view of consumers — which is precisely what
`rating-and-reviews.md` §6.2 and `account-device-continuity.md` §2.5 both refuse.

**Rejected:** parameterized analytics endpoint (rejected: evades every rule above);
Postgres views / `GENERATE_GROUPING_SETS` exposed directly (rejected: same problem, and it hands the
client arbitrary grouping); on-the-fly aggregation per request (rejected: puts the isolation surface
in the request path, and the cost scales with exactly the dimensions we must not let vary freely).

### 3.2 Shape

`tenant_analytics_periods` in `tenant_{id}`:

```
period_start      timestamptz   bucket start; fixed granularity
period_granularity text          'day' | 'week' | 'month'   (catalog-enumerated, not free)
provider_id       uuid  NULL    NULL = tenant-wide rollup
metric_key        text          from the §2 catalog, enumerated
numerator         numeric       NULL for pure counts
denominator       numeric       NULL for pure counts
computed_at       timestamptz   stamped on every recompute
PRIMARY KEY (period_start, period_granularity, provider_id, metric_key)
```

**Numerator and denominator are stored separately, never as a precomputed ratio.** A ratio whose
denominator is 1 discloses the numerator to anyone who asks. Keeping them apart means the rate is
computed by the server *after* the floor is applied, from values that individually passed suppression.

`computed_at` is returned to the client as an `as_of` stamp (mirroring the rating aggregate's `as_of`,
§4.1). **A stale dashboard must be visibly stale**, or an org admin will make a pricing decision from
a Tuesday number on a Sunday.

**Suppression is applied at computation time and is therefore represented by `NULL` rows** — the
absence of a row is the suppression. A row that exists has already passed.

### 3.3 Recomputation

Periodic recompute from source, off the request path, at an interval recorded in `org_settings`. Not
incremental-from-events while TKT-143 is stub-frozen (§2.2) — an incremental job over a stub emitter
produces a confident wrong number, which is worse than a recompute that is merely slow.

The rollup table is append-and-replace per `(period, granularity, provider)` within the recompute
window, so a partial recompute never leaves a mixed-vintage table visible: the window is written, then
flipped, then the old window dropped.

---

## 4. D3 — Suppression

### 4.1 Thresholds

| Cell kind | Floor | Reasoning |
| --------- | ----- | --------- |
| **Person-counts** (`consumers_*`, `consumers_retained`) | **K = 5** | A count of people is the identifying shape. k=5 is the common statistical-disclosure-control floor. |
| **Non-person counts** (`bookings_*`, `booked_hours`, `available_hours`) | **K = 3** | Matches `rating-and-reviews.md` §4.4's K=3. These count transactions, not people. |
| **Rates** | floor inherited from the **numerator's** cell kind | A rate is disclosed by its numerator. |
| **Money** (Tier 3) | floor on the **booking count** backing it | Revenue with 2 bookings behind it is 2 people's income. |

`verify` — **K is a product/legal input, not this document's to set.** `rating-and-reviews.md` §12 Q4
treats its K identically and routes it to a named acceptor. The values above are proposals pending
that ruling, and the two surfaces should land on **one** K per cell kind, not two.

### 4.2 Window rules

- **Minimum bucket = 1 day.** An hour bucket is a person selector.
- **Granularity is part of the response shape, not a request parameter.** A response carries exactly
  one of `{period cells, cumulative series}` (§4.3).
- **No arbitrary date range.** `from`/`to` are not parameters. The client selects a catalog-defined
  window (e.g. "last 30 days") and receives whole buckets.
- **The provider axis is independently floored.** A provider with 2 bookings gets no cell even when the
  tenant total is 47 — otherwise the tenant total leaks the per-provider residual by subtraction.

### 4.3 Differencing — the leak that is easy to miss

> **A suppressed cell must not be reconstructable by subtracting the cells around it.**

This is the same class as `rating-and-reviews.md` §7.2's "erased but still counted": the information is
gone but the *arithmetic* still discloses it. Concretely:

- Showing a **month total** beside its **weeks** reconstructs a suppressed week by subtraction.
- Showing a **cumulative series** beside **period deltas** reconstructs a suppressed period.
- Showing **tenant-wide** beside **per-provider** reconstructs a suppressed provider.

**One rule covers all three: a response carries exactly one granularity and exactly one axis
presentation.** Cumulative *or* period, tenant-wide *or* per-provider — never both. This is why
granularity is a response-shape property in §4.2 rather than a parameter: it makes "both" unrequestable
rather than merely discouraged.

### 4.4 Rendering a suppressed cell

**Renders as `—`, indistinguishable from "no data." Never `<5`, never `0`.**

**Reasoning:** `<5` *confirms* the cell is non-zero, which is itself a disclosure — it separates "1 to 4
people booked" from "nobody booked," and in a small tenant that is often the person. `0` is worse: it
is a false statement when the true value is suppressed. A distinct visual treatment for suppression
("this is hidden") is also forbidden: it converts the suppression state into a queryable bit, so an
attacker can enumerate "which periods have a hidden value" and infer from the pattern.

The same reasoning retires the `rating-and-reviews.md` §4.6 temptation to show a *band* for
`insufficient` counts.

---

## 5. D4 — Revenue: two numbers, never conflated

| | Booked value (**Tier 1, ships now**) | Settled revenue (**Tier 3, blocked**) |
| - | --- | --- |
| Source | `provider_settings` rate × bookings in a billable state | ledger |
| Nature | **an estimate** | **the fact** |
| Known error | includes nothing yet for `cancelled`/`no-show` once the state filter is applied; ignores refunds, disputes, tax, and settlement timing | none |
| Label | **"Booked value (estimate)"** | **"Settled revenue"** |

**The label is the requirement, not a nicety.** `marketplace-settlement-model.md` settles a session
fee as a Stripe `PaymentIntent` with deposit at `HELD` and balance at `COMPLETED` — so the moment money
becomes real is not the moment a booking is made. A dashboard that labels `provider_settings.rate ×
bookings` as "revenue" is telling a provider their income, and it will be wrong in a way they cannot
audit.

**Neither number may be summed across workspaces** (§3, `ADR-025:85`) — and for revenue that is
merely correct rather than merely tolerable, because the money genuinely settled per tenant.

**Note that `marketplace-settlement-model.md` already sells this**: the provider premium tier is
*"featured listings, analytics, verified badge."* Provider analytics are therefore an **unfulfilled
monetization promise**, not scope creep. That framing is the honest one to take to product.

---

## 6. D5 — Authorization

| Caller | Target | Outcome |
| ------ | ------ | ------- |
| `org:admin` | own tenant, aggregate metrics | `200` |
| `org:admin` | **per-subject drill-down** | `403 role-denied` |
| `org:admin` | **row export** | `403 role-denied` |
| `provider` | own `provider_id` axis cells | `200` |
| `provider` | tenant-wide rollup | `403 role-denied` |
| `consumer` | any | `403 role-denied` |
| `platform:admin` | any | `403 platform-read-only` — no break-glass |
| unauthenticated | any | `401`, **no** denial audit (`NT-R7`) |

**Reasoning for the three rows that diverge from precedent.**

**`org:admin` may read aggregates but never drill to a person.** Verbatim from
`rating-and-reviews.md` §6.2: *"An admin-enumerable rater list is a re-identification surface with no
product need."* A drill-down is that list, and the numbers do not change the principle. Precedent for
the shape already exists in `bookingconfig`: org scope grants domain access, the sensitive field stays
narrow (`AuthorizeReasonRead`).

**`provider` gets their own axis, not the tenant rollup.** Bounded-reader precedent again — a provider
already reads their own availability (via the gRPC `csprng.availability.v1` contract) and their own schedule. Tenant-wide
demand data is the tenant's commercial information, not theirs.

**`platform:admin` is denied, with no break-glass.** Same ruling as
`account-device-continuity.md` §2.5 and the reason is the same: **B1/ops do not interact with end
users.** Tenant revenue and tenant user counts are the tenant's business data. `ADR-025:75` already
names B1 anchor access as a trust assumption of the operator role — that is *observability*, and this
design does not convert it into *action or tenant-business disclosure*.

---

## 7. Freshness and caching

- **The rollup table is the cache.** A rollup read is a small indexed scan of a precomputed table and
  needs **no Valkey cache** — adding one would put a TTL-invalidation problem in front of a table that
  is already cheap to read and cheap to recompute. This is the opposite of ADR-023's usual posture and
  is deliberate.
- **`as_of` is always returned.** `computed_at` per row, surfaced so a stale dashboard is visibly
  stale.
- **Recompute interval is tenant-configurable in `org_settings`** (a JSONB k/v table, `tenant.go:165`)
  and has a documented floor, since an interval below the floor starts to be a query-timing oracle
  against §4.

---

## 8. Go-first checklist — one atomic commit or the gates fail

Same 11 steps as `account-device-continuity.md` §2.7, which is the house precedent and exists because
each item has previously been missed.

1. `internal/models/analytics_period.go` — the Bun model
2. Register in `TenantModels()` (`tenant.go:176-192`)
3. `AnalyticsChecks` / `AnalyticsIndexes` + append into `tenantExtraChecks()` / `tenantExtraIndexes()` (`tenant.go:371-380`)
4. `migrations/0000NN_analytics_ddl.{up,down}.sql` — CHECKs and `CREATE INDEX` lines **verbatim from the Go single source** (`recording_consent_test.go:265-278` pattern)
5. **`internal/provision/tenant_tables_test.go:214-221`** — the hardcoded migration **file-name** list
6. **`internal/provision/postgres_step_integration_test.go:33`** — the hardcoded **table** list
7. **`docs/architecture/schema-erd.md`** — same commit (`migration-policy.md` §1)
8. No `tenant_id` — `models_test.go:72`
9. **`tenancy-data.md` §5** — the rollup is **not** a personal-data class (it holds no person), but the row MUST still be classified, or this becomes the only tenant table with no declared class (the same defect `rating-and-reviews.md` §5.5 item 9 raises for `provider_reviews`)
10. **`docs/architecture/table-schemas.md`** — transcribed from the migration
11. **A model≡SQL verbatim test** for every CHECK expr and index definition

**Plus three tests specific to this surface**, which are the actual acceptance criteria:

- **Isolation test:** for every catalog metric, assert that no response under any catalog-defined window
  contains a cell below its floor, and that no two cells in one response differ by a suppressed value.
- **Differencing test:** assert that no response contains two granularities or two axis
  presentations over the same range.
- **Drift test:** assert that the metric catalog is a closed set — an unlisted key is rejected at the
  handler, not at the client.

---

## 9. Build order

**Unblocked now, needs no new emitter and no new ADR:**

1. `consumers_total` / `consumers_new` / `consumers_status_active` / `providers_*` — a `count(*)` on a
   table that already exists behind RLS. **This is the "how many users" answer and it is the cheapest
   item in this document.**
2. The booking-operations metrics — these need a **bookings read path** (no handler, repo, or endpoint
   exists today), which is ordinary feature work, not an architectural gap.
3. The rollup table, the recompute job, the suppression logic, the authz matrix, and the three tests in
   §8.

**Blocked:** Tier 2 on TKT-143 real content; Tier 3 on TKT-156 + a ledger; Tier 4 on the ratings feature.

---

## 10. Open questions

1. **`bookings.status` state list is not pinned in one place — and it blocks this catalog.** The Go
   model's inline comment enumerates `slot|hold|confirm|cancel|no-show` (`models/tenant.go:66`) and
   **omits `completed`**, while `ADR-007` §2.3 defines the transition `CONFIRMED → COMPLETED` and
   `rating-and-reviews.md` §3.1 gates on `bookings.status = 'completed'`. Until one authoritative list
   is pinned, "completed" and "confirmed" cannot both be counted, and **two features are blocked on the
   same reconciliation.** This document does not resolve it; the booking engine lane owns it.
2. **K values** (§4.1) — a product/legal input; must land as one ruling shared with
   `rating-and-reviews.md` §12 Q4, not two.
3. **Recompute interval floor** (§7) and whether it is per-tenant configurable.
4. **Should a `provider` see their own `repeat_booking_rate`?** It is about their clients, not about
   the tenant. Product ruling; §6 currently allows it by omission and that should be made explicit.
5. **Retention for the rollup.** Not a personal-data retention question (no person is in the row), but
   an unbounded-growth question: daily buckets per provider per tenant grow forever. A rollup older
   than N periods should probably be pre-aggregated to a coarser bucket, and the rule should be
   explicit rather than discovered.
