// Sudo-mode tests (TKT-227): tiers, TTL boundary, ceremony arms,
// enforcement, session binding, tamper, rate-limit/CSRF, and the
// counted-gesture walkthrough 0,0,0,0,step-up,step-up.
package authz

import (
	"errors"
	"testing"
	"time"
)

var sudoT0 = time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)

func testSudoStore(t *testing.T) *SudoStore {
	t.Helper()
	s, err := NewSudoStore([]byte("test-sealing-key-32-bytes-minimum!"))
	if err != nil {
		t.Fatalf("NewSudoStore: %v", err)
	}
	return s
}

// AC1: tier definitions landed — Tier-1 silent, Tier-2/Tier-3 deny
// without a grant.
func TestSudoTiers(t *testing.T) {
	// Tier-1 view-own is silent with a valid session, no record needed.
	if err := Authorize(Tier1ViewOwn, "s", "acme", "u", "", nil, true, sudoT0); err != nil {
		t.Fatalf("Tier-1 with valid session must be silent: %v", err)
	}
	// Tier-1 without a valid session still denies (silent != open).
	if err := Authorize(Tier1ViewOwn, "s", "acme", "u", "", nil, false, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("Tier-1 with invalid session must deny, got %v", err)
	}
	// Tier-2 and Tier-3 without a grant deny fail-closed.
	if err := Authorize(Tier2UnmaskCounterparty, "s", "acme", "u", "", nil, true, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("Tier-2 without grant must deny, got %v", err)
	}
	if err := Authorize(Tier3ExportRotate, "s", "acme", "u", "op-1", nil, true, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("Tier-3 without grant must deny, got %v", err)
	}
	// Unknown tier denies.
	if err := Authorize(SudoTier(99), "s", "acme", "u", "", nil, true, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("unknown tier must deny, got %v", err)
	}
	// Closed tier vocabulary for audit metadata.
	if Tier1ViewOwn.String() != "tier-1" || Tier2UnmaskCounterparty.String() != "tier-2" ||
		Tier3ExportRotate.String() != "tier-3" || SudoTier(99).String() != "tier-unknown" {
		t.Fatalf("tier vocabulary wrong: %q %q %q %q", Tier1ViewOwn, Tier2UnmaskCounterparty, Tier3ExportRotate, SudoTier(99))
	}
}

// AC2: TTL pinned (15m) with absolute semantics — in-TTL silent,
// past-TTL demands step-up, use never extends the window.
func TestSudoTTLBoundary(t *testing.T) {
	if SudoTTL != 15*time.Minute {
		t.Fatalf("SudoTTL = %v, want 15m (decided: strict fraction of the 1h access lifetime)", SudoTTL)
	}
	rec, err := StepUpPasskey("sess-1", "acme", "u-1", true, sudoT0)
	if err != nil {
		t.Fatalf("StepUpPasskey: %v", err)
	}
	if !rec.SudoExpiresAt.Equal(sudoT0.Add(SudoTTL)) {
		t.Fatalf("expiry = %v, want t0+15m absolute", rec.SudoExpiresAt)
	}
	// In-TTL: Tier-2 silent.
	inTTL := sudoT0.Add(SudoTTL - time.Second)
	if err := Authorize(Tier2UnmaskCounterparty, "sess-1", "acme", "u-1", "", rec, true, inTTL); err != nil {
		t.Fatalf("Tier-2 in-TTL must be silent: %v", err)
	}
	// Absolute: authorizing did NOT extend the expiry (no sliding).
	if !rec.SudoExpiresAt.Equal(sudoT0.Add(SudoTTL)) {
		t.Fatalf("Tier-2 auth extended the window (sliding) — absolute required, expiry now %v", rec.SudoExpiresAt)
	}
	// Boundary: now == expiry denies.
	if err := Authorize(Tier2UnmaskCounterparty, "sess-1", "acme", "u-1", "", rec, true, sudoT0.Add(SudoTTL)); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("Tier-2 at exact expiry must deny, got %v", err)
	}
	// Past TTL: demands a fresh step-up.
	past := sudoT0.Add(SudoTTL + time.Second)
	if err := Authorize(Tier2UnmaskCounterparty, "sess-1", "acme", "u-1", "", rec, true, past); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("Tier-2 past-TTL must deny, got %v", err)
	}
}

