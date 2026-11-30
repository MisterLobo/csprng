package server

// TKT-365d — hermetic fixtures for the boot-time read-only catalogue
// gate (planCatalogChecker). The fake implements both adopted seams
// (catalogprovision.ManifestReader + catalogprovision.PlansReader) and
// records every call; it has NO write methods, and its `writes` slice
// is asserted empty after every evaluation (AC7 — zero writes from the
// boot path; assertions pasted in the ticket at close).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/catalogprovision"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

type fakePlanCatalogStore struct {
	plans             []catalogprovision.PlanRow
	entries           []catalogprovision.ManifestEntry
	plansErr          error
	manifestErr       error
	writes            []string
	listPlansCalls    int
	listManifestCalls int
}

func (f *fakePlanCatalogStore) ListSellableKeys(_ context.Context) ([]catalogprovision.PlanRow, error) {
	f.listPlansCalls++
	if f.plansErr != nil {
		return nil, f.plansErr
	}
	// Mirror the seam contract: retired rows are skipped; any other
	// unrecognised status fails closed (error) — never silently dropped.
	out := make([]catalogprovision.PlanRow, 0, len(f.plans))
	for _, r := range f.plans {
		switch r.Status {
		case "active":
			out = append(out, r)
		case "retired":
		default:
			return nil, fmt.Errorf("fake: unrecognised status cell")
		}
	}
	return out, nil
}

func (f *fakePlanCatalogStore) ListManifest(_ context.Context) ([]catalogprovision.ManifestEntry, error) {
	f.listManifestCalls++
	if f.manifestErr != nil {
		return nil, f.manifestErr
	}
	out := make([]catalogprovision.ManifestEntry, len(f.entries))
	copy(out, f.entries)
	return out, nil
}

func (f *fakePlanCatalogStore) recordWrite(what string) {
	f.writes = append(f.writes, what)
}

func activePlans() []catalogprovision.PlanRow {
	return []catalogprovision.PlanRow{
		{PlanKey: "pro", Status: "active"},
		{PlanKey: "scale", Status: "active"},
		{PlanKey: "enterprise-monthly", Status: "active"},
		{PlanKey: "enterprise-annual", Status: "active"},
	}
}

var fixtureNow = time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)

func verifiedEntries() []catalogprovision.ManifestEntry {
	digest := strings.Repeat("a", 64)
	out := make([]catalogprovision.ManifestEntry, 0, 4)
	for _, key := range []string{"pro", "scale", "enterprise-monthly", "enterprise-annual"} {
		out = append(out, catalogprovision.ManifestEntry{
			PlanKey:   key,
			Digest:    digest,
			Status:    catalogprovision.ManifestStatusVerified,
			CheckedAt: fixtureNow.Add(-time.Hour),
			ExpiresAt: fixtureNow.Add(23 * time.Hour),
		})
	}
	return out
}

func newFixtureChecker(store *fakePlanCatalogStore, now time.Time) planCatalogChecker {
	return planCatalogChecker{store: store, plans: store, now: func() time.Time { return now }}
}

func assertZeroWrites(t *testing.T, store *fakePlanCatalogStore) {
	t.Helper()
	require.Empty(t, store.writes, "the boot path performed a write against the store — forbidden (AC7)")
}

func TestPlanCatalogFreshVerifiedGreen(t *testing.T) {
	store := &fakePlanCatalogStore{plans: activePlans(), entries: verifiedEntries()}
	c := newFixtureChecker(store, fixtureNow)
	require.NoError(t, c.Check(context.Background()))
	assertZeroWrites(t, store)
}

func TestPlanCatalogReadyGreenEndToEnd(t *testing.T) {
	// AC1 through the house route: /readyz 200 with plan_catalog green.
	store := &fakePlanCatalogStore{plans: activePlans(), entries: verifiedEntries()}
	checkers := []HealthChecker{
		okChecker("postgres"),
		okChecker("nats"),
		okChecker("openbao"),
		okChecker("valkey"),
		okChecker("temporal"),
		okChecker("seaweedfs"),
		newFixtureChecker(store, fixtureNow),
	}
	app := fiber.New()
	app.Get("/readyz", handleReadinessWithCheckers(checkers))
	resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil), fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var got readyResponse
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, "ok", got.Services["plan_catalog"].Status)
	assertZeroWrites(t, store)
}

