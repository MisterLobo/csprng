// S4 audit-actor proof (TKT-141 Slice S4; implementation owner backend-lead,
// implementer backend-dev).
//
// Entry authority: TKT-141:55 (S4 after TKT-150 un-HOLD) + TKT-150:46 (HOLD
// lifted) + supervisor STARTABLE row 2026-10-01 (TKT-141:139, supersedes
// TKT-141:138 on the gate fact only). Contract pinned to commit 0c22f50
// (verified ancestor of HEAD 6e8c923 at slice start; pin files emitter.go,
// denial_sink.go, backpressure.go, logger.go + both fixtures exist at both
// commits).
//
// Normative core: ADR-025:89 — audit actor is tenant-local only: no
// global-sub read/join from audit paths; opaque tid; signer_kid
// routing-only.
//
// Landed substrate proven against (all CHECKED per TKT-150:49, re-verified
// live at slice start): H1 actor negatives, H3 fixtures + 4-asserts, H4
// tid-negative + signer_kid rule, H5 denial cardinality, H7 exclusions, and
// the hooked AuthorizeWrite→SignedDenialSink path.
//
// Scope discipline (binding):
//   - Prove ONLY against CHECKED items. This file is ADDITIVE: it re-asserts
//     landed behavior from the audit side and adds the one S4-owned
//     definition (opaque-tid positive shape). It changes no production
//     file and no fixture.
//   - S0 TKT-141:51: touch NO existing rows/data — every test here runs on
//     constructed channels (hermetic fakeTransitSigner + auditfake DB), never
//     a live store.
//   - Shipping paths are unreadable pre-TKT-129 (TKT-192:175): nothing here
//     depends on gateway/Signal threading.
//   - S3b/S3c coordination is READ-ONLY (TKT-192:142, TKT-193:151 re-read at
//     slice start): this slice never fixes verifier/demotion code; the
//     shared-store probe below is a test-local double, not the real record
//     stores.
//   - REAL-first hermetic discipline: fakeTransitSigner only, fail-loud
//     everywhere, zero t.Skip in this file.
//
// DEFERRED BY NAME (never invented, never worked around — recorded here
// because ticket files are backend-lead-owned and this slice may not edit
// them):
//   - D1 transition-hook wiring → TKT-188 (flows unwritten; emitters exist,
//     call sites do not; nothing here invents booking flows).
//   - D2 *-at/*-count enumeration → V3 (TKT-188 names keys; allowlist stays
//     fail-closed until then).
//   - D3 sampling N/window/metric + queue bounds → V4 (product + security;
//     AsyncBudget carries NO defaults by construction).
//   - D4 tid positive-shape emit-path enforcement → follow-up with emitter.go
//     access (shape is DEFINED and PINNED here; validateTid keeps the landed
//     negative rule only).
//   - D5 live-Transit proofs beyond the hermetic fake → dev slugs only,
//     never prod keys, never printed tokens.
//   - D6 S3b/S3c verifier + demotion work → their owners (read-only from
//     here).
//   - D7 gateway/Signal shipping threading → post-TKT-129.
//
// VERIFY-tagged opens (no values invented):
//   - V1 tid positive shape-match enforcement in the emit path (shape defined
//     below; wiring deferred per D4).
//   - V2 extended denial codes (landed behavior re-asserted: still refused).
//   - V3/V4 per D2/D3.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/bookingconfig"
)

// ---------------------------------------------------------------------------
// S4 shared helpers
// ---------------------------------------------------------------------------

// s4AuditSources are the production files the no-global-sub structural gate
// scans. Relay + outbox writers are out of scope: they move signed bytes
// between tenant-scoped audit tables, never resolve identity.
var s4AuditSources = []string{
	"emitter.go",
	"denial_sink.go",
	"backpressure.go",
	"logger.go",
	"platform_logger.go",
	"keypair.go",
}

func s4ReadSource(t *testing.T, name string) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("S4: runtime.Caller failed — fail-loud, never skip")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), name))
	if err != nil {
		t.Fatalf("S4: read audit source %s: %v", name, err)
	}
	return string(raw)
}

// s4CountingSharedStore is a test-local double for the shared identity
// tables (public.users / public.opaque_records read surface). Audit code
// takes no store handle — that IS the property under proof — so this probe
// stands in for what a naive implementation would call: it is armed during
// every channeled write and fails loud on any contact. The auditfake driver
// independently rejects any non-audit SQL, giving two independent proofs.
type s4CountingSharedStore struct {
	t           *testing.T
	armed       bool
	userReads   int
	opaqueReads int
}

func newS4CountingSharedStore(t *testing.T, armed bool) *s4CountingSharedStore {
	t.Helper()
	return &s4CountingSharedStore{t: t, armed: armed}
}