// AC3: ceremony per arm — OPAQUE round-trip and passkey-PRF-local both
// terminate at the same grant shape; wrong credentials deny generic.
func TestSudoCeremonyArms(t *testing.T) {
	opaqueRec, err := StepUpOpaque("sess-1", "acme", "u-1", true, sudoT0)
	if err != nil {
		t.Fatalf("StepUpOpaque with valid proof: %v", err)
	}
	prfRec, err := StepUpPasskey("sess-1", "acme", "u-1", true, sudoT0)
	if err != nil {
		t.Fatalf("StepUpPasskey with valid PRF: %v", err)
	}
	// Same terminating shape: identical binding, window, and scope —
	// only the arm differs.
	if opaqueRec.SessionID != prfRec.SessionID || opaqueRec.Tenant != prfRec.Tenant ||
		opaqueRec.Sub != prfRec.Sub || opaqueRec.PurposeScope != prfRec.PurposeScope ||
		!opaqueRec.SudoExpiresAt.Equal(prfRec.SudoExpiresAt) {
		t.Fatalf("arms must terminate at the same grant shape: opaque=%+v prf=%+v", opaqueRec, prfRec)
	}
	if opaqueRec.Arm != ArmOpaqueReLogin || prfRec.Arm != ArmPasskeyPRF {
		t.Fatalf("arm tags wrong: %q / %q", opaqueRec.Arm, prfRec.Arm)
	}
	// Both arms authorize Tier-2 in TTL.
	for _, rec := range []*SudoRecord{opaqueRec, prfRec} {
		if err := Authorize(Tier2UnmaskCounterparty, "sess-1", "acme", "u-1", "", rec, true, sudoT0.Add(time.Minute)); err != nil {
			t.Fatalf("arm %q Tier-2 must authorize: %v", rec.Arm, err)
		}
	}
	// Wrong credential on either arm denies with the SAME generic error
	// as expiry (no oracle).
	if _, err := StepUpOpaque("sess-1", "acme", "u-1", false, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("OPAQUE wrong credential must deny generic, got %v", err)
	}
	if _, err := StepUpPasskey("sess-1", "acme", "u-1", false, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("PRF wrong credential must deny generic, got %v", err)
	}
	if _, err := StepUpTier3("bogus-arm", "sess-1", "acme", "u-1", "op-1", true, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("unknown arm must deny, got %v", err)
	}
}

// AC4: record shape carries session, tenant, sub, stepped-up-at, arm,
// expiry, purpose-scope — and is bound to the rotating session id.
func TestSudoRecordShapeAndBinding(t *testing.T) {
	s := testSudoStore(t)
	rec, err := StepUpOpaque("sess-rot-9", "acme", "u-1", true, sudoT0)
	if err != nil {
		t.Fatalf("StepUpOpaque: %v", err)
	}
	if err := s.Grant(rec); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	loaded, err := s.Load("sess-rot-9")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.SessionID != "sess-rot-9" || loaded.Tenant != "acme" || loaded.Sub != "u-1" ||
		loaded.SteppedUpAt.IsZero() || loaded.Arm != ArmOpaqueReLogin ||
		loaded.SudoExpiresAt.IsZero() || loaded.PurposeScope != PurposeTier2Window {
		t.Fatalf("record shape incomplete: %+v", loaded)
	}
	// Another session's presentation never matches this record.
	if err := Authorize(Tier2UnmaskCounterparty, "sess-other", "acme", "u-1", "", loaded, true, sudoT0); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("cross-session record use must deny, got %v", err)
	}
	// Unknown session loads nothing (generic — same error as tamper).
	if _, err := s.Load("sess-absent"); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("unknown session must deny generic, got %v", err)
	}
}

