// Emitter tests (TKT-150): matrix coverage, negatives, cardinality,
// exclusion rules — all hermetic via the fakeTransitSigner + auditfake
// seams (logger_contract_test.go). No live Transit, no prod keys/slugs.
package audit

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	emitterTestKid = "kid-a"
	emitterTestTid = "tid_9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG"
	emitterTestSub = "u9F3kQ2mZ7vN4pL8sT1wY6uA0bC5dE3fG8hJ2kL4m"
	emitterTestRef = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func newEmitterTestLogger(t *testing.T) (*SQLAuditLogger, *fakeAuditState, *fakeTransitSigner) {
	t.Helper()
	db, st := openFakeAuditDB(t)
	tr := newFakeTransitSigner(0x71)
	return &SQLAuditLogger{db: db, transit: tr, slug: emitterTestKid}, st, tr
}

// signCalls returns (sign calls, audit inserts, outbox inserts).
func signCalls(tr *fakeTransitSigner, st *fakeAuditState) (int, int, int) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(tr.signInputs), st.auditInserts, st.outboxInserts
}

func baseTransitionMeta() map[string]interface{} {
	return map[string]interface{}{
		"tid":        emitterTestTid,
		"from_state": "PENDING",
		"to_state":   "HELD",
		"trigger":    "payment_intent.succeeded",
	}
}

// --- AC: emitters wired for all §2.3 rows + F; success/failed outcomes ---

func TestEmitBookingTransition_Matrix(t *testing.T) {
	cases := []struct {
		name    string
		params  TransitionParams
		outcome string
		actorID string // "" means NULL actor
	}{
		{"row1 pending-expired system", TransitionParams{Action: ActionBookingExpired, FromState: "PENDING", ToState: "EXPIRED", Kid: emitterTestKid, Sub: "", ResourceID: "b_001",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "PENDING", "to_state": "EXPIRED", "trigger": "pending_timeout"}}, "success", ""},
		{"row2 pending-held service", TransitionParams{Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_002",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "PENDING", "to_state": "HELD", "trigger": "payment_intent.succeeded", "idempotency_key_ref": emitterTestRef}}, "success", serviceActorID},
		{"row3 pending-cancelled user", TransitionParams{Action: ActionBookingCancelled, FromState: "PENDING", ToState: "CANCELLED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_003",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "PENDING", "to_state": "CANCELLED", "trigger": "consumer_cancelled"}}, "success", "user"},
		{"row5 held-confirmed user", TransitionParams{Action: ActionBookingConfirmed, FromState: "HELD", ToState: "CONFIRMED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_005",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "HELD", "to_state": "CONFIRMED", "trigger": "provider_approved"}}, "success", "user"},
		{"row6 held-released user", TransitionParams{Action: ActionBookingReleased, FromState: "HELD", ToState: "RELEASED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_006",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "HELD", "to_state": "RELEASED", "trigger": "provider_rejected"}}, "success", "user"},
		{"row7 held-expired system", TransitionParams{Action: ActionBookingExpired, FromState: "HELD", ToState: "EXPIRED", Kid: emitterTestKid, Sub: "", ResourceID: "b_007",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "HELD", "to_state": "EXPIRED", "trigger": "confirmation_timeout"}}, "success", ""},
		{"row8 confirmed-completed user", TransitionParams{Action: ActionBookingCompleted, FromState: "CONFIRMED", ToState: "COMPLETED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_008",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "CONFIRMED", "to_state": "COMPLETED", "trigger": "joint_session_joined"}}, "success", "user"},
		{"row8b attendance variant", TransitionParams{Action: ActionBookingCompleted, FromState: "CONFIRMED", ToState: "COMPLETED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_008b",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "CONFIRMED", "to_state": "COMPLETED", "trigger": "attendance_marked"}}, "success", "user"},
		{"row9 confirmed-no_show system", TransitionParams{Action: ActionBookingNoShowRecorded, FromState: "CONFIRMED", ToState: "NO_SHOW", Kid: emitterTestKid, Sub: "", ResourceID: "b_009",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "CONFIRMED", "to_state": "NO_SHOW", "trigger": "no_show_timer"}}, "success", ""},
		{"row10 confirmed-cancelled user", TransitionParams{Action: ActionBookingCancelled, FromState: "CONFIRMED", ToState: "CANCELLED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_010",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "CONFIRMED", "to_state": "CANCELLED", "trigger": "cancellation_requested"}}, "success", "user"},
		{"row13 no_show-cancelled system", TransitionParams{Action: ActionBookingNoShowProc, FromState: "NO_SHOW", ToState: "CANCELLED", Kid: emitterTestKid, Sub: "", ResourceID: "b_013",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "NO_SHOW", "to_state": "CANCELLED", "trigger": "no_show_processed"}}, "success", ""},
		{"row13 human approver user", TransitionParams{Action: ActionBookingNoShowProc, FromState: "NO_SHOW", ToState: "CANCELLED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_013b",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "NO_SHOW", "to_state": "CANCELLED", "trigger": "no_show_processed"}}, "success", "user"},
		{"rowF payment_failed service", TransitionParams{Action: ActionBookingPaymentFailed, Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_00f",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.payment_failed"}}, "failed", serviceActorID},
		{"rowF amount_mismatch service", TransitionParams{Action: ActionBookingPaymentFailed, Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_00f2",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "amount_mismatch"}}, "failed", serviceActorID},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, st, tr := newEmitterTestLogger(t)
			if err := EmitBookingTransition(ctx, logger, tc.params); err != nil {
				t.Fatalf("EmitBookingTransition: %v", err)
			}
			if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
				t.Fatalf("sign/audit/outbox = %d/%d/%d, want 1/1/1 (exactly one emit)", s, a, o)
			}
			id, err := uuid.Parse(onlyRecordID(t, st))
			if err != nil {
				t.Fatalf("parse stored id: %v", err)
			}
			valid, err := logger.Verify(ctx, id)
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if !valid {
				t.Error("Verify = false for freshly emitted record, want true")
			}
			st.mu.Lock()
			var stored *fakeAuditRow
			for _, row := range st.records {
				stored = row
			}
			gotOutcome, _ := stored.cols[colOutcome].(string)
			gotAction, _ := stored.cols[colAction].(string)
			st.mu.Unlock()
			if gotOutcome != tc.outcome {
				t.Errorf("stored outcome = %q, want %q", gotOutcome, tc.outcome)
			}
			if gotAction != tc.params.Action {
				t.Errorf("stored action = %q, want %q", gotAction, tc.params.Action)
			}
			if tc.actorID == "" {
				st.mu.Lock()
				actorIsNull := stored.cols[colActorID] == nil
				st.mu.Unlock()
				if !actorIsNull {
					t.Errorf("system row must carry actor_id NULL, got %v", stored.cols[colActorID])
				}
			}
		})
	}
}

