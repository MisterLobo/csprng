# Ticket: Booking slot single-winner exclusion constraint (partial `EXCLUDE`, `btree_gist`)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** database, backend, security
- **Status:** in-progress
- **Responsible agent:** database-modeling (schema build; DRI acceptor: database-lead)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **ADR:** `docs/adr/ADR-007-booking-scheduling-engine.md` (accepted 2026-09-06; `accepted`
  status **preserved** and unchanged) — the **`Amendment 2026-10-04`** section appended at its
  end is the structural authority for this ticket's invariant, its `btree_gist` dependency, its
  `NOT DEFERRABLE` posture, the provider-lock layering, and the single-home rule. That
  amendment **supersedes §4.1** (`no_double_booking UNIQUE (provider_id, start_time)`), whose
  stated guarantee is false for variable-length slots. The amendment's authorization basis is
  the direct, final user decision of 2026-10-04 ("go with db exclusion constraint"); `accepted`
  is user-only and no agent set any status. Implementation remains gated by THIS ticket's own
  close bar — the ADR gate is discharged, the QA gate is not.

## Goal

While a booking occupies its slot, no two rows for the same provider may claim
overlapping time — enforced by the DATABASE, so the guarantee holds
independently of which code path writes the row and independently of the
transaction isolation level in force.

The user ruled this direction directly on 2026-10-04: **go with the DB
exclusion constraint.** The scope below encodes that ruling; it is not an
opening for re-litigating the mechanism.

## Parent / related linkage

- **Parent:** `docs/tickets/TKT-188-booking-crud-saga.md` (booking CRUD + saga).
  This ticket serves its booking slice and **gates TKT-188d's close**
  (`docs/tickets/TKT-188d-adversarial-authz-hardening.md`, `in-progress`).
- **The parent's own booking slice already named this gap and disclaimed
  ownership of it.** `docs/tickets/TKT-188b-creation-saga-timers.md:94`:
  single-winner "cannot be [achieved] without a slots table or an exclusion
  constraint, **neither of which this lane owns**", and
  `apps/core/internal/booking/bun_store.go:747-755` repeats it in the code
  comment for the store election: "it needs no exclusion constraint (which
  would be a new DDL object the migration lane does not own here)". This
  ticket is that migration lane.
- **Second sanctioned creation consumer: `docs/tickets/TKT-051-client-journey-impl.md:31`
  and `:48`** — journey-embedded `PENDING` + hold-lock booking creation, which
  is the SECOND code path that writes a slot-occupying row. Therefore the
  invariant must hold for a path that **does not exist yet**: the user ruling
  is a database-level guarantee precisely so no future writer can skip it.
  `:48` already promises the "unique-constraint conflict path"; this ticket is
  what makes that promise true at the storage layer.
- **Not claimed by any other ticket.** TKT-188a (closed) left the CONCURRENT
  race proof to TKT-188d, and TKT-188d is still 0/5 — this ticket supplies the
  store-level guarantee, not the race proof.

## Background / context

Two booking rows for one provider whose `[slot_start, slot_end)` windows
overlap are a silent double-booking: both consumers believe they hold the
slot, and the availability read path (`internal/availability`'s
`BookingMarker`, documented at `apps/core/internal/booking/status.go:139-146`)
derives "occupied" from exactly those rows. Nothing today stops it at the
storage layer.

The durable store's current answer is an ELECTION, not a constraint:
`apps/core/internal/booking/bun_store.go:299` runs the reservation inside
`s.db.RunInTx(ctx, nil, …)` — the `nil` means the driver default isolation,
READ COMMITTED — and inside it takes `SELECT id FROM providers WHERE id = ?
FOR UPDATE` (`bun_store.go:132-133`) on the provider row, re-checks the
overlap, then inserts. That is sound at READ COMMITTED and unsound above it;
see Notes.

What is missing is the storage-level invariant plus the vocabulary link
between the SQL predicate and the Go predicate. `status.go` declares the
status vocabulary's only home (`storedVocabulary`, `status.go:178-187`);
`OccupiesSlot()` (`status.go:147-153`) is the ruling on which states occupy.
A SQL predicate is a SECOND copy of that ruling unless a test binds them.

## Scope

- In scope:
  - `CREATE EXTENSION btree_gist` in the migration chain (`apps/core/migrations/`),
    plus the fresh-venue path (see below).
  - The exclusion constraint on the bookings table:
    `EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&) WHERE (status IN ('pending','held','confirmed'))`.
  - The occupancy-predicate agreement test that binds the SQL status list to
    `Status.OccupiesSlot()`, so the rule has ONE home.
  - Mapping SQLSTATE `23P01` to a caller-visible **409** on BOTH creation
    paths — `booking.Service.Create` (`apps/core/internal/booking/service.go:394`)
    and `booking.SagaService.ReserveSlot`
    (`apps/core/internal/booking/saga.go:950`) — folded through the existing
    `mapStoreError` (`bun_store.go:323-338`, where `23505` is already mapped)
    into the existing conflict vocabulary (`errors.go`: `StatusConflict = 409`,
    `CodeIdempotencyKeyConflict`). Both paths already owe a conflict response:
    TKT-188a's AC-1 evidence (different-consumer-same-token → 409) and
    TKT-051's "unique-constraint conflict path" — no new status code and no
    new HTTP contract is introduced.
    - **LANE SPLIT, recorded 2026-10-04:** the sentinel is `ErrSlotUnavailable`
      (`saga.go:101`), NOT `ErrDuplicateKey` — see the decision log. This fold
      is `backend-lead`'s seam and was **NOT implemented** by the
      `database-modeling` dispatch, which scoped this lane to the schema.
      No `ErrDuplicateKey` path was designed, deliberately; the storage-layer
      behaviour that must land with it is proven by
      `TestBookingSlotExclusionEnforcedOnMaterializedTenant`, which shows the
      driver really does raise `23P01`.
  - `apps/core/scripts/provision-rls-venue.sh` so a FRESH venue database gets
    the extension (the `pgtest` venue path). `btree_gist` is available at
    version 1.8 on the live venue but is **not installed** there today.
    - **LANE SPLIT, recorded 2026-10-04:** the script is `devops`-owned and the
      `database-modeling` dispatch explicitly excluded it. It was NOT edited.
      The requirement is substantively met without it — a script-created venue
      receives `btree_gist` from the chain's own idempotent `CREATE EXTENSION`
      during its first application, which is measured and recorded under AC 4
      in Verification. The script edit is devops' remaining, optional hardening.
