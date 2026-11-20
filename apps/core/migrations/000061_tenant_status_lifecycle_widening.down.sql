-- 000061_tenant_status_lifecycle_widening.down.sql
--
-- Rollback for the TKT-368b vocabulary widening. Re-ADDs the seven-value
-- HEAD CHECK first minted at 000006_tenant_journey_checks.up.sql, under the
-- same stable constraint name tenants_status_journey_chk, via the same
-- additive DROP + re-ADD discipline (ADR-011a D4).
--
-- GENERATION (migration-policy §1 Go-first chain, stage 4): the two
-- statements below are the VERBATIM output of
-- models.RenderTenantStatusCheckWideningDown() — the Go-owned descriptor at
-- apps/core/internal/models/tenant_status_check.go. The canonical chain
-- mechanism is Bun v1.2.18's migrate.NewAutoMigrator(...).CreateSQLMigrations
-- (the 000041 method); a CHECK is not renderable from struct tags in this
-- Bun version (see the paired .up.sql GENERATION header and 000030), so the
-- descriptor renderer is the single source of truth, with zero transcription
-- edits. TestTenantStatusCheckVocabulary asserts this byte-for-byte.
--
-- ROLLBACK PRECONDITION: any row persisted in one of the five added values
-- makes the re-ADD fail loudly. That is intentional (no silent rewrite of
-- lifecycle data); remediation belongs to an operator, not this down file.

ALTER TABLE public.tenants DROP CONSTRAINT IF EXISTS tenants_status_journey_chk;
ALTER TABLE public.tenants ADD CONSTRAINT tenants_status_journey_chk CHECK (
    status IN (
        'wizard_in_progress',
        'provisioning',
        'active',
        'provisioning_failed',
        'suspended',
        'deleted',
        'abandoned'
    )
);
