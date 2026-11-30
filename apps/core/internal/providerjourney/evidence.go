// Package providerjourney — SubmitEvidence handler (TKT-293d,
// re-modelled by ADR-040 D1/D2/D3/D6 and TKT-331b).
//
// SubmitEvidence serves the anonymous provider-journey intake
// (POST /providers/join/evidence, Core half): no bearer, no
// service identity, no provider-role gate. Tenancy comes from
// the anonymous TenantContext the JWT-claims interceptor attaches
// from the gateway-set x-tenant-slug metadata key (resolved
// in-process by the interceptor, TKT-332). The caller's
// evidence bundle is validated against the 103d-resolved
// RequirementSet the policy engine resolves for that tenancy and
// then discarded — evidence values are never written to any
// column. The only persistence is one pending-review record
// (models.ProviderEvidenceSubmission, TKT-331a) in the tenant's
// keyed by submission_key for the D6 idempotent
// return. On an EMPTY resolved set (unregulated verticals) the
// record is consumed inline by the automatic release
// (auto_release.go: membership verified + provider active +
// pending hard-deleted, one transaction) — the only path that
// mints rows here, and only because no evidence exists to
// review. Absence of any row is the expected pre-release state,
// never an oracle (D6).
package providerjourney

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"github.com/csprng/core/internal/coreexit"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/policy"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

var (
	// ErrVerificationNotInTenant is the generic miss: no membership
	// row for the subject in the caller's tenancy. It never reveals
	// which half (tenancy vs row) failed. Retained for the
	// Verification seam's other consumers; SubmitEvidence itself no
	// longer reads a membership row (ADR-040 D6).
	ErrVerificationNotInTenant = errors.New("providerjourney: verification not in tenant")
	// ErrVerificationStoreUnavailable is the downstream-store-down
	// signal: the tenant store could not be reached.
	ErrVerificationStoreUnavailable = errors.New("providerjourney: verification store unavailable")
)

// tenantSpoofMetadataKeys are the metadata keys that declare a
// tenant other than the gateway-set x-tenant-slug (TKT-332: the
// slug is the legitimate tenancy carrier for SubmitEvidence).
// gRPC metadata keys are lowercased by the transport, so tenantId
// arrives as tenantid.
var tenantSpoofMetadataKeys = []string{
	"tenant_id", "tenantid", "tenant-slug", "tenant_slug",
}

// tenantSpoofEvidenceKeys are the evidence-map keys that name a
// tenant. validateEvidence would reject them as unknown keys
// anyway, but the pinned behavior is refusal as caller-spoofing
// (INVALID_ARGUMENT with the spoof message), checked first so
// the two are never conflated.
var tenantSpoofEvidenceKeys = []string{
	"tenant_id", "tenantId", "tenant_slug", "tenantSlug",
}

// detectTenantSpoof reports whether the request attempts to
// declare tenancy on any surface Core can observe. It is a pure
// check over the incoming metadata and the evidence map: no
// store, no tenancy read, no writes.
func detectTenantSpoof(ctx context.Context, req *providerv1.SubmitEvidenceRequest) bool {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		for _, key := range tenantSpoofMetadataKeys {
			if len(md.Get(key)) > 0 {
				return true
			}
		}
	}
	for key := range req.GetEvidence() {
		for _, spoof := range tenantSpoofEvidenceKeys {
			if key == spoof {
				return true
			}
		}
	}
	return false
}

