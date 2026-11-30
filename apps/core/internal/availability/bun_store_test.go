package availability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

const (
	testProviderKey = "1111111a-1111-4111-8111-11111111111b"
	testBlockKey    = "2222222c-2222-4222-8222-22222222222d"
	testOverrideKey = "3333333e-3333-4333-8333-33333333333f"
)

func TestBunStoreFailsClosedWithoutDBOrTenant(t *testing.T) {
	store := NewBunStore(nil, nil)
	if _, err := store.ResolveProvider(context.Background(), testProviderKey); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("nil DB ResolveProvider error=%v", err)
	}
	if _, err := store.LoadSchedule(context.Background(), testProviderKey, time.Now(), time.Now()); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("nil DB LoadSchedule error=%v", err)
	}
	if _, err := store.ReadOverride(context.Background(), testOverrideKey); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("nil DB ReadOverride error=%v", err)
	}
	if _, err := store.ReadBlock(context.Background(), testBlockKey); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("nil DB ReadBlock error=%v", err)
	}
	nonNil := NewBunStore(&bun.DB{}, nil)
	if _, err := nonNil.ResolveProvider(context.Background(), testProviderKey); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("missing tenant context error=%v", err)
	}
}

// TestMapStoreErrorPreservesSettingsNotFound is the regression for the
// ListAvailability 503 (TKT-342): mapStoreError wrapped ErrSettingsNotFound
// inside ErrStoreUnavailable via %v, so errors.Is(err, ErrSettingsNotFound)
// was false and a provider with no settings row got codes.Unavailable
// (HTTP 503) instead of "no settings". The sentinel must pass through
// unchanged, like the sibling NotFound sentinels, and must NOT be
// reclassified as store-unavailable.
func TestMapStoreErrorPreservesSettingsNotFound(t *testing.T) {
	mapped := mapStoreError(ErrSettingsNotFound)
	if !errors.Is(mapped, ErrSettingsNotFound) {
		t.Fatalf("mapStoreError(ErrSettingsNotFound)=%v, want ErrSettingsNotFound identity", mapped)
	}
	if errors.Is(mapped, ErrStoreUnavailable) {
		t.Fatalf("mapStoreError(ErrSettingsNotFound)=%v, must not be ErrStoreUnavailable", mapped)
	}
	// Wrapped form: the sentinel carried inside a fmt wrap must survive too.
	wrapped := mapStoreError(fmt.Errorf("bun select: %w", ErrSettingsNotFound))
	if !errors.Is(wrapped, ErrSettingsNotFound) {
		t.Fatalf("mapStoreError(wrapped ErrSettingsNotFound)=%v, want sentinel identity", wrapped)
	}
}

// TestBunStoreQueriesCompareUUIDNatively is the regression for the interim
// ::text workaround TKT-153 was committed to retiring. A cast on either side
// of a provider-key comparison makes providers_pkey and the provider-leading
// secondary indexes unusable, which is what forced a sequential provider
// scan; these assertions fail if any cast comes back.
func TestBunStoreQueriesCompareUUIDNatively(t *testing.T) {
	queries := map[string]string{
		"provider":  providerQuery,
		"blocks":    blocksQuery,
		"block":     blockQuery,
		"overrides": overridesQuery,
		"bookings":  bookingsQuery,
		"override":  overrideQuery,
	}
	for name, query := range queries {
		if strings.Contains(query, "::text") {
			t.Errorf("%s query reintroduced a ::text cast: %s", name, query)
		}
		if strings.Contains(query, "::uuid") {
			t.Errorf("%s query reintroduced a ::uuid cast: %s", name, query)
		}
	}
	// The provider query must select the raw uuid column (no ::text in the
	// select list) and join/filter on the bare column.
	for _, want := range []string{
		"SELECT p.id, p.org_id",
		"LEFT JOIN provider_settings AS ps ON ps.provider_id = p.id",
		"WHERE p.id = ?",
	} {
		if !strings.Contains(providerQuery, want) {
			t.Errorf("provider query is missing %q: %s", want, providerQuery)
		}
	}
	for _, want := range []string{
		"JOIN providers AS p ON p.id = b.provider_id",
		"JOIN providers AS p ON p.id = o.provider_id",
	} {
		if !strings.Contains(blockQuery+overrideQuery, want) {
			t.Errorf("provider join is missing %q: %s", want, blockQuery+overrideQuery)
		}
	}
	for name, query := range map[string]string{
		"blocks":    blocksQuery,
		"overrides": overridesQuery,
		"bookings":  bookingsQuery,
	} {
		if !strings.Contains(query, "provider_id = ?") {
			t.Errorf("%s query does not bind the provider key natively: %s", name, query)
		}
	}

	// Render every statement through Bun's PostgreSQL generator so this
	// exercises the exact SQL text sent to the server, not just a source
	// string. Bun v1.2.18 inlines `?` arguments as quoted literals rather
	// than emitting $N placeholders, so the boundary UUID parse is also what
	// guarantees the inlined literal is a well-formed uuid constant.
	sqldb, err := sql.Open("pgx", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, pgdialect.New())
	end := time.Date(2026, 9, 26, 0, 0, 0, 0, time.UTC)
	start := end.AddDate(0, 0, -1)
	providerKey, err := ParseEntityKey(testProviderKey)
	if err != nil {
		t.Fatal(err)
	}
	blockKey, err := ParseEntityKey(testBlockKey)
	if err != nil {
		t.Fatal(err)
	}
	overrideKey, err := ParseEntityKey(testOverrideKey)
	if err != nil {
		t.Fatal(err)
	}
	renderedQueries := map[string]struct {
		query string
		args  []any
	}{
		"provider":  {providerQuery, []any{providerKey}},
		"blocks":    {blocksQuery, []any{providerKey, maxScheduleScan}},
		"block":     {blockQuery, []any{blockKey}},
		"overrides": {overridesQuery, []any{providerKey, end.Format("2006-01-02"), start.Format("2006-01-02"), maxScheduleScan}},
		"bookings":  {bookingsQuery, []any{providerKey, end, start, maxScheduleScan}},
		"override":  {overrideQuery, []any{overrideKey}},
	}
	for name, spec := range renderedQueries {
		buf, err := db.NewRaw(spec.query, spec.args...).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("%s render: %v", name, err)
		}
		if strings.Contains(string(buf), "::") {
			t.Errorf("%s rendered SQL contains a cast: %s", name, buf)
		}
		if strings.Contains(string(buf), "?") {
			t.Errorf("%s rendered SQL left an unbound placeholder: %s", name, buf)
		}
	}
	rendered, err := db.NewRaw(providerQuery, providerKey).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"ps.provider_id = p.id",
		"WHERE p.id = '" + testProviderKey + "'",
	} {
		if !strings.Contains(string(rendered), want) {
			t.Errorf("rendered provider query is missing %q: %s", want, rendered)
		}
	}
}

