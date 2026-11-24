package authz

// TKT-396 signed-capability fixtures (2026-11-24 redesign). The enrollment
// ceremony adopts the auto-release user id ONLY from a verified,
// single-use, signed JWT capability whose claimed (users, providers,
// memberships) tuple still exists in the tenant. On that path the only
// write is the ident row — no consumer membership or party row. All
// seams are in-memory: no DSN, no plaintext tag, no global client.

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// convTenantUsers is a test-local model of the tenant `users` table. A
// converged ceremony writes its ident against an EXISTING auto-release
// row, so a second users row must never appear.
type convTenantUsers map[uuid.UUID]struct{ ID uuid.UUID }

func (u convTenantUsers) add(id uuid.UUID) { u[id] = struct{ ID uuid.UUID }{ID: id} }
func (u convTenantUsers) ids() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(u))
	for id := range u {
		out = append(out, id)
	}
	return out
}

// fakeCapabilityConsumer is the hermetic single-use seam. A nonce is
// consumed once; a replay is refused.
type fakeCapabilityConsumer struct {
	consumed map[string]struct{}
}

func (f *fakeCapabilityConsumer) Consume(_ context.Context, tokenHash string) (bool, error) {
	if _, seen := f.consumed[tokenHash]; seen {
		return false, nil
	}
	f.consumed[tokenHash] = struct{}{}
	return true, nil
}

// capHarness wires a hermetic enrollment world with the signed-capability
// codec and single-use consumer on the shared harness deps. The consumer
// audience is used deliberately: there is no audience gate.
func capHarness(t *testing.T, email string) (*enrollHarness, TenantChannel, convTenantUsers, *JWTCapabilityCodec, *fakeCapabilityConsumer) {
	t.Helper()
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	codec := NewJWTCapabilityCodec([]byte("tkt396-capability-test-secret"), func() time.Time { return h.now })
	consumer := &fakeCapabilityConsumer{consumed: make(map[string]struct{})}
	h.deps.EnrollmentCapability = codec
	h.deps.CapabilityConsumer = consumer
	_ = email
	return h, ch, convTenantUsers{}, codec, consumer
}

// capMint mints a valid signed capability for the exact auto-release tuple.
func capMint(t *testing.T, codec *JWTCapabilityCodec, h *enrollHarness, ch TenantChannel, userID, providerID uuid.UUID, membershipRole string) string {
	t.Helper()
	token, err := codec.MintCapability(h.ctx, EnrollmentCapability{
		UserID:         userID,
		ProviderID:     providerID,
		MembershipRole: membershipRole,
		Kind:           CapabilityKindProvider,
		TenantID:       ch.TenantID.String(),
		ExpiresAt:      h.now.Add(EnrollmentCapabilityTTL).Unix(),
		Nonce:          uuid.NewString(),
	})
	require.NoError(t, err)
	return token
}

// mintRawCapability signs an arbitrary claim shape with the codec's key
// (same package) so wrong-purpose / wrong-label / expired negatives are
// exercised with a VALID signature — only the claim under test differs.
func mintRawCapability(t *testing.T, codec *JWTCapabilityCodec, claims capabilityClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = CapabilityKid
	s, err := tok.SignedString(codec.key)
	require.NoError(t, err)
	return s
}

func validRawClaims(h *enrollHarness, ch TenantChannel, userID, providerID uuid.UUID) capabilityClaims {
	return capabilityClaims{
		Subject:        userID.String(),
		UserID:         userID.String(),
		ProviderID:     providerID.String(),
		MembershipRole: string(RoleIndependent),
		TenantID:       ch.TenantID.String(),
		Role:           string(CapabilityKindProvider),
		Purpose:        ProviderEnrollmentPurpose,
		Nonce:          uuid.NewString(),
		Audience:       []string{CapabilityAudience},
		Issuer:         CapabilityIssuer,
		Expiry:         h.now.Add(EnrollmentCapabilityTTL).Unix(),
		IssuedAt:       h.now.Unix(),
	}
}

func capFoldCeremony(h *enrollHarness, ch TenantChannel, users convTenantUsers) {
	b, ok := h.ident.bySchema[ch.ScopeKey()]
	if !ok {
		return
	}
	for id := range b.byUserID {
		users.add(id)
	}
}