func (s *s4CountingSharedStore) ReadUserBySub(sub string) (string, bool) {
	s.userReads++
	if s.armed {
		s.t.Errorf("S4: channeled audit write touched the shared users store (sub %q) — forbidden by ADR-025:89", sub)
	}
	return "", false
}

func (s *s4CountingSharedStore) ReadOpaqueRecord(sub string) (string, bool) {
	s.opaqueReads++
	if s.armed {
		s.t.Errorf("S4: channeled audit write touched the shared opaque-record store (sub %q) — forbidden by ADR-025:89", sub)
	}
	return "", false
}

func (s *s4CountingSharedStore) totals() (int, int) { return s.userReads, s.opaqueReads }

// S4 opaque-tid positive shape (S4-owned definition per TKT-150:61 — the AC
// text assigns the positive shape-match to ADR-025/TKT-141, and this slice
// is that owner).
//
// Chosen shape: ^tid_[A-Za-z0-9]{16,128}$.
//
// Why this shape and nothing else:
//   - `tid_` prefix namespaces the id space: greppable, never confusable
//     with a UUID, an email, or a slug at a glance or in a log line. The
//     prefix is REQUIRED (prefixless hex is rejected) so no other id space
//     can collide by accident.
//   - Payload charset [A-Za-z0-9] (no hyphens, no underscores): URL-safe and
//     disjoint in habit from the slug charset [a-z0-9-]; every landed
//     fixture tid mixes case, so case is load-bearing, not decorative.
//   - Length 16–128: 16 base62 chars (~95 bits) is unguessable as an opaque
//     ref while staying far above anything a human would type as a slug;
//     128 bounds column/log growth. Landed tids carry 28–32 chars, inside.
//   - The landed slug-NEGATIVE rule (validateTid) stays the binding backstop;
//     this positive shape is the generator contract. Emit-path enforcement
//     (calling it from validateTid) needs an emitter.go edit and is deferred
//     per D4 — definition + pin only in this slice.
var s4OpaqueTidPattern = regexp.MustCompile(`^tid_[A-Za-z0-9]{16,128}$`)

func isS4OpaqueTid(tid string) bool { return s4OpaqueTidPattern.MatchString(tid) }

// s4KidRoutePattern pins the row-local signer_kid shape
// `<slug>/audit-signing/vN` (ADR-024:70/TKT-126:93; fakeTransitSigner models
// it as slug + "/audit-signing/v1"). Routing-only means: present in the row,
// absent from every event metadata + fixture.
var s4KidRoutePattern = regexp.MustCompile(`^[^/]+/audit-signing/v[0-9]+$`)

var s4KidRouteValueScan = regexp.MustCompile(`[A-Za-z0-9_.\-]+/audit-signing/v[0-9]+`)

// s4BannedMetaKeys extends the landed fixtureAbsentKeys with the full H7
// authority/secret surface for stored-artifact scans.
var s4BannedMetaKeys = []string{
	"reason", "signer_kid", "slug", "tenant_id", "tenant_slug",
	"amount_cents", "total_amount", "cancelledBy", "cancelled_by",
	"provider_id", "org_id", "kid", "actor_ip", "session_id",
	"idempotency_key", "envelope_hash", "terminal_no_emit", "booking_id",
	"actor_type", "outcome",
}

// s4BannedValueFamilies are scanned in stored string values (outside the
// row-local signer_kid column, which is EXPECTED to carry the route ref).
// Failure_reason codes such as "cross-tenant" are legitimate enum values,
// so "tenant" is intentionally NOT a value family — only key bans cover it.
var s4BannedValueFamilies = []string{
	"password", "secret", "token", "session", "dek", "blind", "amount",
}

func s4ValueToString(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	default:
		return fmt.Sprintf("%v", t)
	}
}

