package main

// Hermetic + venue-gated tests for the root-level `admin transit-backfill`
// verb (TKT-316s).
//
// Hermetic legs (run everywhere): the help-surface pin, the invalid-slug
// usage refusal, and a direct ProbeMarketKEK fake-client pin (zero writes,
// byte-exact key name). The handler is driven in-process through the two
// package-level constructor seams (openBackfillDB / newTransitBackfillTransitClient)
// and the transitBackfillExit seam; no database, no Transit venue, no network.
//
// Venue legs (pgtest :15432 only; skip loudly when the DSN is absent or the
// venue is unreachable — never claim they ran): the --slug-missing refusal,
// the zero-write dry-run pin, the live summary-line pin, and the
// abort-on-ledger-failure pin. They run against a scratch database derived
// from the sanctioned base DSN via testvenue.MustDropAndRecreate (drop-at-
// start; the name is a pure function of this suite's package identifier) —
// never the durable 5432 cluster, never a database of our own making. The
// abort leg uses a second scratch without the 000056 ledger table.

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/google/uuid"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"

	"github.com/csprng/core/internal/backfill"
	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------------
// Fakes and the in-process exit seam
// ---------------------------------------------------------------------------

// fakeMarketKEKClient implements backfill.MarketKEKClient — a fakeLogical-class
// double for the sweep's Transit seam. It records the byte-exact key name the
// probe is asked for and never writes anything unless explicitly told to.
type fakeMarketKEKClient struct {
	present   bool
	probeErr  error
	ensureErr error

	keyServe string
	calls    int
	ensured  []string
}

func (f *fakeMarketKEKClient) KeyPresent(_ string, key string) (bool, error) {
	f.calls++
	f.keyServe = key
	if f.probeErr != nil {
		return false, f.probeErr
	}
	return f.present, nil
}

func (f *fakeMarketKEKClient) EnsurePerPurposeKeys(slug string) error {
	f.ensured = append(f.ensured, slug)
	if f.ensureErr != nil {
		return f.ensureErr
	}
	return nil
}

// exitSentinel is the value transitBackfillExit panics with in tests so the
// handler's terminal exit-code paths can be recovered and asserted.
type exitSentinel struct{ code int }

// runTransitBackfillInProcess executes the verb through the constructor seams
// and captures (exit code, stdout, stderr). The constructor seams must be
// stubbed by the caller before this runs; unstubbed paths fail loudly via the
// exit code assertion the caller makes.
func runTransitBackfillInProcess(t *testing.T, args ...string) (int, string, string) {
	t.Helper()

	origExit := transitBackfillExit
	t.Cleanup(func() { transitBackfillExit = origExit })
	transitBackfillExit = func(code int) { panic(exitSentinel{code}) }

	oldStdout, oldStderr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe stdout: %v", err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe stderr: %v", err)
	}
	os.Stdout, os.Stderr = wOut, wErr
	defer func() { os.Stdout, os.Stderr = oldStdout, oldStderr }()

	cmd := newTransitBackfillCmd()
	cmd.SetArgs(args)
	code := -1
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if es, ok := rec.(exitSentinel); ok {
					code = es.code
					return
				}
				panic(rec)
			}
		}()
		_ = cmd.Execute() // Run always terminates via transitBackfillExit; never returns normally
	}()

	_ = wOut.Close()
	_ = wErr.Close()
	os.Stdout, os.Stderr = oldStdout, oldStderr
	out, _ := io.ReadAll(rOut)
	errOut, _ := io.ReadAll(rErr)
	_ = rOut.Close()
	_ = rErr.Close()
	return code, string(out), string(errOut)
}

// stubTransitSeams rebinds the two constructor seams for one test. The DB stub
// opens a fresh handle on every call (the handler closes the handle it
// receives); client stub always serves the given fake.
func stubTransitSeams(t *testing.T, dsn string, client backfill.MarketKEKClient) {
	t.Helper()
	origDB, origClient := openBackfillDB, newTransitBackfillTransitClient
	t.Cleanup(func() { openBackfillDB, newTransitBackfillTransitClient = origDB, origClient })
	openBackfillDB = func(ctx context.Context, _ string) (*bun.DB, error) {
		return openVenueBun(dsn)
	}
	newTransitBackfillTransitClient = func() (backfill.MarketKEKClient, error) {
		return client, nil
	}
}