// SubmitEvidence validates the evidence bundle and creates (or
// idempotently returns) the pending-review record. Status
// mapping (ticket §4, as re-modelled by ADR-040): OK + the
// pending record's id on success (the proto field is
// submission_id, renamed from membership_id in TKT-331c); NOT_FOUND
// "not found" — the generic miss, byte-identical for absent and
// unresolvable tenancy — when the interceptor attached no
// tenancy; INVALID_ARGUMENT for an invalid bundle or a
// tenant-spoof attempt; UNAVAILABLE for a nil dep or a down
// store; INTERNAL otherwise. There is no NOT_FOUND for a missing
// membership row (D6): this caller has none and needs none.
func (s *Service) SubmitEvidence(ctx context.Context, req *providerv1.SubmitEvidenceRequest) (*providerv1.SubmitEvidenceResponse, error) {
	// Tenancy first: no attached anonymous tenancy is the generic
	// NOT_FOUND miss, never an oracle. The attached tenant id
	// must also be resolvable (a UUID — what the gateway's
	// GetTenant resolution produces); an unresolvable value
	// fails closed identically.
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		coreexit.LogCoreExit("provider.SubmitEvidence", coreexit.ReasonIdentityResolveFailed, coreexit.CauseTenantResolveFailed, coreexit.StatusNotFound)
		return nil, status.Error(codes.NotFound, "not found")
	}
	if _, err := uuid.Parse(tc.TenantID); err != nil {
		return nil, status.Error(codes.NotFound, "not found")
	}
	// Caller-spoof refusal (D2 guardrail 1): any request field,
	// header, body member or URL segment declaring a tenant is
	// refused INVALID_ARGUMENT — never silently ignored.
	if detectTenantSpoof(ctx, req) {
		return nil, status.Error(codes.InvalidArgument, "tenant cannot be declared by the caller")
	}
	// Nil deps fail closed (UNAVAILABLE), never as a miss.
	// Verification is intentionally not required here: the
	// pending-record write goes through OpenTenant, and the
	// membership-row seam it backs is not read on this leg (D6).
	// The field stays wired (AC8 pins the production literal).
	// The industry reader is required for tenant-vertical
	// resolution (TKT-331k follow-up): without it the vertical
	// cannot be resolved fail-closed.
	if s.deps.Engine == nil || s.deps.OpenTenant == nil || s.deps.TenantIndustry == nil {
		return nil, status.Error(codes.Unavailable, "evidence intake unavailable")
	}

	// Resolve the requirement list from the attached tenancy
	// before any evidence validation: the vertical is the
	// tenant row's declared vertical (authz.ResolveVerticalForTenancy
	// + tenancy-bound Engine.Resolve, TKT-331k GET pattern), never
	// the platform default. No applicant-declared vertical or
	// industry is ever read. The landed Resolve's bool is the
	// override HIT signal (precedence.go resolveLocked): false still
	// carries a fully resolved set (selected/default/catalogue), so
	// the set is consumed either way. An unresolvable tenancy is the
	// generic NOT_FOUND miss, byte-identical to the no-tenancy case.
	// An empty resolved set (tutoring / ListNone) means NO evidence
	// is required: validateEvidence is skipped and the submission
	// proceeds on email alone. A non-empty set still validates the
	// bundle strictly.
	tenantID, _ := uuid.Parse(tc.TenantID)
	_, set, err := authz.ResolveVerticalForTenancy(tenantID, s.deps.Engine, s.deps.TenantIndustry)
	if err != nil {
		return nil, status.Error(codes.NotFound, "not found")
	}
	if len(set.Requirements) > 0 {
		if err := validateEvidence(req.GetEvidence(), set.Requirements); err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
	}
	// Automatic release (policy.ReleaseDecision: attached +
	// EMPTY set → released, no human review). The attached
	// branch is taken because tenancy resolved above; the
	// decision is the empty-list trigger, not a re-derivation
	// of it. A nil AutoRelease writer fails the empty-set path
	// closed here — BEFORE the pending insert — so an unwired
	// release can never mint a lingering pending_review row.
	released, _ := policy.ReleaseDecision(policy.ReleaseInput{Attached: true, Requirements: set})
	if released && s.deps.AutoRelease == nil {
		return nil, status.Error(codes.Unavailable, "evidence intake unavailable")
	}

	// Open the tenant-scoped handle for the attached tenancy; it
	// is closed after the call and is the only handle the pending
	// writer ever sees. The tenant schema is the isolation: the
	// pending record carries no tenancy column of its own.
	handle, err := s.deps.OpenTenant(tc.TenantID)
	if err != nil || handle == nil {
		return nil, status.Error(codes.Unavailable, "verification store unavailable")
	}
	defer func() { _ = handle.Close() }()

	// The submission key is the caller's x-idempotency-key when
	// supplied, else a fresh unguessable key minted here — a
	// submission without a caller key always mints a new row
	// (D6). The key is a dedup key, not a read credential.
	submissionKey := firstMetadataValueForEvidence(ctx, "x-idempotency-key")
	keyless := submissionKey == ""
	if keyless {
		submissionKey = uuid.NewString()
	}

	// D6 duplicate rule: a keyed re-submission returns the
	// existing record's id with a byte-identical success shape —
	// never a conflict, never an error naming the first
	// submission's existence.
	if !keyless {
		if existing, found, findErr := findPendingSubmission(ctx, handle, submissionKey); findErr != nil {
			return nil, status.Error(codes.Unavailable, "verification store unavailable")
		} else if found {
			return &providerv1.SubmitEvidenceResponse{SubmissionId: existing}, nil
		}
		// Released-outcome dedup (user ruling: repeat submissions
		// are idempotent, never 503): the auto-release hard-deletes
		// the pending row, so a keyed repeat AFTER a release finds
		// no pending row — but the approval-send token row for the
		// same submission_key survives as the recorded releasing
		// outcome. A hit returns that outcome (the key's
		// deterministic submission id, empty token) WITHOUT
		// re-entering seal, approval-send, or release: no second
		// insert, no second mint, no token rotation, and no
		// UNAVAILABLE from a re-run send/release leg. A miss is a
		// genuinely new key and proceeds below. Gated on the
		// released branch: token rows are minted only on that
		// path, so a non-empty set never consults this lookup.
		if released {
			if found, findErr := findReleasedSubmission(ctx, handle, submissionKey); findErr != nil {
				return nil, status.Error(codes.Unavailable, "verification store unavailable")
			} else if found {
				return &providerv1.SubmitEvidenceResponse{SubmissionId: deriveKeyedSubmissionID(submissionKey).String()}, nil
			}
		}
	}

	// Seal the email AFTER the duplicate early-return (AC9): a
	// duplicate returns above and seals zero times. Normalize,
	// then the explicit empty check (ValidateEmail reports empty
	// as "invalid", so the required message needs its own gate),
	// then the landed validator. Plaintext lives only in the
	// local normalized variable and is never logged or stored.
	normalized := authz.NormalizeEmail(req.GetEmail())
	if normalized == "" {
		return nil, status.Error(codes.InvalidArgument, "email is required")
	}
	if err := journey.ValidateEmail(normalized); err != nil {
		return nil, status.Error(codes.InvalidArgument, "email is invalid")
	}
	if s.deps.SealEmail == nil {
		return nil, status.Error(codes.Unavailable, "evidence intake unavailable")
	}
	tag, ciphertext, err := s.deps.SealEmail(ctx, normalized)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "verification store unavailable")
	}

	requirementSetKey := string(set.ListKey)
	if requirementSetKey == "" {
		requirementSetKey = string(policy.ListKeyForVertical(set.Vertical))
	}
	record := &models.ProviderEvidenceSubmission{
		ID:                keyedSubmissionID(keyless, submissionKey),
		SubmissionKey:     submissionKey,
		EmailLookup:       &tag,
		EncryptedEmail:    []byte(ciphertext),
		RequirementSetKey: requirementSetKey,
		Status:            "pending_review",
	}
	if err := insertPendingSubmission(ctx, handle, record); err != nil {
		// A racing same-key insert means the existing row won:
		// resolve to it idempotently rather than erroring (the
		// error would name the first submission's existence).
		if !keyless {
			if existing, found, findErr := findPendingSubmission(ctx, handle, submissionKey); findErr == nil && found {
				return &providerv1.SubmitEvidenceResponse{SubmissionId: existing}, nil
			}
		}
		return nil, status.Error(codes.Unavailable, "verification store unavailable")
	}
	// Empty-set automatic release (user ruling, TKT-331 parent):
	// the just-inserted pending record is consumed inline —
	// approval-send first (ADR-040 D7 Step 2 order: the send
	// reads the pending_review row the release deletes), then
	// the single-transaction release (membership verified +
	// provider active + pending hard-deleted). A send or
	// release failure fails closed: the pending row survives
	// (release rolls back / send never ran the release), so the
	// submission stays reviewable, never half-released. The
	// response id is the consumed record's id — byte-identical
	// shape to the pending path (D6).
	//
	// The minted redemption token rides the SAME response on
	// this path (user ruling): the send-before-release order
	// means the bare token — committed to the store as a hash
	// only — is carried in this call's scope only, never
	// persisted or logged, and handed to the caller for the
	// link page (?token=) in this session. A nil hook (tests
	// that never wire it) leaves the field empty.
	redemptionToken := ""
	// TKT-396: only mint a Go provider id when a capability codec is
	// wired, so the exact id can be carried in the signed token and the
	// no-codec path stays byte-identical (SQL gen_random_uuid).
	var capabilityProviderID uuid.UUID
	if released && s.deps.EnrollmentCapability != nil {
		capabilityProviderID = uuid.New()
	}
	if released {
		if s.deps.SendApprovalLink != nil {
			tok, err := s.deps.SendApprovalLink(ctx, submissionKey)
			if err != nil {
				return nil, status.Error(codes.Unavailable, "verification store unavailable")
			}
			redemptionToken = tok
		}
		if err := s.deps.AutoRelease.AutoRelease(ctx, handle, AutoReleaseInput{
			TenantID:          tc.TenantID,
			SubmissionKey:     submissionKey,
			RequirementSetKey: requirementSetKey,
			EmailLookup:       tag,
			ProviderID:        capabilityProviderID,
		}); err != nil {
			return nil, status.Error(codes.Unavailable, "verification store unavailable")
		}
		// TKT-396 signed-capability mint: carry the capability JWT in
		// the SAME response. The existing `redemption_token` field is
		// reused as the carrier (no proto/gateway change): when a codec
		// is wired the field holds the signed capability, whose jti is
		// SHA-256(bare redemption token) so single-use binds to the
		// existing provider_redemption_tokens.consumed_at marker. With
		// no codec wired the field stays byte-identical (bare token) —
		// existing callers and fixtures are unchanged. No token, nonce
		// or key is logged, and no new row is persisted.
		if s.deps.EnrollmentCapability != nil {
			userID := DeriveAutoReleaseUserID(tc.TenantID, tag)
			nonce := authz.RedemptionNonce(redemptionToken)
			if redemptionToken == "" {
				nonce = uuid.NewString()
			}
			cap, mintErr := s.deps.EnrollmentCapability.MintCapability(ctx, authz.EnrollmentCapability{
				UserID:         userID,
				ProviderID:     capabilityProviderID,
				MembershipRole: string(AutoReleaseMembershipRole),
				Kind:           authz.CapabilityKindProvider,
				TenantID:       tc.TenantID,
				ExpiresAt:      time.Now().Add(authz.EnrollmentCapabilityTTL).Unix(),
				Nonce:          nonce,
			})
			if mintErr != nil {
				return nil, status.Error(codes.Unavailable, "verification store unavailable")
			}
			redemptionToken = cap
		}
	}
	return &providerv1.SubmitEvidenceResponse{SubmissionId: record.ID.String(), RedemptionToken: redemptionToken}, nil
}

