-- 000063_booking_fee_minor_units.up.sql
--
-- TKT-316f revision under accepted ADR-012f (user, 2026-11-22): fee_value
-- becomes ONE int64 integer-minor-unit value for BOTH fee modes. For
-- fee_kind=fixed the integer is currency minor units (3000 = $30.00); for
-- fee_kind=percent it is hundredths of a percent (1250 = 12.50%, bound
-- 0..10000). No string or decimal form survives; the column moves from
-- numeric(11,2) to BIGINT at the SAME identity (000062 is byte-frozen).
--
-- WHY (migration-policy §1 — migrations carry a production-only purpose):
-- the landed 000062 column stores the fee value of record behind
-- PATCH /v1/tenants/{slug} and GET, which the admin page renders live.
-- Without an encoding conversion the int64 carrier would read the old
-- decimal column as a different quantity (2.50 would become 2, not 250).
-- This migration re-encodes every persisted row in place so the value of
-- record keeps its meaning across the type change, refuses malformed rows
-- instead of coercing them, and resets the default to the integer-literal
-- zero the model now pins. No join, side table or read-path re-derivation.
--
-- SINGLE FAIL-CLOSED AUTHORITY (TKT-316f R5 / ADR-012f D4): the closed sets
-- {commission,surcharge} / {percent,fixed} and the bounds are enforced ONLY
-- by the core journey validator (JourneyError{CodeValidationFailed} ->
-- gRPC InvalidArgument -> HTTP 400 -> generic client denial; no value echo,
-- no new denial class). fee_application and fee_kind stay plain TEXT with NO
-- DB CHECK; this migration neither adds a CHECK nor reinterprets a kind.
--
-- GENERATION (migration-policy §1 Go-first stage 4 — MACHINE GENERATED,
-- NEVER HAND-WRITTEN): Bun v1.2.18 migrate.NewAutoMigrator(...)
-- .CreateSQLMigrations, run 2026-11-22 against the pgtest scratch venue
-- (postgres://…@localhost:15432/csprngtest, pgx stdlib driver with
-- client_encoding=UTF8). The landed got state was materialised in a
-- dedicated `_fee_gen` shadow schema: the pre-revision fee trio (fee_value
-- numeric(11,2) NOT NULL DEFAULT '0.00') with a parseable `type:numeric`
-- shadow tag (Bun's parseLen cannot Atoi "11,2"); migrate.WithModel supplied
-- the int64/BIGINT target. The emitted pair (verbatim) was:
--   up:
--     CREATE SEQUENCE tenants_id_seq START WITH 1 OWNED BY tenants.id;
--     ALTER TABLE "_fee_gen"."tenants" ALTER COLUMN "id" SET DEFAULT nextval('tenants_id_seq'::regclass);
--     ALTER TABLE "_fee_gen"."tenants" ALTER COLUMN "fee_value" SET DATA TYPE bigint, ALTER COLUMN "fee_value" SET DEFAULT 0;
--   down:
--     ALTER TABLE "_fee_gen"."tenants" ALTER COLUMN "fee_value" SET DATA TYPE numeric, ALTER COLUMN "fee_value" SET DEFAULT 0.00;
--     ALTER TABLE "_fee_gen"."tenants" ALTER COLUMN "id" SET DEFAULT nextval('_fee_gen.tenants_id_seq'::regclass);
-- No other statement was emitted. Venue left as found: the throwaway
-- `_fee_gen` schema was dropped after the run.
--
-- DISCLOSED TRANSCRIPTION EDITS (model≡SQL is authoritative; no identity,
-- nullability or default SEMANTIC was changed beyond the ruled re-encode):
--   1. Quoted identifiers unquoted to the executable template form
--      (`"_fee_gen"."tenants"` -> `public.tenants`), the 000062 / 000060
--      header precedent; ddlparity's ALTER regex accepts unquoted names.
--   2. The two shadow-`id` SEQUENCE statements are DROPPED: artifacts of the
--      throwaway surrogate `id` (autoincrement), not a change to the real
--      `public.tenants.id` (a UUID with gen_random_uuid()).
--   3. `SET DATA TYPE` rendered as `TYPE` — identical DDL, house spelling.
--   4. `USING (fee_value * 100)::bigint` added on up. The generated bare
--      type change ROUNDS: numeric->bigint maps 2.50 -> 3 and
--      999999999.99 -> 1000000000, a 100x corruption (database-lead's
--      executed evidence recorded at ADR-012f F3.1). `v*100` is exact:
--      250, 1250, 99999999999, and 99999999999 < 9223372036854775807.
--      This one-time multiply is the named encoding exception to the
--      steady-state "never divide by 100" rule (ADR-012f F3.4).
--   5. A fail-closed pre-conversion guard is added (ADR-012f F3.2). The diff
--      engine emits no guard; with no DB CHECK a second writer can leave a
--      malformed row, so the guard refuses it rather than clamping or
--      warning-and-continuing.
--   6. Down: scale restored to `numeric(11,2)` and DEFAULT quoted `'0.00'`
--      (the diff emitted scale-free `numeric` and a bare `0.00`); the
--      explicit `USING (fee_value::numeric / 100)` is the inverse of edit 4
--      and leaves no integer values in a two-decimal column (ADR-012f F3.3).
--
-- Rollback: the .down.sql divides by 100 and restores numeric(11,2) with
-- the old string default. No lane-minted data is lost by the inverse.

DO $fee_minor_units_guard$
DECLARE
  bad_rows bigint;
BEGIN
  SELECT count(*) INTO bad_rows
  FROM public.tenants
  WHERE fee_value IS NULL
     OR fee_value < 0
     OR fee_value > 999999999.99
     OR (fee_kind = 'percent' AND fee_value > 100.00);
  IF bad_rows > 0 THEN
    RAISE EXCEPTION
      '000063: % tenant row(s) carry an out-of-policy pre-conversion fee_value; deploy stopped',
      bad_rows;
  END IF;
END
$fee_minor_units_guard$;

ALTER TABLE public.tenants
  ALTER COLUMN fee_value TYPE bigint USING (fee_value * 100)::bigint,
  ALTER COLUMN fee_value SET DEFAULT 0;
