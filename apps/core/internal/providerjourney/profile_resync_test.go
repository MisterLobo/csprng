package providerjourney

// TKT-344 — profile-save sync re-arm tests.
//   - TestRearmActivationOutbox is the venue-backed proof: it runs
//     rearmActivationOutbox against the SANCTIONED scratch venue only
//     (15432, via CSPRNG_RLS_TEST_DATABASE_URL), never the durable
//     5432 cluster — the STOP LINE. When the variable is unset the
//     suite skips loudly (the auto_release_outbox_scratch_test.go
//     precedent), so the hermetic gate stays green with no venue.
//     Tables are born from the LIVE models (EnsureTenantSchema).
//   - TestSaveProviderProfileDefersWhenResyncUnavailable is hermetic:
//     a nil or erroring OpenTenant seam must never fail the profile
//     save (the re-arm is best-effort; the profile is the primary
//     write).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func TestRearmActivationOutbox(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-344 scratch-venue re-arm proof; set it to the 15432 scratch DSN to run")
	}
	if !strings.Contains(dsn, ":15432/") {
		t.Fatalf("CSPRNG_RLS_TEST_DATABASE_URL must point at the 15432 scratch venue (STOP LINE: never 5432): %q", dsn)
	}
	ctx := context.Background()

	admin, err := models.NewSchemaScopedDB(dsn, "public")
	if err != nil {
		t.Fatalf("open scratch admin handle: %v", err)
	}
	defer func() { _ = admin.Close() }()
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping scratch venue: %v — provision pgtest and re-run; NOTHING was applied", err)
	}

	slug := fmt.Sprintf("t344-%s", strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatalf("create scratch schema: %v", err)
	}
	if err := models.EnsureTenantSchema(ctx, admin, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}

	handle, err := models.NewSchemaScopedDB(dsn, schema)
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	defer func() { _ = handle.Close() }()

	providerID := uuid.New()
	userID := uuid.New()
	if _, err := handle.NewRaw(
		`INSERT INTO providers (id, user_id, slug, display_name, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 'active', NOW(), NOW())`,
		providerID, userID, "p_test344", "pending").Exec(ctx); err != nil {
		t.Fatalf("insert provider row: %v", err)
	}

	// INSERT arm: no outbox row yet -> one pending row with the
	// {provider_id, tenant_id} payload.
	if err := rearmActivationOutbox(ctx, handle, slug, providerID); err != nil {
		t.Fatalf("rearm (insert arm): %v", err)
	}
	var (
		outTenant   string
		payload     []byte
		processed   bool
		attempts    int32
		deadLetter  bool
		processedAt *string
		lastError   *string
	)
	readRow := func() {
		t.Helper()
		if err := handle.QueryRowContext(ctx,
			`SELECT tenant_id, payload, processed, attempts, dead_letter, processed_at, last_error
			 FROM provider_activation_outbox WHERE provider_id = ?`,
			providerID).Scan(&outTenant, &payload, &processed, &attempts, &deadLetter, &processedAt, &lastError); err != nil {
			t.Fatalf("read outbox row: %v", err)
		}
	}
	readRow()
	if outTenant != slug {
		t.Fatalf("outbox tenant_id = %q, want the tenant slug %q", outTenant, slug)
	}
	if processed || attempts != 0 || deadLetter {
		t.Fatalf("fresh row must be pending (processed=%v attempts=%d dead_letter=%v)", processed, attempts, deadLetter)
	}
	var decoded map[string]string
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("outbox payload must be JSON: %v", err)
	}
	if len(decoded) != 2 || decoded["provider_id"] != providerID.String() || decoded["tenant_id"] != slug {
		t.Fatalf("payload = %s, want provider_id=%s tenant_id=%s", payload, providerID, slug)
	}

	// Simulate a consumed + dead-lettered row, then re-arm: the
	// ON CONFLICT arm must reset it to pending.
	if _, err := handle.NewRaw(
		`UPDATE provider_activation_outbox
		 SET processed = true, attempts = 3, dead_letter = true, processed_at = NOW(), last_error = 'boom'
		 WHERE provider_id = ?`, providerID).Exec(ctx); err != nil {
		t.Fatalf("mark row processed/dead-lettered: %v", err)
	}
	if err := rearmActivationOutbox(ctx, handle, slug, providerID); err != nil {
		t.Fatalf("rearm (reset arm): %v", err)
	}
	readRow()
	if processed || attempts != 0 || deadLetter || processedAt != nil || lastError != nil {
		t.Fatalf("re-armed row must be pending and clean (processed=%v attempts=%d dead_letter=%v processed_at=%v last_error=%v)",
			processed, attempts, deadLetter, processedAt, lastError)
	}
	var n int
	if err := handle.QueryRowContext(ctx,
		`SELECT count(*) FROM provider_activation_outbox WHERE provider_id = ?`, providerID).Scan(&n); err != nil {
		t.Fatalf("count outbox rows: %v", err)
	}
	if n != 1 {
		t.Fatalf("outbox rows for provider = %d, want exactly 1 (UNIQUE provider_id)", n)
	}
}

