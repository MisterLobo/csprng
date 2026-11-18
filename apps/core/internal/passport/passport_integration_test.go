// Hermetic + venue proofs for the ephemeral first-admin passport
// substrate (TKT-316o). pgtest :15432 ONLY (never :5432, never the
// durable cluster, never a database of our own making): the shared
// sanctioned pgtest scratch venue, drop-at-start via internal/testvenue,
// per-suite database csprngtest_passport. The 000057 pair is applied
// READ-ONLY-adjacent (it creates its own three tenant_template objects);
// the per-tenant copies the seams exercise are created by THIS suite
// (the same re-qualification the migration applies), and the public
// registry row the resume seam resolves the tenant id through is created
// by THIS suite too — the migration deliberately touches no public object.
//
// Consent env (house-rules venue discipline):
//
//	CSPRNG_RLS_TEST_DATABASE_URL      — the venue BASE URL; unset selects
//	                                    the sanctioned default and refuses
//	                                    any port but 15432.
//	CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 — REQUIRED when a custom
//	                                    (non-default) venue URL is set.
//
// The suite SKIPs (never fails) when the venue is unreachable — probe the
// port before concluding anything (house-rules).
package passport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const sanctionedVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

const venueDBPackage = "passport" // derives csprngtest_passport

// venueTenants are the per-tenant slugs the venue suite materializes a
// tenant_{slug} schema (with the three substrate tables) for.
var venueTenants = []string{
	"itpassport1", "itpassport2", "itpassport3", "itpassport4",
	"itpassport5", "itpassport6", "itpassport7",
}

func TestMaxSchemasProbedIs500(t *testing.T) {
	t.Parallel()
	if MaxSchemasProbed != 500 {
		t.Fatalf("MaxSchemasProbed = %d, want 500", MaxSchemasProbed)
	}
}

func TestFilterPassportSchemasFailClosedBeyondCap(t *testing.T) {
	t.Parallel()
	// 500 valid names pass; 501 fail closed (overCap) — the branch the
	// resume probe takes, exercised without creating 501 schemas.
	names := make([]string, 0, MaxSchemasProbed+1)
	for i := 0; i <= MaxSchemasProbed; i++ {
		names = append(names, fmt.Sprintf("tenant_t%03d", i))
	}
	valid, overCap := filterPassportSchemas(names)
	if overCap {
		return // 501 > cap — correctly refused
	}
	t.Fatalf("501 valid schemas were NOT flagged over cap (valid=%d)", len(valid))
}

func TestFilterPassportSchemasAcceptsAtCap(t *testing.T) {
	t.Parallel()
	names := make([]string, 0, MaxSchemasProbed)
	for i := 0; i < MaxSchemasProbed; i++ {
		names = append(names, fmt.Sprintf("tenant_t%03d", i))
	}
	valid, overCap := filterPassportSchemas(names)
	if overCap {
		t.Fatal("exactly MaxSchemasProbed schemas must NOT trip the cap (fail-closed branch is >, not >=)")
	}
	if len(valid) != MaxSchemasProbed {
		t.Fatalf("valid = %d, want %d", len(valid), MaxSchemasProbed)
	}
}

func TestFilterPassportSchemasDropsNonWhitelist(t *testing.T) {
	t.Parallel()
	valid, overCap := filterPassportSchemas([]string{
		"tenant_acme",
		"tenant_Bad Slug",
		"public",
		"tenant_",
		"tenant_-lead",
		"Tenant_acme",
		"tenant_acme_extra_underscore", // underscore is outside the slug whitelist
		"tenant_acme",
	})
	if overCap {
		t.Fatal("small input must never trip the cap")
	}
	if len(valid) != 2 || valid[0] != "tenant_acme" || valid[1] != "tenant_acme" {
		t.Fatalf("valid = %v, want [tenant_acme tenant_acme] (whitelist-filtered)", valid)
	}
}

