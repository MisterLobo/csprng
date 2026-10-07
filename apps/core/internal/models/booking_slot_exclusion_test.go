package models

// TKT-213 hermetic tests for the bookings single-winner slot exclusion
// (the renderer/registry half of the seam; the vocabulary half lives in
// internal/booking/slot_exclusion_test.go because `models` cannot import
// `booking`).
//
// Live-Postgres enforcement — the constraint's presence on the template and
// on a materialised tenant schema, and a real 23P01 — lives in
// booking_slot_exclusion_integration_test.go, DB-gated like the TKT-090
// integration tests.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExclusionConstraintSQL pins the runtime renderer. The per-tenant
// statement is what EnsureTenantSchema executes, so its shape IS the
// runtime contract: qualified table, quoted identifiers, and a NOT
// DEFERRABLE partial EXCLUDE.
func TestExclusionConstraintSQL(t *testing.T) {
	ex := TableExclusion{
		Table:        "bookings",
		Name:         "bookings_slot_no_overlap",
		Elements:     "(provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)",
		StatusTokens: []string{"pending", "held", "confirmed"},
	}
	want := `ALTER TABLE "tenant_acme"."bookings" ADD CONSTRAINT "bookings_slot_no_overlap" ` +
		`EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&) ` +
		`WHERE (status IN ('pending', 'held', 'confirmed'))`
	if got := exclusionConstraintSQL(`"tenant_acme"`, ex); got != want {
		t.Errorf("exclusionConstraintSQL =\n%s\nwant\n%s", got, want)
	}
}

// TestCreateExtensionSQL pins the extension renderer, including the IF NOT
// EXISTS that makes a re-run and an already-provisioned database no-ops.
func TestCreateExtensionSQL(t *testing.T) {
	if got, want := createExtensionSQL("btree_gist"), `CREATE EXTENSION IF NOT EXISTS "btree_gist"`; got != want {
		t.Errorf("createExtensionSQL = %q, want %q", got, want)
	}
}

// TestBookingSlotExclusionDescriptor pins the shipped descriptor's shape:
// one bookings exclusion, the measured name, the two-term GiST element
// list, and exactly three status tokens. A fourth token here without a
// matching OccupiesSlot() ruling is drift the booking-package test catches;
// this test's job is to fail loudly on a RENAMED or REPLACED descriptor,
// which the booking test cannot do (it reads whatever the descriptor says).
func TestBookingSlotExclusionDescriptor(t *testing.T) {
	if len(BookingSlotExclusions) != 1 {
		t.Fatalf("BookingSlotExclusions has %d entries, want exactly 1 (bookings); a second entry is a different constraint needing its own tests", len(BookingSlotExclusions))
	}
	ex := BookingSlotExclusions[0]
	if ex.Table != "bookings" {
		t.Errorf("Table = %q, want \"bookings\"", ex.Table)
	}
	if ex.Name != "bookings_slot_no_overlap" {
		t.Errorf("Name = %q, want \"bookings_slot_no_overlap\" (ADR-007 amendment M4)", ex.Name)
	}
	if want := "(provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)"; ex.Elements != want {
		t.Errorf("Elements = %q, want %q", ex.Elements, want)
	}
	if len(ex.StatusTokens) != 3 {
		t.Errorf("StatusTokens has %d entries (%v), want 3 — the set itself is owned by OccupiesSlot() and pinned by the booking-package test", len(ex.StatusTokens), ex.StatusTokens)
	}
	if !strings.Contains(ex.Predicate(), "(status IN (") {
		t.Errorf("Predicate = %q, want a parenthesised status IN list", ex.Predicate())
	}
}

// TestBookingSlotExclusionExtensionSet pins the extension array: btree_gist
// present (the uuid opclass GiST otherwise lacks), idempotent install
// available, and no DSN-shaped value ever reaching this list
// (migration-policy §4).
func TestBookingSlotExclusionExtensionSet(t *testing.T) {
	if len(BookingSlotExclusionExtensions) != 1 || BookingSlotExclusionExtensions[0] != "btree_gist" {
		t.Fatalf("BookingSlotExclusionExtensions = %v, want exactly [btree_gist]", BookingSlotExclusionExtensions)
	}
	for _, ext := range tenantRequiredExtensions() {
		if strings.ContainsAny(ext, " \t\n:/@") {
			t.Errorf("extension entry %q is not a bare extension name; this list must never carry connection config (migration-policy §4)", ext)
		}
	}
	if got, want := tenantRequiredExtensions(), []string{"btree_gist", "vector"}; len(got) != len(want) {
		t.Errorf("tenantRequiredExtensions() = %v, want %v", got, want)
	}
}

// TestBookingSlotExclusionRegistryWiring pins that the exclusion registry
// and the extension registry actually reach EnsureTenantSchema: the
// appliers iterate the registry functions, not the raw vars, so a registry
// that stopped forwarding would silently provision tenants with no
// constraint at all — invisible to every other test here.
func TestBookingSlotExclusionRegistryWiring(t *testing.T) {
	if got := tenantExtraExclusions(); len(got) != len(BookingSlotExclusions) {
		t.Errorf("tenantExtraExclusions() returned %d entries, BookingSlotExclusions has %d", len(got), len(BookingSlotExclusions))
	}
	if len(tenantExtraExclusions()) == 0 {
		t.Error("tenantExtraExclusions() is empty; every materialised tenant would be born without the single-winner guarantee")
	}
	// EnsureTenantSchema must apply extensions BEFORE exclusions: an
	// operator class has to exist when the constraint is created.
	src, err := os.ReadFile("tenant.go")
	if err != nil {
		t.Fatalf("read tenant.go: %v", err)
	}
	body := string(src)
	extIdx := strings.Index(body, "ensureTenantExtensions(ctx, tx)")
	exIdx := strings.Index(body, "ensureTenantExclusions(ctx, tx")
	if extIdx < 0 || exIdx < 0 {
		t.Fatal("EnsureTenantSchema no longer calls both appliers")
	}
	if extIdx > exIdx {
		t.Error("EnsureTenantSchema applies exclusions before extensions; GiST needs the btree_gist operator class to exist at constraint-creation time")
	}
}

// TestBookingSlotExclusionMigrationIsRegisteredInParityChain pins that the
// model≡SQL gate applies 000030. A migration missing from that chain stops
// being reviewed by the gate, and the gate is the only place a template
// change is compared against the models bidirectionally.
func TestBookingSlotExclusionMigrationIsRegisteredInParityChain(t *testing.T) {
	parity, err := os.ReadFile(filepath.Join("..", "provision", "tenant_tables_test.go"))
	if err != nil {
		t.Fatalf("read provision/tenant_tables_test.go: %v", err)
	}
	if !strings.Contains(string(parity), `"000030_bookings_slot_exclusion.up.sql"`) {
		t.Error("the model≡SQL parity chain does not apply 000030_bookings_slot_exclusion.up.sql; the template change would be unreviewed")
	}
	// Both directions of the migration must exist (migration-policy §1).
	dir := filepath.Join("..", "..", "migrations")
	for _, name := range []string{"000030_bookings_slot_exclusion.up.sql", "000030_bookings_slot_exclusion.down.sql"} {
		if _, err := os.ReadFile(filepath.Join(dir, name)); err != nil {
			t.Errorf("migration %s: %v", name, err)
		}
	}
}
