-- 000005_opaque_records down — reverse of 000005_opaque_records.up.sql.
--
-- Drops in dependency order: the tenant index first, then the
-- CHECK/FK constraints, then the table. The constraints are
-- inline-dropped via explicit names (IF EXISTS-guarded) so
-- re-running the down migration against an already-clean schema is
-- a no-op. public.tenants is NOT touched (owned by 000001_init).
--
-- Data note: rolling back destroys stored verifier records.
-- Re-applying the up migration recreates the empty table;
-- affected subs must re-enroll (the record is client-derived at
-- enrollment, so no backup is kept server-side by design).

DROP INDEX IF EXISTS public.opaque_records_tenant_idx;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'opaque_records_tenant_id_fk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records DROP CONSTRAINT opaque_records_tenant_id_fk;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'opaque_records_record_len_chk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records DROP CONSTRAINT opaque_records_record_len_chk;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'opaque_records_sub_len_chk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records DROP CONSTRAINT opaque_records_sub_len_chk;
    END IF;
END
$$;

DROP TABLE IF EXISTS public.opaque_records;

-- public.tenants — owned by 000001_init; NOT dropped here.
