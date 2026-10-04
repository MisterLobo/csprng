# Ticket: Booking slot single-winner exclusion constraint (partial `EXCLUDE`, `btree_gist`)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** database, backend, security
- **Status:** done
- **Responsible agent:** database-modeling (schema build; DRI acceptor: database-lead)
- **Created:** 2026-10-04
- **Closed:** 2026-10-04T10:59+08:00 by `database-lead` (DRI acceptor, and the
  team-lead close per AGENTS.md) — **4/4 ACs checked**, each against its
  recorded evidence; AC 1 and AC 2 additionally re-measured first-hand on the
  live venue immediately before it was dropped. Gate verdict, coverage and the
  full SHA list are in the "Close" section under Verification. **`Priority:
  P2` is UNCHANGED and remains PROVISIONAL** — the product-DRI ratification
  named in the decision log is still outstanding and is recorded as an open
  item, not resolved by this close.
- **Implementation commits** (every commit whose body carries `Refs: TKT-213`;
  nothing else is claimed here): `b76c62cb` (cut), `8c3448c6` (index row),
  `72a067a7` (**ADR-007 amendment** — 379 insertions, 0 deletions, `accepted`
  untouched), `1ee164fc` (dispatch), `3d5e79a5` (the constraint: Go descriptor
  + `000030` up/down + parity), `696af6a4` (the drift test, proved live),
  `84b2179e` (schema ERD), `2a75f49a` + `740941f4` (schema-lane evidence and
  lane splits), `01d3f450` (`23P01` fold + the dedupe re-read inside the
  provider lock), `da46f907` (ADR-007 §1.2 citation), `d542437e` + `02f49307`
  (the error-mapping bars and the raised race bar), `73ff8656` +
  `1d3487fc` (backing-lane evidence and the 188d cross-references), `177fb33e`
  (the venue docs), `2893feac` (**`btree_gist` in `provision-rls-venue.sh`**),
  `860ad449` (devops AC-4 evidence), `b4934b4` (venue audit), `cf5316a9`
  (**close record** — ACs 1-3 ticked, status flipped, gate verdict, coverage
  and the two acceptor dispositions). **Cross-referenced, NOT claimed:**
  `15cc3c7d` (TKT-188d's F-3 fix, a production change in `internal/booking`
  discovered through this ticket's seam) and `6c50c30e` (TKT-188d's close) —
  both carry `Refs: TKT-188d`; see the close row's disclosure about which tree
  the independent gate signed.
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
      - **DELIVERED 2026-10-04 (backend-lead):** implemented. `mapStoreError`
        folds `23P01` → `ErrSlotUnavailable`; `storeError` answers 409
        `SLOT_UNAVAILABLE`; `ReservePending` normalises the refusal into the
        election's own outcome. No `ErrDuplicateKey` path was added. See the
        BACKING LANE section in Verification.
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

- [x] **AC 1 — a partial exclusion constraint rejects a second overlapping occupying row.** Pass: with the lane armed, from `apps/core` — `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -X -q <<'SQL'` with the body `SELECT conname, pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'tenant_template.bookings'::regclass AND contype = 'x';` then `BEGIN;` then the INSERT `(org_id, provider_id, consumer_id, session_id, status, slot_start, slot_end, created_by) VALUES ('tkt-213','11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222',NULL,'pending','2030-03-01T10:00:00Z','2030-03-01T11:00:00Z','tkt-213')` then the INSERT `('tkt-213','11111111-1111-4111-8111-111111111111','33333333-3333-4333-8333-333333333333',NULL,'pending','2030-03-01T10:30:00Z','2030-03-01T11:30:00Z','tkt-213')`, ending the heredoc before `COMMIT`. Expected: the SELECT returns exactly one row whose `pg_get_constraintdef` text contains `EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)` AND `WHERE ((status = ANY (ARRAY['pending'::text, 'held'::text, 'confirmed'::text])))`; the first INSERT reports `INSERT 0 1`; the second reports `ERROR:  conflicting key value violates exclusion constraint "<name>"` carrying **SQLSTATE `23P01`**, and `psql` exits non-zero under `ON_ERROR_STOP=1`. The still-open `BEGIN` is rolled back when the connection closes, so the venue keeps no residue. (Verify the SQLSTATE with `-v VERBOSITY=verbose`, which appends `SQLSTATE 23P01` to the error line.)
  - **CORRECTED 2026-10-04 (implementation, database-modeling): the `provider_id`/`consumer_id` literals are UUIDs, not `'p1'`/`'c1'`.** Post-`000021_entity_id_uuid_convergence.up.sql:43-46` and `000028:76` the effective shape is `org_id TEXT NOT NULL`, `provider_id UUID NOT NULL`, `consumer_id UUID NOT NULL`, `session_id UUID NULL`; the original `'p1'`/`'c1'`/`'c2'` seeds fail `22P02 invalid input syntax for type uuid` BEFORE the constraint is ever exercised, so the AC would have gone green for the wrong reason. The bar is otherwise UNCHANGED — same statement, same ordering, same expected `pg_get_constraintdef` text, same `23P01`, same non-zero exit. `org_id` is still free TEXT, so `'tkt-213'` stands. Fixed UUID literals are used rather than `gen_random_uuid()` so the two seeded consumers are distinguishable in the error output.
  - Note (recorded, not a bar change): `psql -q` suppresses command tags, so the `INSERT 0 1` line is observed by re-running the same heredoc without `-q`. Measured that way on 2026-10-04 — see Verification.
  - **CHECKED 2026-10-04 (`database-lead`, DRI acceptor) — PASS, re-measured first-hand rather than cited.** Run verbatim on the live `tkt213_venue` (5432) at 10:56+08:00, immediately before that venue was dropped in the audit above: the `pg_constraint` SELECT returned exactly one row whose `pg_get_constraintdef` is `EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&) WHERE ((status = ANY (ARRAY['pending'::text, 'held'::text, 'confirmed'::text])))` — byte-identical to the bar's expected string; the first INSERT reported `INSERT 0 1`; the second reported `ERROR: 23P01: conflicting key value violates exclusion constraint "bookings_slot_no_overlap"` with `CONSTRAINT NAME: bookings_slot_no_overlap` and `LOCATION: check_exclusion_or_unique_constraint, execIndexing.c:928`; `psql` exited **3** under `ON_ERROR_STOP=1`. The violation is `23P01`, not `23505`, so the dedupe key's remedy is untouched. The heredoc ended before `COMMIT`, so the transaction rolled back on disconnect and the venue kept no residue (`tenant_template.bookings` re-read as 0 rows afterwards). This corroborates the schema lane's recorded transcript rather than replacing it: both were run, on the same venue, and agree.
- [x] **AC 2 — a cancelled overlapping row is accepted, so the predicate is partial rather than blanket.** Pass: with the lane armed, from `apps/core` — one `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -X -q -c` invocation wrapping in `BEGIN;`/`COMMIT;` three INSERTs into `tenant_template.bookings` for provider `11111111-1111-4111-8111-111111111111` over the SAME window `'2030-03-01T10:00:00Z' → '2030-03-01T11:00:00Z'`, with status `pending` (consumer `22222222-2222-4222-8222-222222222222`), then status `cancelled` (consumer `33333333-3333-4333-8333-333333333333`), then a second status `cancelled` for a different consumer (`44444444-4444-4444-8444-444444444444`; `idempotency_key` left NULL). Expected: exit code 0 and three `INSERT 0 1` lines, no exclusion-violation error — a cancelled row neither blocks its own slot nor collides with another cancelled row for the same provider.
  - **CORRECTED 2026-10-04 (implementation, database-modeling): UUID literals, same reason as AC 1** — `'p1'` cannot coerce into the `UUID` `provider_id`, so all three seeds would have failed `22P02` and the AC would have measured a type error rather than the partial predicate. Bar otherwise unchanged: still three INSERTs, same window, still exit 0 with no exclusion violation.
  - **CHECKED 2026-10-04 (`database-lead`) — PASS, re-measured first-hand.** Same venue, the AC's own three-INSERT bar with `BEGIN;` / `COMMIT;` for provider `11111111-…` over `10:00Z → 11:00Z` (statuses `pending`, `cancelled`, `cancelled`, three distinct consumers, `idempotency_key` NULL): `BEGIN / INSERT 0 1 / INSERT 0 1 / INSERT 0 1 / COMMIT`, **exit 0**, no exclusion violation. The three committed rows were then deleted (`DELETE 3`, table back to 0) so the venue returned to its pre-measurement state, and the supplementary shapes were re-measured in a single rolled-back transaction: an **adjacent** `11:00Z → 12:00Z` occupying row ACCEPTED (so `tstzrange(...)` really is half-open `[)` and back-to-back slots stay legal), the **same window for a different provider** ACCEPTED, and overlapping `expired` / `released` / `completed` rows all ACCEPTED — six inserts, exit 0, `ROLLBACK`, 0 rows left. The predicate is partial in both directions, which is what the bar and the `OccupiesSlot()` ruling require.
- [x] **AC 3 — the SQL status list and `Status.OccupiesSlot()` cannot drift.** Pass: from `apps/core`, `go test ./internal/booking/... -run TestBookingSlotExclusionPredicateMatchesOccupiesSlot -count=1 -v` exits 0 **with the named test reported PASSED, not SKIP** (a `go test -run` that matches nothing also exits 0, so the count and the PASSED line are part of the bar). The test derives the predicate's status list FROM the Go constants — either rendering it from `Status.OccupiesSlot()` over `StoredStatus` and comparing to the constraint text, or reading it back from `pg_constraint` on an armed venue and comparing to `OccupiesSlot()` — and FAILS on any mismatch, including a status added to one side only. Anti-vacuity evidence recorded in Verification: temporarily adding a fourth occupying constant to the Go side turns the test RED, and the revert leaves both files `sha256sum`-identical to HEAD. `OccupiesSlot()` today returns true for `StatusPending, StatusHeld, StatusConfirmed` (`status.go:147-153`); this bar pins that set on the SQL side, it does not change it.
  - **CHECKED 2026-10-04 (`database-lead`) — PASS on the recorded execution plus my own read of the bar's substance; NOT re-run by me.** Recorded: `go test ./internal/booking/ -run TestBookingSlotExclusionPredicateMatchesOccupiesSlot -count=1 -v` reported `--- PASS: TestBookingSlotExclusionPredicateMatchesOccupiesSlot` (PASSED, not SKIP, one matched test — the `-run`-matches-nothing guard the bar names), with anti-vacuity mutation kills in BOTH directions and `sha256sum` reverts: a fourth occupying constant on the Go side turned it red with the message `SQL predicate carries 3 status token(s) [confirmed held pending]; OccupiesSlot() claims 4 […]` (also killing `TestBookingSlotExclusionMigrationCarriesTheClause`), and widening the SQL token list to include `cancelled` turned two tests red. I verified the bar is real rather than a name: `slot_exclusion_test.go:69-118` derives the expected set by walking the FULL canonical vocabulary through `OccupiesSlot()` and `StoredStatus` and compares as sets in both directions, and its `t.Errorf` text at `:110-111` is the recorded red message verbatim; `status.go:156-162` returns true for exactly `StatusPending, StatusHeld, StatusConfirmed`. **Disclosure:** I did not re-run `go test` at this close, per the brief; and mutation kill 1's recorded digest for `status.go` (`18ac38af…`) is now stale against HEAD (`dcc85d1c…`) because of the comment-only citation fix recorded above — the proof was true of the file as it stood, and this close does not rewrite another lane's revert evidence.
