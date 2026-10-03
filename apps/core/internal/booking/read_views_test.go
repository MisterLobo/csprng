package booking

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// AC4 (TKT-188d): read views isolate by caller, other-party keys are OMITTED
// (not nulled), platform same-kid reads are flagged for audit-logging, and
// cross-tenant access is denied with 403 and exactly one signed denial.
//
// # WHY THE ASSERTION IS ON THE MARSHALLED BODY
//
// "Omitted, not nulled" is a claim about the JSON, not about the struct: a
// `null` in the body ships the field to every client and makes the exclusion
// depend on each consumer honouring it (TKT-145:190's reasoning, verbatim: null
// "leaks bytes to every consumer client, unenforceable"). So every case below
// marshals the View and inspects the KEY SET. A struct-level assertion would
// pass against a `null`-returning field and prove nothing about the wire.

// viewKeys marshals a View and returns its top-level JSON keys.
func viewKeys(t *testing.T, v View) map[string]json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal a view: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal a view: %v", err)
	}
	return decoded
}

// TestReadViews_OwnOnly is AC4's own-only half.
//
// The rule, per the parent's read-view contract (TKT-188:42, "other-party keys
// OMITTED"): a caller sees its OWN booking data, and the keys that name another
// party are absent from the body. Two fields are in scope:
//
//   - org_id names the PROVIDER's org. Entitled: the owning provider and an
//     org admin of that same org. Not entitled: a consumer (which org employs
//     a provider is not the consumer's business), another org's admin, and
//     platform support (whose read is already audit-logged and does not need a
//     widened field set to be accountable).
//   - created_by is a tenant-local IDENTITY. Nobody is entitled to it through a
//     read, and the one caller who could be — the creator — already knows it.
func TestReadViews_OwnOnly(t *testing.T) {
	// Every field a caller MUST see: the booking's own identity, its two
	// parties, the window and the state.
	baseKeys := []string{"id", "provider_id", "consumer_id", "slot_start", "slot_end", "status", "slot_occupied"}

	cases := []struct {
		name string
		// caller is who is reading; the booking belongs to the fixture's
		// consumer + provider in fixtureKid.
		caller Caller
		// wantOrg / wantCreatedBy are the entitlement answers.
		wantOrg       bool
		wantCreatedBy bool
		// wantDenied is a refusal rather than a view.
		wantDenied bool
		wantCode   string
	}{
		{
			name:   "the owning consumer",
			caller: consumerCaller(),
		},
		{
			name:    "the owning provider",
			caller:  providerCaller(),
			wantOrg: true,
		},
		{
			name:    "the provider's own org admin",
			caller:  orgAdminCaller(),
			wantOrg: true,
		},
		{
			name:    "platform support, same tenant",
			caller:  platformCaller(),
			wantOrg: false,
		},
		{
			name:       "another consumer in the same tenant",
			caller:     otherConsumerCaller(),
			wantDenied: true,
			wantCode:   CodeForbiddenNotOwningParty,
		},
		{
			name:       "another provider in the same tenant",
			caller:     otherProviderCaller(),
			wantDenied: true,
			wantCode:   CodeForbiddenNotOwningParty,
		},
		{
			name:       "an org admin of a different org",
			caller:     orgAdminOf(fixtureOtherOrg),
			wantDenied: true,
			wantCode:   CodeForbiddenOrgMismatch,
		},
		{
			name:       "an unauthenticated caller",
			caller:     Caller{},
			wantDenied: true,
			wantCode:   CodeAuthRequired,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			held := f.seedHeld()

			view, apiErr := f.svc.Get(t.Context(), tc.caller, held.ID)
			if tc.wantDenied {
				if apiErr == nil {
					t.Fatalf("read succeeded with %+v", view)
				}
				if apiErr.Code != tc.wantCode {
					t.Errorf("code = %q, want %q", apiErr.Code, tc.wantCode)
				}
				// A refusal returns the ZERO view. It marshals as an object
				// (the always-present keys are part of the contract), so the
				// assertion is that it carries no ROW CONTENT rather than that
				// it has no keys.
				assertNoRowContent(t, view)
				return
			}
			if apiErr != nil {
				t.Fatalf("read: %v", apiErr)
			}
			keys := viewKeys(t, view)

			// The own data is present.
			for _, key := range baseKeys {
				if _, ok := keys[key]; !ok {
					t.Errorf("the owning data key %q is absent from the response", key)
				}
			}
			// And the other-party keys follow the entitlement, not the record.
			_, hasOrg := keys["org_id"]
			if hasOrg != tc.wantOrg {
				t.Errorf("org_id present = %v, want %v (value %q)", hasOrg, tc.wantOrg, view.OrgID)
			}
			_, hasCreator := keys["created_by"]
			if hasCreator != tc.wantCreatedBy {
				t.Errorf("created_by present = %v, want %v", hasCreator, tc.wantCreatedBy)
			}
			// Nothing from another tenant's vocabulary rides along: the tenant
			// scope is request state, not booking data.
			for _, forbidden := range []string{"kid", "tenant_id", "idempotency_key", "signature"} {
				if _, ok := keys[forbidden]; ok {
					t.Errorf("the response carries %q, which no read view may expose", forbidden)
				}
			}
			// The platform read is flagged so the transport owes a log line.
			if tc.caller.Role == RolePlatformAdmin && !view.ReadAudit {
				t.Error("a platform same-tenant read is not flagged ReadAudit")
			}
			if tc.caller.Role != RolePlatformAdmin && view.ReadAudit {
				t.Error("an ordinary own-data read is flagged ReadAudit")
			}
			// And the values that ARE present are the row's, not invented.
			if view.ID != held.ID || view.ConsumerID != held.ConsumerID || view.ProviderID != held.ProviderID {
				t.Errorf("view = %+v, want the row's own fields", view)
			}
		})
	}

	t.Run("the omission is not a nulling", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		view, apiErr := f.svc.Get(t.Context(), consumerCaller(), held.ID)
		if apiErr != nil {
			t.Fatalf("read: %v", apiErr)
		}
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		body := string(raw)
		// The key must be ABSENT, not present-and-empty. Both spellings of
		// "present but useless" are named so the intent is unambiguous.
		for _, forbidden := range []string{`"org_id"`, `"org_id":""`, `"org_id":null`, `"created_by"`, `"created_by":""`, `"created_by":null`} {
			if containsSubstring(body, forbidden) {
				t.Errorf("the consumer's body carries %s; omission means the key is absent", forbidden)
			}
		}
		// The entitled caller gets the value.
		providerView, apiErr := f.svc.Get(t.Context(), providerCaller(), held.ID)
		if apiErr != nil {
			t.Fatalf("provider read: %v", apiErr)
		}
		if providerView.OrgID != held.OrgID {
			t.Errorf("the owning provider's org = %q, want %q", providerView.OrgID, held.OrgID)
		}
		if _, ok := viewKeys(t, providerView)["org_id"]; !ok {
			t.Error("the owning provider's view omits its own org")
		}
	})

	t.Run("the payment seam gets the deny-by-default view", func(t *testing.T) {
		// The payment port authenticates by signature and has no tenant-local
		// sub, so it is entitled to nothing it did not already prove — and the
		// omission rule is deny-by-default rather than "everything except
		// consumers", which is what makes a new seam safe by default.
		f := newFixture(t)
		pending := f.seedPending()
		f.store.PutDeposit(pending.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		body := paymentBody(pending.ID, 5000, "EUR")
		outcome, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID: "evt_readview", EventType: EventPaymentIntentSucceeded,
			BookingID: pending.ID, AmountMinor: 5000, Currency: "EUR",
			EventTime: fixtureNow, RawBody: body, SignatureHeader: f.sign(body, fixtureNow),
		})
		if apiErr != nil {
			t.Fatalf("payment signal: %v", apiErr)
		}
		keys := viewKeys(t, outcome.Booking)
		if _, ok := keys["org_id"]; ok {
			t.Error("the payment seam's view exposes the provider's org")
		}
		if _, ok := keys["created_by"]; ok {
			t.Error("the payment seam's view exposes the creator's sub")
		}
		if outcome.Booking.ID != pending.ID {
			t.Errorf("the payment seam's view = %+v, want the booking it moved", outcome.Booking)
		}
	})

	t.Run("a denial carries no view content at all", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		view, apiErr := f.svc.Get(t.Context(), otherConsumerCaller(), held.ID)
		if apiErr == nil {
			t.Fatal("a second consumer read the booking")
		}
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatalf("marshal the refused view: %v", err)
		}
		for _, forbidden := range []string{held.ID, fixtureProvider, fixtureConsumer, fixtureOrg, "sub-consumer-alpha"} {
			if containsSubstring(string(raw), forbidden) {
				t.Errorf("the refused view body leaks %q", forbidden)
			}
		}
	})
}