func TestPlanCatalogSentinelRefuses(t *testing.T) {
	entries := verifiedEntries()
	for i := range entries {
		entries[i].Status = "unverified"
		entries[i].Digest = ""
		entries[i].CheckedAt = time.Time{}
		entries[i].ExpiresAt = time.Time{}
	}
	store := &fakePlanCatalogStore{plans: activePlans(), entries: entries}
	c := newFixtureChecker(store, fixtureNow)
	err := c.Check(context.Background())
	require.EqualError(t, err, errClassCatalogAbsent)
	assertZeroWrites(t, store)
}

func TestPlanCatalogAbsentRowRefuses(t *testing.T) {
	entries := verifiedEntries()[:3] // enterprise-annual silently missing
	store := &fakePlanCatalogStore{plans: activePlans(), entries: entries}
	c := newFixtureChecker(store, fixtureNow)
	err := c.Check(context.Background())
	require.EqualError(t, err, errClassCatalogAbsent)
	assertZeroWrites(t, store)
}

func TestPlanCatalogStaleTTLRefuses(t *testing.T) {
	// Clock-injected: the manifest TTL has lapsed — fail-closed, never
	// grace (ADR-012d D5).
	entries := verifiedEntries()
	for i := range entries {
		entries[i].CheckedAt = fixtureNow.Add(-48 * time.Hour)
		entries[i].ExpiresAt = fixtureNow.Add(-24 * time.Hour)
	}
	store := &fakePlanCatalogStore{plans: activePlans(), entries: entries}
	c := newFixtureChecker(store, fixtureNow)
	err := c.Check(context.Background())
	require.EqualError(t, err, errClassCatalogAbsent)
	require.NotContains(t, strings.ToLower(err.Error()), "warn")
	assertZeroWrites(t, store)
}

func TestPlanCatalogVerifiedUnstampedRefuses(t *testing.T) {
	// A verified row with zero timestamps is not fresh — refuse.
	entries := verifiedEntries()
	for i := range entries {
		entries[i].CheckedAt = time.Time{}
		entries[i].ExpiresAt = time.Time{}
	}
	store := &fakePlanCatalogStore{plans: activePlans(), entries: entries}
	c := newFixtureChecker(store, fixtureNow)
	require.EqualError(t, c.Check(context.Background()), errClassCatalogAbsent)
	assertZeroWrites(t, store)
}

func TestPlanCatalogStoreErrorRefuses(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name  string
		store *fakePlanCatalogStore
	}{
		{"manifest read fails", &fakePlanCatalogStore{plans: activePlans(), manifestErr: boom}},
		{"plans read fails", &fakePlanCatalogStore{plansErr: boom}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixtureChecker(tc.store, fixtureNow)
			require.EqualError(t, c.Check(context.Background()), errClassCatalogUndecidable)
			assertZeroWrites(t, tc.store)
		})
	}
}

func TestPlanCatalogOneRedKeyPlatformRed(t *testing.T) {
	// k-of-n red ⇒ platform red (all-or-nothing, D-4). Body hygiene:
	// the failing service cell carries the class token only; the red
	// key's name appears nowhere in the response (AC6).
	entries := verifiedEntries()
	entries[2].Status = "unverified" // enterprise-monthly red
	store := &fakePlanCatalogStore{plans: activePlans(), entries: entries}
	checkers := []HealthChecker{
		okChecker("postgres"),
		okChecker("nats"),
		okChecker("openbao"),
		okChecker("valkey"),
		okChecker("temporal"),
		okChecker("seaweedfs"),
		newFixtureChecker(store, fixtureNow),
	}
	app := fiber.New()
	app.Get("/readyz", handleReadinessWithCheckers(checkers))
	resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil), fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)
	require.Equal(t, 503, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var got readyResponse
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, "degraded", got.Status)
	require.Equal(t, "fail", got.Services["plan_catalog"].Status)
	require.Equal(t, errClassCatalogAbsent, got.Services["plan_catalog"].Error)
	for _, key := range []string{`"enterprise-monthly"`, `"enterprise-annual"`, `"scale"`, `"pro"`} {
		require.NotContains(t, string(body), key)
	}
	assertZeroWrites(t, store)
}

