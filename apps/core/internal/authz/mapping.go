package authz

import (
	"fmt"

	"github.com/csprng/core/internal/models"
)

// Domain ↔ DTO mapping at the hexagonal boundary.
//
// The domain structs in membership.go (User, TenantMembership,
// RoleAssignment, Invitation, B1Admin) are stdlib + google/uuid
// only. The Bun-tagged structs in internal/models
// (models.User, models.Membership, models.B1Admin,
// models.Invitation) are persistence DTOs owned by the adapter
// side. Bun MUST only ever scan into the DTOs; the functions
// below are the single conversion point between the two shapes,
// and BunMembershipRepository (bun_repo.go) calls them at every
// boundary crossing.
//
// Why the mapping lives HERE (authz) rather than as ToDomain /
// FromDomain methods on the models structs: the repository that
// performs the conversion lives in this package (server.Run
// constructs authz.NewBunMembershipRepository, so moving it
// would change Seam 1's consumer surface — out of scope for
// Seam 2). If the mapping lived in models, models would import
// authz for the domain types while authz imports models for the
// DTOs — a Go import cycle. Housing the free functions here
// keeps the dependency direction single (authz → models) with
// models staying dependency-free. See the TKT-053 Decision log.
//
// RoleAssignment has no DTO counterpart and no mapping: it is a
// pure-domain (TenantID, Role) pair with no table behind it.

// membershipToDomain converts a models.Membership DTO row into
// the domain TenantMembership. A row carrying a role outside
// the matrix is fail-closed with ErrInvalidRole: the
// migration's CHECK constraint should make this unreachable,
// but a corrupt row must not propagate as a stringly-typed
// role into RequireRole callers (deny-by-default package
// ethos).
func membershipToDomain(m models.Membership) (TenantMembership, error) {
	role := Role(m.Role)
	if !role.IsValid() {
		return TenantMembership{}, fmt.Errorf("%w: %q", ErrInvalidRole, m.Role)
	}
	return TenantMembership{
		UserID:    m.UserID,
		TenantID:  m.TenantID,
		Role:      role,
		GrantedAt: m.GrantedAt,
		GrantedBy: m.GrantedBy,
		RevokedAt: m.RevokedAt,
		RevokedBy: m.RevokedBy,
	}, nil
}

// membershipFromDomain converts a domain TenantMembership into
// its persistence DTO. No validation: the domain Role is
// already typed, so every value produced here satisfies the
// migration CHECK constraint by construction.
func membershipFromDomain(m TenantMembership) models.Membership {
	return models.Membership{
		UserID:    m.UserID,
		TenantID:  m.TenantID,
		Role:      string(m.Role),
		GrantedAt: m.GrantedAt,
		GrantedBy: m.GrantedBy,
		RevokedAt: m.RevokedAt,
		RevokedBy: m.RevokedBy,
	}
}

