-- 000023_recording_consent_insert_seq — rollback for the TKT-180 interim
-- insert-order column (security finding F1).
--
-- WHY: drop exactly the additive column added by the up migration and
-- nothing else. The consent table, its rows, the four-state
-- consent_status CHECK and both secondary indexes stay: rolling back
-- this migration must not take consent state with it.
--
-- The column's sequence is OWNED BY the column (BIGSERIAL), so
-- dropping the column drops the sequence with it — no separate DROP
-- SEQUENCE, and nothing else may be dropped here.
--
-- Idempotency: DROP COLUMN IF EXISTS.

ALTER TABLE tenant_template.recording_artifacts
    DROP COLUMN IF EXISTS consent_seq;
