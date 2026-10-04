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
  - `apps/core/scripts/provision-rls-venue.sh` so a FRESH venue database gets
    the extension (the `pgtest` venue path). `btree_gist` is available at
    version 1.8 on the live venue but is **not installed** there today.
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

- [ ] **AC 1 — a partial exclusion constraint rejects a second overlapping occupying row.** Pass: with the lane armed, from `apps/core` — `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -X -q <<'SQL'` with the body `SELECT conname, pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'tenant_template.bookings'::regclass AND contype = 'x';` then `BEGIN;` then the INSERT `(org_id, provider_id, consumer_id, session_id, status, slot_start, slot_end, created_by) VALUES ('tkt-213','p1','c1',NULL,'pending','2030-03-01T10:00:00Z','2030-03-01T11:00:00Z','tkt-213')` then the INSERT `('tkt-213','p1','c2',NULL,'pending','2030-03-01T10:30:00Z','2030-03-01T11:30:00Z','tkt-213')`, ending the heredoc before `COMMIT`. Expected: the SELECT returns exactly one row whose `pg_get_constraintdef` text contains `EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)` AND `WHERE ((status = ANY (ARRAY['pending'::text, 'held'::text, 'confirmed'::text])))`; the first INSERT reports `INSERT 0 1`; the second reports `ERROR:  conflicting key value violates exclusion constraint "<name>"` carrying **SQLSTATE `23P01`**, and `psql` exits non-zero under `ON_ERROR_STOP=1`. The still-open `BEGIN` is rolled back when the connection closes, so the venue keeps no residue. (Verify the SQLSTATE with `-v VERBOSITY=verbose`, which appends `SQLSTATE 23P01` to the error line.)
- [ ] **AC 2 — a cancelled overlapping row is accepted, so the predicate is partial rather than blanket.** Pass: with the lane armed, from `apps/core` — one `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -X -q -c` invocation wrapping in `BEGIN;`/`COMMIT;` three INSERTs into `tenant_template.bookings` for provider `p1` over the SAME window `'2030-03-01T10:00:00Z' → '2030-03-01T11:00:00Z'`: status `pending`, then status `cancelled`, then a second status `cancelled` for a different consumer (`idempotency_key` left NULL). Expected: exit code 0 and three `INSERT 0 1` lines, no exclusion-violation error — a cancelled row neither blocks its own slot nor collides with another cancelled row for the same provider.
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

## Verification

Not yet run — this ticket is `draft` and cuts no code. Baseline facts verified
at cut time (2026-10-04, read-only):

- Next free ticket number: `ls docs/tickets/TKT-2*.md | sort -V | tail -4`
  → `TKT-210`, `TKT-211`, `TKT-212`; **213 is free**, no collision.
- `apps/core/migrations/000001_init.up.sql:107` — `bookings_provider_slot_idx`
  is a plain btree on `(provider_id, slot_start)`. No `EXCLUDE` and no
  `CREATE EXTENSION` exists anywhere in `apps/core/migrations/` at HEAD
  (verified by scan).
- `apps/core/migrations/000001_init.up.sql:96-99` — `status TEXT NOT NULL`,
  `idempotency_key TEXT UNIQUE`, `slot_start TIMESTAMPTZ NOT NULL`,
  `slot_end TIMESTAMPTZ NOT NULL`.
- `apps/core/internal/booking/status.go:147-153` — `OccupiesSlot()` returns
  true for `StatusPending, StatusHeld, StatusConfirmed`;
  `storedVocabulary` (`status.go:178-187`) renders them lowercase as
  `pending`, `held`, `confirmed`, `cancelled`.
- `apps/core/internal/booking/bun_store.go:299` — `RunInTx(ctx, nil, …)`;
  `:132-133` — `providerLockQuery`; `:323-338` — `mapStoreError` with
  `23505` already mapped.
- `apps/core/internal/booking/service.go:394` — `(*Service).Create`;
  `apps/core/internal/booking/saga.go:950` — `(*SagaService).ReserveSlot`.
- `apps/core/internal/models/tenant.go:216` — bookings registered in
  `TenantModels()`; `:436-448` / `:466-497` — the single-source registry and
  idempotent appliers for tag-inexpressible constraints and indexes.
- `000014_pii_column_cleanup.{up,down}.sql` are present but UNTRACKED
  (`git status --porcelain`); highest tracked number is `000029`. The next
  free number is taken at implementation time — no renumbering, no deletion.

## Risks / open questions

- **`btree_gist` install rights.** The venue role owns its database but is
  NOSUPERUSER NOBYPASSRLS by construction
  (`provision-rls-venue.sh` header). If `btree_gist` is not a trusted
  extension in this PostgreSQL build, `CREATE EXTENSION` needs a superuser
  and the fresh-venue step becomes an admin-DSN action — resolve by probing
  `SELECT * FROM pg_available_extensions WHERE name='btree_gist' AND
  trusted` on the venue BEFORE writing the step, and record the answer in
  Verification. The live venue already offers it at 1.8, so availability is
  settled; install rights are not.
- **Existing overlapping rows.** `ALTER TABLE … ADD CONSTRAINT` validates
  every existing row. If any live tenant already holds two overlapping
  occupying rows, the migration fails. The `.down.sql` must drop the
  constraint, and the migration needs a stated position on pre-existing
  violations (fail loudly, or remediate first) — that decision belongs to
  `database-lead` at implementation time and must be recorded, not assumed.
- **Constraint must land on the TEMPLATE and on every materialised tenant
  schema.** `tenant_template.bookings` (`000001_init.up.sql:90-111`) is the
  template; `EnsureTenantSchema` (`models/tenant.go:387-428`) materialises per
  tenant. Both paths must carry the constraint or the guarantee exists only in
  the template. AC 1's bar probes `tenant_template`; the per-tenant shape needs
  its own parity assertion (AC 3's mechanism covers it if the constant is
  single-source, per the decision log).
- **TKT-188d is `in-progress` and 0/5.** This ticket gates its close; the
  handoff is a line in this ticket's Verification, not a precondition on
  TKT-188d's start.
- **Open, deliberately:** `booking.Service.Create` and
  `SagaService.ReserveSlot` are not HTTP-reachable today, so AC 1/AC 2 prove a
  storage invariant, not a user-visible 409. The 409 mapping is still in scope
  because the durable seam is where a driver code is named, and a later route
  must not discover `23P01` as a 503.