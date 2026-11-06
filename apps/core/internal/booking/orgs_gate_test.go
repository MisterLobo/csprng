package booking

// TKT-317 acceptance tests for the booking-gate relaxation (AC8, AC9):
// both layers (Service.Create and SagaService.ReserveSlot) refuse iff
// !provider.Active; OrgID == "" is admitted as the legitimate
// independent state (ADR-038a). Hermetic over MemoryStore, following
// the fixture_test.go / saga_test.go seams.

import (
	"context"
	"errors"
	"testing"
)

// TestIndependentBookableAtBothLayers (AC8): an independent provider
// (org_id = NULL, status = 'active') is admitted at the service layer
// and at the saga layer.
func TestIndependentBookableAtBothLayers(t *testing.T) {
	// Service layer.
	f := newFixture(t)
	f.store.PutProvider(ProviderRef{ID: "prov-independent", OrgID: "", Active: true})
	in := f.createInput()
	in.ProviderID = "prov-independent"
	view, apiErr := f.svc.Create(context.Background(), consumerCaller(), in)
	if apiErr != nil {
		t.Fatalf("Service.Create independent: %v", apiErr)
	}
	if view.OrgID != "" {
		t.Fatalf("Service.Create independent view OrgID = %q, want empty (carried, never invented)", view.OrgID)
	}

	// Saga layer.
	sf := newSagaFixture(t)
	sf.store.PutProvider(ProviderRef{ID: "prov-independent", OrgID: "", Active: true})
	args := sf.args()
	args.ProviderID = "prov-independent"
	res, err := sf.saga.ReserveSlot(context.Background(), args)
	if err != nil {
		t.Fatalf("SagaService.ReserveSlot independent: %v", err)
	}
	if !res.SlotHeld {
		t.Fatal("SagaService.ReserveSlot independent: SlotHeld = false, want true")
	}
}

// TestInactiveRefusedRegardlessOfOrg (AC9): an inactive provider is
// refused at both layers regardless of org affiliation — with an org
// and as an independent.
func TestInactiveRefusedRegardlessOfOrg(t *testing.T) {
	for _, tc := range []struct {
		name       string
		providerID string
		orgID      string
	}{
		{"with org", "prov-inactive-org", fixtureOrg},
		{"independent", "prov-inactive-ind", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Service layer: CodeProviderInactive.
			f := newFixture(t)
			f.store.PutProvider(ProviderRef{ID: tc.providerID, OrgID: tc.orgID, Active: false})
			in := f.createInput()
			in.ProviderID = tc.providerID
			if _, apiErr := f.svc.Create(context.Background(), consumerCaller(), in); apiErr == nil {
				t.Fatal("Service.Create inactive: succeeded, want refusal")
			} else if apiErr.Code != CodeProviderInactive {
				t.Fatalf("Service.Create inactive code = %q, want %q", apiErr.Code, CodeProviderInactive)
			}

			// Saga layer: ErrTargetProviderUnavailable.
			sf := newSagaFixture(t)
			sf.store.PutProvider(ProviderRef{ID: tc.providerID, OrgID: tc.orgID, Active: false})
			args := sf.args()
			args.ProviderID = tc.providerID
			if _, err := sf.saga.ReserveSlot(context.Background(), args); !errors.Is(err, ErrTargetProviderUnavailable) {
				t.Fatalf("SagaService.ReserveSlot inactive err = %v, want ErrTargetProviderUnavailable", err)
			}
		})
	}
}