// --- H5 cardinality: terminal no-emit rows hold (zero calls) ---

func TestEmitBookingTransition_TerminalNoEmit(t *testing.T) {
	for _, terminal := range []string{"EXPIRED", "CANCELLED", "RELEASED", "COMPLETED"} {
		t.Run("from_"+terminal, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			err := EmitBookingTransition(context.Background(), logger, TransitionParams{
				Action: ActionBookingCompleted, FromState: terminal, ToState: "COMPLETED",
				Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_term",
				Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "joint_session_joined"},
			})
			if err == nil {
				t.Fatalf("transition out of terminal %q must be refused", terminal)
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("terminal row emitted: sign/audit/outbox = %d/%d/%d, want 0/0/0", s, a, o)
			}
		})
	}
}

// --- Unknown pairs / actor mismatch / mirror divergence: refuse, zero calls ---

func TestEmitBookingTransition_IllegalTriples(t *testing.T) {
	cases := []struct {
		name   string
		params TransitionParams
	}{
		{"unknown pair pending-completed", TransitionParams{Action: ActionBookingCompleted, FromState: "PENDING", ToState: "COMPLETED", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "joint_session_joined"}}},
		{"unknown action", TransitionParams{Action: "booking.teleported", FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.succeeded"}}},
		{"user actor on service row", TransitionParams{Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.succeeded"}}},
		{"system actor on user row", TransitionParams{Action: ActionBookingConfirmed, FromState: "HELD", ToState: "CONFIRMED", Kid: emitterTestKid, Sub: "", ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "provider_approved"}}},
		{"wrong service identity", TransitionParams{Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: "other-hook", ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.succeeded"}}},
		{"rowF with transition coords", TransitionParams{Action: ActionBookingPaymentFailed, FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.payment_failed"}}},
		{"rowF wrong trigger", TransitionParams{Action: ActionBookingPaymentFailed, Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "consumer_cancelled"}}},
		{"mirror divergence from_state", TransitionParams{Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "from_state": "HELD", "to_state": "HELD", "trigger": "payment_intent.succeeded"}}},
		{"missing trigger", TransitionParams{Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid}}},
		{"empty kid", TransitionParams{Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD", Kid: "", Sub: serviceActorID, ResourceID: "b_x",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.succeeded"}}},
		{"empty resource", TransitionParams{Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD", Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "",
			Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "payment_intent.succeeded"}}},
		{"nil logger", TransitionParams{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			var l *SQLAuditLogger = logger
			if tc.name == "nil logger" {
				l = nil
			}
			if err := EmitBookingTransition(context.Background(), l, tc.params); err == nil {
				t.Fatalf("illegal triple must be refused")
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("refused emit wrote audit: sign/audit/outbox = %d/%d/%d, want 0/0/0", s, a, o)
			}
		})
	}
}

// --- H1 actor negatives: distinct-sub per tenancy; global-sub rejected ---

func TestResolveBookingActor_Negatives(t *testing.T) {
	t.Run("distinct sub per tenancy for same email-holder", func(t *testing.T) {
		a, err := ResolveBookingActorID("kid-a", emitterTestSub)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		b, err := ResolveBookingActorID("kid-b", emitterTestSub)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if a == b {
			t.Fatal("same sub in different tenancies must map to distinct actor ids")
		}
		if len(a) != 64 {
			t.Fatalf("actor id = %q, want 64-hex identity hash", a)
		}
	})
	t.Run("email-shaped global-sub rejected", func(t *testing.T) {
		if _, err := ResolveBookingActorID("kid-a", "holder@example.com"); err == nil {
			t.Fatal("email-shaped sub must be rejected (global-sub input)")
		}
	})
	t.Run("uuid global identity rejected", func(t *testing.T) {
		if _, err := ResolveBookingActorID("kid-a", "123e4567-e89b-12d3-a456-426614174000"); err == nil {
			t.Fatal("UUID sub must be rejected (B1/operator identity space)")
		}
	})
	t.Run("empty sub is the 401 rule", func(t *testing.T) {
		logger, st, tr := newEmitterTestLogger(t)
		err := EmitBookingDenied(context.Background(), logger, DenialParams{
			Kid: emitterTestKid, Sub: "", ResourceID: "b_401",
			Reason: "cross-tenant", Metadata: map[string]interface{}{"tid": emitterTestTid},
		})
		if err == nil {
			t.Fatal("unauthenticated denial (empty sub) must be refused — 401 never emits")
		}
		if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
			t.Fatalf("401-equivalent emitted: %d/%d/%d, want 0/0/0", s, a, o)
		}
	})
	t.Run("cross-kid enforcement lives upstream (NT-R5 cited)", func(t *testing.T) {
		// The emitter takes ONE server-derived kid (row scope); token-kid
		// vs row-kid comparison is the enforcer's job, proven in
		// bookingconfig.TestNTR5CrossTenantWrite (403 + exactly one
		// denial). Here: an empty (unresolved) kid is refused upstream
		// of any Log call.
		logger, st, tr := newEmitterTestLogger(t)
		err := EmitBookingDenied(context.Background(), logger, DenialParams{
			Kid: "", Sub: emitterTestSub, ResourceID: "b_x",
			Reason: "cross-tenant", Metadata: map[string]interface{}{"tid": emitterTestTid},
		})
		if err == nil {
			t.Fatal("empty kid must be refused")
		}
		if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
			t.Fatalf("refused emit wrote audit: %d/%d/%d", s, a, o)
		}
	})
}