// TestEnrollmentConvergesOntoAutoReleaseUserID (AC9): a valid signed
// provider capability converges the ident onto the auto-release user
// row — ONE users row whose id is the token's user id, ident.user_id is
// that same id, and NO consumer membership is added.
func TestEnrollmentConvergesOntoAutoReleaseUserID(t *testing.T) {
	const email = "provider-capability@example.com"
	h, ch, usersByID, codec, _ := capHarness(t, email)

	// The exact tuple auto-release wrote (DeriveAutoReleaseUserID is the
	// mint-side source; the token carries the result, not a re-derivation).
	userID := DeriveAutoReleaseUserID(ch.TenantID.String(), "tag-auto-1")
	providerID := uuid.New()
	usersByID.add(userID)
	h.ident.SeedAutoReleaseRows(ch, userID, providerID, RoleIndependent)
	token := capMint(t, codec, h, ch, userID, providerID, string(RoleIndependent))

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-capability"), InviteToken: token,
	})
	require.NoError(t, err)

	capFoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, userID)
	require.NoError(t, err)
	ids := usersByID.ids()

	require.Equal(t, 1, len(ids))          // exactly ONE users row
	require.Equal(t, userID, ids[0])       // the auto-release row
	require.Equal(t, userID, ident.UserID) // ident.user_id == token sub/user_id
	require.Equal(t, userID, out.TenantUserID)
	require.NotContains(t, ident.Roles, RoleConsumer) // NO consumer fork
	require.Contains(t, ident.Roles, RoleIndependent) // provider grant intact
}

// TestEnrollmentWithoutAutoReleaseGrantUsesDeriveTenantUserID (AC10):
// no capability token → the byte-identical DeriveTenantUserID anchor path.
func TestEnrollmentWithoutAutoReleaseGrantUsesDeriveTenantUserID(t *testing.T) {
	const email = "consumer-nogrant@example.com"
	h, ch, usersByID, _, _ := capHarness(t, email)

	anchor, _, err := h.dir.GetOrCreateUser(h.ctx, email)
	require.NoError(t, err)
	wantID, err := DeriveTenantUserID(anchor.ID, ch)
	require.NoError(t, err)

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-no-grant"),
	})
	require.NoError(t, err)

	capFoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, wantID)
	require.NoError(t, err)
	ids := usersByID.ids()
	require.Equal(t, 1, len(ids))
	require.Equal(t, wantID, ids[0])
	require.Equal(t, wantID, ident.UserID)
	require.Equal(t, wantID, out.TenantUserID)
	require.Contains(t, ident.Roles, RoleConsumer) // ordinary consumer ceremony unchanged
}

// TestEnrollmentUsesSignedProviderCapability — the primary positive
// (ident-only write, one row, no consumer grant). Mirrors AC9 with the
// designated name used by the new capability ACs.
func TestEnrollmentUsesSignedProviderCapability(t *testing.T) {
	const email = "signed-capability@example.com"
	h, ch, usersByID, codec, _ := capHarness(t, email)

	userID := uuid.New()
	providerID := uuid.New()
	usersByID.add(userID)
	h.ident.SeedAutoReleaseRows(ch, userID, providerID, RoleIndependent)
	token := capMint(t, codec, h, ch, userID, providerID, string(RoleIndependent))

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-signed"), InviteToken: token,
	})
	require.NoError(t, err)

	capFoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, userID)
	require.NoError(t, err)
	require.Equal(t, 1, len(usersByID.ids()))
	require.Equal(t, userID, ident.UserID)
	require.Equal(t, userID, out.TenantUserID)
	require.NotContains(t, ident.Roles, RoleConsumer)
	require.Contains(t, ident.Roles, RoleIndependent)
}

// schemaRecordingRedemptionStore is the authz-side hermetic stand-in for
// the production schema-scoped store. It records the schema Enroll put on
// ctx at both consume seams, proving the server-resolved TenantChannel
// schema reaches the single-use adapter — never a client hint.
type schemaRecordingRedemptionStore struct {
	schemas  []string
	consumed map[string]struct{}
}

