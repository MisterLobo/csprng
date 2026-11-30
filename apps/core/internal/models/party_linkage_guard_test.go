package models

import (
	"reflect"
	"strings"
	"testing"
)

// TestPartyRowLinkageGuard is the TKT-208b L3/email guard + nullability
// pin (TKT-208a AC-5 arms A-C, proposed there, landed here with the
// linkage): the party models may carry NO email / email_lookup column
// (the anchor owns blind-index routing; a per-tenant tag would be a
// cross-tenant correlator at rest) and NO L3-tagged column (L3 is
// forbidden as a class on either party row — the tenancy tuple has no
// L3 tenant half). The linkage column itself is pinned: user_id must
// be nullzero (nullable — org-owned / non-party members hold no row),
// unique, uuid-typed, and carry NO default (a fabricated zero UUID
// would be a lie and a correlator). TenantUser must carry no
// display_name (TKT-208a Q3: the party row is the one home).
//
// The guard reads the bun struct tags via reflection — the same
// single-sourced Go the parity gate renders — so a mutation that adds
// a banned column fails HERE, at the model, before it can reach SQL.
func TestPartyRowLinkageGuard(t *testing.T) {
	bannedSubstrings := []string{"email", "l3"}
	for _, model := range []any{(*Consumer)(nil), (*Provider)(nil)} {
		typ := reflect.TypeOf(model).Elem()
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			tag := field.Tag.Get("bun")
			if tag == "" || tag == "-" {
				continue
			}
			column := strings.ToLower(strings.TrimSpace(strings.Split(tag, ",")[0]))
			for _, banned := range bannedSubstrings {
				if strings.Contains(column, banned) {
					t.Errorf("%s: column %q is forbidden on a party row (TKT-208b L3/email guard)", typ.Name(), column)
				}
			}
		}
	}

	// The linkage pin, per party model: user_id present, nullzero,
	// unique, uuid, no default.
	for _, model := range []any{(*Consumer)(nil), (*Provider)(nil)} {
		typ := reflect.TypeOf(model).Elem()
		found := false
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			tag := field.Tag.Get("bun")
			parts := strings.Split(tag, ",")
			if len(parts) == 0 || strings.TrimSpace(parts[0]) != "user_id" {
				continue
			}
			found = true
			joined := strings.Join(parts, ",")
			if !strings.Contains(joined, "nullzero") {
				t.Errorf("%s.user_id: must be nullzero (nullable linkage)", typ.Name())
			}
			if !strings.Contains(joined, "unique") {
				t.Errorf("%s.user_id: must be unique (one party row per identity)", typ.Name())
			}
			if !strings.Contains(joined, "type:uuid") {
				t.Errorf("%s.user_id: must be type:uuid", typ.Name())
			}
			if strings.Contains(joined, "default:") {
				t.Errorf("%s.user_id: must carry NO default (a fabricated linkage value is a lie)", typ.Name())
			}
			if strings.Contains(joined, "notnull") {
				t.Errorf("%s.user_id: must NOT be notnull (org-owned / non-party members hold no row)", typ.Name())
			}
		}
		if !found {
			t.Errorf("%s: user_id linkage column missing", typ.Name())
		}
	}

	// The Q3 pin: tenant users carries no display_name — the party
	// row is the one home. (000040 DROPs the column; the model must
	// not re-declare it.)
	typ := reflect.TypeOf((*TenantUser)(nil)).Elem()
	for i := 0; i < typ.NumField(); i++ {
		tag := typ.Field(i).Tag.Get("bun")
		if tag == "" {
			continue
		}
		column := strings.ToLower(strings.TrimSpace(strings.Split(tag, ",")[0]))
		if column == "display_name" {
			t.Errorf("TenantUser: display_name must not be re-declared (TKT-208a Q3 — the party row is the one home)")
		}
	}
}
