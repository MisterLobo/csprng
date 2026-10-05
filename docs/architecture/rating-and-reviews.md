# Rating & Reviews Architecture

> **Runtime:** G (Go core) for persistence + authority; client for display. No new runtime.
> **Crossrefs:** `adr/ADR-007-booking-scheduling-engine.md` (§2 normative 8-state machine, §2.3 transition table, §2.4 timeouts), `adr/ADR-025-tenant-isolated-identity.md` (§1 per-(person,tenant), §2 unlinkability, §6 anchor doctrine, §8 no cross-tenant correlator, §9 audit actor), `adr/ADR-024-audit-trail-architecture.md` (per-tenant audit + B1 JetStream mirror), `adr/ADR-026-recording-key-hierarchy.md` (§4 "already-distributed bytes are not revocable"), `adr/ADR-018-discovery-search-pipeline.md` (zero-raw-text rule), `rbac-rls.md` (§3.1 schema-is-the-boundary), `migration-policy.md` (§1 Go-first chain), `tenancy-data.md` (§5 data classification), `chat-messaging.md` (§7 L1-vs-L2 body ruling at :607, §9.3 no-scan honesty at :833, the L1-cannot-moderate honesty at :1174, deletion-is-not-recall), `bookingconfig` (in-code AuthZ + free-text precedents), `independent-provider-model.md` (`ind_{provider_id}` schemas), `search-pipeline.md` (§5 trust axis, the settlement/revenue warning), `caching.md`, `security.md` (§5 disclosure rule, §7 AI carve-out).

**Scope.** A design/spec document: design only, and it may hold broad concepts and scope. It carries no status and no acceptance gate, and its existing authorizes nothing — anything binding on implementation comes from an ADR or a ticket.

**Nothing exists yet.** No `reviews`/`ratings` table, model, migration, proto, ticket, or ADR. `TenantModels()` (`internal/models/tenant.go:176-192`) has no review model; `migrations/` (000001–000023) has no review DDL. The only rating artifacts in the repo are design mocks: `docs/design/discovery/provider-profile.html:836-839` renders a hardcoded `4.9 (47 reviews)`, and `docs/design/wireframes.md:1010-1020` proposes `reviewer_id = SHA256(consumer_id + booking_id + salt)`. Both are addressed below (§1.4, §9.2).

**Review provenance.** This design is the fold-in of an architect design pass and an independent security threat-model pass that returned **UNSAFE-AS-DRAFTED** on the pre-design draft. §10 is the disposition: what each pass changed, where they **disagreed**, and which conflicts are left as open rulings rather than resolved silently. The two expensive prerequisites are both external to this design and both already owed: the **booking completion writer** (§3) and the **audit allowlist amendment** (§8.4).

---

## Audience

- **architect**: owns §1 (text posture), §3 (existence predicate), §4 (tenancy + aggregation), §5 (data model), and §6 (AuthZ).
- **security**: owns sign-off on §1, §6.3 (the `platform:admin` tightening), §8 (audit), §10.2, and the §11 open risks.
- **database-lead**: owns the §5 Go-first chain and the TKT-146 retention-row amendment (§7).
- **backend-lead**: owns the booking completion writer (§3) — the gate, not this feature.
- **frontend-dev**: owns the surfaces in §9 subject to TKT-155c.

---

## 1. D1 — Text posture. **RULED: ratings-only. No free-text field exists.**

### 1.1 Decision

A review in v1 is **an integer 1–5 plus a closed, server-authored reason code**. There is no `text` column, no `body`/`comment` field, and no text-shaped API parameter.

`reason_code` is a **closed enumeration owned by the platform**, never by the user. Proposed vocabulary (product-ruled, `verify`): `punctual`, `unresponsive`, `scope_creep`, `communication_clear`, `communication_unclear`, `value`, `would_rebook`, `would_not_rebook`.

### 1.2 Reasoning — this is a contradiction, not a balance

**L1 means only key-holders read.** Its consent basis is that every reader is a party to the conversation. **A public review means arbitrary third parties read, forever, about someone who is not a party to it.** A review's entire social function _is_ third-party readership. So a review can never be L1: it is either not a review, or the platform holds plaintext. There is no middle setting.

Three prior rulings converge from different directions, and the platform has paid for this lesson already:

| Precedent                                              | Ruling                                                                                                                                                                                  | Why it does/doesn't transfer                                                                                                                              |
| ------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Chat (`chat-messaging.md` §7.1)                        | L1 inline body; L2 envelope refused as a "standing server-side decryption path" (`:607`)                                                                                                | Same class of decision. `:1174`: _"a platform that promises L1 chat cannot simultaneously promise server-side content moderation."_                       |
| `availability_overrides.reason` (`availability.go:84`) | Free text, unencrypted, works **because the reader set is bounded** — owning provider + same-tenant org admins; consumers refused at `AuthorizeReasonRead` and deep-stripped from feeds | **Not transferable.** That is the third posture; here the publication _is_ the feature. A review's "private mode" is a review nobody reads.               |
| TKT-128 L3 `pii-email`                                 | Server-decryptable, single decrypt site (SMTP boundary)                                                                                                                                 | **Not transferable.** One known call, one purpose. A review body has an unbounded reader set and no "moment of disclosure" where the reader is the actor. |

The decisive functional argument: **the server has no use for the text.** Its only two possible server-side uses are ranking input and moderation. Ranking is already foreclosed structurally (§9.1); moderation is what L1 forbids by construction. Text would exist _solely to be displayed_ — to strangers, whose consent to publication is not the author's to seek. A field that exists only to be displayed, to an unbounded audience, with no server use, is a liability with a UI.

### 1.3 What each rejected option costs

| Option                                                   | Verdict               | Honest cost                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| -------------------------------------------------------- | --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **(a) Ratings-only public**                              | **RULED**             | Loses descriptive text — the main thing users actually want. Buyers of a 4.8 want _why_. The closed reason code is a category, not a sentence. **Real product cost, accepted.**                                                                                                                                                                                                                                                                                                                                                       |
| (b) Server-held text + moderation + disclosure           | Rejected              | Requires: an `envelopes` Bun model + `deleted_at` + `retention_expires_at` + a sweeper (**none exist**); an accepted ADR-030 (unaccepted, and carrying its own unresolved "whose consent discloses a third party's message" question); a moderator-read decision that **conflicts with the role table** (`chat-messaging.md:366`: a `moderator` is _"precisely the role a coerced-disclosure scenario would aim at"_). Also creates the SEC2-2 class the ADR-026 review flagged. **Rejected as unavailable, not merely undesirable.** |
| (c) L1 text, two parties only                            | Rejected              | Honest, and not a reviews feature. A 1-star only the rated party can read is a complaint: no market signal, doesn't move ranking (needs a _public_ aggregate), and creates an expectation of a public thread that never arrives. If post-session feedback is wanted, that is `sessions`-scoped feedback with the same L1 posture — a separate feature.                                                                                                                                                                                |
| (d) Hybrid (public ratings + text to a consented subset) | Rejected in this form | A consent switch on a public surface is near-unfalsifiable: the platform cannot verify the subset is small, and the publisher is incentivised to maximize the public channel. **The lawful residue is adopted as part of (a): the closed reason code** — consented by construction because the platform owns the vocabulary.                                                                                                                                                                                                          |

### 1.4 Rejected: the `reviewer_hash` sketch

`docs/design/wireframes.md:1010-1020` proposes `reviewer_id = SHA256(consumer_id + booking_id + salt)`. **Rejected on three independent grounds.** (i) It buys nothing inside the tenant — a `uuid consumer_id` already exists in the same schema and is already the linkage; hashing obscures the audit join without adding unlinkability. (ii) It is a _stored pseudonymous person-record_ — a new personal-data class needing its own retention row and classification. (iii) It implies to the author and to the provider that the rater is anonymous, which is **false**: a provider correlates a review's `created_at` against their own booking list trivially. A hash producing a false anonymity claim is worse than a clear UUID. The "verified booking" affordance is instead a **derived, non-stored** boolean computed at read time from the booking join.

