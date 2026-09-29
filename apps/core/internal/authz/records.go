package authz

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// OPAQUE verifier-record domain (TKT-070 A-narrow: Signal computes,
// Core stores).
//
// Core holds the enrollment records; Signal fetches them over the
// narrow `OpaqueRecordService.GetRecord` RPC (sub-only in,
// found-never-NOT_FOUND) and runs the PAKE against the WASM
// client. Tenancy is resolved server-side at resolve time via the
// membership repository (Repair R3) — never from a caller-presented
// tenant, because the request carries none.
//
// The record bytes are opaque to Core: stored + served, never
// interpreted (no PAKE parsing, no logging, no field ever read).

// MaxSubLen mirrors Signal's MAX_SUB_LEN (apps/signal/src/auth/
// opaque.rs): the stable opaque identifier is 1–256 bytes. The
// bound is enforced at the resolve boundary (fail-fast
// ErrInvalidSub) and at the SQL layer (opaque_records_sub_len_chk)
// so the two shapes agree.
const MaxSubLen = 256

// DummyRecordLen is the size of the synthetic record the
// unknown-sub path compares in constant time so its cost tracks
// the serve path (no oracle by timing). Spike-interim
// storage-shape guess (real records are sub-KiB); production
// sizing is a follow-up measurement (see TKT-070 Decision log).
const DummyRecordLen = 512

// Record errors. The resolve layer maps every one onto either
// found=false (indistinguishable from unknown-sub) or a generic
// transport denial — a probe can never learn which branch fired.
var (
	// ErrInvalidSub is returned when the presented sub violates
	// the shape contract (empty or overlong). It is the ONLY
	// resolve error that surfaces as a client bug
	// (InvalidArgument): the shape is public knowledge, so
	// rejecting it leaks nothing about user existence. The
	// handler maps it with the same "invalid request" string the
	// exchange path uses for empty material.
	ErrInvalidSub = errors.New("authz: invalid sub")

	// ErrRecordNotFound is returned by OpaqueRecordStore.GetRecord
	// when no row exists for sub. The resolver swallows it into
	// found=false (never NOT_FOUND on the wire).
	ErrRecordNotFound = errors.New("authz: record not found")

	// ErrRecordStoreUnavailable is returned when the record store
	// OR the membership lookup itself fails. Fail-closed: the
	// handler maps it to UNAVAILABLE (generic body), never to
	// found=false — an outage must not masquerade as
	// "unknown user".
	ErrRecordStoreUnavailable = errors.New("authz: record store unavailable")

	// ErrTenantlessRecordCarriesUserID is returned by every
	// OpaqueRecordStore.PutRecord for the one shape the TKT-141 S3b
	// demotion forbids a FORWARD write from carrying: a record with
	// NO tenant that nonetheless names a `user_id`.
	//
	// Why it is a refusal and not a normalization: silently dropping
	// the `user_id` would turn a caller bug into a stored row whose
	// content nobody chose, and the point of the invariant is that the
	// write SITE fails, not that the store launders the input.
	//
	// This is F2 clause (e) (TKT-141:133), stated as an invariant at
	// the store seam because the seam is the single choke point every
	// production write of `public.opaque_records` crosses
	// (server/record_grpc.go and server/enrollment_wiring.go both reach
	// it through OpaqueRecordStore.PutRecord). It is a GO gate by
	// ruling: no CHECK or FK can express it (000027's header, both
	// halves — a CHECK cannot see `b1_admins`, a partial operator FK is
	// non-expressible, triggers are forbidden by ruling 3), so this
	// function plus the post-erasure assertion are the enforcement.
	ErrTenantlessRecordCarriesUserID = errors.New("authz: tenant-less verifier record must not carry a user_id")
)

