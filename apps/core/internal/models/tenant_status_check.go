// TKT-368b / ADR-011a D4 / ADR-049a D10 — the Go-first source of truth for
// the tenants.status closed vocabulary and its CHECK constraint.
//
// Bun v1.2.18 cannot render a CHECK constraint from struct tags (there is no
// `check:` tag option; see the parity test's own note at
// internal/provision/tenant_tables_test.go and the 000030 precedent), so —
// exactly as for the bookings exclusion constraint — the vocabulary is a
// Go-owned descriptor and the migration SQL is the VERBATIM output of its
// renderer. Nothing in the .sql pair is independently authored: the renderer
// is single-sourced here, consumed by the migration and asserted byte-for-byte
// by TestTenantStatusCheckVocabulary.
package models

import (
	"fmt"
	"strings"
)

// TenantStatusCheckConstraint is the stable CHECK name first minted at
// 000006_tenant_journey_checks.up.sql. The widening DROPs and re-ADDs under
// this same name; 000006's bytes are never edited.
const TenantStatusCheckConstraint = "tenants_status_journey_chk"

// headTenantStatuses are the seven frozen TKT-049 values landed at 000006.
var headTenantStatuses = []string{
	"wizard_in_progress",
	"provisioning",
	"active",
	"provisioning_failed",
	"suspended",
	"deleted",
	"abandoned",
}

// addedTenantStatuses are the five values the widening adds: the four
// ADR-011a D3/D11 tokens plus ADR-049a D8's payment_failed. The order is
// fixed and is the order the renderer emits.
var addedTenantStatuses = []string{
	"pending",
	"pending_accept",
	"waiting_for_payment",
	"past_due",
	"payment_failed",
}

// TenantStatusVocabulary is the effective 12-value CHECK vocabulary
// (seven HEAD values + five added). Callers must treat the returned slice as
// read-only; a copy is returned so a consumer cannot mutate the descriptor.
func TenantStatusVocabulary() []string {
	out := make([]string, 0, len(headTenantStatuses)+len(addedTenantStatuses))
	out = append(out, headTenantStatuses...)
	out = append(out, addedTenantStatuses...)
	return out
}

// headTenantStatusVocabulary is the seven-value rollback vocabulary.
func headTenantStatusVocabulary() []string {
	out := make([]string, len(headTenantStatuses))
	copy(out, headTenantStatuses)
	return out
}

func renderStatusIN(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = "        '" + value + "'"
	}
	return strings.Join(quoted, ",\n")
}

func renderStatusCheckAdd(values []string) string {
	return fmt.Sprintf(
		"ALTER TABLE public.tenants ADD CONSTRAINT %s CHECK (\n"+
			"    status IN (\n%s\n    )\n"+
			");\n",
		TenantStatusCheckConstraint,
		renderStatusIN(values),
	)
}

// RenderTenantStatusCheckWideningUp renders the additive DROP + re-ADD that
// widens tenants_status_journey_chk to twelve values. No column, no table.
func RenderTenantStatusCheckWideningUp() string {
	return "ALTER TABLE public.tenants DROP CONSTRAINT IF EXISTS " +
		TenantStatusCheckConstraint + ";\n" +
		renderStatusCheckAdd(TenantStatusVocabulary())
}

// RenderTenantStatusCheckWideningDown renders the rollback: the same DROP +
// re-ADD restoring the seven-value HEAD vocabulary. Rows written in any of
// the five added values make the re-ADD fail loudly (no silent data rewrite).
func RenderTenantStatusCheckWideningDown() string {
	return "ALTER TABLE public.tenants DROP CONSTRAINT IF EXISTS " +
		TenantStatusCheckConstraint + ";\n" +
		renderStatusCheckAdd(headTenantStatusVocabulary())
}
