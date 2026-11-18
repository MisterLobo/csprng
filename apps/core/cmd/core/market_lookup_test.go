package main

// Venue + hermetic tests for the production wrapped-key lookup
// (TKT-316y, R3/AC2). Venue legs ride CSPRNG_RLS_TEST_DATABASE_URL
// (:15432 only) with the drop-at-start scratch discipline; without the
// env var they SKIP loudly — never a silent green, never a fallback to
// the durable cluster. Hermetic legs always run.
import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/mint"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/testvenue"
)

const lookupVenuePackage = "mint_lookup" // derives csprngtest_mint_lookup

// lookupVenueDSN reads the venue DSN from the environment. It refuses
// any port other than 15432 and skips loudly when the venue is
// unreachable or the env var is unset — never a silent green, never
// the durable cluster.
func lookupVenueDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("SKIP: CSPRNG_RLS_TEST_DATABASE_URL unset — the lookup venue legs skip loudly (never the durable cluster, never 5432)")
		return "", false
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
	pingCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(pingCtx); err != nil {
		t.Skipf("SKIP: pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", err)
		return "", false
	}
	return base, true
}

// lookupSecretMatcher fails any captured slog record that matches it —
// the fail-closed direction: kid/ct/plaintext bytes never appear in
// any record this lookup emits.
var lookupSecretMatcher = regexp.MustCompile(`(?i)(kek/market/v[0-9]|wrap_kid|vault:v1:|ct-|ciphertext|plaintext|restricted-key|rk_test)`)

// withSlogCapture swaps the default slog handler for a capturing one
// for the duration of fn, then restores it and asserts no captured
// record matches lookupSecretMatcher. The lookup is expected to log
// nothing at all; any match fails the test.
func withSlogCapture(t *testing.T, fn func()) {
	t.Helper()
	var records []slog.Record
	handler := slog.Handler(&captureHandler{records: &records})
	prev := slog.Default()
	slog.SetDefault(slog.New(handler))
	defer slog.SetDefault(prev)
	fn()
	for _, r := range records {
		line := r.Message + " " + renderAttrs(r)
		if lookupSecretMatcher.MatchString(line) {
			t.Errorf("captured slog record matches the secret matcher: %q", line)
		}
	}
}

func renderAttrs(r slog.Record) string {
	var sb strings.Builder
	r.Attrs(func(a slog.Attr) bool {
		sb.WriteString(a.Key)
		sb.WriteString("=")
		sb.WriteString(fmt.Sprint(a.Value))
		sb.WriteString(" ")
		return true
	})
	return sb.String()
}

type captureHandler struct {
	records *[]slog.Record
}

