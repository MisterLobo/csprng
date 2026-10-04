package s5split

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Hermetic input-gate tests (no venue): the plan validator refuses
// shapeless input before the run touches any database.

func validPlan() Plan {
	return Plan{
		RunID:          "rehearsal-001",
		MachineScopes:  []uuid.UUID{uuid.MustParse("33333333-3333-4333-8333-333333333333")},
		VaultPurgeSubs: []string{"vault:v1:ZGVhZA=="},
		SeedDoubleSubs: []string{"seed-alice@example.com"},
		SeedDoubleUserIDs: []uuid.UUID{
			uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		},
		Splits: []PersonSplit{
			{
				Email:      "alice@example.org",
				AnchorID:   uuid.MustParse("22222222-2222-2222-2222-222222222222"),
				LegacySubs: []string{"alice@example.org"},
				Tenancies: []TenancySplit{
					{Slug: "acme", Verifier: []byte("envelope-acme")},
					{Slug: "globex", Verifier: []byte("envelope-globex")},
				},
			},
		},
	}
}

func TestValidatePlanAcceptsWellFormed(t *testing.T) {
	if err := validatePlan(validPlan()); err != nil {
		t.Fatalf("validatePlan: %v", err)
	}
}

func TestValidatePlanRefusals(t *testing.T) {
	cases := map[string]func(Plan) Plan{
		"empty run id": func(p Plan) Plan { p.RunID = ""; return p },
		"vacuous plan": func(p Plan) Plan {
			p.VaultPurgeSubs, p.SeedDoubleSubs, p.SeedDoubleUserIDs, p.Splits = nil, nil, nil, nil
			return p
		},
		"machine lists without scopes": func(p Plan) Plan { p.MachineScopes = nil; return p },
		"vault sub without prefix":     func(p Plan) Plan { p.VaultPurgeSubs = []string{"not-a-vault-row"}; return p },
		"duplicate sub across lists": func(p Plan) Plan {
			p.SeedDoubleSubs = []string{"vault:v1:ZGVhZA=="}
			return p
		},
		"nil seed-double user": func(p Plan) Plan { p.SeedDoubleUserIDs = []uuid.UUID{uuid.Nil}; return p },
		"nil anchor":           func(p Plan) Plan { p.Splits[0].AnchorID = uuid.Nil; return p },
		"unnormalized email":   func(p Plan) Plan { p.Splits[0].Email = " Alice@Example.ORG "; return p },
		"no legacy subs":       func(p Plan) Plan { p.Splits[0].LegacySubs = nil; return p },
		"no tenancies":         func(p Plan) Plan { p.Splits[0].Tenancies = nil; return p },
		"empty verifier": func(p Plan) Plan {
			p.Splits[0].Tenancies[0].Verifier = nil
			return p
		},
	}
	for name, mutate := range cases {
		if err := validatePlan(mutate(validPlan())); err == nil {
			t.Errorf("%s: validatePlan accepted shapeless input", name)
		} else if !strings.HasPrefix(err.Error(), "s5split: ") {
			t.Errorf("%s: error %q is not namespaced to the procedure", name, err)
		}
	}
}