func (s *schemaRecordingRedemptionStore) FindTokenByHash(ctx context.Context, hash string) (*RedemptionTokenRecord, error) {
	s.schemas = append(s.schemas, CapabilityConsumeSchemaFrom(ctx))
	return &RedemptionTokenRecord{TokenHash: hash, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (s *schemaRecordingRedemptionStore) ConsumeToken(ctx context.Context, hash string, _ time.Time) error {
	s.schemas = append(s.schemas, CapabilityConsumeSchemaFrom(ctx))
	s.consumed[hash] = struct{}{}
	return nil
}

// TestEnrollmentThreadsTenantSchemaToCapabilityConsume closes the loop
// from a minted capability through Enroll's verify gate to the real
// RedemptionCapabilityConsumer: the tenant schema resolved server-side
// from the TenantChannel is what the consume seam sees.
func TestEnrollmentThreadsTenantSchemaToCapabilityConsume(t *testing.T) {
	const email = "capability-schema@example.com"
	h, ch, usersByID, codec, _ := capHarness(t, email)
	store := &schemaRecordingRedemptionStore{consumed: make(map[string]struct{})}
	h.deps.CapabilityConsumer = RedemptionCapabilityConsumer{Store: store}

	userID := uuid.New()
	providerID := uuid.New()
	usersByID.add(userID)
	h.ident.SeedAutoReleaseRows(ch, userID, providerID, RoleIndependent)
	token := capMint(t, codec, h, ch, userID, providerID, string(RoleIndependent))

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-schema-thread"), InviteToken: token,
	})
	require.NoError(t, err)
	require.Equal(t, userID, out.TenantUserID, "valid capability must be adopted")
	require.Len(t, store.schemas, 2, "find + consume both carry the schema")
	for _, schema := range store.schemas {
		require.Equal(t, ch.Schema, schema, "consume must run on the resolved tenant schema")
	}
	require.Len(t, store.consumed, 1)
}

// TestEnrollmentAcceptsProviderRoleCapability — membership_role is taken
// from what auto-release granted; a signed c.provider capability (also
// provider-side) is accepted, not just c.independent.
func TestEnrollmentAcceptsProviderRoleCapability(t *testing.T) {
	const email = "provider-role-capability@example.com"
	h, ch, usersByID, codec, _ := capHarness(t, email)

	userID := uuid.New()
	providerID := uuid.New()
	usersByID.add(userID)
	h.ident.SeedAutoReleaseRows(ch, userID, providerID, RoleProvider)
	token := capMint(t, codec, h, ch, userID, providerID, string(RoleProvider))

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-provider-role"), InviteToken: token,
	})
	require.NoError(t, err)

	capFoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, userID)
	require.NoError(t, err)
	require.Equal(t, 1, len(usersByID.ids()))
	require.Equal(t, userID, ident.UserID)
	require.Equal(t, userID, out.TenantUserID)
	require.Contains(t, ident.Roles, RoleProvider)
}