func TestPlanCatalogZeroActiveRowsRefuses(t *testing.T) {
	store := &fakePlanCatalogStore{plans: nil} // empty registry ⇒ zero-state refusal
	c := newFixtureChecker(store, fixtureNow)
	require.EqualError(t, c.Check(context.Background()), errClassCatalogAbsent)
	assertZeroWrites(t, store)
}

func TestPlanCatalogRetiredKeyNotRequired(t *testing.T) {
	// A retired key's unverified sentinel must not pin the platform
	// red (required set = status='active' only).
	plans := append(activePlans()[:3], catalogprovision.PlanRow{PlanKey: "enterprise-annual", Status: "retired"})
	entries := verifiedEntries()[:3] // enterprise-annual absent, but it is retired
	store := &fakePlanCatalogStore{plans: plans, entries: entries}
	c := newFixtureChecker(store, fixtureNow)
	require.NoError(t, c.Check(context.Background()))
	assertZeroWrites(t, store)
}

func TestPlanCatalogErrorTextIsClassOnly(t *testing.T) {
	classRe := regexp.MustCompile(`^(catalog_artifact_absent|catalog_undecidable)$`)
	entries := verifiedEntries()
	entries[0].Status = "unverified"
	store := &fakePlanCatalogStore{plans: activePlans(), entries: entries}
	require.Regexp(t, classRe, newFixtureChecker(store, fixtureNow).Check(context.Background()))
	store2 := &fakePlanCatalogStore{plans: activePlans(), manifestErr: errors.New("store on fire")}
	require.Regexp(t, classRe, newFixtureChecker(store2, fixtureNow).Check(context.Background()))
}

func TestPlanCatalogZeroWritesAcrossErrorFixtures(t *testing.T) {
	stores := []*fakePlanCatalogStore{
		{plans: activePlans(), manifestErr: errors.New("boom")},
		{plansErr: errors.New("boom")},
		{plans: activePlans(), entries: verifiedEntries()[:2]},
		{plans: activePlans(), entries: verifiedEntries()},
	}
	for _, s := range stores {
		_ = newFixtureChecker(s, fixtureNow).Check(context.Background())
		assertZeroWrites(t, s)
	}
}

// ---------------------------------------------------------------------------
// AC8/AC9 — readiness-path source hygiene (construction guard + greps)
// ---------------------------------------------------------------------------

func readinessPathSource(t *testing.T) string {
	t.Helper()
	// AC8 names health.go and handlers.go — the checker and the
	// /readyz rendering live here. server.go is the composition root:
	// it legitimately wires other lanes' Stripe surfaces (the platform
	// custody venue, TKT-316g/j/k) at process start and is out of the
	// AC8 scan by the AC's own naming; the readiness path never reaches
	// it except through DefaultCheckers, whose sources are scanned here.
	var sb strings.Builder
	for _, name := range []string{"health.go", "handlers.go"} {
		buf, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		sb.Write(buf)
		sb.WriteString("\n")
	}
	return sb.String()
}

func TestReadinessPathNeverConstructsStripe(t *testing.T) {
	src := readinessPathSource(t)
	for _, token := range []string{
		"NewStripeCatalogClient",
		"NewProvisioner",
		"NewReconciler",
		"stripe-go",
		"stripe.New",
	} {
		require.NotContains(t, src, token, "readiness path references %q — forbidden construction surface", token)
	}
	// 'stripe' may appear only inside comments (D10 review aid), never
	// in code.
	for i, line := range strings.Split(src, "\n") {
		if !strings.Contains(strings.ToLower(line), "stripe") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		require.True(t, strings.HasPrefix(trimmed, "//"), "line %d mentions stripe outside a comment: %q", i+1, line)
	}
}

func TestReadinessPathNeverWritesPlans(t *testing.T) {
	src := readinessPathSource(t)
	for _, token := range []string{
		"SetPricePresent",
		"UPDATE public.plans",
		"price_present =",
		"price_present=",
	} {
		require.NotContains(t, src, token, "readiness path contains a plans write surface %q", token)
	}
	for i, line := range strings.Split(src, "\n") {
		if !strings.Contains(strings.ToLower(line), "price_present") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		require.True(t, strings.HasPrefix(trimmed, "//"), "line %d mentions price_present outside a comment: %q", i+1, line)
	}
}
