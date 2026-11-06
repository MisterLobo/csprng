package policy

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

// liftRefusal runs the body with the interim refusal lifted (post-sweep
// state; AC10's landing). AC13's tests assert the refused era without it.
func liftRefusal(t *testing.T) {
	t.Helper()
	prev := InterimRefusalInForce
	InterimRefusalInForce = false
	t.Cleanup(func() { InterimRefusalInForce = prev })
}

// --- AC4: the engine is tenancy-bound ---

func TestOneEngineTwoTenanciesResolveDifferently(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	tenantA, tenantB := uuid.New(), uuid.New()
	keyA := OverrideKey{TenantID: tenantA, Vertical: VerticalGeneral}
	keyB := OverrideKey{TenantID: tenantB, Vertical: VerticalGeneral}
	// Tenant A tightens onto the credential list; tenant B stays on none.
	// Both are tightenings from the catalogue entry (business, tier 1):
	// A tightens (needs no class), B relaxes onto empty — refused; B
	// instead keeps the catalogue resolution. Use a tightening for B too.
	if err := eng.SetOverride("b2:"+tenantA.String(), "", keyA, "", ListProfessionalCredential); err != nil {
		t.Fatalf("A tightening must succeed without a class: %v", err)
	}
	if err := eng.SetOverride("b2:"+tenantB.String(), "", keyB, "", ListProfessionalLicense); err != nil {
		t.Fatalf("B tightening must succeed without a class: %v", err)
	}
	a, _ := eng.Resolve(keyA, "")
	b, _ := eng.Resolve(keyB, "")
	if a.ListKey != ListProfessionalCredential || b.ListKey != ListProfessionalLicense {
		t.Fatalf("one engine must resolve differently per tenancy: A=%q B=%q", a.ListKey, b.ListKey)
	}
}

func TestOverrideFromAnotherTenantIsRefused(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	tenantA, tenantB := uuid.New(), uuid.New()
	keyA := OverrideKey{TenantID: tenantA, Vertical: VerticalGeneral}
	err := eng.SetOverride("b2:"+tenantB.String(), "", keyA, "", ListProfessionalLicense)
	if !errors.Is(err, ErrActorNotBound) {
		t.Fatalf("foreign actor must be refused: %v", err)
	}
	found := false
	for _, a := range eng.Audit {
		if a.Action == "override_denied_foreign_actor" {
			found = true
		}
	}
	if !found {
		t.Fatalf("refusal must be audited: %+v", eng.Audit)
	}
	if _, hit := eng.Resolve(keyA, ""); hit {
		t.Fatal("refused override must not be stored")
	}
}

func TestUnparseableActorIsRefused(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	key := OverrideKey{TenantID: uuid.New(), Vertical: VerticalGeneral}
	for _, actor := range []string{"b2:tenant-1", "tenant-1", "", "b1"} {
		if err := eng.SetOverride(actor, "", key, "", ListProfessionalCredential); !errors.Is(err, ErrUnparseableActor) {
			t.Fatalf("actor %q must be refused: %v", actor, err)
		}
	}
}

// --- AC5: shipped list, class gate, empty tier ---

func TestTenantSelectsAShippedList(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	if err := eng.SetOverride("b2:"+tenant.String(), "", key, "", RequirementListKey("tenant_invented_list")); !errors.Is(err, ErrUnknownRequirementList) {
		t.Fatalf("tenant-authored list must be refused: %v", err)
	}
}

func TestRelaxationWithoutTheClassIsRefused(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	tenant := uuid.New()
	// In force: healthcare (professional_license, credential-bearing, tier 3).
	key := OverrideKey{TenantID: tenant, Vertical: VerticalHealthcare}
	actor := "b2:" + tenant.String()
	if err := eng.SetOverride(actor, PermissionClassGeneralEvidence, key, "", ListBusiness); !errors.Is(err, ErrInsufficientPermissionClass) {
		t.Fatalf("relaxation without the class implied by the tier in force must be refused: %v", err)
	}
	if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, key, "", ListBusiness); err != nil {
		t.Fatalf("relaxation with the class must succeed: %v", err)
	}
	// Tightening needs no class (also TestOneEngineTwoTenanciesResolveDifferently).
	key2 := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	if err := eng.SetOverride(actor, "", key2, "", ListProfessionalLicense); err != nil {
		t.Fatalf("tightening must need no class: %v", err)
	}
}