### 1.5 Rejected: a public provider reply thread, and two-way rating

Both are UGC _about_ a third party, published, durable — the identical crux. v1 recourse for a contested rating is account action and support under dual control (`ADR-025:85`), never a public reply. Two-way rating (provider rates consumer) is deferred: a separate data class with a retaliation profile and no demonstrated consumer need. The mockup shows one direction. Reversible later, expensive to un-ship.

### 1.6 Consequence that makes this cheap

There is **no moderation pipeline to build, because there is nothing to moderate**: an integer in `1..5` and a token from an 8-element set have no sentiment, no PII, no injection surface. `bookingconfig/reason.go`'s sanitizer is **not extended** — closed-set validation _replaces_ sanitization and is strictly stronger. A future free-text field MUST route through that package and MUST NOT grow a second sanitizer. Consequently `envelopes` is **not a dependency** of this feature, and ADR-030 is **not a gate** on it.

---

## 2. Preconditions this feature does not own

### 2.1 The booking lifecycle has no production writer — the load-bearing gate

**`bookings` rows are created and mutated only by the seeder (`internal/seed/seed.go:304`, `:447`). No production Go code writes `bookings` at all.** `sessions.end_reason` is likewise seeder-written (`seed.go:474`).

> **This feature MUST NOT be implemented, and this document MUST NOT be accepted as authorization to implement, until a production writer performs `CONFIRMED → COMPLETED` and sets `bookings.status = 'completed'`.** A feature reading a value no code writes ships a review button that returns `422 not-reviewable` for every user, forever.

The review feature is **downstream of the entire engine**, not of one missing enum value. Two sub-requirements, because a partial prerequisite still produces an invisible lockout:

- The completion writer's trigger set **MUST include the quorum path**, not only the manual provider mark. `ADR-007:176` defines the trigger as _"Both parties join session **or** provider marks attended."_ Manual-only ⇒ every session where neither party clicked is unreviewable. **Required negative test:** a quorum-completed booking is reviewable with no manual provider action.
- The `no-show → cancel` transition must also exist, so §3.2's NO_SHOW negative test is exercisable against real state.

**Owner:** the booking engine lane — the owner of `ADR-007` §3's Temporal workflows and of the audit emitter lane that must emit `booking.completed` alongside. This document assigns no ticket number; the gate's owner is named by function.

**Interim posture while the gate is closed:** the surface MUST be feature-flagged off and MUST NOT render an enabled affordance. A visible "rate your session" control that always fails is worse than an absent control.

### 2.2 An ADR before any table

Chat's UGC precedent set the same bar — an ADR before any table. That line (`chat-messaging.md:6`) now carries only the design-only principle, so this doc states the gate in its own words: this feature's first deliverable is an ADR carrying §1, §3, §4, §6, and the §10 conflicts. **No `reviews` model in `TenantModels()`, no migration, before acceptance.**

### 2.3 The audit allowlist amendment (§8.4) is also a gate

An unaudited security-relevant write is not a smaller slice; it is a defect. If the amendment has not landed, the write path does not ship.

---

## 3. D2 — Existence predicate. **RULED: `bookings.status = 'completed'`, windowed from `slot_end`.**

### 3.1 Decision

A booking is **reviewable** iff both hold, evaluated server-side at write time from the authoritative store:

```
bookings.status = 'completed'                    -- the state half
AND now() <= bookings.slot_end + REVIEW_WINDOW  -- the window half
```

`REVIEW_WINDOW` default **14 days** (`verify` — product ruling; §11 Q4).

### 3.2 NO_SHOW never qualifies

`NO_SHOW` is not terminal — it transitions to `CANCELLED` (`ADR-007:181`), and `CANCELLED` is not `completed`. **A booking that recorded a no-show and was then transitioned `NO_SHOW → CANCELLED` is NOT reviewable by either party, ever.** This is a required negative test, not a prose note.

### 3.3 Reasoning

**Why `bookings.status`, not `sessions.end_reason`:**

1. **ADR-007 already names the value and spends audit vocabulary on it.** `:124-133` defines `COMPLETED`; §2.3 row 8 defines `CONFIRMED → COMPLETED`; TKT-143's matrix row 8 already reserves `booking.completed`. The review reads _the same field the audit matrix writes_. Using `end_reason` reads a different fact from a different table and silently diverges from the sanctioned state machine.
2. **It is the booking-level attendance fact, which is what a rating is about.** `end_reason='completed'` asserts a session ended cleanly; ADR-007's `COMPLETED` asserts attendance was marked. A rating is a claim about the booking having happened.
3. **The predicate's supporting row is retention-purged.** TKT-146 R3 deletes `sessions` rows 30 days after `ended_at`. A predicate whose supporting row is purged while the booking lives **silently flips to false** — a latent availability bug and a confusing 422 for a consumer who did nothing wrong. `bookings` is the durable row.
4. **`end_reason` is not "closer to ready"** — its only writer is the seeder. Both candidates are unwritten (§2.1).

**Why no `completed_at` column:** the window needs a clock, and `slot_end` already provides one — `notnull`, present today, not state-drifted, and the instant the consumer's own calendar names. Anchoring at `slot_end` makes the window _at or before_ completion, so it is never more permissive than "N days after the session happened". A new column would add a second representation of a fact the ADR encodes as a _state_, plus a nullability contract, template/parity/ERD amendments, to serve one arithmetic check.

**Why this predicate is the primary anti-Sybil control.** A fake rating costs a **real, money-moving booking** (ADR-008 capture, ADR-007 settlement). A booking created and cancelled never reaches `completed`, so it never becomes reviewable. The scarce, expensive, hard-to-fake prerequisite _is_ the predicate — a stronger abuse property than any rate bound, available at zero cost, and **only if the gate is the completion state.** It would not hold under an `end_reason` gate on a session that merely ended.

### 3.4 Rejected

`sessions.end_reason='completed'` (four grounds above) · new `bookings.completed_at` (third representation) · "any session that ended" (admits `cancelled`/`timeout` — the no-show case) · gating on payment settlement (settles money, not attendance, and fires before the session).

---

## 4. D3 — Tenancy and aggregation

### 4.1 Decision

1. **The aggregate is per-tenant, and only per-tenant, forever.** A provider active in N tenancies has **N unlinkable reputations**. The platform MUST NOT sum, join, reconcile, weight, or expose them.
2. **Compute-on-read. No materialized aggregate in v1.**
3. The aggregate exposes exactly: `count`, `mean` (1 decimal), `buckets` (5 integers), `as_of`, `state`. NOT min/max/stddev, rater-over-time, or any per-rater projection.
4. **A K-anonymity floor applies. `K = 3` proposed** (`verify`).
5. The aggregate is **identical for every reader**, and the caller's own submitted rating is **INCLUDED**. Never excluded (§4.5).

### 4.2 Compute-on-read: the argument is erasure, not performance

§7 requires that a consumer's deletion remove their contribution from the published number. With compute-on-read, deletion is a `DELETE` and the number is correct on the next read, with **no second write to keep in step**. With a materialized aggregate, every deletion needs a decrement path, every backfill needs a rebuild, and every drift is a number the platform published and cannot substantiate — the same defect class `chat-messaging.md` §6.3 was rewritten to eliminate, arriving through a different door.

Cost, stated: O(reviews for this provider) per read, index-only over `(provider_id)`. For a marketplace-realistic ceiling of a few thousand reviews, sub-millisecond. **If measured p95 exceeds the provider-profile budget, materialization becomes reconsiderable** — and must then ship with rebuild-from-source + a drift monitor, not as a counter (`verify` — the budget number belongs to the performance owner).

### 4.3 Cache posture

