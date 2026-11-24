// Provider redemption accept (ADR-040 D7 Step 1, TKT-331i):
// AcceptRedemption is the accept endpoint's Core half. The
// redemption token is the credential on this journey — the claim
// proof that the caller holds the mailbox — NOT a Bearer JWT.
// No JWT is required or consulted on this RPC: it joins the
// anonymous tenancy branch (SubmitEvidence /
// GetIntakeRequirements pattern, jwt_tenant_interceptor.go) and
// is deliberately absent from the JWT enforced set, so every
// other authenticated endpoint's JWT rule is unchanged.
//
// The accept proceeds in the ADR's pinned order: hash the
// presented bare token (SHA-256 hex, the hash-at-rest comparison
// value), validate + consume the row inside the attached
// tenant's schema (tenant match is structural — the lookup runs
// on the tenant-scoped handle), and bind the redemption to the
// token row's email_lookup copy. The OPAQUE ceremony (client-side
// authEnrollStart/Finish, wizard order: enroll → accept) is
// what minted the anchor identity; the record it produced
// travels on this call and is validated here (present, bounded)
// so the accept proceeds through the ceremony layering rather
// than accepting a token alone. Every refusal — unknown,
// expired, unbindable, or record-less — is the one generic
// NotFound shape: no caller can distinguish them.
//
// Same-token idempotency (user ruling 2026-11-09): a repeat of
// the SAME bare token after that token's row was consumed
// returns the same already-accepted shape instead of refusing —
// the retry is the same bearer asserting again, so it recalls
// the first outcome without consuming again and without
// creating a second identity. A DIFFERENT token is never
// recalled: it goes through the ordinary validate + consume
// path and refuses with the generic shape unless it is itself a
// fresh, valid row.
package providerjourney

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/csprng/core/internal/coreexit"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// BunRedemptionTokenStore is the production authz.RedemptionTokenStore:
// the tenant-schema provider_redemption_tokens table on a
// tenant-scoped handle (the handle IS the tenancy boundary, exactly
// as in BunVerificationWriter / BunAutoReleaseWriter /
// journey.BunApprovalTokenStore). Explicit column lists, never
// SELECT *. The consume is guarded (consumed_at IS NULL) so the
// single-use claim is atomic at the statement level: a second
// consumer matches zero rows.
type BunRedemptionTokenStore struct{ db *bun.DB }

// NewBunRedemptionTokenStore binds the store to a tenant-scoped
// handle (the caller closes it).
func NewBunRedemptionTokenStore(db *bun.DB) *BunRedemptionTokenStore {
	return &BunRedemptionTokenStore{db: db}
}

// Compile-time conformance: the bun store satisfies the seam.
var _ authz.RedemptionTokenStore = (*BunRedemptionTokenStore)(nil)

const (
	bunRedemptionFindSQL = `
SELECT submission_key, email_lookup, token_hash, expires_at, consumed_at
FROM provider_redemption_tokens
WHERE token_hash = ?
`
	bunRedemptionConsumeSQL = `
UPDATE provider_redemption_tokens
SET consumed_at = ?
WHERE token_hash = ? AND consumed_at IS NULL
`
)

type bunRedemptionRow struct {
	SubmissionKey string     `bun:"submission_key"`
	EmailLookup   string     `bun:"email_lookup"`
	TokenHash     string     `bun:"token_hash"`
	ExpiresAt     time.Time  `bun:"expires_at"`
	ConsumedAt    *time.Time `bun:"consumed_at"`
}

// FindTokenByHash reads the token row named by tokenHash. A miss
// is (nil, nil); the seam's generic refusal owns the shape.
func (s *BunRedemptionTokenStore) FindTokenByHash(ctx context.Context, tokenHash string) (*authz.RedemptionTokenRecord, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("providerjourney: redemption store unavailable")
	}
	var row bunRedemptionRow
	err := s.db.NewRaw(bunRedemptionFindSQL, tokenHash).Scan(ctx, &row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("providerjourney: redemption read token: %w", err)
	}
	return &authz.RedemptionTokenRecord{
		SubmissionKey: row.SubmissionKey,
		EmailLookup:   row.EmailLookup,
		TokenHash:     row.TokenHash,
		ExpiresAt:     row.ExpiresAt,
		ConsumedAt:    row.ConsumedAt,
	}, nil
}

