-- 000043_membership_verification_columns (down) — TKT-103e: drop the six
-- verification columns from tenant_template.memberships, in reverse order
-- of the up migration.
--
-- WHY: the down pair is the exact rollback of the up pair — the columns
-- mirror policy.VerificationState as current-state only, they inherit the
-- tenant scoping of their table (the SCHEMA, via the tenant handle's
-- search_path — not the legacy predicate on public.memberships), and every
-- column is nullable with no preset column value, so dropping them
-- restores the pre-000043 shape with no backfill to unwind.

ALTER TABLE tenant_template.memberships DROP COLUMN "verified_requirement_list";
ALTER TABLE tenant_template.memberships DROP COLUMN "rejection_reason";
ALTER TABLE tenant_template.memberships DROP COLUMN "verified_by";
ALTER TABLE tenant_template.memberships DROP COLUMN "verification_expires_at";
ALTER TABLE tenant_template.memberships DROP COLUMN "verified_at";
ALTER TABLE tenant_template.memberships DROP COLUMN "verification_status";