func openVenueBun(dsn string) (*bun.DB, error) {
	sqldb, err := sql.Open("pgx", withExecQueryMode(dsn))
	if err != nil {
		return nil, fmt.Errorf("open scratch: %w", err)
	}
	return bun.NewDB(sqldb, pgdialect.New()), nil
}

func withExecQueryMode(dsn string) string {
	if strings.Contains(dsn, "?") {
		return dsn + "&default_query_exec_mode=exec"
	}
	return dsn + "?default_query_exec_mode=exec"
}

// ---------------------------------------------------------------------------
// Hermetic help-surface pin
// ---------------------------------------------------------------------------

// TestTransitBackfillHelpSurface pins the AC1 surface: transit-backfill is
// registered at the ROOT of the admin tree and its flag set is exactly
// {--dry-run, --slug} — nothing else.
func TestTransitBackfillHelpSurface(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"transit-backfill"})
	require.NoError(t, err)
	require.NotNil(t, cmd, "transit-backfill must be registered at the root of the admin tree")
	require.Equal(t, "transit-backfill", cmd.Name())

	// Registered at root: its parent is the admin root, not tenant/b1/db/key.
	require.Same(t, root, cmd.Parent(), "transit-backfill must hang off the root, not a subtree")

	got := map[string]bool{}
	cmd.Flags().VisitAll(func(f *pflag.Flag) { got[f.Name] = true })
	require.Equal(t, map[string]bool{"dry-run": true, "slug": true}, got,
		"transit-backfill must carry exactly the --dry-run and --slug flags")

	var helpBuf strings.Builder
	cmd.SetOut(&helpBuf)
	cmd.SetErr(&helpBuf)
	require.NoError(t, cmd.Help())
	help := helpBuf.String()
	for _, want := range []string{"--dry-run", "--slug"} {
		require.Contains(t, help, want, "help must list %s", want)
	}
	require.Contains(t, cmd.Long, "Three forms, nothing else:")
	require.Contains(t, cmd.Long, "  admin transit-backfill --dry-run\n")
	require.Contains(t, cmd.Long, "  admin transit-backfill --slug=acme\n")
	require.True(t, strings.HasSuffix(cmd.Long, "  admin transit-backfill"),
		"Long must enumerate the bare form (it ends the Examples block)")
	require.Equal(t, false, mustLookupBool(t, cmd, "dry-run"), "--dry-run must default to false")
	require.Equal(t, "", mustLookupString(t, cmd, "slug"), "--slug must default to empty (the bare form)")
}

func mustLookupBool(t *testing.T, cmd *cobra.Command, name string) bool {
	t.Helper()
	f := cmd.Flags().Lookup(name)
	require.NotNil(t, f, "flag --%s must exist", name)
	v, err := cmd.Flags().GetBool(name)
	require.NoError(t, err)
	return v
}

func mustLookupString(t *testing.T, cmd *cobra.Command, name string) string {
	t.Helper()
	f := cmd.Flags().Lookup(name)
	require.NotNil(t, f, "flag --%s must exist", name)
	v, err := cmd.Flags().GetString(name)
	require.NoError(t, err)
	return v
}

// ---------------------------------------------------------------------------
// Hermetic refusal pins
// ---------------------------------------------------------------------------

// TestTransitBackfillRefusesInvalidSlug pins the hermetic usage refusal: a
// --slug that fails the SchemaName shape check exits 2 before any database or
// Transit I/O — the constructor seams must never be touched.
func TestTransitBackfillRefusesInvalidSlug(t *testing.T) {
	dbOpened := false
	clientBuilt := false
	origDB, origClient := openBackfillDB, newTransitBackfillTransitClient
	t.Cleanup(func() { openBackfillDB, newTransitBackfillTransitClient = origDB, origClient })
	openBackfillDB = func(context.Context, string) (*bun.DB, error) {
		dbOpened = true
		return nil, fmt.Errorf("transit-backfill: database opened for an invalid slug — the refusal must fire before I/O")
	}
	newTransitBackfillTransitClient = func() (backfill.MarketKEKClient, error) {
		clientBuilt = true
		return nil, fmt.Errorf("transit-backfill: transit client built for an invalid slug — the refusal must fire before I/O")
	}

	code, out, errOut := runTransitBackfillInProcess(t, "--slug", "BAD SLUG!!")
	require.Equal(t, 2, code, "invalid --slug must exit 2")
	require.Contains(t, errOut, "invalid slug")
	require.Empty(t, out, "no per-tenant line may print for an invalid slug")
	require.False(t, dbOpened, "the database must not be opened for an invalid slug")
	require.False(t, clientBuilt, "the Transit client must not be built for an invalid slug")
}

