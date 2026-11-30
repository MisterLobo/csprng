package providerjourney

// TKT-396 Option B hotfix fixtures: the capability JWT now travels in the
// single `redemption_token` value the wizard forwards to accept. These
// fixtures pin that AcceptRedemption verifies the JWT and uses its nonce
// (sha256 of the bare token, the row key) rather than hashing the JWT,
// that a same-token replay recalls (TKT-331p), and that a tampered JWT
// refuses generically. All runs are hermetic over the fake SQL driver.

import (
	"context"
	"encoding/base64"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// statusMessage asserts the generic NotFound refusal and returns its text.
func statusMessage(t *testing.T, err error) string {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, codes.NotFound, status.Code(err))
	return status.Convert(err).Message()
}

// acceptMintCapability mints a real signed JWT whose jti is the hash the
// redemption row is keyed by (the same value evidence.go:326 mints).
func acceptMintCapability(t *testing.T, codec authz.CapabilityCodec, tenantID, userID, providerID uuid.UUID, nonce string) string {
	t.Helper()
	token, err := codec.MintCapability(context.Background(), authz.EnrollmentCapability{
		UserID:         userID,
		ProviderID:     providerID,
		MembershipRole: string(AutoReleaseMembershipRole),
		Kind:           authz.CapabilityKindProvider,
		TenantID:       tenantID.String(),
		ExpiresAt:      time.Now().Add(authz.EnrollmentCapabilityTTL).Unix(),
		Nonce:          nonce,
	})
	require.NoError(t, err)
	return token
}

// acceptTamperJWT flips a bit in a definite signature byte. A trailing
// base64url character swap is flaky (~6% of swaps decode to the same
// signature bytes under non-strict RawURLEncoding); decoding, flipping
// a real byte and re-encoding guarantees a different signature (same
// technique as e0d0941 in the authz fixture).
func acceptTamperJWT(t *testing.T, token string) string {
	t.Helper()
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	require.NotEmpty(t, sig)
	sig[0] ^= 0x01
	parts[2] = base64.RawURLEncoding.EncodeToString(sig)
	return strings.Join(parts, ".")
}

// captureAcceptLogs temporarily swaps os.Stderr (the seam emitRedemptionLog
// uses when its test hook is nil) and returns what was written. No t.Parallel:
// os.Stderr is process-global.
func captureAcceptLogs(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	defer func() { os.Stderr = old }()
	fn()
	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	return string(out)
}

// requireHashOnlyRedemptionLogs asserts every redemption log line is the
// unchanged `redemption (ok|refused) link=<sha256 hex>` shape and carries
// neither the raw JWT nor the bare token nor any separate nonce field.
func requireHashOnlyRedemptionLogs(t *testing.T, logs string, secrets ...string) {
	t.Helper()
	seen := 0
	for _, line := range strings.Split(logs, "\n") {
		if !strings.HasPrefix(line, "redemption ") {
			continue
		}
		seen++
		require.Regexp(t, `^redemption (ok|refused) link=[0-9a-f]{64}$`, line)
		require.NotContains(t, line, "nonce=")
		require.NotContains(t, line, "jti=")
		for _, secret := range secrets {
			require.NotContains(t, line, secret, "raw token or JWT must never be logged")
		}
	}
	require.NotZero(t, seen, "a redemption log line was expected")
}

// TestAcceptRedemptionCapabilityJWT — the live regression: the wizard
// forwards the JWT, and the accept must consume the row keyed by
// sha256(bare token) (the JWT's nonce), not sha256(JWT).
func TestAcceptRedemptionCapabilityJWT(t *testing.T) {
	const bare = "bare-redemption-for-capability"
	tenantID, userID, providerID := uuid.New(), uuid.New(), uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, bare, "tag-capability", time.Now().Add(time.Hour), nil)
	codec := authz.NewJWTCapabilityCodec([]byte("tkt396-accept-capability-secret"), nil)
	jwt := acceptMintCapability(t, codec, tenantID, userID, providerID, authz.RedemptionNonce(bare))
	svc := newAcceptSvc(store)
	svc.deps.EnrollmentCapability = codec

	require.Equal(t, authz.RedemptionNonce(bare), hashToken(bare), "jti must be the row hash")
	var resp *providerv1.AcceptRedemptionResponse
	logs := captureAcceptLogs(t, func() {
		var err error
		resp, err = svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
			RedemptionToken: jwt,
			Record:          []byte("opaque-record"),
		})
		require.NoError(t, err)
	})
	require.True(t, resp.GetAccepted())
	row := store.tokens[hashToken(bare)]
	require.NotNil(t, row.consumedAt, "the row keyed by sha256(bare) must be consumed")
	requireHashOnlyRedemptionLogs(t, logs, jwt, bare)
}