// assertNoRowContent is the "a refusal returns nothing" check: the zero View
// marshals with the contract's keys, so the assertion is that none of them
// carries a row's value.
func assertNoRowContent(t *testing.T, view View) {
	t.Helper()
	if view.ID != "" || view.ProviderID != "" || view.ConsumerID != "" ||
		view.OrgID != "" || view.CreatedBy != "" || view.Status != "" {
		t.Errorf("a refused read returned booking content: %+v", view)
	}
	if !view.SlotStart.IsZero() || !view.SlotEnd.IsZero() || !view.CreatedAt.IsZero() {
		t.Errorf("a refused read returned booking timestamps: %+v", view)
	}
	if view.ConfirmedAt != nil || view.CancelledAt != nil || view.CancelReason != "" {
		t.Errorf("a refused read returned a transition: %+v", view)
	}
}

// orgAdminOf is an org admin scoped to a named org — the negative cell for the
// read view's org entitlement.
func orgAdminOf(orgID string) Caller {
	c := orgAdminCaller()
	c.OrgID = orgID
	return c
}

// TestCrossTenant_Forbidden is AC4's cross-tenant half, and it is three cases
// rather than one, because "cross-tenant is a 403" is only true of ONE of them
// and collapsing them would either weaken the anti-enumeration rule or assert a
// 403 the package deliberately does not answer.
//
//  1. THE ENFORCER refuses a cross-kid pairing with 403 `cross-tenant` and
//     exactly one denial payload. This is the cell that runs the moment a
//     store or a transport hands the domain a row from another tenant, and it
//     is what the sink mapping consumes.
//  2. THE SERVICE, given a store that leaks a cross-tenant row, answers 403 and
//     emits exactly one signed denial — the defence-in-depth proof, reachable
//     through the service rather than only through the cell.
//  3. THE SERVICE, given a correct store, answers 404 and emits ZERO denials. A
//     denial naming a booking id that may not exist is a cross-tenant existence
//     oracle written into a signed log, and 404-with-silence is the deliberate
//     rule (TKT-188a's own read test pins the identical body for "absent" and
//     "another tenant").
func TestCrossTenant_Forbidden(t *testing.T) {
	t.Run("the enforcer refuses a cross-kid pairing with exactly one denial", func(t *testing.T) {
		foreign := Record{
			ID: "bk-foreign", Kid: fixtureOtherKid, OrgID: fixtureOtherOrg,
			ProviderID: fixtureProvider, ConsumerID: fixtureConsumer, Status: StatusHeld,
		}
		for _, caller := range []Caller{
			consumerCaller(), providerCaller(), orgAdminCaller(), platformCaller(),
			otherConsumerCaller(), otherProviderCaller(),
		} {
			t.Run(string(caller.Role)+"-"+caller.Kid, func(t *testing.T) {
				for name, dec := range map[string]Decision{
					"read":       AuthorizeRead(caller, foreign),
					"transition": AuthorizeProviderTransition(caller, foreign, "confirm"),
					"cancel":     AuthorizeCancel(caller, foreign),
				} {
					if dec.Allow {
						t.Errorf("%s allowed a cross-tenant row for role %s kid %s", name, caller.Role, caller.Kid)
						continue
					}
					if dec.Status != StatusForbidden || dec.Code != CodeForbiddenCrossTenant {
						t.Errorf("%s: status/code = %d/%s, want %d/%s", name, dec.Status, dec.Code,
							StatusForbidden, CodeForbiddenCrossTenant)
					}
					if dec.Reason != "cross-tenant" {
						t.Errorf("%s: reason = %q, want cross-tenant", name, dec.Reason)
					}
					// EXACTLY ONE denial payload per decision — the cardinality
					// the sink depends on, asserted at the cell that produces it.
					if dec.Denial == nil {
						t.Fatalf("%s: a 403 carried no denial payload", name)
					}
					// The denial records the scope the attempt was MADE IN (the
					// caller's), and the row it was aimed at. That pairing is
					// what makes the signed row actionable: "this tenant tried
					// this resource" — never "this resource exists elsewhere".
					if dec.Denial.Status != StatusForbidden || dec.Denial.Kid != caller.Kid {
						t.Errorf("%s: denial = %+v, want a 403 in the caller's scope", name, *dec.Denial)
					}
					if dec.Denial.ResourceID != foreign.ID {
						t.Errorf("%s: denial resource = %q, want %q", name, dec.Denial.ResourceID, foreign.ID)
					}
				}
				// And the emitted count through the real helper is exactly one.
				sink := &RecordingDenialSink{}
				EmitDenial(sink, AuthorizeRead(caller, foreign))
				if sink.Count() != 1 {
					t.Errorf("emitted %d denials for one cross-tenant read, want exactly 1", sink.Count())
				}
			})
		}
	})

	t.Run("a store that leaks a cross-tenant row is refused by the service with one denial", func(t *testing.T) {
		// The leak is a STAND-IN for the two real ways it can happen: a store
		// that forgets the tenant scope in one query, and a transport that
		// routes a request to the wrong tenant schema. Both are exactly what
		// the enforcer's scope check is the last line against, and neither is
		// hypothetical — they are the mistakes a durable adapter can make.
		f := newFixture(t)
		held := f.seedHeld()
		f.svc.store = &crossTenantLeakStore{MemoryStore: f.store, kid: fixtureKid, booking: held.ID}

		view, apiErr := f.svc.Get(t.Context(), consumerCaller(), held.ID)
		if apiErr == nil {
			t.Fatalf("a leaked cross-tenant row was read: %+v", view)
		}
		if apiErr.Status != StatusForbidden || apiErr.Code != CodeForbiddenCrossTenant {
			t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code,
				StatusForbidden, CodeForbiddenCrossTenant)
		}
		assertNoRowContent(t, view)
		if f.denials.Count() != 1 {
			t.Fatalf("denials = %d, want exactly 1 for a cross-tenant 403", f.denials.Count())
		}
		ev := f.denials.Events[0]
		if ev.Action != ActionReadDenied || ev.Reason != "cross-tenant" || ev.Status != StatusForbidden {
			t.Errorf("denial = %+v, want the read action with a cross-tenant reason", ev)
		}
		// The same leak on a transition is refused before any money path.
		if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{}); apiErr == nil ||
			apiErr.Code != CodeForbiddenCrossTenant {
			t.Errorf("a leaked cross-tenant reject = %v, want a cross-tenant 403", apiErr)
		}
		if f.refunds.calls() != 0 {
			t.Errorf("a refused cross-tenant reject reached the payment port %d times", f.refunds.calls())
		}
		if f.denials.Count() != 2 {
			t.Errorf("denials = %d after two cross-tenant refusals, want 2 (one each)", f.denials.Count())
		}
	})

	t.Run("a correct store answers 404 and emits no denial", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()

		foreign := crossTenantConsumerCaller()
		_, presentErr := f.svc.Get(t.Context(), foreign, held.ID)
		_, absentErr := f.svc.Get(t.Context(), foreign, NewBookingID())
		if presentErr == nil || absentErr == nil {
			t.Fatal("a cross-tenant read succeeded")
		}
		if presentErr.Status != StatusNotFound || absentErr.Status != StatusNotFound {
			t.Errorf("statuses = %d and %d, want 404 for both", presentErr.Status, absentErr.Status)
		}
		// Indistinguishable bodies: a caller cannot tell "exists elsewhere"
		// from "does not exist", which is the whole point of the 404.
		if presentErr.Code != absentErr.Code || presentErr.Message != absentErr.Message {
			t.Errorf("the cross-tenant 404 differs from the absent 404: %+v vs %+v", presentErr, absentErr)
		}
		if f.denials.Count() != 0 {
			t.Errorf("a 404 emitted %d denials; naming a possibly-absent id would be an existence oracle",
				f.denials.Count())
		}
		// The transitions take the same shape.
		for name, call := range map[string]func() *APIError{
			"confirm": func() *APIError {
				_, e := f.svc.Confirm(t.Context(), crossTenantProviderCaller(), held.ID, ConfirmInput{})
				return e
			},
			"cancel": func() *APIError {
				_, e := f.svc.Cancel(t.Context(), foreign, held.ID, CancelInput{})
				return e
			},
		} {
			if apiErr := call(); apiErr == nil || apiErr.Status != StatusNotFound {
				t.Errorf("%s across tenants = %v, want 404", name, apiErr)
			}
		}
		if f.denials.Count() != 0 {
			t.Errorf("denials = %d after three cross-tenant attempts, want 0", f.denials.Count())
		}

		// A CREATE by a caller from another tenant is NOT a cross-tenant read,
		// and insisting it fail would be insisting on the wrong rule: the row
		// it writes belongs to the caller's OWN tenant (its claims scope), so
		// nothing crosses. What must hold is that it lands in the caller's
		// scope and NOT in the tenant whose booking it read, and that it never
		// returned the other tenant's row.
		created, apiErr := f.svc.Create(t.Context(), foreign, f.createInput())
		if apiErr != nil {
			t.Fatalf("a create by a foreign-tenant caller failed: %v", apiErr)
		}
		if created.ID == held.ID {
			t.Fatal("a create returned another tenant's booking")
		}
		if _, err := f.store.Get(t.Context(), fixtureKid, created.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("a foreign-tenant create landed in the other tenant's scope (Get = %v)", err)
		}
		if got, err := f.store.Get(t.Context(), fixtureOtherKid, created.ID); err != nil || got.Kid != fixtureOtherKid {
			t.Errorf("the create is not in the caller's own scope: %+v err=%v", got, err)
		}
	})

	t.Run("the caller's scope is compared with the request scope, not trusted", func(t *testing.T) {
		// The reachable cross-kid 403 in this package's own surface: a caller
		// whose claims scope differs from the scope the request was routed to.
		// Every service call site passes c.Kid for both, so this is the cell a
		// transport must satisfy rather than one it can violate — and the test
		// exists so that a transport which DOES pass a different scope gets a
		// 403 and one denial instead of a write into another tenant.
		sink := &RecordingDenialSink{}
		dec := AuthorizeCreate(consumerCaller(), fixtureOtherKid, fixtureProvider)
		EmitDenial(sink, dec)
		if dec.Allow {
			t.Fatal("a mismatched request scope was allowed")
		}
		if dec.Status != StatusForbidden || dec.Code != CodeForbiddenTenantMismatch {
			t.Errorf("status/code = %d/%s, want %d/%s", dec.Status, dec.Code,
				StatusForbidden, CodeForbiddenTenantMismatch)
		}
		if sink.Count() != 1 {
			t.Errorf("denials = %d, want exactly 1", sink.Count())
		}
	})
}