// --- H5: denial codes + cardinality (core-4 exactly-one; extended verify) ---

func TestEmitBookingDenied_Core4(t *testing.T) {
	for _, reason := range []string{"not-owning-party", "role-denied", "cross-tenant", "cancelledby-forged"} {
		t.Run(reason, func(t *testing.T) {
			ctx := context.Background()
			logger, st, tr := newEmitterTestLogger(t)
			err := EmitBookingDenied(ctx, logger, DenialParams{
				Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_denied",
				Reason: reason, Metadata: map[string]interface{}{"tid": emitterTestTid},
			})
			if err != nil {
				t.Fatalf("EmitBookingDenied: %v", err)
			}
			if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
				t.Fatalf("denial must emit exactly once: %d/%d/%d, want 1/1/1", s, a, o)
			}
			id, err := uuid.Parse(onlyRecordID(t, st))
			if err != nil {
				t.Fatalf("parse stored id: %v", err)
			}
			if valid, err := logger.Verify(ctx, id); err != nil || !valid {
				t.Fatalf("Verify = %v, %v; want true, nil", valid, err)
			}
			st.mu.Lock()
			var stored *fakeAuditRow
			for _, row := range st.records {
				stored = row
			}
			gotOutcome, _ := stored.cols[colOutcome].(string)
			gotReason, _ := stored.cols[colFailureReason].(string)
			gotAction, _ := stored.cols[colAction].(string)
			st.mu.Unlock()
			if gotAction != ActionBookingDenied {
				t.Errorf("action = %q, want %q", gotAction, ActionBookingDenied)
			}
			if gotOutcome != "denied" {
				t.Errorf("outcome = %q, want denied", gotOutcome)
			}
			if gotReason != reason {
				t.Errorf("failure_reason = %q, want %q", gotReason, reason)
			}
		})
	}
}