// membershipsToDomain converts a DTO row slice into domain
// memberships. The first corrupt row aborts the whole read
// (fail-closed): a partial membership list would silently
// under-authorise the caller.
func membershipsToDomain(rows []models.Membership) ([]TenantMembership, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]TenantMembership, 0, len(rows))
	for _, row := range rows {
		m, err := membershipToDomain(row)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// invitationToDomain converts a models.Invitation DTO row into
// the domain Invitation. Same fail-closed role rule as
// membershipToDomain.
func invitationToDomain(inv models.Invitation) (Invitation, error) {
	role := Role(inv.Role)
	if !role.IsValid() {
		return Invitation{}, fmt.Errorf("%w: %q", ErrInvalidRole, inv.Role)
	}
	var lookup, enc string
	if inv.EmailLookup != nil {
		lookup = *inv.EmailLookup
	}
	if len(inv.EncryptedEmail) > 0 {
		enc = string(inv.EncryptedEmail)
	}
	return Invitation{
		ID:             inv.ID,
		TenantID:       inv.TenantID,
		Email:          inv.Email,
		EmailLookup:    lookup,
		EncryptedEmail: enc,
		Role:           role,
		Token:          inv.Token,
		ExpiresAt:      inv.ExpiresAt,
		AcceptedAt:     inv.AcceptedAt,
		AcceptedBy:     inv.AcceptedBy,
		CreatedBy:      inv.CreatedBy,
		CreatedAt:      inv.CreatedAt,
	}, nil
}

// invitationFromDomain converts a domain Invitation into its
// persistence DTO. No validation, same reasoning as
// membershipFromDomain.
func invitationFromDomain(inv Invitation) models.Invitation {
	var lookup *string
	if inv.EmailLookup != "" {
		lookup = &inv.EmailLookup
	}
	var enc []byte
	if inv.EncryptedEmail != "" {
		enc = []byte(inv.EncryptedEmail)
	}
	return models.Invitation{
		ID:             inv.ID,
		TenantID:       inv.TenantID,
		Email:          inv.Email,
		EmailLookup:    lookup,
		EncryptedEmail: enc,
		Role:           string(inv.Role),
		Token:          inv.Token,
		ExpiresAt:      inv.ExpiresAt,
		AcceptedAt:     inv.AcceptedAt,
		AcceptedBy:     inv.AcceptedBy,
		CreatedBy:      inv.CreatedBy,
		CreatedAt:      inv.CreatedAt,
	}
}

// b1AdminToDomain converts a models.B1Admin DTO row into the
// domain B1Admin. No role field exists on this table so no
// validation applies; the copy is total.
func b1AdminToDomain(a models.B1Admin) B1Admin {
	return B1Admin{
		UserID:    a.UserID,
		GrantedAt: a.GrantedAt,
		GrantedBy: a.GrantedBy,
		RevokedAt: a.RevokedAt,
		RevokedBy: a.RevokedBy,
	}
}

// b1AdminFromDomain converts a domain B1Admin into its
// persistence DTO.
func b1AdminFromDomain(a B1Admin) models.B1Admin {
	return models.B1Admin{
		UserID:    a.UserID,
		GrantedAt: a.GrantedAt,
		GrantedBy: a.GrantedBy,
		RevokedAt: a.RevokedAt,
		RevokedBy: a.RevokedBy,
	}
}

// userToDomain converts a models.User DTO row into the domain
// User. Slice 0 anchor reconciliation (TKT-141): the anchor row
// carries routing + SMTP keying only (id, email_lookup,
// encrypted_email) — there is no email or display_name column to
// read, so Email always arrives as "" (DisplayName is gone from
// the domain entirely). EmailLookup
// (TKT-127 blind index tag) follows the nil-to-"" rule.
// EncryptedEmail (TKT-128 L3 ciphertext, DTO []byte via nullzero)
// follows the same nil/empty-to-"" rule.
//
// The domain User keeps its Email field (in-memory seams and the
// enrollment unit key on it) — the Bun read path simply cannot
// populate it until S2 re-scopes enrollment/login-tenancy. Callers
// must take the email from the request, never from a Bun-read User.
func userToDomain(u models.User) User {
	var lookup, enc string
	if u.EmailLookup != nil {
		lookup = *u.EmailLookup
	}
	if len(u.EncryptedEmail) > 0 {
		enc = string(u.EncryptedEmail)
	}
	return User{
		ID:             u.ID,
		EmailLookup:    lookup,
		EncryptedEmail: enc,
		CreatedAt:      u.CreatedAt,
		UpdatedAt:      u.UpdatedAt,
	}
}

// userFromDomain converts a domain User into its persistence
// DTO. Empty strings map back to nil so the DTO round-trips
// through the DTO's nullzero columns without writing empty
// strings into nullable columns. Slice 0 (TKT-141): Email and the
// removed DisplayName have no anchor column — they are dropped on
// the floor here, never persisted. The Bun write path (raw SQL in
// enrollment_bun.go) never routes through this function.
func userFromDomain(u User) models.User {
	var lookup *string
	if u.EmailLookup != "" {
		lookup = &u.EmailLookup
	}
	var enc []byte
	if u.EncryptedEmail != "" {
		enc = []byte(u.EncryptedEmail)
	}
	return models.User{
		ID:             u.ID,
		EmailLookup:    lookup,
		EncryptedEmail: enc,
		CreatedAt:      u.CreatedAt,
		UpdatedAt:      u.UpdatedAt,
	}
}

// recordToDomain converts a models.OpaqueRecord DTO row into the
// domain OpaqueRecord. The copy is total: the record bytes are
// opaque (no validation applies — Core never interprets PAKE
// interiors), and the nullable tenant column maps to a nil
// TenantID (B1 record) so domain consumers branch explicitly.
// The nullable user_id column (TKT-127 login-time resolution FK)
// maps to a nil UserID for pre-dual-write rows the same way.
func recordToDomain(r models.OpaqueRecord) (OpaqueRecord, error) {
	if r.Sub == "" {
		return OpaqueRecord{}, fmt.Errorf("%w: empty sub in row", ErrInvalidSub)
	}
	out := OpaqueRecord{
		Sub:       r.Sub,
		Record:    append([]byte(nil), r.Record...),
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
	if r.TenantID != nil {
		tid := *r.TenantID
		out.TenantID = &tid
	}
	if r.UserID != nil {
		uid := *r.UserID
		out.UserID = &uid
	}
	return out, nil
}

// recordFromDomain converts a domain OpaqueRecord into its
// persistence DTO. No validation, same reasoning as
// membershipFromDomain: the domain is already shaped, so every
// value produced here satisfies the migration constraints by
// construction (the store impls reject empty subs/bytes before
// the DTO is built).
func recordFromDomain(r OpaqueRecord) models.OpaqueRecord {
	out := models.OpaqueRecord{
		Sub:       r.Sub,
		Record:    append([]byte(nil), r.Record...),
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
	if r.TenantID != nil {
		tid := *r.TenantID
		out.TenantID = &tid
	}
	if r.UserID != nil {
		uid := *r.UserID
		out.UserID = &uid
	}
	return out
}
