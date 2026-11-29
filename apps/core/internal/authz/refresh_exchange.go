package authz

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Refresh-exchange mode of AuthService.ExchangeAssertion (ADR-017b D8,
// TKT-416a R3/R4). This file is the refresh BRANCH of the existing
// exchange: it validates the presented refresh credential, consumes its
// single-use jti, revokes the whole refresh family on reuse, and mints
// the rotated pair through the one mint contract in mint.go. It adds no
// RPC, no wire message and no second mint entry point — the exported
// helper below only adapts the exchange's return shape so a caller can
// receive both tokens; every mint still runs inside ExchangeAssertion.

// ErrRefreshExchangeDenied is the single generic denial for every
// refresh failure (bad signature, missing sid/jti/family, revoked
// session, replay). Callers get no reason enumeration, and no token or
// account value is attached to the error or logged here.
var ErrRefreshExchangeDenied = fmt.Errorf("%w: refresh exchange denied", ErrInvalidAssertion)

// RefreshExchangeResult is the rotated pair returned by the refresh
// mode. AccessToken and RefreshToken are both Core JWT profile v1
// tokens; Claims are the validated claims of the rotated access token.
type RefreshExchangeResult struct {
	AccessToken  string
	RefreshToken string
	Claims       *Claims
}

// RefreshFamilyStore is the store seam for rotation state. The
// in-memory implementation below is the hermetic default; the durable
// Postgres adapter and the session.* bridge are owned by TKT-416b. No
// duration or propagation value belongs in this interface — expiry
// comes from the validated credential.
type RefreshFamilyStore interface {
	// Record binds jti to its family and to the session it issued for.
	Record(jti, familyID, sid string, expiryUnix int64)
	// Members returns the live sids in a family, sorted for
	// deterministic fan-out and tests.
	Members(familyID string) []string
	// FamilyOf reports the family bound to a consumed jti, or empty
	// when the jti is unknown. A mismatch is a fail-closed denial.
	FamilyOf(jti string) string
}

// RefreshFamilyTracker is the in-memory RefreshFamilyStore used by the
// hermetic tests and dev wiring. Entries live until their own expiry;
// it stores only session ids and never a device hint of any kind.
// The clock is an injectable Unix-seconds function so tests are
// deterministic without a made-up propagation window.
type RefreshFamilyTracker struct {
	mu      sync.Mutex
	members map[string]map[string]int64 // familyID -> sid -> expiryUnix
	jtis    map[string]string           // jti -> familyID
	now     func() int64
}

// NewRefreshFamilyTracker returns an empty tracker. Its clock is
// injectable through SetClock for deterministic tests; a nil clock
// uses the caller-supplied expiry values only.
func NewRefreshFamilyTracker() *RefreshFamilyTracker {
	return &RefreshFamilyTracker{
		members: make(map[string]map[string]int64),
		jtis:    make(map[string]string),
	}
}

// SetClock installs a Unix-seconds clock for expiry pruning. A nil
// clock disables pruning (entries are bounded by their own expiries).
func (r *RefreshFamilyTracker) SetClock(now func() int64) { r.now = now }

// Record binds a consumed jti to its family and session.
func (r *RefreshFamilyTracker) Record(jti, familyID, sid string, expiryUnix int64) {
	if r == nil || !validSessionSID(sid) || familyID == "" || jti == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := int64(0)
	if r.now != nil {
		cur = r.now()
	}
	if cur > 0 && expiryUnix <= cur {
		return
	}
	if r.members[familyID] == nil {
		r.members[familyID] = make(map[string]int64)
	}
	if old, ok := r.members[familyID][sid]; ok && cur > 0 && cur >= old {
		delete(r.members[familyID], sid)
	}
	r.members[familyID][sid] = expiryUnix
	r.jtis[jti] = familyID
}

// Members returns the live sids in a family, sorted for determinism.
func (r *RefreshFamilyTracker) Members(familyID string) []string {
	if r == nil || familyID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := int64(0)
	if r.now != nil {
		cur = r.now()
	}
	out := make([]string, 0, len(r.members[familyID]))
	for sid, exp := range r.members[familyID] {
		if cur > 0 && cur >= exp {
			delete(r.members[familyID], sid)
			continue
		}
		out = append(out, sid)
	}
	sort.Strings(out)
	return out
}

// FamilyOf reports the family a consumed jti is bound to. An empty
// result means the jti is unknown (fail-closed at the caller).
func (r *RefreshFamilyTracker) FamilyOf(jti string) string {
	if r == nil || jti == "" {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.jtis[jti]
}

// RefreshExchangeConfig configures the refresh branch of
// ExchangeAssertion. All fields are required; a nil field denies.
type RefreshExchangeConfig struct {
	// Validate verifies the presented Core refresh JWT (signature,
	// shape and sid). Must be the Core JWT validator config.
	Validate ValidateConfig

	// Denied is the sid-keyed revocation set.
	Denied *Denylist

	// Seen enforces single-use of the refresh jti.
	Seen *SeenJTIs

	// Families tracks the rotation family; reuse revokes every sid it
	// holds. The committed-state adapter is TKT-416e's durable seam.
	Families RefreshFamilyStore

	// Writer is the Core-only durable session-row writer (TKT-416e). It
	// is invoked after the remembered session's successful mint/rotation.
	// A nil interface is the hermetic 416a test mode; the production
	// constructor always supplies one, and a nil production writer denies
	// inside Upsert. No proxy ever holds this capability.
	Writer AuthSessionWriter

	// UserAgent and LastIP are nullable informational hints copied into
	// the row's columns only. No validation, denylist key, subject lookup
	// or family decision in this package reads them (ADR-017b D5).
	UserAgent *string
	LastIP    *string

	// Result receives the rotated pair. Set by ExchangeAssertionRefresh
	// before the exchange runs; the branch never mints outside it.
	Result *RefreshExchangeResult
}

// SessionRevoked is the session-scoped admission check: it denies a
// nil/unvalidated claim set, an unusable sid or a missing denylist
// before consulting the sid-keyed revocation state. No device hint is
// read, and a missing sid never falls back to a device-hint revocation.
func SessionRevoked(c *Claims, denied *Denylist) bool {
	if c == nil || !validSessionSID(c.SessionID) || denied == nil {
		return true
	}
	return denied.IsRevoked(c.SessionID)
}

// ExchangeAssertionRefresh calls the refresh-exchange MODE of the
// existing AuthService.ExchangeAssertion seam. It is a return-shape
// adapter only: all validation, rotation decisions and minting happen
// inside ExchangeAssertion and its refresh branch.
func ExchangeAssertionRefresh(ctx context.Context, rawRefresh string, cfg RefreshExchangeConfig, ex ExchangeConfig, mint MintConfig, repo MembershipRepository) (*RefreshExchangeResult, error) {
	result := &RefreshExchangeResult{}
	cfg.Result = result
	ex.RefreshExchange = &cfg
	access, claims, err := ExchangeAssertion(ctx, rawRefresh, ex, mint, repo)
	if err != nil {
		return nil, err
	}
	result.AccessToken = access
	result.Claims = claims
	return result, nil
}

// exchangeAssertionRefresh is the refresh branch reached from
// ExchangeAssertion in mint.go. Validation and every denial are
// generic; the rotated pair comes from MintForAssertion — the same
// server-side tenancy derivation and mint contract as the assertion
// branch. The incoming sid is pinned on both new tokens so a family
// revoke still cancels every token the chain produces.
func exchangeAssertionRefresh(ctx context.Context, rawRefresh string, cfg RefreshExchangeConfig, mint MintConfig, repo MembershipRepository) (string, *Claims, error) {
	if cfg.Result == nil || cfg.Denied == nil || cfg.Seen == nil || cfg.Families == nil {
		return "", nil, ErrRefreshExchangeDenied
	}

	presented, err := ValidateClaims(rawRefresh, cfg.Validate)
	if err != nil || presented == nil {
		return "", nil, ErrRefreshExchangeDenied
	}
	if presented.JTI == "" || presented.RefreshFamilyID == "" || !validSessionSID(presented.SessionID) {
		return "", nil, ErrRefreshExchangeDenied
	}
	if SessionRevoked(presented, cfg.Denied) {
		return "", nil, ErrRefreshExchangeDenied
	}

	// Register before the single-use check: a replay must find the
	// family it is replaying against.
	cfg.Families.Record(presented.JTI, presented.RefreshFamilyID, presented.SessionID, presented.Expiry)
	if bound := cfg.Families.FamilyOf(presented.JTI); bound != "" && bound != presented.RefreshFamilyID {
		revokeRefreshFamily(cfg.Families, cfg.Denied, bound, presented.Expiry)
		revokeRefreshFamily(cfg.Families, cfg.Denied, presented.RefreshFamilyID, presented.Expiry)
		return "", nil, ErrRefreshExchangeDenied
	}
	if err := cfg.Seen.CheckAndTrack(presented.JTI, presented.Expiry); err != nil {
		revokeRefreshFamily(cfg.Families, cfg.Denied, presented.RefreshFamilyID, presented.Expiry)
		return "", nil, ErrRefreshExchangeDenied
	}

	assertion := &Assertion{
		Subject:  presented.Subject,
		Issuer:   presented.Issuer,
		Audience: presented.Audience,
		Expiry:   presented.Expiry,
		IssuedAt: presented.IssuedAt,
		Kid:      presented.Kid,
		JTI:      presented.JTI,
	}

	accessMint := mint
	accessMint.SID = presented.SessionID
	accessMint.JTI = ""
	accessMint.RefreshFamilyID = ""
	access, claims, err := MintForAssertion(ctx, assertion, accessMint, repo)
	if err != nil {
		return "", nil, ErrRefreshExchangeDenied
	}

	newJTI := uuid.NewString()
	refreshMint := mint
	refreshMint.SID = presented.SessionID
	refreshMint.JTI = newJTI
	refreshMint.RefreshFamilyID = presented.RefreshFamilyID
	rotated, _, err := MintForAssertion(ctx, assertion, refreshMint, repo)
	if err != nil {
		return "", nil, ErrRefreshExchangeDenied
	}
	rotatedClaims, err := ValidateClaims(rotated, cfg.Validate)
	if err != nil || rotatedClaims == nil {
		return "", nil, ErrRefreshExchangeDenied
	}
	cfg.Families.Record(newJTI, presented.RefreshFamilyID, presented.SessionID, rotatedClaims.Expiry)

	// TKT-416e / ADR-017b D4: the remembered-session mint above succeeded,
	// so commit exactly ONE durable row for (sub, session_id). Every
	// provenance field comes from the validated credential — the expiry is
	// converted once here — and both hints are nullable informational
	// columns only. The tenant channel is resolved server-side inside the
	// writer; a writer error, a nil production writer or an unconfirmed
	// channel denies the whole exchange with no mint result.
	authSessionWriter := cfg.Writer
	if authSessionWriter != nil {
		row := AuthSessionRow{
			SessionID:       rotatedClaims.SessionID,
			Sub:             rotatedClaims.Subject,
			RefreshFamilyID: rotatedClaims.RefreshFamilyID,
			ExpiresAt:       time.Unix(rotatedClaims.Expiry, 0).UTC(),
			UserAgent:       cfg.UserAgent,
			LastIP:          cfg.LastIP,
		}
		if err := authSessionWriter.Upsert(ctx, AuthSessionScope{TenantID: rotatedClaims.TenantID}, row); err != nil {
			return "", nil, ErrRefreshExchangeDenied
		}
	}

	cfg.Result.RefreshToken = rotated
	cfg.Result.Claims = claims
	return access, claims, nil
}

// revokeRefreshFamily marks every sid in the family revoked through
// the sid-keyed denylist. This is the Core-local fan-out the durable
// bridge (TKT-416b) mirrors as one revoked event per sid.
func revokeRefreshFamily(store RefreshFamilyStore, denied *Denylist, familyID string, expiryUnix int64) {
	if store == nil || denied == nil {
		return
	}
	for _, sid := range store.Members(familyID) {
		denied.Revoke(sid, expiryUnix)
	}
}

var _ RefreshFamilyStore = (*RefreshFamilyTracker)(nil)
