package provision

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/csprng/core/internal/models"
)

// TestTenantStatusCheckVocabulary is BA-AC18c. The generic model≡SQL parity
// compare cannot see CHECK constraints (its catalog has no DROP CONSTRAINT
// case and CHECKs are excluded by the test's own comment), so this fixture
// asserts the effective tenants.status vocabulary directly, and also proves
// the migration is a verbatim transcription of the Go-first renderer.
func TestTenantStatusCheckVocabulary(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "migrations"))
	if err != nil {
		t.Fatalf("migration dir: %v", err)
	}

	cases := []struct {
		file    string
		render  func() string
		wantLen int
	}{
		{
			file:    "000061_tenant_status_lifecycle_widening.up.sql",
			render:  models.RenderTenantStatusCheckWideningUp,
			wantLen: 12,
		},
		{
			file:    "000061_tenant_status_lifecycle_widening.down.sql",
			render:  models.RenderTenantStatusCheckWideningDown,
			wantLen: 7,
		},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, tc.file))
			if err != nil {
				t.Fatalf("read %s: %v", tc.file, err)
			}
			content := string(b)
			idx := strings.Index(content, "ALTER TABLE")
			if idx < 0 {
				t.Fatalf("%s: no ALTER TABLE body", tc.file)
			}
			// Verbatim transcription: the landed SQL body equals the renderer.
			gotBody := strings.TrimSpace(content[idx:])
			wantBody := strings.TrimSpace(tc.render())
			if gotBody != wantBody {
				t.Fatalf("%s is not a verbatim renderer transcription\n want:\n%s\n got:\n%s", tc.file, wantBody, gotBody)
			}

			addIdx := strings.Index(gotBody, "ADD CONSTRAINT tenants_status_journey_chk CHECK")
			if addIdx < 0 {
				t.Fatalf("%s: re-ADD not found", tc.file)
			}
			reAdd := gotBody[addIdx:]
			values := regexp.MustCompile(`'([a-z_]+)'`).FindAllStringSubmatch(reAdd, -1)
			if len(values) != tc.wantLen {
				t.Fatalf("%s: re-ADD has %d values, want %d: %v", tc.file, len(values), tc.wantLen, values)
			}

			if tc.wantLen == 12 {
				want := models.TenantStatusVocabulary()
				for i, m := range values {
					if m[1] != want[i] {
						t.Errorf("value %d: got %q, want %q", i, m[1], want[i])
					}
				}
				// Closed-vocabulary guards from ADR-047 D4 / ADR-049a D8.
				for _, forbidden := range []string{
					"invite_accepted", "admin_wizard_in_progress", "complete",
					"payment_failed_card_declined", "payment_failed_insufficient_funds",
				} {
					for _, m := range values {
						if m[1] == forbidden {
							t.Errorf("forbidden CHECK value %q present", forbidden)
						}
					}
				}
				// No provider-status-suffixed variant was minted anywhere in the
				// vocabulary, and payment_failed itself is present exactly once.
				for _, m := range values {
					if strings.HasPrefix(m[1], "payment_failed_") {
						t.Errorf("suffixed variant minted: %q", m[1])
					}
				}
			}
		})
	}
}