// crossTenantLeakStore answers Get with a row from ANOTHER tenant, which is the
// adapter bug the enforcer's scope check exists to catch. It wraps the hermetic
// store so every other method behaves normally.
type crossTenantLeakStore struct {
	*MemoryStore
	kid string
	// booking is the row the leaked query returns, whatever id was asked for.
	booking string
}

func (s *crossTenantLeakStore) Get(ctx context.Context, kid, bookingID string) (Record, error) {
	// The leak, in the shape an adapter bug actually takes: the query runs
	// without the caller's tenant scope, so it finds a row, and the row
	// carries ANOTHER tenant's kid. The enforcer — not the store — has to
	// notice, and that is the only thing between the leak and a disclosure.
	rec, err := s.MemoryStore.Get(ctx, "", "")
	_ = rec
	_ = err
	row, lookupErr := s.MemoryStore.Get(context.Background(), s.kid, s.booking)
	if lookupErr != nil {
		return Record{}, lookupErr
	}
	row.Kid = fixtureOtherKid
	return row, nil
}

// Compile-time pins: the leaky double is still a usable endpoint store, which
// is what makes it a faithful stand-in.
var _ Store = (*crossTenantLeakStore)(nil)

// TestReadViews_ConcurrentCallersDoNotCrossContaminate proves the omission rule
// is per-CALLER, not per-fixture: many callers reading the same row under
// concurrency get their own view, and an unentitled one cannot be served an
// entitled one's field set by a shared cache or a reused buffer.
//
// It also runs under `-race`, which is the only way to catch a view built from
// shared mutable state.
func TestReadViews_ConcurrentCallersDoNotCrossContaminate(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()
	const readers = 12
	results := make(chan error, readers)
	for i := 0; i < readers; i++ {
		go func(i int) {
			caller := consumerCaller()
			if i%2 == 1 {
				caller = providerCaller()
			}
			view, apiErr := f.svc.Get(context.Background(), caller, held.ID)
			if apiErr != nil {
				results <- errors.New(apiErr.Error())
				return
			}
			if caller.Role == RoleConsumer && view.OrgID != "" {
				results <- errors.New("a consumer read was served the provider's org")
				return
			}
			if caller.Role == RoleProvider && view.OrgID != held.OrgID {
				results <- errors.New("the owning provider lost its own org")
				return
			}
			results <- nil
		}(i)
	}
	for i := 0; i < readers; i++ {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
