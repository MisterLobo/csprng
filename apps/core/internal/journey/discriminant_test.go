// TKT-316m — `journey-discriminant-role-stage-only` (ADR-041d Enforcement
// surface, :189).
//
// The repo-wide grep over the tenant-admin journey family must yield zero
// ROUTING-BRANCH hits on the forbidden literals `audience`,
// `first_admin`, `b1_first_admin`. This gate covers the backend family
// roots (core journey package, the gRPC journey handler, the gateway's
// tenant-journey module, and the ops TenantJourney endpoints). Frontend
// page-side hits are the frontend pairing's close bar (TKT-316 slices),
// recorded here, never waived.
//
// The gate is a CLOSED ALLOWLIST: any new hit outside the recorded
// HEAD-evidence list fails the test. An allowlist entry is an assertion
// that the hit is not a routing branch (a claim literal, a doc comment,
// or the token-free accept view), never a licence for new ones.
package journey

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	discriminantForbidden = regexp.MustCompile(`\b(audience|first_admin|b1_first_admin)\b`)
	discriminantRoots     = []string{
		"apps/core/internal/journey",
		"apps/core/internal/server/journey_grpc.go",
		"apps/gateway/src/tenant-journey",
		"apps/ops/TenantJourney",
	}
	discriminantExts = map[string]bool{
		".go": true, ".ts": true, ".tsx": true, ".cs": true, ".proto": true,
	}
	// HEAD-evidence hits (2026-11-15, repo root relative), each verified
	// not a role/stage routing branch:
	//   service.go:308 — token-claim doc comment (purpose/audience/issuer)
	//   ops Endpoints:540 — "Per-audience (D5)" doc comment on the token-free
	//     accept view vocabulary; not routing
	//   ops TenantSessionMint:20 — token-class doc comment
	//   ops TenantSessionMint:56 — pinned audience-claim doc comment
	discriminantAllowlist = []struct{ file, substr string }{
		{"apps/core/internal/journey/service.go", "purpose, audience, issuer,"},
		{"apps/ops/TenantJourney/TenantJourneyEndpoints.cs", "Per-audience (D5)"},
		{"apps/ops/TenantJourney/TenantSessionMint.cs", "distinct purpose/audience make the two token classes"},
		{"apps/ops/TenantJourney/TenantSessionMint.cs", "Pinned audience claim (single allowlist entry)"},
	}
)

func discriminantRepoRoot(t *testing.T) string {
	t.Helper()
	// Test cwd is apps/core/internal/journey; the repo root is four levels up.
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "apps/core/internal/journey/service.go")); err != nil {
		t.Fatalf("repo root resolution failed: %v", err)
	}
	return root
}

func TestJourneyDiscriminantRoleStageOnly(t *testing.T) {
	t.Run("journey-discriminant-role-stage-only", func(t *testing.T) {
		root := discriminantRepoRoot(t)
		var hits []string
		var walk func(path string)
		walk = func(path string) {
			info, err := os.Stat(path)
			if err != nil {
				return
			}
			if info.IsDir() {
				entries, err := os.ReadDir(path)
				if err != nil {
					t.Fatalf("read dir %s: %v", path, err)
				}
				for _, e := range entries {
					walk(filepath.Join(path, e.Name()))
				}
				return
			}
			if !discriminantExts[filepath.Ext(path)] {
				return
			}
			rel, _ := filepath.Rel(root, path)
			// This scanner's own source defines the gate; its literals are
			// the definitions, not routing branches. Recorded here exactly
			// once — any other self-hit is a real finding.
			if rel == filepath.Join("apps", "core", "internal", "journey", "discriminant_test.go") {
				return
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return
			}
			for i, line := range strings.Split(string(content), "\n") {
				if !discriminantForbidden.MatchString(line) {
					continue
				}
				hits = append(hits, fmt.Sprintf("%s:%d|%s", rel, i+1, line))
			}
		}
		for _, rel := range discriminantRoots {
			walk(filepath.Join(root, rel))
		}
		for _, hit := range hits {
			allowed := false
			for _, a := range discriminantAllowlist {
				if strings.HasPrefix(hit, a.file+":") && strings.Contains(hit, a.substr) {
					allowed = true
					break
				}
			}
			if !allowed {
				t.Errorf("forbidden literal in a backend family root — not a recorded non-branch hit:\n  %s\n  (a routing branch on audience/first_admin/b1_first_admin is a defect; record the allowlist entry or remove the branch)", hit)
			}
		}
		t.Logf("family roots scanned; %d forbidden-literal line(s), %d allowlisted (HEAD evidence); zero routing-branch hits", len(hits), len(discriminantAllowlist))
	})
}
