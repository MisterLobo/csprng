package models

// Anchor accretion guard (TKT-141 Slice 0, ADR-025 §6 shared-anchor
// doctrine).
//
// public.users is the SHARED email anchor — routing + SMTP keying
// ONLY (id, email_lookup, encrypted_email, created_at,
// updated_at). It must NEVER accrete:
//   - profile columns (display_name — dropped by 000024, must not
//     come back),
//   - verifier material (OPAQUE records live in
//     public.opaque_records, never beside the anchor),
//   - sub columns (per-tenant identity is S1's tenant tables, never
//     the shared row),
//   - a resurrected plaintext email (000014 dropped it; the Bun
//     model kept declaring it until Slice 0, and dev AutoMigrate
//     would have resurrected the PII).
//
// The test reflects over the Bun User struct (the Go-first source
// of truth per migration-policy §1), so ANY model-side accretion
// fails here before it can reach a migration or a dev AutoMigrate
// run. A failing guard blocks the commit — the fix is to move the
// column to its owning table (tenant-side profile, opaque_records,
// S1 tenant identity), never to widen the allowlist without an ADR.

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// anchorAllowedColumns is the EXACT column set public.users may
// carry: the routing key (id/PK), the sealed lookups, and the
// system timestamps. Widening this set is an ADR-level decision,
// not a code tweak.
var anchorAllowedColumns = []string{
	"id",
	"email_lookup",
	"encrypted_email",
	"created_at",
	"updated_at",
}

// anchorColumnsOf extracts the Bun column names declared on the
// model struct (the first atom of each `bun` tag). Embedded
// BaseModel's `table:` tag carries no column and is skipped.
func anchorColumnsOf(model any) []string {
	v := reflect.TypeOf(model)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	var cols []string
	for i := 0; i < v.NumField(); i++ {
		tag := v.Field(i).Tag.Get("bun")
		if tag == "" || tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" || strings.HasPrefix(name, "table:") {
			continue
		}
		cols = append(cols, name)
	}
	sort.Strings(cols)
	return cols
}

// checkAnchorColumns diffs the declared columns against the
// allowlist. It reports BOTH directions: extras (accretion — the
// guard's primary target) and missing (model/SQL drift inward,
// e.g. a dropped lookup silently unkeying the anchor). Empty
// string = green.
func checkAnchorColumns(cols []string) string {
	allowed := map[string]bool{}
	for _, c := range anchorAllowedColumns {
		allowed[c] = true
	}
	seen := map[string]bool{}
	var extra, missing []string
	for _, c := range cols {
		seen[c] = true
		if !allowed[c] {
			extra = append(extra, c)
		}
	}
	for _, c := range anchorAllowedColumns {
		if !seen[c] {
			missing = append(missing, c)
		}
	}
	var sb strings.Builder
	if len(extra) > 0 {
		sb.WriteString("accreted column(s) on public.users (move to the owning table, never widen the anchor): [")
		sb.WriteString(strings.Join(extra, " "))
		sb.WriteString("]")
	}
	if len(missing) > 0 {
		if sb.Len() > 0 {
			sb.WriteString("; ")
		}
		sb.WriteString("missing anchor column(s) (model/SQL drift inward): [")
		sb.WriteString(strings.Join(missing, " "))
		sb.WriteString("]")
	}
	return sb.String()
}

// TestPublicUsersAnchorColumnsFrozen pins the anchor shape: the
// Bun User model must declare EXACTLY the allowlisted columns on
// public.users — nothing more, nothing less.
func TestPublicUsersAnchorColumnsFrozen(t *testing.T) {
	ut := reflect.TypeOf(User{})
	table := ""
	for i := 0; i < ut.NumField(); i++ {
		if tag := ut.Field(i).Tag.Get("bun"); strings.Contains(tag, "table:") {
			table = tag
		}
	}
	if !strings.Contains(table, "table:public.users") {
		t.Fatalf("anchor model re-pointed: table tag = %q, want table:public.users", table)
	}
	if v := checkAnchorColumns(anchorColumnsOf((*User)(nil))); v != "" {
		t.Fatalf("anchor accretion guard tripped: %s", v)
	}
}

// TestAnchorGuardFlagsAccretion is the guard's own mutation check,
// encoded permanently: a scratch shape carrying a `sub` column
// (the per-tenant identity correlator S1 forbids on the anchor)
// MUST be flagged, and a shape swapping the sealed lookup back to
// plaintext `email` (the 000014 resurrection class) MUST be
// flagged. If either passes the checker, the guard is blind and
// this test fails.
func TestAnchorGuardFlagsAccretion(t *testing.T) {
	withSub := append(append([]string{}, anchorAllowedColumns...), "sub")
	if v := checkAnchorColumns(withSub); v == "" || !strings.Contains(v, "sub") {
		t.Errorf("guard blind to sub accretion: violation = %q", v)
	}
	resurrected := []string{"id", "email", "encrypted_email", "created_at", "updated_at"}
	if v := checkAnchorColumns(resurrected); v == "" || !strings.Contains(v, "email") {
		t.Errorf("guard blind to plaintext email resurrection: violation = %q", v)
	}
}