// TestEnrollmentRejectsInvalidCapability — every bad-token class keeps
// the anchor derivation and NEVER adopts the token's user id. All are
// fail-closed with no new denial class.
func TestEnrollmentRejectsInvalidCapability(t *testing.T) {
	const email = "invalid-capability@example.com"
	// ONE harness/tenant for every case so only the specific invalidity
	// under test differs — the tenant always matches the resolved channel.
	h, ch, usersByID, codec, _ := capHarness(t, email)
	uid := uuid.New()
	pid := uuid.New()
	h.ident.SeedAutoReleaseRows(ch, uid, pid, RoleIndependent)
	usersByID.add(uid)
	anchor, _, err := h.dir.GetOrCreateUser(h.ctx, email)
	require.NoError(t, err)
	wantID, err := DeriveTenantUserID(anchor.ID, ch)
	require.NoError(t, err)
	valid := validRawClaims(h, ch, uid, pid)

	badTokens := make([]string, 0, 6)

	// (1) bad signature: flip a bit in a DEFINITE signature byte.
	// Tampering only the trailing base64url character is flaky: the
	// final char of a 32-byte HMAC-SHA256 signature carries 4 significant
	// bits plus 2 ignored padding bits, and RawURLEncoding is non-strict,
	// so ~6% of swaps decode to the SAME signature bytes and the
	// "invalid" token verifies. Decoding, flipping a real byte, and
	// re-encoding guarantees a different signature every run.
	good := capMint(t, codec, h, ch, uid, pid, string(RoleIndependent))
	parts := strings.Split(good, ".")
	require.Len(t, parts, 3)
	sig, decErr := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, decErr)
	require.NotEmpty(t, sig)
	sig[0] ^= 0x01
	parts[2] = base64.RawURLEncoding.EncodeToString(sig)
	tampered := strings.Join(parts, ".")
	badTokens = append(badTokens, tampered)

	// (2) wrong purpose (valid signature, wrong flow scoping).
	wrongPurpose := valid
	wrongPurpose.Purpose = "other-flow"
	badTokens = append(badTokens, mintRawCapability(t, codec, wrongPurpose))

	// (3) wrong capability label (a signed non-provider label).
	wrongLabel := valid
	wrongLabel.Role = "consumer"
	badTokens = append(badTokens, mintRawCapability(t, codec, wrongLabel))

	// (4) wrong tenant.
	wrongTenant := valid
	wrongTenant.TenantID = uuid.NewString()
	badTokens = append(badTokens, mintRawCapability(t, codec, wrongTenant))

	// (5) expired.
	expired := valid
	expired.Expiry = h.now.Add(-time.Minute).Unix()
	badTokens = append(badTokens, mintRawCapability(t, codec, expired))

	// (6) unknown / consumer membership role (not provider-side).
	badRole := valid
	badRole.MembershipRole = string(RoleConsumer)
	badTokens = append(badTokens, mintRawCapability(t, codec, badRole))

	for i, token := range badTokens {
		out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
			Email: email, Audience: AudienceConsumer, AppSlug: "acme",
			Record: testRecordBytes("tkt396-invalid"), InviteToken: token,
		})
		require.NoError(t, err, "case %d", i)
		// Fail-closed keeps the ordinary anchor ceremony: the ident
		// lands on the anchor-derived user, NEVER the token's user id.
		require.Equal(t, wantID, out.TenantUserID, "case %d: must keep anchor derivation", i)
		anchorIdent, lookErr := h.ident.LookupIdentityByUserID(h.ctx, ch, wantID)
		require.NoError(t, lookErr, "case %d: anchor ident written", i)
		require.Equal(t, wantID, anchorIdent.UserID, "case %d", i)
		_, tokenLookErr := h.ident.LookupIdentityByUserID(h.ctx, ch, uid)
		require.Error(t, tokenLookErr, "case %d: no ident adopted on token user id", i)
	}
}

// TestCapabilitySingleUse — a replayed token is refused after its
// single-use marker is consumed, so the second Enroll keeps the anchor
// derivation and writes no ident onto the token's user id.
func TestCapabilitySingleUse(t *testing.T) {
	const email = "capability-replay@example.com"
	h, ch, _, codec, consumer := capHarness(t, email)

	userID := uuid.New()
	providerID := uuid.New()
	h.ident.SeedAutoReleaseRows(ch, userID, providerID, RoleIndependent)
	token := capMint(t, codec, h, ch, userID, providerID, string(RoleIndependent))

	first, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-single"), InviteToken: token,
	})
	require.NoError(t, err)
	require.Equal(t, userID, first.TenantUserID)

	second, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-single"), InviteToken: token,
	})
	require.NoError(t, err)
	require.NotEqual(t, userID, second.TenantUserID, "replay must not adopt the token user id")
	require.Len(t, consumer.consumed, 1, "nonce consumed exactly once")
}

// TestEnrollmentRejectsMissingAutoReleaseRows — the claimed rows must
// still exist: a valid signed token whose providers row was removed
// writes NO ident and keeps the anchor derivation.
func TestEnrollmentRejectsMissingAutoReleaseRows(t *testing.T) {
	const email = "missing-rows@example.com"
	h, ch, _, codec, _ := capHarness(t, email)

	userID := uuid.New()
	providerID := uuid.New()
	// Only the users row + membership exist; NO providers row for the
	// claimed provider id → VerifyAutoReleaseRows fails closed.
	h.ident.SeedAutoReleaseRows(ch, userID, uuid.New(), RoleIndependent)
	token := capMint(t, codec, h, ch, userID, providerID, string(RoleIndependent))

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("tkt396-missing-rows"), InviteToken: token,
	})
	require.NoError(t, err)
	require.NotEqual(t, userID, out.TenantUserID)
	_, lookErr := h.ident.LookupIdentityByUserID(h.ctx, ch, userID)
	require.Error(t, lookErr, "no ident row written for a missing provider")
}

