-- 000043_membership_verification_columns — TKT-103e: the six nullable
-- verification columns on tenant_template.memberships (the TENANT-SCOPED
-- membership row, models.TenantMembership).
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go struct in
-- apps/core/internal/models/tenant_identity.go (TenantMembership, the six
-- fields appended after RevokedBy). The Go struct is the source of truth
-- for the column set; the statements below are its transcribed rendering,
-- and the tenant-model parity gate
-- (TestTenantModelsParityWithTenantTemplate, whose named migration list
-- carries this file) proves model and SQL agree. Nothing here is
-- hand-invented beyond that transcription.
--
-- WHY: the columns mirror policy.VerificationState field-for-field
-- (apps/core/internal/policy/verification.go) in the vocabulary that
-- package owns (registered, evidence_submitted, pending_review, verified,
-- rejected); the model keeps a plain string so the models package does not
-- depend on policy. They are current-state only — the transition history
-- rides the audit trail, not a second table. They inherit the tenant
-- scoping of their table, which is the SCHEMA (the tenant handle's
-- search_path, apps/core/internal/server/enrollment_wiring.go) — not the
-- legacy table's composite key and not the tenant_isolation_memberships
-- predicate, which lives on public.memberships only
-- (000011_rls_enforcement) while this table carries no row-level policy
-- predicate. Every column is nullable, so the change is backward
-- compatible with no backfill lock: a membership that predates verification
-- carries no value, and no preset column value is written. The sixth
-- column records the catalogue key of the requirement list the
-- verification was granted against (ADR-038 D6h), which is what makes the
-- tightening sweep computable without storing evidence values.
--
-- No policy, no privilege change, no index in this slice: the tenant
-- scoping is the schema, and the columns inherit it with zero new policy.

ALTER TABLE tenant_template.memberships ADD COLUMN "verification_status" varchar;
ALTER TABLE tenant_template.memberships ADD COLUMN "verified_at" TIMESTAMPTZ;
ALTER TABLE tenant_template.memberships ADD COLUMN "verification_expires_at" TIMESTAMPTZ;
ALTER TABLE tenant_template.memberships ADD COLUMN "verified_by" uuid;
ALTER TABLE tenant_template.memberships ADD COLUMN "rejection_reason" varchar;
ALTER TABLE tenant_template.memberships ADD COLUMN "verified_requirement_list" varchar;
