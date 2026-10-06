package s5campaign

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/s5split"
)

// AuditActionUnconfirmedLegacyDeleted is the campaign's own
// tenant-local audit action for the window-close arm.
//
// It is a NEW action, not a reuse of the procedure's P3 purge action,
// and that distinction is deliberate. The procedure's
// `s5.split.seed_double_deleted` label means "synthetic seed double,
// deleted outright, no ceremony"; writing it for a human who completed
// no ceremony would put a false fact into a SIGNED, tenant-local audit
// log — evidence an operator reads as the record of what the migration
// did to a person. The campaign names what it did.
//
// The label carries the same discipline the procedure's audit metadata
// does: no anchor id, no email, no legacy sub, no tenancy count. The
// resource id is position-based (anchor position, scope position), which
// is stable across re-runs, so a replayed emission converges instead of
// duplicating.
const AuditActionUnconfirmedLegacyDeleted = "s5.campaign.unconfirmed_legacy_deleted"

// PurgeRequest is the window-close arm's explicit inventory: the
// anchors whose legacy C-side grants are released, the scopes to
// release them in, and the run label.
//
// Why the campaign owns this arm at all. TKT-218c's adjudication
// (Supervisor, 2026-10-06) supersedes product's retention ruling ON THE
// ROW-DISPOSITION HALF ONLY: a member the window closes without is still
// a member, and their legacy cross-tenant rows are DELETED at window
// close, because a public.memberships row whose user_id spans two
// tenant_ids IS a correlator by value (ADR-025 §8) whether or not
// anyone can read it, and AC-6 measures exactly that.
//
// The procedure has no arm for it, and that is a gap rather than a
// design choice:
//
//   - A PersonSplit requires at least one fresh ceremony per tenancy,
//     and running one for a human who never consented to re-register
//     would mint an identity the human never made.
//   - The P3 seed-double arm deletes those rows mechanically, but
//     under a label that says "seed double" in the tenancy's signed
//     audit log.
//
// So the campaign performs the release itself, under the SAME
// structural boundaries the procedure obeys and for the same reasons:
// plan-named anchors, plan-named scopes, one SET LOCAL per scope under
// strict RLS with no bypass, a tenant-local audit entry emitted BEFORE
// the delete (emit-first, so a crash between the two converges on
// re-run instead of leaving rows gone with no entry), and no LIKE sweep
// and no discovery read of any kind. It differs only in which package
// holds the statement — which is recorded as a finding for TKT-218b
// rather than patched into a closed lane.
type PurgeRequest struct {
	// CampaignRunID is the bare label, never an identifier.
	CampaignRunID string

	// Anchors are the members whose legacy grants are released at
	// window close, in the order the tenancy's plan named them.
	Anchors []uuid.UUID

	// Scopes are the tenancies to release in. Plan-named, never
	// discovered: a tenancy the order does not name keeps its rows.
	Scopes []uuid.UUID

	// Slugs maps each scope to the schema that owns the audit entry.
	// It is keyed by the tenancy's OWN id, so it carries no other
	// tenancy's identity.
	Slugs map[uuid.UUID]string
}

// ScopedPurger is the default LegacyGrantPurger: plan-named,
// scope-pinned, audit-first deletion.
type ScopedPurger struct {
	Platform *bun.DB
	// OpenTenant opens a per-schema handle for the audit entry.
	OpenTenant func(schema string) (*bun.DB, error)
	// Signer signs the tenant-local entry with the same seam the
	// procedure uses.
	Signer audit.Signer
	Now    func() time.Time
}

// NewScopedPurger returns a purger on the platform handle.
func NewScopedPurger(db *bun.DB, open func(string) (*bun.DB, error), signer audit.Signer) *ScopedPurger {
	if db == nil {
		panic("s5campaign: NewScopedPurger requires a non-nil *bun.DB")
	}
	return &ScopedPurger{Platform: db, OpenTenant: open, Signer: signer}
}

var _ LegacyGrantPurger = (*ScopedPurger)(nil)

