// Package audit provides an append-only, signed audit trail for csprng/core
// (TKT-126).
//
// # Retention policy hooks
//
// Retention enforces per-tenant, per-regulation purge of audit_log records
// older than a configurable number of days. The purge is self-auditing: each
// purge action is logged to audit_log itself (action =
// "audit.retention_purged") so the purge trail is itself tamper-evident.
//
// Per audit-trails.md §4:
//
//	PCI-DSS  → 1 year (365 days)
//	GDPR     → 3 years (1095 days)
//	SOC 2    → 1 year (365 days)
//	Platform → 7 years (2555 days)
//
// Retention is enforced at the application layer (not Postgres TTL) so that
// the purge is logged, auditable, and reversible only via break-glass.
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/csprng/core/internal/openbao"
)

// Regulation identifies a compliance framework with a fixed minimum
// retention period. The value is the string stored in tenant config and
// used in self-audit metadata.
type Regulation string

const (
	// RegulationPCIDSS is PCI-DSS: 1 year minimum retention.
	RegulationPCIDSS Regulation = "pci-dss"
	// RegulationGDPR is GDPR: 3 years minimum retention (or as required by DPA).
	RegulationGDPR Regulation = "gdpr"
	// RegulationSOC2 is SOC 2: 1 year minimum retention.
	RegulationSOC2 Regulation = "soc2"
	// RegulationDefault is the platform default: 7 years.
	RegulationDefault Regulation = "platform"
)

// RetentionDaysFor returns the minimum retention period (in days) for a
// regulation. Unknown regulations fall back to the platform default
// (7 years) — a misconfigured regulation must never result in a shorter
// retention than the safest default, only equal or longer.
func RetentionDaysFor(reg Regulation) int {
	switch reg {
	case RegulationPCIDSS:
		return 365 // 1 year
	case RegulationGDPR:
		return 1095 // 3 years
	case RegulationSOC2:
		return 365 // 1 year
	default:
		return 2555 // 7 years platform default
	}
}

// PurgeResult describes the outcome of a retention purge.
type PurgeResult struct {
	// RecordsDeleted is the number of audit_log records purged.
	RecordsDeleted int64
	// RetentionDays is the retention period used (for the self-audit log).
	RetentionDays int
	// Regulation is the regulation under which the purge was performed.
	Regulation Regulation
	// Cutoff is the occurred_at threshold: records at or before this time
	// were purged.
	Cutoff time.Time
}

// Purger executes retention purges against a tenant-scoped database.
//
// The db handle MUST be tenant-scoped (opened via models.NewTenantDB) so
// that unqualified table names (audit_log) resolve to the tenant schema
// via search_path. The transit client is used for self-audit signing
// (the purge action is logged to audit_log itself).
//
// The slug is the tenant slug used as the Transit mount path and carried
// in the self-audit record's metadata.
type Purger struct {
	db      *sql.DB
	transit *openbao.TransitClient
	slug    string
}

// NewPurger builds a Purger. db must be a non-nil *sql.DB. transit must be
// a non-nil *openbao.TransitClient. slug is the tenant slug used as the
// Transit mount path (e.g. "acme").
func NewPurger(db *sql.DB, transit *openbao.TransitClient, slug string) (*Purger, error) {
	if db == nil {
		return nil, fmt.Errorf("audit: Purger requires a non-nil *sql.DB")
	}
	if transit == nil {
		return nil, fmt.Errorf("audit: Purger requires a non-nil *openbao.TransitClient")
	}
	if slug == "" {
		return nil, fmt.Errorf("audit: Purger requires a non-empty tenant slug")
	}
	return &Purger{db: db, transit: transit, slug: slug}, nil
}