// TestTransitBackfillDBUnavailableExits1 pins the exit-1 runtime
// failure mode: when the database handle cannot be opened, the verb
// prints the mask-safe line and exits 1, stdout carries no per-tenant
// line, and the Transit client seam is never built.
func TestTransitBackfillDBUnavailableExits1(t *testing.T) {
	clientBuilt := false
	origDB, origClient := openBackfillDB, newTransitBackfillTransitClient
	t.Cleanup(func() { openBackfillDB, newTransitBackfillTransitClient = origDB, origClient })
	openBackfillDB = func(context.Context, string) (*bun.DB, error) {
		return nil, fmt.Errorf("dial refused (redacted)")
	}
	newTransitBackfillTransitClient = func() (backfill.MarketKEKClient, error) {
		clientBuilt = true
		return nil, fmt.Errorf("transit client built after a database refusal — the exit-1 path must fire first")
	}

	code, out, errOut := runTransitBackfillInProcess(t, "--dry-run")
	require.Equal(t, 1, code, "a database-open failure must exit 1")
	require.Contains(t, errOut, "database unavailable")
	require.Empty(t, out, "no per-tenant line may print when the database is unavailable")
	require.False(t, clientBuilt, "the Transit client must not be built when the database open fails")
}

// TestTransitBackfillTransitClientUnavailableExits1 pins the exit-1
// runtime failure mode: when the Transit client cannot be constructed,
// the verb prints the mask-safe line and exits 1, stdout carries no
// per-tenant line, and no construction error text (which can carry the
// address) reaches the operator. sql.Open never dials, so the
// database handle is real but unconnected — the client refusal fires
// before any tenant enumeration runs.
func TestTransitBackfillTransitClientUnavailableExits1(t *testing.T) {
	sqldb, err := sql.Open("pgx", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })

	origDB, origClient := openBackfillDB, newTransitBackfillTransitClient
	t.Cleanup(func() { openBackfillDB, newTransitBackfillTransitClient = origDB, origClient })
	openBackfillDB = func(context.Context, string) (*bun.DB, error) {
		return db, nil
	}
	newTransitBackfillTransitClient = func() (backfill.MarketKEKClient, error) {
		return nil, fmt.Errorf("openbao dial refused for https://bao.internal:8200 (redacted)")
	}

	code, out, errOut := runTransitBackfillInProcess(t, "--dry-run")
	require.Equal(t, 1, code, "a transit-client construction failure must exit 1")
	require.Contains(t, errOut, "transit client unavailable")
	require.Empty(t, out, "no per-tenant line may print when the transit client is unavailable")
	require.NotContains(t, errOut, "bao.internal", "no construction error text (it can carry the address) may reach the operator")
	require.NotContains(t, errOut, "8200", "the transit address must not reach the operator")
}

// ---------------------------------------------------------------------------
// Direct ProbeMarketKEK fake-client pin
// ---------------------------------------------------------------------------

// TestProbeMarketKEKFakeClient pins the dry-run probe primitive itself: zero
// Transit writes, byte-exact key name (<slug>-market), and the present /
// absent / error mapping.
func TestProbeMarketKEKFakeClient(t *testing.T) {
	const slug = "transit-backfill-scratch"
	wantKey := slug + "-market"

	for _, tc := range []struct {
		name        string
		fake        *fakeMarketKEKClient
		wantPresent bool
		wantErr     bool
	}{
		{name: "key present -> true, zero writes", fake: &fakeMarketKEKClient{present: true}, wantPresent: true},
		{name: "key absent -> false, zero writes", fake: &fakeMarketKEKClient{present: false}, wantPresent: false},
		{name: "probe error -> error, zero writes", fake: &fakeMarketKEKClient{probeErr: fmt.Errorf("transit unreachable")}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			present, err := backfill.ProbeMarketKEK(context.Background(), slug, tc.fake)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.wantPresent, present)
			require.Equal(t, 1, tc.fake.calls, "the probe must ask exactly one question")
			require.Equal(t, wantKey, tc.fake.keyServe, "the probe must read the byte-exact <slug>-market key name")
			require.Empty(t, tc.fake.ensured, "the probe must never ensure/create a key")
		})
	}

	// ctx-done arm: a cancelled context refuses before any dial; the
	// fake must see zero calls.
	t.Run("context done -> error before dial, zero calls", func(t *testing.T) {
		fake := &fakeMarketKEKClient{present: true}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		present, err := backfill.ProbeMarketKEK(ctx, slug, fake)
		require.Error(t, err)
		require.Contains(t, err.Error(), "context done")
		require.False(t, present)
		require.Zero(t, fake.calls, "a done context must refuse before the probe dials")
		require.Empty(t, fake.ensured, "the probe must never ensure/create a key")
	})

	// nil-client arm: a nil Transit seam refuses before any dial; no
	// call can be made, so the fake-free assertion is the error itself.
	t.Run("nil client -> error before dial", func(t *testing.T) {
		present, err := backfill.ProbeMarketKEK(context.Background(), slug, nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "requires a Transit client")
		require.False(t, present)
	})
}

