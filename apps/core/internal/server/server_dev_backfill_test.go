package server

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDevTenantBackfillGateDevOnly pins the TKT-262a boot gate
// (shouldRunDevTenantBackfill): the dev auto-backfill runs only
// when CSPRNG_AUTO_MIGRATE=1, a slug is configured, and the
// environment is not production.
func TestDevTenantBackfillGateDevOnly(t *testing.T) {
	cases := []struct {
		name        string
		autoMigrate string
		env         string
		slug        string
		want        bool
	}{
		{"dev + slug + automigrate runs", "1", "development", "acme", true},
		{"dev + empty env runs", "1", "", "acme", true},
		{"prod + slug does not run", "1", "prod", "acme", false},
		{"production + slug does not run", "1", "production", "acme", false},
		{"staging + slug does not run", "1", "staging", "acme", false},
		{"empty slug does not run", "1", "development", "", false},
		{"automigrate off does not run", "0", "development", "acme", false},
		{"automigrate unset does not run", "", "development", "acme", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, shouldRunDevTenantBackfill(tc.autoMigrate, tc.env, tc.slug))
		})
	}
}