// PurgeUnconfirmed implements LegacyGrantPurger. It returns the number
// of grant rows released.
//
// Ordering is the interlock: every tenant-local audit entry for every
// (anchor, scope) pair is emitted and committed BEFORE any delete is
// issued. A delete that could run after a crashed audit would leave
// rows gone with no entry, and the census would then read zero with
// nothing to explain it — the vacuous-green shape this whole package is
// built to avoid.
func (p *ScopedPurger) PurgeUnconfirmed(ctx context.Context, req PurgeRequest) (int, error) {
	if len(req.Anchors) == 0 || len(req.Scopes) == 0 {
		// Nothing named means nothing to do. It is NOT a refusal: the
		// driver calls this for a tenancy whose every member completed
		// a ceremony, and an empty arm must be a no-op rather than an
		// error the campaign has to special-case.
		return 0, nil
	}
	if p.Platform == nil || p.OpenTenant == nil || p.Signer == nil {
		return 0, fmt.Errorf("s5campaign: legacy grant purger is missing a seam")
	}
	if leak := purgeRunIDLeak(req); leak != "" {
		return 0, fmt.Errorf("%w: purge run label %q embeds %q — a run label is a label", ErrOrderRefused, req.CampaignRunID, leak)
	}

	// Phase 1 — every audit entry, emitted first. Emitting per scope in
	// its own transaction keeps the tenant-local evidence independent:
	// one unwritable tenancy must not cost the others their evidence.
	for si, scope := range req.Scopes {
		schema, ok := req.Slugs[scope]
		if !ok || schema == "" {
			return 0, fmt.Errorf("%w: purge scope %s names no tenant schema for its audit entry", ErrLegacyReleaseRefused, scope)
		}
		for ai := range req.Anchors {
			if err := p.emitAuditOnce(ctx, req.CampaignRunID, schema, purgeResource(ai, si)); err != nil {
				return 0, err
			}
		}
	}

	// Phase 2 — the release, one transaction with a SET LOCAL per swept
	// scope. Strict isolation, no bypass: the plan names the scopes, so
	// a tenancy the order does not name keeps its rows and a scopeless
	// regression cannot be masked by an operator-wide DELETE.
	tx, err := p.Platform.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("%w: begin unconfirmed legacy release: %v", ErrLegacyReleaseRefused, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	total := 0
	for _, scope := range req.Scopes {
		if err := setScope(ctx, tx, scope); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrLegacyReleaseRefused, err)
		}
		for _, anchor := range req.Anchors {
			res, err := tx.NewRaw(deleteMembershipsForAnchorSQL, anchor).Exec(ctx)
			if err != nil {
				return 0, fmt.Errorf("%w: release legacy grants for %s in scope %s: %v", ErrLegacyReleaseRefused, anchor, scope, err)
			}
			n, _ := res.RowsAffected()
			total += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("%w: commit unconfirmed legacy release: %v", ErrLegacyReleaseRefused, err)
	}
	committed = true
	return total, nil
}

// purgeResource renders the dedup-stable resource id for one window-close
// audit entry: positions only. No anchor id, no email, no sub, no
// tenancy — positions are stable across re-runs because the order is the
// same input.
func purgeResource(anchorPos, scopePos int) string {
	return "s5campaign:unconfirmed:" + itoa(anchorPos) + ":" + itoa(scopePos)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// purgeRunIDLeak refuses a purge label embedding any anchor it names.
func purgeRunIDLeak(req PurgeRequest) string {
	for _, id := range req.Anchors {
		if containsFold(req.CampaignRunID, id.String()) {
			return id.String()
		}
	}
	return ""
}

// emitAuditOnce signs and inserts one tenant.audit_log row into the
// named schema, exactly once per (action, resource_id) — the same
// exactly-once discipline the procedure uses, so a replayed emission
// (crash-retry, idempotent re-run) converges instead of duplicating.
//
// The metadata is signed as POSTGRES renders it, read back out of the
// engine rather than spelled by us: jsonb normalizes key order and
// spacing, so signing our own spelling would leave every stored entry
// unverifiable.
func (p *ScopedPurger) emitAuditOnce(ctx context.Context, runID, schema, resourceID string) error {
	h, err := p.OpenTenant(schema)
	if err != nil {
		return fmt.Errorf("s5campaign: open tenant handle for audit: %v", err)
	}
	defer func() { _ = h.Close() }()
	now := p.clock().UTC().Truncate(time.Microsecond)
	var metadata string
	if err := h.NewRaw(normalizeJSONBSQL, s5split.AuditMetadata(runID)).Scan(ctx, &metadata); err != nil {
		return fmt.Errorf("s5campaign: normalize audit metadata: %v", err)
	}
	canonical := s5split.CanonicalEntry(AuditActionUnconfirmedLegacyDeleted, "service", "s5-campaign", "membership", resourceID, now, metadata)
	sig, err := p.Signer.Sign(canonical)
	if err != nil {
		return fmt.Errorf("s5campaign: sign audit entry: %v", err)
	}
	if _, err := h.NewRaw(auditInsertOnceSQL,
		uuid.New(), now,
		AuditActionUnconfirmedLegacyDeleted, "service", "s5-campaign",
		"membership", resourceID,
		metadata, sig, p.Signer.KID(),
		AuditActionUnconfirmedLegacyDeleted, resourceID,
	).Exec(ctx); err != nil {
		return fmt.Errorf("s5campaign: insert tenant audit entry: %v", err)
	}
	return nil
}

func (p *ScopedPurger) clock() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now().UTC()
}