// ---------------------------------------------------------------------------
// Venue-gated legs (pgtest :15432 only)
// ---------------------------------------------------------------------------

// venueScratchDSN resolves the sanctioned venue base DSN, refuses any port
// other than 15432, probes reachability, and drops+recreates this suite's
// scratch database. Skips loudly when the venue is absent — never claims a
// leg ran that did not.
func venueScratchDSN(t *testing.T, pkg string) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("CSPRNG_RLS_TEST_DATABASE_URL not set — the transit-backfill venue legs are NOT RUN (reported as such, never claimed green)")
		return "", false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN is not a parseable postgres URL")
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on 15432 (never 5432)", parsed.Port())
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%s) — the transit-backfill venue legs are NOT RUN; probe port 15432 before concluding the venue is down", redactVenueDSN(parsed))
		return "", false
	}
	return testvenue.MustDropAndRecreate(t, base, pkg), true
}

func redactVenueDSN(u *url.URL) string {
	u2 := *u
	if u2.User != nil {
		u2.User = url.User(u2.User.Username())
	}
	return u2.String()
}

const scratchSlug = "transit-backfill-scratch"

// scaffoldTenantsDDL is the minimal public.tenants mirror the sweep's
// slug→tenant_id enumeration scans through bun. It carries every column the
// Tenant model maps (bun selects the full mapped column list); the values the
// seed row inserts keep every plain (non-pointer) string column non-NULL.
const scaffoldTenantsDDL = `
CREATE TABLE public.tenants (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subdomain      text NOT NULL UNIQUE,
    slug           text NOT NULL UNIQUE,
    name           text NOT NULL,
    schema_name    text NOT NULL,
    status         text NOT NULL DEFAULT 'active',
    plan           text NOT NULL DEFAULT 'starter',
    subscription_id     text,
    subscription_status text,
    payment_method_id   text UNIQUE,
    industry         text NOT NULL,
    industry_source  text,
    requirement_list text,
    timezone         text,
    currency         text,
    website          text,
    admin_email      text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz
);
`

const seedTenantSQL = `
INSERT INTO public.tenants
    (subdomain, slug, name, schema_name, status, plan, industry,
     industry_source, requirement_list, timezone, currency, website, admin_email)
VALUES
    ('transit-backfill-scratch', 'transit-backfill-scratch', 'scratch',
     'tenant_transit-backfill-scratch', 'active', 'starter', 'software',
     'scratch', '[]', 'UTC', 'USD', 'https://scratch.example', 'admin@scratch.example')
RETURNING id
`

func execContext(t *testing.T, db *sql.DB, query string, args ...any) sql.Result {
	t.Helper()
	res, err := db.ExecContext(context.Background(), query, args...)
	if err != nil {
		t.Fatalf("exec scaffold: %v", err)
	}
	return res
}

func countVerdicts(t *testing.T, dsn string) int {
	t.Helper()
	db, err := openVenueBun(dsn)
	if err != nil {
		t.Fatalf("open verification handle: %v", err)
	}
	defer func() { _ = db.Close() }()
	n := -1
	err = db.RunInTx(context.Background(), nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewRaw(`SELECT set_config('app.current_tenant', '00000000-0000-0000-0000-000000000000', true), set_config('app.is_b1_admin', 'true', true)`).Exec(ctx); err != nil {
			return err
		}
		return tx.NewRaw(`SELECT count(*) FROM public.market_transit_verdicts`).Scan(ctx, &n)
	})
	if err != nil {
		t.Fatalf("count verdict rows (as B1): %v", err)
	}
	return n
}

