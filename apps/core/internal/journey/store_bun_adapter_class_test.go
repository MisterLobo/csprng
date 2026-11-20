package journey

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TKT-316z R11 (class-carrier wiring fix): the Bun adapter is the seam that
// carries the service-level Tenant.Class to the persisted public.tenants row
// and back. Pure conversion test — no venue required. The proto → service
// flow is pinned end-to-end in internal/server/journey_grpc_test.go.
func TestBunAdapterCarriesTenantClass(t *testing.T) {
	one, two := 1, 2
	for _, tc := range []struct {
		name  string
		class *int
	}{
		{"tenant-as-org", &one},
		{"market-operator", &two},
		{"unset stays NULL", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &Tenant{Slug: "class-carrier", Class: tc.class}
			db := toDBTenant(row)
			require.Equal(t, tc.class, db.Class, "toDBTenant must carry Class to the Bun row")

			back := fromDBTenant(db)
			require.Equal(t, tc.class, back.Class, "fromDBTenant must read Class back off the Bun row")
		})
	}
}
