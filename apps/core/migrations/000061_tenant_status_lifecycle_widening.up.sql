-- 000061_tenant_status_lifecycle_widening.up.sql
--
-- TKT-368b — additive widening of public.tenants.status vocabulary from the
-- seven frozen TKT-049 values to twelve, adding `pending`, `pending_accept`,
-- `waiting_for_payment`, `past_due` (ADR-011a D3/D11) and `payment_failed`
-- (ADR-049a D8, accepted 2026-11-20, D2-R2 rows 9/11/12).
--
-- WHY (migration-policy §1 — migrations carry a production-only purpose):
-- the accepted machine names five persisted lifecycle states that the
-- 000006 CHECK does not enumerate. Until this CHECK accepts them, no writer
-- can commit a row in any of those states — the carrier for ADR-011a's grace
-- lifecycle and ADR-049a's onboarding payment transitions does not exist at
-- the database. This pair is that carrier. It is vocabulary-only: no column,
-- no table, no backfill, no default change. No lane may mint a state before
-- its own dispatch (368c/d/e/f, TKT-316h); this pair makes the state legal,
-- not reachable.
--
-- ADDITIVE DISCIPLINE (ADR-011a D4): DROP CONSTRAINT tenants_status_journey_chk
-- then re-ADD under the SAME stable name with the widened 12-value list.
-- `000006_tenant_journey_checks.up.sql` is never edited. `DROP ... IF EXISTS`
-- is the idempotency idiom; the re-ADD follows it in the same transaction.
-- `down.sql` restores the seven-value HEAD vocabulary (rows written in an
-- added value make rollback fail loudly — no silent data rewrite).
--
-- GENERATION (migration-policy §1 Go-first chain, stage 4) — MACHINE
-- GENERATED, NEVER HAND-WRITTEN. The canonical generation mechanism for this
-- chain is Bun v1.2.18's schema-diff engine,
-- migrate.NewAutoMigrator(...).CreateSQLMigrations (bun v1.2.18,
-- migrate/auto.go:239) — the 000041 method, used verbatim by 000033/000037/
-- 000041/000060. For THIS statement shape there is one disclosed difference,
-- recorded so a reviewer can audit it rather than guess: Bun v1.2.18 cannot
-- render a CHECK constraint from struct tags (no `check:`/`index:` tag option
-- exists; the same limitation is disclosed in 000030's GENERATION header and
-- in the model≡SQL parity test's own comment), so `CreateSQLMigrations`
-- emits no DDL for a vocabulary-only change. The Go-first source of truth is
-- therefore the Go-owned descriptor models.TenantStatusVocabulary() /
-- RenderTenantStatusCheckWideningUp() in
-- apps/core/internal/models/tenant_status_check.go — the 000030 descriptor
-- pattern. The two statements below are the VERBATIM output of that renderer,
-- with zero transcription edits; TestTenantStatusCheckVocabulary compares the
-- landed SQL to the renderer byte-for-byte, so the two cannot drift. The
-- model (five new TenantStatus constants) lands in this same commit.
--
-- SLOT: 000061 is the next free number at land time (tip was
-- 000060_tenant_class); re-derived, never pinned at cut. `000048` remains the
-- TKT-316h reservation and is untouched.
--
-- No live venue was required: this is a pure model-descriptor render plus a
-- unit-level byte-for-byte assertion, so the pgtest-15432 scratch venue was
-- not used (no cluster was touched; the durable 5432 cluster was never
-- addressed).

ALTER TABLE public.tenants DROP CONSTRAINT IF EXISTS tenants_status_journey_chk;
ALTER TABLE public.tenants ADD CONSTRAINT tenants_status_journey_chk CHECK (
    status IN (
        'wizard_in_progress',
        'provisioning',
        'active',
        'provisioning_failed',
        'suspended',
        'deleted',
        'abandoned',
        'pending',
        'pending_accept',
        'waiting_for_payment',
        'past_due',
        'payment_failed'
    )
);
