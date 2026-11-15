package catalogprovision

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

// ManifestEntry is the value-free manifest row (ADR-012d D-14). It
// carries a digest, the plan key, a status, and timestamps — never a
// raw ObjectID, never an amount, never a currency cell.
type ManifestEntry struct {
	PlanKey   string
	Digest    string
	Status    string // ManifestStatusVerified is the only status this build writes
	CheckedAt time.Time
	ExpiresAt time.Time
}

// ManifestStatusVerified is the only manifest status this build
// persists. Sentinel/unverified rows are migration-provisioned by the
// carrier lane (365b/365d), never by this build.
const ManifestStatusVerified = "verified"

// VerdictRecord is the reconciler's verdict-only write (ADR-012d D5 as
// extended by ADR-012e D5). Fail-closed on absence, mismatch, or
// indeterminacy; existing subscriptions are never affected.
type VerdictRecord struct {
	PlanKey    string
	Verdict    string // VerdictSellable | VerdictUnsellable
	DriftClass string // "" when sellable; a class token otherwise
	CheckedAt  time.Time
	ExpiresAt  time.Time
}

const (
	VerdictSellable   = "sellable"
	VerdictUnsellable = "unsellable"
)

// Sellable reports whether a verdict record admits a new confirm at
// time now: present, sellable, and unexpired. A lapsed TTL is not an
// all-clear — it is unsellable.
func Sellable(v *VerdictRecord, now time.Time) bool {
	return v != nil && v.Verdict == VerdictSellable && now.Before(v.ExpiresAt)
}

// ManifestReader is consumed later by the 365d boot gate; this build
// ships the seam and an in-test fake only.
type ManifestReader interface {
	ListManifest(ctx context.Context) ([]ManifestEntry, error)
}

// ManifestWriter is the provisioner-only manifest write seam.
type ManifestWriter interface {
	PutManifest(ctx context.Context, entry ManifestEntry) error
}

// ManifestStore is the combined carrier seam.
type ManifestStore interface {
	ManifestReader
	ManifestWriter
}

// ReconcilerVerdictReader is consumed later by 365d/365e; this build
// ships the seam and an in-test fake only.
type ReconcilerVerdictReader interface {
	LatestVerdict(ctx context.Context, planKey string) (*VerdictRecord, error)
}

// VerdictStore is the verdict-carrier write seam (and read seam for
// the Sellable helper). Implementations when DB-backed must carry
// UNIQUE(plan_key) + a TTL index; never tenant_template.
type VerdictStore interface {
	ReconcilerVerdictReader
	PutVerdict(ctx context.Context, rec VerdictRecord) error
}

// PlanRow is the value-free registry row shape the plans seam reads.
type PlanRow struct {
	PlanKey string
	Status  string // "retired" rows are skipped; any other unknown status fails closed
}

const planStatusRetired = "retired"

// PlansReader reads public.plans (built by 365b; bound by reference at
// its dispatch). This build ships the seam only — the concrete binding
// lands with 365b and copies no store code from there.
type PlansReader interface {
	ListSellableKeys(ctx context.Context) ([]PlanRow, error)
}

// PresenceWriter flips public.plans.price_present. The flip is true
// only, only post-verification, only by the provisioner — never by
// migration, boot, reconciler, or human.
type PresenceWriter interface {
	SetPricePresent(ctx context.Context, planKey string, present bool) error
}

// TraceIDFunc supplies request/trace identity for audit rows. It is a
// class token, never a secret.
type TraceIDFunc func() string

// MaskOnlyAuditRow is the D10 tuple: (tenant_id=n/a=platform,
// plan_key-or-unresolved, verdict, drift-class) plus trace identity.
type MaskOnlyAuditRow struct {
	TenantID            string `json:"tenant_id"`
	PlanKeyOrUnresolved string `json:"plan_key_or_unresolved"`
	Verdict             string `json:"verdict"`
	DriftClass          string `json:"drift_class"`
	TraceID             string `json:"trace_id"`
	CheckedAt           string `json:"checked_at"`
}

// AuditTenantPlatform is the pinned platform tenant_id cell.
const AuditTenantPlatform = "n/a=platform"

// AuditSink is the mask-only audit seam. The production sink writes
// single-line JSON to stderr; wiring to a platform audit carrier
// requires a named security ruling (not-decided row 9) — never a
// drive-by class.
type AuditSink interface {
	EmitMaskOnly(ctx context.Context, row MaskOnlyAuditRow) error
}

// StderrAuditSink writes one single-line JSON object per row with
// exactly the mask-only tuple — no amounts, no ids, no keys.
type StderrAuditSink struct {
	W io.Writer
}

func (s StderrAuditSink) EmitMaskOnly(_ context.Context, row MaskOnlyAuditRow) error {
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = s.W.Write(b)
	return err
}

// newMaskRow builds the closed-shape row. planKey must already be
// mask-safe (a closed enum key or "unresolved").
func newMaskRow(planKey, verdict, driftClass, traceID string, now time.Time) MaskOnlyAuditRow {
	p := planKey
	if !isClosedEnumKey(p) {
		p = "unresolved"
	}
	if verdict == "" {
		verdict = "refused"
	}
	if driftClass == "" {
		driftClass = "none"
	}
	return MaskOnlyAuditRow{
		TenantID:            AuditTenantPlatform,
		PlanKeyOrUnresolved: p,
		Verdict:             verdict,
		DriftClass:          driftClass,
		TraceID:             traceID,
		CheckedAt:           now.UTC().Format(time.RFC3339Nano),
	}
}

// digestEqual compares two digest strings. Digests are public values,
// not secrets; plain equality is correct.
func digestEqual(a, b string) bool { return a == b }
