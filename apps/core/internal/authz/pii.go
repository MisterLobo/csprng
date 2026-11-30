package authz

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// PII-at-rest read switch + blind-index seams (TKT-127 phase 3/4).
//
// Rollout position: enrollment dual-writes blind-index tags
// alongside plaintext (phase 3; plaintext remains the source of
// truth, rollback = stop dual-writing). The read switch
// (phase 4) moves GetRecord/login resolution onto the tags; the
// operator flips it with the environment — no redeploy — and
// reverts the same way. Plaintext cleanup (phase 5) is a
// separate, destructive migration with its own gates and is NOT
// part of this slice.
//
// Capability design (deliberate): the switched-path storage
// methods are NARROW optional interfaces (UserLookupWriter,
// BlindIndexUserResolver, UserIDRecordStore), NOT widenings of
// OpaqueRecordStore / MembershipRepository / UserDirectory.
// Rationale: widening would break every out-of-package test
// double that implements those interfaces explicitly
// (failingRecordStore, failOnceRecordStore), while embedding
// doubles keep working either way. A store that lacks a switched
// capability fails the switched read LOUD (Unavailable), never
// silently falling back to plaintext — the flag declares
// "reads must not touch plaintext", so a missing capability is
// misconfiguration, not a fallback trigger.

// PIIReadSwitchEnv is the phase-4 cutover flag. Exact "1"
// enables the blind-index read path; unset, absent, or any other
// value (including "true") keeps the legacy plaintext path.
// Default OFF. Strictness is deliberate: the cutover must be an
// explicit operator act, never an accident of truthy parsing.
const PIIReadSwitchEnv = "CSPRNG_PII_READ_SWITCH"

// PIIReadSwitchOn reports whether the blind-index read path is
// enabled. Read per call (not cached) so tests and operators can
// flip it without a restart.
func PIIReadSwitchOn() bool {
	return os.Getenv(PIIReadSwitchEnv) == "1"
}

// BlindIndexer computes HMAC blind-index tags via OpenBao
// Transit. The pepper never leaves Transit: the server sends the
// folded email and receives the tag; application code holds zero
// key material (TKT-127 Decision log). Production impl is
// *openbao.BlindIndexService (wired in server/enrollment_wiring.go
// to keep authz dependency-free of the Transit SDK); tests use a
// stub. The input MUST already be folded with NormalizeEmail —
// the same fold the backfill CLI uses — so enrollment tags,
// backfill tags, and login tags agree byte-for-byte.
type BlindIndexer interface {
	// BlindIndexEmailLookup returns HMAC-SHA256(email) for the
	// public.users / public.invitations email_lookup columns.
	BlindIndexEmailLookup(ctx context.Context, email string) (string, error)
}

// UserLookupWriter persists the blind-index tag onto an existing
// users row. Implemented by the enrollment user directories
// (InMemory + Bun). Separate from UserDirectory.GetOrCreateUser
// on purpose: creation stays plaintext-atomic (source of truth),
// the tag follows as an idempotent fill — a crash between the
// two heals on retry (existing row → tag fill) or via the
// idempotent backfill CLI.
type UserLookupWriter interface {
	// SetEmailLookup stores tag on the users row for userID.
	// Idempotent: rewriting the same tag is a no-op success.
	SetEmailLookup(ctx context.Context, userID uuid.UUID, tag string) error
}

// EmailEncryptor computes L3 AES-GCM ciphertext from a normalized
// email via the separate `pii-email` Transit key. The encrypt key
// is never shared with the HMAC blind-index key (separate rotation,
// audit, and access policies).
type EmailEncryptor interface {
	EncryptEmail(ctx context.Context, email string) (string, error)
}

// EncryptedEmailWriter writes the AES-GCM ciphertext onto the users row.
// Separate from UserLookupWriter so the encryption boundary stays
// explicit (SMTP-boundary-only decrypt; never cached in plaintext).
type EncryptedEmailWriter interface {
	SetEncryptedEmail(ctx context.Context, userID uuid.UUID, ciphertext string) error
}

// BlindIndexUserResolver resolves a blind-index tag to the
// platform user UUID WITHOUT touching plaintext email. It is the
// switched-path counterpart of LookupUserIDByEmail: the tag was
// computed server-side via Transit, so no email crosses this
// boundary. Returns ErrUserNotFound on miss (callers collapse it
// onto the dummy path — no tag oracle); any other error is a
// storage failure (fail-closed).
type BlindIndexUserResolver interface {
	LookupUserIDByBlindIndex(ctx context.Context, tag string) (uuid.UUID, error)
}

