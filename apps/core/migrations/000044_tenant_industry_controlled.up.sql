-- 000044_tenant_industry_controlled — TKT-103g: the controlled
-- public.tenants.industry (NOT NULL, CHECK against the eight canonical
-- keys), the industry_source and requirement_list companion columns, and
-- the tenant_template.policy_overrides table.
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go structs in apps/core/internal/models/public.go
-- (Tenant: industry NOT NULL + industry_source + requirement_list) and
-- apps/core/internal/models/policy_overrides.go (PolicyOverride), both
-- registered in models.PublicModels() / TenantModels(). The Go structs are
-- the source of truth for the column set; the statements below are their
-- transcribed rendering, and the public-table parity gate
-- (TestTenantIndustryColumnsMatchSQL through the ddlparity helper's public
-- mode) proves model and SQL agree on the three columns. Nothing here is
-- hand-invented beyond that transcription.
--
-- WHY: tenants.industry was nullable free text, so four of the six
-- onboarding labels (including Other) resolved UNKNOWN and floored to the
-- licence-shaped fallback — a tutor was asked for a professional licence
-- number. The CHECK makes every stored value a vertical; the write path
-- canonicalises a retired alias before the write and never stores one.
-- industry_source holds the pre-migration free text so a floored tenancy
-- (originally unmappable) is distinguishable from one that legitimately
-- declared general; requirement_list holds the tenancy's SELECTED named
-- list (NULL = no selected list; the engine resolves override, then this
-- column, then the catalogue entry). policy_overrides persists the
-- engine's (tenant, vertical) overrides in the tenant's own schema so a
-- restart cannot silently change a tenancy's effective list.
--
-- The backfill below is intentionally NON-REVERSIBLE (repo precedent
-- 000004_tenant_slug_notnull): the six current labels map to their keys;
-- anything else and every NULL becomes general. The down migration only
-- drops the constraint and the two companion columns, plus the
-- policy_overrides table; it cannot restore the free-text values, which
-- survive only in industry_source for rows backfilled by this migration.

ALTER TABLE public.tenants ADD COLUMN IF NOT EXISTS industry_source TEXT;
ALTER TABLE public.tenants ADD COLUMN IF NOT EXISTS requirement_list TEXT;

-- Rewrite every legacy value to its canonical key; NULL and anything
-- unmappable becomes general. industry_source records the original text.
UPDATE public.tenants SET
    industry_source = industry,
    industry = CASE
        WHEN lower(trim(industry)) IN ('general', 'tutoring', 'coaching', 'consulting', 'recruiting', 'healthcare', 'legal', 'counselling')
            THEN lower(trim(industry))
        WHEN lower(trim(industry)) = 'other' THEN 'general'
        WHEN lower(trim(industry)) IN ('fitness', 'beauty/wellness/spa', 'real estate', 'finance/wealth advisory', 'accounting/tax advisory', 'government/civic', 'veterinary/pet services') THEN 'general'
        WHEN lower(trim(industry)) IN ('language learning', 'music tutoring') THEN 'tutoring'
        WHEN lower(trim(industry)) = 'hr/career coaching' THEN 'coaching'
        ELSE 'general'
    END;

ALTER TABLE public.tenants ALTER COLUMN industry SET NOT NULL;

ALTER TABLE public.tenants ADD CONSTRAINT tenants_industry_check CHECK (
    industry IN ('general', 'tutoring', 'coaching', 'consulting', 'recruiting', 'healthcare', 'legal', 'counselling')
);

CREATE TABLE IF NOT EXISTS tenant_template.policy_overrides (
    vertical TEXT NOT NULL,
    requirement_list TEXT NOT NULL,
    actor TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (vertical)
);