// TestBunStoreBindsParsedProviderKey proves the boundary rule TKT-148
// requires: the tenant-scoped provider key is a canonical UUID before any
// statement is built, so no opaque "P1"-style string can reach SQL.
func TestBunStoreBindsParsedProviderKey(t *testing.T) {
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{TenantID: "tenant-a"})
	store := NewBunStore(&bun.DB{}, nil)
	for _, opaque := range []string{"P1", "", testProviderKey + " ", testProviderKey + "\x00", "opaque-provider"} {
		if _, err := store.ResolveProvider(ctx, opaque); !errors.Is(err, ErrProviderNotFound) {
			t.Errorf("ResolveProvider(%q) error=%v, want ErrProviderNotFound", opaque, err)
		}
		if _, err := store.LoadSchedule(ctx, opaque, time.Now(), time.Now()); !errors.Is(err, ErrProviderNotFound) {
			t.Errorf("LoadSchedule(%q) error=%v, want ErrProviderNotFound", opaque, err)
		}
	}
	if _, err := store.ReadBlock(ctx, "block-1"); !errors.Is(err, ErrBlockNotFound) {
		t.Errorf("ReadBlock(non-uuid) error=%v, want ErrBlockNotFound", err)
	}
	if _, err := store.ReadOverride(ctx, "ovr-1"); !errors.Is(err, ErrOverrideNotFound) {
		t.Errorf("ReadOverride(non-uuid) error=%v, want ErrOverrideNotFound", err)
	}
}

func TestBunStoreHelpersPreserveUUIDKeysAndNulls(t *testing.T) {
	if got := quoteIdentifier(`tenant_"x"`); got != `"tenant_""x"""` {
		t.Fatalf("quoteIdentifier=%q", got)
	}
	row := bunOverrideRow{
		ID:         uuid.MustParse(testOverrideKey),
		ProviderID: uuid.MustParse(testProviderKey),
		StartDate:  time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC),
		EndDate:    time.Date(2026, 9, 26, 0, 0, 0, 0, time.UTC),
	}
	got := overrideFromRow(row)
	// The domain layer keeps strings: the typed key must round-trip to its
	// canonical text so a service-side identity comparison against the
	// requested provider_id stays byte-identical.
	if got.ID != testOverrideKey || got.ProviderID != testProviderKey || got.Reason != nil || got.StartLocal != nil || got.EndLocal != nil {
		t.Fatalf("override mapping=%+v", got)
	}
}

func TestBunStoreScheduleReadsHaveRowCaps(t *testing.T) {
	for name, query := range map[string]string{"blocks": blocksQuery, "overrides": overridesQuery, "bookings": bookingsQuery} {
		if !strings.Contains(query, "LIMIT ?") {
			t.Errorf("%s query has no row cap: %s", name, query)
		}
	}
	if maxScheduleScan != maxScheduleRows+1 {
		t.Fatalf("scan sentinel=%d, want one beyond cap=%d", maxScheduleScan, maxScheduleRows+1)
	}
}