// TestAcceptRedemptionCapabilityReplayRecalls — the same valid JWT twice
// recalls the first outcome (TKT-331p); no second consume, no second row.
func TestAcceptRedemptionCapabilityReplayRecalls(t *testing.T) {
	const bare = "bare-redemption-replay-capability"
	tenantID := uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, bare, "tag-capability", time.Now().Add(time.Hour), nil)
	codec := authz.NewJWTCapabilityCodec([]byte("tkt396-accept-replay-secret"), nil)
	jwt := acceptMintCapability(t, codec, tenantID, uuid.New(), uuid.New(), authz.RedemptionNonce(bare))
	svc := newAcceptSvc(store)
	svc.deps.EnrollmentCapability = codec

	req := &providerv1.AcceptRedemptionRequest{RedemptionToken: jwt, Record: []byte("opaque-record")}
	first, err := svc.AcceptRedemption(acceptCtx(tenantID), req)
	require.NoError(t, err)
	require.True(t, first.GetAccepted())
	consumedAt := store.tokens[hashToken(bare)].consumedAt
	require.NotNil(t, consumedAt)

	var replay *providerv1.AcceptRedemptionResponse
	logs := captureAcceptLogs(t, func() {
		replay, err = svc.AcceptRedemption(acceptCtx(tenantID), req)
		require.NoError(t, err)
	})
	require.True(t, replay.GetAccepted(), "same-capability replay must recall Accepted:true")
	require.Equal(t, *consumedAt, *store.tokens[hashToken(bare)].consumedAt, "recall must not re-consume")
	require.Len(t, store.tokens, 1, "recall must not create a second row")
	requireHashOnlyRedemptionLogs(t, logs, jwt, bare)
}

// TestAcceptRedemptionCapabilityTamperedRefused — a deterministic bit flip
// makes VerifyCapability fail; the fallback sha256(JWT) names no row, so the
// refusal is the same generic NotFound and nothing is consumed.
func TestAcceptRedemptionCapabilityTamperedRefused(t *testing.T) {
	const bare = "bare-redemption-tampered-capability"
	tenantID := uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, bare, "tag-capability", time.Now().Add(time.Hour), nil)
	codec := authz.NewJWTCapabilityCodec([]byte("tkt396-accept-tamper-secret"), nil)
	jwt := acceptMintCapability(t, codec, tenantID, uuid.New(), uuid.New(), authz.RedemptionNonce(bare))
	tampered := acceptTamperJWT(t, jwt)
	svc := newAcceptSvc(store)
	svc.deps.EnrollmentCapability = codec

	logs := captureAcceptLogs(t, func() {
		_, err := svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
			RedemptionToken: tampered,
			Record:          []byte("opaque-record"),
		})
		require.Equal(t, "invite not found", statusMessage(t, err))
	})
	require.Nil(t, store.tokens[hashToken(bare)].consumedAt, "a tampered token must not consume the row")
	requireHashOnlyRedemptionLogs(t, logs, jwt, tampered, bare)
}

// TestAcceptRedemptionBareTokenNoCodecUnchanged — with no codec wired the
// handler is byte-identical: a bare token still consumes its hashed row.
func TestAcceptRedemptionBareTokenNoCodecUnchanged(t *testing.T) {
	const bare = "bare-redemption-no-codec"
	tenantID := uuid.New()
	store := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(store, bare, "tag-legacy", time.Now().Add(time.Hour), nil)
	svc := newAcceptSvc(store)
	require.Nil(t, svc.deps.EnrollmentCapability)

	resp, err := svc.AcceptRedemption(acceptCtx(tenantID), &providerv1.AcceptRedemptionRequest{
		RedemptionToken: bare,
		Record:          []byte("opaque-record"),
	})
	require.NoError(t, err)
	require.True(t, resp.GetAccepted())
	require.NotNil(t, store.tokens[hashToken(bare)].consumedAt)
}