// AC5 + AC8: Tier-2/Tier-3 deny fail-closed; post-expiry replay denies
// without bypass; revoking the session (refresh-reuse kill) kills the
// grants with it.
func TestSudoEnforcementAndRevocation(t *testing.T) {
	s := testSudoStore(t)
	rec, err := StepUpPasskey("sess-1", "acme", "u-1", true, sudoT0)
	if err != nil {
		t.Fatalf("StepUpPasskey: %v", err)
	}
	if err := s.Grant(rec); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	// A Tier-2 WINDOW grant never authorizes Tier-3 (no carryover up).
	if err := s.AuthorizeTier3Op("sess-1", "acme", "u-1", "export-1", true, sudoT0.Add(time.Minute)); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("window grant must never cover Tier-3, got %v", err)
	}
	// Fresh full Tier-3 step-up authorizes exactly its op, once.
	t3, err := StepUpTier3(ArmOpaqueReLogin, "sess-1", "acme", "u-1", "export-1", true, sudoT0.Add(time.Minute))
	if err != nil {
		t.Fatalf("StepUpTier3: %v", err)
	}
	if err := s.Grant(t3); err != nil {
		t.Fatalf("Grant tier3: %v", err)
	}
	if err := s.AuthorizeTier3Op("sess-1", "acme", "u-1", "export-1", true, sudoT0.Add(2*time.Minute)); err != nil {
		t.Fatalf("fresh Tier-3 grant must authorize its op: %v", err)
	}
	// Replay of the same op denies (single-use).
	if err := s.AuthorizeTier3Op("sess-1", "acme", "u-1", "export-1", true, sudoT0.Add(3*time.Minute)); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("Tier-3 replay must deny, got %v", err)
	}
	// Post-expiry replay denies without bypass (AC8): the consumed
	// window grant is also past TTL — both reasons, one generic deny.
	past := sudoT0.Add(SudoTTL + time.Minute)
	if err := Authorize(Tier2UnmaskCounterparty, "sess-1", "acme", "u-1", "", rec, true, past); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("post-expiry Tier-2 replay must deny, got %v", err)
	}
	if err := s.AuthorizeTier3Op("sess-1", "acme", "u-1", "export-1", true, past); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("post-expiry Tier-3 replay must deny, got %v", err)
	}
	// Refresh-token reuse kills the session → RevokeSession kills the
	// grants alongside it (sudo never outlives the session).
	s.RevokeSession("sess-1")
	if _, err := s.Load("sess-1"); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("revoked session must load nothing, got %v", err)
	}
}

// AC9: tampered record denies closed (generic — indistinguishable from
// missing or expired).
func TestSudoTamperedRecordDenies(t *testing.T) {
	s := testSudoStore(t)
	rec, err := StepUpOpaque("sess-1", "acme", "u-1", true, sudoT0)
	if err != nil {
		t.Fatalf("StepUpOpaque: %v", err)
	}
	if err := s.Grant(rec); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	// Flip a byte in the sealed envelope (simulates at-rest tamper,
	// e.g. an expiry extension attempt).
	s.mu.Lock()
	sealed := append([]byte(nil), s.sealed["sess-1"]...)
	s.mu.Unlock()
	sealed[len(sealed)/2] ^= 0xFF
	s.mu.Lock()
	s.sealed["sess-1"] = sealed
	s.mu.Unlock()
	if _, err := s.Load("sess-1"); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("tampered record must deny closed, got %v", err)
	}
}

// Step-up endpoint guards: rate-limit + CSRF.
func TestSudoEndpointGuards(t *testing.T) {
	// Rate-limit: max attempts per window, then refuse.
	lim := NewSudoLimiter(2, time.Minute)
	lim.now = func() time.Time { return sudoT0 }
	if !lim.Allow("sess-1") || !lim.Allow("sess-1") {
		t.Fatalf("limiter must allow attempts within max")
	}
	if lim.Allow("sess-1") {
		t.Fatalf("limiter must refuse past max (credential-stuffing guard)")
	}
	// Fail-closed construction: max<=0 denies everything.
	closed := NewSudoLimiter(0, time.Minute)
	if closed.Allow("sess-1") {
		t.Fatalf("zero-max limiter must deny everything")
	}
	// CSRF: synchronizer check on the cookie-authed step-up mutation.
	if !VerifySudoCSRF("tok-abc", "tok-abc") {
		t.Fatalf("matching CSRF token must pass")
	}
	if VerifySudoCSRF("tok-evil", "tok-abc") {
		t.Fatalf("mismatched CSRF token must fail")
	}
	if VerifySudoCSRF("tok-abc", "") {
		t.Fatalf("empty expected CSRF token must fail closed")
	}
	if VerifySudoCSRF("", "tok-abc") {
		t.Fatalf("empty provided CSRF token must fail")
	}
}