func (h *captureHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	*h.records = append(*h.records, r.Clone())
	return nil
}
func (h *captureHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(_ string) slog.Handler      { return h }

// setupLookupSchema drops and recreates the mint_lookup scratch
// database, applies the REAL migration pair (000054 + 000055) that
// defines market_wrapped_api_key, materialises the per-tenant copy,
// and returns the scratch DSN. The venue is left empty of rows beyond
// what each test seeds into its own scratch database.
func setupLookupSchema(t *testing.T) (string, *sql.DB) {
	t.Helper()
	base, ok := lookupVenueDSN(t)
	if !ok {
		t.SkipNow()
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, lookupVenuePackage)

	// Leave the venue empty at test end: drop the scratch database.
	// Cleanups run LIFO, so registering the drop here (before the DDL
	// handle is opened below) makes it run AFTER the handle closes.
	t.Cleanup(func() {
		u, err := url.Parse(base)
		if err != nil {
			t.Logf("drop scratch venue: parse base DSN: %v", err)
			return
		}
		u.Path = "/postgres"
		admin, err := sql.Open("pgx", u.String())
		if err != nil {
			t.Logf("drop scratch venue: open maintenance handle: %v", err)
			return
		}
		defer func() { _ = admin.Close() }()
		if _, err := admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS csprngtest_mint_lookup`); err != nil {
			t.Errorf("drop scratch venue database csprngtest_mint_lookup: %v — the venue must be left empty", err)
		}
	})

	ddl, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	t.Cleanup(func() { _ = ddl.Close() })
	for _, name := range []string{
		"000001_init.up.sql",
		"000054_market_wrapped_api_key.up.sql",
		"000055_market_wrapped_api_key_drop_nonce.up.sql",
	} {
		body, err := os.ReadFile("../../migrations/" + name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := ddl.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
	}
	if _, err := ddl.ExecContext(ctx, `CREATE SCHEMA tenant_lookuptest`); err != nil {
		t.Fatalf("create lookup tenant schema: %v", err)
	}
	if _, err := ddl.ExecContext(ctx,
		`CREATE TABLE tenant_lookuptest.market_wrapped_api_key (LIKE tenant_template.market_wrapped_api_key INCLUDING ALL)`); err != nil {
		t.Fatalf("create tenant lookup table: %v", err)
	}
	scratchDSN += "&default_query_exec_mode=exec"
	return scratchDSN, ddl
}

func seedLookupRow(t *testing.T, ddl *sql.DB, tid uuid.UUID, wrapKID string, ct []byte) {
	t.Helper()
	if _, err := ddl.ExecContext(context.Background(),
		`INSERT INTO tenant_lookuptest.market_wrapped_api_key (tid, wrap_kid, ct, scope) VALUES ($1, $2, $3, 'tenant_market')`,
		tid, wrapKID, ct); err != nil {
		t.Fatalf("seed wrap cell: %v", err)
	}
}

func lookupBinding(tid uuid.UUID) mint.TenantBinding {
	return mint.TenantBinding{
		TenantID:   tid.String(),
		Slug:       "lookuptest",
		SchemaName: "tenant_lookuptest",
	}
}

func TestLookupSelectsMaxVersionAcrossRePastes(t *testing.T) {
	scratchDSN, ddl := setupLookupSchema(t)
	tid := uuid.New()
	v1CT := []byte("vault:v1:Y3QtdjEtYnl0ZXM=")
	v2CT := []byte("vault:v1:Y3QtdjItYnl0ZXM=")
	seedLookupRow(t, ddl, tid, fmt.Sprintf("tenant/%s/kek/market/v1", tid), v1CT)
	seedLookupRow(t, ddl, tid, fmt.Sprintf("tenant/%s/kek/market/v2", tid), v2CT)

	lookup := newMarketWrappedKeyLookup(scratchDSN)
	var ct []byte
	var version uint32
	var err error
	withSlogCapture(t, func() {
		ct, version, err = lookup(context.Background(), lookupBinding(tid))
	})
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if version != 2 {
		t.Errorf("version = %d, want 2 (the max wrap_kid version wins)", version)
	}
	if string(ct) != string(v2CT) {
		t.Errorf("ct = %q, want the v2 cell bytes", ct)
	}
}

func TestLookupRefusesZeroRows(t *testing.T) {
	scratchDSN, _ := setupLookupSchema(t)
	tid := uuid.New()
	lookup := newMarketWrappedKeyLookup(scratchDSN)
	var ct []byte
	var err error
	withSlogCapture(t, func() {
		ct, _, err = lookup(context.Background(), lookupBinding(tid))
	})
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if ct != nil {
		t.Errorf("ct = %q, want nil on the refusal path", ct)
	}
}

func TestLookupRefusesGrammarMismatch(t *testing.T) {
	scratchDSN, ddl := setupLookupSchema(t)
	tid := uuid.New()
	seedLookupRow(t, ddl, tid, fmt.Sprintf("tenant/%s/kek/market/v1", tid), []byte("vault:v1:Z29vZA=="))
	// A single out-of-grammar cell refuses the whole lookup — never
	// skip-and-compare.
	seedLookupRow(t, ddl, tid, fmt.Sprintf("tenant/%s/kek/market/v02", tid), []byte("vault:v1:YmFkPQ=="))

	lookup := newMarketWrappedKeyLookup(scratchDSN)
	var ct []byte
	var err error
	withSlogCapture(t, func() {
		ct, _, err = lookup(context.Background(), lookupBinding(tid))
	})
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if ct != nil {
		t.Errorf("ct = %q, want nil on the refusal path", ct)
	}
}

func TestLookupRefusesCrossTenantTID(t *testing.T) {
	scratchDSN, ddl := setupLookupSchema(t)
	tid := uuid.New()
	other := uuid.New()
	// The tid COLUMN is the binding's tid (it matches the WHERE), but
	// the wrap_kid's tid segment is a different tenant's id — refusal.
	seedLookupRow(t, ddl, tid, fmt.Sprintf("tenant/%s/kek/market/v1", other), []byte("vault:v1:Y3Jvc3M="))

	lookup := newMarketWrappedKeyLookup(scratchDSN)
	var ct []byte
	var err error
	withSlogCapture(t, func() {
		ct, _, err = lookup(context.Background(), lookupBinding(tid))
	})
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if ct != nil {
		t.Errorf("ct = %q, want nil on the refusal path", ct)
	}
}

func TestLookupRefusesEmptyCT(t *testing.T) {
	scratchDSN, ddl := setupLookupSchema(t)
	tid := uuid.New()
	seedLookupRow(t, ddl, tid, fmt.Sprintf("tenant/%s/kek/market/v1", tid), []byte{})

	lookup := newMarketWrappedKeyLookup(scratchDSN)
	var ct []byte
	var err error
	withSlogCapture(t, func() {
		ct, _, err = lookup(context.Background(), lookupBinding(tid))
	})
	if !errors.Is(err, payments.ErrMarketUnwrapRefused) {
		t.Errorf("err = %v, want errors.Is(payments.ErrMarketUnwrapRefused)", err)
	}
	if ct != nil {
		t.Errorf("ct = %q, want nil on the refusal path", ct)
	}
}

// TestLookupEmptyDSNRefusesAtFirstUse is the hermetic,
// always-on leg: an empty DSN yields a closure that refuses at its
// own first use (never a dial, never a panic), with nothing matching
// the secret matcher in any captured record.
func TestLookupRefusesNonCanonicalTenantID(t *testing.T) {
	lookup := newMarketWrappedKeyLookup("postgres://stub:stub@localhost:15433/stub-market-test?sslmode=disable")
	var ct []byte
	var version uint32
	var err error
	withSlogCapture(t, func() {
		ct, version, err = lookup(context.Background(), mint.TenantBinding{
			TenantID:   "not-a-uuid",
			Slug:       "lookuptest",
			SchemaName: "tenant_lookuptest",
		})
	})
	if err == nil {
		t.Fatal("non-canonical binding tenant id must refuse before any dial")
	}
	if ct != nil || version != 0 {
		t.Errorf("ct = %q, version = %d, want nil/0 on the refusal path", ct, version)
	}
}

func TestLookupRefusesUnparseableDSN(t *testing.T) {
	lookup := newMarketWrappedKeyLookup("::not-a-dsn::")
	var ct []byte
	var version uint32
	var err error
	withSlogCapture(t, func() {
		ct, version, err = lookup(context.Background(), mint.TenantBinding{
			TenantID:   uuid.NewString(),
			Slug:       "lookuptest",
			SchemaName: "tenant_lookuptest",
		})
	})
	if err == nil {
		t.Fatal("unparseable DSN must refuse at the tenant-handle construction")
	}
	if ct != nil || version != 0 {
		t.Errorf("ct = %q, version = %d, want nil/0 on the refusal path", ct, version)
	}
}

func TestLookupEmptyDSNRefusesAtFirstUse(t *testing.T) {
	lookup := newMarketWrappedKeyLookup("")
	var ct []byte
	var version uint32
	var err error
	withSlogCapture(t, func() {
		ct, version, err = lookup(context.Background(), mint.TenantBinding{
			TenantID:   uuid.NewString(),
			Slug:       "lookuptest",
			SchemaName: "tenant_lookuptest",
		})
	})
	if err == nil {
		t.Fatal("empty DSN must refuse at the lookup's own first use")
	}
	if ct != nil || version != 0 {
		t.Errorf("ct = %q, version = %d, want nil/0 on the refusal path", ct, version)
	}
}