- [x] **AC 4 — `btree_gist` is installed AND survives fresh-venue provisioning.** Pass: `CSPRNG_RLS_TEST_ROLE=tkt213_ext CSPRNG_RLS_TEST_DATABASE=tkt213_ext CSPRNG_RLS_TEST_ADMIN_DATABASE_URL="<superuser DSN>" bash scripts/provision-rls-venue.sh` from `apps/core`, then on the SAME shell `DSN=$(bash scripts/provision-rls-venue.sh | grep -m1 '^CSPRNG_RLS_TEST_DATABASE_URL=' | cut -d= -f2-); psql "$DSN" -X -t -A -c "SELECT extname, extversion FROM pg_extension WHERE extname='btree_gist'"`. Expected: the script exits 0 and the psql output is exactly one row `btree_gist|1.8`. The proof is on a database the SCRIPT created, not on the shared venue — an extension present only on the shared database does not satisfy this box.
  - **PASS 2026-10-04, devops lane** (`apps/core/scripts/provision-rls-venue.sh`, commit `2893feac`): the bar run verbatim on scratch venues this script created — `tkt213_extdevops`, `tkt213_final`, `tkt213_verify` on 5432 and `tkt213_warnprobe` on 15432 — each exiting 0 and each yielding exactly one row `btree_gist|1.8`. Anti-vacuity: a venue provisioned by the script at its pre-change SHA (`da830fd2`) reported **0** rows for the same query. Full evidence, the warning path, the role-attribute measurements and the cleanup record are in Verification under "AC 4 — the fresh-venue half (devops)". **The tick is the devops lane recording the user's instruction to close this half; the ticket's close remains `database-lead`'s.**
  - **CHECKED 2026-10-04 (`database-lead`) — the tick stands.** The box was ticked by the devops lane that ran the bar; as acceptor I verified what it rests on rather than re-running it: `2893feac` exists and its subject is the script; at HEAD the step is really there — `REQUIRED_TRUSTED_EXTENSIONS="btree_gist"` (`:144`), the venue-role connection with `env -u PGPASSWORD` (`:373`), the `pg_extension` probe before the statement (`:403`) and `CREATE EXTENSION IF NOT EXISTS "${ext}"` issued as the venue role (`:432`) — and the recorded evidence is anti-vacuous on its own terms: the AC-4 query returns **0** rows on a script-provisioned venue at the pre-change SHA `da830fd2` and exactly `btree_gist|1.8` after it, and the bare `EXCLUDE` fails `42704 data type uuid has no default operator class for access method "gist"` without the step and succeeds with it. That is the confusing operator-class error the step exists to prevent, measured rather than asserted. **Not verified by me:** a venue whose `pg_hba` demands a password for the passwordless venue role — the devops lane recorded that as a conditional, not a measurement, and it remains one.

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

