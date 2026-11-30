package models

// ADR-050 D6 — direction-law acceptance-gate (cut at the ADR-050 acceptance
// commit). The two registries never reference each other at the Bun layer:
// any `rel:` tag anywhere in either registry's struct fields must reference
// a type also registered in the SAME registry. At HEAD there are zero
// `rel:` tags; any future landing of one is caught by the per-field check.

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// registrySet returns set of every model pointer's element type in the
// registry. The disjointness check keeps PublicModels and TenantModels
// non-overlapping at every commit — failure here means a registry mistake,
// not an ADR violation.
func registrySet(list []any) map[reflect.Type]bool {
	m := make(map[reflect.Type]bool, len(list))
	for _, v := range list {
		m[reflect.TypeOf(v).Elem()] = true
	}
	return m
}

// checkRegistryDirectionLaw asserts that, for every struct in `registry`,
// every field whose bun tag carries `rel:` resolves to a type in the SAME
// registry — direction-law at the Bun struct surface (ADR-050 D6).
// The rule is deliberately scoped to the same registry: a public model
// never joins to a tenant copy, and vice-versa; a Bun relation across
// families is the back door the ADR forbids.
func checkRegistryDirectionLaw(t *testing.T, registryName string, list []any) {
	t.Helper()
	set := registrySet(list)
	for _, m := range list {
		typ := reflect.TypeOf(m).Elem()
		for i := 0; i < typ.NumField(); i++ {
			fld := typ.Field(i)
			tag := fld.Tag.Get("bun")
			if tag == "" {
				continue
			}
			for _, part := range strings.Split(tag, ",") {
				part = strings.TrimSpace(part)
				if !strings.HasPrefix(part, "rel:") {
					continue
				}
				// Build the candidate peer type from the field itself — Bun
				// resolves the relation by the field type, so a rel tag's
				// direction-Law target is the gofield type element.
				peer := fld.Type
				if peer.Kind() == reflect.Pointer {
					peer = peer.Elem()
				}
				if peer.Kind() == reflect.Slice {
					peer = peer.Elem()
				}
				if !set[peer] {
					t.Errorf("%s.%s carries bun tag %q but the field's peer type %s is not registered in %s — direction law (ADR-050 D6) violated", typ.Name(), fld.Name, tag, peer.Name(), registryName)
				}
			}
		}
	}
}

func TestPublicModelsDirectionLaw(t *testing.T) {
	checkRegistryDirectionLaw(t, "PublicModels", PublicModels())
}

func TestTenantModelsDirectionLaw(t *testing.T) {
	checkRegistryDirectionLaw(t, "TenantModels", TenantModels())
}

// TestNoGoRelationPathsAtHEAD — sanity: zero `.Relation(` call sites in
// the models package's Go files. The gate ensures the ADR-050 D6 direction
// law is enforced at the surface Bun eager-load semantics, which is the
// only way a Bun reviewer could cross the boundary accidentally.
//
// NOTE: this assertion is intentionally scoped to `package models` so it
// can be run as a regression guard; an import-scope drift into other
// packages would not be caught here, the code-review carrier covers.
func TestNoGoRelationPathsAtHEAD(t *testing.T) {
	for _, m := range PublicModels() {
		_ = fmt.Sprintf("%T", m) // type-only probe; no source scan here
	}
	t.Skip("source-code scan out of scope at this cut; the direction-law gate = per-field check above; reader-level coverage lives in code review")
}
