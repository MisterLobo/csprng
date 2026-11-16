package models

import (
	"time"

	"github.com/uptrace/bun"
)

// PlanManifest is the public.plan_manifest row model — the
// platform-global, value-free, migration-provisioned manifest carrier
// (ADR-012d D-14; the ADR-012d database-lead ACCEPT advisory; TKT-365d).
//
// The table is platform-global by construction: never tenant-scoped, no
// tenant_id column, RLS N/A by design (not by exemption). Rows are
// created ONLY by the deploy/migration-time Go-first chain (this model →
// PublicModels() registration → hand-reviewed migration pair under
// apps/core/migrations/) — never by a runtime mint — and thereafter are
// written ONLY by the deploy-time provisioner (TKT-365c). The app server
// NEVER writes this table; the boot/readiness gate reads it.
//
// One row per paying-only plan key, exactly `pro`, `scale`,
// `enterprise-monthly`, `enterprise-annual` (byte-equal, lower-case,
// hyphenated, ASCII — the ADR-012e D1 closed enumeration; the bare key
// `enterprise` is never minted). The columns are exactly:
//   - plan_key   : TEXT PRIMARY KEY — the opaque, closed-enum-bound
//     identity, byte-equal to public.plans.plan_key
//   - digest     : TEXT NULL — SHA-256 (lowercase hex) of the canonical
//     projection of the artefact (digest.go "stripe-catalog-digest-v1").
//     The digest is a public value, never a secret, never reversible to
//     an amount. NULL = sentinel (migration-provisioned, never verified)
//   - status     : TEXT NOT NULL DEFAULT 'unverified' — closed token set
//     exactly `unverified|verified`; DEFAULT 'unverified' is the
//     fail-closed cell (any accidental write lands sentinel — the
//     byte-mirror of the 000050 DEFAULT-closed-token posture). No CHECK
//     at DDL (000050 / 000006 precedent); the closed enum is enforced
//     at the seams
//   - checked_at : TIMESTAMPTZ NULL — provisioner stamp at verify time;
//     NULL while sentinel. Byte-mirror of the landed ManifestEntry seam
//     (apps/core/internal/catalogprovision/manifest.go) — no separate
//     `verified_at` column is minted; checked_at IS the verify-time cell
//   - expires_at : TIMESTAMPTZ NULL — the manifest TTL bound
//     (checked_at + the provisioner's manifestTTL); NULL while sentinel.
//     A lapsed expires_at is a fail-closed condition — a stale worker is
//     not a green worker (ADR-012d D5)
//
// Sentinel rows ship digest NULL, checked_at/expires_at NULL,
// status='unverified' — never a verified digest; only TKT-365c's
// provisioner persists a verified row. No amount, currency, cadence,
// interval, period, tier, SKU, unit_amount, or price/price_id cell may
// ever ride this table or this struct — the value-free gate
// (plans_valuefree_test.go, TKT-365b AC7; ADR-012d Enforcement surfaces,
// D-1) fails closed on that class of name. No tenant_template coupling,
// no RLS, no FK to public.plans (independent deploy-time lifecycle).
// Any addition short of a new user ruling recorded as an ADR amendment
// is out of contract.

type PlanManifest struct {
	bun.BaseModel `bun:"table:public.plan_manifest"`

	PlanKey   string     `bun:"plan_key,pk"`
	Digest    string     `bun:"digest,nullzero"`
	Status    string     `bun:"status,notnull,default:'unverified'"`
	CheckedAt *time.Time `bun:"checked_at,nullzero"`
	ExpiresAt *time.Time `bun:"expires_at,nullzero"`
}
