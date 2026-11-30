package providerjourney

// Scratch-venue producer proof for TKT-331q (the full-transport ruling):
// runs BunAutoReleaseWriter.AutoRelease end-to-end against the
// SANCTIONED scratch venue only (15432, via
// CSPRNG_RLS_TEST_DATABASE_URL), never the durable 5432 cluster — the
// STOP LINE. When the variable is unset the suite skips loudly (the
// party_writer_scratch_test.go precedent), so the hermetic gate stays
// green with no venue. Tables are born from the LIVE models
// (EnsureTenantSchema), never hand-made DDL.
//
// What it proves, on a real tenant schema:
//   - the release transaction commits provider active + membership
//     verified + pending consumed + EXACTLY ONE
//     provider_activation_outbox row (processed=false, tenant_id = the
//     tenant slug, payload {"provider_id": <the created provider>,
//     "tenant_id": <slug>});
//   - a second release for the same email converges: the provider stays
//     one row, the outbox stays one row (ON CONFLICT / UNIQUE) — one
//     activation sync per provider, ever;
//   - a release whose pending record is absent fails and rolls back
//     EVERYTHING (no provider row, no outbox row) — the event can
//     never fire for an uncommitted activation.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/models"
)

func TestAutoReleaseInsertsActivationOutboxRow(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CSPRNG_RLS_TEST_DATABASE_URL not set — skipping the TKT-331q scratch-venue producer proof; set it to the 15432 scratch DSN to run")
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

	slug := fmt.Sprintf("t331q-%s", strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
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

	tenantHandle, err := models.NewSchemaScopedDB(dsn, schema)
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	defer func() { _ = tenantHandle.Close() }()

	writer := &BunAutoReleaseWriter{}
	outboxCount := func() int {
		var n int
		if err := tenantHandle.QueryRowContext(ctx,
			`SELECT count(*) FROM provider_activation_outbox`).Scan(&n); err != nil {
			t.Fatalf("count outbox rows: %v", err)
		}
		return n
	}
	providerCount := func() int {
		var n int
		if err := tenantHandle.QueryRowContext(ctx,
			`SELECT count(*) FROM providers`).Scan(&n); err != nil {
			t.Fatalf("count providers: %v", err)
		}
		return n
	}
	insertPending := func(key, emailTag, setKey string) {
		t.Helper()
		if _, err := tenantHandle.NewInsert().Model(&models.ProviderEvidenceSubmission{
			SubmissionKey:     key,
			EmailLookup:       &emailTag,
			RequirementSetKey: setKey,
			Status:            "pending_review",
		}).Exec(ctx); err != nil {
			t.Fatalf("insert pending row: %v", err)
		}
	}

	// First release: active + exactly one outbox row carrying the
	// created provider's id and the slug.
	emailTag := "tag-331q-" + uuid.NewString()[:8]
	key := "key-331q-" + uuid.NewString()[:8]
	insertPending(key, emailTag, "tutoring-none")
	in := AutoReleaseInput{TenantID: "scratch", SubmissionKey: key, RequirementSetKey: "tutoring-none", EmailLookup: emailTag}
	if err := writer.AutoRelease(ctx, tenantHandle, in); err != nil {
		t.Fatalf("AutoRelease: %v", err)
	}
	if got := providerCount(); got != 1 {
		t.Fatalf("providers = %d, want 1", got)
	}
	if got := outboxCount(); got != 1 {
		t.Fatalf("outbox rows = %d, want exactly 1", got)
	}
	var (
		status    string
		outTenant string
		payload   []byte
		processed bool
	)
	if err := tenantHandle.QueryRowContext(ctx,
		`SELECT status FROM providers LIMIT 1`).Scan(&status); err != nil {
		t.Fatalf("read provider status: %v", err)
	}
	if status != "active" {
		t.Fatalf("provider status = %q, want active", status)
	}
	if err := tenantHandle.QueryRowContext(ctx,
		`SELECT tenant_id, payload, processed FROM provider_activation_outbox LIMIT 1`).Scan(&outTenant, &payload, &processed); err != nil {
		t.Fatalf("read outbox row: %v", err)
	}
	if outTenant != slug {
		t.Fatalf("outbox tenant_id = %q, want the tenant slug %q", outTenant, slug)
	}
	if processed {
		t.Fatal("fresh outbox row must be unprocessed (relay publishes it)")
	}
	var providerID uuid.UUID
	if err := tenantHandle.QueryRowContext(ctx,
		`SELECT id FROM providers LIMIT 1`).Scan(&providerID); err != nil {
		t.Fatalf("read provider id: %v", err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("outbox payload must be JSON: %v", err)
	}
	if len(decoded) != 2 || decoded["provider_id"] != providerID.String() || decoded["tenant_id"] != slug {
		t.Fatalf("payload = %s, want provider_id=%s tenant_id=%s", payload, providerID, slug)
	}

	// Second release, same email (new submission key): converges —
	// still one provider, still one outbox row.
	key2 := "key-331q-" + uuid.NewString()[:8]
	insertPending(key2, emailTag, "tutoring-none")
	in.SubmissionKey = key2
	if err := writer.AutoRelease(ctx, tenantHandle, in); err != nil {
		t.Fatalf("converging AutoRelease: %v", err)
	}
	if got := providerCount(); got != 1 {
		t.Fatalf("after rerun providers = %d, want 1", got)
	}
	if got := outboxCount(); got != 1 {
		t.Fatalf("after rerun outbox rows = %d, want exactly 1 (idempotent producer)", got)
	}

	// Absent pending record: the release fails and rolls back
	// EVERYTHING — no provider, no outbox row. (The failing attempt
	// uses a fresh email tag so no converged row masks the check.)
	otherTag := "tag-331q-" + uuid.NewString()[:8]
	bad := AutoReleaseInput{
		TenantID:          "scratch",
		SubmissionKey:     "key-331q-absent-" + uuid.NewString()[:8],
		RequirementSetKey: "tutoring-none",
		EmailLookup:       otherTag,
	}
	if err := writer.AutoRelease(ctx, tenantHandle, bad); err == nil {
		t.Fatal("release with absent pending record must fail")
	}
	if got := providerCount(); got != 1 {
		t.Fatalf("after rollback providers = %d, want 1 (no phantom provider)", got)
	}
	if got := outboxCount(); got != 1 {
		t.Fatalf("after rollback outbox rows = %d, want 1 (no phantom event)", got)
	}
}