// tenantlessWithUserID reports the demotion-forbidden record shape:
// `tenant_id IS NULL` AND `user_id IS NOT NULL`.
//
// F2 clause (e) (TKT-141:133). A row carrying BOTH is reachable by
// anchor-id authority — the operator read arm serves exactly it
// (authz/pii.go's tenant-less loop over `GetRecordsByUserID`) — so a
// forward write of one would make a `tenant_id IS NULL` row servable by
// something other than the operator's own sub, and the demotion would
// become a lie. The DRI considered and REJECTED the alternative of
// setting `user_id` on the operator write because the operator arm
// reads by it; the accepted consequence is that the switched arm's
// tenant-less serve is LEGACY data from here on (the census records
// the operator `user_id` values 000027 deliberately retains), not
// anything a forward write can produce.
//
// One definition, two call sites (the same discipline as
// `IsB1TenancyReason`): both PutRecord implementations ask this
// question, so the production repo and the test double cannot drift.
func tenantlessWithUserID(rec OpaqueRecord) bool {
	return rec.TenantID == nil && rec.UserID != nil
}

// OpaqueRecord is the domain verifier record: the stable opaque
// `sub`, the enrollment tenant (nil = B1 platform / tenant-less
// record), and the opaque record bytes. Timestamps are audit
// metadata; the bytes are never inspected.
//
// UserID is the TKT-127 login-time resolution FK (opaque_records.
// user_id, 000010): populated at enrollment dual-write time (or by
// the backfill CLI for legacy rows), nil for B1 records, non-email
// subs, and pre-dual-write rows. The phase-4 read switch resolves
// HMAC(email) → user_id → memberships → tenant through it without
// touching plaintext email. Plaintext sub remains the source of
// truth until the phase-5 cleanup.
//
// Since the TKT-141 S3b demotion a nil TenantID with a non-nil UserID
// is not a representable forward write at all — OpaqueRecordStore's
// PutRecord refuses it (ErrTenantlessRecordCarriesUserID, F2 clause
// (e)). The shape still exists as LEGACY data, which is why the
// store interface carries it and the read arm must keep serving it.
type OpaqueRecord struct {
	Sub       string
	TenantID  *uuid.UUID
	UserID    *uuid.UUID
	Record    []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

// OpaqueRecordStore is the storage seam for verifier records. The
// interface is deliberately narrow (two methods) so the in-memory
// test double and the Bun-backed production repo stay
// interchangeable.
//
// PutRecord has NO RPC serving it yet: Signal's remote enrollment
// fails closed until a PutRecord RPC lands (Phase 2 A-narrow edge:
// "remote-configured enrollment fails closed UNAVAILABLE"). The
// method exists so tests can seed the store and so the enrollment
// follow-up lands without an interface change.
type OpaqueRecordStore interface {
	// GetRecord returns the record for sub, or ErrRecordNotFound
	// when no row exists. Any other error is a storage failure
	// (fail-closed via ErrRecordStoreUnavailable at resolve).
	GetRecord(ctx context.Context, sub string) (OpaqueRecord, error)

	// PutRecord upserts the record for sub (re-enrollment
	// overwrites). Overwrites are intentional: enrollment is
	// idempotent per sub, and the latest upload wins.
	//
	// CONTRACT (TKT-141 S3b, F2 clause (e)): a record with a nil
	// TenantID and a non-nil UserID is refused with
	// ErrTenantlessRecordCarriesUserID. Every implementation must
	// enforce it, and must do so BEFORE touching storage — a
	// per-implementation gate is what makes the invariant structural
	// rather than a property of one caller's discipline.
	PutRecord(ctx context.Context, rec OpaqueRecord) error
}

// ---------------------------------------------------------------------
// InMemoryOpaqueRecordStore — Go-map-backed implementation for
// tests and for the A-narrow latency evidence (resolve+serve
// timings against the login budget). The Bun-backed production
// repo lives in bun_records.go; the interface is the contract it
// must satisfy.
// ---------------------------------------------------------------------

// InMemoryOpaqueRecordStore is a goroutine-safe, in-memory
// OpaqueRecordStore. Records are deep-copied on write and read so
// callers can never mutate (or retain) the store's bytes —
// retention discipline matters because these bytes are
// credential-adjacent.
type InMemoryOpaqueRecordStore struct {
	mu      sync.Mutex
	records map[string]OpaqueRecord
}

// NewInMemoryOpaqueRecordStore returns an empty store.
func NewInMemoryOpaqueRecordStore() *InMemoryOpaqueRecordStore {
	return &InMemoryOpaqueRecordStore{records: make(map[string]OpaqueRecord)}
}

var _ OpaqueRecordStore = (*InMemoryOpaqueRecordStore)(nil)

// Compile-time conformance: the in-memory double serves the
// TKT-127 switched read path (UserIDRecordStore seam, see pii.go).
var _ UserIDRecordStore = (*InMemoryOpaqueRecordStore)(nil)

// GetRecord returns a copy of the record for sub, or
// ErrRecordNotFound. A nil receiver fails closed with
// ErrRecordStoreUnavailable (never a nil-map panic into the
// resolve path).
func (s *InMemoryOpaqueRecordStore) GetRecord(_ context.Context, sub string) (OpaqueRecord, error) {
	if s == nil {
		return OpaqueRecord{}, ErrRecordStoreUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[sub]
	if !ok {
		return OpaqueRecord{}, ErrRecordNotFound
	}
	return copyOpaqueRecord(rec), nil
}

// PutRecord upserts a copy of rec. Empty sub or empty record bytes
// are rejected fail-closed (the SQL CHECKs would reject them; the
// double mirrors the constraint so the two impls agree), and the
// demotion's forward invariant is enforced here exactly as the
// production repo enforces it (see put).
func (s *InMemoryOpaqueRecordStore) PutRecord(_ context.Context, rec OpaqueRecord) error {
	return s.put(rec, false)
}

// SeedDemotedLegacyRecord loads a row that PREDATES the TKT-141 S3b
// demotion, bypassing the forward-invariant gate in put.
//
// It exists because such rows are REAL and the read arm still has to
// serve them: 000027's erasure targets `tenant_id IS NOT NULL`, so the
// operator rows of a tenant-less `user_id` shape survive it by design
// (the census records them — "operator `user_id` retained"), and they
// are what the phase-4 switched arm's B1 serve reads. Seeding them
// through PutRecord would be a lie about their provenance: no forward
// write can produce that shape any more, which is the whole point of
// the gate.
//
// TEST-DOUBLE SURFACE ONLY, and deliberately asymmetric:
// BunOpaqueRecordRepository has NO equivalent method, so production
// cannot manufacture a demotion-era row through Go. It sits beside
// SeedUser / SeedB1Admin / SeedIdentity on the other in-memory doubles
// for the same reason — a fixture loader, not a production door.
func (s *InMemoryOpaqueRecordStore) SeedDemotedLegacyRecord(rec OpaqueRecord) error {
	return s.put(rec, true)
}

// put is the shared body of PutRecord and SeedDemotedLegacyRecord.
// legacy=true is the ONE bypass of the clause-(e) gate and exists only
// for the named loader above; a forward write never sets it.
func (s *InMemoryOpaqueRecordStore) put(rec OpaqueRecord, legacy bool) error {
	if s == nil {
		return ErrRecordStoreUnavailable
	}
	if rec.Sub == "" || len(rec.Sub) > MaxSubLen {
		return ErrInvalidSub
	}
	if len(rec.Record) == 0 {
		return fmt.Errorf("%w: empty record bytes", ErrInvalidSub)
	}
	if !legacy && tenantlessWithUserID(rec) {
		return ErrTenantlessRecordCarriesUserID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := copyOpaqueRecord(rec)
	now := time.Now().UTC()
	if out.CreatedAt.IsZero() {
		out.CreatedAt = now
	}
	out.UpdatedAt = now
	s.records[rec.Sub] = out
	return nil
}

// copyOpaqueRecord deep-copies a record so callers can never
// mutate (or retain) the store's bytes or its nullable UUID
// pointers — retention discipline matters because these bytes are
// credential-adjacent.
func copyOpaqueRecord(rec OpaqueRecord) OpaqueRecord {
	out := rec
	out.Record = append([]byte(nil), rec.Record...)
	if rec.TenantID != nil {
		tid := *rec.TenantID
		out.TenantID = &tid
	}
	if rec.UserID != nil {
		uid := *rec.UserID
		out.UserID = &uid
	}
	return out
}

// GetRecordsByUserID returns every record bound to uid (the
// TKT-127 dual-write user_id), sorted by Sub for determinism
// (Go map iteration order is random; the resolve gate picks the
// tenant-matching row, and B1 prefers the tenant-less one —
// both need a stable order). Empty (non-nil) on miss — callers
// map "no rows" onto the dummy path, never onto an error. A nil
// receiver fails closed with ErrRecordStoreUnavailable.
//
// This is the UserIDRecordStore seam the phase-4 read switch
// resolves through (see pii.go). The Bun production impl carries
// the same ORDER BY sub so both backends agree row-for-row.
func (s *InMemoryOpaqueRecordStore) GetRecordsByUserID(_ context.Context, uid uuid.UUID) ([]OpaqueRecord, error) {
	if s == nil {
		return nil, ErrRecordStoreUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OpaqueRecord, 0)
	for _, rec := range s.records {
		if rec.UserID == nil || *rec.UserID != uid {
			continue
		}
		out = append(out, copyOpaqueRecord(rec))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sub < out[j].Sub })
	return out, nil
}

// ---------------------------------------------------------------------
// ResolveRecord — sub→tenant→record, server-side (Repair R3)
// ---------------------------------------------------------------------

// RecordOutcome is the auditable resolve outcome. "found" serves
// bytes; every other clean outcome serves found=false with an
// indistinguishable body. Outcomes exist for the audit log only —
// never for the wire.
type RecordOutcome string

const (
	// RecordFound: record served.
	RecordFound RecordOutcome = "found"
	// RecordNotFound: unknown sub, unknown email, no tenancy, or
	// tenant mismatch — all collapse here (no oracle).
	RecordNotFound RecordOutcome = "not-found"
)

// RecordResolution is the resolve result. Record is nil unless
// Found. Tenant is the derived tenant UUID string ("" for B1, ""
// when unresolved). Elapsed is the resolve+serve cost the
// latency-evidence test asserts against the login budget.
type RecordResolution struct {
	Record  []byte
	Tenant  string
	IsB1    bool
	Found   bool
	Outcome RecordOutcome
	Elapsed time.Duration
}

// ResolveRecord resolves sub→tenant→record server-side.
//
// Steps (every well-formed request runs ALL of them, so
// known/unknown-sub timing matches by construction):
//  0. Channel branch (TKT-141 S3b): a resolved TenantChannel on ctx
//     short-circuits everything below. The verifier comes from the
//     channel's OWN tenant `ident` table through the narrow optional
//     TenantVerifierReader capability (keyed by that tenant's own
//     sub, fresh ceremonies only), and tenancy comes from
//     DeriveTenancy's channel path. The shared OpaqueRecordStore is
//     NEVER touched on this branch — not consulted, not fallen back
//     to, not even required non-nil — and the legacy path below holds
//     no tenant-store reference, so no request reads both stores
//     (dual-read forbidden, ADR-025:111).
//  1. Shape-check sub (empty/overlong → ErrInvalidSub, fail-fast:
//     the shape is public, no oracle).
//  2. store.GetRecord(lookupKey) — may miss (ErrRecordNotFound).
//     The lookup key is byte-exact EXCEPT for email-shaped subs
//     (containing "@"): those fold through NormalizeEmail
//     (TrimSpace+ToLower), matching what the TKT-102 enrollment unit
//     stores as the record key — enrollment/login key parity, so the
//     mixed-case fork cannot occur for unit-written rows. UUID subs
//     and @-free opaque subs stay byte-exact (their identifier space
//     is case-significant and untouched). Legacy rows keyed under
//     already-normalized emails are unaffected (the fold is identity
//     on them); rows keyed under non-normalized forms need
//     re-enrollment (none observed — TKT-101 evidence shows
//     uniformly lowercase keys).
//  3. DeriveTenancy(sub, repo) — may deny (unknown user,
//     offboarded user, lookup error). UUID subs parse directly;
//     email subs resolve via the users-table lookup
//     (NormalizeEmail rule); unknown emails deny here, which is
//     what makes them indistinguishable from unknown.
//  4. Tenant gate (DEMOTED, TKT-141 S3b, rulings 1–2):
//     `public.opaque_records` serves operator/B1 verifiers only.
//     ONLY the B1 nil-tenant row is servable from this table
//     (isB1 positively established AND rec.TenantID == nil — the
//     part-1 guard); a non-B1 subject is NEVER served here, even for
//     a tenant-matched row — C-side reads `tenant_{id}.ident` (step
//     0). Stale or tenant-bound rows fail closed to found=false.
//
// found=true iff the row exists AND tenancy resolves AND the
// tenant gate passes. Store/repo FAILURES (not misses) return
// ErrRecordStoreUnavailable — an outage must fail closed as
// UNAVAILABLE, never masquerade as unknown-sub.
//
// Timing discipline: the store miss path runs a constant-time
// dummy compare over DummyRecordLen synthetic bytes so its cost
// tracks the serve path; both lookups always execute. Exact
// equality is not claimable in Go (GC/scheduler noise) — the
// no-enumeration test asserts a generous delta bound as A-narrow
// evidence, with production measurement as follow-up.
func ResolveRecord(ctx context.Context, sub string, store OpaqueRecordStore, repo MembershipRepository) (*RecordResolution, error) {
	start := time.Now()
	if sub == "" || len(sub) > MaxSubLen {
		return nil, ErrInvalidSub
	}
	if ch, ok := TenantChannelFrom(ctx); ok {
		return resolveRecordInChannel(ctx, start, ch, sub, repo)
	}
	if store == nil {
		return nil, ErrRecordStoreUnavailable
	}

	rec, recErr := store.GetRecord(ctx, lookupKey(sub))
	if recErr != nil && !errors.Is(recErr, ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, recErr)
	}
	recHit := recErr == nil

	tenantID, roles, tenErr := DeriveTenancy(ctx, sub, repo)
	tenOK := false
	switch {
	case tenErr == nil:
		tenOK = true
	case errors.Is(tenErr, ErrNoTenancy):
		// Unknown user, non-UUID sub, or no active memberships:
		// the dummy path (found=false, indistinguishable).
	case errors.Is(tenErr, ErrTenancyUnavailable):
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, tenErr)
	default:
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, tenErr)
	}

	isB1 := tenOK && tenantID == "" && IsB1TenancyReason(roles)

	found := false
	tenant := ""
	if recHit && tenOK {
		if isB1 && rec.TenantID == nil {
			found = true
		}
	}

	if !recHit {
		// Dummy path: constant-time work sized like a serve so
		// unknown-sub timing tracks known-sub by construction.
		// The compare is against itself (always equal) — its
		// purpose is cost, not a decision.
		dummy := make([]byte, DummyRecordLen)
		for i := range dummy {
			dummy[i] = byte(i * 31)
		}
		if subtle.ConstantTimeCompare(dummy, dummy) != 1 {
			return nil, fmt.Errorf("%w: dummy compare failed", ErrRecordStoreUnavailable)
		}
	}

	out := &RecordResolution{
		Tenant:  tenant,
		IsB1:    isB1 && found,
		Found:   found,
		Outcome: RecordNotFound,
		Elapsed: time.Since(start),
	}
	if found {
		out.Outcome = RecordFound
		out.Record = append([]byte(nil), rec.Record...)
	}
	return out, nil
}