// firstMetadataValueForEvidence returns the first non-empty
// incoming-metadata value for key, or "".
func firstMetadataValueForEvidence(ctx context.Context, key string) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	for _, v := range md.Get(key) {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// deriveKeyedSubmissionID is the deterministic submission id for
// a keyed submission: SHA-256 over a domain-separated key prefix,
// first 16 bytes as the UUID (the DeriveAutoReleaseUserID shape).
// Determinism is what makes the released-outcome dedup above
// byte-identical after the pending row is hard-deleted: the first
// response and every repeat recompute the same id from the same
// key alone, with no stored id left to read. Keyless submissions
// never use it (keyedSubmissionID mints a fresh id per call, D6).
func deriveKeyedSubmissionID(submissionKey string) uuid.UUID {
	sum := sha256.Sum256([]byte("providerjourney/submission\x00" + submissionKey))
	id, _ := uuid.FromBytes(sum[:16])
	return id
}

// keyedSubmissionID selects the record id: deterministic for a
// caller-keyed submission, fresh per keyless submission.
func keyedSubmissionID(keyless bool, submissionKey string) uuid.UUID {
	if keyless {
		return uuid.New()
	}
	return deriveKeyedSubmissionID(submissionKey)
}

// findReleasedSubmission reports whether submissionKey already
// completed the auto-release path: the approval-send token row
// (provider_redemption_tokens, TKT-331e) minted for the key is
// the surviving recorded outcome after the release hard-deleted
// the pending row. Read-only, explicit column list, never
// SELECT *. A miss is the expected pre-release state for a new
// key — not an error and not an oracle.
func findReleasedSubmission(ctx context.Context, handle *bun.DB, submissionKey string) (bool, error) {
	var row models.ProviderRedemptionToken
	err := handle.NewSelect().
		Model(&row).
		Column("submission_key").
		Where("submission_key = ?", submissionKey).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// findPendingSubmission resolves a submission_key to the
// existing pending record's id in the tenant handle. found=false
// with no error is the expected pre-submission state (D6) — a
// key that names nothing yet is not an error and not an oracle.
// Explicit column list, never SELECT *.
func findPendingSubmission(ctx context.Context, handle *bun.DB, submissionKey string) (string, bool, error) {
	var row models.ProviderEvidenceSubmission
	err := handle.NewSelect().
		Model(&row).
		Column("id", "submission_key", "requirement_set_key", "status").
		Where("submission_key = ?", submissionKey).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return row.ID.String(), true, nil
}

// insertPendingSubmission writes one pending_review record in
// the tenant handle. Evidence values are never part of the
// record (there is no such column); the record carries the
// submission key, the requirement-set key the bundle was
// validated against, and the pending_review status only.
// Explicit column list, never SELECT *.
func insertPendingSubmission(ctx context.Context, handle *bun.DB, record *models.ProviderEvidenceSubmission) error {
	_, err := handle.NewInsert().
		Model(record).
		Column("id", "submission_key", "requirement_set_key", "status", "email_lookup", "encrypted_email").
		Exec(ctx)
	return err
}

// validateEvidence rejects unknown keys, missing required keys, and
// empty values. The bundle is validated and then discarded — nothing
// here is stored.
func validateEvidence(evidence map[string]string, requirements []policy.EvidenceRequirement) error {
	required := make(map[string]struct{}, len(requirements))
	for _, r := range requirements {
		required[r.Key] = struct{}{}
	}
	for key, value := range evidence {
		if _, ok := required[key]; !ok {
			return errors.New("unknown evidence key")
		}
		if value == "" {
			return errors.New("empty evidence value")
		}
	}
	for key := range required {
		if _, ok := evidence[key]; !ok {
			return errors.New("missing required evidence key")
		}
	}
	return nil
}
