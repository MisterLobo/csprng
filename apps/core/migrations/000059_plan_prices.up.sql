-- 000059_plan_prices.up.sql
--
-- TKT-316z — the platform price-price ledger (ADR-027a D12; the
-- 2026-11-19 "Option B but similar shape and pattern as
-- tenant.price_changes" user ruling, recorded verbatim at
-- docs/sessions/2026-11-19.md).
--
--   public.plan_prices — one row per plan_key carrying the Stripe
--                      artefact pointer and the last-verified amount,
--                      or a verdict-only sentinel. Mirrors
--                      price_changes ledger (000052 + the
--                      000053 additive extension) digit-for-digit at
--                      platform altitude:
--                        plan_key           — TEXT PRIMARY KEY
--                        verdict            — TEXT NOT NULL
--                                             CHECK IN ('unverified','verified')
--                        price_id           — TEXT NULL
--                        unit_amount_minor  — INTEGER NULL
--                                             (minor units; NULL exactly
--                                             while verdict-only)
--                        currency            — TEXT NULL (ISO 4217,
--                                             lowercase)
--                        interval            — TEXT NULL
--                                             CHECK IN ('month','year')
--                        created_at          — TIMESTAMPTZ NOT NULL
--                                             DEFAULT now()
--                        CHECK (unit_amount_minor IS NULL ⇒
--                               currency IS NULL AND interval IS NULL)
--                        — materialised as the two-branch biconditional
--                        below: (amount NULL ∧ currency NULL ∧
--                        interval NULL) ∨ (amount NOT NULL ∧ currency
--                        NOT NULL ∧ interval NOT NULL).
--                      The verdict-only NULL-envelope invariant is the
--                      000053 discipline: a row with NULL
--                      unit_amount_minor carries NULL currency AND NULL
--                      interval — never a partial envelope; a row with a
--                      non-NULL amount carries both.
--
-- WHY (migration-policy §1 — migrations carry a production-only
-- purpose): production needs the committed-pg record of the verified
-- price tuple per plan_key (price_id, unit_amount_minor, currency,
-- interval + lifecycle verdict) so the SaaS-lane billing wizard can
-- render reconciled prices without ever crossing Stripe at render, and
-- so the deploy-time provisioning lane (`cmd/provision-catalog`, the
-- 000051 disposition) has an append-only ledger to stamp instead of
-- minting artefacts at request time. This migration creates the
-- substrate only: it performs no outbound traffic of any class of any
-- kind, calls no payment API, reads no vault, and mints no artefact.
-- Rows = 0 at this cut by construction; the first rows arrive only via
-- the deploy-time reconcile path (out of band of this lane).
--
-- APPEND-ONLY BAR: audit-like — never UPDATEd, never DELETEd at the
-- application layer (house precedent, 000015_audit_log). The REVOKE
-- pair below strips INSERT/UPDATE/DELETE from the PUBLIC pseudo-role;
-- every non-owner role is therefore default-deny on the table. The
-- table owner (the application's own connection) retains INSERT — the
-- deploy-time reconcile path's writer; there is no other writer ever.
-- No trigger is installed: the app layer + the privilege bar are the
-- enforcement (000052/000053 precedent). FORCE RLS is deliberately
-- NOT installed — platform-global table, no row-class tenancy
-- discriminator, ADR-041f D10 posture: the re-grounded pin is
-- REVOKE INSERT/UPDATE/DELETE + append-only bar, exactly this pair.
--
-- Platform-global: never a tenant-schema carrier, no tenant-id column anywhere
-- (grep pin at the close commit: zero tenant-prefixed references), no RLS by
-- construction (not by exemption), no FK of any kind to public.plans
-- (independent deploy-time lifecycle; either table may be rebuilt by
-- its owning lane; plans stays value-free forever — ADR-012a D3).
--
-- Rollback: .down.sql drops the object IF EXISTS. If the table carries
-- rows at rollback time, STOP and escalate — rows are reconciled
-- artefact pointers + amounts, and dropping them silently would
-- strand the reconcile cursor.
--
-- Go-first chain (migration-policy §1): the Bun model
-- (internal/models/plan_prices_bun.go, PlanPrices, registered in
-- PublicModels() — platform-global, never PublicModels-by-tenant,
-- never a tenant carrier) lands in the same commit as this pair.
-- `cmd/migrate` exposes no `diff` subcommand (measured at 000052's
-- cut; unchanged at this HEAD); the DDL below is the hand-reviewed
-- twin of the model — the transcription edits are mechanical and
-- identical in kind to 000052's (quoted identifiers unquoted; one
-- column per line; types uppercased; the table comment added by hand,
-- not Bun-renderable; the REVOKE pair added by hand, mandated by the
-- pinned shape). Column names, nullability, defaults, and the CHECK
-- constraints are exactly as the model declares.
--
-- Sentinel discipline: rows are never written by any request path,
-- mint lane, or wizard act; this lane (TKT-316z) writes none. The
-- wizard's billing rail is a reader of verified rows and never a
-- writer of any kind; Stripe is never crossed at render (R18/R19/
-- R20); first_invoice and every Stripe artefact ride the FA lane only
-- (ADR-041 family, never this lane).

CREATE TABLE IF NOT EXISTS public.plan_prices (
    plan_key          TEXT PRIMARY KEY,                -- byte-equal to public.plans.plan_key (pro|scale|enterprise-monthly|enterprise-annual)
    verdict           TEXT NOT NULL CHECK (verdict IN ('unverified','verified')), -- append-only lifecycle, verdict-only; provisioner-only flip
    price_id          TEXT,                            -- Stripe artefact pointer via 000051 price_manifest disposition; NULL while verdict-only
    unit_amount_minor INTEGER,                         -- minor units of `currency`; NULL exactly while verdict-only
    currency          TEXT,                            -- ISO 4217, lowercase; NULL exactly when unit_amount_minor IS NULL
    interval          TEXT CHECK (interval IN ('month','year')), -- closed {month, year}; NULL exactly when unit_amount_minor IS NULL
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT plan_prices_verdict_null_envelope
        CHECK ((unit_amount_minor IS NULL AND currency IS NULL AND interval IS NULL)
            OR (unit_amount_minor IS NOT NULL AND currency IS NOT NULL AND interval IS NOT NULL))
);

COMMENT ON TABLE public.plan_prices IS
    'platform price ledger (TKT-316z, ADR-027a D12): the reconciled Stripe price tuple per plan_key + append-only lifecycle verdict; verdict-only rows carry NULL for unit_amount_minor/currency/interval (the NULL envelope invariant); never a tenant carrier, never written by any runtime path; only the deploy-time provision-catalog reconcile is a writer; the billing render never crosses Stripe and never writes';

-- AC3 / ADR-041f D10 row 1 (re-grounded 2026-11-16) discipline,
-- verbatim: stripped from PUBLIC; the table owner's INSERT stays
-- available (the reconcile writer); every non-owner role is
-- default-deny. REVOKE of UPDATE/DELETE with INSERT — the full pair.
REVOKE INSERT ON public.plan_prices FROM PUBLIC;
REVOKE UPDATE, DELETE ON public.plan_prices FROM PUBLIC;