// resolveRecordInChannel is the S3b channel-scoped verifier read: the
// presented tenant-local login identifier resolves to its verifier
// bytes from the channel's OWN tenant `ident` table, served iff the
// same identifier carries a live tenancy in that channel.
//
// BOTH lookups always execute (verifier read, then DeriveTenancy's
// channel path), so a verifier without a grant and an unknown
// identifier cost the same sequence and collapse onto the same dummy
// shape (found=false, no bytes, no tenant, F2 oracle-uniformity). A
// repository without the TenantVerifierReader capability, a store
// failure, or a tenancy-lookup failure returns
// ErrRecordStoreUnavailable — an outage or a wiring bug must fail
// closed as UNAVAILABLE, never masquerade as unknown-sub and never
// fall back to the shared table (a channel miss that consults shared
// rows answers "does this human exist elsewhere" — ADR-025:35 — and
// two stores holding one verifier is the dual authority ADR-025:111
// bans).
//
// The channeled tenancy is never B1: B1/operator requests carry no
// channel, and the tenant ceremonies refuse B1 roles — so IsB1 is
// always false here, and the served tenant is always the channel's.
func resolveRecordInChannel(ctx context.Context, start time.Time, ch TenantChannel, sub string, repo MembershipRepository) (*RecordResolution, error) {
	reader, ok := repo.(TenantVerifierReader)
	if !ok || reader == nil {
		return nil, fmt.Errorf("%w: repository lacks the tenant verifier read", ErrRecordStoreUnavailable)
	}
	verifier, verifierErr := reader.GetTenantVerifier(ctx, ch, sub)
	if verifierErr != nil && !errors.Is(verifierErr, ErrTenantIdentityNotFound) {
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, verifierErr)
	}
	verifierHit := verifierErr == nil

	tenantID, _, tenErr := DeriveTenancy(ctx, sub, repo)
	tenOK := false
	switch {
	case tenErr == nil:
		tenOK = true
	case errors.Is(tenErr, ErrNoTenancy):
		// Unknown HERE (including a verifier orphaned from its grant
		// — a port, a re-wrap, a revoked identity): the dummy path,
		// indistinguishable from an unknown subject.
	case errors.Is(tenErr, ErrTenancyUnavailable):
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, tenErr)
	default:
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, tenErr)
	}

	found := verifierHit && tenOK
	if !verifierHit {
		// Dummy path: the same constant-time cost discipline as the
		// legacy miss, so unknown-identifier timing tracks the serve
		// path by construction (the compare is against itself —
		// cost, not a decision).
		dummy := make([]byte, DummyRecordLen)
		for i := range dummy {
			dummy[i] = byte(i * 31)
		}
		if subtle.ConstantTimeCompare(dummy, dummy) != 1 {
			return nil, fmt.Errorf("%w: dummy compare failed", ErrRecordStoreUnavailable)
		}
	}

	out := &RecordResolution{
		Tenant:  "",
		IsB1:    false,
		Found:   found,
		Outcome: RecordNotFound,
		Elapsed: time.Since(start),
	}
	if found {
		out.Outcome = RecordFound
		out.Tenant = tenantID
		out.Record = append([]byte(nil), verifier...)
	}
	return out, nil
}

// lookupKey maps the presented sub to the record-store key: UUID
// subs and @-free opaque subs are byte-exact; email-shaped subs fold
// through NormalizeEmail for enrollment/login parity (see the
// ResolveRecord step-2 contract). The "@" discriminator keeps the
// fold inside the email-identity space NormalizeEmail governs —
// non-email identifier shapes see zero behavior change.
func lookupKey(sub string) string {
	if strings.Contains(sub, "@") {
		return NormalizeEmail(sub)
	}
	return sub
}

// NOTE: the "is this a B1 tenancy?" predicate used to live here as
// the unexported isB1Roles. TKT-141 F2 (ruling 4 of 4) promoted it
// to the exported IsB1TenancyReason in authz/mint.go, because the
// WRITE gate in internal/server/record_grpc.go now has to ask the
// same question of the same derivation result — and one definition
// is what keeps "what counts as positively-established B1" from
// drifting between the two read gates (records.go, pii.go) and the
// write gate.
