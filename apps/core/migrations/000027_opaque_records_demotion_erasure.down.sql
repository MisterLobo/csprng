-- 000027_opaque_records_demotion_erasure.down.sql — TKT-192 (TKT-141 S3b) rollback.
--
-- WHY SHAPE-ONLY (000014 precedent): the up migration changed DATA, not
-- shape — no column, constraint, or index was added, altered, or dropped,
-- so there is no DDL to revert. The erased tenant-bound user_id values are
-- UNRECOVERABLE by construction (ADR-025:67 — an OPAQUE verifier is not
-- portable, and the nulled anchor link has no source to rebuild from); a
-- down migration that claimed to restore them would be a lie. The census
-- recorded in TKT-192 is the surviving evidence of what was erased.
-- This file exists so `migrate down` rolls back cleanly during local
-- iteration (migration-policy §1 Rules); it is a documented no-op.

DO $$
BEGIN
  RAISE NOTICE '000027 down: no-op by design — the demotion erasure is an irreversible data step; see the up-file header and TKT-192';
END
$$;
