package authz

// Subject-to-userID linkage store (TKT-125n).
//
// The founder-seed path writes one row per (tenant, credential
// subject) where both values coexist; the caller-identity read resolves
// the credential's subject through this table namespaced by the
// credential's binding. db is a tenant-scoped handle (its search_path
// IS the tenant boundary — the UpdateTenantUserWrappedKeys scope
// discipline); the table carries no tenant_id column and needs no
// predicate. Unqualified `bootstrap_subject_links`: the handle carries
// the tenant search_path.
//
// The store WRITES nothing on the read path and READS nothing on the
// write path: the seed writes, the handler reads, the store leg
// consumes. No linkage logging happens here or in any caller
// (ADR-025 §2/§8): miss/insert outcomes are indistinguishable in logs
// by construction (there are no log lines at all).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	// insertBootstrapSubjectLinkSQL records the linkage idempotently.
	// ON CONFLICT (subject) DO NOTHING keeps a re-run seed (same
	// subject, same deterministically derived user id) convergent:
	// the derivation is a pure function of (anchor, channel), so a
	// conflicting row for one subject always carries the same user id
	// and there is never a rebind to arbitrate. A second subject for
	// the same user (a re-mint) is a second row, never an update.
	insertBootstrapSubjectLinkSQL = `
INSERT INTO bootstrap_subject_links (subject, user_id, created_at, updated_at)
VALUES (?, ?, NOW(), NOW())
ON CONFLICT (subject) DO NOTHING
`

	// selectBootstrapSubjectLinkSQL resolves the linked user id for
	// one credential subject inside this tenant. One column only —
	// the read returns the opaque row id and nothing else.
	selectBootstrapSubjectLinkSQL = `
SELECT user_id
FROM bootstrap_subject_links
WHERE subject = ?
`
)

// WriteBootstrapSubjectLink records the subject→userID linkage in this
// tenant. Only the founder-seed path calls it (the handler reads, the
// store leg consumes — neither writes). The write is idempotent: a
// re-run seed for the same subject converges onto the existing row.
//
// A blank subject or a nil user id is caller misuse and fails closed
// as unavailable (never a verdict); a nil handle is the same. Exec
// failures are ErrTenancyUnavailable (infra, never a verdict).
func WriteBootstrapSubjectLink(ctx context.Context, db *bun.DB, subject string, userID uuid.UUID) error {
	if db == nil {
		return fmt.Errorf("%w: linkage store has no tenant handle", ErrTenancyUnavailable)
	}
	if strings.TrimSpace(subject) == "" {
		return fmt.Errorf("%w: linkage store needs a subject", ErrTenancyUnavailable)
	}
	if userID == uuid.Nil {
		return fmt.Errorf("%w: linkage store needs a user id", ErrTenancyUnavailable)
	}
	if _, err := db.NewRaw(insertBootstrapSubjectLinkSQL, strings.TrimSpace(subject), userID).Exec(ctx); err != nil {
		return fmt.Errorf("%w: store subject linkage: %v", ErrTenancyUnavailable, err)
	}
	return nil
}

// ReadBootstrapSubjectLink resolves the user id linked to subject in
// this tenant. A subject this tenant never linked — including a
// subject linked in ANOTHER tenant — is ErrTenantIdentityNotFound,
// indistinguishable at the boundary from an unknown subject (the
// caller maps it onto the generic denial, never a foreign id). Exec
// failures are ErrTenancyUnavailable (infra, never a verdict).
func ReadBootstrapSubjectLink(ctx context.Context, db *bun.DB, subject string) (uuid.UUID, error) {
	if db == nil {
		return uuid.Nil, fmt.Errorf("%w: linkage store has no tenant handle", ErrTenancyUnavailable)
	}
	if strings.TrimSpace(subject) == "" {
		return uuid.Nil, ErrTenantIdentityNotFound
	}
	var userID uuid.UUID
	if err := db.NewRaw(selectBootstrapSubjectLinkSQL, strings.TrimSpace(subject)).Scan(ctx, &userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, ErrTenantIdentityNotFound
		}
		return uuid.Nil, fmt.Errorf("%w: linkage lookup: %v", ErrTenancyUnavailable, err)
	}
	if userID == uuid.Nil {
		return uuid.Nil, ErrTenantIdentityNotFound
	}
	return userID, nil
}