func TestValidSlug(t *testing.T) {
	t.Parallel()
	good := []string{"acme", "a", "a-b", "a1-b2", strings.Repeat("a", 64)}
	bad := []string{"", "Acme", "-acme", "acme-", "acme..com", "acme/x", "acme schema", "acme_x", strings.Repeat("a", 65), "tenant_"}
	for _, s := range good {
		if !validSlug(s) {
			t.Errorf("validSlug(%q) = false, want true", s)
		}
	}
	for _, s := range bad {
		if validSlug(s) {
			t.Errorf("validSlug(%q) = true, want false", s)
		}
	}
}

func TestQIdentDoublesEmbeddedQuotes(t *testing.T) {
	t.Parallel()
	if got := QIdent("tenant_acme"); got != `"tenant_acme"` {
		t.Fatalf("QIdent = %q", got)
	}
	if got := QIdent(`weird"name`); got != `"weird""name"` {
		t.Fatalf("QIdent = %q", got)
	}
}

func TestRefreshInvalidStepRefusedWithoutDB(t *testing.T) {
	t.Parallel()
	// The closed-vocabulary gate fires before any substrate access — a
	// nil-DB store still refuses an out-of-vocabulary step.
	store := NewStore(nil, nil)
	st, _ := store.Refresh(context.Background(), uuid.New(), "acme", strPtr("dashboard"))
	if st != StatusInvalidStep {
		t.Fatalf("step=dashboard: status = %v, want StatusInvalidStep", st)
	}
	st, _ = store.Refresh(context.Background(), uuid.New(), "acme", strPtr("welcome"))
	if st != StatusUnavailable {
		t.Fatalf("nil substrate: status = %v, want StatusUnavailable (fail-closed)", st)
	}
}

func TestInvalidateRefusesOutOfVocabularyReasonWithoutDB(t *testing.T) {
	t.Parallel()
	store := NewStore(nil, nil)
	st, n := store.Invalidate(context.Background(), "acme", "garbage")
	if st != StatusUnavailable || n != 0 {
		t.Fatalf("reason=garbage: status=%v count=%d, want StatusUnavailable/0", st, n)
	}
}

func strPtr(s string) *string { return &s }

// --- venue proofs --------------------------------------------------------

func venueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedVenueDSN
	} else if os.Getenv("CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL") != "1" {
		t.Fatalf("a custom CSPRNG_RLS_TEST_DATABASE_URL is set but CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 is not — refusing an unconsented venue (never 5432)")
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN is not a parseable postgres URL")
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", parsed.Port())
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", err)
		return "", false
	}
	return base, true
}