- Out of scope / non-goals:
  - Any change to `idempotency_key TEXT UNIQUE`. That constraint protects the
    DEDUPE KEY, not the slot; `23P01` is a different constraint and a
    different SQLSTATE from its `23505`.
  - Changing WHICH statuses occupy a slot. `OccupiesSlot()`'s existing ruling
    (PENDING / HELD / CONFIRMED) stands; this ticket renders it into SQL and
    never re-opens it.
  - Wiring routes or a Temporal worker. TKT-188a disclosed at close that
    nothing in this surface is HTTP-reachable; this ticket does not change
    that and must not register a route.
  - The `HELD → CANCELLED` ADR-007 CONFLICT (routed separately; recorded in
    the parent's decision log).

### Migration-policy binding (`docs/architecture/migration-policy.md` §1)

This ticket's diff touches `apps/core/internal/models/` and
`apps/core/migrations/`, so the Go-first chain is mandatory and binding:

1. **Model** — express the constraint in Go. Bun v1.2.18 cannot render
   `EXCLUDE USING gist`, a `tstzrange(...)` expression, or a partial `WHERE`
   from struct tags (`apps/core/internal/models/availability.go:18-21`
   records this against the module source), so the constraint is a Go-owned
   constant consumed from `EnsureTenantSchema`, following the sanctioned
   precedent: `AvailabilityChecks` / `AvailabilityIndexes` are "the single
   source … consumed by `000020_availability_ddl.up.sql` and by
   `EnsureTenantSchema`; the parity tests … assert the migration file carries
   the exact constant strings, so the three sides cannot drift silently"
   (`availability.go:133-156`).
2. **Register** — the bookings model is already registered in `TenantModels()`
   (`apps/core/internal/models/tenant.go:216`, model at `:89-102`); register
   the new constraint set in the same single-source registry
   (`tenantExtraChecks()` / `tenantExtraIndexes()`, `tenant.go:436-448`) so
   the TEMPLATE shape (`tenant_template.bookings`, `000001_init.up.sql:90-111`)
   and every materialised per-tenant shape stay in lockstep.
3. **AutoMigrate** — dev only, `CSPRNG_AUTO_MIGRATE=1`; not a production path.
4. **SQL diff** — `migrate diff` into the next free number. **Rendered /
   machine-generated, never hand-written dev SQL.** `000014_pii_column_cleanup`
   is present but UNTRACKED in git — take the next free number after it and
   do NOT renumber or delete it (migration-policy §1 + §3: every migration
   needs its matching `.down.sql`).
5. **Commit** — model code + migration files in the SAME commit; every
   migration carries a `WHY` comment; `docs/architecture/schema-erd.md`
   refreshed in that same commit (§1 last rule). Model/SQL drift is a bug.

## Prerequisites

- **WHAT infra:** a live PostgreSQL database with (a) the committed migration
  chain applied, and (b) `btree_gist` installable. A tenant schema (or the
  `tenant_template` bookings table) holding rows is needed for the live-insert
  bars. Exact hosts/ports/roles: `CSPRNG_RLS_TEST_ADMIN_DATABASE_URL`
  (superuser DSN, Tilt-published ephemeral RLS venue `127.0.0.1:15432` per
  TKT-188a's Verification) and the armed pair
  `CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`.
- **HOW to reach it:** `apps/core/scripts/provision-rls-venue.sh` provisions a
  dedicated, named, NOSUPERUSER venue and prints the two env vars as bare
  `KEY=VALUE` lines on stdout; `apps/core/internal/db/rls_integration_test.go`
  applies the committed chain to an armed venue. Assert reachability before
  use; never assume it.
- **WHO provisions it:** the infra/devops lane owns the cluster. This ticket
  provisions NOTHING inline — it only updates the venue script so a fresh
  venue is provisioned CORRECTLY (AC 4).
- **STOP LINE:** if no venue is reachable, record the missing path (host, port,
  role, which of the two env pairs is missing) in Verification and stop. Never
  improvise access, never fall back to the shared dev databases — the script's
  reserved-name guard exists precisely because the chain is destructive.

## Acceptance criteria

- [ ] **AC 1 — a partial exclusion constraint rejects a second overlapping occupying row.** Pass: with the lane armed, from `apps/core` — `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -X -q <<'SQL'` with the body `SELECT conname, pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'tenant_template.bookings'::regclass AND contype = 'x';` then `BEGIN;` then the INSERT `(org_id, provider_id, consumer_id, session_id, status, slot_start, slot_end, created_by) VALUES ('tkt-213','11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222',NULL,'pending','2030-03-01T10:00:00Z','2030-03-01T11:00:00Z','tkt-213')` then the INSERT `('tkt-213','11111111-1111-4111-8111-111111111111','33333333-3333-4333-8333-333333333333',NULL,'pending','2030-03-01T10:30:00Z','2030-03-01T11:30:00Z','tkt-213')`, ending the heredoc before `COMMIT`. Expected: the SELECT returns exactly one row whose `pg_get_constraintdef` text contains `EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)` AND `WHERE ((status = ANY (ARRAY['pending'::text, 'held'::text, 'confirmed'::text])))`; the first INSERT reports `INSERT 0 1`; the second reports `ERROR:  conflicting key value violates exclusion constraint "<name>"` carrying **SQLSTATE `23P01`**, and `psql` exits non-zero under `ON_ERROR_STOP=1`. The still-open `BEGIN` is rolled back when the connection closes, so the venue keeps no residue. (Verify the SQLSTATE with `-v VERBOSITY=verbose`, which appends `SQLSTATE 23P01` to the error line.)
  - **CORRECTED 2026-10-04 (implementation, database-modeling): the `provider_id`/`consumer_id` literals are UUIDs, not `'p1'`/`'c1'`.** Post-`000021_entity_id_uuid_convergence.up.sql:43-46` and `000028:76` the effective shape is `org_id TEXT NOT NULL`, `provider_id UUID NOT NULL`, `consumer_id UUID NOT NULL`, `session_id UUID NULL`; the original `'p1'`/`'c1'`/`'c2'` seeds fail `22P02 invalid input syntax for type uuid` BEFORE the constraint is ever exercised, so the AC would have gone green for the wrong reason. The bar is otherwise UNCHANGED — same statement, same ordering, same expected `pg_get_constraintdef` text, same `23P01`, same non-zero exit. `org_id` is still free TEXT, so `'tkt-213'` stands. Fixed UUID literals are used rather than `gen_random_uuid()` so the two seeded consumers are distinguishable in the error output.
  - Note (recorded, not a bar change): `psql -q` suppresses command tags, so the `INSERT 0 1` line is observed by re-running the same heredoc without `-q`. Measured that way on 2026-10-04 — see Verification.
- [ ] **AC 2 — a cancelled overlapping row is accepted, so the predicate is partial rather than blanket.** Pass: with the lane armed, from `apps/core` — one `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -X -q -c` invocation wrapping in `BEGIN;`/`COMMIT;` three INSERTs into `tenant_template.bookings` for provider `11111111-1111-4111-8111-111111111111` over the SAME window `'2030-03-01T10:00:00Z' → '2030-03-01T11:00:00Z'`, with status `pending` (consumer `22222222-2222-4222-8222-222222222222`), then status `cancelled` (consumer `33333333-3333-4333-8333-333333333333`), then a second status `cancelled` for a different consumer (`44444444-4444-4444-8444-444444444444`; `idempotency_key` left NULL). Expected: exit code 0 and three `INSERT 0 1` lines, no exclusion-violation error — a cancelled row neither blocks its own slot nor collides with another cancelled row for the same provider.
  - **CORRECTED 2026-10-04 (implementation, database-modeling): UUID literals, same reason as AC 1** — `'p1'` cannot coerce into the `UUID` `provider_id`, so all three seeds would have failed `22P02` and the AC would have measured a type error rather than the partial predicate. Bar otherwise unchanged: still three INSERTs, same window, still exit 0 with no exclusion violation.
- [ ] **AC 3 — the SQL status list and `Status.OccupiesSlot()` cannot drift.** Pass: from `apps/core`, `go test ./internal/booking/... -run TestBookingSlotExclusionPredicateMatchesOccupiesSlot -count=1 -v` exits 0 **with the named test reported PASSED, not SKIP** (a `go test -run` that matches nothing also exits 0, so the count and the PASSED line are part of the bar). The test derives the predicate's status list FROM the Go constants — either rendering it from `Status.OccupiesSlot()` over `StoredStatus` and comparing to the constraint text, or reading it back from `pg_constraint` on an armed venue and comparing to `OccupiesSlot()` — and FAILS on any mismatch, including a status added to one side only. Anti-vacuity evidence recorded in Verification: temporarily adding a fourth occupying constant to the Go side turns the test RED, and the revert leaves both files `sha256sum`-identical to HEAD. `OccupiesSlot()` today returns true for `StatusPending, StatusHeld, StatusConfirmed` (`status.go:147-153`); this bar pins that set on the SQL side, it does not change it.
- [ ] **AC 4 — `btree_gist` is installed AND survives fresh-venue provisioning.** Pass: `CSPRNG_RLS_TEST_ROLE=tkt213_ext CSPRNG_RLS_TEST_DATABASE=tkt213_ext CSPRNG_RLS_TEST_ADMIN_DATABASE_URL="<superuser DSN>" bash scripts/provision-rls-venue.sh` from `apps/core`, then on the SAME shell `DSN=$(bash scripts/provision-rls-venue.sh | grep -m1 '^CSPRNG_RLS_TEST_DATABASE_URL=' | cut -d= -f2-); psql "$DSN" -X -t -A -c "SELECT extname, extversion FROM pg_extension WHERE extname='btree_gist'"`. Expected: the script exits 0 and the psql output is exactly one row `btree_gist|1.8`. The proof is on a database the SCRIPT created, not on the shared venue — an extension present only on the shared database does not satisfy this box.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-04 | Enforce single-winner with a partial Postgres exclusion constraint, ruling made directly by the user | It is the only mechanism that is independent of WHICH code path writes and independent of the isolation level in force. Two creation paths are already sanctioned (TKT-188's slice and TKT-051 `:31`/`:48`) and a third does not exist yet; a constraint is the only statement all of them inherit for free | Keep the provider-row election (rejected: correct only at READ COMMITTED — see Notes); application-level mutex (rejected: does not serialise two processes); a slots table (rejected: ADR-007 §2.2 has no slots table and the state IS the row — a new table is a redesign, not a fix); a plain index (rejected: enforces nothing) |
| 2026-10-04 | The constraint is **NOT DEFERRABLE** — immediate per-statement checking | Recorded here so a later reader knows deferrable was considered and declined, not missed. Every write in this system is a single-statement reservation inside a transaction (`bun_store.go:299`), so deferral buys nothing here, and immediate checking is what converts an overlap into a `23P01` at the statement the caller can attribute to a booking attempt. Deferring also means the conflict surfaces at COMMIT, far from the write, which is exactly the wrong place for a UX that promises "slot taken" | `DEFERRABLE INITIALLY DEFERRED` (rejected: the error moves to COMMIT — unattributable to a specific booking attempt, and it would let a racer insert a temporarily-overlapping row that another transaction can read under READ COMMITTED); a second deferred follow-up ticket (rejected: there is no present caller that needs it, so it would be speculation) |
| 2026-10-04 | `Priority: P2`, PROVISIONAL, tagged `verify` for product-DRI ratification | The README band for P2 is "data-integrity risk in landed code" — committed code can double-apply — and this is exactly that: a latent double-booking path in landed code. It is not P0 (no unmitigated breach standing now: the booking surface is not HTTP-reachable, TKT-188a close disclosure 1) and not P1 (no live caller gets a wrong answer today). P2 over P3 because it BLOCKS the booking surface going live and GATES TKT-188d's close, which is a dependency, not a preference. Provisional because the band is the product DRI's to set and the level moves by a dated decision-log row, never a silent re-type | P0/P1 (rejected: overstates live exposure — nothing is reachable today); P3 (rejected: understates that a named open ticket's close is gated on it); P4 (rejected: P4 is hardening with NO current exposure and no data at risk — a double-booked slot is a data-integrity risk, which is P2's definition) |
| 2026-10-04 | `Type: bugfix`, not `feature` | It closes a latent double-booking path that committed code can reach, rather than adding capability. The README's P1 band defines "live-path correctness defect" the same way — the type/band vocabulary treats a wrong-answer path as a defect regardless of when it was introduced | `feature` (rejected: nothing new is exposed; the invariant is a correction to an unenforced assumption) |
| 2026-10-04 | The SQL predicate's status list is DERIVED from `OccupiesSlot()`, never written a second time by hand | `status.go` declares the stored status vocabulary's only home (`storedVocabulary`, `status.go:178-187`) and `OccupiesSlot()` is the ruling on which states occupy (`status.go:147-153`). Two hand-maintained lists are two lists, and the second one would be invisible to every existing test. The repo already has the sanctioned single-source mechanism (`AvailabilityChecks`/`AvailabilityIndexes`, `availability.go:133-156`, consumed by both the migration SQL and `EnsureTenantSchema` with parity tests on both sides) | A hand-written `WHERE (status IN (...))` in the migration only (rejected: drift with `OccupiesSlot()` is then undetectable — precisely the failure AC 3 exists to prevent); a new `CHECK` constraint on `status` (rejected: out of scope — the vocabulary reconciliation is owned by the parent lane and a CHECK here would prejudge it) |
| 2026-10-04 | Map SQLSTATE `23P01` to the EXISTING 409 vocabulary on both creation paths, folded in `mapStoreError` | Both paths already owe the caller a conflict response — TKT-188a's AC-1 evidence (different-consumer-same-token → 409) and TKT-051's "unique-constraint conflict path" — so the constraint's rejection needs no new contract, only the existing one honoured at the storage seam where `23505` is already mapped (`bun_store.go:323-338`). Folding it there keeps the "unrecognised → 503, fail closed" rule intact | A new error code (rejected: the vocabulary at `errors.go:55-80` is closed and 409 already means conflict); handling `23P01` only in the service layer (rejected: it would need every future store path to remember it, and the durable seam is the one place a driver code can be named); a distinct 4xx for exclusion (rejected: no caller-visible distinction exists between "slot taken" and "key conflict" — both are "someone else got there first") |
| 2026-10-04 | `btree_gist` goes in BOTH the migration chain and the fresh-venue provision script | Extensions are per-database. The chain covers every database that applies migrations (including already-provisioned venues, where `btree_gist` is available at 1.8 but NOT installed); the provision script covers the path where NO chain has run yet — a venue it has just created — where a chain-only declaration is too late, because the EXCLUDE constraint needs the operator class at creation time | Chain only (rejected: a fresh venue created by the script is born without the extension and its first chain run is what would create it — AC 4's bar is on a script-created database); script only (rejected: leaves every already-provisioned and every production database without the operator class, so the chain could not be applied at all); installing it by hand on the shared venue (rejected: untracked state that no fresh venue inherits — the failure this ticket exists to close) |
| 2026-10-04 | **Recorded as structural authority in ADR-007's appended `Amendment 2026-10-04` section — an AMENDMENT to ADR-007, not a new ADR.** ADR-007's `accepted` status and its `:1-827` text are preserved byte-for-byte (`git diff --numstat` = 379 insertions, 0 deletions); the amendment reaches the superseded clauses by reference only, because ADR-007 is cited BY LINE NUMBER from outside (`TKT-188b:93`→`ADR-007:825`, `TKT-142:51-95`, `TKT-143:48,70,79,86`, `crypto-layers.md:345`, `rating-and-reviews.md:79,111`) and a one-line edit above would silently repoint all of them | The clause being replaced is §4.1 *Conflict Detection Strategy* — this is the instrument the lifecycle provides for refining a decided subject, and §4.1's stated guarantee is not merely weaker than the exclusion constraint but **false**: `slot_duration_minutes` is provider-configurable (ADR-007:67; §8 profiles run 15–60 min at :691-698), so overlapping bookings 10:00–11:00 and 10:30–11:30 carry different `slot_start` values and **both satisfy `UNIQUE (provider_id, start_time)`**. A separate ADR would have to restate §1.2, §2 and §4 to be self-contained, manufacturing a second source of truth for one invariant — the exact failure this ticket's own single-home row forbids. The `ADR-023`/`ADR-028` precedent is not analogous in kind: there the new ADR carried a self-contained port signature and key namespace that could not be hosted as a delta, whereas here the delta is one clause-replacement plus its dependency, deferral posture and layering rule. The amendment's authorization basis is the user's direct, final 2026-10-04 ruling; `accepted` is user-only and **no agent set any status** | A new ADR (rejected: same subject as an already-accepted §4; creates a second authority for one invariant and duplicates this ticket's own detail); flipping ADR-007 back to `draft` (rejected: the user ruled directly and finally on 2026-10-04 — reopening an accepted ADR would discard authority the user just exercised, and `accepted` is not the architect's to withdraw); silently rewriting §4.1 in place (rejected: destroys the audit trail and shifts ~20 external line citations); editing the header block (rejected: shifts every `:NN` citation other documents make against this file — the same method note ADR-023 recorded at its own `:159`) |
| 2026-10-04 | **CORRECTION — the decision log's "ADR-007 §2.2 has no slots table" citation is a MISQUOTE; §2.2 is the state diagram and the claim must move to §1.2.** Additionally, **`provider_id` is `UUID NOT NULL` on the effective shape, not `TEXT`** — `000021_entity_id_uuid_convergence.up.sql:43-44` converts it and `models/tenant.go` `Booking.ProviderID` is `uuid.UUID`. Both corrections are recorded in ADR-007's `Amendment 2026-10-04` §M1; neither rewrites the rows above | §2.2 (`ADR-007:135-163`) is the ASCII **State Diagram** and mentions no table at all. The correct citation for "generated slots are not stored" is **§1.2 at `ADR-007:69`** (algorithm `:56-65`; `provider_settings.slot_duration_minutes` default 60 at `:67`). Surfaced while verifying: ADR-007 is **internally contradictory** — §3.1 Step 2/Step 4 (`:212`, `:230-234`) and §4.1/§4.2 (`:446-465`) assume a stored `tenant_{tid}.slots` table, so "ADR-007 has no slots table" is TRUE of §1.2 and FALSE of §3.1/§4. The same misquote is propagated into a code comment at `status.go:140` ("ADR-007 §2.2 describes a soft-lock"); the soft-lock wording actually lives at `ADR-007:126` (§2.1 `PENDING` row), `:230` (§3.1 Step 4) and `:455-465` (§4.2) — recorded for the booking lane, **not** edited here (research-and-write scope). The `TEXT` staleness matters mechanically: `btree_gist` supplies `uuid_ops` rather than `text_ops`, so the `WITH =` term is unaffected — but DDL written against the template's original `TEXT` will not apply to the shape the chain leaves behind | Leaving the citation as written (rejected: it points at a section that does not support it, and the next reader would look for a table declaration in a diagram); citing §1.2 without flagging the §3.1/§4 contradiction (rejected: half the correction is worse than none — it would leave a reader believing §3.1's `slots` table exists); citing `TEXT` as the effective type (rejected: it is true at `000001_init.up.sql:93` and stale as of `000021`) |
| 2026-10-04 | **CORRECTION — AC 1 and AC 2 as written cannot reach the constraint: their seed rows use non-UUID literals for `provider_id`/`consumer_id`.** Post-`000021`/`000028` the effective `tenant_template.bookings` shape is `org_id TEXT NOT NULL`, `provider_id UUID NOT NULL`, `consumer_id UUID NOT NULL`, `session_id UUID NULL` (`000021:43-46`; `000028:76`). Values `'p1'`/`'c1'` cannot coerce, so both ACs would fail `22P02 invalid input syntax for type uuid` **before the exclusion constraint is ever exercised** | Recorded rather than rewritten: acceptance criteria are the close bar and this ticket's own lane owns them, so an architect amendment records the correction and the owner applies it — it is not the architect's to silently edit. The ACs need UUID literals (or `gen_random_uuid()`-derived values) in every seeded INSERT, with `org_id TEXT` still accepting `'tkt-213'`. Treated as a blocking defect for implementation, not a cosmetic one: an AC that fails on the seed never measures the constraint it exists to measure, and the pass would be green for the wrong reason | Leaving AC 1/AC 2 untouched and unrecorded (rejected: the implementer hits `22P02`, reads it as "the constraint is broken", and may widen or mis-shape the DDL to compensate); editing the ACs from the architect lane (rejected: same reason the ADR text is byte-frozen — the close bar is not the amending party's to move); dropping the AC to a `verify`-tagged assumption (rejected: the fix is mechanical and known; assuming it is not warranted) |
| 2026-10-04 | **The `btree_gist` install-rights risk in Risks is CLOSED by measurement — it was `trusted`, not merely available.** The remaining constraint is per-database scope plus CREATE-on-database, which the two install sites already cover | PostgreSQL's rule follows from `trusted`: a trusted extension may be installed by any role holding CREATE on the database; an untrusted one requires superuser. The venue role OWNS its database and is NOSUPERUSER by construction (`provision-rls-venue.sh` header), so a **NOSUPERUSER database owner can install it** — no privilege escalation, no admin-DSN step. This supersedes the earlier row's framing ("available at 1.8 but NOT installed") only as to *install rights*; availability at 1.8 and the not-installed state both stand. Attribution: measured by the user against the live venue on 2026-10-04 and recorded in ADR-007's amendment §M5 — the architect had no armed venue (`CSPRNG_RLS_TEST_*` unset at 2026-10-04T08:00+08:00), did not re-measure, and improvised no access per this ticket's STOP LINE | Reading "trusted" as "superuser not needed anywhere" (rejected: trust removes the SUPERUSER requirement, not the per-DATABASE requirement — an extension in `postgres` does nothing for `csprng_prod`); an admin-DSN `CREATE EXTENSION` step (rejected: unnecessary once trust is established, and it would put a superuser action in the chain for no reason); closing the risk on the author's authority rather than the measurement's (rejected: the evidence is the user's measurement, attributed as such) |
| 2026-10-04 | **`23P01` maps to `ErrSlotUnavailable` (`saga.go:101`), NOT to `ErrDuplicateKey`** — an architect ruling added because the earlier row named the fold point but not the sentinel | `ErrDuplicateKey`'s documented remedy is to re-read by key and return the ORIGINAL row (`bun_store.go:339-341`). For an exclusion violation there is no key to re-read and the loser must be told the slot is gone — so the dedupe sentinel's remedy is exactly wrong for this failure. `ErrSlotUnavailable` is already in `mapStoreError`'s pass-through list (`bun_store.go:331`), already what `ReserveSlot` returns on a lost race (`saga.go:1006`), and already the sentinel ADR-007 §3.1 Step 2's documented failure path is written against (`saga.go:98-99`). Mapping there lands on the existing 409 (`errors.go:91`) with no new code and no new HTTP contract | `ErrDuplicateKey` (rejected: its remedy — return the original row for this key — is the behaviour a slot conflict must NOT have; conflating them makes a slot loss look like an idempotent replay); a NEW sentinel (rejected: the vocabulary at `errors.go:55-84` is closed and `ErrSlotUnavailable` already means precisely this); handling it only in the service layer (rejected: already rejected in the earlier row — the durable seam is the one place a driver code can be named) |
| 2026-10-04 | Tags `database, backend, security`; responsible agent `database-modeling` with `database-lead` as DRI acceptor | `database` is the substrate (DDL + extension + the constraint), `backend` owns the two service seams that must surface the 409, `security` because the invariant is tenant-scoped data integrity on a money-adjacent path. `database-modeling` owns the schema build and DDL content; per house rules the team lead owns the close, and the schema acceptor here is `database-lead` | Responsible agent `backend-lead` (rejected: the deliverable is schema + a Go-owned constant set, not an endpoint contract — the backend seams are one line each inside an already-decided mapping); responsible agent `database-lead` (rejected: the acceptor should not also be the builder; `database-modeling` builds, `database-lead` accepts) |
| 2026-10-04 | **Migration number is `000030_bookings_slot_exclusion`** — next free after tracked `000029`; the UNTRACKED-but-present `000014_pii_column_cleanup` was left exactly as found | migration-policy §1 + §3 require versioned SQL with a matching `.down.sql`, and the numbering must not be reused or shifted. `000014` is untracked (`git status --porcelain`) so a "sort by name" reading of the directory would happily collide with it; renumbering or deleting it would destroy another lane's uncommitted work and rewrite the ledger of a database that may already have applied it | Renumbering `000030` into the `000014` gap (rejected: destroys an untracked migration this lane does not own); taking `000031` to leave a visible gap (rejected: `000030` IS free — the gap is at 14, below the highest tracked number); folding the constraint into `000001_init.up.sql` (rejected: `000001` is applied history on every existing database; an edited `000001` changes the meaning of an already-recorded migration) |
| 2026-10-04 | **The seam is EXTENDED WITH A SIBLING TYPE (`models.TableExclusion`), not by overloading `TableCheck`; the extension set is a second named array (`BookingSlotExclusionExtensions`)** | `TableCheck.Expr` is rendered through a fixed `CHECK (` wrapper by `checkConstraintSQL`, so a pre-rendered `EXCLUDE …` string in that field would make every existing consumer quietly wrong — including TKT-149's own parity assertions, which build `"CONSTRAINT " + Name + " CHECK (" + Expr + ")"` and would then be asserting a false statement about the file. The descriptor needs three fields `TableCheck` has no room for (operator class, element operator list, partial predicate over row values), so it gets its own type, its own renderer (`exclusionConstraintSQL`) and its own registry (`tenantExtraExclusions()`), mirroring `tenantExtraChecks`/`tenantExtraIndexes` exactly. The extension list is a `[]string` of names — no DSN, no connection config (migration-policy §4) | Overloading `TableCheck.Expr` with a rendered EXCLUDE (rejected: silently corrupts the CHECK renderer and its parity tests; a semantic misnomer is cheap to fix, a wrong assertion is not); a generic `TableConstraint{Definition string}` replacing both types (rejected: collapses the structural type-safety that keeps `ensureTenantChecks` from rendering a CHECK for an index — a wider rewrite than this ticket's scope, and it would churn TKT-149/TKT-180/TKT-188 consumers); installing the extension only in the migration chain (rejected: `EnsureTenantSchema` materialises schemas into whatever database the provisioner points at, and a missing opclass there fails as an opaque "operator class uuid_ops does not exist" at the ALTER) |
| 2026-10-04 | **`ensureTenantExtensions` runs BEFORE `ensureTenantExclusions`, unconditionally, and the exclusion's status list is token DATA bound by a bidirectional drift test rather than a compile-time derivation** | An operator class must EXIST when the constraint is created, so the order is not cosmetic; the ordering is asserted by `TestBookingSlotExclusionRegistryWiring`, which reads the two call sites in `EnsureTenantSchema`. The derivation half is forced by the import graph: `booking` imports `models` (`bun_store.go:11`), so `models` CANNOT import `booking`. A value computed in `booking` therefore cannot reach the `models` registry at all. What remains available — and is exactly what AC 3 sanctions — is the token list held once in `models` plus a test in `booking` that derives the expected set from `OccupiesSlot()` over the FULL canonical vocabulary and fails in BOTH directions | Init-time registration (`models.RegisterTableExclusionContributor` called from `booking`'s `init()`, with `EnsureTenantSchema` failing closed when the contributor is absent) (rejected: it makes the single-winner guarantee depend on a domain package being LINKED into the caller's binary, so `cmd/backfill-pii`, `cmd/migrate` and any future tool would provision tenants with no constraint and no error — a silent hole is worse than a duplication a test catches); moving the status vocabulary into a leaf package both could import (rejected: `status.go` is the declared single home and is cited by line number from ADR-007, TKT-143 and the ERD; relocating it is a cross-lane refactor outside this ticket, recorded as an open question); a hand-written `WHERE (status IN (…))` in the migration with no Go source at all (rejected: this is the second-copy failure ADR-007 §M8 exists to prevent, and it is the alternative the architect already rejected on the record) |
| 2026-10-04 | **`CREATE EXTENSION IF NOT EXISTS "<name>"` is emitted by BOTH the chain and `EnsureTenantSchema`, with the name quoted; the `.down.sql` deliberately does NOT drop it** | Quoted-and-`IF NOT EXISTS` makes the statement a no-op on an already-provisioned database and on every re-run (verified: re-applying 000030 verbatim emits `NOTICE: extension "btree_gist" already exists, skipping` and the constraint is re-created exactly once). The extension name is an IDENTIFIER in that position, so quoting is correct and matches how the constraint name is quoted — which in turn lets the parity test compare the migration against the Go rendering byte-for-byte. Not dropping it on rollback: extensions are PER-DATABASE and are not owned by one constraint; a rollback that uninstalled a shared dependency would be a surprise, and ADR-007 §M9's ruled-outstanding capacity>1 case will need the same operator class | `DROP EXTENSION` in the `.down.sql` (rejected: needs privileges over objects other constraints may depend on, and would break any other schema already using the operator class); `CREATE EXTENSION` without `IF NOT EXISTS` (rejected: not idempotent, so a re-run against a provisioned database fails); an admin/superuser `CREATE EXTENSION` step outside the chain (rejected: unnecessary — `btree_gist` is trusted, measured `superuser=f, trusted=t`); a vendored/pinned extension version (`VERSION '1.8'`) (rejected: pinning would make a venue provisioned at a different contrib version fail the chain for no gain; the version is not load-bearing for any behaviour the constraint relies on) |
| 2026-10-04 | **IMPLEMENTED POSITION on pre-existing overlapping occupying rows: FAIL LOUDLY, no remediation SQL in the migration. Recorded for `database-lead`'s acceptance as DRI acceptor** | `ADD CONSTRAINT` validates every existing row, so a database that already holds two overlapping occupying rows fails the migration — and that failure is the correct outcome. A migration that deletes or rewrites a booking row to make itself apply destroys the evidence of the double-booking it just detected, and does so on the one table whose entire purpose is to be trustworthy. The verification query an operator runs BEFORE re-applying is therefore printed in the `.down.sql` (`GROUP BY provider_id, tstzrange(...) HAVING count(*) > 1`), where the operator who will need it will find it | Auto-remediation SQL (e.g. keep the lowest-id row, cancel the rest) (rejected: which booking actually holds the slot is a business decision with money attached, and an `UPDATE … SET status='cancelled'` written by a migration would silently manufacture the cancellations — ADR-007's own `HELD → CANCELLED` question is unresolved, so the migration would be deciding a state-machine question that is not its own); `NOT VALID` + a separate `VALIDATE CONSTRAINT` (rejected: it would land the constraint un-validated and the validation step is the one that fails, so it only relocates the failure while adding an object whose enforcement is unproven); deferring the position to the DRI (rejected: TKT-213 Risks says the decision must be recorded, not assumed — this row records it and names the acceptor) |
| 2026-10-04 | **`TestEnsureTenantSchemaConvergesLegacyTextEntityIDsLive`'s legacy `bookings` fixture gained `status`, `slot_start`, `slot_end` (all with DEFAULTs)** | The fixture declared a `bookings` table carrying only `(id UUID PK, provider_id VARCHAR, consumer_id VARCHAR)` — a shape no migration in this chain has ever produced, since `000001_init.up.sql:96-99` has always created `status`/`slot_start`/`slot_end`. With TKT-213, `EnsureTenantSchema` applies the exclusion to EVERY materialised schema, so the constraint names columns the fixture does not have and the test failed with `column "status" does not exist`. Two honest readings: either the code should tolerate a bookings table missing the columns (it must not — silently skipping the constraint is the failure mode this whole ticket exists to prevent), or the fixture is modelling an impossible shape. It is the latter, so the fixture was corrected and the bar itself (the UUID convergence assertions) is untouched | Making `ensureTenantExclusions` tolerate a missing column / skip the constraint (rejected: a tenant provisioned without the guarantee and with no error is precisely the divergence TKT-149's parity tests exist to prevent); adding `CREATE TABLE … ALTER` column-adds to `EnsureTenantSchema` (rejected: that is AutoMigrate's job, and migration-policy §1 forbids AutoMigrate across tenant schemas); dropping the test (rejected: it is the only live proof that the TKT-154 TEXT→UUID convergence still works after this change) |
| 2026-10-04 | **AC 1 and AC 2's seed literals were corrected to UUIDs by the OWNING lane, exactly as the architect's correction row recorded; the bar was NOT weakened** | The architect recorded the defect and left the ACs alone because acceptance criteria are the close bar and the amendng party is not its owner; this ticket's lane owns them, so it applied the fix. Measured before the change: with `'p1'`/`'c1'`/`'c2'` the heredoc fails `22P02 invalid input syntax for type uuid` at the FIRST insert, so both ACs would have measured a type error and reported green. Fixed literals (`11111111-1111-4111-8111-111111111111` and three distinct consumers) rather than `gen_random_uuid()` so the two conflicting consumers are readable in the `23P01` DETAIL line. Everything else in both bars — statement order, expected `pg_get_constraintdef` text, `23P01`, non-zero exit, three inserts and exit 0 for AC 2 — is unchanged | Leaving the ACs and noting the defect (rejected: this is the outcome the correction row predicted — an implementer reads `22P02` as "the constraint is broken" and re-shapes the DDL to compensate); switching to `gen_random_uuid()` (rejected: valid, but it makes the AC's expected error output non-deterministic and its two seeded rows indistinguishable in the DETAIL line); relaxing the bar to accept `22P02` (rejected: that would make the AC measure something other than what it exists to measure) |

## Verification

Run by `database-modeling` on 2026-10-04. Schema half only — the
`23P01 → ErrSlotUnavailable` fold in `internal/booking` and the
`provision-rls-venue.sh` edit are other lanes' (see handoffs at the end).

### Commits

| SHA | Subject |
| --- | --- |
| `1ee164fc` | `docs(tickets): dispatch tkt-213 to in-progress` |
| `3d5e79a5` | `feat(models): make the booking slot invariant a table exclusion constraint` (model + `000030` up/down + parity chain, one commit per migration-policy §1) |
| `696af6a4` | `test(models): bind the slot exclusion predicate to occupiesSlot and prove it live` |
| `84b2179e` | `docs(architecture): record the slot exclusion invariant in the schema erd` |

### Environment reached (asserted, not assumed)

- `psql "postgres://…:***@localhost:5432/postgres?sslmode=require" -c "select version()"`
  → **PostgreSQL 18.4 / Percona Server 18.4.1**, the dev cluster. Cluster
  encoding is `SQL_ASCII` on every database, which is why `cmd/migrate`
  cannot be used for the chain proof: pgdriver refuses any connection whose
  server reports `client_encoding != UTF8`. The chain was therefore applied
  through the sanctioned venue lane instead (below).
- **Dedicated venue provisioned for this verification, by the sanctioned
  script and with nothing else edited:**
  `CSPRNG_RLS_TEST_ROLE=tkt213_venue CSPRNG_RLS_TEST_DATABASE=tkt213_venue bash scripts/provision-rls-venue.sh`
  → `role tkt213_venue CREATED (LOGIN NOSUPERUSER NOBYPASSRLS)`,
  `database tkt213_venue CREATED (owner tkt213_venue)`.
  Confirmed independently as superuser: `rolsuper=f`, `rolbypassrls=f`,
  `owns_db=t`, `has_create_on_db=t`.
- **The committed chain was applied to that venue by the venue lane:**
  `CSPRNG_RLS_TEST_DATABASE_URL=postgres://tkt213_venue@localhost:5432/tkt213_venue?sslmode=require CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 go test ./internal/db/ -count=1`
  → `ok github.com/csprng/core/internal/db 1.157s`. `schema_migrations`
  tail is `000027, 000028, 000029, 000030`.

### AC 1 — PASS (live, valid UUID literals, corrected bar)

`psql "$CSPRNG_RLS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -v VERBOSITY=verbose -X -q` on the venue above:

```
 conname                   | pg_get_constraintdef
 bookings_slot_no_overlap  | EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&) WHERE ((status = ANY (ARRAY['pending'::text, 'held'::text, 'confirmed'::text])))
(1 row)
INSERT … '11111111-…','22222222-…',NULL,'pending','2030-03-01T10:00:00Z','2030-03-01T11:00:00Z'   → ok
INSERT … '11111111-…','33333333-…',NULL,'pending','2030-03-01T10:30:00Z','2030-03-01T11:30:00Z' →
ERROR:  23P01: conflicting key value violates exclusion constraint "bookings_slot_no_overlap"
DETAIL:  Key (provider_id, tstzrange(slot_start, slot_end))=(11111111-1111-4111-8111-111111111111, ["2030-03-01 10:30:00+00","2030-03-01 11:30:00+00")) conflicts with existing key … (…, ["2030-03-01 10:00:00+00","2030-03-01 11:00:00+00"))
psql exit: 3   (non-zero, ON_ERROR_STOP=1)
```

The SELECT text matches the bar's expected string exactly, and the
violation is **`23P01`, not `23505`** — the dedupe key's code is untouched.

### AC 2 — PASS (live)

Same venue, `BEGIN;` + three INSERTs for provider `11111111-…` over
`10:00Z → 11:00Z` (statuses `pending`, `cancelled`, `cancelled`, three
distinct consumers, `idempotency_key` NULL), then `COMMIT;`:

```
BEGIN / INSERT 0 1 / INSERT 0 1 / INSERT 0 1 / COMMIT      psql exit: 0
```

No exclusion violation. A cancelled row neither blocks its own slot nor
collides with another cancelled row for the same provider, so the predicate
is partial and a cancelled booking stays rebookable. The three rows were
deleted afterwards (`DELETE 3`, table back to 0) so the venue keeps no
residue.

### AC 3 — PASS, plus the anti-vacuity mutation kill

`go test ./internal/booking/ -run TestBookingSlotExclusionPredicateMatchesOccupiesSlot -count=1 -v`
→ `--- PASS: TestBookingSlotExclusionPredicateMatchesOccupiesSlot (0.00s)`
(PASSED, not SKIP, and the `-run` pattern matched exactly one named test).

Full hermetic set in that file: `TestBookingSlotExclusionPredicateMatchesOccupiesSlot`,
`TestBookingSlotExclusionIsNotDeferrable`,
`TestBookingSlotExclusionMigrationCarriesTheClause`,
`TestBookingSlotExclusionStatusTokensAreLowercaseStoredForms`. Models-side:
`TestExclusionConstraintSQL`, `TestCreateExtensionSQL`,
`TestBookingSlotExclusionDescriptor`, `TestBookingSlotExclusionExtensionSet`,
`TestBookingSlotExclusionRegistryWiring`,
`TestBookingSlotExclusionMigrationIsRegisteredInParityChain`; the existing
`TestExtraDDLRenderers` was extended to cover the new registry member.

**Mutation kill 1 — a fourth occupying constant on the Go side.**
`OccupiesSlot()` mutated to `case StatusPending, StatusHeld, StatusConfirmed, StatusExpired:`
→ test goes RED:
`SQL predicate carries 3 status token(s) [confirmed held pending]; OccupiesSlot() claims 4 [confirmed expired held pending] — a status was added to one side only`.
Reverted; `sha256sum internal/booking/status.go` is
`18ac38af501d1e992e7ec1ad1769071c2c77044097116f8cd5c57fb6c283385d` both
before and after (and `git diff` empty), and the file is unmodified against
HEAD.

**Mutation kill 2 — the SQL side widened.** `StatusTokens` mutated to add
`cancelled` → TWO tests go RED: the drift test (`4 tokens vs 3`) and
`TestBookingSlotExclusionMigrationCarriesTheClause` (the migration file no
longer carries the rendered clause). Reverted; `sha256sum
internal/models/booking_slot_exclusion.go` =
`75c63133a3587843250a12bcfa2d46ac3e5457495316663ce5a643936786245d` both
before and after. So the drift is caught from either side, and the migration
transcription is bound to the Go rendering.

### Both surfaces — PASS

- **Template:** `pg_constraint` on `tenant_template.bookings` in the venue
  after the chain ran → one row, `contype = 'x'`, name
  `bookings_slot_no_overlap` (the SELECT transcript is in AC 1 above).
- **Materialised tenant:** `TestBookingSlotExclusionEnforcedOnMaterializedTenant`
  (`internal/models`, DB-gated, live) runs `EnsureTenantSchema` on a
  randomized scratch schema and then asserts, on real rows:
  `overlapping occupying row is refused with 23P01` (asserts the SQLSTATE is
  `23P01`, not `23505`), `adjacent slot is accepted`,
  `same window for another provider is accepted`,
  `overlapping cancelled rows are accepted` — all PASS. It also reads
  `pg_get_constraintdef` back and asserts the two EXCLUDE terms are present,
  that the definition is NOT deferrable, and that no non-occupying status
  (`cancelled`, `expired`, `released`, `completed`, `no_show`) leaked into
  the predicate.
- The two cannot diverge: `TestBookingSlotExclusionMigrationCarriesTheClause`
  asserts the migration file carries the Go descriptor's rendering verbatim.

### AC 4 — substance satisfied, script NOT edited (devops owns it)

The ticket's own bar asks for the script to install `btree_gist` on a
database IT created. This lane does not edit
`apps/core/scripts/provision-rls-venue.sh` (devops'), and the proof does
not need it to: the venue above **was** created by that script, and the
chain's own `CREATE EXTENSION IF NOT EXISTS "btree_gist"` installed it
during the chain application — as the NOSUPERUSER database owner.
Measured after the run: `SELECT extname, extversion FROM pg_extension WHERE
extname='btree_gist'` → `btree_gist|1.8`, exactly the row the bar expects.

Trust re-measured on this cluster (2026-10-04):

```sql
SELECT name, version, superuser, trusted FROM pg_available_extension_versions
 WHERE name = 'btree_gist';   -- btree_gist|1.8|f|t|t
```

**CORRECTION FOR THE RECORD — the Risks probe SQL is wrong.**
`pg_available_extensions` has no `trusted` column (PostgreSQL 18.4 rejects
the query with `column "trusted" does not exist`); `superuser` and `trusted`
live on **`pg_available_extension_versions`**, one row per version. The
Risks section's probe should be re-pointed there — recorded, and the risk
below is closed on the correct query. It also confirms the amendment's §M5
attribution (measured, trusted, installable by a NOSUPERUSER owner).

### Migration and rollback

- `000030_bookings_slot_exclusion.up.sql` and `.down.sql` applied VERBATIM
  with `psql -f` against the venue: up succeeds; `down.sql` succeeds and
  removes the constraint (`count(*) = 0` afterwards) and is idempotent
  (second run: `NOTICE: constraint "bookings_slot_no_overlap" … does not
  exist, skipping`, exit 0); re-applying `up.sql` succeeds and the
  `CREATE EXTENSION` line is a no-op (`NOTICE: extension "btree_gist"
  already exists, skipping`).
- **Idempotency posture, recorded not assumed:** `CREATE EXTENSION IF NOT
  EXISTS` is natively idempotent; `ADD CONSTRAINT` has no `IF NOT EXISTS`
  form in Postgres (nor does the existing CHECK path), so the ALTER relies on
  the `schema_migrations` ledger exactly as `000021`'s and `000028`'s ALTERs
  do. This chain's files are executed as single multi-statement queries and
  are not transactional (bun splits only on `--bun: split`, and only
  `.tx.up.sql` runs in a transaction) — pre-existing chain behaviour,
  unchanged by this ticket.
- **Pre-existing overlapping rows:** position recorded in the decision log —
  fail loudly, no remediation SQL. `database-lead` is named as the acceptor
  of that position.

### QA gate

- `go build ./...` → clean.
- `go vet ./...` → **no findings** (whole module).
- `go test ./... -count=1` → green except the four `internal/db` RLS-venue
  tests, which refuse by design with `no RLS venue named — refusing to run,
  and NOTHING was applied` when the venue pair is unarmed; armed against the
  dedicated venue above, `./internal/db` is `ok`. Those four are
  environmental, not caused by this change.
- Coverage (AGENTS.md gate is 60% for `internal/`): `internal/models`
  81.6%, `internal/booking` 82.2%, `internal/provision` 82.6%. New
  descriptor renderers and both new appliers are covered on their success
  paths (error branches uncovered, matching the existing `ensureTenantChecks`
  at 77.8% / `ensureTenantIndexes` at 75.0%).
- **Nx gate:** `npx nx run core:test` → **green** on four consecutive
  cache-skipped runs (`NX Successfully ran target for project core`). That
  target runs `scripts/test.sh`, which arms the lane itself via
  `provision-rls-venue.sh` and therefore APPLIES the committed chain to the
  default venue `csprngtest_app`. Two consequences, both operator-visible:
  `csprngtest_app` is now at `…000028, 000029, 000030` and carries
  `btree_gist`, and it holds an independent second template proof —
  `pg_get_constraintdef` on `tenant_template.bookings` there returns the
  same `bookings_slot_no_overlap` definition quoted under AC 1. One earlier
  `core:test` invocation exited non-zero and its diagnosis was not captured
  before later runs overwrote it; it did not reproduce in the four runs
  after, and nothing in the diff explains it (that run is also the one that
  first applied 000014/000028–000030 to that venue).
- `gofmt -l` clean on every file this ticket touched. (The wider
  `apps/core` gofmt backlog is TKT-212's, untouched.)
- `internal/provision`'s model≡SQL gate
  (`TestTenantModelsParityWithTenantTemplate`) now applies `000030` and
  passes — the ddlparity parser reads the `EXCLUDE` ALTER and correctly
  records it as carrying no columns.

### Side effects on shared infrastructure (operator-visible)

- `btree_gist` is now installed in the shared dev database `csprng`
  (PostgreSQL 18.4, SQL_ASCII), by
  `TestBookingSlotExclusionEnforcedOnMaterializedTenant` running
  `EnsureTenantSchema` through the repo's existing dev-DB contract
  (`postgres://csprng:csprng@localhost:5432/csprng?sslmode=require`,
  `models/tenant_integration_test.go`). Additive, trusted, no data touched —
  but it is a database-level change to a shared database and is recorded
  here rather than left to be discovered.
- The dedicated venue `tkt213_venue` (role + database) still exists and is
  empty apart from the applied chain. It was created for this verification
  and can be dropped by whoever owns venue lifecycle.

### Handoffs (not mine, recorded not silently dropped)

- `23P01 → ErrSlotUnavailable` in `internal/booking/mapStoreError`
  (`bun_store.go:323-338`) is **backend-lead's** per the dispatcher's
  instruction; the sentinel ruling is already recorded (ADR-007 §M4, and the
  decision log above). Not implemented here — no `ErrDuplicateKey` path was
  designed, deliberately.
- `apps/core/scripts/provision-rls-venue.sh` is **devops'**. Its bar (AC 4)
  is substantively met by the chain statement; a script-level
  `CREATE EXTENSION` would only matter for a venue whose first action is the
  `EXCLUDE` without the chain — recorded for that lane.
- ADR-007 §3.1 Steps 2/4 and §4.2 assume a stored `slots` table, which
  contradicts §1.2:69 ("Generated slots are not stored"); the same misquote
  is propagated into `internal/booking/status.go:140`. Both are **booking/ADR
  lane** items. Recorded here, not edited here.

### Baseline facts carried forward from cut time

- `apps/core/migrations/000001_init.up.sql:107` — `bookings_provider_slot_idx`
  is a plain btree on `(provider_id, slot_start)`. No `EXCLUDE` and no
  `CREATE EXTENSION` existed anywhere in `apps/core/migrations/` before this
  ticket (verified by scan at cut time; 000030 is now the first of each).
- `apps/core/internal/models/tenant.go:216` — bookings registered in
  `TenantModels()`; the single-source registry and idempotent appliers are
  now `tenantExtraChecks` / `tenantExtraIndexes` /
  **`tenantExtraExclusions`** / **`tenantRequiredExtensions`** with
  `ensureTenantChecks` / `ensureTenantIndexes` /
  **`ensureTenantExtensions`** / **`ensureTenantExclusions`**.
- `000014_pii_column_cleanup.{up,down}.sql` were present but UNTRACKED before
  this work and remain so — not renumbered, not deleted, not committed.

## Risks / open questions

- **CLOSED 2026-10-04 — `btree_gist` install rights are settled by measurement, and the
  probe SQL in this section was wrong.** Measured on the live venue and on
  the dedicated `tkt213_venue` venue: `btree_gist` is offered at **1.8**
  with **`superuser = f` and `trusted = t`**, and a NOSUPERUSER database
  owner installed it (the chain ran as `tkt213_venue`, which owns its own
  database; `pg_extension` afterwards shows `btree_gist|1.8`). No privilege
  escalation and no admin-DSN step are needed. **The original probe in this
  risk was not runnable:** `SELECT … FROM pg_available_extensions WHERE
  name='btree_gist' AND trusted` fails with `column "trusted" does not
  exist` — `superuser`/`trusted` are columns of
  **`pg_available_extension_versions`** (one row per version), not of
  `pg_available_extensions`. Correct query, recorded so the next reader does
  not repeat it:

  ```sql
  SELECT name, version, superuser, trusted
    FROM pg_available_extension_versions
   WHERE name = 'btree_gist'
   ORDER BY version DESC LIMIT 1;
  ```

  Two obligations survive the closure and are implemented: extensions are
  PER-DATABASE, and the installing role needs CREATE on that database
  (measured: `has_database_privilege('tkt213_venue','tkt213_venue','CREATE') = t`).
  A role without CREATE now gets a named, actionable error from
  `ensureTenantExtensions` instead of an opaque operator-class failure at
  the `ALTER`.
- **RESOLVED 2026-10-04 — existing overlapping rows: position taken, fail loudly.**
  `ALTER TABLE … ADD CONSTRAINT` validates every existing row, so a database
  already holding two overlapping occupying rows fails this migration, and
  that is the intended behaviour. The migration contains **no** `UPDATE` /
  `DELETE` (asserted by a test), and the `.down.sql` prints the verification
  query an operator runs before re-applying. The position is recorded in the
  decision log and **awaits `database-lead`'s acceptance as DRI acceptor**.
- **RESOLVED 2026-10-04 — the constraint lands on BOTH surfaces.** The template
  (`tenant_template.bookings`, via `000030`) and every materialised tenant
  schema (via `EnsureTenantSchema`) carry it, from one Go descriptor
  (`models.BookingSlotExclusions`); proven live on both (see Verification),
  with the migration file asserted byte-identical to the Go rendering so the
  two cannot diverge.
- **OPEN, for `database-lead` to rule on — the single-home rule is enforced by a
  red-on-drift TEST, not by a compile-time derivation, because the import
  graph forbids it.** `booking` imports `models`, so `models` cannot import
  `booking`; a value computed in `booking` cannot reach the `models`
  registry. The chosen shape is the sanctioned one (token list held once in
  `models`, bidirectional drift test in `booking`) and it is proven
  anti-vacuous by two mutation kills. The alternative that removes the
  duplication outright is relocating the stored-status vocabulary into a leaf
  package both could import — rejected here as a cross-lane refactor of a
  file that ADR-007, TKT-143 and the ERD cite by line number, and recorded as
  an open question for the acceptor rather than taken unilaterally.
- **OPEN, devops — `provision-rls-venue.sh`.** AC 4's bar is substantively
  met by the chain (the script-created venue got `btree_gist` from the chain
  during its first application), so the script edit is optional hardening:
  it would matter only for a venue whose very first action is the `EXCLUDE`
  without the chain. Not edited by this lane.
- **OPEN, recorded not fixed — the ADR-007 internal contradiction.** §3.1
  Steps 2/4 and §4.2 assume a stored `slots` table, which contradicts
  §1.2:69 ("Generated slots are not stored"), and the same misquote is
  propagated into `internal/booking/status.go:140`. Neither is this lane's to
  edit; both are recorded in Verification's handoffs and in ADR-007's
  amendment §M1.
- **TKT-188d is `in-progress` and 0/5.** This ticket gates its close; the
  handoff is a line in this ticket's Verification, not a precondition on
  TKT-188d's start.
- **Open, deliberately:** `booking.Service.Create` and
  `SagaService.ReserveSlot` are not HTTP-reachable today, so AC 1/AC 2 prove a
  storage invariant, not a user-visible 409. The 409 mapping is still in scope
  because the durable seam is where a driver code is named, and a later route
  must not discover `23P01` as a 503.