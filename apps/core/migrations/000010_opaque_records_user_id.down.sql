-- 000010_opaque_records_user_id down — reverse of 000010.
--
-- Drops the user_id index, FK, and column. Rolling back destroys
-- the resolved user mapping; re-applying the up migration recreates
-- the column (empty — backfill must re-run).

DROP INDEX IF EXISTS public.opaque_records_user_id_idx;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'opaque_records_user_id_fk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records DROP CONSTRAINT opaque_records_user_id_fk;
    END IF;
END
$$;

ALTER TABLE public.opaque_records DROP COLUMN IF EXISTS user_id;