func TestBunStoreDateRowsKeepBlockingOverrideVisible(t *testing.T) {
	// This is the hermetic regression for the production pgx/Bun path.
	// A live tenant-schema database is not required for the date
	// representation: bunOverrideRow is exactly the destination Bun uses
	// for the DATE columns, and time.Time mirrors pgx stdlib's return
	// value. Under the old string scan this row became an RFC3339 value;
	// GenerateSlots then indexed a different YYYY-MM-DD key and silently
	// returned bookable slots for a BLOCKING override.
	start := time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)
	row := bunOverrideRow{
		ID:         uuid.MustParse(testOverrideKey),
		ProviderID: uuid.MustParse(testProviderKey),
		StartDate:  start,
		EndDate:    start,
		Timezone:   "UTC",
		IsBlocking: true,
	}
	override := overrideFromRow(row)
	if override.StartDate != "2026-09-25" || override.EndDate != "2026-09-25" {
		t.Fatalf("DATE mapping = %+v, want calendar keys", override)
	}
	schedule := Schedule{
		Provider: Provider{ID: testProviderKey, Timezone: "UTC", SlotDurationMinutes: 60},
		Blocks: []Block{{
			DayOfWeek: 4, StartLocal: "09:00", EndLocal: "17:00", Timezone: "UTC", IsActive: true,
		}},
		Overrides: []Override{override},
	}
	slots, err := GenerateSlots(schedule, start, start.AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("generate slots: %v", err)
	}
	if len(slots) != 0 {
		t.Fatalf("blocking DATE override was ignored: %+v", slots)
	}
}

func TestTenantIDFromContext(t *testing.T) {
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{TenantID: "tenant-a"})
	if got := tenantIDFromContext(ctx); got != "tenant-a" {
		t.Fatalf("tenant id=%q", got)
	}
	if got := tenantIDFromContext(context.Background()); got != "" {
		t.Fatalf("empty context tenant id=%q", got)
	}
}

func TestMapStoreError(t *testing.T) {
	if got := mapStoreError(ErrProviderNotFound); !errors.Is(got, ErrProviderNotFound) {
		t.Fatalf("mapped known error=%v", got)
	}
	if got := mapStoreError(errors.New("db down")); !errors.Is(got, ErrStoreUnavailable) {
		t.Fatalf("mapped unknown error=%v", got)
	}
	// A tenant holding UUID and TEXT provider keys in one schema is the one
	// shape the cast-free statements cannot serve. PostgreSQL reports it as
	// undefined_function / invalid_text_representation; both must keep the
	// endpoint contract (ErrStoreUnavailable) while naming the cause.
	for _, code := range []string{"42883", "22P02"} {
		got := mapStoreError(&pgconn.PgError{Code: code, Message: "operator does not exist: uuid = text"})
		if !errors.Is(got, ErrStoreUnavailable) {
			t.Errorf("%s error lost ErrStoreUnavailable: %v", code, got)
		}
		if !errors.Is(got, ErrProviderKeyTypeUnconverged) {
			t.Errorf("%s error was not classified as an unconverged tenant: %v", code, got)
		}
	}
	unrelated := mapStoreError(&pgconn.PgError{Code: "57014", Message: "canceling statement due to statement timeout"})
	if errors.Is(unrelated, ErrProviderKeyTypeUnconverged) {
		t.Errorf("statement timeout was misclassified: %v", unrelated)
	}
	// Wrapped driver errors must still classify.
	wrapped := mapStoreError(fmt.Errorf("read schedule: %w", &pgconn.PgError{Code: "42883", Message: "operator does not exist"}))
	if !errors.Is(wrapped, ErrProviderKeyTypeUnconverged) {
		t.Errorf("wrapped driver error was not classified: %v", wrapped)
	}
}

func TestParseEntityKeyRequiresCanonicalUUID(t *testing.T) {
	parsed, err := ParseEntityKey(testProviderKey)
	if err != nil || parsed.String() != testProviderKey {
		t.Fatalf("canonical key parsed=%v err=%v", parsed, err)
	}
	// Every spelling uuid.Parse tolerates but the canonical contract must
	// refuse: PostgreSQL accepts them, and accepting one here would return a
	// canonical value that no longer equals the requested identifier.
	for _, spelling := range []string{
		strings.ToUpper(testProviderKey),
		"{" + testProviderKey + "}",
		"urn:uuid:" + testProviderKey,
		strings.ReplaceAll(testProviderKey, "-", ""),
		testProviderKey + "\n",
		"P1",
		"",
		"1111111a-1111-4111-8111-11111111111", // one char short
	} {
		if got, err := ParseEntityKey(spelling); err == nil {
			t.Errorf("ParseEntityKey(%q) accepted as %s", spelling, got)
		}
	}
	if _, err := ParseEntityKey(testProviderKey + strings.Repeat("0", maxOpaqueIDLen)); err == nil {
		t.Error("ParseEntityKey accepted an over-length identifier")
	}
}