// ConsumeToken sets consumed_at = now on the named row, guarded
// by consumed_at IS NULL. Zero rows affected means a concurrent
// consumer won — an error, which the seam collapses onto the
// generic refusal.
func (s *BunRedemptionTokenStore) ConsumeToken(ctx context.Context, tokenHash string, now time.Time) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("providerjourney: redemption store unavailable")
	}
	res, err := s.db.NewRaw(bunRedemptionConsumeSQL, now, tokenHash).Exec(ctx)
	if err != nil {
		return fmt.Errorf("providerjourney: redemption consume: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil || affected != 1 {
		return fmt.Errorf("providerjourney: redemption consume matched %d rows", affected)
	}
	return nil
}

// SchemaScopedRedemptionTokenStore is the capability single-use path's
// production authz.RedemptionTokenStore. Unlike BunRedemptionTokenStore
// (bound to one already-open handle), it opens a tenant-scoped handle per
// call from the schema Enroll placed on ctx via
// authz.WithCapabilityConsumeSchema. provider_redemption_tokens is a
// TENANT-schema table with unqualified SQL, so the handle's search_path
// IS the tenancy boundary — a platform handle would read the wrong
// schema and fail closed. A missing schema, missing opener or open
// failure is an error (the ceremony declines token authority), never a
// fallback to a shared handle. Both calls reuse BunRedemptionTokenStore's
// SQL verbatim; no statement is duplicated.
type SchemaScopedRedemptionTokenStore struct {
	OpenTenant func(schema string) (*bun.DB, error)
}

var _ authz.RedemptionTokenStore = (*SchemaScopedRedemptionTokenStore)(nil)

// NewSchemaScopedRedemptionTokenStore binds the adapter to a tenant-handle
// opener. A nil opener keeps every consume fail-closed.
func NewSchemaScopedRedemptionTokenStore(openTenant func(schema string) (*bun.DB, error)) *SchemaScopedRedemptionTokenStore {
	return &SchemaScopedRedemptionTokenStore{OpenTenant: openTenant}
}

// scoped opens the tenant handle named by the ctx schema. The caller
// MUST close the returned handle.
func (s *SchemaScopedRedemptionTokenStore) scoped(ctx context.Context) (*BunRedemptionTokenStore, func(), error) {
	if s == nil || s.OpenTenant == nil {
		return nil, nil, fmt.Errorf("providerjourney: capability redemption tenant opener unavailable")
	}
	schema := authz.CapabilityConsumeSchemaFrom(ctx)
	if strings.TrimSpace(schema) == "" {
		return nil, nil, fmt.Errorf("providerjourney: capability redemption tenant schema unavailable")
	}
	handle, err := s.OpenTenant(schema)
	if err != nil || handle == nil {
		return nil, nil, fmt.Errorf("providerjourney: open tenant handle for capability redemption: %v", err)
	}
	return NewBunRedemptionTokenStore(handle), func() { _ = handle.Close() }, nil
}

// FindTokenByHash reads the token row inside the ctx tenant schema.
func (s *SchemaScopedRedemptionTokenStore) FindTokenByHash(ctx context.Context, tokenHash string) (*authz.RedemptionTokenRecord, error) {
	store, closeHandle, err := s.scoped(ctx)
	if err != nil {
		return nil, err
	}
	defer closeHandle()
	return store.FindTokenByHash(ctx, tokenHash)
}

// ConsumeToken marks the row used inside the ctx tenant schema. The
// consumed_at IS NULL guard in BunRedemptionTokenStore keeps the write
// atomic; the two calls each hold their own short-lived tenant handle.
func (s *SchemaScopedRedemptionTokenStore) ConsumeToken(ctx context.Context, tokenHash string, now time.Time) error {
	store, closeHandle, err := s.scoped(ctx)
	if err != nil {
		return err
	}
	defer closeHandle()
	return store.ConsumeToken(ctx, tokenHash, now)
}