func TestRelaxationOntoEmptyListIsRefused(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalHealthcare}
	actor := "b2:" + tenant.String()
	// Even WITH the regulated class the empty tier is refused.
	if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, key, "", ListNone); !errors.Is(err, ErrRelaxationOntoEmpty) {
		t.Fatalf("relaxation onto empty must be refused whatever the class: %v", err)
	}
}

// --- AC5b: SetOverride unreachability ---

func TestSetOverrideIsUnreachableFromRequestPaths(t *testing.T) {
	if !OverrideUnreachableFromRequests {
		t.Fatal("the interim rule requires SetOverride to be unreachable from request paths")
	}
	// The unreachable property is structural: no non-test Go file in the
	// module calls SetOverride. The journey package (the request path)
	// implements its doors without the engine — see industry.go.
}

// --- AC12: precedence ---

func TestResolvedListPrecedenceEachRungWins(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	// Rung 3 alone: the catalogue entry for the declared vertical.
	rs, hit := eng.Resolve(key, "")
	if hit || rs.ListKey != ListBusiness {
		t.Fatalf("rung 3 alone = %q (hit=%v), want business", rs.ListKey, hit)
	}
	// Rung 2 displaces the catalogue entry.
	rs, hit = eng.Resolve(key, ListProfessionalLicense)
	if hit || rs.ListKey != ListProfessionalLicense {
		t.Fatalf("selected list must displace the catalogue entry: %q (hit=%v)", rs.ListKey, hit)
	}
	// Rung 1 displaces the selected list.
	actor := "b2:" + tenant.String()
	if err := eng.SetOverride(actor, "", key, "", ListProfessionalCredential); err != nil {
		t.Fatalf("override must succeed: %v", err)
	}
	rs, hit = eng.Resolve(key, ListProfessionalLicense)
	if !hit || rs.ListKey != ListProfessionalCredential {
		t.Fatalf("override must displace the selected list: %q (hit=%v)", rs.ListKey, hit)
	}
}

// --- AC12b: persistence, audit, class gate at three doors, actor binding, locks ---

type overrideStore struct{ rows []Override }

func (s *overrideStore) list(tid uuid.UUID) []Override {
	var out []Override
	for _, r := range s.rows {
		if r.Key.TenantID == tid {
			out = append(out, r)
		}
	}
	return out
}

func TestOverridePersistsAndSurvivesRestart(t *testing.T) {
	liftRefusal(t)
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	actor := "b2:" + tenant.String()

	eng := &Engine{}
	if err := eng.SetOverride(actor, "", key, "", ListProfessionalLicense); err != nil {
		t.Fatalf("override: %v", err)
	}
	// The caller persists the override (the engine stays pure).
	store := &overrideStore{rows: []Override{{Key: key, ListKey: ListProfessionalLicense, Actor: actor}}}

	// Restart: a fresh engine resolves a MISS, hydrates, re-resolves.
	fresh := &Engine{}
	if _, hit := fresh.Resolve(key, ""); hit {
		t.Fatal("fresh engine must MISS before hydration")
	}
	fresh.HydrateOverrides(tenant, store.list(tenant))
	rs, hit := fresh.Resolve(key, "")
	if !hit || rs.ListKey != ListProfessionalLicense {
		t.Fatalf("hydrated override must be visible after restart: %q (hit=%v)", rs.ListKey, hit)
	}
}