// PurgeExpiredRecords deletes audit_log records older than retentionDays
// and logs the purge action to audit_log itself (self-auditing).
//
// The cutoff is computed as now() - retentionDays. Records with
// occurred_at <= cutoff are deleted. The number of deleted records is
// returned (0 if none).
//
// The self-audit record carries:
//
//	action = "audit.retention_purged"
//	actor_type = "system"
//	metadata = { "retention_days": N, "regulation": "...", "records_purged": N, "cutoff": "ISO-8601" }
//
// If no records are expired, the function returns (0, nil) without writing
// a self-audit record (no-op purges are not logged to avoid audit log
// pollution).
func (p *Purger) PurgeExpiredRecords(ctx context.Context, regulation Regulation, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, fmt.Errorf("audit: retentionDays must be positive, got %d", retentionDays)
	}

	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)

	// Execute the purge in a transaction so the DELETE and the self-audit
	// INSERT are atomic. If the self-audit write fails, the purge is
	// rolled back — we never have an unaudited deletion.
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("audit: begin purge tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	const deleteSQL = `DELETE FROM audit_log WHERE occurred_at <= $1`
	result, err := tx.ExecContext(ctx, deleteSQL, cutoff)
	if err != nil {
		return 0, fmt.Errorf("audit: delete expired records: %w", err)
	}

	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("audit: rows affected: %w", err)
	}

	// Self-audit: log the purge. Only log if records were actually deleted
	// to avoid audit log pollution from no-op purges.
	if deleted > 0 {
		if err := p.logPurge(ctx, tx, regulation, retentionDays, deleted, cutoff); err != nil {
			return 0, fmt.Errorf("audit: log purge self-audit: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("audit: commit purge tx: %w", err)
	}

	return deleted, nil
}

// logPurge writes a self-audit record for the purge. It runs within the
// caller's transaction so the self-audit record and the DELETE are atomic.
func (p *Purger) logPurge(ctx context.Context, tx *sql.Tx, regulation Regulation, retentionDays int, deleted int64, cutoff time.Time) error {
	md := map[string]interface{}{
		"retention_days": retentionDays,
		"regulation":     string(regulation),
		"records_purged": deleted,
		"cutoff":         cutoff.UTC().Format(time.RFC3339Nano),
	}

	mdJSON := json.RawMessage(`{}`)
	if b, err := json.Marshal(md); err == nil {
		mdJSON = b
	}

	rec := AuditRecord{
		Version:      "1",
		Action:       "audit.retention_purged",
		ActorType:    string(ActorTypeSystem),
		ResourceType: "audit_log",
		ResourceID:   "retention_purge",
		Outcome:      "success",
		Metadata:     mdJSON,
	}

	canonical, err := rec.canonicalForm()
	if err != nil {
		return fmt.Errorf("build canonical form: %w", err)
	}

	sig, kid, err := p.transit.SignAuditRecord(p.slug, canonical)
	if err != nil {
		return fmt.Errorf("sign self-audit record: %w", err)
	}
	rec.Signature = sig
	rec.SignerKID = kid

	const insertSQL = `
		INSERT INTO audit_log (
			version, action, actor_type, resource_type, resource_id,
			outcome, metadata, signature, signer_kid
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`

	_, err = tx.ExecContext(ctx, insertSQL,
		rec.Version, rec.Action, rec.ActorType,
		rec.ResourceType, rec.ResourceID, rec.Outcome,
		rec.Metadata, rec.Signature, rec.SignerKID,
	)
	if err != nil {
		return fmt.Errorf("insert self-audit record: %w", err)
	}

	return nil
}

// PurgeExpiredRecords is a convenience wrapper that constructs a Purger from
// the given dependencies and calls PurgeExpiredRecords on it. It returns the
// number of records purged, or an error if the purge or self-audit logging
// failed.
func PurgeExpiredRecords(ctx context.Context, db *sql.DB, transit *openbao.TransitClient, slug string, regulation Regulation, retentionDays int) (int64, error) {
	p, err := NewPurger(db, transit, slug)
	if err != nil {
		return 0, err
	}
	return p.PurgeExpiredRecords(ctx, regulation, retentionDays)
}