func TestEmitBookingDenied_ExtendedStaysVerify(t *testing.T) {
	// Extended codes (org-mismatch, idempotency-conflict, config-surface
	// codes) are undecided — the emitter rejects them (zero calls) until
	// product/security pin them. See TKT-150 verify-tagged follow-ups.
	for _, reason := range []string{"org-mismatch", "idempotency-conflict", "platform-read-only", "unknown-surface", "privileged-key", "bogus-code"} {
		t.Run(reason, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			err := EmitBookingDenied(context.Background(), logger, DenialParams{
				Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_denied",
				Reason: reason, Metadata: map[string]interface{}{"tid": emitterTestTid},
			})
			if err == nil {
				t.Fatalf("extended reason %q must be refused while verify-tagged", reason)
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("refused denial wrote audit: %d/%d/%d", s, a, o)
			}
		})
	}
}

func TestEmitBookingDenied_TriggerNeverOnDenial(t *testing.T) {
	logger, st, tr := newEmitterTestLogger(t)
	err := EmitBookingDenied(context.Background(), logger, DenialParams{
		Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_denied",
		Reason:   "role-denied",
		Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": "consumer_cancelled"},
	})
	if err == nil {
		t.Fatal("trigger on a denial row must be refused")
	}
	if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
		t.Fatalf("refused denial wrote audit: %d/%d/%d", s, a, o)
	}
}

func TestEmitBookingDenied_TidRequired(t *testing.T) {
	logger, st, tr := newEmitterTestLogger(t)
	err := EmitBookingDenied(context.Background(), logger, DenialParams{
		Kid: emitterTestKid, Sub: emitterTestSub, ResourceID: "b_denied",
		Reason: "role-denied", Metadata: map[string]interface{}{},
	})
	if err == nil {
		t.Fatal("denial without tid must be refused")
	}
	if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
		t.Fatalf("refused denial wrote audit: %d/%d/%d", s, a, o)
	}
}

// --- H2 closed keys: trigger spellings, unknown-key-reject, no partial write ---

func TestEmitBookingTransition_TriggerVocabulary(t *testing.T) {
	for _, trig := range []string{"charge.succeeded", "timer:expiry", "timer:pending_timeout", "stripe.paid", "manual"} {
		t.Run(trig, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			err := EmitBookingTransition(context.Background(), logger, TransitionParams{
				Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
				Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_trig",
				Metadata: map[string]interface{}{"tid": emitterTestTid, "trigger": trig},
			})
			if err == nil {
				t.Fatalf("trigger %q must be refused", trig)
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("refused emit wrote audit: %d/%d/%d", s, a, o)
			}
		})
	}
}