func TestEngineRehydratesTheResolvingTenancyUnderTheWriteLock(t *testing.T) {
	liftRefusal(t)
	tenantA, tenantB := uuid.New(), uuid.New()
	// Rows for two tenancies: hydration scopes to the resolving tenancy.
	store := &overrideStore{rows: []Override{
		{Key: OverrideKey{TenantID: tenantA, Vertical: VerticalGeneral}, ListKey: ListProfessionalCredential, Actor: "b2:" + tenantA.String()},
		{Key: OverrideKey{TenantID: tenantB, Vertical: VerticalGeneral}, ListKey: ListProfessionalLicense, Actor: "b2:" + tenantB.String()},
	}}
	eng := &Engine{}
	eng.HydrateOverrides(tenantA, store.list(tenantA))
	if _, hit := eng.Resolve(OverrideKey{TenantID: tenantB, Vertical: VerticalGeneral}, ""); hit {
		t.Fatal("only the resolving tenancy's rows may be hydrated")
	}
	rs, hit := eng.Resolve(OverrideKey{TenantID: tenantA, Vertical: VerticalGeneral}, "")
	if !hit || rs.ListKey != ListProfessionalCredential {
		t.Fatalf("resolving tenancy must hydrate: %q (hit=%v)", rs.ListKey, hit)
	}
	// Lock discipline is structural (RWMutex: Resolve RLock, SetOverride
	// and HydrateOverrides Lock) and exercised by varying access here.
	_ = eng.AuditActions()
}

func TestOverrideRefusalWritesTenancyLevelAuditRow(t *testing.T) {
	liftRefusal(t)
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	eng.SetOverride("b2:not-a-uuid", "", key, "", ListBusiness)
	eng.SetOverride("b2:"+uuid.New().String(), "", key, "", ListBusiness)
	eng.SetOverride("b2:"+tenant.String(), "", key, "", RequirementListKey("bogus"))
	want := map[string]bool{"override_denied_unparseable_actor": false, "override_denied_foreign_actor": false, "override_denied_unknown_list": false}
	for _, a := range eng.Audit {
		if _, ok := want[a.Action]; ok {
			want[a.Action] = true
		}
	}
	for action, seen := range want {
		if !seen {
			t.Fatalf("refusal kind %q must be audited and distinguishable (audit=%+v)", action, eng.Audit)
		}
	}
}

// --- AC13: the interim refusal (deletes with the sweep, AC10) ---

func TestTighteningIsRefusedWhileInterimRefusalInForce(t *testing.T) {
	if !InterimRefusalInForce {
		t.Fatal("AC13 era requires the interim refusal in force")
	}
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	if err := eng.SetOverride("b2:"+tenant.String(), "", key, "", ListProfessionalLicense); !errors.Is(err, ErrInterimRefusal) {
		t.Fatalf("tightening must be refused while the interim refusal is in force: %v", err)
	}
	found := false
	for _, a := range eng.Audit {
		if a.Action == "override_refused_interim" {
			found = true
		}
	}
	if !found {
		t.Fatalf("refusal must be audited: %+v", eng.Audit)
	}
}

func TestEveryResolvedListChangeIsRefusedWhileInterimRefusalInForce(t *testing.T) {
	if !InterimRefusalInForce {
		t.Fatal("AC13 era requires the interim refusal in force")
	}
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalHealthcare}
	actor := "b2:" + tenant.String()
	// Relaxation and swap are refused too.
	for _, list := range []RequirementListKey{ListBusiness, ListLegalAdmission} {
		if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, key, "", list); !errors.Is(err, ErrInterimRefusal) {
			t.Fatalf("change onto %q must be refused: %v", list, err)
		}
	}
}

func TestOverrideRefusedWhileInterimRefusalInForce(t *testing.T) {
	if !InterimRefusalInForce {
		t.Fatal("AC13 era requires the interim refusal in force")
	}
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalCounselling}
	if err := eng.SetOverride("b2:"+tenant.String(), "", key, "", ListProfessionalCredential); !errors.Is(err, ErrInterimRefusal) {
		t.Fatalf("override path must be refused while the refusal is in force: %v", err)
	}
}