func readVerdictStatus(t *testing.T, dsn string, tid uuid.UUID) string {
	t.Helper()
	db, err := openVenueBun(dsn)
	if err != nil {
		t.Fatalf("open verification handle: %v", err)
	}
	defer func() { _ = db.Close() }()
	status := ""
	err = db.RunInTx(context.Background(), nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewRaw(`SELECT set_config('app.current_tenant', '00000000-0000-0000-0000-000000000000', true), set_config('app.is_b1_admin', 'true', true)`).Exec(ctx); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx,
			`SELECT status FROM public.market_transit_verdicts WHERE tenant_id = ?`, tid).
			Scan(&status)
	})
	if err != nil {
		t.Fatalf("read verdict row (as B1): %v", err)
	}
	return status
}

// TestTransitBackfillVenueLegs runs the venue-gated legs against one
// drop-at-start scratch database carrying the 000056 ledger table.
func TestTransitBackfillVenueLegs(t *testing.T) {
	scratchDSN, ok := venueScratchDSN(t, "admin_transit_backfill")
	if !ok {
		return
	}
	ctx := context.Background()

	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	upBytes, err := os.ReadFile("../../migrations/000056_public_market_transit_verdicts.up.sql")
	if err != nil {
		t.Fatalf("read 000056 up migration: %v", err)
	}
	downBytes, err := os.ReadFile("../../migrations/000056_public_market_transit_verdicts.down.sql")
	if err != nil {
		t.Fatalf("read 000056 down migration: %v", err)
	}
	execContext(t, sqlDB, scaffoldTenantsDDL)
	execContext(t, sqlDB, string(upBytes))
	defer func() {
		if _, err := sqlDB.ExecContext(context.Background(), string(downBytes)); err != nil {
			t.Errorf("apply 000056 down migration: %v", err)
		}
		_, _ = sqlDB.ExecContext(context.Background(), `DROP TABLE IF EXISTS public.tenants`)
	}()

	var tid uuid.UUID
	if err := sqlDB.QueryRowContext(ctx, seedTenantSQL).Scan(&tid); err != nil {
		t.Fatalf("seed scratch tenant row: %v", err)
	}

	// (a) --slug naming a missing tenant: exit 2 (usage class), before any
	// Transit call.
	t.Run("missing tenant exits 2", func(t *testing.T) {
		fake := &fakeMarketKEKClient{present: true}
		stubTransitSeams(t, scratchDSN, fake)
		code, out, errOut := runTransitBackfillInProcess(t, "--slug", "no-such-tenant")
		require.Equal(t, 2, code, "a --slug naming no public.tenants row must exit 2")
		require.Contains(t, errOut, "not found")
		require.Empty(t, out)
		require.Zero(t, fake.calls, "the Transit probe must not run for a missing tenant")
	})

	// (b) dry-run: exits 0, prints the expected verdict, makes zero Transit
	// writes and zero ledger writes.
	t.Run("dry-run zero-write pin", func(t *testing.T) {
		fake := &fakeMarketKEKClient{present: true}
		stubTransitSeams(t, scratchDSN, fake)
		code, out, _ := runTransitBackfillInProcess(t, "--dry-run", "--slug", scratchSlug)
		require.Equal(t, 0, code, "a dry-run with no refusals must exit 0 (stdout: %s)", out)
		require.Contains(t, out, "tenant="+scratchSlug+" expected=provisioned\n")
		require.NotContains(t, out, "tenants_checked=", "dry-run must not print the live summary line")
		require.Empty(t, fake.ensured, "dry-run must make zero Transit writes")
		require.Equal(t, 1, fake.calls, "dry-run probes exactly once per tenant")
		require.Equal(t, scratchSlug+"-market", fake.keyServe, "the dry-run probe must read the byte-exact <slug>-market key name")
		require.Equal(t, 0, countVerdicts(t, scratchDSN), "dry-run must make zero ledger writes")
	})

	// (c) live: prints one per-tenant line and the exact summary line;
	// persists the verdict.
	t.Run("live summary-line pin", func(t *testing.T) {
		fake := &fakeMarketKEKClient{present: true}
		stubTransitSeams(t, scratchDSN, fake)
		code, out, _ := runTransitBackfillInProcess(t, "--slug", scratchSlug)
		require.Equal(t, 0, code, "a live sweep with no refusals must exit 0 (stdout: %s)", out)
		require.Contains(t, out, "tenant="+scratchSlug+" result=provisioned\n")
		require.Contains(t, out, "tenants_checked=1 provisioned=1 backfilled=0 refused=0\n",
			"live mode must print the exact summary line")
		require.Equal(t, "provisioned", readVerdictStatus(t, scratchDSN, tid),
			"the live sweep must persist the provisioned verdict")
	})

	// (d) unflagged enumeration: a bare `--dry-run` with NO --slug
	// enumerates exactly the status='active' rows in public.tenants
	// (ordered by slug) — the active row is probed and printed, the
	// non-active row is absent, exit 0. Runs against a dedicated
	// drop-at-start scratch whose two-row fixture is exact.
	t.Run("unflagged enumeration pins the active filter", func(t *testing.T) {
		enumDSN, ok := venueScratchDSN(t, "admin_transit_backfill_unflagged")
		if !ok {
			return
		}
		enumDB, err := sql.Open("pgx", enumDSN)
		if err != nil {
			t.Fatalf("open unflagged-enumeration scratch: %v", err)
		}
		defer func() { _ = enumDB.Close() }()
		execContext(t, enumDB, scaffoldTenantsDDL)
		defer func() {
			_, _ = enumDB.ExecContext(context.Background(), `DROP TABLE IF EXISTS public.tenants`)
		}()
		const activeSlug = "transit-backfill-enum-active"
		const inactiveSlug = "transit-backfill-enum-inactive"
		execContext(t, enumDB, `
INSERT INTO public.tenants
    (subdomain, slug, name, schema_name, status, plan, industry,
     industry_source, requirement_list, timezone, currency, website, admin_email)
VALUES
    ($1, $1, 'enum-active', $2, 'active', 'starter', 'software',
     'scratch', '[]', 'UTC', 'USD', 'https://enum-active.example', 'admin@enum-active.example'),
    ($3, $3, 'enum-inactive', $4, 'suspended', 'starter', 'software',
     'scratch', '[]', 'UTC', 'USD', 'https://enum-inactive.example', 'admin@enum-inactive.example')
`, activeSlug, "tenant_transit-backfill-enum-active", inactiveSlug, "tenant_transit-backfill-enum-inactive")

		fake := &fakeMarketKEKClient{present: true}
		stubTransitSeams(t, enumDSN, fake)
		code, out, _ := runTransitBackfillInProcess(t, "--dry-run")
		require.Equal(t, 0, code, "a bare dry-run with no refusals must exit 0 (stdout: %s)", out)
		require.Equal(t, "tenant="+activeSlug+" expected=provisioned\n", out,
			"exactly one tenant line may print — only the status='active' row enumerates, in slug order")
		require.NotContains(t, out, inactiveSlug, "the non-active row must not enumerate")
		require.Zero(t, len(fake.ensured), "dry-run must make zero Transit writes")
		require.Equal(t, 1, fake.calls, "dry-run probes exactly once per enumerated tenant")
	})
}