// AC7: counted-gesture walkthrough proving exactly 0,0,0,0,step-up,step-up:
// four silent Tier-1 in-TTL ops, a reload surviving server-side with a
// one-touch (passkey) Tier-2 step-up, then a post-expiry full (OPAQUE)
// Tier-3 step-up. Gesture = user ceremony interaction per position.
func TestSudoWalkthroughGestures(t *testing.T) {
	s := testSudoStore(t)
	const sess, tenant, sub = "sess-walk-1", "acme", "u-walk"
	now := sudoT0
	gestures := []int{}

	// Positions 1-4: Tier-1 view-own, in TTL, silent (0 gestures each).
	for i := 0; i < 4; i++ {
		if err := Authorize(Tier1ViewOwn, sess, tenant, sub, "", nil, true, now); err != nil {
			t.Fatalf("walkthrough Tier-1 op %d must be silent: %v", i+1, err)
		}
		gestures = append(gestures, 0)
	}

	// Position 5: reload, then Tier-2 unmask-counterparty. The reload
	// dissolves into a server-side record lookup (nothing persists
	// client-side): no grant exists yet, so the op denies — one
	// one-touch passkey step-up (1 gesture) — then the op goes through.
	// Re-load from the store proves the record survives reload
	// server-side.
	now = now.Add(time.Minute)
	loaded, err := s.Load(sess)
	if !errors.Is(err, ErrSudoDenied) || loaded != nil {
		t.Fatalf("no grant yet: reload lookup must deny generic, got %v", err)
	}
	if err := Authorize(Tier2UnmaskCounterparty, sess, tenant, sub, "", nil, true, now); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("Tier-2 without step-up must deny, got %v", err)
	}
	prfRec, err := StepUpPasskey(sess, tenant, sub, true, now) // one-touch: 1 gesture
	if err != nil {
		t.Fatalf("passkey step-up: %v", err)
	}
	if err := s.Grant(prfRec); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	reloaded, err := s.Load(sess) // post-reload server-side read
	if err != nil {
		t.Fatalf("grant must survive reload server-side: %v", err)
	}
	if err := Authorize(Tier2UnmaskCounterparty, sess, tenant, sub, "", reloaded, true, now); err != nil {
		t.Fatalf("Tier-2 after one-touch step-up must pass: %v", err)
	}
	gestures = append(gestures, 1)

	// Position 6: past the TTL, Tier-3 export. The window grant is dead
	// (deny), so a fresh FULL OPAQUE step-up (1 gesture) mints the
	// single-use Tier-3 grant for exactly this op.
	now = sudoT0.Add(SudoTTL + time.Minute)
	if err := Authorize(Tier2UnmaskCounterparty, sess, tenant, sub, "", reloaded, true, now); !errors.Is(err, ErrSudoDenied) {
		t.Fatalf("expired window grant must deny, got %v", err)
	}
	t3, err := StepUpTier3(ArmOpaqueReLogin, sess, tenant, sub, "export-walk-1", true, now) // full: 1 gesture
	if err != nil {
		t.Fatalf("OPAQUE full step-up: %v", err)
	}
	if err := s.Grant(t3); err != nil {
		t.Fatalf("Grant tier3: %v", err)
	}
	if err := s.AuthorizeTier3Op(sess, tenant, sub, "export-walk-1", true, now); err != nil {
		t.Fatalf("Tier-3 after full step-up must pass: %v", err)
	}
	gestures = append(gestures, 1)

	want := []int{0, 0, 0, 0, 1, 1}
	if len(gestures) != len(want) {
		t.Fatalf("gestures = %v, want %v", gestures, want)
	}
	for i := range want {
		if gestures[i] != want[i] {
			t.Fatalf("gestures = %v, want exactly %v", gestures, want)
		}
	}
	t.Logf("walkthrough gestures = %v (four silent Tier-1, reload one-touch, expiry full step-up)", gestures)
}
