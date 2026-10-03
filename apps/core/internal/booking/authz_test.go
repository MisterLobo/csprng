package booking

import (
	"testing"
)

// The A3 cells in isolation, including the ones the endpoint paths
// cannot reach on their own (a store that leaks another tenant's row).
func TestAuthorizeCells(t *testing.T) {
	held := Record{
		ID:         "bk-1",
		Kid:        fixtureKid,
		OrgID:      fixtureOrg,
		ProviderID: fixtureProvider,
		ConsumerID: fixtureConsumer,
		Status:     StatusHeld,
	}

	t.Run("create", func(t *testing.T) {
		cases := []struct {
			name       string
			caller     Caller
			kid        string
			provider   string
			wantAllow  bool
			wantStatus int
			wantCode   string
		}{
			{
				name:      "consumer in the tenant creates",
				caller:    consumerCaller(),
				kid:       fixtureKid,
				provider:  fixtureProvider,
				wantAllow: true,
			},
			{
				name:       "the owning provider does not create",
				caller:     providerCaller(),
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
			{
				name:       "org admin does not create",
				caller:     orgAdminCaller(),
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
			{
				name:       "platform support does not create",
				caller:     platformCaller(),
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
			{
				name:       "hybrid consumer+provider identity is not a consumer",
				caller:     withProvider(consumerCaller(), fixtureProvider),
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
			{
				name:       "consumer with no server-derived consumer id",
				caller:     withoutConsumer(consumerCaller()),
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
			{
				name:       "caller scope differs from the request scope",
				caller:     consumerCaller(),
				kid:        fixtureOtherKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenTenantMismatch,
			},
			{
				name:       "unauthenticated",
				caller:     Caller{},
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusUnauthorized,
				wantCode:   CodeAuthRequired,
			},
			{
				name:       "caller carries no tenant scope",
				caller:     withoutKid(consumerCaller()),
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenTenantMismatch,
			},
			{
				name:       "caller carries no attributable sub",
				caller:     withoutUser(consumerCaller()),
				kid:        fixtureKid,
				provider:   fixtureProvider,
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenRole,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := AuthorizeCreate(tc.caller, tc.kid, tc.provider)
				if d.Allow != tc.wantAllow {
					t.Fatalf("Allow = %v, want %v (decision %+v)", d.Allow, tc.wantAllow, d)
				}
				if tc.wantAllow {
					assertNoDenial(t, d)
					return
				}
				assertDenied(t, d, tc.wantStatus, tc.wantCode)
			})
		}
	})

	t.Run("read", func(t *testing.T) {
		cases := []struct {
			name       string
			caller     Caller
			wantAllow  bool
			auditRead  bool
			wantStatus int
			wantCode   string
		}{
			{name: "owning consumer reads", caller: consumerCaller(), wantAllow: true},
			{name: "owning provider reads", caller: providerCaller(), wantAllow: true},
			{name: "org admin of the booking's org reads", caller: orgAdminCaller(), wantAllow: true},
			{
				name:      "platform support reads same-kid and owes an audit log",
				caller:    platformCaller(),
				wantAllow: true,
				auditRead: true,
			},
			{
				name:       "another consumer does not read",
				caller:     otherConsumerCaller(),
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenNotOwningParty,
			},
			{
				name:       "another provider does not read",
				caller:     otherProviderCaller(),
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenNotOwningParty,
			},
			{
				name: "org admin of another org does not read",
				caller: func() Caller {
					c := orgAdminCaller()
					c.OrgID = fixtureOtherOrg
					return c
				}(),
				wantStatus: StatusForbidden,
				wantCode:   CodeForbiddenOrgMismatch,
			},
			{
				name:       "unauthenticated",
				caller:     Caller{},
				wantStatus: StatusUnauthorized,
				wantCode:   CodeAuthRequired,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := AuthorizeRead(tc.caller, held)
				if d.Allow != tc.wantAllow {
					t.Fatalf("Allow = %v, want %v (decision %+v)", d.Allow, tc.wantAllow, d)
				}
				if d.AuditRead != tc.auditRead {
					t.Errorf("AuditRead = %v, want %v", d.AuditRead, tc.auditRead)
				}
				if tc.wantAllow {
					assertNoDenial(t, d)
					return
				}
				assertDenied(t, d, tc.wantStatus, tc.wantCode)
			})
		}
	})

	t.Run("a cross-tenant row reaching the enforcer is refused as cross-tenant", func(t *testing.T) {
		// Defence in depth for the store layer: the endpoints cannot reach
		// these cells (the store's tenant scope answers 404 first), but an
		// adapter that leaked another tenant's row must still be refused
		// here — and refused as CROSS-TENANT rather than as a confusing
		// not-owning-party, which is what makes the leak diagnosable.
		foreign := held
		foreign.Kid = fixtureOtherKid
		for _, caller := range []Caller{providerCaller(), consumerCaller(), orgAdminCaller(), platformCaller()} {
			d := AuthorizeProviderTransition(caller, foreign, "confirm")
			if d.Allow {
				t.Errorf("%s role: a cross-tenant row was allowed", caller.Role)
				continue
			}
			if d.Reason != "cross-tenant" {
				t.Errorf("%s role: reason = %q, want cross-tenant", caller.Role, d.Reason)
			}
			if d.Code != CodeForbiddenCrossTenant {
				t.Errorf("%s role: code = %q, want %s", caller.Role, d.Code, CodeForbiddenCrossTenant)
			}
			if d.Denial == nil {
				t.Errorf("%s role: cross-tenant refusal owed a denial payload", caller.Role)
			}
		}
		d := AuthorizeRead(providerCaller(), foreign)
		if d.Allow || d.Reason != "cross-tenant" {
			t.Errorf("read of a cross-tenant row: %+v, want a cross-tenant denial", d)
		}
	})

	t.Run("platform read is refused across tenants", func(t *testing.T) {
		otherTenant := held
		otherTenant.Kid = fixtureOtherKid
		d := AuthorizeRead(platformCaller(), otherTenant)
		if d.Allow || d.Reason != "cross-tenant" {
			t.Errorf("platform cross-tenant read: %+v, want a cross-tenant denial", d)
		}
	})

	t.Run("denial payloads carry no request-supplied authority", func(t *testing.T) {
		d := AuthorizeProviderTransition(otherProviderCaller(), held, "confirm")
		if d.Denial == nil {
			t.Fatal("a 403 produced no denial payload")
		}
		ev := *d.Denial
		if ev.Action != ActionTransitionDenied {
			t.Errorf("action = %q, want %q", ev.Action, ActionTransitionDenied)
		}
		if ev.ResourceType != ResourceTypeBooking {
			t.Errorf("resourceType = %q, want %q", ev.ResourceType, ResourceTypeBooking)
		}
		if ev.ResourceID != held.ID {
			t.Errorf("resourceID = %q, want the booking id %q", ev.ResourceID, held.ID)
		}
		if ev.ActorID != otherProviderCaller().UserID || ev.Role != string(RoleProvider) {
			t.Errorf("actor = %q/%q, want the authenticated caller", ev.ActorID, ev.Role)
		}
		if ev.Kid != fixtureKid {
			t.Errorf("kid = %q, want %q", ev.Kid, fixtureKid)
		}
		if ev.Status != StatusForbidden {
			t.Errorf("status = %d, want %d", ev.Status, StatusForbidden)
		}
	})

	t.Run("401 carries no denial payload", func(t *testing.T) {
		for _, d := range []Decision{
			AuthorizeCreate(Caller{}, fixtureKid, fixtureProvider),
			AuthorizeRead(Caller{}, held),
			AuthorizeProviderTransition(Caller{}, held, "confirm"),
		} {
			if d.Status != StatusUnauthorized {
				t.Errorf("status = %d, want 401", d.Status)
			}
			if d.Denial != nil {
				t.Errorf("401 carried a denial payload: %+v", *d.Denial)
			}
			// The decision may carry an internal reason for logs, but the
			// wire error must not: a 401 has no attributable actor to
			// record a reason against.
			apiErr := d.apiErr()
			if apiErr == nil || apiErr.Status != StatusUnauthorized || apiErr.Code != CodeAuthRequired {
				t.Errorf("apiErr = %v, want 401/%s", apiErr, CodeAuthRequired)
			}
			if apiErr.Reason != "" {
				t.Errorf("401 wire error carried reason %q", apiErr.Reason)
			}
		}
	})
}

func TestServerDerivedCanceller(t *testing.T) {
	t.Run("derives from the authenticated caller", func(t *testing.T) {
		got, err := ServerDerivedCanceller(consumerCaller())
		if err != nil {
			t.Fatalf("ServerDerivedCanceller: %v", err)
		}
		if got != consumerCaller().UserID {
			t.Errorf("canceller = %q, want the caller's tenant-local sub %q", got, consumerCaller().UserID)
		}
	})

	t.Run("refuses when nothing is attributable", func(t *testing.T) {
		for name, caller := range map[string]Caller{
			"unauthenticated": {},
			"no sub":          withoutUser(consumerCaller()),
			"no tenant scope": withoutKid(consumerCaller()),
		} {
			t.Run(name, func(t *testing.T) {
				if got, err := ServerDerivedCanceller(caller); err == nil {
					t.Errorf("ServerDerivedCanceller returned %q, want an error", got)
				}
			})
		}
	})

	t.Run("the provider may be the canceller too", func(t *testing.T) {
		// ADR-007 §2.3 gives CONFIRMED → CANCELLED a consumer trigger and
		// NO_SHOW → CANCELLED a system trigger; whoever drives it, the
		// recorded actor is the authenticated caller's own sub.
		got, err := ServerDerivedCanceller(providerCaller())
		if err != nil {
			t.Fatalf("ServerDerivedCanceller: %v", err)
		}
		if got != providerCaller().UserID {
			t.Errorf("canceller = %q, want %q", got, providerCaller().UserID)
		}
	})
}

func TestEmitDenial(t *testing.T) {
	t.Run("records 403 and 422, ignores allow and 401", func(t *testing.T) {
		sink := &RecordingDenialSink{}
		deny := AuthorizeProviderTransition(otherProviderCaller(), heldForTest(), "confirm")
		EmitDenial(sink, deny)
		if sink.Count() != 1 {
			t.Fatalf("recorded %d denials, want 1", sink.Count())
		}
		if sink.Events[0].Reason != deny.Reason {
			t.Errorf("recorded reason = %q, want %q", sink.Events[0].Reason, deny.Reason)
		}

		EmitDenial(sink, Decision{Allow: true, Status: 200})
		EmitDenial(sink, AuthorizeRead(Caller{}, heldForTest()))
		if sink.Count() != 1 {
			t.Errorf("recorded %d denials, want 1 (allow and 401 emit nothing)", sink.Count())
		}
	})

	t.Run("nil sink and nil decision are safe", func(t *testing.T) {
		EmitDenial(nil, AuthorizeRead(Caller{}, heldForTest()))
		EmitDenial(&RecordingDenialSink{}, Decision{Allow: false, Status: StatusForbidden})
	})
}

func TestRequireDecision(t *testing.T) {
	t.Run("an empty decision is a bug, not a permit", func(t *testing.T) {
		apiErr, err := requireDecision(Decision{})
		if err == nil {
			t.Fatal("a zero Decision produced no error")
		}
		if apiErr != nil {
			t.Errorf("a zero Decision produced a wire error %v", apiErr)
		}
	})

	t.Run("allow produces nothing", func(t *testing.T) {
		apiErr, err := requireDecision(Decision{Allow: true, Status: 200})
		if err != nil || apiErr != nil {
			t.Errorf("allow produced (%v, %v), want (nil, nil)", apiErr, err)
		}
	})
}

func TestCallerContext(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		ctx := WithCaller(t.Context(), consumerCaller())
		got, ok := CallerFromContext(ctx)
		if !ok {
			t.Fatal("caller not found in context")
		}
		if got.UserID != consumerCaller().UserID || got.ConsumerID != fixtureConsumer {
			t.Errorf("caller = %+v, want the injected caller", got)
		}
	})
	t.Run("absent or nil context", func(t *testing.T) {
		if _, ok := CallerFromContext(t.Context()); ok {
			t.Error("a context without a caller reported one")
		}
		if _, ok := CallerFromContext(nil); ok { //nolint:staticcheck // exercising the nil-context guard on purpose
			t.Error("a nil context reported a caller")
		}
	})
}

// helper builders for the negative cells

func heldForTest() Record {
	return Record{
		ID:         "bk-1",
		Kid:        fixtureKid,
		OrgID:      fixtureOrg,
		ProviderID: fixtureProvider,
		ConsumerID: fixtureConsumer,
		Status:     StatusHeld,
	}
}

func withProvider(c Caller, providerID string) Caller {
	c.ProviderID = providerID
	return c
}

func withoutConsumer(c Caller) Caller {
	c.ConsumerID = ""
	return c
}

func withoutKid(c Caller) Caller {
	c.Kid = ""
	return c
}

func withoutUser(c Caller) Caller {
	c.UserID = ""
	return c
}

// assertDenied checks the refusal half of a Decision: the wire status and
// code, plus the audit payload every 403 owes.
func assertDenied(t *testing.T, d Decision, wantStatus int, wantCode string) {
	t.Helper()
	if d.Status != wantStatus {
		t.Errorf("status = %d, want %d", d.Status, wantStatus)
	}
	if wantCode != "" && d.Code != wantCode {
		t.Errorf("code = %q, want %q", d.Code, wantCode)
	}
	if d.Status == StatusUnauthorized {
		if d.Denial != nil {
			t.Error("a 401 carried a denial payload")
		}
		return
	}
	if d.Denial == nil {
		t.Fatal("a 403/422 decision carried no denial payload")
	}
	if d.Denial.Status != wantStatus {
		t.Errorf("denial status = %d, want %d", d.Denial.Status, wantStatus)
	}
	if d.Reason == "" {
		t.Error("a denial carried no machine reason code")
	}
	if d.Message == "" {
		t.Error("a denial carried no caller-safe message")
	}
}

// assertNoDenial checks that an allowing decision owes no audit payload
// (a terminal state and an allowed read emit nothing here).
func assertNoDenial(t *testing.T, d Decision) {
	t.Helper()
	if d.Denial != nil {
		t.Errorf("an allowing decision carried a denial payload: %+v", *d.Denial)
	}
	if d.Message != "" {
		t.Errorf("an allowing decision carried a refusal message %q", d.Message)
	}
}