// AcceptRedemption consumes one redemption token as the caller's
// credential and proceeds through the ceremony layering the
// record carries. The token check runs first: only an unconsumed,
// unexpired, tenant-matching row binds the redemption to its
// email_lookup — the anchor identity the ceremony minted is
// bound to that copy, never to a caller-supplied email (the
// auto_release deviation note).
func (s *Service) AcceptRedemption(ctx context.Context, req *providerv1.AcceptRedemptionRequest) (*providerv1.AcceptRedemptionResponse, error) {
	// Tenancy first: the anonymous branch attaches the tenant;
	// no attached tenancy is the generic refusal, never an
	// oracle. No JWT is consulted on this RPC (see file doc).
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		coreexit.LogCoreExit("provider.AcceptRedemption", coreexit.ReasonNotFoundConflict, coreexit.CauseInviteMissing, coreexit.StatusNotFound)
		return nil, status.Error(codes.NotFound, "invite not found")
	}
	if _, err := uuid.Parse(tc.TenantID); err != nil {
		return nil, status.Error(codes.NotFound, "invite not found")
	}
	// The record is the ceremony's product: a record-less accept
	// has not gone through the ceremony layering and refuses
	// with the same generic shape.
	record := req.GetRecord()
	if len(record) == 0 || len(record) > authz.MaxOpaqueRecordBytes {
		return nil, status.Error(codes.NotFound, "invite not found")
	}
	// Nil OpenTenant fails closed (UNAVAILABLE), never as a miss:
	// the tenant handle is the tenancy boundary the token
	// lookup runs inside.
	if s.deps.OpenTenant == nil {
		return nil, status.Error(codes.Unavailable, "redemption unavailable")
	}
	handle, err := s.deps.OpenTenant(tc.TenantID)
	if err != nil || handle == nil {
		return nil, status.Error(codes.Unavailable, "redemption unavailable")
	}
	defer func() { _ = handle.Close() }()

	// The bare token is hashed server-side; it is never logged
	// and never persisted. An empty presentation refuses with
	// the generic shape.
	bare := strings.TrimSpace(req.GetRedemptionToken())
	if bare == "" {
		return nil, status.Error(codes.NotFound, "invite not found")
	}
	// TKT-396 Option B: the wizard forwards the capability JWT in this
	// field when a codec is wired; its jti IS sha256(bare token), the
	// key the redemption row was written under. Verify first and use
	// the nonce as the row hash; a verify failure (no codec, a bare
	// token, or a tampered JWT) keeps the byte-identical sha256(bare)
	// fallback, so a tampered JWT names no row and refuses generically.
	sum := sha256.Sum256([]byte(bare))
	tokenHash := hex.EncodeToString(sum[:])
	if s.deps.EnrollmentCapability != nil {
		if cap, err := s.deps.EnrollmentCapability.VerifyCapability(ctx, bare); err == nil {
			tokenHash = cap.Nonce
		}
	}

	// Validate + consume atomically (single-use); the returned
	// row carries the email_lookup the anchor identity binds.
	// Same-token recall: if the seam refused because this exact
	// token's row is already consumed, and the row is still
	// unexpired and bindable, the repeat is the same bearer
	// asserting again — return the already-accepted shape
	// without consuming again. Any other refusal (unknown,
	// expired, unbindable) keeps the generic shape; a different
	// token never recalls this token's outcome.
	store := NewBunRedemptionTokenStore(handle)
	rec, err := authz.RedeemProviderSubmissionRecord(ctx, store, tokenHash)
	if err != nil || rec == nil || rec.EmailLookup == "" {
		if recalled := recallConsumedToken(ctx, store, tokenHash); recalled {
			return &providerv1.AcceptRedemptionResponse{Accepted: true}, nil
		}
		return nil, status.Error(codes.NotFound, "invite not found")
	}
	return &providerv1.AcceptRedemptionResponse{Accepted: true}, nil
}

// recallConsumedToken reports whether tokenHash names a row that
// was already consumed, is still inside its expiry window, and
// carries the email_lookup binding — the same-token repeat case.
// It only reads: the row is never consumed again, so a recall
// cannot double-consume or mint a second identity. Every other
// state (missing row, expired, unbindable, store error) is
// false, and the caller keeps the generic refusal.
func recallConsumedToken(ctx context.Context, store authz.RedemptionTokenStore, tokenHash string) bool {
	rec, err := store.FindTokenByHash(ctx, tokenHash)
	if err != nil || rec == nil {
		return false
	}
	return rec.ConsumedAt != nil && rec.ExpiresAt.After(time.Now()) && rec.EmailLookup != ""
}