func TestPassportVenue(t *testing.T) {
	base, ok := venueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, venueDBPackage)
	scratchDSN += "&default_query_exec_mode=exec"

	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	upBytes, err := os.ReadFile("../../migrations/000057_ephemeral_passport_session.up.sql")
	if err != nil {
		t.Fatalf("read 000057 up migration: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(upBytes)); err != nil {
		t.Fatalf("apply 000057 up migration: %v", err)
	}

	// Per-tenant copies: the same migration, re-qualified from the
	// template schema into each tenant schema the suite exercises.
	templateDDL := string(upBytes)
	for _, slug := range venueTenants {
		qualified := regexp.MustCompile(`tenant_template\.`).
			ReplaceAllString(strings.Replace(templateDDL,
				"CREATE SCHEMA IF NOT EXISTS tenant_template;",
				"CREATE SCHEMA IF NOT EXISTS tenant_"+slug+";", 1),
				"tenant_"+slug+".")
		if _, err := sqlDB.ExecContext(ctx, qualified); err != nil {
			t.Fatalf("materialize tenant_%s substrate: %v", slug, err)
		}
	}

	// The minimal public registry the resume seam resolves the tenant id
	// through (the migration deliberately touches no public object).
	if _, err := sqlDB.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS public.tenants (id uuid PRIMARY KEY, slug text UNIQUE NOT NULL)`); err != nil {
		t.Fatalf("create public.tenants: %v", err)
	}
	for _, slug := range venueTenants {
		if _, err := sqlDB.ExecContext(ctx,
			`INSERT INTO public.tenants (id, slug) VALUES ($1, $2) ON CONFLICT (slug) DO NOTHING`,
			uuid.New(), slug); err != nil {
			t.Fatalf("seed public.tenants %s: %v", slug, err)
		}
	}

	store := NewStore(sqlDB, nil)

	hash := func(seed int) string {
		sum := sha256.Sum256([]byte(fmt.Sprintf("venue-token-%d-%s", seed, uuid.NewString())))
		return base64.RawURLEncoding.EncodeToString(sum[:])
	}
	mint := func(slug, h string, expiry time.Time) MintRequest {
		return MintRequest{
			TenantSlug:      slug,
			TenantID:        uuid.NewString(),
			Role:            "b2.org_admin",
			InviteeEmail:    fmt.Sprintf("founder@%s.example", slug),
			InviteTokenHash: h,
			CreatedVia:      "first_admin_accept",
			InviteExpiresAt: expiry,
		}
	}

	t.Run("MintThenResumeFindsThePassport", func(t *testing.T) {
		slug := "itpassport1"
		h := hash(101)
		st, binding, disposition := store.MintOrJoin(ctx, mint(slug, h, time.Now().Add(7*24*time.Hour)))
		if st != StatusOK || disposition != "minted" {
			t.Fatalf("mint: status=%v disposition=%q, want StatusOK/minted", st, disposition)
		}
		if binding == nil || binding.TenantSlug != slug {
			t.Fatalf("mint binding: %+v", binding)
		}
		st, rb := store.FindLive(ctx, h)
		if st != StatusOK || rb == nil {
			t.Fatalf("resume: status=%v binding=%v", st, rb)
		}
		if rb.PassportID != binding.PassportID {
			t.Fatalf("resume found a different passport: %s vs %s", rb.PassportID, binding.PassportID)
		}
		if rb.Step != "" || rb.FurthestStepIndex != 0 {
			t.Fatalf("fresh mint position = (%d, %q), want (0, \"\")", rb.FurthestStepIndex, rb.Step)
		}
		if rb.TenantID == "" {
			t.Fatal("resume binding carries no tenant_id — the D3 assertion needs it")
		}
		if rb.CreatedVia != "first_admin_accept" {
			t.Fatalf("created_via = %q", rb.CreatedVia)
		}
	})

	t.Run("SuccessorReInviteJoinsTheSamePassport", func(t *testing.T) {
		slug := "itpassport2"
		mintHash, successorHash := hash(201), hash(202)
		_, b1, d1 := store.MintOrJoin(ctx, mint(slug, mintHash, time.Now().Add(7*24*time.Hour)))
		if d1 != "minted" || b1 == nil {
			t.Fatalf("mint: disposition=%q binding=%v", d1, b1)
		}
		// Successor invite for the same invitee (same email, new token).
		successor := mint(slug, successorHash, time.Now().Add(7*24*time.Hour))
		successor.InviteeEmail = fmt.Sprintf("founder@%s.example", slug)
		st, b2, d2 := store.MintOrJoin(ctx, successor)
		if st != StatusOK || d2 != "resumed" {
			t.Fatalf("succession: status=%v disposition=%q, want StatusOK/resumed", st, d2)
		}
		if b2.PassportID != b1.PassportID {
			t.Fatalf("succession minted a NEW passport (%s vs %s) — the dedup binding failed", b2.PassportID, b1.PassportID)
		}
		// The binding table grew: minting hash + successor hash, both
		// resolving to the SAME passport on the resume read.
		var bindCount int
		if err := sqlDB.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT count(*) FROM tenant_%s.first_admin_passport_invites WHERE passport_id = $1`, slug),
			b1.PassportID).Scan(&bindCount); err != nil {
			t.Fatalf("count bindings: %v", err)
		}
		if bindCount != 2 {
			t.Fatalf("bindings = %d, want 2 (minting + successor)", bindCount)
		}
		for _, h := range []string{mintHash, successorHash} {
			st, rb := store.FindLive(ctx, h)
			if st != StatusOK || rb == nil || rb.PassportID != b1.PassportID {
				t.Fatalf("resume by %q: status=%v binding=%+v", h[:8]+"…", st, rb)
			}
		}
		// Re-presenting the SAME successor hash is idempotent (ON CONFLICT DO NOTHING).
		st, b3, d3 := store.MintOrJoin(ctx, successor)
		if st != StatusOK || d3 != "resumed" || b3.PassportID != b1.PassportID {
			t.Fatalf("idempotent re-bind: status=%v disposition=%q id=%s", st, d3, b3.PassportID)
		}
		if err := sqlDB.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT count(*) FROM tenant_%s.first_admin_passport_invites WHERE passport_id = $1`, slug),
			b1.PassportID).Scan(&bindCount); err != nil {
			t.Fatalf("count bindings after re-bind: %v", err)
		}
		if bindCount != 2 {
			t.Fatalf("bindings after idempotent re-bind = %d, want 2", bindCount)
		}
	})

	t.Run("RefreshSlidesTTLAndAdvancesStepForwardOnly", func(t *testing.T) {
		slug := "itpassport6"
		h := hash(601)
		_, b1, _ := store.MintOrJoin(ctx, mint(slug, h, time.Now().Add(7*24*time.Hour)))
		if b1 == nil {
			t.Fatal("mint failed")
		}
		originalExpiry := b1.ExpiresAt
		st, newExpiry := store.Refresh(ctx, b1.PassportID, slug, strPtr("payment"))
		if st != StatusOK {
			t.Fatalf("refresh: status=%v", st)
		}
		if newExpiry.Before(time.Now().Add(6 * 24 * time.Hour)) {
			t.Fatalf("refreshed expiry %v did not slide (original %v)", newExpiry, originalExpiry)
		}
		// Earlier step never regresses the furthest-step marker.
		st, _ = store.Refresh(ctx, b1.PassportID, slug, strPtr("welcome"))
		if st != StatusOK {
			t.Fatalf("refresh welcome: status=%v", st)
		}
		st, rb := store.FindLive(ctx, h)
		if st != StatusOK || rb == nil {
			t.Fatalf("resume after refresh: status=%v", st)
		}
		if rb.Step != "payment" || rb.FurthestStepIndex != 2 {
			t.Fatalf("position = (%d, %q), want (2, payment) — forward-only", rb.FurthestStepIndex, rb.Step)
		}
	})

	t.Run("RefreshOutOfVocabularyStepIsInvalidStep", func(t *testing.T) {
		slug := "itpassport6"
		// Reuse the live passport minted by the previous subtest.
		var liveID uuid.UUID
		if err := sqlDB.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT id FROM tenant_%s.first_admin_passports WHERE invalidated_at IS NULL LIMIT 1`, slug)).Scan(&liveID); err != nil {
			t.Skipf("no live passport in tenant_%s: %v", slug, err)
		}
		for _, bogus := range []string{"dashboard", "setup", "Payment", "payment ", ""} {
			st, _ := store.Refresh(ctx, liveID, slug, strPtr(bogus))
			if st != StatusInvalidStep {
				t.Fatalf("step=%q: status = %v, want StatusInvalidStep", bogus, st)
			}
		}
	})

	t.Run("ExpiredPassportFailsClosedResumeRefuses", func(t *testing.T) {
		slug := "itpassport4"
		h := hash(401)
		_, b1, _ := store.MintOrJoin(ctx, mint(slug, h, time.Now().Add(7*24*time.Hour)))
		if b1 == nil {
			t.Fatal("mint failed")
		}
		if _, err := sqlDB.ExecContext(ctx, fmt.Sprintf(
			`UPDATE tenant_%s.first_admin_passports SET expires_at = now() - interval '1 hour' WHERE id = $1`, slug),
			b1.PassportID); err != nil {
			t.Fatalf("force expiry: %v", err)
		}
		st, rb := store.FindLive(ctx, h)
		if st != StatusNotFound || rb != nil {
			t.Fatalf("expired resume: status=%v binding=%v, want StatusNotFound", st, rb)
		}
	})

	t.Run("InvalidateTombstonesResumeRefusesRefreshRefusesAfter", func(t *testing.T) {
		slug := "itpassport3"
		h := hash(301)
		_, b1, _ := store.MintOrJoin(ctx, mint(slug, h, time.Now().Add(7*24*time.Hour)))
		if b1 == nil {
			t.Fatal("mint failed")
		}
		st, n := store.Invalidate(ctx, slug, "completed")
		if st != StatusOK || n < 1 {
			t.Fatalf("invalidate: status=%v count=%d, want StatusOK/>=1", st, n)
		}
		st, rb := store.FindLive(ctx, h)
		if st != StatusNotFound || rb != nil {
			t.Fatalf("resume after invalidate: status=%v, want StatusNotFound", st)
		}
		st, _ = store.Refresh(ctx, b1.PassportID, slug, nil)
		if st != StatusNotFound {
			t.Fatalf("refresh after invalidate: status=%v, want StatusNotFound", st)
		}
		// Walk positions and binding rows die with the passport.
		var posCount, bindCount int
		if err := sqlDB.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT count(*) FROM tenant_%s.walk_positions WHERE passport_id = $1`, slug), b1.PassportID).Scan(&posCount); err != nil {
			t.Fatalf("count positions: %v", err)
		}
		if err := sqlDB.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT count(*) FROM tenant_%s.first_admin_passport_invites WHERE passport_id = $1`, slug), b1.PassportID).Scan(&bindCount); err != nil {
			t.Fatalf("count bindings: %v", err)
		}
		if posCount != 0 || bindCount != 0 {
			t.Fatalf("substrate rows survived invalidation: positions=%d bindings=%d", posCount, bindCount)
		}
		// Nothing left to tombstone: Ok with count 0 (the /complete edge's 202 semantics).
		st, n = store.Invalidate(ctx, slug, "completed")
		if st != StatusOK || n != 0 {
			t.Fatalf("second invalidate: status=%v count=%d, want StatusOK/0", st, n)
		}
	})

	t.Run("RevokedInvalidationRefusesResumeAndRefresh", func(t *testing.T) {
		slug := "itpassport5"
		h := hash(501)
		_, b1, _ := store.MintOrJoin(ctx, mint(slug, h, time.Now().Add(7*24*time.Hour)))
		if b1 == nil {
			t.Fatal("mint failed")
		}
		st, _ := store.Invalidate(ctx, slug, "revoked")
		if st != StatusOK {
			t.Fatalf("invalidate revoked: status=%v", st)
		}
		st, _ = store.FindLive(ctx, h)
		if st != StatusNotFound {
			t.Fatalf("resume after revoke: status=%v, want StatusNotFound", st)
		}
		st, _ = store.Refresh(ctx, b1.PassportID, slug, nil)
		if st != StatusNotFound {
			t.Fatalf("refresh after revoke: status=%v, want StatusNotFound", st)
		}
	})

	t.Run("InvalidateRefusesOutOfVocabularyReason", func(t *testing.T) {
		st, n := store.Invalidate(ctx, "itpassport7", "expired-by-magic")
		if st != StatusUnavailable || n != 0 {
			t.Fatalf("reason outside the closed set: status=%v count=%d, want StatusUnavailable/0", st, n)
		}
	})

	t.Run("InvalidateWithNothingLiveIsOkZero", func(t *testing.T) {
		st, n := store.Invalidate(ctx, "itpassport7", "completed")
		if st != StatusOK || n != 0 {
			t.Fatalf("empty tombstone: status=%v count=%d, want StatusOK/0", st, n)
		}
	})

	t.Run("UnknownTokenResumeReturnsNotFound", func(t *testing.T) {
		st, rb := store.FindLive(ctx, hash(999))
		if st != StatusNotFound || rb != nil {
			t.Fatalf("unknown hash: status=%v binding=%v, want StatusNotFound", st, rb)
		}
	})

	t.Run("SpentInviteTTLMintsNothing", func(t *testing.T) {
		slug := "itpassport7"
		h := hash(701)
		st, binding, disposition := store.MintOrJoin(ctx, mint(slug, h, time.Now().Add(-1*time.Hour)))
		if st != StatusNotFound || binding != nil || disposition != "expired" {
			t.Fatalf("spent TTL: status=%v disposition=%q binding=%v, want StatusNotFound/expired/nil", st, disposition, binding)
		}
	})
}