// TestTransitBackfillAbortOnLedgerFailure pins the abort contract: when the
// ledger write fails, the sweep stops at the offending tenant, prints no
// summary line, and exits 1. Runs against a second drop-at-start scratch
// whose public.tenants exists but whose 000056 ledger table does not.
func TestTransitBackfillAbortOnLedgerFailure(t *testing.T) {
	scratchDSN, ok := venueScratchDSN(t, "admin_transit_backfill_noledger")
	if !ok {
		return
	}
	ctx := context.Background()

	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()
	execContext(t, sqlDB, scaffoldTenantsDDL)
	defer func() { _, _ = sqlDB.ExecContext(context.Background(), `DROP TABLE IF EXISTS public.tenants`) }()
	var tid uuid.UUID
	if err := sqlDB.QueryRowContext(ctx, seedTenantSQL).Scan(&tid); err != nil {
		t.Fatalf("seed scratch tenant row: %v", err)
	}
	_ = tid

	fake := &fakeMarketKEKClient{present: true}
	stubTransitSeams(t, scratchDSN, fake)
	code, out, errOut := runTransitBackfillInProcess(t, "--slug", scratchSlug)
	require.Equal(t, 1, code, "a ledger write failure must exit 1")
	require.Contains(t, errOut, "ledger write failed for tenant="+scratchSlug,
		"the abort must name the offending tenant with the closed class token only")
	require.NotContains(t, out, "tenants_checked=", "the summary line must not print after an abort")
	require.NotContains(t, errOut, "relation", "no raw database error text may reach the operator")
}
