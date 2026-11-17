package catalog

// TKT-316n Stage C-1b — the override-commit pipeline gate.
//
// Two halves:
//
//  1. Hermetic (always runs, no infra): the closed-set validateBatch
//     table — subject/snapshot/shape refusals, the custom-tier floor-free
//     rule, the annual 10× floor rule — the one-key outbox payload, the
//     source-discipline bars (INSERT-only; no UPDATE / no DELETE token),
//     and the nil-argument wiring errors.
//  2. Venue-coupled (pgtest 15432 only, never 5432): the real 000052 /
//     000053 pair applied to a disposable per-package scratch database —
//     the binding sanity check, the happy path (override rows + the
//     single outbox row, one transaction), the floor-escalation rollback,
//     the custom-tier pass, the snapshot_mismatch backstop, and the
//     public-bound-handle refusal.

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"
)

// --- hermetic ------------------------------------------------------------

func v4() uuid.UUID { return uuid.New() }

func TestValidateBatchTable(t *testing.T) {
	validItem := OverrideItem{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}
	customBelowPreset := OverrideItem{RungKey: "custom-rung", UnitAmountMinor: 1, Currency: "USD", Interval: "month"}
	freeZero := OverrideItem{RungKey: "free", UnitAmountMinor: 0, Currency: "USD", Interval: "month"}
	cases := []struct {
		name   string
		batch  OverrideBatch
		want   string // RefusalClass; "" = accept
		marker string
	}{
		{"valid month", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, "", ""},
		{"valid year", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "org-scale", UnitAmountMinor: 199000, Currency: "USD", Interval: "year"}}}, "", ""},
		{"custom tier floor-free below preset floor", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: v4(), Items: []OverrideItem{customBelowPreset}}, "", ""},
		{"free zero honored", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: v4(), Items: []OverrideItem{freeZero}}, "", ""},

		{"empty items refused", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: v4(), Items: nil}, RefusalShapeCheck, ""},
		{"nil snapshot refused", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: uuid.Nil, Items: []OverrideItem{validItem}}, RefusalShapeCheck, ""},
		{"v1 snapshot refused", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: uuid.MustParse("00000000-0000-1000-8000-000000000000"), Items: []OverrideItem{validItem}}, RefusalShapeCheck, ""},
		{"v7 snapshot refused (v4-only grammar)", OverrideBatch{TenantSlug: "acme-market", SnapshotUUID: uuid.MustParse("00000000-0000-7000-8000-000000000000"), Items: []OverrideItem{validItem}}, RefusalShapeCheck, ""},

		{"empty slug refused", OverrideBatch{TenantSlug: "", SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, RefusalSubjectRejected, ""},
		{"platform slug refused", OverrideBatch{TenantSlug: "platform", SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, RefusalSubjectRejected, ""},
		{"uppercase slug refused", OverrideBatch{TenantSlug: "Acme", SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, RefusalSubjectRejected, ""},
		{"underscore slug refused", OverrideBatch{TenantSlug: "acme_market", SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, RefusalSubjectRejected, ""},
		{"leading hyphen slug refused", OverrideBatch{TenantSlug: "-acme", SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, RefusalSubjectRejected, ""},
		{"trailing hyphen slug refused", OverrideBatch{TenantSlug: "acme-", SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, RefusalSubjectRejected, ""},
		{"overlong slug refused", OverrideBatch{TenantSlug: strings.Repeat("a", 64), SnapshotUUID: v4(), Items: []OverrideItem{validItem}}, RefusalSubjectRejected, ""},

		{"bad rung key refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "Consumer-Pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}}}, RefusalShapeCheck, "rung_key=Consumer-Pro"},
		{"underscored rung refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer_pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}}}, RefusalShapeCheck, "rung_key=consumer_pro"},
		{"too-short rung refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "a", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}}}, RefusalShapeCheck, "rung_key=a"},

		{"week cadence refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "week"}}}, RefusalShapeCheck, "rung_key=consumer-pro"},
		{"month-uppercase refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "MONTH"}}}, RefusalShapeCheck, "rung_key=consumer-pro"},

		{"lowercase usd refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "usd", Interval: "month"}}}, RefusalShapeCheck, "rung_key=consumer-pro"},
		{"non-USD refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "EUR", Interval: "month"}}}, RefusalShapeCheck, "rung_key=consumer-pro"},
		{"missing currency refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "", Interval: "month"}}}, RefusalShapeCheck, "rung_key=consumer-pro"},

		{"negative amount refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer-pro", UnitAmountMinor: -1, Currency: "USD", Interval: "month"}}}, RefusalShapeCheck, "rung_key=consumer-pro"},
		{"int32-overflow amount refused", OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "custom-rung", UnitAmountMinor: math.MaxInt32 + 1, Currency: "USD", Interval: "month"}}}, RefusalShapeCheck, "rung_key=custom-rung"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := validateBatch(tc.batch)
			if tc.want == "" {
				if out != nil {
					t.Fatalf("validateBatch refusal = %+v, want accept", out)
				}
				return
			}
			if out == nil {
				t.Fatalf("validateBatch accepted, want refusal %q", tc.want)
			}
			if out.RefusalClass != tc.want {
				t.Fatalf("refusal class = %q, want %q", out.RefusalClass, tc.want)
			}
			if tc.marker != "" && out.FailureMarker != tc.marker {
				t.Fatalf("failure marker = %q, want %q", out.FailureMarker, tc.marker)
			}
		})
	}
}

func TestSnapshotPayloadCarriesExactlyOneKey(t *testing.T) {
	snapshot := v4()
	payload, err := snapshotPayload(snapshot)
	if err != nil {
		t.Fatalf("snapshotPayload: %v", err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("decode payload: %v (payload = %q)", err, string(payload))
	}
	if len(decoded) != 1 {
		t.Fatalf("payload carries %d keys, want exactly 1: %v", len(decoded), decoded)
	}
	got, ok := decoded["snapshot_uuid"]
	if !ok {
		t.Fatalf("payload key set = %v, want exactly snapshot_uuid", decoded)
	}
	if got != snapshot.String() {
		t.Fatalf("snapshot_uuid = %q, want %q", got, snapshot.String())
	}
}

func TestMintSubjectGrammar(t *testing.T) {
	if got := mintSubject("acme-market"); got != "marketplace.acme-market.mint" {
		t.Fatalf("mintSubject = %q", got)
	}
}

func TestFloorForCadences(t *testing.T) {
	monthly, ok := floorFor(OverrideItem{RungKey: "consumer-pro", Interval: "month"})
	if !ok || monthly != 1500 {
		t.Fatalf("monthly floor = (%d, %v), want (1500, true)", monthly, ok)
	}
	annual, ok := floorFor(OverrideItem{RungKey: "consumer-pro", Interval: "year"})
	if !ok || annual != 15000 {
		t.Fatalf("annual floor = (%d, %v), want (15000, true)", annual, ok)
	}
	if _, ok := floorFor(OverrideItem{RungKey: "custom-rung", Interval: "month"}); ok {
		t.Fatal("custom tier reported a floor, want none")
	}
	if _, ok := floorFor(OverrideItem{RungKey: "consumer-pro", Interval: "week"}); ok {
		t.Fatal("unadmitted cadence resolved a floor, want none")
	}
}

func TestCommitOverridesNilWiring(t *testing.T) {
	batch := OverrideBatch{TenantSlug: "acme", SnapshotUUID: v4(), Items: []OverrideItem{{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"}}}
	if _, err := CommitOverrides(nil, nil, batch); err == nil { //nolint:staticcheck // intentional nil ctx
		t.Fatal("nil context accepted, want error")
	}
	outcome, err := CommitOverrides(context.Background(), nil, batch)
	if err == nil {
		t.Fatal("nil executor accepted, want error")
	}
	if outcome.Accepted {
		t.Fatal("nil executor produced Accepted=true, want fail-closed")
	}
}

// TestPipelineSourceDiscipline pins the INSERT-ONLY bar: pipeline.go must
// contain no UPDATE or DELETE token of any shape.
func TestPipelineSourceDiscipline(t *testing.T) {
	src, err := os.ReadFile("pipeline.go")
	if err != nil {
		t.Fatalf("read pipeline.go: %v", err)
	}
	for _, token := range []string{"UPDATE", "Update", "DELETE", "Delete", "delete("} {
		if strings.Contains(string(src), token) {
			t.Errorf("pipeline.go contains forbidden token %q — the pipeline is INSERT-ONLY", token)
		}
	}
}

// --- venue: pgtest 15432 only, never 5432 --------------------------------

const sanctionedCatalogVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// catalogVenuePackage is this suite's per-package database identifier for
// the shared venue helper (TKT-267): the derived database is
// csprngtest_catalog_pipeline.
const catalogVenuePackage = "catalog_pipeline"

func catalogVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedCatalogVenueDSN
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		t.Fatalf("venue DSN is not a parseable postgres URL")
	}
	if u.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", u.Port())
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

func applyCatalogueMigrations(t *testing.T, ctx context.Context, scratchDSN string) {
	t.Helper()
	up52, err := os.ReadFile("../../migrations/000052_market_catalogue.up.sql")
	if err != nil {
		t.Fatalf("read 000052: %v", err)
	}
	up53, err := os.ReadFile("../../migrations/000053_price_overrides_extend.up.sql")
	if err != nil {
		t.Fatalf("read 000053: %v", err)
	}
	ddl, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = ddl.Close() }()
	if _, err := ddl.ExecContext(ctx, string(up52)); err != nil {
		t.Fatalf("apply 000052: %v", err)
	}
	if _, err := ddl.ExecContext(ctx, string(up53)); err != nil {
		t.Fatalf("apply 000053: %v", err)
	}
}

func countRows(t *testing.T, ctx context.Context, handle *bun.DB, query string, args ...any) int64 {
	t.Helper()
	var count int64
	if err := handle.NewRaw(query, args...).Scan(ctx, &count); err != nil {
		t.Fatalf("count query %q: %v", query, err)
	}
	return count
}

func validVenueBatch(slug string, snapshot uuid.UUID, items []OverrideItem) OverrideBatch {
	return OverrideBatch{TenantSlug: slug, SnapshotUUID: snapshot, Items: items}
}

func venueItems() []OverrideItem {
	return []OverrideItem{
		{RungKey: "consumer-pro", UnitAmountMinor: 1500, Currency: "USD", Interval: "month"},
		{RungKey: "consumer-pro", UnitAmountMinor: 15000, Currency: "USD", Interval: "year"},
		{RungKey: "guardian-solo", UnitAmountMinor: 800, Currency: "USD", Interval: "month"},
	}
}

func TestVenueCommitOverridesHappyPath(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	snapshot := uuid.New()
	batch := validVenueBatch("venue-save", snapshot, venueItems())
	outcome, err := CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("CommitOverrides refused: %+v, want accept", outcome)
	}
	if outcome.SnapshotID != snapshot {
		t.Fatalf("SnapshotID = %s, want %s", outcome.SnapshotID, snapshot)
	}

	// override rows landed, verdict authored, policy literal pinned
	rows := int64(0)
	type authoredRow struct {
		RungKey         string  `bun:"rung_key"`
		Verdict         string  `bun:"verdict"`
		PolicyVersion   string  `bun:"policy_version"`
		UnitAmountMinor *int32  `bun:"unit_amount_minor"`
		Currency        *string `bun:"currency"`
		Interval        *string `bun:"interval"`
	}
	var got []authoredRow
	if err := tenantDB.NewRaw(
		`SELECT rung_key, verdict, policy_version, unit_amount_minor, currency, interval
		   FROM price_changes WHERE snapshot_id = ? ORDER BY rung_key, interval`, snapshot).
		Scan(ctx, &got); err != nil {
		t.Fatalf("scan override rows: %v", err)
	}
	rows = int64(len(got))
	if rows != 3 {
		t.Fatalf("price_changes rows for snapshot = %d, want 3", rows)
	}
	for _, r := range got {
		if r.Verdict != "authored" {
			t.Errorf("row %q verdict = %q, want authored", r.RungKey, r.Verdict)
		}
		if r.PolicyVersion != PolicyVersion {
			t.Errorf("row %q policy_version = %q, want %q", r.RungKey, r.PolicyVersion, PolicyVersion)
		}
		if r.UnitAmountMinor == nil || r.Currency == nil || r.Interval == nil {
			t.Errorf("row %q has NULL authored cells, want all three set", r.RungKey)
		}
	}

	// exactly one outbox row; subject bound; payload one key; pub_at NULL
	type outboxRow struct {
		Subject      string          `bun:"subject"`
		Payload      json.RawMessage `bun:"payload"`
		SnapshotUUID uuid.UUID       `bun:"snapshot_uuid"`
		PubAt        *time.Time      `bun:"pub_at"`
	}
	var outbox []outboxRow
	if err := tenantDB.NewRaw(
		`SELECT subject, payload, snapshot_uuid, pub_at
		   FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot).
		Scan(ctx, &outbox); err != nil {
		t.Fatalf("scan outbox row: %v", err)
	}
	if len(outbox) != 1 {
		t.Fatalf("outbox rows for snapshot = %d, want exactly 1", len(outbox))
	}
	row := outbox[0]
	if row.Subject != "marketplace.venue-save.mint" {
		t.Errorf("outbox subject = %q, want marketplace.venue-save.mint", row.Subject)
	}
	if row.PubAt != nil {
		t.Errorf("outbox pub_at = %v, want NULL (relay fills at publish time)", row.PubAt)
	}
	var keys map[string]string
	if err := json.Unmarshal(row.Payload, &keys); err != nil {
		t.Fatalf("decode outbox payload: %v", err)
	}
	if len(keys) != 1 || keys["snapshot_uuid"] != snapshot.String() {
		t.Errorf("outbox payload = %v, want exactly one key snapshot_uuid=%s", keys, snapshot)
	}
}

func TestVenueFloorEscalationRollsBackEverything(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	snapshot := uuid.New()
	// One valid rung, one below-floor rung — NOTHING may commit.
	batch := validVenueBatch("venue-save", snapshot, []OverrideItem{
		{RungKey: "consumer-basic", UnitAmountMinor: 500, Currency: "USD", Interval: "month"},
		{RungKey: "consumer-pro", UnitAmountMinor: 1499, Currency: "USD", Interval: "month"},
	})
	outcome, err := CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if outcome.Accepted {
		t.Fatal("below-floor batch accepted, want refusal")
	}
	if outcome.RefusalClass != RefusalFloorEscalation {
		t.Fatalf("RefusalClass = %q, want floor_escalation", outcome.RefusalClass)
	}
	if outcome.FailureMarker != "rung_key=consumer-pro" {
		t.Fatalf("FailureMarker = %q, want rung_key=consumer-pro", outcome.FailureMarker)
	}
	if n := countRows(t, ctx, tenantDB,
		`SELECT count(*) FROM price_changes WHERE snapshot_id = ?`, snapshot); n != 0 {
		t.Fatalf("price_changes rows committed = %d, want 0 (whole transaction rolled back)", n)
	}
	if n := countRows(t, ctx, tenantDB,
		`SELECT count(*) FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot); n != 0 {
		t.Fatalf("outbox rows committed = %d, want 0", n)
	}
}

func TestVenueAnnualFloorBoundary(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	below := uuid.New()
	batch := validVenueBatch("venue-save", below, []OverrideItem{
		{RungKey: "consumer-pro", UnitAmountMinor: 14999, Currency: "USD", Interval: "year"},
	})
	outcome, err := CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if outcome.Accepted || outcome.RefusalClass != RefusalFloorEscalation {
		t.Fatalf("outcome = %+v, want floor_escalation (annual floor is exactly 10× monthly)", outcome)
	}

	atFloor := uuid.New()
	batch = validVenueBatch("venue-save", atFloor, []OverrideItem{
		{RungKey: "consumer-pro", UnitAmountMinor: 15000, Currency: "USD", Interval: "year"},
	})
	outcome, err = CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("CommitOverrides at floor: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("at-floor annual batch refused: %+v, want accept (floor is a minimum, inclusive)", outcome)
	}
}

func TestVenueCustomTierFloorFree(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	snapshot := uuid.New()
	batch := validVenueBatch("venue-save", snapshot, []OverrideItem{
		{RungKey: "custom-acme", UnitAmountMinor: 1, Currency: "USD", Interval: "month"},
	})
	outcome, err := CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("custom tier refused: %+v, want accept (custom tiers are floor-free by absence from the template)", outcome)
	}
	if n := countRows(t, ctx, tenantDB,
		`SELECT count(*) FROM price_changes WHERE snapshot_id = ?`, snapshot); n != 1 {
		t.Fatalf("price_changes rows = %d, want 1", n)
	}
}

func TestVenueFreeZeroMintHonored(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	snapshot := uuid.New()
	batch := validVenueBatch("venue-save", snapshot, []OverrideItem{
		{RungKey: "free", UnitAmountMinor: 0, Currency: "USD", Interval: "month"},
	})
	outcome, err := CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("free $0 batch refused: %+v, want accept (floor(free)=0, inclusive)", outcome)
	}
}

