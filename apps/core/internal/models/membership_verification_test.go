package models

import (
	"reflect"
	"strings"
	"testing"
)

// TKT-103e hermetic tests for the verification columns on the
// tenant-scoped membership row (models.TenantMembership). No database is
// opened: the column set is asserted from the struct's own Bun tags, and
// model≡SQL equality is proved by the tenant-model parity gate
// (TestTenantModelsParityWithTenantTemplate in internal/provision, whose
// named migration list carries 000043_membership_verification_columns).

// TestTenantMembershipVerificationColumnsExist asserts TenantMembership
// exposes exactly the six ruled verification columns — verification_status,
// verified_at, verification_expires_at, verified_by, rejection_reason and
// verified_requirement_list (the sixth per ADR-038 D6h) — each NULLABLE:
// no `notnull` tag, so a membership that predates verification carries no
// value (NULL means "never went through the gate").
func TestTenantMembershipVerificationColumnsExist(t *testing.T) {
	want := []string{
		"verification_status",
		"verified_at",
		"verification_expires_at",
		"verified_by",
		"rejection_reason",
		"verified_requirement_list",
	}
	typ := reflect.TypeOf(TenantMembership{})
	byColumn := map[string]string{}
	for i := 0; i < typ.NumField(); i++ {
		tag := typ.Field(i).Tag.Get("bun")
		if tag == "" {
			continue
		}
		col := strings.TrimSpace(strings.Split(tag, ",")[0])
		if col != "" {
			byColumn[col] = tag
		}
	}
	for _, col := range want {
		tag, ok := byColumn[col]
		if !ok {
			t.Errorf("TenantMembership missing verification column %q", col)
			continue
		}
		for _, opt := range strings.Split(tag, ",") {
			if strings.TrimSpace(opt) == "notnull" {
				t.Errorf("verification column %q must be nullable (bun tag %q carries notnull)", col, tag)
			}
		}
	}
}

// TestTenantMembershipStillInTenantModels pins the registration: the
// column add required no new model and no new registry entry, so
// TenantMembership stays registered in TenantModels() exactly once, and
// neither registry changed size in this slice.
func TestTenantMembershipStillInTenantModels(t *testing.T) {
	target := reflect.TypeOf((*TenantMembership)(nil))
	found := 0
	for _, m := range TenantModels() {
		if reflect.TypeOf(m) == target {
			found++
		}
	}
	if found != 1 {
		t.Errorf("TenantMembership registered %d times in TenantModels(), want exactly 1", found)
	}
	if got := len(TenantModels()); got != 34 {
		t.Errorf("TenantModels() has %d entries, want 34 (TKT-103g: +policy_overrides; TKT-331a: +provider_evidence_submissions; TKT-331e: +provider_redemption_tokens; TKT-367: +provider_activation_outbox; TKT-316n: +price_changes +mint_dedup_ledger; TKT-316r: +market_wrapped_api_key; TKT-316o: +first_admin_passports +first_admin_passport_invites +walk_positions; TKT-207aa: +booking_confirmed_outbox; TKT-207ab: +live_session_trigger_job)", got)
	}
	if got := len(PublicModels()); got != 20 {
		t.Errorf("PublicModels() has %d entries, want 20 (TKT-365b: +Plan additive PublicModels() registration; TKT-367; TKT-365d: +PlanManifest; TKT-316n: +MarketTemplate +MintOutbox; TKT-316s: +MarketTransitVerdict; TKT-316i: +WebhookEndpoint +WebhookEvent; TKT-316z/000059: +PlanPrices)", got)
	}
}
