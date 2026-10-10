// Founder seed grant + linkage write (TKT-125n Slice 3).
//
// FounderSeeder is the unblocked SeedOrgAdmin implementation: where the
// deferred stub stood (provision.DefaultProvisioner.SeedOrgAdmin
// returning ErrSeedDeferred), this seeder performs the founder grant
// and records the subject-to-userID linkage the caller-identity read
// consumes. It runs inside provision.CompleteSeed's grant-then-revoke
// sequence, so the bootstrap revocation still fires only after the
// grant lands.
//
// Derivation (server-derived values only — never req trust):
//
//	SeedRequest.UserID (the bootstrap subject) is the LINKAGE KEY, never
//	an identity input. The tenant user id is DERIVED: the wizard admin
//	email (SeedRequest.AdminEmail, else the EmailForTenant lookup)
//	folds to the blind-index tag, resolves to the anchor public.users
//	id, and derives via authz.DeriveTenantUserID over the resolved
//	tenant channel. The store leg's client-supplied user id is never
//	consulted here — the seed produces the value the store consumes.
//
// Writes (each idempotent, so a retry converges — no transaction spans
// them because there is no read-then-write to serialize):
//
//	tenant users row (derived id, display_name "pending" — the
//	ensureTenantIdentityTx placeholder precedent: the profile write
//	replaces it later, and no authorization or audit decision reads
//	display_name),
//	tenant memberships row (derived id, b2.org_admin — re-grant
//	clears a prior revocation, mirroring insertTenantMembershipSQL),
//	tenant bootstrap_subject_links row (subject → derived id).
//
// What this seeder deliberately does NOT write: the tenant ident row.
// The ident table carries the tenant-local OPAQUE verifier envelope
// (record BYTEA NOT NULL), and the founder holds no tenant-ceremony
// verifier — porting the public OPAQUE record server-side is forbidden
// (ADR-025:67), and EnsureIdentity requires a non-empty Record.
// Founder login through the tenant ident is the seed-unblock
// follow-up's scope; this slice's read (linkage) and the store leg
// (users row) need no ident row. Recorded in TKT-125n.
//
// Wiring posture: every dependency is injected and nil-safe. A nil
// directory, opener, or anchor path defers visibly
// (*provision.SeedDeferredError — provisioning still completes, the
// skip is recorded on the workflow step) instead of failing
// provisioning: that preserves the deferred stub's observable behavior
// until the server composition root wires the path. True infra
// failures (unresolvable channel for an existing tenant, blind-index
// outage, write failure) return errors so the activity retry policy
// applies. No linkage logging on any path (ADR-025 §2/§8).
package journey

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/provision"
)

// FounderSeeder is the unblocked founder-seed Seeder (see the package
// doc above). Zero value defers every seed visibly — construct with
// the path wired.
type FounderSeeder struct {
	// Directory resolves the tenant channel by canonical id
	// (ResolveTenantChannelByID). Nil defers.
	Directory authz.TenantDirectory
	// OpenTenantDB opens the tenant-schema-scoped handle for the
	// resolved channel schema. Nil defers.
	OpenTenantDB authz.TenantDBOpener
	// Indexer folds the admin email to the blind-index tag. Nil (or a
	// nil Anchors) defers.
	Indexer authz.BlindIndexer
	// Anchors resolves the tag to the anchor public.users id. Nil
	// defers.
	Anchors authz.BlindIndexUserResolver
	// Revoker ends the creator's bootstrap window after the grant
	// lands (TKT-080). Nil disables the hook.
	Revoker provision.BootstrapRevoker
	// EmailForTenant resolves the wizard admin email for a tenant id
	// (the tenants row is the rendezvous — the email never enters
	// ProvisionWorkflowInput per TKT-008). Used only when the seed
	// request carries no AdminEmail (the workflow path); nil-safe.
	EmailForTenant func(ctx context.Context, tenantID string) (string, error)
}

// Compile-time seam conformance: the founder seeder satisfies the
// provision completion port, so ExecutorDepsFromProvisioner and the
// workflow seed activity accept it where the deferred stub stood.
var _ provision.Seeder = (*FounderSeeder)(nil)

