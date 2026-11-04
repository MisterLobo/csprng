package authz

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestPartyRowWriterSourceGate is the TKT-208c AC-5 arm D pin: the
// S4-pattern source gate over the EXACT file set this lane lands.
// It does not run the writer (the scratch-venue enrollment proof is
// the behavioural arm); it pins, at the source level, the three
// unlinkability properties a behavioural test cannot keep honest on
// its own:
//
//  1. The party inserts name ONLY tenant tables (consumers /
//     providers, unqualified — the tenant-scoped handle is the
//     boundary) and NEVER a shared table (public.*) — the schema
//     scope discipline the whole file holds.
//  2. The party inserts carry NO email / email_lookup column and NO
//     L3 column — the TKT-208b guard's writer-side half.
//  3. The dropped users.display_name is really gone from the
//     ceremony writer (insertTenantUserSQL names no display_name),
//     and both party inserts are referenced INSIDE
//     ensureTenantIdentityTx's span — the same-transaction proof at
//     source level (a party insert wired into any other function
//     would fail this gate, which is exactly the detach the
//     behavioural proof cannot see).
func TestPartyRowWriterSourceGate(t *testing.T) {
	db := newFakeBunDB(t)
	render := func(raw string, args ...any) string {
		t.Helper()
		buf, err := db.NewRaw(raw, args...).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("AppendQuery: %v", err)
		}
		return strings.ToLower(string(buf))
	}

	party := map[string]string{
		"consumer party insert": render(insertConsumerPartyRowSQL, uuid.New(), "Alice"),
		"provider party insert": render(insertProviderPartyRowSQL, uuid.New(), "p_0123456789ab", "Alice"),
	}
	for name, sql := range party {
		for _, banned := range []string{"public.users", "public.memberships", "public.opaque_records", "public.invitations", "public.", "email", "l3"} {
			if strings.Contains(sql, banned) {
				t.Errorf("%s reaches/bans %q (party rows: tenant tables only, no email, no L3):\n%s", name, banned, sql)
			}
		}
	}
	if !strings.Contains(party["consumer party insert"], "into consumers") ||
		!strings.Contains(party["consumer party insert"], "user_id") ||
		!strings.Contains(party["consumer party insert"], "on conflict (user_id) do nothing") {
		t.Errorf("consumer party insert shape (into consumers + user_id + idempotent conflict):\n%s", party["consumer party insert"])
	}
	if !strings.Contains(party["provider party insert"], "into providers") ||
		!strings.Contains(party["provider party insert"], "user_id") ||
		!strings.Contains(party["provider party insert"], "on conflict (user_id) do nothing") {
		t.Errorf("provider party insert shape (into providers + user_id + idempotent conflict):\n%s", party["provider party insert"])
	}

	// The ceremony writer no longer writes the dropped column.
	userSQL := render(insertTenantUserSQL, uuid.New())
	if strings.Contains(userSQL, "display_name") {
		t.Errorf("insertTenantUserSQL still writes display_name (Q3 DROP must ride this commit):\n%s", userSQL)
	}

	// Same-transaction source pin: both party inserts are referenced
	// inside ensureTenantIdentityTx's span in tenant_identity_bun.go.
	src, err := os.ReadFile("tenant_identity_bun.go")
	if err != nil {
		t.Fatalf("read tenant_identity_bun.go: %v", err)
	}
	text := string(src)
	coreIdx := strings.Index(text, "func ensureTenantIdentityTx")
	if coreIdx < 0 {
		t.Fatal("ensureTenantIdentityTx not found in tenant_identity_bun.go")
	}
	span := text[coreIdx:]
	for _, constName := range []string{"insertConsumerPartyRowSQL", "insertProviderPartyRowSQL"} {
		if !strings.Contains(span, constName) {
			t.Errorf("ensureTenantIdentityTx does not reference %s — the party row would not land in the ceremony transaction", constName)
		}
	}
	// The role dispatch itself: consumer → consumers, provider /
	// independent → providers, everything else → no party row.
	for _, want := range []string{"case RoleConsumer:", "case RoleProvider, RoleIndependent:"} {
		if !strings.Contains(span, want) {
			t.Errorf("ensureTenantIdentityTx missing role dispatch %q", want)
		}
	}
}
