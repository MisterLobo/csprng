-- 000031_l1_ciphertext_columns — TKT-125a: the L1 storage substrate
-- (ADR-026 §5 rows 1/3, §6 nonce rule, S2 :264-283, S3 :285-312, and the
-- TKT-226 own-data pins appendix at :476-484).
--
-- WHY: every column below is a DECIDED placement with no column behind it.
-- ADR-026 S2 places the eight booking-leg columns on tenant_template.bookings
-- and S3 places three on tenant_template.users; registry row 4 names
-- bookings.dh_salt as already "pinned, un-migrated" (ADR-026:274); and
-- 000025 deliberately WITHHELD users.wrapped_crk_nonce with the comment
-- "ADR-026 unaccepted — TKT-181 owns the pin"
-- (000025_tenant_identity.up.sql:48-49). Both of that comment's preconditions
-- are now satisfied — ADR-026 is `accepted` and TKT-181 is `done` — so the
-- column is OWED, not undecided (ADR-026 S3 :304). No byte is written by this
-- migration and no column gains a population path here: this is storage
-- substrate only, so the byte-write slices become landable the day their pins
-- land.
--
-- GENERATION (migration-policy §1 Go-first chain, stage 4): the twelve
-- statements below are transcribed VERBATIM from Bun's own schema-diff engine
-- — migrate.NewAutoMigrator(...).CreateSQLMigrations (bun v1.2.18,
-- migrate/auto.go:239) — run with models.TenantModels() as the target state
-- against the reviewed chain 000001..000030 applied to a throwaway schema on
-- the pgtest venue (postgres://…@localhost:15432/csprngtest), 2026-10-06.
-- Nothing is hand-written: Bun emitted these exact strings, and the model
-- fields are the Go-first source of truth this repo binds
-- (apps/core/internal/models/tenant.go Booking, tenant_identity.go TenantUser).
--
-- The full Bun output contained 21 statements. Twelve were RETAINED here as
-- verbatim transcriptions; nine were DROPPED, each for a stated mechanical
-- reason — they are diff-engine artifacts, not schema drift, and this repo's
-- parity gate (TestTenantModelsParityWithTenantTemplate) is what already
-- decides shape equivalence:
--   [corrected 2026-10-06, TKT-125a QA defect 3] this sentence originally
--   read "23 statements. Eleven were RETAINED … twelve were DROPPED": the
--   retained count was off by one (the file carries 12 ALTERs) and 11+12=23
--   was irreconcilable with 12 retained. The restated counts are REPRODUCED
--   from primary evidence — bun v1.2.18's
--   migrate.NewAutoMigrator(...).CreateSQLMigrations was re-run per-model
--   against the chain-state tenant_template on the sanctioned pgtest venue
--   (15432) on 2026-10-06 and emitted byte-shape-identical statements for
--   exactly the nine enumerated below, while the twelve retained columns
--   already exist there and diff to zero. One further detector artifact is
--   NOT countable: bun's inspector reads recording_artifacts.consent_seq's
--   schema-qualified sequence default as non-serial (its is_serial heuristic
--   matches only an unqualified nextval('<table>_<column>_seq')), and
--   pgdialect's changeColumnType renderer panics on the resulting op, so no
--   verbatim statement exists to count; same artifact class, recorded here
--   and excluded.
--   - ADD CONSTRAINT "bookings_session_id_key" UNIQUE (session_id) — 000028
--     already creates the equivalent object as a plain UNIQUE INDEX
--     (000028_bookings_session_nullable.up.sql:83-84). Its own header
--     (:20-31) records the partial-index form `WHERE session_id IS NOT NULL`
--     as considered and REJECTED — a plain UNIQUE is behaviourally
--     equivalent because Postgres treats NULLs as distinct either way — so
--     re-adding the constraint would DUPLICATE the existing object.
--     [corrected 2026-10-06, same QA pass: this bullet originally described
--     000028's index as "PARTIAL" and its stated decision backwards.]
--   - ADD CONSTRAINT "providers_slug_key" UNIQUE (slug) and the two
--     providers ALTER COLUMN … SET DEFAULT [] — providers.pubkey /
--     wrapped_privkey already carry `default:'[]'` in the template
--     (000021_entity_id_uuid_convergence.up.sql:69-73) and providers.slug is
--     already UNIQUE; these are the detector re-asserting shape it cannot see
--     through the 000021 ALTER chain. No change in effect.
--   - DROP CONSTRAINT "audit_log_outbox_audit_log_id_key" — that UNIQUE is
--     real and live (000016_audit_log_outbox.up.sql:34); Bun models UNIQUE via
--     struct tags and its inspector did not reconcile it here. Dropping it
--     would be a real, unwanted schema change.
--   - the four ALTER COLUMN … SET DATA TYPE time / time without time zone on
--     availability_blocks / availability_overrides — a `time` vs
--     `time without time zone` alias difference between Bun's type parser and
--     pg's `information_schema`, the exact limitation Bun's own
--     AutoMigrator docs list ("Does not validate most dialect-specific
--     constraints"; AutoMigrator limits note at migrate/auto.go:114-116). The
--     two spellings are the SAME type in Postgres.
-- DDL PARITY IS GATED, NOT ASSERTED: adding 000031 to the hardcoded chain in
-- apps/core/internal/provision/tenant_tables_test.go:214-225 and running
-- TestTenantModelsParityWithTenantTemplate is the proof that model ≡ SQL.
--
-- SHAPE NOTES (the pins this implements, per column):
--   - users.wrapped_crk_nonce BYTEA NULL — 12 B fresh CSPRNG per wrap,
--     non-secret (ADR-026 §5 row 1, §6:118). The COLUMN is normative: an
--     envelope copy is a derived cache where the column wins and a mismatch
--     aborts with a generic error (ADR-026:122/:281).
--   - users.wrapped_own_data_key BYTEA NULL — NULL = "enrolled, own-data key
--     not yet wrapped" (ADR-026 S3 :302).
--   - users.wrapped_own_data_key_nonce BYTEA NULL — 12 B, non-secret
--     (ADR-026:481, registry row 8, purpose token `wrapped-own-data-key`).
--   - users.own_data_kek_salt BYTEA NULL — 32 B CSPRNG per (person,tenant),
--     non-secret HKDF-SHA256 salt for S5.1 (ADR-026:480, accepted 2026-10-05).
--   - bookings.ciphertext_lt / _lt_nonce / _ephemeral / _ephemeral_nonce /
--     dh_salt / ephemeral_consumer_pubkey /
--     ephemeral_consumer_wrapped_privkey / …_nonce — the S2 column set
--     (ADR-026:268-279). dh_salt is 32 B non-secret (registry row 4, :217);
--     every nonce is 12 B non-secret, one per booking-leg AEAD.
--
-- NULLABILITY IS LOAD-BEARING AND GATED: no statement below carries NOT NULL.
-- ADR-026:283 records NOT NULL as REJECTED for this exact column set —
-- "would force a fabricated ciphertext or block the Phase-0 plaintext row",
-- the identical argument apps/core/internal/models/tenant_identity.go:64-73
-- records for wrapped_crk. A Phase-0 booking row is legitimately plaintext, so
-- NULL is the truthful value; a fabricated-empty default would defeat the very
-- scan that proves no plaintext is at rest. TestTenantModelsParityWithTenantTemplate
-- compares nullability, so a NOT NULL slip fails the gate.
--
-- NO DEFAULT on any column, deliberately: providers.pubkey/wrapped_privkey
-- carry a fabricated `default:'[]'`, and ADR-026 S7 :353 names that shape as
-- the one NOT to copy for a wrap that has not happened.
--
-- NO RLS POLICY, correctly: both tables are schema-per-tenant and the SCHEMA is
-- the isolation boundary — ADR-004 §"Schema-Per-Tenant Isolation (Postgres)":
-- "no tenant_id column, no RLS policies needed", with ADR-026:100 recording the
-- same for this table set. internal/db/rls.go is untouched. A policy here would
-- be unenforced theatre and a second, false isolation story.
--
-- IDEMPOTENCY: ADD COLUMN is not idempotent by itself and this chain's
-- migrations run in order inside a transaction, so re-running the chain is
-- not a scenario (the 000030 EXCLUDE precedent is the same shape). The
-- established 000002/000003/000009 `IF EXISTS` pattern is not applicable to a
-- column add and is not used here — silently skipping a missing column is
-- worse than failing loudly on a partially-applied chain.
--
-- Naming note: the template schema is addressed as bare `tenant_template`
-- (the executable form per the 000020 header; three-part names are rejected
-- by Postgres).

---------------------------------------------------------------------
-- 1. users — ADR-026 S3 :298-304 (the identity row; see the WHY there for
--    why NOT consumers and NOT bookings — ADR-026:306-311)
---------------------------------------------------------------------

ALTER TABLE tenant_template.users ADD COLUMN "wrapped_crk_nonce" bytea;
ALTER TABLE tenant_template.users ADD COLUMN "wrapped_own_data_key" bytea;
ALTER TABLE tenant_template.users ADD COLUMN "wrapped_own_data_key_nonce" bytea;
ALTER TABLE tenant_template.users ADD COLUMN "own_data_kek_salt" bytea;

---------------------------------------------------------------------
-- 2. bookings — ADR-026 S2 :264-283
---------------------------------------------------------------------

ALTER TABLE tenant_template.bookings ADD COLUMN "ciphertext_lt" bytea;
ALTER TABLE tenant_template.bookings ADD COLUMN "ciphertext_lt_nonce" bytea;
ALTER TABLE tenant_template.bookings ADD COLUMN "dh_salt" bytea;
ALTER TABLE tenant_template.bookings ADD COLUMN "ephemeral_consumer_pubkey" bytea;
ALTER TABLE tenant_template.bookings ADD COLUMN "ephemeral_consumer_wrapped_privkey" bytea;
ALTER TABLE tenant_template.bookings ADD COLUMN "ephemeral_consumer_wrapped_privkey_nonce" bytea;
ALTER TABLE tenant_template.bookings ADD COLUMN "ciphertext_ephemeral" bytea;
ALTER TABLE tenant_template.bookings ADD COLUMN "ciphertext_ephemeral_nonce" bytea;