Cache-aside MAY be used under the existing **60s TTL** with **delete-only invalidation** on review write and delete (ADR-023). **Booking state MUST NOT be cached**, and by the same reasoning **review-eligibility state MUST NOT be cached** — eligibility is a function of `bookings.status`, which is never cached, so a cached eligibility verdict is a lie waiting to happen. Eligibility is evaluated from the authoritative store on every write. A cached aggregate MUST NOT be a ranking input without a source-of-truth stamp, and MUST NOT be the value a deletion claim is measured against.

### 4.4 What ADR-025 forbids here, normatively

| Rule                                        | Source          | Consequence                                                                                                                            |
| ------------------------------------------- | --------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Unlinkability between tenancies             | `ADR-025:33-37` | A cross-tenant reputation surface is a product-surface unlinkability leak — forbidden outright.                                        |
| Per-(person,tenant) `sub`                   | `:29`, `:47`    | The platform cannot dedupe a rater across tenancies and **MUST NOT try** — the attempt _is_ the correlator §8 forbids.                 |
| No persisted/logged cross-tenant correlator | `:83-85`        | A `provider_id`-keyed global reputation table, a global counter, and any B1 surface joining two tenants' aggregates are all forbidden. |
| Audit actor tenant-local                    | `:87-89`        | Review events carry the tenant-local `sub` as actor, opaque `tid` as scope. Never a global `sub`.                                      |
| Anchor doctrine                             | `:75`           | `public.users` gains nothing — no review column, index, or routing key.                                                                |

**The `ind_{provider_id}` problem — unresolved, see §10.1.** An independent provider's schema is created by the same `EnsureTenantSchema` over the same `TenantModels()` set, so `provider_reviews` would exist there identically. Per `ADR-025:29` only consumers enrolled **inside that provider's own tenancy** exist there. So an independent provider's reviews would be receivable only from consumers of their own front door. Security's read is **stricter**: a `reviews` model in `TenantModels()` is automigrated into every `ind_` schema, accumulating reviews from consumers across every tenant the provider is visible in — which it characterizes as **a persisted cross-tenant correlator forbidden by `ADR-025:85`, held by a non-B1 party.** These two readings differ in severity, not in fact, and the placement decision is **left open** (§11 Q2) rather than resolved by assertion.

### 4.5 The own-rating question — ruled: included, not excluded

**No read rule may exclude the caller's own rating.** Three reasons, in order of weight:

1. **Reader-dependent exclusion makes the K floor reader-dependent, and that is a leak.** If the reader's own rating is excluded and the count drops 3→2, the floor suppresses the aggregate _for that reader only_. The suppression decision itself discloses "you are one of ≤2 raters of this provider." A floor that varies by reader is not a floor.
2. **Reproducibility.** One number, computable by anyone from published inputs, is what makes a public trust signal auditable. "4.8, or 4.6 if you happen to have rated him" is not.
3. **The self-reference is arithmetically honest.** A consumer's own opinion is part of a provider's reputation, including when they hold the pen.

**What the rater gets instead:** their own review row (to see and delete it), and nothing about anyone else's. **The rater set is never enumerable by anyone**, including the rated provider. The provider receives rating values, reason codes, timestamps, and `booking_id` (which is theirs); the provider does **not** receive `consumer_id` from the API — omitted by **key absence** per the `ShapeOverride`/NT-D1 pattern, and the test MUST assert absence by scanning the serialized payload, not by a null check. The honest framing, which the copy must use: **"not identity-bearing in the API contract, but not unlinkable in practice — your provider can tell who rated them and when."**

### 4.6 The aggregate has three states, not two

| State          | Condition       | Rendered                                                                                                                                    |
| -------------- | --------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `unrated`      | `count = 0`     | "New provider" — **never** a zero score. `search-pipeline.md:166` requires an explicit cold-start path and forbids silent degraded ranking. |
| `insufficient` | `0 < count < K` | "Not enough reviews yet" — **never** a mean over 1–2 rows.                                                                                  |
| `rated`        | `count >= K`    | mean + count + distribution.                                                                                                                |

A consumer who submitted a rating always sees their own submission in their own list in every state, so a consumer in `unrated`/`insufficient` is never left thinking their rating vanished. `verify` — whether the rated provider's own console is exempt from the floor (proposed **yes**; "1 review, 5 stars" discloses nothing they don't already know).

---

## 5. D4 — Data model. One tenant table, no `tenant_id`, no text, hard delete.

### 5.1 The model (Go-first stage 1)

New `apps/core/internal/models/review.go` — a dedicated file so the CHECK/index single-source has a home that is not already 200 lines of another feature:

```go
// ProviderReview is tenant.provider_reviews — one row per (booking, rater).
// ADR-025 §1/§2: the rater is a per-tenant identity; this table MUST NOT
// be keyed, copied, or joined across tenancies. No tenant_id column
// (models_test.go:72 is a hard test); the schema IS the boundary.
type ProviderReview struct {
    bun.BaseModel `bun:"table:provider_reviews"`

    ID         uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
    BookingID  uuid.UUID  `bun:"booking_id,notnull,type:uuid"`
    ProviderID uuid.UUID  `bun:"provider_id,notnull,type:uuid"`
    ConsumerID uuid.UUID  `bun:"consumer_id,notnull,type:uuid"`
    Rating     int16      `bun:"rating,notnull,type:smallint"`
    // ReasonCode is a CLOSED, server-authored enumeration — never free
    // text. There is no text column and none may be added without the
    // ADR §1 defers. See docs/architecture/rating-and-reviews.md §1.
    ReasonCode     *string `bun:"reason_code,nullzero,type:text"`
    IdempotencyKey *string `bun:"idempotency_key,unique,type:text"`
    CreatedAt      time.Time `bun:"created_at,notnull,default:now()"`
}
```

**No `deleted_at`. No `retention_expires_at`. No `text`/`body`/`comment`. No `reviewer_hash`. No `org_id`.** Each omission is reasoned:

