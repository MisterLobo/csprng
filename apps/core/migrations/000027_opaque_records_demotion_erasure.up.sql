-- 000027_opaque_records_demotion_erasure — TKT-192 (TKT-141 S3b): demote
-- public.opaque_records to operator verifiers only; erase legacy C-side user_id.
--
-- WHY (irreversible data step, ruling 3c — TKT-141:127): a legacy C-side
-- user_id is reachable by the operator authority through an anchor-keyed
-- read, so leaving it makes "operator verifiers only" a lie. The erasure is
-- atomic with the demotion in this migration, and the census below — with
-- the numbers recorded in TKT-192 — is the surviving evidence: erased
-- user_ids are unrecoverable by construction (an OPAQUE verifier is not
-- portable, ADR-025:67, and the nulled anchor link has no source to rebuild
-- from). The matching .down.sql is therefore SHAPE-ONLY (000014 precedent):
-- it documents the irreversibility and reverts no data.
--
-- GO-FIRST CHAIN (migration-policy §1): NO model delta. OpaqueRecord.UserID
-- is already nullable (*uuid.UUID nullzero), the model is registered in
-- PublicModels() and absent from TenantModels(); the hermetic Bun render
-- (NewCreateTable) emitted no new column, constraint, or index — output
-- quoted in TKT-192's decision log. This migration is a DATA step, not a
-- shape step, so model and SQL ride the same commit with the model side
-- unchanged.
--
-- NO CHECK OR FK (ruling 3, TKT-141:127 — BOTH halves):
--   (a) CHECK row-locality: a CHECK cannot see b1_admins, so the only
--       expressible predicate ("tenant_id IS NULL" ⇒ operator) is one a
--       legacy row cannot satisfy without lying about its tenant; the
--       erasure would then have to rewrite the tenant column, and a data
--       move is exactly what ADR-025:67 forbids. The invariant lives in
--       the Go write gate + structural gate instead, proven by this census.
--   (b) FK: the existing users-FK (opaque_records_user_id_fk, 000010,
--       ON DELETE SET NULL) STANDS — it is the anchor-integrity half and
--       stays enforced. A partial operator FK (user_id ⇒ present AND
--       active in b1_admins) is NON-EXPRESSIBLE as a declarative FK: it
--       needs a join plus a revoked_at IS NULL predicate, which REFERENCES
--       cannot encode; triggers are forbidden by ruling 3. The
--       post-erasure assertion below is the migration-time equivalent.
-- No triggers, per ruling 3.
--
-- RLS POSTURE (000011 + FORCE 000012): opaque_records is FORCE-RLS
-- protected, and the tenant arm calls current_setting('app.current_tenant')
-- WITHOUT missing_ok — so ANY access without BOTH GUCs aborts with
-- "unrecognized configuration parameter" (verified on scratch: bare AND
-- B1-flag-only access both error; the planner does not short-circuit the
-- tenant arm). The two set_config() calls below run FIRST on the same
-- connection the runner holds for the whole file (Bun executes non-.tx
-- migrations statement-by-statement on one pooled connection — no
-- transaction wrapper — so connection-scoped settings persist across every
-- statement below) and are therefore LOAD-BEARING: without them the UPDATE
-- would touch zero rows (or abort) instead of erasing. TKT-194 owns the
-- policy side; this migration changes no policy (a code-path demotion, not
-- a policy change).
--
-- ORDER (AC-179): snapshot SELECTs → UPDATE → post-erasure assertion.
-- A snapshot taken after the UPDATE proves nothing.

-- RLS session posture for this migration's own transaction (see above).
SELECT set_config('app.is_b1_admin', 'true', true);
SELECT set_config('app.current_tenant', gen_random_uuid()::text, true);

-- ---------------------------------------------------------------------
-- 1. Pre-erasure snapshot (output lands in the migration log; the
--    reconciled numbers live in TKT-192, per the S0-inventory precedent).
-- ---------------------------------------------------------------------

-- Eight-bucket census grouped by (sub LIKE '%@%', tenant_id IS NULL,
-- user_id IS NULL).
SELECT (sub LIKE '%@%') AS has_at, (tenant_id IS NULL) AS tenant_null, (user_id IS NULL) AS user_null, count(*) AS n
  FROM public.opaque_records GROUP BY 1, 2, 3 ORDER BY 1, 2, 3;

-- Reconciled total.
SELECT count(*) AS tkt192_pre_total FROM public.opaque_records;

-- Erasure target: tenant-bound rows still carrying a user_id.
SELECT count(*) AS tkt192_pre_erasure_target
  FROM public.opaque_records WHERE tenant_id IS NOT NULL AND user_id IS NOT NULL;

-- Dangling-tenant_id + vault:v1 breakout (S5 inherits numbers, not rumors).
SELECT count(*) AS tkt192_pre_dangling_tenant
  FROM public.opaque_records o LEFT JOIN public.tenants t ON t.id = o.tenant_id
  WHERE o.tenant_id IS NOT NULL AND t.id IS NULL;
SELECT count(*) AS tkt192_pre_vault_v1 FROM public.opaque_records WHERE sub LIKE 'vault:v1:%';

-- ---------------------------------------------------------------------
-- 2. The erasure.
-- ---------------------------------------------------------------------

UPDATE public.opaque_records SET user_id = NULL WHERE tenant_id IS NOT NULL;

-- ---------------------------------------------------------------------
-- 3. Post-erasure assertion (fail-closed: any violation raises EXCEPTION
--    and fails the migration run with a non-zero exit. Note Bun runs
--    non-.tx files statement-by-statement on one connection with no
--    transaction wrapper, so the check aborts the RUN rather than rolling
--    back — the UPDATE above is unconditional and this gate decides green.)
-- ---------------------------------------------------------------------

DO $$
DECLARE
  n_tenant_user INT;
  n_absent      INT;
  n_operator    INT;
BEGIN
  SELECT count(*) INTO n_tenant_user
    FROM public.opaque_records WHERE tenant_id IS NOT NULL AND user_id IS NOT NULL;
  IF n_tenant_user <> 0 THEN
    RAISE EXCEPTION '000027 FAIL: % tenant-bound rows still carry user_id', n_tenant_user;
  END IF;

  -- Ruling-3c zero-row assertion, join path opaque_records.user_id vs
  -- b1_admins.user_id via the users FK, with revoked-B1 (IsActive)
  -- handling: only a present AND unrevoked anchor excuses a surviving
  -- user_id. Post-erasure the only surviving user_ids are operator rows.
  SELECT count(*) INTO n_absent
    FROM public.opaque_records o
    LEFT JOIN public.b1_admins b ON b.user_id = o.user_id AND b.revoked_at IS NULL
    WHERE o.user_id IS NOT NULL AND b.user_id IS NULL;
  IF n_absent <> 0 THEN
    RAISE EXCEPTION '000027 FAIL: % user_id rows resolve to an anchor absent from (or revoked in) b1_admins', n_absent;
  END IF;

  SELECT count(*) INTO n_operator FROM public.opaque_records WHERE user_id IS NOT NULL;
  RAISE NOTICE '000027 demotion erasure complete: 0 tenant-bound user_id values remain; % operator user_id values retained', n_operator;
END
$$;