func TestVenueSubjectRejectedCommitsNothing(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	snapshot := uuid.New()
	batch := OverrideBatch{TenantSlug: "Venue_Save", SnapshotUUID: snapshot, Items: venueItems()}
	outcome, err := CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("CommitOverrides: %v", err)
	}
	if outcome.Accepted || outcome.RefusalClass != RefusalSubjectRejected {
		t.Fatalf("outcome = %+v, want subject_rejected", outcome)
	}
	if n := countRows(t, ctx, tenantDB,
		`SELECT count(*) FROM price_changes WHERE snapshot_id = ?`, snapshot); n != 0 {
		t.Fatalf("price_changes rows = %d, want 0", n)
	}
}

func TestVenueSnapshotMismatchOnRecommit(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	tenantDB, err := models.NewSchemaScopedDB(scratchDSN, "tenant_template")
	if err != nil {
		t.Fatalf("open tenant_template handle: %v", err)
	}
	defer func() { _ = tenantDB.Close() }()

	snapshot := uuid.New()
	batch := validVenueBatch("venue-save", snapshot, venueItems())
	outcome, err := CommitOverrides(ctx, tenantDB, batch)
	if err != nil {
		t.Fatalf("first CommitOverrides: %v", err)
	}
	if !outcome.Accepted {
		t.Fatalf("first commit refused: %+v", outcome)
	}
	// Same snapshot identity re-saved: outbox UNIQUE(snapshot_uuid)
	// backstop fires; the whole second transaction rolls back.
	outcome, err = CommitOverrides(ctx, tenantDB, batch)
	if err == nil {
		t.Fatal("second commit with identical snapshot accepted silently, want snapshot_mismatch refusal")
	}
	if outcome.Accepted || outcome.RefusalClass != RefusalSnapshotMismatch {
		t.Fatalf("outcome = %+v, want snapshot_mismatch", outcome)
	}
	if n := countRows(t, ctx, tenantDB,
		`SELECT count(*) FROM price_changes WHERE snapshot_id = ?`, snapshot); n != 3 {
		t.Fatalf("price_changes rows after re-commit = %d, want exactly 3 (second tx rolled back)", n)
	}
	if n := countRows(t, ctx, tenantDB,
		`SELECT count(*) FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshot); n != 1 {
		t.Fatalf("outbox rows after re-commit = %d, want exactly 1", n)
	}
}

func TestVenuePublicBoundHandleRefuses(t *testing.T) {
	base, ok := catalogVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, catalogVenuePackage)
	scratchDSN += "&default_query_exec_mode=exec"
	applyCatalogueMigrations(t, ctx, scratchDSN)

	publicDB, err := models.NewSchemaScopedDB(scratchDSN, "public")
	if err != nil {
		t.Fatalf("open public-schema handle: %v", err)
	}
	defer func() { _ = publicDB.Close() }()

	snapshot := uuid.New()
	batch := validVenueBatch("venue-save", snapshot, venueItems())
	outcome, err := CommitOverrides(ctx, publicDB, batch)
	if err == nil {
		t.Fatal("public-bound handle accepted, want fail-closed refusal")
	}
	if outcome.Accepted {
		t.Fatal("public-bound handle produced Accepted=true, want fail-closed")
	}
	if n := countRows(t, ctx, publicDB,
		`SELECT count(*) FROM public.market_template`); n != 12 {
		t.Fatalf("market_template rows = %d, want 12 untouched", n)
	}
}
