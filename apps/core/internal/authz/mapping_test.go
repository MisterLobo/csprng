package authz

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/models"
)

// ---------------------------------------------------------------------
// Seam 2 boundary mapping — DTO ↔ domain round-trips + fail-closed
// role validation.
// ---------------------------------------------------------------------

// TestMembershipMappingRoundTrip pins the full-field copy:
// every audit column (granted_by, revoked_at, revoked_by) must
// survive the domain → DTO → domain round-trip so the audit
// trail is not lossy at the boundary.
func TestMembershipMappingRoundTrip(t *testing.T) {
	granter := uuid.New()
	revoker := uuid.New()
	revokedAt := time.Now().UTC().Truncate(time.Microsecond)
	want := TenantMembership{
		UserID:    uuid.New(),
		TenantID:  uuid.New(),
		Role:      RoleOrgAdmin,
		GrantedAt: time.Now().UTC().Truncate(time.Microsecond),
		GrantedBy: &granter,
		RevokedAt: &revokedAt,
		RevokedBy: &revoker,
	}

	dto := membershipFromDomain(want)
	if dto.Role != string(RoleOrgAdmin) {
		t.Errorf("DTO role = %q, want %q", dto.Role, string(RoleOrgAdmin))
	}
	got, err := membershipToDomain(dto)
	if err != nil {
		t.Fatalf("membershipToDomain: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round-trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

// TestMembershipToDomainInvalidRole is the fail-closed guard: a
// corrupt row (e.g. CHECK constraint bypassed) must surface
// ErrInvalidRole, never a stringly-typed role smuggled into
// RequireRole callers.
func TestMembershipToDomainInvalidRole(t *testing.T) {
	row := models.Membership{
		UserID:   uuid.New(),
		TenantID: uuid.New(),
		Role:     "ghost",
	}
	if _, err := membershipToDomain(row); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("corrupt role: want ErrInvalidRole, got %v", err)
	}
}

// TestMembershipsToDomainEmpty pins the empty-read shape: zero
// rows map to (nil, nil) so GetMemberships on an empty table
// returns the same shape the InMemory impl returns.
func TestMembershipsToDomainEmpty(t *testing.T) {
	got, err := membershipsToDomain(nil)
	if err != nil {
		t.Fatalf("membershipsToDomain(nil): %v", err)
	}
	if got != nil {
		t.Errorf("membershipsToDomain(nil) = %v, want nil", got)
	}
}

// TestMembershipsToDomainAbortsOnFirstCorruptRow pins the
// fail-closed batch rule: one corrupt row aborts the whole
// read rather than returning a silently under-authorised
// partial list.
func TestMembershipsToDomainAbortsOnFirstCorruptRow(t *testing.T) {
	rows := []models.Membership{
		{UserID: uuid.New(), TenantID: uuid.New(), Role: string(RoleOrgAdmin)},
		{UserID: uuid.New(), TenantID: uuid.New(), Role: "ghost"},
	}
	if _, err := membershipsToDomain(rows); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("batch with corrupt row: want ErrInvalidRole, got %v", err)
	}
}

// TestInvitationMappingRoundTrip pins the full-field copy for
// the invite lifecycle, including the accepted_* audit pair.
func TestInvitationMappingRoundTrip(t *testing.T) {
	accepter := uuid.New()
	creator := uuid.New()
	acceptedAt := time.Now().UTC().Truncate(time.Microsecond)
	want := Invitation{
		ID:         uuid.New(),
		TenantID:   uuid.New(),
		Email:      "alice@example.com",
		Role:       RoleProvider,
		Token:      "tok-abc",
		ExpiresAt:  time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond),
		AcceptedAt: &acceptedAt,
		AcceptedBy: &accepter,
		CreatedBy:  &creator,
		CreatedAt:  time.Now().UTC().Truncate(time.Microsecond),
	}

	dto := invitationFromDomain(want)
	if dto.Role != string(RoleProvider) {
		t.Errorf("DTO role = %q, want %q", dto.Role, string(RoleProvider))
	}
	got, err := invitationToDomain(dto)
	if err != nil {
		t.Fatalf("invitationToDomain: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round-trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

// TestInvitationToDomainInvalidRole mirrors the membership
// fail-closed guard for the accept path.
func TestInvitationToDomainInvalidRole(t *testing.T) {
	row := models.Invitation{
		ID:        uuid.New(),
		TenantID:  uuid.New(),
		Email:     "alice@example.com",
		Role:      "ghost",
		Token:     "tok-abc",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if _, err := invitationToDomain(row); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("corrupt role: want ErrInvalidRole, got %v", err)
	}
}

// TestB1AdminMappingRoundTrip pins the total copy for the
// platform-admin row (no role field, so no validation branch).
func TestB1AdminMappingRoundTrip(t *testing.T) {
	granter := uuid.New()
	want := B1Admin{
		UserID:    uuid.New(),
		GrantedAt: time.Now().UTC().Truncate(time.Microsecond),
		GrantedBy: &granter,
	}
	got := b1AdminToDomain(b1AdminFromDomain(want))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round-trip mismatch:\n got %+v\nwant %+v", got, want)
	}

	// Revoked shape round-trips too.
	revokedAt := time.Now().UTC().Truncate(time.Microsecond)
	revoker := uuid.New()
	wantRevoked := B1Admin{
		UserID:    uuid.New(),
		GrantedAt: time.Now().UTC().Truncate(time.Microsecond),
		RevokedAt: &revokedAt,
		RevokedBy: &revoker,
	}
	gotRevoked := b1AdminToDomain(b1AdminFromDomain(wantRevoked))
	if !reflect.DeepEqual(gotRevoked, wantRevoked) {
		t.Errorf("revoked round-trip mismatch:\n got %+v\nwant %+v", gotRevoked, wantRevoked)
	}
}

// TestUserMappingRoundTrip pins the nullable-string convention:
// nil DTO pointers map to "" in the domain (consumers never
// nil-check) and "" maps back to nil (nullzero columns never
// store empty strings). Slice 0 anchor reconciliation (TKT-141):
// the anchor holds routing + SMTP keying only, so Email and
// DisplayName have no column in either direction — a populated
// domain Email is dropped by userFromDomain (the Bun write path
// never routes through it; S2 re-scopes enrollment/login).
func TestUserMappingRoundTrip(t *testing.T) {
	// Nil-pointer DTO → empty-string domain.
	bare := models.User{ID: uuid.New()}
	got := userToDomain(bare)
	if got.EmailLookup != "" || got.EncryptedEmail != "" {
		t.Errorf("nil pointers: got lookup=%q enc=%q, want both empty", got.EmailLookup, got.EncryptedEmail)
	}

	// Empty-string domain → nil-pointer DTO.
	back := userFromDomain(User{ID: bare.ID})
	if back.EmailLookup != nil || len(back.EncryptedEmail) != 0 {
		t.Errorf("empty strings: want nil pointers, got %+v", back)
	}

	// Populated anchor columns survive both directions.
	lookup := "tag-alice"
	cipher := "ct-alice"
	full := models.User{
		ID:             uuid.New(),
		EmailLookup:    &lookup,
		EncryptedEmail: []byte(cipher),
		CreatedAt:      time.Now().UTC().Truncate(time.Microsecond),
		UpdatedAt:      time.Now().UTC().Truncate(time.Microsecond),
	}
	want := User{
		ID:             full.ID,
		EmailLookup:    lookup,
		EncryptedEmail: cipher,
		CreatedAt:      full.CreatedAt,
		UpdatedAt:      full.UpdatedAt,
	}
	if got := userToDomain(full); !reflect.DeepEqual(got, want) {
		t.Errorf("userToDomain mismatch:\n got %+v\nwant %+v", got, want)
	}
	dto := userFromDomain(want)
	if dto.EmailLookup == nil || *dto.EmailLookup != lookup {
		t.Errorf("userFromDomain lookup = %v, want %q", dto.EmailLookup, lookup)
	}
	if string(dto.EncryptedEmail) != cipher {
		t.Errorf("userFromDomain enc = %q, want %q", dto.EncryptedEmail, cipher)
	}
	if dto2, err := roundTripUser(want); err != nil || !reflect.DeepEqual(dto2, want) {
		t.Errorf("user round-trip mismatch: got %+v err=%v, want %+v", dto2, err, want)
	}

	// Anchor drop pin: a domain Email has no column — it is
	// dropped, never persisted (S2 owns the re-scope).
	dropped := userFromDomain(User{ID: uuid.New(), Email: "alice@example.com"})
	if userToDomain(dropped).Email != "" {
		t.Errorf("domain email must not survive the anchor mapping, got %+v", dropped)
	}
}

// roundTripUser is the domain → DTO → domain helper for the
// user test above.
func roundTripUser(u User) (User, error) {
	return userToDomain(userFromDomain(u)), nil
}

// TestMappingCoversAllRoles pins that every matrix role
// survives the membership DTO round-trip — a future role
// addition that forgets the string conversion breaks here,
// not in production.
func TestMappingCoversAllRoles(t *testing.T) {
	for _, role := range AllRoles() {
		dto := membershipFromDomain(TenantMembership{
			UserID:   uuid.New(),
			TenantID: uuid.New(),
			Role:     role,
		})
		got, err := membershipToDomain(dto)
		if err != nil {
			t.Errorf("role %q: ToDomain: %v", role, err)
			continue
		}
		if got.Role != role {
			t.Errorf("role %q round-trip gave %q", role, got.Role)
		}
	}
}