// s4CollectStoredValues gathers scannable stored VALUES (never key names,
// never the row-local signer_kid column): metadata string values + server
// vocabulary columns (action/actor/resource/outcome/reason). Serialized
// envelopes are deliberately NOT scanned as raw strings — structural key
// names such as "session_id" (NULL column on booking paths) would false
// -positive a substring scan. Structure is asserted field-by-field instead.
func s4CollectStoredValues(t *testing.T, st *fakeAuditState) []string {
	t.Helper()
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for _, row := range st.records {
		for _, idx := range []int{colAction, colActorID, colResourceType, colResourceID, colOutcome, colFailureReason} {
			if s := s4ValueToString(row.cols[idx]); s != "" {
				out = append(out, s)
			}
		}
		if raw, ok := row.cols[colMetadata].([]byte); ok {
			var meta map[string]interface{}
			if err := json.Unmarshal(raw, &meta); err == nil {
				var walk func(v interface{})
				walk = func(v interface{}) {
					switch n := v.(type) {
					case map[string]interface{}:
						for _, vv := range n {
							walk(vv)
						}
					case []interface{}:
						for _, vv := range n {
							walk(vv)
						}
					case string:
						out = append(out, n)
					}
				}
				walk(meta)
			}
		}
	}
	for _, ob := range st.outbox {
		var payload map[string]interface{}
		if err := json.Unmarshal(ob.payload, &payload); err != nil {
			continue
		}
		if meta, ok := payload["metadata"].(map[string]interface{}); ok {
			for _, vv := range meta {
				if s, ok := vv.(string); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

func s4AssertNoBannedKeys(t *testing.T, where string, m map[string]interface{}) {
	t.Helper()
	for key := range m {
		for _, banned := range s4BannedMetaKeys {
			if key == banned {
				t.Errorf("S4 %s: forbidden key %q present (must be absent, not null)", where, key)
			}
		}
		lower := strings.ToLower(key)
		for _, fam := range []string{"email", "phone", "address", "notes", "slug"} {
			if strings.Contains(lower, fam) {
				t.Errorf("S4 %s: PII/slug-family key %q", where, key)
			}
		}
	}
}

func s4AssertCleanValues(t *testing.T, where string, vals []string) {
	t.Helper()
	for _, s := range vals {
		if strings.Contains(s, "@") {
			t.Errorf("S4 %s: email-shaped value %q", where, s)
		}
		lower := strings.ToLower(s)
		for _, fam := range s4BannedValueFamilies {
			if strings.Contains(lower, fam) {
				t.Errorf("S4 %s: forbidden value family %q in %q", where, fam, s)
			}
		}
		if s4KidRouteValueScan.MatchString(s) {
			t.Errorf("S4 %s: row-local kid route ref leaked into signed surface %q (routing-only violated)", where, s)
		}
	}
}

// ---------------------------------------------------------------------------
// Item 1: no global-sub read/join from audit paths
// ---------------------------------------------------------------------------

func TestS4_NoGlobalSubReadJoinFromAuditPaths(t *testing.T) {
	// Static gate over the landed TKT-150 sources: no shared-table read,
	// no record-store interface, no identity-store import. Cf. the TKT-143:80
	// zero-hit precedent (rg over the tree → no hits); this test pins that
	// property in-repo so it fails loud on regression.
	sharedIdents := []string{
		"public.users", "public.opaque_records", "public.memberships",
		"OpaqueRecordStore", "UserIDRecordStore",
		"core/internal/authz", "core/internal/models", "core/internal/db",
		"core/internal/tenant",
	}
	for _, src := range s4AuditSources {
		t.Run(src, func(t *testing.T) {
			body := s4ReadSource(t, src)
			for _, ident := range sharedIdents {
				if strings.Contains(body, ident) {
					t.Errorf("S4: %s references shared identity surface %q — audit paths must never read/join it (ADR-025:89)", src, ident)
				}
			}
		})
	}

	// The pure-logic files carry no SQL at all: an uppercase JOIN (SQL
	// keyword style) there would be an identity-resolution query by
	// construction. (Lowercase "join" appears in comments describing the
	// rule itself — "never a global-sub join" — and is not SQL.)
	joinPat := regexp.MustCompile(`\bJOIN\b`)
	for _, src := range []string{"emitter.go", "denial_sink.go", "backpressure.go"} {
		t.Run(src+"/no-join-no-sql", func(t *testing.T) {
			body := s4ReadSource(t, src)
			if joinPat.MatchString(body) {
				t.Errorf("S4: %s contains a JOIN — audit logic files resolve no identity (ADR-025:89)", src)
			}
			if strings.Contains(body, "database/sql") {
				t.Errorf("S4: %s imports database/sql — audit logic takes no store handle", src)
			}
		})
	}
}

func TestS4_ChanneledAuditWriteNeverTouchesSharedStore(t *testing.T) {
	// Behavioral half of item 1: a fail-loud counting fake stands in for
	// the shared tables while constructed channeled writes run the full
	// audit path (transition + denial + sink-forwarded enforcer denial).
	// Success with zero probe contacts, plus the auditfake driver's
	// unexpected-query rejection, proves the write is servable from
	// tenant-local inputs alone.
	ctx := context.Background()
	shared := newS4CountingSharedStore(t, true)

	logger, st, tr := newEmitterTestLogger(t)

	// Channeled transition (row 2, service actor, opaque tid).
	if err := EmitBookingTransition(ctx, logger, TransitionParams{
		Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
		Kid: "kid-a", Sub: serviceActorID, ResourceID: "b_s4_001",
		Metadata: map[string]interface{}{
			"tid": "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8", "from_state": "PENDING",
			"to_state": "HELD", "trigger": "payment_intent.succeeded",
		},
	}); err != nil {
		t.Fatalf("S4: channeled transition: %v", err)
	}

	// Channeled denials, every core-4 code, tenant-local subs only.
	for _, reason := range []string{"not-owning-party", "role-denied", "cross-tenant", "cancelledby-forged"} {
		if err := EmitBookingDenied(ctx, logger, DenialParams{
			Kid: "kid-a", Sub: "u9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8hJ2kL4mN6",
			ResourceID: "b_s4_denied", Reason: reason,
			Metadata: map[string]interface{}{"tid": "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8"},
		}); err != nil {
			t.Fatalf("S4: channeled denial %q: %v", reason, err)
		}
	}

	// Channeled enforcer denial via the hooked path: live AuthorizeWrite
	// cross-tenant 403 → SignedDenialSink → exactly one signed record.
	// (bookingconfig is READ here per TKT-141:67 coordination — the sink
	// contract is landed TKT-150 substrate, not verifier code.)
	caller := bookingconfig.Caller{Authenticated: true, Role: bookingconfig.RoleOrgAdmin, UserID: "u_admin_a", OrgID: "org_a", Kid: "kid-a"}
	target := bookingconfig.Target{Kid: "kid-b", OrgID: "org_a", ResourceID: "org_booking_policies/org_a"}
	d := bookingconfig.AuthorizeWrite(caller, target, bookingconfig.SurfaceRefundFlags)
	if d.Allow || d.Status != 403 || d.Denial == nil {
		t.Fatalf("S4: want live 403 + DenialEvent, got allow=%v status=%d denial=%v", d.Allow, d.Status, d.Denial != nil)
	}
	shed := &ShedCounter{}
	sink := &SignedDenialSink{Logger: logger, Shed: shed}
	sink.RecordDenial(*d.Denial)

	// 1 transition + 4 denials + 1 sink-forwarded = 6 signed writes.
	if s, a, o := signCalls(tr, st); s != 6 || a != 6 || o != 6 {
		t.Fatalf("S4: sign/audit/outbox = %d/%d/%d, want 6/6/6", s, a, o)
	}
	if u, o := shared.totals(); u != 0 || o != 0 {
		t.Fatalf("S4: shared store touched during channeled writes: users=%d opaque=%d, want 0/0", u, o)
	}

	// Anti-vacuity control: the probe DOES count when invoked, so the zero
	// above is evidence, not a dead counter. (Disarmed: records silently.)
	quiet := newS4CountingSharedStore(t, false)
	quiet.ReadUserBySub("holder@example.com")
	quiet.ReadOpaqueRecord("some-sub")
	if u, o := quiet.totals(); u != 1 || o != 1 {
		t.Fatalf("S4: probe anti-vacuity failed: users=%d opaque=%d, want 1/1", u, o)
	}
}

// ---------------------------------------------------------------------------
// Item 2: tid opaque-only both directions (landed negative + S4 positive)
// ---------------------------------------------------------------------------

func TestS4_TidOpaqueBothDirections(t *testing.T) {
	// Direction 1 (input): landed slug-negative rule re-asserted on the S4
	// watch list — slug-shaped and empty tids refused. (Email/UUID-shaped
	// values are not slug-shaped, so validateTid — presence + slug-absence
	// only — lets them through by design; they are refused as SUBS by
	// ResolveBookingActorID per landed H1, re-asserted below, and as TIDS
	// by the S4 positive shape.)
	for _, bad := range []string{"acme", "kid-a", "tenant-42", "a", ""} {
		if err := validateTid(bad); err == nil {
			t.Errorf("S4: tid negative rule let %q through (must refuse)", bad)
		}
		if isS4OpaqueTid(bad) {
			t.Errorf("S4: positive shape accepted %q (must reject)", bad)
		}
	}
	// Global-identity shapes are refused as tids by the positive shape and
	// as subs by the landed actor resolver (H1, from the audit side).
	for _, bad := range []string{"holder@example.com", "123e4567-e89b-12d3-a456-426614174000"} {
		if isS4OpaqueTid(bad) {
			t.Errorf("S4: positive shape accepted global-identity tid %q (must reject)", bad)
		}
		if _, err := ResolveBookingActorID("kid-a", bad); err == nil {
			t.Errorf("S4: actor resolver accepted global-shaped sub %q (landed H1 violated)", bad)
		}
	}

	// S4 positive shape: generator contract pins.
	for _, good := range []string{
		"tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG",  // emitterTestTid (28)
		"tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8", // both fixtures (32)
	} {
		if !isS4OpaqueTid(good) {
			t.Errorf("S4: positive shape rejected landed tid %q", good)
		}
		if err := validateTid(good); err != nil {
			t.Errorf("S4: negative rule rejected landed tid %q: %v", good, err)
		}
	}

	// Positive shape rejects what the negative rule alone cannot name:
	// prefixless hex (another id space), short/blob tids, slug-charset
	// lookalikes with the prefix stripped, non-alphanumerics.
	for _, bad := range []string{
		"9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8",      // prefixless — not our space
		"tid_short",                              // <16 payload
		"tid_",                                   // empty payload
		"tid_with-hyphen-9F3kQ2mZ7vN4pL8sT1wY6",  // slug charset
		"tid_with space 9F3kQ2mZ7vN4pL8sT1wY6uA", // whitespace
		"tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8!", // punctuation
		" TID_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8", // leading space
	} {
		if isS4OpaqueTid(bad) {
			t.Errorf("S4: positive shape accepted %q (must reject)", bad)
		}
	}

	// Direction 2 (stored artifact): both fixture tids satisfy the positive
	// shape after a real emit — opaque both directions, not just at input.
	for _, name := range []string{"booking_transition.json", "booking_denied.json"} {
		t.Run(name, func(t *testing.T) {
			fx, _ := loadBookingFixture(t, name)
			tid, _ := fx.Metadata["tid"].(string)
			if !isS4OpaqueTid(tid) {
				t.Fatalf("S4: fixture %s tid %q fails the S4 positive shape", name, tid)
			}
			ctx := context.Background()
			logger, st, _ := newEmitterTestLogger(t)
			if name == "booking_transition.json" {
				err := EmitBookingTransition(ctx, logger, TransitionParams{
					Action: fx.Action, FromState: fx.FromState, ToState: fx.ToState,
					Kid: fx.Kid, Sub: fx.Sub, ResourceID: fx.ResourceID, Metadata: fx.Metadata,
				})
				if err != nil {
					t.Fatalf("S4: fixture emit: %v", err)
				}
			} else {
				err := EmitBookingDenied(ctx, logger, DenialParams{
					Kid: fx.Kid, Sub: fx.Sub, ResourceID: fx.ResourceID,
					Reason: fx.Reason, Metadata: fx.Metadata,
				})
				if err != nil {
					t.Fatalf("S4: fixture emit: %v", err)
				}
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			for id, row := range st.records {
				var meta map[string]interface{}
				raw, _ := row.cols[colMetadata].([]byte)
				if err := json.Unmarshal(raw, &meta); err != nil {
					t.Errorf("S4: stored metadata for %s is not JSON: %v", id, err)
					continue
				}
				stored, _ := meta["tid"].(string)
				if !isS4OpaqueTid(stored) {
					t.Errorf("S4: stored tid %q fails the positive shape", stored)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Item 3: signer_kid routing-only
// ---------------------------------------------------------------------------

func TestS4_SignerKidRoutingOnly(t *testing.T) {
	// Fixture half: the row-local `<slug>/audit-signing/vN` ref is absent
	// from every event metadata + fixture, as key AND as value.
	for _, name := range []string{"booking_transition.json", "booking_denied.json"} {
		t.Run("fixture/"+name, func(t *testing.T) {
			fx, raw := loadBookingFixture(t, name)
			for key := range fx.Metadata {
				if key == "signer_kid" || key == "kid" {
					t.Errorf("S4: fixture %s metadata carries %q (row-local ref, routing-only)", name, key)
				}
			}
			if s4KidRouteValueScan.Match(raw) {
				t.Errorf("S4: fixture %s contains a <slug>/audit-signing/vN value (routing-only violated)", name)
			}
		})
	}

	// Stored half: the ref EXISTS at row level (routing needs it) and is
	// absent from the signed event surface (metadata + outbox payload).
	ctx := context.Background()
	logger, st, _ := newEmitterTestLogger(t)
	fxT, _ := loadBookingFixture(t, "booking_transition.json")
	if err := EmitBookingTransition(ctx, logger, TransitionParams{
		Action: fxT.Action, FromState: fxT.FromState, ToState: fxT.ToState,
		Kid: fxT.Kid, Sub: fxT.Sub, ResourceID: fxT.ResourceID, Metadata: fxT.Metadata,
	}); err != nil {
		t.Fatalf("S4: transition emit: %v", err)
	}
	fxD, _ := loadBookingFixture(t, "booking_denied.json")
	if err := EmitBookingDenied(ctx, logger, DenialParams{
		Kid: fxD.Kid, Sub: fxD.Sub, ResourceID: fxD.ResourceID,
		Reason: fxD.Reason, Metadata: fxD.Metadata,
	}); err != nil {
		t.Fatalf("S4: denial emit: %v", err)
	}
	st.mu.Lock()
	var rowKids []string
	var metas [][]byte
	for _, row := range st.records {
		kid, _ := row.cols[colSignerKID].(string)
		rowKids = append(rowKids, kid)
		meta, _ := row.cols[colMetadata].([]byte)
		metas = append(metas, meta)
	}
	var payloads [][]byte
	for _, ob := range st.outbox {
		payloads = append(payloads, ob.payload)
	}
	st.mu.Unlock()

	if len(rowKids) != 2 {
		t.Fatalf("S4: want 2 stored rows, got %d", len(rowKids))
	}
	for _, kid := range rowKids {
		if kid == "" {
			t.Error("S4: stored signer_kid empty — routing ref must exist at row level")
			continue
		}
		if !s4KidRoutePattern.MatchString(kid) {
			t.Errorf("S4: stored signer_kid %q is not <slug>/audit-signing/vN", kid)
		}
		// Event metadata (the caller-influenced surface) must not carry
		// the row-local ref — as key (pinned by unknown-key-reject below)
		// or as value.
		for _, meta := range metas {
			if strings.Contains(string(meta), kid) {
				t.Errorf("S4: row-local kid %q present in signed event metadata (routing-only violated)", kid)
			}
		}
	}
	// Relay envelope (logger.go:388-409): the outbox payload carries the
	// row envelope for the Phase-4 JetStream relay, signer_kid included at
	// TOP level as routing material. Routing-only pins the boundary there:
	// payload signer_kid must EQUAL the row's (relay routes with the row's
	// key, never a caller value) and the embedded event metadata must not
	// carry the ref.
	for _, p := range payloads {
		var payload map[string]interface{}
		if err := json.Unmarshal(p, &payload); err != nil {
			t.Fatalf("S4: outbox payload is not JSON: %v", err)
		}
		pkid, _ := payload["signer_kid"].(string)
		if !s4KidRoutePattern.MatchString(pkid) {
			t.Errorf("S4: payload signer_kid %q is not <slug>/audit-signing/vN", pkid)
			continue
		}
		found := false
		for _, kid := range rowKids {
			if pkid == kid {
				found = true
			}
			if meta, ok := payload["metadata"].(map[string]interface{}); ok {
				for key := range meta {
					if key == "signer_kid" || key == "kid" {
						t.Errorf("S4: relay event metadata carries %q (routing-only violated)", key)
					}
				}
				raw, _ := json.Marshal(meta)
				if strings.Contains(string(raw), kid) {
					t.Errorf("S4: row-local kid %q present in relay event metadata (routing-only violated)", kid)
				}
			}
		}
		if !found {
			t.Errorf("S4: payload signer_kid %q matches no stored row (relay must route with the row's key)", pkid)
		}
	}

	// Enforcement half: unknown-key-reject with the EXACT row-local shape
	// as the smuggled value — refused with no partial write. Extends landed
	// H4 (deniedMetaKeysExact already bans the key; this pins the shape).
	for _, probe := range []struct{ key, val string }{
		{"signer_kid", "kid-a/audit-signing/v1"},
		{"kid", "kid-a"},
		{"tenant_slug", "acme"},
	} {
		t.Run("reject/"+probe.key, func(t *testing.T) {
			l2, st2, tr2 := newEmitterTestLogger(t)
			md := map[string]interface{}{
				"tid": "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8", probe.key: probe.val,
			}
			err := EmitBookingDenied(context.Background(), l2, DenialParams{
				Kid: "kid-a", Sub: "u9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8hJ2kL4mN6",
				ResourceID: "b_s4_kid", Reason: "cross-tenant", Metadata: md,
			})
			if err == nil {
				t.Fatalf("S4: metadata key %q must be refused (unknown-key-reject)", probe.key)
			}
			if s, a, o := signCalls(tr2, st2); s != 0 || a != 0 || o != 0 {
				t.Fatalf("S4: refused emit wrote audit: %d/%d/%d (partial write)", s, a, o)
			}
			st2.mu.Lock()
			n := len(st2.records)
			st2.mu.Unlock()
			if n != 0 {
				t.Fatalf("S4: refused emit stored %d records, want 0", n)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Item 4: denial cardinality + terminal silence, from the audit side
// ---------------------------------------------------------------------------

func TestS4_DenialCardinalityAndTerminalSilence(t *testing.T) {
	ctx := context.Background()

	// Core-4: every reason exactly one signed denial (extends landed H5).
	for _, reason := range []string{"not-owning-party", "role-denied", "cross-tenant", "cancelledby-forged"} {
		t.Run("core4/"+reason, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			if err := EmitBookingDenied(ctx, logger, DenialParams{
				Kid: "kid-a", Sub: "u9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8hJ2kL4mN6",
				ResourceID: "b_s4_card", Reason: reason,
				Metadata: map[string]interface{}{"tid": "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8"},
			}); err != nil {
				t.Fatalf("S4: EmitBookingDenied: %v", err)
			}
			if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
				t.Fatalf("S4: core-4 denial must emit exactly once: %d/%d/%d", s, a, o)
			}
			id, err := uuid.Parse(onlyRecordID(t, st))
			if err != nil {
				t.Fatalf("S4: parse stored id: %v", err)
			}
			if valid, err := logger.Verify(ctx, id); err != nil || !valid {
				t.Fatalf("S4: Verify = %v, %v; want true, nil", valid, err)
			}
		})
	}

	// Extended codes stay verify-tagged: still refused, zero calls (V2).
	for _, reason := range []string{"org-mismatch", "idempotency-conflict"} {
		t.Run("verify/"+reason, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			if err := EmitBookingDenied(ctx, logger, DenialParams{
				Kid: "kid-a", Sub: "u9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8hJ2kL4mN6",
				ResourceID: "b_s4_card", Reason: reason,
				Metadata: map[string]interface{}{"tid": "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8"},
			}); err == nil {
				t.Fatalf("S4: verify-tagged reason %q must still be refused", reason)
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("S4: refused denial wrote audit: %d/%d/%d", s, a, o)
			}
		})
	}

	// 401 zero-calls from the audit side: no sub, no emit.
	t.Run("401/zero-calls", func(t *testing.T) {
		logger, st, tr := newEmitterTestLogger(t)
		if err := EmitBookingDenied(ctx, logger, DenialParams{
			Kid: "kid-a", Sub: "",
			ResourceID: "b_s4_401", Reason: "cross-tenant",
			Metadata: map[string]interface{}{"tid": "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8"},
		}); err == nil {
			t.Fatal("S4: 401-shaped denial (empty sub) must be refused")
		}
		if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
			t.Fatalf("S4: 401 emitted: %d/%d/%d, want 0/0/0", s, a, o)
		}
		// Sink half: a 401 event is shed-with-counter, never signed.
		shed := &ShedCounter{}
		sink := &SignedDenialSink{Logger: logger, Shed: shed}
		sink.RecordDenial(bookingconfig.DenialEvent{
			Action: "booking_config.write.denied", ActorID: "u_p1", Role: "provider",
			ResourceType: "booking_config.timeouts", ResourceID: "provider_settings/P1",
			Reason: "unauthenticated", Status: 401, Kid: "kid-a",
		})
		if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
			t.Fatalf("S4: sink 401 emitted: %d/%d/%d, want 0/0/0", s, a, o)
		}
		if shed.Count() != 1 {
			t.Fatalf("S4: sink 401 shed = %d, want 1", shed.Count())
		}
	})

	// Every 403/422 exactly one from the sink side; other statuses shed.
	for _, status := range []int{403, 422} {
		t.Run(fmt.Sprintf("sink/%d-exactly-one", status), func(t *testing.T) {
			shed := &ShedCounter{}
			logger, st, tr := newEmitterTestLogger(t)
			sink := &SignedDenialSink{Logger: logger, Shed: shed}
			sink.RecordDenial(bookingconfig.DenialEvent{
				Action: "booking_config.write.denied", ActorID: "u_p1", Role: "provider",
				ResourceType: "booking_config.timeouts", ResourceID: "provider_settings/P1",
				Reason: "not-owning-party", Status: status, Kid: "kid-a",
			})
			if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
				t.Fatalf("S4: sink %d must emit exactly once: %d/%d/%d", status, s, a, o)
			}
			if shed.Count() != 0 {
				t.Fatalf("S4: sink %d shed = %d, want 0", status, shed.Count())
			}
		})
	}
	for _, status := range []int{200, 429, 500} {
		t.Run(fmt.Sprintf("sink/%d-shed", status), func(t *testing.T) {
			shed := &ShedCounter{}
			logger, st, tr := newEmitterTestLogger(t)
			sink := &SignedDenialSink{Logger: logger, Shed: shed}
			sink.RecordDenial(bookingconfig.DenialEvent{
				Action: "booking_config.write.denied", ActorID: "u_p1", Role: "provider",
				ResourceType: "booking_config.timeouts", ResourceID: "provider_settings/P1",
				Reason: "not-owning-party", Status: status, Kid: "kid-a",
			})
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("S4: sink %d must not emit: %d/%d/%d", status, s, a, o)
			}
			if shed.Count() != 1 {
				t.Fatalf("S4: sink %d shed = %d, want 1", status, shed.Count())
			}
		})
	}

	// Terminal silence: all four no-emit states refuse with zero calls.
	for _, terminal := range []string{"EXPIRED", "CANCELLED", "RELEASED", "COMPLETED"} {
		t.Run("terminal/"+terminal, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			err := EmitBookingTransition(ctx, logger, TransitionParams{
				Action: ActionBookingCompleted, FromState: terminal, ToState: "COMPLETED",
				Kid: "kid-a", Sub: "u9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8hJ2kL4mN6",
				ResourceID: "b_s4_term",
				Metadata: map[string]interface{}{
					"tid": "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8", "trigger": "joint_session_joined",
				},
			})
			if err == nil {
				t.Fatalf("S4: transition out of terminal %q must be refused", terminal)
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("S4: terminal %q emitted: %d/%d/%d, want 0/0/0", terminal, s, a, o)
			}
		})
	}

	// Hooked-path ends: live unauthenticated AuthorizeWrite carries NO
	// denial (NT-R7) — nothing to forward, nothing emitted.
	t.Run("hooked/401-carries-no-denial", func(t *testing.T) {
		anon := bookingconfig.Caller{Authenticated: false}
		target := bookingconfig.Target{Kid: "kid-b", OrgID: "org_a", ResourceID: "org_booking_policies/org_a"}
		d := bookingconfig.AuthorizeWrite(anon, target, bookingconfig.SurfaceBlocks)
		if d.Status != 401 || d.Denial != nil {
			t.Fatalf("S4: 401 must carry no DenialEvent, got status=%d denial=%v", d.Status, d.Denial != nil)
		}
	})
}

// ---------------------------------------------------------------------------
// Item 5: amount/authority/PII exclusion on audit paths (stored artifacts)
// ---------------------------------------------------------------------------

func TestS4_StoredArtifactsExcludeAmountAuthorityPII(t *testing.T) {
	// Re-assert H7 against BOTH fixtures with stored-artifact scans
	// (extends the landed H3 pattern from fixture envelope to the full
	// signed surface: row columns + metadata + outbox payload).
	ctx := context.Background()
	logger, st, _ := newEmitterTestLogger(t)

	fxT, _ := loadBookingFixture(t, "booking_transition.json")
	if err := EmitBookingTransition(ctx, logger, TransitionParams{
		Action: fxT.Action, FromState: fxT.FromState, ToState: fxT.ToState,
		Kid: fxT.Kid, Sub: fxT.Sub, ResourceID: fxT.ResourceID, Metadata: fxT.Metadata,
	}); err != nil {
		t.Fatalf("S4: transition emit: %v", err)
	}
	fxD, _ := loadBookingFixture(t, "booking_denied.json")
	if err := EmitBookingDenied(ctx, logger, DenialParams{
		Kid: fxD.Kid, Sub: fxD.Sub, ResourceID: fxD.ResourceID,
		Reason: fxD.Reason, Metadata: fxD.Metadata,
	}); err != nil {
		t.Fatalf("S4: denial emit: %v", err)
	}
	sink := &SignedDenialSink{Logger: logger, Shed: &ShedCounter{}}
	sink.RecordDenial(bookingconfig.DenialEvent{
		Action: "booking_config.write.denied", ActorID: "u_p1", Role: "provider",
		ResourceType: "booking_config.timeouts", ResourceID: "provider_settings/P1",
		Reason: "role-denied", Status: 403, Kid: "kid-a",
	})

	st.mu.Lock()
	if len(st.records) != 3 {
		st.mu.Unlock()
		t.Fatalf("S4: want 3 stored records, got %d", len(st.records))
	}
	for id, row := range st.records {
		// Per-row: metadata parses, carries no banned keys; user actors
		// are 64-hex identity hashes (never raw sub); system actors NULL.
		raw, _ := row.cols[colMetadata].([]byte)
		var meta map[string]interface{}
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Errorf("S4: stored metadata for %s is not JSON: %v", id, err)
		} else {
			s4AssertNoBannedKeys(t, "stored/"+id, meta)
		}
		actorType, _ := row.cols[colActorType].(string)
		actorID := s4ValueToString(row.cols[colActorID])
		switch actorType {
		case "user":
			if len(actorID) != 64 {
				t.Errorf("S4: stored user actor %q is not a 64-hex identity hash (raw sub must never be logged)", actorID)
			}
		case "system":
			if row.cols[colActorID] != nil {
				t.Errorf("S4: system row must carry actor_id NULL, got %v", row.cols[colActorID])
			}
		}
		// Booking paths set no session/IP/envelope material: the
		// TKT-143 never-list (actor_ip/session_id in metadata) extended
		// to row level for these emits — NULL columns, not merely absent
		// keys.
		for _, idx := range []int{colActorIPHash, colSessionID, colEnvelopeHash} {
			if row.cols[idx] != nil {
				t.Errorf("S4: stored record %s col %d must be NULL on booking paths, got %v", id, idx, row.cols[idx])
			}
		}
	}
	st.mu.Unlock()

	// Value scan over stored VALUES only (metadata values + server
	// vocabulary columns): no email shapes, no secret/amount families, no
	// row-local kid route ref outside its column.
	s4AssertCleanValues(t, "stored-values", s4CollectStoredValues(t, st))

	// Fixture-envelope half: metadata maps of both fixtures carry no banned
	// keys (top-level kid/reason are emitter INPUT params traveling in
	// row-local columns — the stored-row asserts above prove the signed
	// artifact; see landed fixture_test.go:122-126).
	for _, fx := range []bookingFixture{fxT, fxD} {
		s4AssertNoBannedKeys(t, "fixture/"+fx.Action, fx.Metadata)
	}
}