// productionShapeIdentOnlyWriter mirrors the production Bun store's
// top-of-method role gate on the capability path. It records every
// ceremony it receives so the role Enroll supplied can be inspected, and
// enforces the same validateTenantCeremony gate the production
// EnsureIdentOnly runs before any write (empty/invalid role → ErrInvalidRole).
// The old suite never exercised this shape: it used AudienceConsumer, whose
// role is a non-empty server constant, so an empty ceremony role was never
// handed to a role-validating writer on the live OrgProvider path.
//
// Embedding the in-memory store promotes the full TenantIdentityStore
// surface plus AutoReleaseRowVerifier, so only the role gate differs.
type productionShapeIdentOnlyWriter struct {
	*InMemoryTenantIdentityStore
	received []TenantEnrollment
}

func (f *productionShapeIdentOnlyWriter) EnsureIdentOnly(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	f.received = append(f.received, req)
	// Same top-of-method gate as BunTenantIdentityStore.EnsureIdentOnly.
	if err := validateTenantCeremony(req); err != nil {
		return TenantIdentity{}, false, err
	}
	return f.InMemoryTenantIdentityStore.EnsureIdentOnly(ctx, req)
}

// TestEnrollmentCapabilityPassesValidRoleToIdentOnlyWriter reproduces the
// LIVE OrgProvider capability path the old suite never exercised: the
// gateway sets aud = AudienceOrgProvider when an invite token is present,
// that switch branch deliberately leaves the role ZERO, and the production
// ident-only writer validates req.Role at the top (empty role →
// ErrInvalidRole → ErrEnrollmentDenied → "enrollment putrecord: not
// enrolled"). The ceremony MUST carry the capability's validated,
// provider-side membership role instead.
func TestEnrollmentCapabilityPassesValidRoleToIdentOnlyWriter(t *testing.T) {
	const email = "org-provider-capability-role@example.com"
	h, ch, usersByID, codec, _ := capHarness(t, email)

	membershipRole := RoleIndependent
	userID := uuid.New()
	providerID := uuid.New()
	usersByID.add(userID)
	h.ident.SeedAutoReleaseRows(ch, userID, providerID, membershipRole)
	token := capMint(t, codec, h, ch, userID, providerID, string(membershipRole))

	writer := &productionShapeIdentOnlyWriter{InMemoryTenantIdentityStore: h.ident}
	h.deps.TenantIdent = writer

	out, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: email, Audience: AudienceOrgProvider, AppSlug: "acme",
		Record: testRecordBytes("tkt396-org-provider-role"), InviteToken: token,
	})
	require.NoError(t, err, "capability ident-only enrollment must succeed on the live OrgProvider path")

	require.Len(t, writer.received, 1, "exactly one ident-only ceremony reached the writer")
	gotRole := writer.received[0].Role
	require.NotEmpty(t, string(gotRole), "ceremony role must not be empty")
	require.True(t, gotRole.IsValid(), "ceremony role must be a defined role")
	require.True(t, gotRole.IsProviderSide(), "ceremony role must be provider-side")
	require.Equal(t, membershipRole, gotRole, "ceremony role must be the capability's membership role")

	capFoldCeremony(h, ch, usersByID)
	ident, err := h.ident.LookupIdentityByUserID(h.ctx, ch, userID)
	require.NoError(t, err)
	require.Equal(t, 1, len(usersByID.ids()), "exactly one users row — no second row")
	require.NotContains(t, ident.Roles, RoleConsumer, "ident-only path adds no consumer grant")
	require.Contains(t, ident.Roles, membershipRole, "auto-release provider grant intact")
	require.Equal(t, membershipRole, out.Role, "outcome role is read back from the stored grant")
}