// UserIDRecordStore serves OPERATOR verifier records by the TKT-127
// user_id FK instead of by sub. Operator scope (TKT-141 S3b demotion): `public.opaque_records` serves operator/B1 verifiers only; C-side reads `tenant_{id}.ident`.
// Returns every row bound to uid
// (one user may hold records in several scopes — consumer plus
// independent); the resolve gate picks the tenant-matching one.
// Empty slice on miss (callers take the dummy path); any error
// is a storage failure (fail-closed, never "unknown user").
//
// SCOPE: the C-side/B2 arm that consumed these rows is RETIRED (the
// non-B1 serve below is deleted) — the remaining consumer is the B1
// operator arm, which serves the tenant-less row only.
type UserIDRecordStore interface {
	GetRecordsByUserID(ctx context.Context, uid uuid.UUID) ([]OpaqueRecord, error)
}

// ResolveRecordBlindIndex resolves sub→tenant→record through the
// blind index (phase-4 read path):
//
//  1. Shape-check sub (empty/overlong → ErrInvalidSub — the shape
//     is public, no oracle).
//  2. Non-email subs (no "@": UUID/B1 identities) delegate to the
//     legacy ResolveRecord byte-for-byte. They carry no PII, have
//     no email_lookup row, and the ticket scopes the blind index
//     to the email-identity space — B1 login must keep working
//     under the switch.
//  3. tag = indexer.HMAC(NormalizeEmail(sub)). HMAC failure →
//     ErrRecordStoreUnavailable (fail-closed: an HMAC outage must
//     never masquerade as "unknown user").
//  4. uid = repo.LookupUserIDByBlindIndex(tag). Miss → dummy
//     found=false (indistinguishable from unknown); corrupt
//     (ambiguous) or storage error → Unavailable.
//  5. rows = store.GetRecordsByUserID(uid). Miss → dummy;
//     error → Unavailable.
//  6. Tenancy derives from uid directly (the same deterministic
//     deriveTenancyForUID the legacy path uses post-resolution —
//     one tenant pick, B1 check included), and the tenant gate is
//     the DEMOTED one (TKT-141 S3b): B1 serves the tenant-less row;
//     non-B1 is never served from this table (the C-side/B2 arm is
//     retired — C-side reads `tenant_{id}.ident`), so a tenant-bound
//     row fails closed to found=false even on a tenant match.
//
// found=true iff the tag resolves AND tenancy resolves AND the
// gate passes — which, post-demotion, only a B1 subject can satisfy
// on this path. Timing discipline mirrors legacy: the miss path
// runs the same constant-time dummy compare over DummyRecordLen
// bytes.
//
// A nil indexer, a repo without BlindIndexUserResolver, or a
// store without UserIDRecordStore fails closed Unavailable
// (loud): the switch declares reads must not touch plaintext,
// so a missing capability is misconfiguration, never a reason
// to fall back.
func ResolveRecordBlindIndex(ctx context.Context, sub string, indexer BlindIndexer, store OpaqueRecordStore, repo MembershipRepository) (*RecordResolution, error) {
	start := time.Now()
	if sub == "" || len(sub) > MaxSubLen {
		return nil, ErrInvalidSub
	}
	if store == nil || repo == nil || indexer == nil {
		return nil, ErrRecordStoreUnavailable
	}
	if !strings.Contains(sub, "@") {
		// UUID/B1 identity space: no PII, no blind index — the
		// legacy path owns these subs (byte-identical under the
		// switch, pinned by test).
		return ResolveRecord(ctx, sub, store, repo)
	}

	tag, err := indexer.BlindIndexEmailLookup(ctx, NormalizeEmail(sub))
	if err != nil {
		return nil, fmt.Errorf("%w: blind index hmac: %v", ErrRecordStoreUnavailable, err)
	}
	if tag == "" {
		return nil, fmt.Errorf("%w: blind index returned empty tag", ErrRecordStoreUnavailable)
	}

	tagRepo, ok := repo.(BlindIndexUserResolver)
	if !ok {
		return nil, fmt.Errorf("%w: membership repo lacks blind-index lookup", ErrRecordStoreUnavailable)
	}
	uid, err := tagRepo.LookupUserIDByBlindIndex(ctx, tag)
	switch {
	case err == nil:
		// Resolved — continue below.
	case errors.Is(err, ErrUserNotFound):
		return blindIndexDummy(start), nil
	default:
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, err)
	}

	userStore, ok := store.(UserIDRecordStore)
	if !ok {
		return nil, fmt.Errorf("%w: record store lacks user_id lookup", ErrRecordStoreUnavailable)
	}
	rows, err := userStore.GetRecordsByUserID(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, err)
	}

	tenantID, roles, tenErr := deriveTenancyForUID(ctx, uid, repo)
	tenOK := false
	switch {
	case tenErr == nil:
		tenOK = true
	case errors.Is(tenErr, ErrNoTenancy):
		// No tenancy — dummy path below.
	case errors.Is(tenErr, ErrTenancyUnavailable):
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, tenErr)
	default:
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, tenErr)
	}

	isB1 := tenOK && tenantID == "" && IsB1TenancyReason(roles)

	var (
		found  bool
		tenant string
		served []byte
	)
	if tenOK {
		for _, rec := range rows {
			if isB1 {
				// B1 serves the tenant-less row (B1 records are
				// tenant-less by design; a B1 identity's servable
				// record is its nil-tenant row — never a guess
				// across tenant-bound rows).
				if rec.TenantID != nil {
					continue
				}
				found = true
				served = rec.Record
				break
			}
			// DEMOTED (TKT-141 S3b, rulings 1–2): the C-side/B2 arm
			// is RETIRED — deleted, not left unreachable. A non-B1
			// subject is never served from this table, even for a
			// tenant-matched row: `public.opaque_records` serves
			// operator/B1 verifiers only; C-side reads
			// `tenant_{id}.ident` (ResolveRecord's channel branch).
			// Falling through serves the dummy path below.
		}
	}

	if !found {
		return blindIndexDummy(start), nil
	}
	return &RecordResolution{
		Record:  append([]byte(nil), served...),
		Tenant:  tenant,
		IsB1:    isB1,
		Found:   true,
		Outcome: RecordFound,
		Elapsed: time.Since(start),
	}, nil
}

