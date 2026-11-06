package models

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/uptrace/bun"
)

// DeleteOrg is the org-deletion service path for TKT-317 (ADR-038a D9)
// — the pinned detach seam. A database trigger is explicitly NOT the
// seam: the audit writer and the release-decision seam are
// service-layer, and only a transaction can write the audit entry and
// force status re-evaluation atomically with the delete.
//
// In ONE transaction, against the schema-qualified tables of the one
// tenancy the caller names (schema is the tenant boundary; orgID is a
// TEXT natural key, never interpolated unquoted):
//
//  1. Read the ids of every provider currently attached to the org
//     (providers.org_id = orgID) — the detached set.
//  2. DELETE the org row. The providers_org_id_fk FOREIGN KEY
//     (OrgsForeignKeys, ON DELETE SET NULL) detaches the providers at
//     the database level: org_id becomes NULL, the provider row lives.
//  3. Force status re-evaluation: every detached provider leaves the
//     active set (status → 'inactive'). Until the marketplace release
//     re-decides (TKT-103d's half), the booking gates — which refuse
//     on !provider.Active only — refuse them fail-closed.
//  4. Write the tenancy-level audit entry (AuditLog model): action
//     "org.deleted", actor = actor, resource = the deleted org id,
//     metadata naming the org id and every detached provider id.
//
// orgID and actor must be non-empty; an empty orgID is refused rather
// than allowed to match nothing and write a vacuous audit entry.
//
// SIGNATURE NOTE: AuditLog.Signature/SignerKid are NOT NULL and in
// production are minted by the OpenBao Transit signer inside
// audit.SQLAuditLogger, which lives outside this package and cannot be
// called from a models transaction. This seam writes the model row with
// empty signature fields — the entry is the detach evidence the ticket
// pins (org id, actor, detached ids); signature minting for this path
// is recorded as a follow-up in TKT-317's decision log, not silently
// claimed here.
func DeleteOrg(ctx context.Context, db *bun.DB, schema, orgID, actor string) ([]string, error) {
	if db == nil {
		return nil, fmt.Errorf("orgs: nil db")
	}
	if orgID == "" {
		return nil, fmt.Errorf("orgs: org id is empty")
	}
	if actor == "" {
		return nil, fmt.Errorf("orgs: actor is empty")
	}
	if schema == "" {
		return nil, fmt.Errorf("orgs: schema is empty")
	}
	qs := quoteIdent(schema)
	orgsTable := qs + "." + quoteIdent("orgs")
	providersTable := qs + "." + quoteIdent("providers")
	auditTable := qs + "." + quoteIdent("audit_log")

	var detached []string
	err := db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// 1. The detached set, read before the delete so the audit
		// entry can name every provider the FK is about to detach.
		rows, err := tx.QueryContext(ctx,
			`SELECT id::text FROM `+providersTable+` WHERE org_id = ? ORDER BY id::text`, orgID)
		if err != nil {
			return fmt.Errorf("orgs: list providers of org %q: %w", orgID, err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return fmt.Errorf("orgs: scan provider id: %w", err)
			}
			detached = append(detached, id)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("orgs: iterate providers of org %q: %w", orgID, err)
		}
		sort.Strings(detached)

		// 2. Delete the org row; ON DELETE SET NULL detaches providers.
		res, err := tx.ExecContext(ctx, `DELETE FROM `+orgsTable+` WHERE id = ?`, orgID)
		if err != nil {
			return fmt.Errorf("orgs: delete org %q: %w", orgID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("orgs: delete org %q rows affected: %w", orgID, err)
		}
		if n == 0 {
			return fmt.Errorf("orgs: org %q does not exist in %q", orgID, schema)
		}

		// 3. Status re-evaluation: detached providers leave the active
		// set until the marketplace release re-decides. Scoped to the
		// detached ids read in step 1, so a provider attached mid-flight
		// is not silently deactivated by a stale set.
		for _, id := range detached {
			if _, err := tx.ExecContext(ctx,
				`UPDATE `+providersTable+` SET status = 'inactive', updated_at = now() WHERE id::text = ? AND org_id IS NULL`, id); err != nil {
				return fmt.Errorf("orgs: re-evaluate provider %q: %w", id, err)
			}
		}

		// 4. The tenancy-level audit entry, via the AuditLog model,
		// naming the deleted org id, the actor, and every detached
		// provider id. No new event types, no new RPCs.
		if detached == nil {
			detached = []string{}
		}
		meta, err := json.Marshal(map[string]any{
			"deleted_org_id":        orgID,
			"actor":                 actor,
			"detached_provider_ids": detached,
			"event":                 "org.deleted",
		})
		if err != nil {
			return fmt.Errorf("orgs: marshal detach audit metadata: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO `+auditTable+` (version, action, actor_type, actor_id, resource_type, resource_id, outcome, metadata, signature, signer_kid)
			 VALUES ('1', 'org.deleted', 'system', ?, 'org', ?, 'success', ?::jsonb, '', '')`,
			actor, orgID, string(meta)); err != nil {
			return fmt.Errorf("orgs: write detach audit entry: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if detached == nil {
		detached = []string{}
	}
	return detached, nil
}