- **`deleted_at` deliberately absent — deletion is a hard delete.** This is the inverted transfer of the best lesson in `chat-messaging.md` §6.3, rewritten because soft-deleted rows dropped out of the partial expiry index and escaped the sweeper, making its own deletion guarantee unreachable. The lesson is _do not let a deletion state fall out of the retention path_; the strongest way to honour it is **not to have a deletion state**. (Corollary: chat's `tombstone_purge` index pair is unnecessary here — one retention index, not two.)
- **`retention_expires_at` deferred** because every TKT-146 window is PROVISIONAL and no purge may execute on one (`:47`). A column nothing may act on is a promise the platform cannot keep yet.
- **`reviewer_hash`** — §1.4. **`org_id`** — the schema is the boundary; org scope is a `providers.org_id` join if ever needed.

### 5.2 Constraints and access paths (Bun renders no CHECKs or indexes — these are Go constants)

New `ReviewsChecks` / `ReviewsIndexes`, appended into `tenantExtraChecks()` / `tenantExtraIndexes()` (`tenant.go:371-380`), and their SQL **must appear verbatim in the migration file** — the `recording_consent_test.go:265-278` pattern that asserts every CHECK expr and index definition appears verbatim. **That verbatim test is the enforcement mechanism; a design-doc sentence is not.**

**CHECKs**

- `provider_reviews_rating_chk`: `rating BETWEEN 1 AND 5`
- `provider_reviews_reason_code_chk`: `reason_code IS NULL OR reason_code IN (<the 8 values>)`

**Access paths** — every guarantee cites the path that makes it reachable:

| AP  | Path                                                   | Index                                                            | Guarantee                                                                                                    |
| --- | ------------------------------------------------------ | ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| AP1 | `SELECT count(*), sum(rating) … WHERE provider_id = ?` | `provider_reviews_provider_idx` `(provider_id)`                  | The aggregate; buckets via `GROUP BY rating` index-only.                                                     |
| AP2 | "my reviews" + per-identity volume check               | `provider_reviews_consumer_idx` `(consumer_id, created_at DESC)` | The rater's own list, and the count per `(kid, sub)` — the only abuse measurement lawful under `ADR-025:85`. |
| AP3 | Client-retry dedup on write                            | `UNIQUE (idempotency_key)`                                       | Retry is a replay, not a second submission.                                                                  |
| AP4 | One-review-per-booking                                 | **`UNIQUE (booking_id)`**                                        | The invariant is in the database, not application logic.                                                     |
| AP5 | Eligibility read for a write                           | `bookings` PK + `slot_end`                                       | The §3 predicate, evaluated on every write.                                                                  |

**Indexes:** `(provider_id)` AP1 · `(consumer_id, created_at DESC)` AP2 · `(created_at)` — the future sweeper's scan, provisioned now so the deleter has a path. **No sweeper may run while the window is PROVISIONAL.**

### 5.3 Idempotency and one-per-booking — two constraints, two jobs

| Situation                                        | Result                               |
| ------------------------------------------------ | ------------------------------------ |
| New submission, fresh key                        | `201` + the row                      |
| **Retry** (same key, same booking)               | `200`, same body, `"replayed": true` |
| Second, genuinely different submission (new key) | `422 already-reviewed`               |
| Not `completed`, or window closed                | `422 not-reviewable`                 |
| `rating` ∉ 1–5, or `reason_code` ∉ closed set    | `422 rating-invalid`                 |

Both constraints are required and not redundant. `UNIQUE(booking_id)` alone cannot distinguish _"the client retried"_ from _"the user changed their mind"_ — it returns the same conflict for both, and a client that retries on conflict can never tell success from failure. `UNIQUE(idempotency_key)` alone cannot stop a second submission under a new key. The key identifies the **intent**; the booking unique identifies the **invariant**.

`UNIQUE(booking_id)` and not `(booking_id, consumer_id)`: `bookings.consumer_id` is `notnull` and singular, so `booking_id` is already consumer-scoped; a two-column unique would imply a two-rater design that does not exist.

**No update path in v1.** A review is submitted once or deleted, never edited — an editable review is a moderation vector (rewrite history) and a rank-manipulation vector.

**The idempotency key MUST be minted per TKT-155c:** opaque, random, no PII, no user ref, no slug. A review submission is a **new intent** and MUST mint a **fresh** key — reusing the booking's key would place one opaque token across two intents in logs, workflow histories, and payment-adjacent payloads, precisely the correlator TKT-155c's rules exclude.

### 5.4 Deletion and re-submission

Deleting removes the row entirely, and **a deleted review does not block re-submission** — the invariant is _at most one live review per booking_. Rejected: a `rating IS NULL` tombstone (retains a trace of an erased act and asserts a link between an erased rater and a booking), and a separate tombstone table (same objection, plus a row whose only purpose is to block a choice the user is entitled to make). A delete-then-re-rate is a legitimate rating change; its _pattern_ is a gaming tell we **want** visible in audit rather than hidden.

### 5.5 The complete Go-first checklist — one atomic commit or the gates fail

1. `internal/models/review.go` — the Bun model.
2. `TenantModels()` — `tenant.go:176-192`.
3. `ReviewsChecks` / `ReviewsIndexes` + append into `tenantExtraChecks()` / `tenantExtraIndexes()`.
4. `migrations/0000NN_review_ddl.{up,down}.sql` — `CREATE TABLE IF NOT EXISTS public.tenant_template.provider_reviews` with CHECKs and `CREATE INDEX IF NOT EXISTS` lines **verbatim from the Go single source**; a `WHY` comment; the generation note recording transcription from the `NewCreateTable` render as `000020_availability_ddl.up.sql:12-20` does (`migrate diff` has no diff subcommand in this toolchain — `verify` at implementation time).
5. **`internal/provision/tenant_tables_test.go`** — the parity gate reads a **hardcoded list of migration file names** at `:214-221`. A new migration file MUST be listed or the new table never enters the SQL catalog and the parity comparison is vacuous for it. _(This is the file-name list, not a table list — the easy one to miss.)_
6. **`internal/provision/postgres_step_integration_test.go:33`** — `stepItestTenantTables`, the hardcoded **table** list.
7. **`docs/architecture/schema-erd.md`** — same commit, enforced by `migration-policy.md` §1.
8. **No `tenant_id`** — `models_test.go:72` is a hard structural test. _Caveat: it only protects models registered in `TenantModels()`; a review table placed in `public` or a shared schema is invisible to it._
9. **`tenancy-data.md` §5 classification** — a required same-commit amendment. The row is **not** L1 (no E2EE payload); it is _an opinion record about an identified person, made by an identified party, stored by necessity and not by opt-in_ — the `tenancy-data.md:83-89` "L2 operational PII … by necessity, NOT by opt-in" posture. Leaving the table silent would make this the only tenant table with no declared class.
10. **`docs/architecture/table-schemas.md`** — the DDL of record, transcribed from the migration, not from this document.

**`ind_` schemas:** nothing extra technically — `EnsureTenantSchema` iterates `TenantModels()`. The consequence is a placement/product question, not a schema one, and it is **unresolved** (§4.4, §10.1).

---

## 6. D5 — Authorization

### 6.1 A new `reviewconfig` package, reusing `bookingconfig`'s authority vocabulary verbatim

Two independent reasons not to extend `Surface` to 8:

1. **Behavioural, decisive:** `AuthorizeWrite` denies `RoleConsumer` unconditionally (`NT-R2`/`NT-R8`). **The only writer of a review is a consumer.** Extending the shared enforcer would deny the feature's sole legitimate write on its first branch.
2. A `bookingconfig` surface is a row in a closed ticket matrix; overloading it with a non-config surface corrupts that contract.

New pure-domain `apps/core/internal/reviewconfig/`, **importing** `bookingconfig` for the authority types — the vocabulary is not duplicated, so a change to `Decision`/`DenialEvent` is a change here:

```
caller   bookingconfig.Caller        // :109-125
decision bookingconfig.Decision     // :152-158 (incl. AuditRead)
event    bookingconfig.DenialEvent   // :163-172
sink     bookingconfig.DenialSink    // :176-178
fake     bookingconfig.RecordingSink
emit     bookingconfig.EmitDenial    // :334-340
```

New and reviewconfig-local: `SurfaceReviewWrite = 1`, `SurfaceReviewRead = 2`, and a `ReviewTarget` carrying `BookingID`, `BookingConsumerID`, `BookingStatus`, `BookingSlotEnd` alongside the reused `Kid/OrgID/ProviderID/ResourceID`.

`reviewconfig` **must not** reuse `bookingconfig`'s unexported `deny()`, which hardcodes `Action: "booking_config.write.denied"`. It re-implements a 4-line local constructor with its own action names — exactly as `bookingconfig` did with `denyReason` (`reason.go:132-151`). The distinct action name is load-bearing: emitters must distinguish a review denial from a config denial.

### 6.2 The matrix

| Surface                           | Caller                                    | Target                            | Outcome                                                                                                                                                                                       |
| --------------------------------- | ----------------------------------------- | --------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Write**                         | unauthenticated                           | any                               | `401`, **no** denial audit                                                                                                                                                                    |
|                                   | `platform:admin`                          | any                               | `403 platform-read-only` (no break-glass exists)                                                                                                                                              |
|                                   | `org:admin`                               | any                               | `403 role-denied` — the tenant has no business writing a customer's rating                                                                                                                    |
|                                   | `provider` / `independent`                | any                               | `403 role-denied` — reviews are consumer-authored; a provider cannot rate its own customer, and this is a **distinct code** from a wrong-subject consumer so telemetry reads cleanly          |
|                                   | `consumer`                                | `ConsumerID != BookingConsumerID` | `403 not-owning-party`                                                                                                                                                                        |
|                                   | `consumer`                                | `kid` mismatch                    | `403 cross-tenant`                                                                                                                                                                            |
|                                   | `consumer`, own booking                   | not `completed` / window closed   | `422 not-reviewable`                                                                                                                                                                          |
|                                   | `consumer`, own booking                   | already reviewed (new key)        | `422 already-reviewed`                                                                                                                                                                        |
|                                   | `consumer`, own booking                   | bad body                          | `422 rating-invalid`                                                                                                                                                                          |
| **Read — aggregate**              | any authenticated, same `kid`             | any provider                      | `200` — **tenant-public**. No per-provider ownership check; a marketplace number is public in-tenancy. Subject only to the K floor. **No audit** (a public number read is not a disclosure).  |
|                                   | `platform:admin`, different `kid`         | any                               | `403 cross-tenant`                                                                                                                                                                            |
| **Read — one provider's reviews** | `provider`, own id                        | own                               | `200`, shaped **without** `consumer_id` (key-absence)                                                                                                                                         |
|                                   | `provider`, other id                      | other                             | `403 not-owning-party`                                                                                                                                                                        |
|                                   | `consumer`                                | any                               | `403 role-denied`                                                                                                                                                                             |
|                                   | `org:admin`, own org                      | any                               | `403 role-denied` — mirrors `AuthorizeReasonRead`'s "reason is provider-private **even inside one org**". An admin-enumerable rater list is a re-identification surface with no product need. |
|                                   | `platform:admin`, **same `kid` included** | any                               | `403 platform-read-only`                                                                                                                                                                      |
| **Read — my reviews**             | `consumer`                                | own                               | `200`, own rows only                                                                                                                                                                          |

### 6.3 The platform-read is stricter than the config precedent — a normative divergence

`AuthorizeReasonRead` allows a same-`kid` `platform:admin` read with `Decision.AuditRead`. **Reviews do not get that.** A review is a third party's statement about an identified person; B1's cross-tenant mandate is administrative support and does not extend to per-subject reputational data. A platform-side review viewer becomes a correlator the moment support asks _"which customers rate this provider low in TenantB"_ — `ADR-025:85` forbids persisting or logging it, and building the surface to answer it invites exactly that.

> **Normative: no platform-operator surface for individual review rows may be created, and `platform:admin` is denied on the aggregate read path too.** The tenant-public aggregate is visible to B1 only as a tenant-public number through the tenant's own surface.

This is a deliberate tightening of an established rule, so it needs a **named security acceptor** (§11 Q6).

### 6.4 Mass assignment

`ValidateReviewBody` reuses `bookingconfig`'s discipline but not its tables (its writable sets are config objects): writable is exactly `{rating, reason_code}`; anything else is `422 unknown-key`; anything on `isNeverWritable` (`allowlist.go:76-87`) is `422 privileged-key` — covering `id`, `provider_id`, `consumer_id`, `booking_id`, `org_id`, `created_at`, `kid`, `status`, and the `stripe_`/`payment_`/`token_`/`secret_`/`password_`/`approval_` families. `booking_id` and `provider_id` come from the **path**; `provider_id` is additionally re-derived from the booking row and checked against the path value, returning `403 not-owning-party` on mismatch — **a path/body disagreement is an attack signal, not a normalisation case.**

### 6.5 Status-code discipline

**No new HTTP status. `409` is considered and rejected:** the platform's error taxonomy is closed at `401`/`403`/`422`, and a duplicate submission is a state conflict expressible in the established validation channel with a machine-readable code as the discriminator. `verify` — whether the shared error envelope carries a `code` distinct from `message`; if not, that is a small envelope amendment and a dependency the reviewer should know.

**Three new reason codes only** (`already-reviewed`, `not-reviewable`, `rating-invalid`); the other 11 of `bookingconfig`'s 14 are reused verbatim. `rating-invalid` covers both an out-of-range rating and an out-of-vocabulary `reason_code` — the code count is telemetry surface, field-level detail belongs in the body, and client field-highlighting MUST come from a field discriminator rather than string-matching the code.

**Every 403/422 carries exactly one `DenialEvent` via `EmitDenial` before returning. `401` carries none** (`NT-R7`).

---

## 7. D6 — Retention

### 7.1 The row this feature needs

TKT-146's rule is explicit: a new data class **must add its own row** (`:100-102`). Proposed row label **`R8`, class `provider_reviews`** — the label is a proposal; the amendment is the matrix owner's to make, and this document assigns no ticket number.

| Field                 | Proposal                                                                                                                                                                                                                                                                                                                                                |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Class                 | A statement **about** an identified person **by** an identified party. Not R1-sense PII (no identity/contact field of its own) but not anonymous: it re-links rater to provider and booking for as long as it lives.                                                                                                                                    |
| **Window**            | **Booking terminal + 2 years, PROVISIONAL, explicitly unsourced.** Not a GDPR 3yr / PCI 1yr inheritance (R2's own correction: _"unsourced operational floor — NOT a PCI-DSS inheritance"_). The 2-year figure is a **product** argument (reputational staleness), which is exactly what "unsourced PROPOSED" denotes in TKT-146's vocabulary. `verify`. |
| **Execution**         | **NONE.** Every window is PROVISIONAL and no purge may execute on one (`:47`). The retention index is provisioned so the future deleter has a path; the deleter does not ship. A gate, stated not implied.                                                                                                                                              |
| **Onboarding**        | A tenant MUST be able to disable review collection **before** the row is created. A tenant that never enables reviews MUST accrue no rows and MUST NOT hold a K-suppressed empty aggregate. `verify` — new typed column (a DDL change, with the `org_settings` KV-shadowing rule at `allowlist.go:129-174` applying) or an existing key extended.       |
| **Proof of deletion** | Row-absence query + a `review.deleted` event restricted to the §8.4 allowlist. Verifier: `backend-qa`.                                                                                                                                                                                                                                                  |

### 7.2 "Erased but still counted"

**Deletion removes the row and the published aggregate is recomputed from surviving rows in the same operation. The aggregate is never "already published" in a stored sense** — this is the requirement compute-on-read (§4.2) satisfies.

- A materialized aggregate cannot honour per-row erasure without a decrement path, and a decrement path is a silent-drift bug generator.
- **Deletion is not recall, and the copy must say so.** The number has been served — to clients, possibly inside a 60s cache, and eventually into a search index. Under `ADR-026:§4`'s own doctrine (_"already-distributed bytes are not revocable"_), a previously served value is not retrievable. If a ranking index ever materialises the rating, it MUST be recomputed on write **and** delete with delete-only invalidation.

**The residual, quantified.** Erasure here is **arithmetic, not epistemic**: the consumer's rating is gone and the mean reflects only surviving rows; the consumer cannot detect their own erasure; a _co-observer_ who already suspects the consumer was the rater can infer it from the number moving. **Magnitude bound:** one review moves a 5-point mean by at most `1/(5n)`. At `K=3` that is ≤6.7% of scale; at `n≥20` ≤1%, below 1-decimal display rounding. **The K floor is therefore not only a re-identification control — it is the bound that makes arithmetic erasure sufficient**, and that is a second, independent reason it is not optional.

Rejected: recomputing over a _suppressed_ base (publish only a band, or freeze above a count) — it makes the public number untrustworthy, the one thing a trust signal must not be.

---

## 8. D7 — Moderation, abuse, audit

### 8.1 Moderation: there is none, and that is a consequence, not a gap

| Capability                                 | v1                       | Why                                               |
| ------------------------------------------ | ------------------------ | ------------------------------------------------- |
| Content filtering of review text           | **N/A — no text exists** | §1                                                |
| Report-a-review-for-content                | **N/A**                  | nothing to report                                 |
| Proactive sentiment/scam screening         | **N/A**                  | no text                                           |
| **Rating manipulation / aggregate gaming** | **Live problem**         | §8.2, §8.3                                        |
| Retaliatory low-rating campaigns           | **Live problem**         | §8.2                                              |
| Validity + volume enforcement              | **Live, shipped**        | `rating BETWEEN 1 AND 5`, closed enum, rate bound |

> **The honest sentence, which belongs in the design and in the product copy: the platform moderates the _validity and volume_ of ratings, not their _sentiment_.**

No surface may claim to review quality, screening, or filtering. A moderation claim over a field that does not exist is the defect `chat-messaging.md:873` rejects (pretending a scan seam exists where there is nothing to scan).

### 8.2 Sybil exposure — the honest bound, stated in the spec's own words

Under `ADR-025:29-37`, a human holding tenancies in N tenants has N unlinkable identities, and the platform cannot and must not detect that.

- **Primary control is economic, not technical:** a rating requires a completed, money-moving booking. Sybil cost is a real transaction per rating (ADR-008 capture, ADR-007 settlement). Strongest available property, free, and a consequence of §3.
- **Secondary: the K floor**, which bounds what a single rater can _reveal_, not what they can _do_.
- **Tertiary: the rate bound** (§8.3), per-identity by necessity.
- **TKT-165 (authenticated-IP velocity, `draft`) MUST NOT be used to deny a review write.** It is a non-blocking query-path fraud _signal_ by its own charter; wiring it into denial would make a draft, IP-derived, explicitly non-authoritative signal an enforcement gate, and would create a per-human correlation the per-identity rule disclaims.

> **What the platform cannot do, and MUST NOT claim it does: detect one human rating from many tenancies.** Stated as a limitation, not a bug.

**The honest bound, quotable in product and legal review:**

> _"Abuse resistance is proportional to the number of completed bookings behind a rating, not to the number of ratings. A 47-review average requires 47 completed bookings, and can be moved one full display step by a single hostile review. No control in this platform bounds per-human or cross-identity review volume."_

That sentence is true, defensible, and requires no filter. Anything stronger is a claim the substrate cannot support.

### 8.3 The rate bound that is honest **today**

The available counter is frozen at `Incr(kid, sub, ttl)` (TKT-153:107) — no provider dimension, no IP dimension, and no L2/L5 bucket may be conjured without an ADR amendment (`:112` decision (a)).

- The only expressible bound is **per-`(kid, sub)`** — per-identity, never per-human. That limitation is TKT-153's recorded Sybil assumption, inherited.
- **New Valkey key families for review writes are forbidden** until the counter port is amended; smuggling a dimension into `sub` is rejected by TKT-153 decision (a) and is not revisited here.
- **The numeric value is `verify`.** By TKT-153's own precedent, rate values belong to the floor-value owner (TKT-164 is that precedent), not to a feature design. This document states the _shape_ and declines the number.
- **What the bound is for, precisely so it is not oversold:** defence in depth, **not** the primary control. `UNIQUE(booking_id)` and the completion predicate already cap one identity at one review per completed booking. The rate bound's only remaining jobs are (a) capping write-path cost and (b) capping denial-audit volume.
- **Must not be cached** (§4.3). The 429 path uses the established fixed 60s `Retry-After` and `Cache-Control: no-store` precedent (TKT-153 NT-Q22); 429 emits no denial audit and never blocks synchronously.

### 8.4 Audit — the amendment this feature requires, owned by the audit lane

The TKT-143 allowlist is closed, its **content is unwritten** (`:63`), and the emitter matrix has **no review row**. Three amendments, owned by TKT-143 / TKT-150, **not** by this feature:

1. **New `resource_type`: `provider_review`.** Precedent: a new data class gets its own `resource_type` (`chat-messaging.md:1159`, the event→`resource_type` table).
2. **New actions, and they are not booking transitions:** `review.submitted`, `review.deleted`, `review.write.denied`, `review.read.denied`. Reviews MUST NOT be emitted under a `booking.*` action — the TKT-143 matrix derives from ADR-007 §2.3's transition table, and a review is not a transition. The matrix's explicit **no-emit terminal rows do not suppress `review.submitted`**; reviews sit outside that structure entirely.
3. **Metadata allowlist.** Permitted, closed: `tid` (opaque only, never the slug), `reason_code` (closed enum, no free text), `rating` (exact integer — the tenant-local `audit_log` MUST let a tenant auditor reconstruct what happened), `replayed` (boolean), `window_days` (config echo). **Forbidden:** any PII, any text, `consumer_id`, `provider_id` (canonical `resource_id` is the review id), `booking_id` as a metadata mirror, `actor_ip`, raw `sub`, `session_id`, the slug, and the raw `idempotency_key` (`idempotency_key_ref` = `sha256:hex` only).

**Why the rating value must be in the tenant-local allowlist:** the fixture rule is unknown-key-reject, emit refused, no partial write. Shipping a rating audit event against the _current_ allowlist is a hard refusal. That is a real, checkable gate, not a style point.

**ADR-024's B1 mirror, stated as a cost and not glossed:** the JetStream relay copies tenant audit into `public.b1_audit_events`, so `review.submitted` events become platform-visible. **This is not an `ADR-025:85` correlator** — the events are `tid`-keyed and carry no person reference, so they link no person across tenancies. It is still a widening of platform-visible surface, recorded as an accepted cost, with two consequences:

- **Do not put the exact rating in the mirror if a reduction is cheap** — but ADR-024 has no per-mirror field-redaction mechanism today, and that duty is already assigned to the TKT-126 Phase 4 relay owner. Recorded as a **follow-up for that owner, not invented here**; the alternative would be to specify a redaction mechanism that does not exist (`verify`).
- **The DROP TABLE asymmetry:** ADR-024's per-tenant offboard deletes a tenant's `audit_log`, but **cannot** remove that tenant's rows from `public.b1_audit_events`. Offboarding a tenant leaves its review counts in a platform table. This is a known accepted cost, recorded here so it is not discovered during an offboard.
- **Chat's mirror-granularity question is not answered here and MUST NOT be answered by analogy.** `chat-messaging.md:1147` asks whether per-message chat events belong in the cross-tenant mirror at all. Reviews sit at a coarse, low-volume, person-free granularity — a different case; the question stays open for chat.

---

## 9. D8 — Search, and D9 — client surfaces

### 9.1 What a ranking may consume

**Permitted — a tenant-side numeric tuple, computed in Go, never derived in the search tier:**

```
{ tenant_kid, provider_id, rating_state, rating_count, rating_mean_1dp,
  rating_buckets[5], as_of }
```

- `rating_state` is one of the **three** states (§4.6), carried explicitly. `unrated` and `insufficient` MUST be represented as an **absent** trust signal — a ranking MUST NOT impute `0`, MUST NOT treat them as equivalent to each other in the audit record, and MUST NOT silently rank on them (`search-pipeline.md:166` requires an explicit cold-start path).
- The tenant predicate is applied **at query time, never as a post-filter** (TKT-106c:21,40,49). A rating read outside the tenant predicate is a **data-breach class incident** on that ticket's own terms.
- **A rating from tenancy A MUST NOT rank provider P for a consumer in tenancy B**, even where `P.tenant_visibility ⊇ tenant_id` makes P visible there. Cross-tenant visibility is a _directory_ permission, not a _reputation_ permission. A provider with a 4.9 in TenantA and no reviews in TenantB is **unrated in TenantB** — and the copy and the ranking must both say so.
- **Never** a per-rater vector, a rating time series, a per-rater histogram, or any projection from which a rater can be isolated.

**What text can never be — structurally, not by policy.** The search tier receives only `{envelope, int8_vector, model_version}` (TKT-106c AC, ADR-018:21). So **even if a future amendment lands free text, that text is architecturally invisible to ranking.** This proves the two decisions are independent: the text posture is purely a display-and-moderation question, and no future search need can be used as an argument for adding text.

**What ranking does not get:** no text, no per-review sentiment, no "review velocity", no reviewer-identity-derived features, no cross-tenant reputation. Ranking weights are rubric policy — versioned, tenant-overridable, logged at Stage 6 with the rubric version and the `rating_state` the stage actually saw, so a ranking decision is reconstructible from the audit trail.

### 9.2 Client surface ownership

| Surface                                                                                                      | Owner                                                        | Notes                                                                                                                                                                                                                          |
| ------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Write** — post-completion prompt, submission, "my reviews", delete                                         | **TKT-155b** (consumer booking UX)                           | Already owns the consumer booking flow and the post-session moment; the review prompt is the same moment. Duplicating into 155a would fork the consumer surface. Blocked on TKT-155c, as 155b already is.                      |
| **Read (provider's own)** — the console's reputation block                                                   | **TKT-155a** (provider schedule console)                     | Same tenant, same K floor, three states.                                                                                                                                                                                       |
| **Read (consumer-facing)** — rating block on the provider profile / discovery card                           | **A new child of the TKT-155 parent. No such ticket exists** | Verified: no provider-profile ticket; `provider-profile.html` and TKT-011 are not client-surface owners. **This document does not invent a number** — the PM assigns it. `frontend-dev`, with `architect` owning the contract. |
| **Shared contract** — opaque idempotency mint, UTC storage/display conversion, no PII/user-refs/slug in keys | **TKT-155c**                                                 | A review submission is a **new intent** → **fresh** key. The engine ratifies enforcement, never the reverse.                                                                                                                   |

**Two design-debt items to route, not absorb:**

1. **`provider-profile.html:836-839` renders a hardcoded `4.9 (47 reviews)`.** It is a mock, and it is _wrong_ in a way that will survive into implementation if nobody says so: a bare mean, with no three-state handling and no K-floor suppression. A shipped profile that renders a fabricated number teaches consumers to trust a fabricated number. The profile-page owner must replace it with the §4.6 state machine. `verify` — owner of `docs/design/discovery/`.
2. **The `ind_{provider_id}` consequence has no client surface.** An independent provider's console will show a permanently `unrated` profile unless their front door is their only booking channel. The independent-provider onboarding copy owes them that sentence.

---

## 10. Review disposition — where architect and security disagreed

### 10.1 🔴 Unresolved conflict: the `ind_{provider_id}` correlator

| Pass      | Position                                                                                                                                                                                                                                                                                                                                                                     |
| --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Architect | A **product consequence**: an independent provider's reviews are receivable only from consumers of their own front door, because `ADR-025:29` puts only those identities in that schema. Onboarding copy owes them the sentence.                                                                                                                                             |
| Security  | A **security defect**: a `reviews` model in `TenantModels()` is automigrated into **every** `ind_` schema, accumulating reviews from consumers across every tenant the provider is visible in — _"a persisted cross-tenant correlator forbidden by `ADR-025:85`, held by a non-B1 party."_ The placement decision has a security consequence and **is not a schema detail.** |

**Both agree on the fact and differ on severity.** This document does **not** resolve it by assertion. It is §11 Q2, gated before the model is written, and it requires one of: (a) an explicit ruling that `ind_` reviews are single-tenancy by construction because the provider's front door is the only enrollment channel in that schema, with the invariant enforced rather than assumed; (b) excluding `ind_` schemas from `provider_reviews` provisioning; or (c) accepting the correlator with a recorded, reasoned exception. **Option (a) is only true if the invariant is enforced; today it is an assumption about onboarding.**

### 10.2 Convergences (no disagreement)

Both passes independently required: the completed-booking predicate as the primary structural control (§3.3) · per-identity-only bounds with no per-human claim (§8.2) · a new `resource_type` + allowlist amendment with 401-never / 403-422-exactly-one (§8.4) · no `review.*` emission piggybacked on the `COMPLETED` no-emit row · the K floor as mandatory · the ADR-024 B1 mirror recorded as accepted cost, not glossed · no "verified"/"screened" language over a field that does not exist.

Security's additional findings the architect's design does not answer, carried here as **unmitigated by design, disclosed**:

| Finding                                 | Status in this design                                                                                                                                                                                                                                                                                                                                                                              |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Retaliation via named authorship**    | §4.5 discloses it; **no mitigation exists** — there is no anonymity primitive anywhere in `ADR-025`. A provider who sees a rating, controls availability, and can decline bookings holds a working instrument against an identified person. The rate limiter bounds volume, not content. **This is a product ruling (§11 Q3), not a defect this document can fix.**                                |
| **Decline-on-dip (boycott instrument)** | A provider who dislikes a dip simply stops accepting bookings. No availability-quota commitment exists in the substrate (`verify`). Unmitigated; disclosed.                                                                                                                                                                                                                                        |
| **Pre-booking solicitation**            | A "rate your last provider" prompt for a booking the caller is not a party to is a standing 5-star-coercion surface. **Mitigated by construction** — §3's write path requires the caller to be the booking's consumer, and a rating request may only be emitted for a booking the caller is a party to.                                                                                            |
| **Selection effect**                    | The aggregate samples **booking survivors**, not experiences; a consumer who never re-books produces no negative review. The spec MUST NOT describe it as representative. Disclosed.                                                                                                                                                                                                               |
| **Small-N display steps**               | At n=3 one hostile review moves a 5.0 mean to 4.0. This is the K floor's second job (§4.2, §7.2).                                                                                                                                                                                                                                                                                                  |
| **Platform revenue incentive**          | **Corrected 2026-10-05:** this read "the platform keeps 0–15% booking fee + premium tiers". The booking fee is **tenant** revenue (`overview.md:22`) — platform stake is now indirect B2B volume→subscription; the **tenant** holds the per-transaction incentive and the ranking config. **Still a disclosure obligation, not a defect** — now the tenant's too. *(§11 Q8 → Q15; note below.)*    |
| **"Verified booking" framing trap**     | It upgrades "someone said 5 stars" into "we checked" — which §3.3's predicate **does** partially support (a real completed booking) and §8.2's per-identity limits **do not** (no fraud check). Copy must say _booking-verified_, never _identity-verified_.                                                                                                                                       |

> **Dated note, 2026-10-05 — the "Platform revenue incentive" row above was corrected, and the correction changes who this finding is about.** Recorded rather than silently patched, because a corrected conclusion left standing on a broken premise is worse than a marked-open one. Authority: the `TKT-093` two-merchant-of-record ruling (`overview.md:22`, "Each B2 tenant owns a marketplace instance").
>
> **1. What was false.** The row's premise — *the platform keeps 0–15% booking fee + premium tiers* — is no longer true. The booking fee is the **tenant's**: the tenant is merchant of record on the consumer charge, so it sets, keeps and refunds that fee (`monetization.md` §3.2; `marketplace-settlement-model.md` §2, §3.1). The premium tiers, the other half of the premise and the source of the "verified badge", are **UNRESOLVED** — owner **product**, `marketplace-settlement-model.md` §12.1 item 5. **Neither half of the original premise survives, so the inference drawn from it does not either.**
>
> **2. What survives, and why it is not weaker — only differently owned.** The finding's *category* holds: a party is commercially interested in a trust signal it cannot structurally verify, because this spec checks the value and bounds the volume (§3.3, §4.2) and never checks who the rater was. What changed is **which** party. The platform's stake is now **indirect and B2B** — better ranking → more paid bookings per tenant → tenant subscription and expansion revenue (`monetization.md` §1, §8) — which is real but no longer per-transaction. The **direct per-transaction incentive now sits with the tenant**: it keeps the booking fee on every consumer charge (`search-pipeline.md:174`), *and* it holds the ranking configuration, whose trust zone is "Server — tenant-scoped. Rubric overrides keyed on `tenant_id`" (`search-pipeline.md:165`). Interest and control are now in the **same hands**, where before they were split. Same severity; a different actor to disclose to and a different actor to answer Q15.
>
> **3. What this invalidates downstream, stated rather than patched.** Three things the old premise was carrying, none of which this document resolves:
> - **§12 Q15 is under-specified now.** It asks what *the platform* claims about a rating. Under the corrected premise the tenant also surfaces trust marks to consumers in its own front door, so the claim that needs bounding may not be the platform's at all. Q15 is left **unanswered and now known-incomplete**; widening it is **product + security**'s call, not this lane's.
> - **§11's obligation frame may be attributed to the wrong party.** §11 opens "each is a disclosure the platform owes _because of a decision it made_" (the §11 preamble). Where the surface is the tenant's white-label front door, the tenant made the pricing and ranking decisions and may be the owing party. This is a **scope question for §11 as a whole**, recorded here and not silently re-attributed — flagging it is the correction's job; re-scoping twelve obligations is not.
> - **The premium/badge coupling is now a sharper risk, not a dismissed one.** If the badge is rebilled to tenants, a party holding a per-transaction incentive purchases a trust signal — the concern this row already raised, with the actor swapped. The tenant-funded reading also puts the `TKT-103a` policy gate behind that purchase. Remains **UNRESOLVED, owner product**.
>
> **4. Disposition unchanged, with the reason restated.** The row still concludes **disclosure obligation, not a defect** — the store holds no free text and performs no fraud check, so there is no unsafe mechanism to remove, only a claim that must not overstate. That conclusion now rests on the tenant-and-platform chain in (2), not on the withdrawn platform-revenue premise.
>
> **5. Citation defect found while correcting, fixed here.** This row cited `§11 Q8` for the trust claim. §11's rows are `C1`–`C13`; the numbered list is §12, and its item 8 is the completion-sweep question. The trust claim is §12 **item 15**. Corrected to Q15 above. **Not caused by the 2026-10-05 ruling** — a pre-existing miscitation, recorded because it was found in the line being corrected and would otherwise have been left as a live wrong pointer.

### 10.3 The security verdict, restated

The pre-design verdict was **UNSAFE-AS-DRAFTED** on the assumption that free text with a moderation expectation was in scope. With §1's ratings-only ruling, the load-bearing objections dissolve by construction: no server-held text, therefore no `chat-messaging.md:1216` contradiction, no `envelopes` dependency, no `scan_status` false assurance, no standing decryption path over user content about a person. **What remains is the abuse and linkage surface, and it is disclosed rather than mitigated** (§8.2, §10.2).

---

## 11. Consumer-visible disclosure obligations

Under §1 these are not copy preferences — each is a disclosure the platform owes _because of a decision it made_.

| #   | When                       | Obligation                                                                                                                                                                                                           |
| --- | -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| C1  | The rating field           | **No comment box, no placeholder, no "optional note" affordance.** A disabled field is a false promise; the field is absent.                                                                                         |
| C2  | At submission              | _"Your rating is visible to the provider and to other people browsing this provider in this workspace."_                                                                                                             |
| C3  | At submission              | **Non-anonymity, stated positively, without hedging:** _"This is not anonymous. Your provider can tell that you rated them and when."_                                                                               |
| C4  | The rating field area      | **No moderation, screening, or review-quality language anywhere on the surface.** What the platform does is check the value and bound the volume.                                                                    |
| C5  | `unrated` / `insufficient` | "New provider" / "Not enough reviews yet" — never a mean over 1–2 rows, never a 0.                                                                                                                                   |
| C6  | `rated`                    | Mean, count, and — if shown — the distribution. The same number for every reader, always, including the reader who contributed.                                                                                      |
| C7  | On delete                  | Deletion removes the review and the provider's average is recomputed without it — **and deletion is not recall**: values already rendered, cached, or indexed are not retrievable.                                   |
| C8  | "My reviews"               | After deletion the entry is gone and a new rating on the same booking is permitted. Users are not told a review is permanent.                                                                                        |
| C9  | Privacy notice             | The row's `tenancy-data.md` §5 classification must state: an opinion record about a named provider, made by a named rater, retained under the §7.1 window, stored by necessity rather than by opt-in.                |
| C10 | Provider-facing            | The provider is told their ratings and reason codes are visible to the consumer population of their tenancy, and that deleting a review recomputes their average.                                                    |
| C11 | Independent providers      | Told that reviews can only come from consumers of their own tenancy, and therefore that their front door is their reputation channel.                                                                                |
| C12 | Cross-tenant directories   | A consumer browsing a provider visible from another tenancy is shown that provider's **own-tenancy** rating, with no hint another number exists. Not "rating unavailable" — their real, complete, in-tenancy number. |
| C13 | Trust-mark surfaces        | If any premium/"verified" affordance ever references bookings, it may say **booking-verified** and **MUST NOT** say identity-verified or fraud-checked.                                                              |

---

## 12. Open questions requiring a ruling

Ordered by decisiveness. **Q1–Q3 are gates: the feature is not implementable until they are answered.**

1. **The booking completion writer.** Who owns the `CONFIRMED → COMPLETED` writer, and does its trigger set include the quorum path, not only the manual provider mark? _Gate — blocks §3, and therefore everything downstream._
2. **The `ind_{provider_id}` placement ruling** (§10.1). Options (a) enforce single-tenancy-by-construction, (b) exclude `ind_` from `provider_reviews` provisioning, (c) accept the correlator with a recorded exception. _Gate — a security consequence, not a schema detail, and the model must not be written first._
3. **The audit allowlist amendment** (§8.4). Who amends the closed list with `resource_type=provider_review` and the four review actions, and does the B1 mirror carry the exact `rating` or a band? _Gate — an unaudited write is a defect, not a smaller slice._
4. **The K floor value.** §4.4 rules that a floor exists; the number is a product/legal input. Proposed `K = 3`. Also: is the rated provider's own console exempt (§4.6)?
5. **Attribution and retaliation posture** (§10.2). Attributed is the only substrate-possible option — no anonymity primitive exists. Does the platform accept a named-person retaliation surface, and does it want the pre-booking-solicitation and decline-on-dip risks disclosed in the terms?
6. **The `platform:admin` tightening** (§6.3) is a deliberate divergence from `AuthorizeReasonRead`. Security must accept it as a **named-acceptor** decision.
7. **The review write window.** `REVIEW_WINDOW` default 14 days, and is it configurable per tenant? Configurable means either a new typed column (DDL, with the `org_settings` shadowing rule) or a new closed-enum key — the schema owner's choice, not this document's.
8. **The completion-sweep question** (§2.1): a consumer whose session ended but whose booking was never explicitly marked is not reviewable. Is a sweep that completes confirmed-but-unmarked bookings past `slot_end` part of the engine prerequisite, or a separate product decision? (`verify` — `ADR-007` §2.4 defines the symmetric no-show grace timer but not a completion sweep.)
9. **The error-envelope shape.** Does the shared envelope carry a `code` distinct from `message`? If not, §6.5's three codes need an envelope amendment and the client cannot highlight fields without string-matching.
10. **The onboarding opt-out key** (§7.1): new typed column, or an existing key extended? A tenant that disables reviews must accrue no rows.
11. **The reason-code vocabulary** (§1.1): the eight proposed values, product-ruled. A closed set — changing it later is a data migration, not an edit.
12. **The aggregate read p95 budget** (§4.2) — the number that would trigger reconsidering materialisation, and the number a rebuild-from-source + drift monitor would be built against.
13. **`docs/design/discovery/provider-profile.html:836-839`** — who owns replacing the hardcoded `4.9 (47 reviews)` with the three-state render (§9.2)?
14. **Consumer→provider two-way rating** — confirmed out of v1 (§1.5). Confirm the deferral, because it is a real product request and the answer should be a decision rather than an omission.
15. **The platform's trust claim** (§10.2). What does the platform actually _claim_ about a rating? "Booking-verified" is supportable; "identity-verified" or "fraud-checked" is not.

---

## 13. Why this feature is cheap — the summary

§1 removes the only expensive part. Everything the substrate flagged as load-bearing — a scrub pipeline, the disclosure-consent question (ADR-030), the `envelopes` lifecycle gap, a moderation service, a free-text sanitizer, a K-anonymity problem for public free text — **does not exist in this design and is not created by it.**

What remains: one tenant table with two unique constraints, three CHECK/INDEX declarations, a closed enumeration, a compute-on-read aggregate with a floor, one pure-domain authz package reusing the established authority vocabulary, one reason code, and a documented three-state UI.

The two expensive prerequisites are both external to this design and both already owed: **the booking completion writer** (§2.1) and **the audit allowlist amendment** (§8.4). Neither is a reviews problem. **Both block it, which is the finding most worth attention.**
