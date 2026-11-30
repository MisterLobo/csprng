package models

import (
	"time"

	"github.com/uptrace/bun"
)

// PlanPrices is the public.plan_prices row model — the platform-global,
// append-only price ledger mirroring tenant_template.price_changes
// (000052 + the 000053 additive extension) at platform altitude
// (TKT-316z / ADR-027a D12; the 2026-11-19 "Option B but similar shape
// and pattern as tenant.price_changes" user ruling).
//
// The table is platform-global by construction: never tenant-scoped, no
// tenant_id column anywhere, RLS N/A by design (not by exemption), no
// FK of any kind to public.plans (independent deploy-time lifecycle).
// Rows are created ONLY by the deploy-time provision-catalog reconcile
// path (the 000051 price_manifest disposition) — never by a runtime
// mint, never by any request path, lane, wizard act or webhook; the
// wizard's billing rail is a reader of verified rows and never a writer
// of any kind, and Stripe is never crossed at render (ADR-027a D12;
// R18/R19/R20).
//
// The columns are exactly:
//   - plan_key           : TEXT PRIMARY KEY — byte-equal to
//     public.plans.plan_key (pro|scale|enterprise-monthly|enterprise-annual)
//   - verdict            : TEXT NOT NULL CHECK IN
//     ('unverified','verified') — append-only lifecycle token; the
//     provisioner-only flip to verified (no default mint here; seams
//     enforce)
//   - price_id           : TEXT NULL — the Stripe artefact pointer via the
//     000051 disposition; NULL while verdict-only
//   - unit_amount_minor  : INTEGER NULL — minor units of `currency`;
//     NULL exactly while verdict-only
//   - currency            : TEXT NULL — ISO 4217, lowercase; NULL exactly
//     when unit_amount_minor IS NULL
//   - interval            : TEXT NULL — CHECK IN ('month','year'); NULL
//     exactly when unit_amount_minor IS NULL
//   - created_at          : TIMESTAMPTZ NOT NULL DEFAULT now()
//
// The NULL-envelope invariant: unit_amount_minor IS NULL ⇒ currency IS
// NULL AND interval IS NULL (materialised at DDL as the two-branch
// biconditional); a verified row carries all three. The lifecycle is
// append-only — a row is never UPDATEd or DELETEd at the application
// layer (house precedent, 000015_audit_log); the REVOKE pair at the
// migration strips INSERT/UPDATE/DELETE from PUBLIC.

type PlanPrices struct {
	bun.BaseModel `bun:"table:public.plan_prices"`

	PlanKey         string    `bun:"plan_key,pk"`
	Verdict         string    `bun:"verdict,notnull"`
	PriceID         *string   `bun:"price_id,nullzero"`
	UnitAmountMinor *int      `bun:"unit_amount_minor,nullzero"`
	Currency        *string   `bun:"currency,nullzero"`
	Interval        *string   `bun:"interval,nullzero"`
	CreatedAt       time.Time `bun:"created_at,notnull,default:now()"`
}