// SeedOrgAdmin implements provision.Seeder: derive the tenant user id
// for the wizard founder and record the grant plus the subject
// linkage. See the package doc for the derivation, the writes, and
// the wiring posture.
func (s *FounderSeeder) SeedOrgAdmin(ctx context.Context, req provision.SeedRequest) error {
	if err := provision.ValidateSeedRequest(req); err != nil {
		return &provision.SeedDeferredError{Reason: err.Error()}
	}
	subject := strings.TrimSpace(req.UserID)
	tenantID, err := uuid.Parse(req.TenantID)
	if err != nil {
		return &provision.SeedDeferredError{Reason: "founder seed deferred: " + err.Error()}
	}

	email := strings.TrimSpace(req.AdminEmail)
	if email == "" && s != nil && s.EmailForTenant != nil {
		resolved, lerr := s.EmailForTenant(ctx, req.TenantID)
		if lerr != nil {
			return fmt.Errorf("founder seed: resolve admin email: %w", lerr)
		}
		email = strings.TrimSpace(resolved)
	}
	if email == "" {
		return &provision.SeedDeferredError{Reason: "founder seed deferred: no admin email for tenant " + req.TenantID}
	}

	if s == nil || s.Directory == nil {
		return &provision.SeedDeferredError{Reason: "founder seed deferred: no tenant directory wired"}
	}
	ch, err := authz.ResolveTenantChannelByID(ctx, s.Directory, tenantID)
	if err != nil {
		return fmt.Errorf("founder seed: resolve tenant channel: %w", err)
	}

	if s.Indexer == nil || s.Anchors == nil {
		return &provision.SeedDeferredError{Reason: "founder seed deferred: no blind-index anchor path wired"}
	}
	tag, err := s.Indexer.BlindIndexEmailLookup(ctx, authz.NormalizeEmail(email))
	if err != nil {
		return fmt.Errorf("founder seed: blind index email: %w", err)
	}
	anchorID, err := s.Anchors.LookupUserIDByBlindIndex(ctx, tag)
	if err != nil {
		if errors.Is(err, authz.ErrUserNotFound) {
			return &provision.SeedDeferredError{Reason: "founder seed deferred: admin email has no anchor row"}
		}
		return fmt.Errorf("founder seed: anchor lookup: %w", err)
	}

	userID, err := authz.DeriveTenantUserID(anchorID, ch)
	if err != nil {
		return fmt.Errorf("founder seed: derive tenant user id: %w", err)
	}

	if s.OpenTenantDB == nil {
		return &provision.SeedDeferredError{Reason: "founder seed deferred: no tenant opener wired"}
	}
	tdb, err := s.OpenTenantDB(ch.Schema)
	if err != nil || tdb == nil {
		return fmt.Errorf("founder seed: open tenant handle: %w", err)
	}
	defer func() { _ = tdb.Close() }()

	user := &models.TenantUser{ID: userID, DisplayName: "pending"}
	if _, err := tdb.NewInsert().Model(user).On("CONFLICT (id) DO NOTHING").Exec(ctx); err != nil {
		return fmt.Errorf("founder seed: insert tenant user: %w", err)
	}
	grant := &models.TenantMembership{UserID: userID, Role: string(authz.RoleOrgAdmin)}
	if _, err := tdb.NewInsert().Model(grant).On("CONFLICT (user_id, role) DO UPDATE SET revoked_at = NULL, revoked_by = NULL").Exec(ctx); err != nil {
		return fmt.Errorf("founder seed: insert tenant grant: %w", err)
	}
	if err := authz.WriteBootstrapSubjectLink(ctx, tdb, subject, userID); err != nil {
		return fmt.Errorf("founder seed: write subject linkage: %w", err)
	}
	return nil
}

// NotifyOrgAdminSeeded implements provision.Seeder: it ends the
// creator's bootstrap window after the grant lands (TKT-080) via the
// wired revoker. Nil-receiver and nil-revoker safe; empty subjects are
// ignored. It must be called only after a successful grant — never on
// the deferred/error path (provision.CompleteSeed enforces that).
func (s *FounderSeeder) NotifyOrgAdminSeeded(_ context.Context, req provision.SeedRequest) {
	if s == nil || s.Revoker == nil {
		return
	}
	if strings.TrimSpace(req.UserID) == "" {
		return
	}
	s.Revoker.RevokeSubject(req.UserID)
}