// TestSaveProviderProfileRearmStoresTenantSlug is the PRODUCTION-shape
// proof: the TenantContext carries the tenant UUID (DeriveTenancy ->
// ident.TenantID.String()), never the slug, and the re-arm must still
// store the SLUG in provider_activation_outbox.tenant_id + payload.
// The consumer opens models.NewTenantDB(dsn, tenant_id) -> tenant_<slug>,
// so a UUID resolves a nonexistent schema and the re-sync silently never
// runs — the TKT-344 lead-review defect. The venue test above passes a
// slug straight to rearmActivationOutbox and so never exercised this.
func TestSaveProviderProfileRearmStoresTenantSlug(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-344 UUID-shape scratch-venue proof; set it to the 15432 scratch DSN to run")
	}
	if !strings.Contains(dsn, ":15432/") {
		t.Fatalf("CSPRNG_RLS_TEST_DATABASE_URL must point at the 15432 scratch venue (STOP LINE: never 5432): %q", dsn)
	}
	ctx := context.Background()

	admin, err := models.NewSchemaScopedDB(dsn, "public")
	if err != nil {
		t.Fatalf("open scratch admin handle: %v", err)
	}
	defer func() { _ = admin.Close() }()
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping scratch venue: %v — provision pgtest and re-run; NOTHING was applied", err)
	}

	slug := fmt.Sprintf("t344u-%s", strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatalf("create scratch schema: %v", err)
	}
	if err := models.EnsureTenantSchema(ctx, admin, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}

	handle, err := models.NewSchemaScopedDB(dsn, schema)
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	defer func() { _ = handle.Close() }()

	providerID := uuid.New()
	if _, err := handle.NewRaw(
		`INSERT INTO providers (id, user_id, slug, display_name, status, created_at, updated_at)
		 VALUES (?, ?, ?, 'pending', 'active', NOW(), NOW())`,
		providerID, uuid.New(), "p_test344u").Exec(ctx); err != nil {
		t.Fatalf("insert provider row: %v", err)
	}

	// Production shape: the TenantContext carries the tenant UUID, and
	// OpenTenant resolves it to the tenant handle (the production
	// tenantDBOpener UUID -> schema resolution, stubbed here by the
	// schema-scoped opener). SaveProviderProfile must resolve the slug
	// from the handle's own schema before writing the outbox row.
	tenantUUID := uuid.NewString()
	svc := NewService(Deps{
		Subject:  fakeSubjectResolver{provider: availability.Provider{ID: providerID.String()}},
		Profiles: authz.NewInMemoryProfileStore(),
		OpenTenant: func(string) (*bun.DB, error) {
			return models.NewSchemaScopedDB(dsn, schema)
		},
	})
	if _, err := svc.SaveProviderProfile(
		ctxFor(tenantUUID, "user-1", authz.RoleProvider),
		&providerv1.SaveProviderProfileRequest{DisplayName: "Dr. Ada"},
	); err != nil {
		t.Fatalf("SaveProviderProfile: %v", err)
	}

	var (
		outTenant string
		payload   []byte
	)
	if err := handle.QueryRowContext(ctx,
		`SELECT tenant_id, payload FROM provider_activation_outbox WHERE provider_id = ?`,
		providerID).Scan(&outTenant, &payload); err != nil {
		t.Fatalf("read outbox row: %v", err)
	}
	if outTenant != slug {
		t.Fatalf("outbox tenant_id = %q, want the tenant slug %q (context carried the UUID %q; a UUID here makes the consumer resolve a nonexistent tenant_<uuid> schema)", outTenant, slug, tenantUUID)
	}
	var decoded map[string]string
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("outbox payload must be JSON: %v", err)
	}
	if len(decoded) != 2 || decoded["provider_id"] != providerID.String() || decoded["tenant_id"] != slug {
		t.Fatalf("payload = %s, want provider_id=%s tenant_id=%s", payload, providerID, slug)
	}
}

func TestSaveProviderProfileDefersWhenResyncUnavailable(t *testing.T) {
	providerID := uuid.New()
	ctx := ctxFor("tenant-a", "user-1", authz.RoleProvider)

	// Nil OpenTenant (the hermetic posture — existing carrier tests
	// already run this way, pinned here under the TKT-344 name).
	svcNil := NewService(Deps{
		Subject:  fakeSubjectResolver{provider: availability.Provider{ID: providerID.String()}},
		Profiles: authz.NewInMemoryProfileStore(),
	})
	saved, err := svcNil.SaveProviderProfile(ctx, &providerv1.SaveProviderProfileRequest{DisplayName: "Dr. Ada"})
	require.NoError(t, err)
	require.Equal(t, "Dr. Ada", saved.GetDisplayName())

	// Erroring OpenTenant: the save still succeeds — the re-arm is
	// derivative and best-effort.
	svcErr := NewService(Deps{
		Subject:  fakeSubjectResolver{provider: availability.Provider{ID: providerID.String()}},
		Profiles: authz.NewInMemoryProfileStore(),
		OpenTenant: func(tenantID string) (*bun.DB, error) {
			return nil, errors.New("tenant db unavailable")
		},
	})
	saved, err = svcErr.SaveProviderProfile(ctx, &providerv1.SaveProviderProfileRequest{DisplayName: "Dr. Ada"})
	require.NoError(t, err)
	require.Equal(t, "Dr. Ada", saved.GetDisplayName())
}