// blindIndexDummy is the indistinguishable miss shape for the
// switched path: found=false with the same constant-time cost
// discipline as the legacy dummy path (compare-against-itself
// over DummyRecordLen bytes — cost, not a decision).
func blindIndexDummy(start time.Time) *RecordResolution {
	dummy := make([]byte, DummyRecordLen)
	for i := range dummy {
		dummy[i] = byte(i * 31)
	}
	if subtle.ConstantTimeCompare(dummy, dummy) != 1 {
		return &RecordResolution{Outcome: RecordNotFound, Elapsed: time.Since(start)}
	}
	return &RecordResolution{Outcome: RecordNotFound, Elapsed: time.Since(start)}
}

// matchPendingInviteEmail reports whether a pending-admin invite
// row's bound email matches the presented ceremony email (TKT-318).
//
// The comparison rule, shared by the Bun store and the InMemory
// mirror so the two can never drift:
//
//   - Tag present (rowTag != ""): the blind index is authoritative.
//     The tag for NormalizeEmail(boundEmail) is derived through
//     idx and compared constant-time against rowTag. A nil indexer,
//     an indexer error, an empty computed tag, or a mismatch all
//     report no-match — the caller collapses every no-match onto
//     ErrInvitationNotFound, so "no row" and "tag mismatch" are
//     indistinguishable (no oracle). The plaintext column is never
//     consulted on this branch: CLI-issued rows carry email=""
//     (sealed encrypted_email carries the address), so a plaintext
//     compare could only ever miss.
//   - Tag absent (rowTag == ""): the legacy EqualFold fallback
//     applies. Tag-less rows are a designed reachable shape — the
//     provisioning door writes the tag only when the caller sets it
//     and no backfill covers pending_admin_invites (TKT-318
//     Decision log, backfill check) — so they keep their accept
//     path. A CLI-shaped tag-less row (email="") still misses here,
//     and the sealer is never invoked on this branch.
func matchPendingInviteEmail(ctx context.Context, idx BlindIndexer, rowEmail, rowTag, boundEmail string) bool {
	if rowTag != "" {
		if idx == nil {
			return false
		}
		tag, err := idx.BlindIndexEmailLookup(ctx, NormalizeEmail(boundEmail))
		if err != nil || tag == "" {
			return false
		}
		return subtle.ConstantTimeCompare([]byte(tag), []byte(rowTag)) == 1
	}
	return strings.EqualFold(strings.TrimSpace(rowEmail), boundEmail)
}