func TestEmitBookingTransition_UnknownKeyReject(t *testing.T) {
	logger, st, tr := newEmitterTestLogger(t)
	md := baseTransitionMeta()
	md["terminal_no_emit"] = true // REMOVED vs draft (TKT-143): must reject
	err := EmitBookingTransition(context.Background(), logger, TransitionParams{
		Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
		Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_unk", Metadata: md,
	})
	if err == nil {
		t.Fatal("unknown metadata key must be refused")
	}
	// No partial write: nothing signed, nothing stored.
	if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
		t.Fatalf("refused emit wrote audit: %d/%d/%d (partial write)", s, a, o)
	}
	st.mu.Lock()
	n := len(st.records)
	st.mu.Unlock()
	if n != 0 {
		t.Fatalf("refused emit stored %d records, want 0", n)
	}
}

// --- H4 tid negative rule: slug-shaped refused; opaque accepted ---

func TestValidateTid_NegativeRule(t *testing.T) {
	for _, slug := range []string{"acme", "kid-a", "tenant-42", "a", "0"} {
		if err := validateTid(slug); err == nil {
			t.Errorf("slug-shaped tid %q must be refused", slug)
		}
	}
	for _, opaque := range []string{emitterTestTid, "tid_9F3kQ2mZ", "opaque|X7q~z"} {
		if err := validateTid(opaque); err != nil {
			t.Errorf("opaque tid %q refused: %v", opaque, err)
		}
	}
	if err := validateTid(""); err == nil {
		t.Error("empty tid must be refused (presence rule)")
	}
}

// --- H7 amount + authority exclusion; H2 never-list ---

func TestEmitBookingTransition_Exclusions(t *testing.T) {
	banned := []string{
		"amount_cents", "total_amount", // amount family: assertion is A1 precondition, never a logged value
		"cancelledBy", "cancelled_by", "provider_id", "org_id", "kid", // authority: server-derived only
		"reason", "signer_kid", "slug", "tenant_id", "tenant_slug",
		"actor_ip", "session_id", "idempotency_key", // raw/column-local material
		"customer_email", "phone_number", "home_address", "visit_notes", // PII families
		"stripe_token", "password_hash", "dek_bytes", // secret families
	}
	for _, key := range banned {
		t.Run(key, func(t *testing.T) {
			logger, st, tr := newEmitterTestLogger(t)
			md := baseTransitionMeta()
			md[key] = "probe"
			err := EmitBookingTransition(context.Background(), logger, TransitionParams{
				Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
				Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_excl", Metadata: md,
			})
			if err == nil {
				t.Fatalf("forbidden key %q must be refused", key)
			}
			if s, a, o := signCalls(tr, st); s != 0 || a != 0 || o != 0 {
				t.Fatalf("refused emit wrote audit: %d/%d/%d", s, a, o)
			}
		})
	}
}

// --- idempotency_key_ref: sha256:hex only, never raw ---

func TestEmitBookingTransition_IdempotencyRefShape(t *testing.T) {
	t.Run("raw key refused", func(t *testing.T) {
		logger, st, tr := newEmitterTestLogger(t)
		md := baseTransitionMeta()
		md["idempotency_key_ref"] = "idem-raw-key-123"
		if err := EmitBookingTransition(context.Background(), logger, TransitionParams{
			Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
			Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_idem", Metadata: md,
		}); err == nil {
			t.Fatal("raw idempotency key must be refused")
		}
		if s, _, _ := signCalls(tr, st); s != 0 {
			t.Fatal("refused emit signed")
		}
	})
	t.Run("truncated hex refused", func(t *testing.T) {
		logger, st, tr := newEmitterTestLogger(t)
		md := baseTransitionMeta()
		md["idempotency_key_ref"] = "sha256:9f3k"
		if err := EmitBookingTransition(context.Background(), logger, TransitionParams{
			Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
			Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_idem", Metadata: md,
		}); err == nil {
			t.Fatal("truncated sha256 ref must be refused")
		}
		if s, _, _ := signCalls(tr, st); s != 0 {
			t.Fatal("refused emit signed")
		}
	})
	t.Run("uppercase hex refused", func(t *testing.T) {
		if err := validateMetadata(map[string]interface{}{
			"tid": emitterTestTid, "trigger": "payment_intent.succeeded",
			"idempotency_key_ref": "sha256:0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF",
		}, allowedTransitionMetaKeys, true); err == nil {
			t.Fatal("non-lowercase hex must be refused (sha256:hex-only)")
		}
	})
}