| 2026-10-04 | **(backend-lead) THE `23P01` FOLD IS IMPLEMENTED, AND THE ENDPOINT ANSWER IS A NEW CODE INSIDE THE EXISTING 409 (`SLOT_UNAVAILABLE`) RATHER THAN A REUSE OF `IDEMPOTENCY_KEY_CONFLICT`** | Two steps, because "map the SQLSTATE" and "be caller-legible" are different jobs. The store seam is `mapStoreError`: `23P01` → `ErrSlotUnavailable`, deliberately NOT `ErrDuplicateKey` (the rows above). The endpoint seam (`storeError`) needed a second change that no earlier row named, and without it the fold would have been invisible: `storeError`'s only cases are `ErrNotFound` / `ErrIllegalTransition` / `ErrDuplicateKey`, so `ErrSlotUnavailable` fell to `default` → `unavailable()` → **503 `BOOKING_STORE_UNAVAILABLE`**. Measured, not assumed — mutation kill 4 reproduces exactly that string. 503 is not merely coarse here, it is actively wrong: it tells a client the store is down, so a correct client retries the SAME window against a dependency it believes is broken. The code is distinct from `IDEMPOTENCY_KEY_CONFLICT` because clients branch on the code and the two need OPPOSITE remedies — "pick another window, your token is fine" versus "stop reusing this token, the slot is not the problem". Folding them would also erase the duplicate-vs-slot-loss distinction this same commit establishes: a duplicate must be handed the original booking, never a conflict. The architect's earlier rejection was of "a distinct **4xx**", which is a different claim and still stands — the status is `StatusConflict`, unchanged; only the machine code inside it is new | Reusing `CodeIdempotencyKeyConflict` (rejected: the message would read "idempotency key is already in use" for a slot loss, telling a caller to abandon a perfectly good token, and a mutation kill shows both 409s then share a code so no client can choose a remedy); 503 (rejected: mutation kill 4 — it is the pre-existing default, and it misreports a working constraint as an outage); 422 (rejected: the request was well formed and the slot is the reason, which is the 409's meaning); a new status (rejected: already rejected on the record, and unchanged); handling it only in `Service.Create` (rejected: `SagaService.ReserveSlot` reaches the same fold, so the mapping belongs at the seam both paths share) |
| 2026-10-04 | **(backend-lead) THE DEDUPE RE-CHECK MOVED INSIDE THE PROVIDER-ROW LOCK, WHICH CLOSES TKT-188d's NAMED RESIDUAL; THE PRE-LOCK READ IS KEPT** | TKT-188d's static gate found the race: `ReservePending` read the idempotency key at step 1, BEFORE `SELECT … FOR UPDATE` at step 2, so two racers carrying one key could BOTH miss — the winner had not committed yet — and the loser then blocked on the lock, woke after the winner committed, found the winner's row in the step-3 overlap re-check and reported `SlotUnavailable`. TKT-188d's own residual scoped the fix to "a second dedupe read after the lock" and named the cost: a replay would take the provider lock it currently avoids. That cost is accepted rather than avoided, and the reason is that the lock is what makes the winner VISIBLE: once the racer holds it, the winner has committed, and under READ COMMITTED the re-read is a fresh statement with a fresh snapshot, so it SEES the committed row. Step 1 is kept precisely so the cost is paid only by racers that actually raced: a replay that already resolved in an earlier call still returns without touching the lock. TKT-213's constraint makes this matter MORE, not less — a genuine duplicate that missed both reads would hit `23P01` and be reported as a slot loss, which is the misreport this ticket exists to prevent | Dropping the pre-lock read (rejected: every pure replay would serialise behind the provider row, turning a lock-free fast path into a hot-row queue for the most common case; the post-lock read is the one that is load-bearing); taking a per-key advisory lock instead (rejected: a second lock discipline, and it does not order against the slot election); retrying the reservation on `23P01` (rejected: retries a write that was correctly refused and would double the loser traffic on the contended row); closing TKT-188d (rejected: only `database-lead`/QA may, and only after that ticket's own gates — recorded as a cross-reference there and nothing more) |
| 2026-10-04 | **(backend-lead) MEASURED: PostgreSQL raises `23505` BEFORE `23P01` when a row violates both. This is a load-bearing dependency, recorded as a dependency and not as a guarantee** | Measured on the live `tkt213_venue` on 2026-10-04: a duplicate `idempotency_key` over an overlapping window reports `23505 … bookings_idempotency_key_key` with `LOCATION: _bt_check_unique, nbtinsert.c:666`, not `23P01`. The reason is structural — unique indexes are checked while the tuple's index entries are built, before the AFTER ROW trigger that enforces an exclusion constraint. This is what keeps TKT-051's anticipated "unique-constraint conflict path" (`:31`, `:48`) viable on the bare-insert path: `Service.Create`'s duplicate replays the original row instead of being told the slot is gone, AND its cross-provider duplicates are unaffected because the constraint is scoped per `provider_id` so two different providers never collide on it. It is also the reason `ReservePending`'s `23P01` branch needs no compensating re-read. It is NOT a documented guarantee, so it is pinned by a live test rather than relied on: `TestBunStoreItest_ServiceCreateDuplicateReplaysRatherThanLosingTheSlot` races 8 concurrent `Service.Create`s on one token AND one slot, and a future PostgreSQL that reversed the order would turn its contrast assertion red | Treating the order as guaranteed and adding a compensating key re-read on every `23P01` (rejected: the repo's "no speculation" discipline, and it would add a round trip to a refusal that is already correct); relying on the order with no test (rejected: an unpinned assumption on the very path TKT-051's promise rests on); reordering the constraints so `23P01` wins (rejected: that would DISPLACE the dedupe remedy, which is the opposite defect); widening the exclusion to cover `idempotency_key` (rejected: out of scope, and the key is not a time dimension) |
| 2026-10-04 | **(backend-lead) TKT-188d FINDING 1 IS RE-CHARACTERISED: THE CONSTRAINT, NOT THE MISSING ELECTION, IS NOW THE ENFORCEMENT POINT ON `Service.Create` → `BunStore.Insert`** | TKT-188d's static gate recorded that this path is a bare insert with no provider-row lock and no slot election, and the ticket called that a double-booking risk. With `000030` landed it is no longer one: the table refuses the overlapping occupying row whichever code path wrote it, and the risk is gone whether or not this path ever grows an election. What the path still OWNS is the caller-visible meaning of that refusal, and that is what this lane fixed: `mapStoreError` folds `23P01` to `ErrSlotUnavailable`, so the pre-existing `default` → 503 is never reached. Recorded as a re-characterisation, NOT as a closure: TKT-188d stays `in-progress` and is closed only by its own owner after its own gates | Adding the election to `Insert` as well (rejected: the constraint is the enforcement point, a second mechanism on this path buys nothing a caller can observe, and the brief scopes `Insert` to the mapping); adding a slot re-check to `Insert` (rejected: same reason — it would convert a fast refusal into a read-then-write race the constraint already closes); editing TKT-188d's finding text (rejected: it is another lane's record and its wording is not wrong, only superseded — a dated cross-reference there is the append-only way to say so) |
| 2026-10-04 | **(backend-lead) MEASURED AND RECORDED: at READ COMMITTED the constraint is UNREACHABLE through `ReservePending` — the election's overlap re-check refuses first. The constraint's role on that path is the isolation-level backstop** | The in-transaction overlap re-check and the insert are separate statements, so under READ COMMITTED any holder that committed before the re-check is seen by it and the insert is never attempted. This is ADR-007 §M7's layering, measured rather than assumed, and it was found by writing the test that claimed otherwise and watching it stay green through a mutation. The constraint fires on that path only when the election CANNOT see the winner — above READ COMMITTED, where the snapshot is fixed at the first statement (ADR-007 §M3 names REPEATABLE READ as exactly this failure). That is why the `23P01` branch in `ReservePending` normalises to `ReserveOutcome{SlotUnavailable: true}` (one outcome per refusal, so the `SagaStore` contract holds on both paths) and why it is covered by a HERMETIC contract test rather than a live one: the branch is not reachable from a default-isolation run, and a test that pretended to reach it would be measuring the test, not the code | Forcing the branch live by raising the session's isolation level (rejected: `ALTER ROLE … SET default_transaction_isolation` only affects NEW sessions, so a pooled `database/sql` connection would or would not pick it up — nondeterministic, and a leaked setting would poison sibling tests in the same process); adding a production `sql.TxOptions` field purely to make the branch reachable (rejected: it would make the isolation default EXPLICIT, which is a design decision belonging to `database-lead` and the ADR lane, not a testability edit); deleting the branch and letting the raw sentinel propagate (rejected: two shapes for one caller-visible fact, and `SagaStore`'s "a lost election is `SlotUnavailable`, not an error" would be true of one path and false of the other); leaving the test as originally written and calling it proof of the constraint (rejected: it was not — it measured the election, so it was renamed and the constraint's share measured directly) |
| 2026-10-04 | **(backend-lead) `status.go`'s `OccupiesSlot` doc now cites ADR-007 §1.2 (`:69`) for the no-slots-table claim, and the file's sha256 CHANGES as a result — superseding the digests recorded in two tickets** | The rows above record the §2.2 misquote and the correction owed by the booking lane; this is that correction, applied as a COMMENT-ONLY change. `OccupiesSlot()`'s ruling is untouched — verified against HEAD before and after — because the ruling was never in question, only the reference supporting it. The digest consequence is recorded because leaving it silent would make two existing records look falsified: TKT-213's mutation kills #1/#2 cite `status.go` = `18ac38af501d1e992e7ec1ad1769071c2c77044097116f8cd5c57fb6c283385d`, and TKT-188d's mutation #3 cites the same value. New value `dcc85d1cd480e83564c54dfe214d25bc8aae7a04a6c2e416a1a8a200e82cb44f`; the earlier digests remain true of the file as it stood before this lane, not of HEAD | Correcting the citation without recording the digest change (rejected: two tickets would carry a stale revert proof and a later reader would conclude a mutation had leaked); re-verifying and re-writing the two tickets' mutation tables (rejected: they are this lane's siblings' records, and rewriting a proof row is the failure the append-only rule exists to prevent — a dated row here is the correct instrument); also correcting the soft-lock wording's citation (rejected as scope: ADR-007's amendment §M1 records the soft-lock lives at `:126`, §3.1 step 4 and §4.2, and the sentence as rewritten no longer makes a claim about it); changing `OccupiesSlot()` (rejected: out of scope, and its ruling stands) |
| 2026-10-04 | **(backend-lead) RECORDED FOR THE ADR LANE, NOT EDITED: ADR-007 §3.1 Steps 2/4 and §4.2 assume a stored `slots` table, which contradicts §1.2 (`:69`, "Generated slots are not stored")** | Surfaced while verifying the citation correction and already recorded in TKT-213's Verification handoffs and in ADR-007's amendment §M1/§M9. It is re-recorded here as a dated decision because the observation is now SHARPER than "the ADR contradicts itself": §3.1 Step 2's documented failure path is the one `ErrSlotUnavailable` is DEFINED against (`saga.go:98-99` cites it), so the sentinel a live code path returns is defined by a step that describes a mechanism which never landed. A reader who follows the citation lands on a `slots` table and cannot find it. ADR-007 is byte-frozen above its amendment by the append-only rule (`git diff --numstat` = 379 insertions / 0 deletions), and its `accepted` status is user-only, so this lane does not touch it — the architect lane's instrument, by amendment or by a new ADR for the §3.1/§4 clauses | Editing ADR-007 from the backend lane (rejected: it is not this lane's file, and the line numbers are cited from six external documents); editing the CODE to cite something else (rejected: `ErrSlotUnavailable`'s existing §3.1 Step 2 citation is not wrong about the CONTRACT — the workflow-fails-with-no-compensation behaviour is real and is what the code does — only about the mechanism §3.1 also describes); opening a second ticket from here (rejected: recorded for the ADR lane rather than manufactured as new work with no owner) |

| 2026-10-04 | **(devops) `provision-rls-venue.sh` NOW INSTALLS `btree_gist` — as the VENUE ROLE, from INSIDE the database it just ensured, AFTER the `CREATE DATABASE` block** | This closes AC 4's fresh-venue half, which the ticket's own bar requires on a database the SCRIPT created. Three placements were forced by measurement rather than taste. (1) AFTER the database block: extensions are per-database, so there is nothing to install into until the database exists. (2) AS the venue role, not the connecting admin: `btree_gist` is measured `superuser=f, trusted=t`, so the NOSUPERUSER owner may install it — which is what ADR-007 §M5 prescribes ("for a freshly provisioned venue it is the venue owner"), and it keeps a superuser action out of the venue's provisioning and the extension's ownership a fact about the venue rather than the admin. (3) WITH NO ADMIN CREDENTIAL: `PGPASSWORD` is REMOVED from the venue connection's environment (`env -u`) rather than blanked, so the admin secret cannot be offered to the venue's authentication path. Measured live: three venues this script created on 5432 and one on 15432 each installed it as `NOSUPERUSER NOBYPASSRLS LOGIN`, which independently re-confirms §M5's trust claim on two clusters | Installing it as the admin superuser (rejected: unnecessary once trust is established, and it would put a superuser action in the venue's provisioning and make the extension's ownership a fact about the admin); installing it BEFORE the database block (rejected: per-database scope — there is no target, and PostgreSQL's own hint for the wrong-database case ("Must have CREATE privilege on current database") names a privilege rather than the mistake); installing it inside `CREATE DATABASE` via a template (rejected: no such parameter exists, and it would change what every future venue inherits rather than provisioning what is needed); leaving it to the chain alone (already rejected in the earlier `btree_gist`-in-both-places row — this row is the devops half of that decision, executed) |
| 2026-10-04 | **(devops) The step PROBES `pg_extension` and skips the statement when the extension is already there; `IF NOT EXISTS` is kept as the race guard, not as the idempotency mechanism** | Postgres HAS `CREATE EXTENSION IF NOT EXISTS`, so this is not a necessity — it is the codebase's own idiom. `models.ensureTenantChecks` name-probes `pg_constraint` before re-adding a constraint precisely because there is no `ADD CONSTRAINT IF NOT EXISTS`, and ADR-007 §M8's single-home concern is about not inventing a second way to express the same fact. Probing first also removes a false alarm: on a database the venue role does not OWN, `CREATE EXTENSION` is refused (`42501 permission denied to create extension`) EVEN WHEN the extension is present, so probing-then-skipping is the difference between an accurate report and a warning about a missing extension on a database that has one. `pg_extension` is world-readable, so the probe needs no privilege the venue role might lack. `IF NOT EXISTS` stays on the statement to close the window between the probe and the CREATE — the same unclosed race the script's own role guard already documents | Issuing the statement unconditionally (rejected: measured to warn spuriously on a database that already carries the extension, when the role merely lacks CREATE); relying on `IF NOT EXISTS` alone with no probe (rejected: then the script cannot report `installed` versus `found existing`, and would claim work it did not do); adding a `--dry-run` or `CSPRNG_SKIP_EXTENSIONS=1` knob (rejected: speculative configuration for a step whose failure mode is already reported); `DROP EXTENSION` on cleanup (rejected twice over — extensions are per-database and shared, and this file's verb set is closed to CREATE) |
| 2026-10-04 | **(devops) A REFUSED EXTENSION INSTALL IS WARNING-CLASS (exit 0), loud on stderr AND greppable on stdout — it does not fail the provisioning run** | Consistency with the file's two existing WARNING paths (an unqualified role, a wrongly-owned database), which report and continue, and with the header's own rule that the lane's own refusal is the more informative diagnosis. The concrete reason is that the venue role is created with NO password, so a server whose `pg_hba` demands a credential cannot be reached from here at all — failing the whole run would newly break a venue that provisions correctly today, on a step that is defence in depth for a path (a bare `EXCLUDE` as a venue's first action) that neither the chain nor `EnsureTenantSchema` takes. Failing SILENTLY is what this ticket exists to prevent, so the refusal prints the measured prerequisites (`has_database_privilege(...)` to run), names both committed install sites that cover the reachable paths, and echoes one greppable stdout line (`btree_gist: NOT INSTALLED on <db>`) because `scripts/test.sh` relays stdout and a stderr-only warning is a warning a CI log may never show | Hard-failing (exit 1) on a refused install (rejected: `scripts/test.sh` would then report "VENUE PROVISIONING DID NOT COMPLETE" for a venue whose role and database DO exist, and would newly red the gate on any password-authenticating venue — an outage manufactured by a hardening step); warning only on stderr (rejected: `test.sh` captures and relays stdout, so the CI-facing surface would be silent); silently skipping (rejected: the exact failure this lane was dispatched to close) |
| 2026-10-04 | **(devops) MEASURED CORRECTION TO THIS TICKET's AC-4 VERIFICATION FRAMING: the chain is not the ONLY self-sufficient install site — `models.ensureTenantExtensions` is too, so the script's coverage is narrower and sharper than "optional hardening"** | The existing AC-4 section concludes "the proof does not need [the script] to [be edited]: the venue … was created by that script, and the chain's own `CREATE EXTENSION` installed it". Measured on a venue provisioned by the UNCHANGED script, `EnsureTenantSchema` ALSO installs it: `tenant.go:434` runs `ensureTenantExtensions` BEFORE `ensureTenantExclusions` at `:437`, so the materialised-tenant path is self-sufficient too. Consequence: the ONLY path that genuinely requires the script is a bare application of the `EXCLUDE` clause as a venue's first action — measured live as `42704 data type uuid has no default operator class for access method "gist"` on an un-extended venue and as success on the same statement on a script-provisioned one. That is a real path (an operator applying the constraint by hand, or a future tool rendering the constraint without the extension step), but it is narrower than "every fresh venue", and the earlier framing would have let a reader believe the chain covers a bare-`ALTER` venue. Nothing in the schema lane's work is affected: its chain statement and its `ensureTenantExtensions` ordering are both correct and both stay | Leaving the earlier framing in place (rejected: it is affirmatively misleading about which paths the script covers, and this lane measured otherwise); claiming the chain statement is now redundant (rejected: the chain runs against ALREADY-provisioned and PRODUCTION databases the script never touches — e.g. `csprng` and `csprngtest_app` each needed their own install, which database-modeling did by hand and recorded); recording the bare-`EXCLUDE` path as a new ticket instead (rejected: it needs no code change anywhere — the script step already closes it, and a ticket would imply outstanding work that does not exist) |
| 2026-10-04 | **(backend-lead, TKT-188d QA RE-GATE F-1) CORRECTION — the `23P01` branch IS reachable at the DEFAULT isolation level, and its CALL SITE is now covered LIVE. Supersedes the reachability claim AND the "covered by a HERMETIC contract test" phrase in the 2026-10-04 `backend-lead` row above; that row is NOT edited** | The earlier row's claim was scoped to its own scenario and is true there: with BOTH racers going through `ReservePending` they serialise on the provider row, the loser wakes to a committed winner, and the in-transaction overlap re-check refuses before the insert is attempted. It then generalised that to "the branch is not reachable from a default-isolation run", which is **false**, and QA's independent re-gate proved it by a different route: coverage showed `bun_store.go:947.3,948.50 numstmt=2 count=1` against `bun_store.go:956.4,957.1 numstmt=1 count=0`, so `return lost, nil` was reached by NO test — deleting `bun_store.go:948-957` left 6 armed runs, the 22/22 module and `-race` green. **The missing case is the second sanctioned creation path.** `Service.Create` writes through `BunStore.Insert`, which takes NO provider lock and runs NO election — the very finding TKT-188d recorded and this ticket re-characterised in an earlier row. So an occupying row can exist for a provider the reservation's own serialisation never waited on, and an UNCOMMITTED row is invisible to the overlap re-check at ANY isolation level; the insert is then the statement the constraint refuses. `TestBunStoreItest_ReservePendingReportsAThirdPartyRefusalAsOneLostSlot` drives exactly that, ordering the third party's commit strictly after the reservation has parked in the constraint's wait (its own tagged `application_name`, read from `pg_stat_activity`) or returned, so both shapes of PostgreSQL's exclusion check are honoured and neither passes vacuously. **What this does NOT change:** the layering is unchanged (the lock elects and attributes, the constraint refuses the write), the mapping is unchanged (`23P01` → `ErrSlotUnavailable` → the lost-slot OUTCOME), the constraint's shape and `OccupiesSlot()`'s ruling are untouched, and `idempotency_key TEXT UNIQUE` is untouched. **What it corrects:** "covered by a HERMETIC contract test" was accurate about the FUNCTION (`TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot`) and overstated about the CALL SITE, which no hermetic test could reach and no hermetic test reached. The branch-level comment in `slot_exclusion_error_test.go` repeating the same claim is corrected in the same commit, and a hermetic STRUCTURAL pin now guards the wiring on runs where no venue is armed | Reversing this ticket's own rejection of a production `sql.TxOptions` field (rejected: **the rejection STANDS and is not reversed.** The new mechanism needs no seam, no isolation default and no production edit, so the design decision about the store's isolation level remains `database-lead`'s and the ADR lane's — the earlier row was right about what it rejected and wrong only about reachability); `ALTER ROLE … SET default_transaction_isolation` (rejected: already rejected in that row — NEW sessions only, nondeterministic under a pool, and a leaked setting poisons sibling tests in one process); raising the isolation level from a test via a store option (rejected: it would have needed the same production field that row rejected, when a real scenario reaches the branch at the default level anyway); a hermetic fake driver returning a synthetic `23P01` (rejected: it measures the fake's plumbing, and for a branch whose entire content is that a REAL refusal reaches a caller); deleting the branch and letting the sentinel propagate (rejected: still rejected, and now with a live scenario attached that makes the second spelling reachable rather than theoretical); leaving the phrase as written (rejected: it is the sentence a future reader would trust to skip this branch, and it is why F-1 survived) |
| 2026-10-04 | **(`database-lead`, close) THE FIVE ORPHANED 5432 VENUES ARE DROPPED — five databases and four roles — on the rule "a venue is dropped unless an in-progress ticket still needs it", not on the rule "a ticket named it"** | Every venue that names one of these five (`TKT-191:139`, `:431`, `TKT-193:420`, `TKT-194:210`/`:271`/`:971`, and this ticket's own `tkt213_venue`) belongs to a ticket that is `done` or is closing in this same commit, so the naming is a historical fact rather than a live dependency; two of the five (`csprngtest_tkt193`, `tkt195appdb`) are named by **no ticket at all** and survived only because nobody owned venue lifecycle. The venue docs added at `177fb33e` are why this is a rule rather than a preference: an unowned venue on 5432 is a place an isolation test can be pointed that asserts nothing, and the durable cluster's ledger (26-27 rows) is behind HEAD's chain besides. Disposability was measured rather than assumed — an exact `count(*)` census showed `schema_migrations` was the only table with any row in all five, and no cluster ACL or role membership referenced any of them | Dropping all five on the strength of the inventory list alone (rejected: the list is not evidence of need; the need determination is, and it was done per venue against every tracked reference); keeping them "in case a lane wants one" (rejected: the sanctioned path already exists — `provision-rls-venue.sh` creates a qualified venue in seconds — so retention buys nothing and costs the port-discipline the docs now record); dropping `csprngtest_app` alongside them (rejected: it is the nx gate's own provisioned venue, not an orphan, and the audit verified it intact afterwards); dropping `csprng_app` / `csprng_rls_test` as roleless leftovers too (rejected: outside this audit's brief and with no established owner — recorded as an observation instead); touching the 15432 venue's data (rejected: it is the sanctioned scratch venue and it is disposable by design, but nothing here needed it); recreating any venue to re-run a bar (rejected: `provision-rls-venue.sh` is the only sanctioned creator, and no bar needed re-running) |
| 2026-10-04 | **(`database-lead`, DRI acceptor) ACCEPTED AS BUILT — the pre-existing-overlapping-rows position: `000030` FAILS LOUDLY and the migration contains no remediation SQL** | The two positions this ticket named for its acceptor are accepted as the lanes recorded them, and the acceptance is mine to give because the row that raised them deferred it (`awaiting database-lead's acceptance`, `:881`) rather than assuming it. The reasoning is the row's and it holds: `ADD CONSTRAINT` validates every existing row, a migration that cancels a booking to make itself apply would decide a money-attached state-machine question that is not its own (ADR-007's `HELD → CANCELLED` is unresolved), and destroying the evidence of a detected double-booking on the one table whose purpose is to be trustworthy is the exact loss the invariant exists to prevent. What I added is the measurement the acceptance needed and did not have: the operator query from the `.down.sql` run over **every** `bookings` table on the durable cluster returns **0 overlapping groups** (`csprngtest`, `csprngtest_app` template tables 0 rows; `csprng`'s nine materialised tenant schemas all 0 rows; the five venues since dropped all 0 rows), so the loud failure has nothing to fail on today and the acceptance costs nothing to hold | Auto-remediation SQL (rejected, and now also unnecessary: with 0 overlapping groups measured, there is no row for it to decide about); `NOT VALID` + deferred `VALIDATE` (rejected: it lands the constraint un-enforced and the validation step is the thing that fails); accepting it with the blast radius assumed rather than measured (rejected: an acceptance whose cost depends on unexamined data is a guess wearing a signature); deferring the acceptance to keep the ticket open (rejected: nothing about it was undecided — deferring would have left a `done` ticket carrying an undischarged acceptor role) |
| 2026-10-04 | **(`database-lead`, DRI acceptor) ACCEPTED FOR THIS TICKET — the red-on-drift TEST in place of a compile-time derivation of the status list; the relocation alternative stays an OPEN QUESTION, not a rejection** | The second position the ticket left open is a real trade-off, so accepting it needs its price stated: the token list lives in `models` and the ruling lives in `booking`, and the import arrow (`booking` imports `models`) makes a compile-time derivation impossible without moving one of them. The binding that replaces it is the sanctioned one — the same shape `AvailabilityChecks`/`AvailabilityIndexes` already use — and it is proven anti-vacuous in both directions by two mutation kills with digest-checked reverts, which is the strongest evidence available short of the derivation itself. The price is that a future edit to `OccupiesSlot()` or to the token list is caught by a **test**, so the window in which they disagree is a red suite rather than a compile error. That is an acceptable window for a closed vocabulary on a table whose rows are the money-adjacent state | Relocating `statusVocabulary`/`OccupiesSlot()` into a leaf package both could import (rejected **for this ticket**, NOT rejected in principle: it is the only way to remove the duplication outright, and it is a cross-lane refactor of a file that ADR-007, TKT-143 and the schema ERD cite **by line number** — `status.go:147-153` is quoted in this ticket's own AC 3, so moving it silently re-points live citations the way the ADR lane's amendment was written to avoid); init-time registration from `booking` (rejected earlier and not revisited: it would make the guarantee depend on a domain package being LINKED, so `cmd/migrate` and any future tool would provision tenants with no constraint and no error); accepting it silently (rejected: an accepted trade-off that is not written down is the same as an unnoticed one) |
| 2026-10-04 | **(`database-lead`, close) CLOSED 4/4 — and the close surfaced a REAL residual the ACs do not cover: a tenant schema materialised before `000030` does not inherit the constraint until it is re-provisioned** | Counting rather than assuming found it: `csprng` holds nine materialised tenant `bookings` tables, eight carry `bookings_slot_no_overlap` and **`tenant_ggez` does not**, though it has all three slot columns — it predates the change and nothing re-ran the applier for it, because `EnsureTenantSchema` is called at provision/seed time (`provisioner.go:503`, `seed/store.go:151`) and not per tenant on every startup. So the guarantee as landed covers the template and every **newly** materialised tenant; an existing tenant inherits it on re-provision. Recording it here rather than closing over it, because the P2 band is precisely "data-integrity risk in landed code" and a tenant quietly without the single-winner invariant is that, whatever the ACs say. **No AC moves:** AC 1 and AC 2 measure the template, and the materialised-tenant proof provisions a fresh schema | Backfilling the gap in this ticket (rejected: a migration that rewrites every existing tenant schema is a different and much larger decision, and migration-policy §1 forbids AutoMigrate across tenant schemas — the same reasoning that made `ensureTenantExclusions` refuse to tolerate a missing column); re-provisioning `tenant_ggez` by hand to make the number tidy (rejected: it would fix the symptom on one dev database and destroy the evidence that the gap is real for every existing tenant); leaving it out of the record because no AC mentions it (rejected: this is the exact class of finding a close is for — the ACs were the lanes' bar, and the bar is not a reason to stop looking); opening a ticket from here (rejected as this lane's call — recorded with a named owner instead, per the precedent of the ADR-007 §3.1/§4 contradiction) |

## Verification

### CLOSE — `database-lead`, 2026-10-04T10:59+08:00 · 4/4 ACs · gate GREEN on the measured surface

**Verdict: CLOSED.** Every AC is checked against recorded evidence; AC 1 and
AC 2 were additionally re-measured first-hand on the live venue minutes before
it was dropped, and both reproduced exactly. Nothing was ticked on the
strength of new work — the four lanes' evidence was already on record, and this
close verifies, ticks and records rather than rebuilds.

**Gate — cited, not re-run by me, and the citation is precise about which
tree it covers.** The independent gate is recorded in
`docs/sessions/2026-10-04.md:750-758` (the TKT-188d close, `backend-qa` /
`backend-testing`), measured on the **15432** scratch venue with
`csprngtest_app` asserted `NOSUPERUSER` + `NOBYPASSRLS` — the documented
sanctioned venue, never 5432:

| Gate line | Recorded result |
| --------- | --------------- |
| `go build` / `go vet ./...` | clean, no output |
| `gofmt -l` | empty |
| armed `internal/booking` | **165 top-level / 497 subtests, 0 SKIP, 0 FAIL** ×4 |
| armed `-race` | **0 DATA RACE** ×4 |
| unarmed run | 637 PASS / 18 SKIP ×3 (hermetic half stands alone) |
| `go test ./...` | **22/22 packages** |
| `npx nx run core:test --skip-nx-cache` | green ×2 |
| coverage | `internal/booking` **89.2%**, `internal/models` **81.6%** — gate is 60% |
| AC bars re-run | matched-test counts 8 / 13 / 91 / 23 / 36 `=== RUN` lines, exit 0 each |

**Why that gate covers this ticket's code.** It was measured on the tree at
`6c50c30e` (TKT-188d's close), and `git diff 6c50c30e HEAD -- apps/core` is
**empty** — every `apps/core` byte the gate exercised, including
`internal/booking`, `internal/models`, `internal/db`, `000030` and
`provision-rls-venue.sh`, is identical at HEAD. The only commits after that
point are `apps/signal` from another lane.

**Disclosure, so nobody reads this close as more than it is.** QA signed the
**post-F-3 tree**: TKT-188d's re-gate found that a production change
(`15cc3c7d`, hoisting `mapStoreError` above the sentinel test) landed *after*
the gate it had run, and the re-run above is on the fixed tree — so the numbers
stand for HEAD, but the delta is TKT-188d's to account for, not this ticket's.
That change touches `internal/booking`'s error fold, which is this ticket's
seam; it makes a cross-provider same-key duplicate replay the original booking
instead of answering 409, which no AC here measures. Recorded, not waved.

**Coverage, stated three ways because they differ and none of them
contradicts another:** the independent gate measured `internal/booking` **89.2%**
/ `internal/models` **81.6%**; the backend-lead lane measured `internal/booking`
**88.9%**; the schema lane measured `internal/booking` **82.2%** /
`internal/models` **81.6%** / `internal/provision` **82.6%**. The schema lane's
`internal/booking` figure predates the backend lane's tests landing, which is
why it is lower; all three are far above the 60% gate. No package in `internal/`
is below it because of this ticket.

**Per-AC basis.** AC 1 — PASS, live `23P01` + exact `pg_get_constraintdef`,
re-measured by me and matching the recorded transcript. AC 2 — PASS, three
inserts / exit 0 / predicate partial, re-measured by me, plus the half-open,
different-provider and non-occupying shapes. AC 3 — PASS on the recorded
PASSED-not-SKIP run and its two-directional mutation kills; I verified the
test derives its expectation from `OccupiesSlot()` over the full vocabulary and
compares both directions, and did **not** re-run it. AC 4 — tick stands on the
devops lane's fresh-venue runs and its non-vacuous negatives on the pre-change
SHA; I verified the script step is present at HEAD. The reasoning under each
box records which of those is cited and which is first-hand.

**What this close does NOT close.** Three items are open at close and are
recorded as open, not absorbed:

1. **`Priority: P2` is provisional and unratified.** The band is the product
   DRI's to set; ratification is still outstanding and is now the only thing
   standing between this ticket and a settled priority. The level is
   **unchanged** — not promoted, not demoted, and per the scale a `done` ticket
   keeps the level it closed with, so this is not a candidate for silent
   re-levelling either. Only a dated decision-log row naming the old level can
   move it, and that row is the product DRI's to write.
2. **ADR-007's internal contradiction** (§3.1 Steps 2/4 and §4.2 assume a
   stored `slots` table; §1.2:69 says generated slots are not stored). ADR
   lane's instrument; ADR-007's `accepted` status is user-only and its text
   above the amendment is byte-frozen. Verified intact, below.
3. **The single-home duplication** the import graph forces (the status tokens
   live in `models`, the ruling lives in `booking`, and a red-on-drift test is
   the binding). Accepted as built for this ticket — dispositioned below — with
   the relocation alternative left as an open question for whoever owns the
   vocabulary.
4. **NEW, measured at this close — a tenant schema materialised BEFORE
   `000030` does not carry the constraint until it is re-provisioned.** The
   chain owns `tenant_template`; per-tenant schemas get the constraint only
   through `EnsureTenantSchema`, which runs at provision/seed time
   (`internal/provision/provisioner.go:503`, `internal/seed/store.go:151`) and
   not on every startup for every existing tenant. The shared dev database
   proves the consequence rather than arguing it: of nine materialised tenant
   schemas in `csprng`, **eight carry `bookings_slot_no_overlap` and
   `tenant_ggez` does not** — it has all three slot columns and simply predates
   the change, so nothing re-ran the applier for it. The guarantee is therefore
   enforced on the template and on every **newly** materialised tenant, and
   inherited by an existing tenant only on re-provision. No AC is affected (AC 1
   and AC 2 are about the template, and the materialised-tenant proof uses a
   freshly provisioned schema), and this is not a defect in `000030` — a
   migration rewriting every existing tenant schema would be a different and
   much larger decision. But it is a data-integrity gap that is invisible until
   someone counts, which is why it is recorded here, in the decision log, and as
   a Risk. **Owner:** whoever owns tenant lifecycle / the booking surface going
   live. The cheapest closure is a re-provision sweep or an explicit backfill
   decision; neither is this ticket's to take, and inventing one would be
   speculation.

**ADR-007 status confirmed intact after the amendment** (verified, not
assumed): `Status: accepted` at HEAD; the amendment commit `72a067a7` is
**379 insertions / 0 deletions** on the ADR, so the accepted text above it is
byte-frozen; and `git log -S'- **Status:** accepted'` on that file returns
exactly one commit, `1618a6ac` (2026-09-06), the ADR's own creation — so **no
agent set or changed the status at any point**, exactly as AGENTS.md requires.
The amendment's authorization basis is recorded in the ADR itself
(`Amendment 2026-10-04`, "Authorization basis"): the direct, final user
decision of 2026-10-04 — *"go with db exclusion constraint"* — with the user as
acceptor of record and no status needing to be set. One staleness noted, not
edited (the ADR lane's file): the amendment's header calls TKT-213 `draft`,
which was true when it was written at 08:00 and is now `done`.

**As DRI acceptor I dispose the two positions this ticket explicitly left to
me**, both recorded as new decision-log rows rather than edited into the rows
that raised them:

- **Pre-existing overlapping occupying rows: ACCEPTED as implemented — fail
  loudly, no remediation SQL in the migration.** The operator query is printed
  in the `.down.sql`, and the file contains no `UPDATE`/`DELETE` (asserted by a
  test). A migration that cancels a booking to make itself apply would
  manufacture a state-machine decision on the one table whose purpose is to be
  trustworthy, and ADR-007's own `HELD → CANCELLED` question is unresolved.
  The blast radius today is **measured zero, not assumed**: I ran the operator
  query `000030`'s `.down.sql` prints — `GROUP BY provider_id,
  tstzrange(slot_start, slot_end) HAVING count(*) > 1` — over every `bookings`
  table on the durable cluster. `csprngtest` and `csprngtest_app`:
  `tenant_template.bookings` holds 0 rows, 0 overlapping. `csprng`: nine
  materialised tenant schemas, every `bookings` table 0 rows, 0 overlapping.
  The five venues dropped in the audit: 0 rows in every table. So `ADD
  CONSTRAINT` had nothing to refuse anywhere — which is exactly why this
  acceptance is about the *post*-apply behaviour an operator meets next, not
  about a migration that had to survive existing damage.
- **The red-on-drift test in place of a compile-time derivation: ACCEPTED for
  this ticket, alternative left open.** `booking` imports `models`, so `models`
  cannot import `booking` and no value computed in `booking` can reach the
  registry. The sanctioned shape is already used elsewhere
  (`AvailabilityChecks`/`AvailabilityIndexes`), and it is proven
  anti-vacuous by two mutation kills with digest reverts. Relocating the stored
  status vocabulary into a leaf package both could import is the only way to
  remove the duplication outright, and it is a cross-lane refactor of a file
  ADR-007, TKT-143 and the schema ERD cite by line number — not this ticket's
  to take, and not this ticket's to need.

**Commits** — every one carrying `Refs: TKT-213`, verified present and
reachable: `b76c62cb`, `8c3448c6`, `72a067a7`, `1ee164fc`, `3d5e79a5`,
`696af6a4`, `84b2179e`, `2a75f49a`, `740941f4`, `01d3f450`, `da46f907`,
`d542437e`, `02f49307`, `73ff8656`, `1d3487fc`, `177fb33e`, `2893feac`,
`860ad449`, `b4934b4`, plus this close commit. Cross-referenced and NOT
claimed: `15cc3c7d`, `ad536888`, `6c50c30e` (TKT-188d's F-3 fix, its guards and
its close — all `Refs: TKT-188d`) and `6c099df6` (`apps/signal`, TKT-215).

### Orphaned-venue audit (close-time addendum, `database-lead`)
See the "Orphaned-venue audit on the durable cluster (5432)" section above for
the need determination, the disposability census, the drops and the
before/after inventory.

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

> **SUPERSEDED IN PART 2026-10-04 (devops).** The heading and the reasoning
> below are left exactly as the schema lane wrote them. The script has since
> been edited (`2893feac`) and this section is no longer the whole truth: see
> "AC 4 — the fresh-venue half (devops) — PASS, script edited" below for the
> bar actually met on a script-created database, and the `(devops)`
> decision-log rows for the measured correction to the reasoning here
> (`ensureTenantExtensions` is a second self-sufficient install site, so the
> chain was never the only one).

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

### AC 4 — the fresh-venue half (devops) — PASS, script edited

**Lane:** `devops`. **File owned and changed:**
`apps/core/scripts/provision-rls-venue.sh` (one file, one logical change).
**Commit:** `2893feac` — *feat(core): install btree_gist on a venue this script
creates*. The step added is a `CREATE EXTENSION IF NOT EXISTS "<name>"`
issued after the `CREATE DATABASE` block, as the venue role, from inside the
target database, guarded by a `pg_extension` probe; see the four `(devops)`
decision-log rows above for the placement, the probe, the warning class and
the framing correction.

**The step, exactly** (all of `scripts/provision-rls-venue.sh`, post-commit):

```bash
readonly REQUIRED_TRUSTED_EXTENSIONS="btree_gist"
psql_venue() { env -u PGPASSWORD PGUSER="$ROLE_NAME" PGDATABASE="$DB_NAME" psql -tAX -v ON_ERROR_STOP=1 -c "$1"; }
# …per extension: probe pg_extension → CREATE EXTENSION IF NOT EXISTS "<name>"
#   (only when the probe found nothing) → re-read pg_extension and report.
```

**Scratch venues used, all provisioned through the script, all removed:**

| Venue | Cluster | Role attrs measured | Purpose | Removed |
| ----- | ------- | ------------------- | ------- | ------- |
| `tkt213_extneg` | 5432 | `NOSUPERUSER NOBYPASSRLS LOGIN` | negative bar at pre-change SHA `da830fd2` | yes |
| `tkt213_extneg2` | 5432 | `NOSUPERUSER NOBYPASSRLS LOGIN` | the bare-`EXCLUDE` negative (`42704`) | yes |
| `tkt213_extdevops` | 5432 | `NOSUPERUSER NOBYPASSRLS LOGIN` | post-change bar + re-runs + RLS lane | yes |
| `tkt213_final`, `tkt213_verify` | 5432 | `NOSUPERUSER NOBYPASSRLS LOGIN` | re-verification of the final bytes | yes |
| `tkt213_warnprobe` | 15432 (`pgtest`) | `NOSUPERUSER NOBYPASSRLS LOGIN` | warning-path observation on the disposable cluster | yes |

**1 — Fresh provision, extension present.** On a database the SCRIPT created:
script exit 0, `extension btree_gist INSTALLED (1.8, installed by the database
owner)`, and the AC-4 query run verbatim on the DSN the script printed returns
exactly one row `btree_gist|1.8` (count = 1). Repeated on three venues
(`tkt213_extdevops`, `tkt213_final`, `tkt213_verify`) and on both clusters.

**2 — The tenant path creates the constraint there.** The real
`models.EnsureTenantSchema` was run against each fresh venue through a
throwaway harness in the gitignored `apps/core/cmd/tmp/` scratch directory
(deleted afterwards; no tracked file touched). It reports
`bookings_slot_no_overlap` as
`EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&) WHERE ((status = ANY (ARRAY['pending'::text, 'held'::text, 'confirmed'::text])))`
and the overlapping occupying insert is refused with **SQLSTATE `23P01`**, so
the constraint is LIVE, not merely present. The TEMPLATE surface was proven by
the repo's own RLS lane run against a fresh venue: `applied 30 migration(s)
from the chain discovered in ../../migrations (000001 … 000030)`, all of
`internal/db` PASS, ledger tail `000030`, and `pg_constraint` on
`tenant_template.bookings` carries the same clause. **Honest caveat, and it
corrects the framing above:** `EnsureTenantSchema` installs the extension
itself (`tenant.go:434` before `:437`), so this check does NOT discriminate
the script's change — it would have passed on an un-extended venue too. The
check that does discriminate is 5.

**3 — Idempotency.** Four consecutive re-provisions of one venue: exit 0 each
time, `created=0 found=2`, `extension btree_gist found existing (1.8)`, no
statement issued, `pg_extension` still exactly one row at 1.8. The statement's
own idempotency was verified separately against the server (re-issuing it
verbatim emits `NOTICE: extension "btree_gist" already exists, skipping` and
`CREATE EXTENSION`, changing nothing). The nx gate re-run confirms the
no-op path on the shared venue: `created=0 found=2` + `found existing (1.8)`,
`csprngtest_app` still owned by itself and still at ledger `000030`.

**4 — Role attributes and RLS protections unchanged.** Measured from
`pg_roles` on the fresh venue: `rolname=tkt213_extdevops, rolsuper=f,
rolbypassrls=f, rolcanlogin=t, rolcreatedb=f, rolcreaterole=f`;
`has_database_privilege(…,'CREATE') = t` and it owns its database. The
isolation evidence is not a row read but a lane run: `go test ./internal/db/
-count=1 -v` against that venue is **all PASS**, including
`TestRLSMembershipsTenantIsolation`, `TestRLSInvitationsTenantIsolation` and
`TestRLSOpaqueRecordsTenantIsolationAndB1Exemption`, and the lane's
`ensureForceRLS` guard (`CheckRLSVenue`) **fails rather than skips** on a
venue whose role or tables are unqualified — so a green run here is real
evidence. Three `public.*` tables measured `relrowsecurity AND
relforcerowsecurity`. The script's change touches none of this: it issues
`CREATE EXTENSION` and nothing else, and the role block that creates the role
is untouched.

**5 — Negative check, and it is NOT vacuous.** Two negatives, on venues
provisioned by the script at its PRE-CHANGE SHA (`da830fd2`):

- The AC-4 query itself returns **0 rows** on the un-extended venue where it
  returns exactly one row after the change — so the bar cannot be satisfied
  trivially by "the extension is always there".
- The bare `EXCLUDE` clause — `000030`'s `ALTER` without the chain's leading
  `CREATE EXTENSION`, i.e. the bare-`EXCLUDE` path this step exists for —
  **fails** on the un-extended venue and **succeeds** on the script-provisioned
  one:

  ```
  ERROR:  42704: data type uuid has no default operator class for access method "gist"
  HINT:  You must specify an operator class for the index or define a default operator class for the data type.
  LOCATION:  ResolveOpClass, indexcmds.c:2277
  ```

  Same statement, same session, same database shape; only the provisioning
  differs. (Note the hint's wording in the refusal measured below: the server
  says "Must have CREATE privilege on current database" when the real cause is
  that the role does not own the database — the script's warning names the
  prerequisites instead of repeating that hint.)

**6 — Warning path (a refusal is reported, never absorbed).** Observed twice.
Once with only script-created objects: role `csprng_app` (an existing
NOSUPERUSER repo role) pointed at the script-created `tkt213_extneg2`, which
that role does not own and which has no `btree_gist` → `ERROR: permission
denied to create extension "btree_gist"`, then the script's WARNING block,
then the greppable stdout line `btree_gist: NOT INSTALLED on tkt213_extneg2`,
`extensions required=1 present=0`, **exit 0**, venue intact and `pg_extension`
on it still holding only `plpgsql` (a failed install leaves nothing behind).
The warning names both prerequisites, prints `has_database_privilege(...)` to
run, and states that the chain and `ensureTenantExtensions` still cover the
reachable paths.

**QA gate.** `bash -n` clean. `npx nx run core:test` — **green** on the
committed bytes (`NX Successfully ran target for project core`, 22.5s,
`internal/db` and `internal/models` both `ok`), which is the real consumer of
this script: `scripts/test.sh` provisions, parses the `KEY=VALUE` DSN line
back off stdout and runs the suite. The stdout contract is unchanged — the two
`CSPRNG_*` lines are still the last two lines. `shellcheck` is NOT installed on
this machine and was not installed (no sudo), so the file is unlinted beyond
`bash -n`; recorded rather than glossed.

**Cleanup.** All five venues dropped (`DROP DATABASE` + `DROP ROLE` on 5432
as `csprng`; the 15432 pair as `pgtest`). Post-cleanup inventory on 5432 is
byte-identical to the pre-work baseline, databases and roles both:
`csprng csprngtest csprngtest_app csprngtest_tkt191 csprngtest_tkt193 postgres
template0 template1 temporal temporal_visibility tkt194_scratch tkt195appdb
tkt213_venue`. On 15432 the `tkt213_%` query returns `(none)` for both
databases and roles.

**Not mine, left in place, recorded:** `tkt213_venue` (role + database) still
exists on 5432. It was present in this lane's pre-work baseline — it is the
schema lane's leftover, flagged in its own Verification as droppable by
whoever owns venue lifecycle, and dropping another lane's venue is not this
lane's call.

**Could not verify.** (a) A venue whose `pg_hba` genuinely demands a password
for the passwordless venue role: NOT reproducible here — the `pgtest` pod
configures `scram-sha-256` and still accepted a role created with no password,
so the auth-refusal branch of the warning is recorded as a conditional in the
script, not as a measurement. (b) `shellcheck`. (c) A non-trust production
venue, i.e. the extension install as a venue owner on a cluster where this
script's admin DSN is the only privileged path — out of reach by design.

### BACKING LANE (backend-lead) — the `23P01 → ErrSlotUnavailable` fold and the dedupe race

Run 2026-10-04 by backend-lead against the **armed** venue named below. The schema
half above is `database-modeling`'s and is not re-run here; this lane touched no
migration, no SQL file and no `internal/models/**` file.

#### Commits

| SHA | Subject |
| --- | --- |
| `01d3f450` | `fix(booking): map 23p01 to a lost slot and re-read the dedupe key inside the provider lock` |
| `da46f907` | `docs(booking): cite adr-007 s1.2 for the no-slots-table claim, not s2.2` |
| `d542437e` | `test(booking): prove a slot exclusion reads as a lost slot, never a driver error` |
| `02f49307` | `test(booking): raise the dedupe race bar now that the key is read under the lock` |

#### The error-mapping shape, exactly

Two seams, because "which sentinel" and "what the caller sees" are different jobs.

**Store seam — `mapStoreError` (`bun_store.go`):**

```go
case "23P01": // exclusion_violation
        return ErrSlotUnavailable
case "23505": // unique_violation
        return ErrDuplicateKey
```

`ErrSlotUnavailable` is already in `mapStoreError`'s pass-through list, so the
in-transaction election's refusal and the constraint's refusal arrive as the
same value. `ReservePending` then normalises the constraint's refusal into the
SAME OUTCOME the election returns, via `lostElectionOutcome`:

```go
mapped := mapStoreError(err)
if lost, ok := lostElectionOutcome(mapped); ok {
        return lost, nil   // ReserveOutcome{SlotUnavailable: true}
}
return ReserveOutcome{}, mapped
```

so `SagaStore`'s contract — a lost election is `SlotUnavailable: true`, never an
error, and never with a booking id — holds on both refusal paths.

**Endpoint seam — `storeError` (`service.go`):**

```go
case errors.Is(err, ErrSlotUnavailable):
        return &APIError{Status: StatusConflict, Code: CodeSlotUnavailable,
                Message: "the requested slot is no longer available", Reason: "slot-taken"}
```

409, and a NEW machine code inside the existing 409 — see the decision log's first
new row for why it is not `IDEMPOTENCY_KEY_CONFLICT`. Without this case the
pre-existing `default` answers **503 `BOOKING_STORE_UNAVAILABLE`**, which is what
mutation kill 4 reproduces.

#### How the duplicate-vs-slot-loss distinction is made

Three mechanisms, each answering a different pairing, all converging on "the
original booking" or on "the window is gone":

| Pairing | Mechanism | Measured where |
| --- | --- | --- |
| same key, **same** provider | the **in-lock** re-read (step 3): holding the provider lock means the winner committed, and READ COMMITTED gives the re-read a fresh snapshot | `TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking`, `TestConcurrent_DupeKeyElectsOneRow/the_saga…` |
| same key, **different** provider | the constraint cannot collide (it is scoped per `provider_id`), so the insert raises `23505` and the post-transaction re-read returns the original row | the existing `ErrDuplicateKey` fallback in `ReservePending` |
| same key, **same** provider, but the election could not see the winner (isolation above READ COMMITTED) | `23P01` → `lostElectionOutcome` → `SlotUnavailable` | `TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot` (hermetic — see the measured note below) |
| genuinely different keys, overlapping window | `23P01` → `ErrSlotUnavailable` → 409 `SLOT_UNAVAILABLE` | `TestBunStoreItest_OverlappingInsertIsSlotUnavailableNotADriverError`, `…NonOccupyingRows…`, `…ServiceCreateDuplicate…` (contrast half) |

The precedence that makes the second and fourth rows hold simultaneously was
**measured, not assumed** (see the decision log): a row violating both constraints
reports `23505`, because unique indexes are checked before the AFTER ROW trigger
that enforces the exclusion.

#### New tests, with the armed/unarmed disposition stated

`-run` patterns that match nothing also exit 0, so counts are reported.

| Test | Armed result |
| --- | --- |
| `TestMapStoreErrorFoldsExclusionViolationToSlotUnavailable` | PASS (hermetic) |
| `TestMapStoreErrorKeepsSerializationFailureOutOfTheSlotSentinel` | PASS (hermetic) |
| `TestStoreErrorAnswersAConflictForALostSlot` | PASS (hermetic) |
| `TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot` | PASS (hermetic) |
| `TestBunStoreItest_OverlappingInsertIsSlotUnavailableNotADriverError` | PASS (armed, 0.24s) |
| `TestBunStoreItest_NonOccupyingRowsAreNotReportedAsASlotLoss` | PASS (armed, 0.26s) |
| `TestBunStoreItest_TheDriverReallyRaises23P01AndTheFoldTurnsItIntoALostSlot` | PASS (armed, 0.21s) |
| `TestBunStoreItest_OverlappingReservationIsOneLostElectionOutcome` | PASS (armed, 0.23s) |
| `TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking` | PASS (armed, 0.24s) |
| `TestBunStoreItest_ServiceCreateDuplicateReplaysRatherThanLosingTheSlot` | PASS (armed, 0.26s) |
| `TestConcurrent_DupeKeyElectsOneRow` (existing, bar RAISED) | PASS — 1 test / 4 subtests, 0 SKIP |

The six `TestBunStoreItest_*` cases are **SKIP, not PASS**, with no venue armed —
verified by running the same `-run` unarmed and reading the SKIP lines. They are
extra evidence, not an acceptance bar; the four hermetic cases above run
everywhere.

#### The three bars the dispatch named

- **(a) a genuine overlapping insert returns `ErrSlotUnavailable` and never a
  raw `23P01`** — `TestBunStoreItest_OverlappingInsertIsSlotUnavailableNotADriverError`
  asserts `errors.Is(err, ErrSlotUnavailable)`, `!errors.Is(err, ErrDuplicateKey)`,
  `!errors.Is(err, ErrSagaUnavailable)`, that neither `"23P01"` nor `"exclusion"`
  survives in the string, that the refused row does not exist, and that exactly
  one occupying row remains. The endpoint half is
  `TestStoreErrorAnswersAConflictForALostSlot`.
- **(b) a cancelled/expired overlapping row is NOT reported as a slot loss** —
  `TestBunStoreItest_NonOccupyingRowsAreNotReportedAsASlotLoss`. It is
  self-anti-vacuous: **window A** holds one PENDING occupant and three overlapping
  candidates — `CANCELLED` and `EXPIRED` must be ACCEPTED, then a second `PENDING`
  over the same window must be REFUSED as `ErrSlotUnavailable`. Identical shape,
  identical path, identical window, differing only in status, producing opposite
  outcomes; a table that refused everything would fail the first half. **Window B**
  holds two overlapping terminal rows and no occupant, and must still be
  reservable with `SlotHeld: true` and no error.
- **(c) the duplicate-idempotency race returns the original booking** —
  `TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking` (8 racers,
  one key, one window; every racer converges, **none** is `SlotUnavailable`, exactly
  one row) and the raised bar on TKT-188d's
  `TestConcurrent_DupeKeyElectsOneRow/the_saga_converges_every_racer_on_one_row`,
  which moved from "refused > 0 is acceptable, log it" to "`refused` must be 0 and
  every racer must converge".

#### Mutation kills — six, each reverted with a digest-identical proof

`sha256sum -c` on `internal/booking/*.go` after every revert: **all OK**, no diff
against the pre-mutation tree.

| # | Mutation | Test(s) that went RED | Revert proof |
| --- | --- | --- | --- |
| 1 | `bun_store.go`: delete the **second** (in-lock) dedupe read | `TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking` — 5 of 8 racers `was told the slot was gone; it carried a key it already owns` | digest check OK |
| 2 | `bun_store.go`: delete the `23P01` arm of `mapStoreError` | hermetic `TestMapStoreErrorFoldsExclusionViolationToSlotUnavailable` (9 assertions, incl. `laundered into the fail-closed 503 sentinel`); armed `…OverlappingInsert…` → `database error 23P01`; armed `…ServiceCreateDuplicate…` → **`a genuine slot loss = 503 BOOKING_STORE_UNAVAILABLE, want 409 SLOT_UNAVAILABLE`** | digest check OK |
| 3 | `bun_store.go`: widen `lostElectionOutcome` to accept ANY non-nil error | `TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot` — 4 of 6 cases flipped, incl. `a serialization failure: … reports lost=true, want false` | digest check OK |
| 4 | `service.go`: disable the `ErrSlotUnavailable` case in `storeError` | `TestStoreErrorAnswersAConflictForALostSlot` — `a lost slot = 503 BOOKING_STORE_UNAVAILABLE, want 409` | digest check OK |
| 5 | `service.go`: report the lost slot as `CodeIdempotencyKeyConflict` | `TestStoreErrorAnswersAConflictForALostSlot` — 3 assertions, incl. `both conflicts share code` | digest check OK |
| 6 | `bun_store.go`: delete the in-lock read (again), against TKT-188d's RAISED bar | `TestConcurrent_DupeKeyElectsOneRow/the_saga_converges_every_racer_on_one_row` — `5 of 6 racers were told the slot was unavailable … deduped = 1, want 6` | digest check OK |

Mutation 6 was run **7 times** and killed **6**; the seventh run's assertion text
was not captured by the output filter used at the time, so it is reported as a
kill with 6/7 measured rather than 7/7. Mutations 1 and 6 are the same edit against
two different bars, which is the point of running both.

#### Gates

- `go build ./...` → clean (whole module).
- `go vet ./...` → **no findings** (whole module).
- `gofmt -l internal/booking/` → empty.
- `go test ./internal/booking/ -count=1`, **armed** → `ok`, **5 consecutive runs**.
- `go test ./internal/booking/ -count=1 -race`, **armed** → `ok`, **3 consecutive
  runs**, no race reports.
- `go test ./internal/booking/ -count=1`, **no venue armed** → `ok`, 2 runs, so
  the hermetic half stands alone.
- `go test ./... -count=1`, **armed** → **22/22 packages ok, 0 FAIL**.
- Coverage: `go test ./internal/booking/ -coverprofile` + `go tool cover -func` →
  **88.9%** total statements (gate ≥ 60%). `mapStoreError` **100.0%**,
  `loadBookingIDByKey` **100.0%**, `OccupiesSlot` 100.0%,
  `lostElectionOutcome` 83.3%, `ReservePending` (durable) 74.1%, `storeError`
  71.4%. The uncovered remainder in the last two is the pre-existing error branches
  (`ErrNotFound` re-read, provider-lock miss, outage paths), matching the sibling
  adapters' profile.
- **Venue residue: none.** After the full armed module run,
  `information_schema.schemata` matching `tenant_book%` → `0` rows,
  `tenant_template.bookings` → `0` rows, `pg_extension` for `btree_gist` →
  `1.8` (unchanged, installed by the chain, not by this lane).

#### Environment reached (asserted, not assumed)

`postgres://tkt213_venue@localhost:5432/tkt213_venue?sslmode=require` →
**PostgreSQL 18.4 / Percona 18.4.1**, `current_database = tkt213_venue`,
`current_user = tkt213_venue`. `schema_migrations` tail is
`000027, 000028, 000029, 000030`; `pg_extension` carries `btree_gist|1.8`;
`tenant_template.bookings` carries `bookings_slot_no_overlap` with the definition
quoted under AC 1. Every armed run therefore went through the venue lane's own
wiring (`CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`),
because — as recorded above — `cmd/migrate` cannot apply the chain on this cluster
(`SQL_ASCII` on every database; pgdriver refuses `client_encoding != UTF8`). The
booking adapter's tenant schemas are built by `models.EnsureTenantSchema`, so the
constraint this lane measures is the one `internal/models` renders.

#### Measured directly on the venue (psql, `BEGIN` … `ROLLBACK`, no residue)

1. Duplicate `idempotency_key` **and** overlapping slot →
   `ERROR: 23505 … bookings_idempotency_key_key`, `LOCATION: _bt_check_unique,
   nbtinsert.c:666`. Unique index first.
2. Distinct keys, overlapping slot → `ERROR: 23P01 … bookings_slot_no_overlap`,
   `CONSTRAINT NAME: bookings_slot_no_overlap`.
3. Overlapping `cancelled` + `expired` rows, then a `pending` row over the same
   window → `INSERT 0 2 / INSERT 0 1`, exit 0. The predicate is partial.

#### Recorded, NOT fixed here

- ADR-007 §3.1 Steps 2/4 and §4.2 assume a stored `slots` table, contradicting
  §1.2 (`:69`). ADR lane's instrument; ADR-007 is byte-frozen above its amendment
  and `accepted` is user-only.
- `ErrSlotUnavailable`'s doc cites ADR-007 §3.1 step 2, a step that describes the
  un-landed `slots` mechanism. The CONTRACT the citation supports is real; the
  mechanism it names is not. ADR lane.
- `status.go`'s digest changed (`18ac38af…` → `dcc85d1c…`), so TKT-213's mutation
  kills #1/#2 and TKT-188d's mutation #3 now cite the pre-lane value. Their proofs
  were true of the file as it stood; this lane did not rewrite another lane's
  revert evidence.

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
  - **DONE 2026-10-04T10:58+08:00 (`database-lead`, venue-lifecycle owner for
    this close):** dropped, with four other orphaned venues, in the audit
    recorded below. The schema lane's leftover is gone from the durable
    cluster.

### Orphaned-venue audit on the durable cluster (5432) — `database-lead`, 2026-10-04T10:57–10:59+08:00

Run by `database-lead` as the venue-lifecycle owner at this ticket's close.
The trigger is this ticket's own residue plus four venues named in the devops
lane's post-work baseline (`:516-518`) as pre-existing and not-ours. The rule
applied, from `AGENTS.md` / `docs/house-rules.md` → "Test database venues"
(`177fb33e`): **a venue is dropped unless an in-progress ticket still needs
it**; provisioning is never improvised, so nothing here was created, and the
dedicated scratch venue on **15432** was not touched (read-only probe
below).

**Need determination, per venue — a repository-wide search of every tracked
file, not the inventory list alone:**

| Venue (5432) | Owning ticket | Ticket status at audit time | Still needed? |
| ------------ | ------------- | --------------------------- | ------------- |
| `csprngtest_tkt191` (db + role) | TKT-191 `:139`, `:431`; TKT-193 `:420` | `done` / `done` | no |
| `csprngtest_tkt193` (db + role) | **no ticket references it at all** — only the inventory lists above | — | no |
| `tkt194_scratch` (db; owner `csprngtest_app`, **no role of its own**) | TKT-194 `:210`, `:271`, `:971` | `done` | no |
| `tkt195appdb` (db + role `tkt195app`) | **no ticket references it at all**; TKT-195 is `done` and closed on the live dev DB, not on this database | — | no |
| `tkt213_venue` (db + role) | this ticket's own verification venue, recorded droppable above | `in-progress` → closing | no |

Cross-checked against the in-progress set before dropping anything: the only
tickets that could plausibly want a venue are TKT-197 (`in-progress`, and its
own text says it "makes the venue it will run on", §:201) and TKT-196
(`open`, whose deliverable is the *live dev* venue's role state, not a scratch
one) — **neither names any of these five**. Every ticket that does name one is
`done`, so its evidence is already recorded and re-derivable by
`provision-rls-venue.sh`.

**Disposability measured before each drop, not assumed.** `DROP DATABASE`
needs no argument here, so the evidence is what each venue *held*: an exact
`count(*)` over every user table (`\gexec` census, not `reltuples`), plus the
ledger tail, plus `btree_gist`. In **all five** the only table with any row at
all was `schema_migrations` — every application table, including
`tenant_template.bookings`, was empty — and no database ACL on the cluster
referenced any of the five roles, and no venue role was a member of anything
(`pg_auth_members`: `member_of = 0`), so the drops could not break another
role's grants.

| Venue | Ledger (rows; tail) | Tables with rows | Extensions | Role attrs |
| ----- | ------------------- | ---------------- | ---------- | ---------- |
| `csprngtest_tkt191` | 26; `…000024-000027` | `schema_migrations` only | `plpgsql` | `NOSUPERUSER NOBYPASSRLS LOGIN` |
| `csprngtest_tkt193` | 26; `…000024-000027` | `schema_migrations` only | `plpgsql` | `NOSUPERUSER NOBYPASSRLS LOGIN` |
| `tkt194_scratch` | 27; `…000024-000027` | `schema_migrations` only | `plpgsql` | owner `csprngtest_app` |
| `tkt195appdb` | 26; `…000024-000027` | `schema_migrations` only | `plpgsql` | `NOSUPERUSER NOBYPASSRLS LOGIN` |
| `tkt213_venue` | 30; `…000027-000030` | `schema_migrations` only | `plpgsql`, `btree_gist 1.8` | `NOSUPERUSER NOBYPASSRLS LOGIN` |

The four pre-existing venues sit one to three migrations behind HEAD's ledger
(26-27 rows against `000030`), which is the second, independent reason they
could not have served as an isolation venue now — a chain-parity assertion
would refuse them before the RLS policies were ever evaluated.

**Drops, all `rc=0`:**

```
DROP DATABASE csprngtest_tkt191 / csprngtest_tkt193 / tkt194_scratch / tkt195appdb / tkt213_venue
DROP ROLE     csprngtest_tkt191 / csprngtest_tkt193 / tkt195app / tkt213_venue
```

`tkt194_scratch` has no role of its own (its owner was `csprngtest_app`), so
**five databases and four roles** went, and `csprngtest_app` was left alone —
dropping it would have taken the nx gate's own venue with it.

**Before → after, provable.** Durable cluster `5432`
(`postgres://csprng:csprng-dev@localhost:5432/postgres?sslmode=require`):

| | before (10:58:31+08:00) | after (10:58:48+08:00) |
| - | ------------------------ | ----------------------- |
| databases (non-template) | `csprng`, `csprngtest`, `csprngtest_app`, `csprngtest_tkt191`, `csprngtest_tkt193`, `postgres`, `temporal`, `temporal_visibility`, `tkt194_scratch`, `tkt195appdb`, `tkt213_venue` (**11**) | the same list minus the five (**6**) |
| roles (non-`pg_*`) | `csprng`, `csprng_app`, `csprng_rls_test`, `csprngtest_app`, `csprngtest_tkt191`, `csprngtest_tkt193`, `tkt195app`, `tkt213_venue` (**8**) | the same list minus the four (**4**) |

Nothing else moved: `csprng`, `csprngtest`, `csprngtest_app`, `postgres`,
`temporal`, `temporal_visibility` and their ACLs
(`csprng_rls_test=CTc/csprng`, `csprngtest_app=CTc/csprng`) are byte-for-byte
the same as before, and the two roles left that were **not** on the drop list
(`csprng_app`, `csprng_rls_test`) are reported rather than touched — they are
outside this audit's brief, `csprng_app` is a live repo role named in the
devops lane's warning-path evidence, and a role with no database is not
residue this ticket created.

**The nx gate's venue, verified intact after the drops** (it was never a
candidate): `csprngtest_app` on 5432 reports ledger **30** rows,
`btree_gist 1.8`, and **1** `contype='x'` constraint on
`tenant_template.bookings` — so the gate's second template proof of the
constraint (recorded at `:776-781`) survives.

**The 15432 venue, untouched:** read-only probe after the drops →
`current_database = csprngtest`, ledger **30** rows, one table with rows, and
`pg_database` on that cluster is exactly `csprngtest`, `postgres` — no
`tkt213_%` or any other lane's residue. No write, no `DROP`, no chain
application: the `pgtest` pod's `emptyDir` data was not disturbed.

**Could not verify / out of scope.** (a) Whether any *unrecorded* lane is
mid-run against one of these five right now — determined from tracked
references and from `pg_stat_activity` (0 connections on all five at the
moment of the drop), which is the strongest evidence available without asking
every lane. (b) `csprng_app` and `csprng_rls_test` are roleless leftovers of
unknown origin; recorded, not dropped, because nothing in the brief or the
tracked record establishes an owner for them.

### Handoffs (not mine, recorded not silently dropped)

- `23P01 → ErrSlotUnavailable` in `internal/booking/mapStoreError`
  (`bun_store.go:323-338`) was **backend-lead's** per the dispatcher's
  instruction; the sentinel ruling is already recorded (ADR-007 §M4, and the
  decision log above). **DISCHARGED 2026-10-04** — implemented with no
  `ErrDuplicateKey` path, as recorded above and proven in the BACKING LANE
  Verification section.
- `apps/core/scripts/provision-rls-venue.sh` is **devops'**. Its bar (AC 4)
  is substantively met by the chain statement; a script-level
  `CREATE EXTENSION` would only matter for a venue whose first action is the
  `EXCLUDE` without the chain — recorded for that lane.
  - **DISCHARGED 2026-10-04 (devops):** done, as recorded above —
    `provision-rls-venue.sh` installs `btree_gist` on a database it creates
    (`2893feac`), and the bare-`EXCLUDE` path this handoff anticipated is
    measured: `42704 data type uuid has no default operator class for access
    method "gist"` without the step, success with it.
- ADR-007 §3.1 Steps 2/4 and §4.2 assume a stored `slots` table, which
  contradicts §1.2:69 ("Generated slots are not stored"). **Booking half
  DISCHARGED 2026-10-04 (backend-lead):** the same misquote propagated into
  `internal/booking/status.go` was corrected to cite §1.2, as a comment-only
  change — `OccupiesSlot()`'s ruling untouched. **ADR half NOT edited here**:
  ADR-007 is byte-frozen above its amendment and its `accepted` status is
  user-only, so the §3.1/§4 clauses are the ADR lane's instrument.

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
  - **RESOLVED 2026-10-04 (devops) — the script now installs `btree_gist` on a
    database it creates (`2893feac`); AC 4's fresh-venue half is closed and the
    bar was measured on four script-provisioned venues across both clusters.**
    Two corrections to the reasoning above, both measured by this lane and
    recorded in the decision log: `models.ensureTenantExtensions` ALSO installs
    it (so the chain was never the only self-sufficient site, and the bare
    `EXCLUDE` path is narrower and sharper than "every fresh venue"), and the
    bare `EXCLUDE` on an un-extended venue fails `42704 data type uuid has no
    default operator class for access method "gist"` — which is the confusing
    operator-class error this step exists to prevent. The "optional hardening"
    framing understated it: it is defence in depth for a real path, and the
    script is now the only one of the three install sites that runs before any
    schema exists. Evidence: Verification → "AC 4 — the fresh-venue half
    (devops)".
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
- **RESOLVED 2026-10-04 — the `23P01 → ErrSlotUnavailable` fold and the
  `Service.Create` / `SagaService.ReserveSlot` mappings are IMPLEMENTED**
  (backend-lead). `mapStoreError` folds `23P01` to `ErrSlotUnavailable`, never
  `ErrDuplicateKey`; `storeError` answers 409 `SLOT_UNAVAILABLE` so the
  pre-existing fail-closed default can never report a lost slot as a 503 store
  outage; and `ReservePending` normalises the constraint's refusal into the same
  `ReserveOutcome{SlotUnavailable: true}` the election returns. Both sanctioned
  creation paths and TKT-051's anticipated unique-constraint conflict path are
  covered. Proven by 10 new tests (4 hermetic, 6 armed) and six mutation kills —
  see the BACKING LANE section in Verification. **TKT-213 remains
  `in-progress`**: the schema lane's open risks and `database-lead`'s
  acceptance of the pre-existing-overlapping-rows position are untouched, and
  `database-lead` owns the close.
- **RESOLVED 2026-10-04 — the dedupe-before-lock race is FIXED and TKT-188d's
  named residual is closed.** `ReservePending` reads the idempotency key a second
  time inside the provider-row lock, so a duplicate that raced past the first read
  is handed the original booking rather than told it lost the slot. TKT-188d's own
  bar for that case moved from "log the refusal" to "every racer converges", and
  the raised bar is mutation-proven.
- **OPEN, recorded by measurement — at READ COMMITTED the constraint is
  unreachable through `ReservePending`.** The election's overlap re-check and the
  insert are separate statements, so any holder committed before the re-check is
  seen by it and the insert is never attempted. The constraint fires on that path
  only when the election cannot see the winner — above READ COMMITTED, which is
  ADR-007 §M3's named failure mode. This is the layering working as §M7 intends,
  not a defect; it is recorded because it bounds what the armed tests can prove
  about `23P01` on THAT path, and the normalisation branch is therefore covered
  hermetically.
- **OPEN, backend-lead + the ADR lane — the `SLOT_UNAVAILABLE` machine code is
  new inside the existing 409.** It is a strict refinement of an existing status
  (no new 4xx, no new response shape), and it is load-bearing: clients branch on
  the code and the two 409s need opposite remedies. If the product/API lane
  prefers a single 409 code, that is a rename of `CodeSlotUnavailable`, not a
  structural change.
- **RESOLVED 2026-10-04 (devops) — `provision-rls-venue.sh`.** (was: "OPEN,
  devops", duplicated as a second bullet above; the first of the two now
  carries the resolution and the reasoning, this one is superseded by it and is
  left as written per the append-only rule. Nothing about the script is open.)
- **OPEN, ADR lane — ADR-007 §3.1 Steps 2/4 and §4.2 assume a stored `slots`
  table.** Unchanged in substance; re-recorded with the sharper consequence that
  `ErrSlotUnavailable`'s own doc cites §3.1 step 2, so the sentinel a live code
  path returns is defined by a step describing a mechanism that never landed.- **OPEN, and NOT resolved by this close — `Priority: P2` is PROVISIONAL and the
  product-DRI ratification is still outstanding.** The band ("data-integrity risk
  in landed code") is the product DRI's to set; the ticket was cut with the level
  tagged `verify` for exactly that reason, and nothing in this close obtains the
  ratification. The level is deliberately **unchanged** — not promoted, not
  demoted, and not re-typed — and per the index scale a `done` ticket keeps the
  level it closed with, so there is no post-close window in which to "tidy" it
  either. Only a dated decision-log row naming the old level can move it, and
  that row belongs to the product DRI. **What ratification still has to weigh,
  now that the work is landed:** the latent double-booking path this ticket
  closed was real but unreachable by a caller (the booking surface is not
  HTTP-reachable, TKT-188a close disclosure 1), so the exposure the band
  describes was prospective; the residual in the next bullet is the live part of
  that band today. This is the single outstanding item between this ticket and a
  settled priority, and it is recorded as open rather than treated as closed by
  proximity.
- **OPEN, NEW at close, tenant-lifecycle owner — a tenant schema materialised
  BEFORE `000030` does not carry `bookings_slot_no_overlap` until it is
  re-provisioned or re-seeded.** Measured, not inferred: on the shared dev
  database `csprng`, eight of nine materialised tenant `bookings` tables carry
  the constraint and **`tenant_ggez` does not** (all three slot columns present;
  it simply predates the change and nothing re-ran the applier for it).
  `EnsureTenantSchema` is called at provision/seed time
  (`internal/provision/provisioner.go:503`, `internal/seed/store.go:151`), not
  per tenant on every startup, so the guarantee as landed covers the template and
  every **newly** materialised tenant. No AC moves on this — AC 1/AC 2 measure the
  template and the materialised-tenant proof provisions a fresh schema — and no
  migration should reach across existing tenant schemas (migration-policy §1
  forbids AutoMigrate there). But a tenant without the invariant is the P2 band
  realised, so it is recorded rather than closed over. Cheapest closure is a
  re-provision sweep or an explicit, reviewed backfill decision; neither is this
  ticket's to take.