// --- *-at/*-count: closed enumeration (R-3 landed) — non-members refused ---

func TestEmitBookingTransition_OpenCategoriesRejected(t *testing.T) {
	for _, key := range []string{"expired_at", "confirmed-at", "retry_count", "attempt-count"} {
		t.Run(key, func(t *testing.T) {
			md := baseTransitionMeta()
			md[key] = "2026-10-01T00:00:00Z"
			if err := validateMetadata(md, allowedTransitionMetaKeys, true); err == nil {
				t.Fatalf("%q must be refused: it is not in the enumerated *-at/*-count set", key)
			}
			if !strings.Contains(key, "at") && !strings.Contains(key, "count") {
				t.Fatal("test key must exercise the *-at/*-count rule")
			}
		})
	}
}

// --- *-at/*-count: R-3 enumeration landed — enumerated keys accepted ---

func TestEmitBookingTransition_EnumeratedAtCountAccepted(t *testing.T) {
	// EXACTLY the R-3 set (TKT-188d:106-111, mirrored from the booking seam
	// enumeration): five *-at + two *-count, no more, no less. The inversion
	// of the S4-D2 handoff: these keys are accepted where every other *-at /
	// *-count key is still refused (see OpenCategoriesRejected above — the
	// unknown-key-reject probes stay red).
	for _, key := range []string{
		"paid_hold_expires_at", "sampled_at", "sample_window_end_at",
		"sample_window_start_at", "unpaid_hold_expires_at",
	} {
		t.Run(key, func(t *testing.T) {
			md := baseTransitionMeta()
			md[key] = "2026-10-01T00:00:00Z" // RFC3339-in-UTC, the sink's stored shape
			if err := validateMetadata(md, allowedTransitionMetaKeys, true); err != nil {
				t.Fatalf("enumerated *-at key %q refused: %v", key, err)
			}
		})
	}
	for _, key := range []string{"aggregated_event_count", "sample_every_count"} {
		t.Run(key, func(t *testing.T) {
			md := baseTransitionMeta()
			md[key] = 10 // counts are integers the sink aggregates over
			if err := validateMetadata(md, allowedTransitionMetaKeys, true); err != nil {
				t.Fatalf("enumerated *-count key %q refused: %v", key, err)
			}
		})
	}
	t.Run("end-to-end held row carries paid_hold_expires_at", func(t *testing.T) {
		ctx := context.Background()
		logger, st, tr := newEmitterTestLogger(t)
		md := baseTransitionMeta()
		md["paid_hold_expires_at"] = "2026-10-03T00:00:00Z"
		if err := EmitBookingTransition(ctx, logger, TransitionParams{
			Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
			Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_r3", Metadata: md,
		}); err != nil {
			t.Fatalf("EmitBookingTransition with enumerated *-at key: %v", err)
		}
		if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
			t.Fatalf("sign/audit/outbox = %d/%d/%d, want 1/1/1 (exactly one emit)", s, a, o)
		}
	})
	t.Run("end-to-end held row carries sample_every_count", func(t *testing.T) {
		ctx := context.Background()
		logger, st, tr := newEmitterTestLogger(t)
		md := baseTransitionMeta()
		md["sample_every_count"] = 10
		if err := EmitBookingTransition(ctx, logger, TransitionParams{
			Action: ActionBookingHeld, FromState: "PENDING", ToState: "HELD",
			Kid: emitterTestKid, Sub: serviceActorID, ResourceID: "b_r3c", Metadata: md,
		}); err != nil {
			t.Fatalf("EmitBookingTransition with enumerated *-count key: %v", err)
		}
		if s, a, o := signCalls(tr, st); s != 1 || a != 1 || o != 1 {
			t.Fatalf("sign/audit/outbox = %d/%d/%d, want 1/1/1 (exactly one emit)", s, a, o)
		}
	})
}
