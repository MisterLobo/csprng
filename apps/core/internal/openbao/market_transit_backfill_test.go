package openbao_test

// TKT-316s — the Transit half of the existing-tenant backfill sweep
// and the venue rehearsal of the verdict ledger (000056 pair).
//
// Transit half (hermetic; runs everywhere): the sweep at
// internal/backfill/market_transit.go is driven through a
// fakeLogical-class fake (adapted from the kek_test.go /
// market_unwrap_test.go idiom) at a scratch slug. It asserts the
// byte-exact key names the two-arm probe reads (`<slug>-market` then
// `<slug>-market-pub`), the backfilled-vs-provisioned verdicts, the
// refused class on Transit error, and that the sweep never retries.
//
// Venue half (pgtest :15432 only; skips cleanly when the venue DSN
// env is absent or the port is closed): the 000056 migration pair is
// applied to a scratch database derived from the sanctioned base DSN
// (testvenue.MustDropAndRecreate; the scratch name is a pure function
// of this suite's package identifier — never a database of our own
// making on 5432). It exercises fresh insert / single-slot upsert /
// compare-and-skip (zero writes, frozen checked_at) / the
// backfilled→provisioned state transition / refused persistence with
// the closed transit_unreachable class token / duplicate-insert
// rejection (AC7), then leaves the venue clean (drop-at-start on the
// next run plus an explicit drop here).
//
// The 000056 venue rehearsal ran green at HEAD ad9a97c07 (re-verified at
// review, 7d597a6a1) on the pgtest :15432 venue; the venue was left clean
// (the rehearsal's down-migration teardown and scratch drop ran on the
// green execution). Decision-log rows recording the earlier CLOSED probe
// stand as written — no history rewrite — this header states what holds
// at HEAD. Never claim venue evidence that did not run.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/backfill"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
)

// marketKEKFake is a fakeLogical-class test double for the sweep's
// Transit seam (backfill.MarketKEKClient). It is NOT a Transit
// emulator; it exists so the sweep's probe/ensure dance can be pinned
// without a vault. It serves the two market arms independently:
// `present` is the AEAD arm (<slug>-market); `pubPresent` overrides
// the RSA arm (<slug>-market-pub; nil defaults to `present`). With
// `stateful` set, a successful EnsurePerPurposeKeys flips both arms to
// present, modeling Transit's post-ensure truth (used by the
// second-sweep-is-a-no-op leg).
type marketKEKFake struct {
	calls       []string
	present     bool  // what the AEAD-arm probe serves for <slug>-market
	pubPresent  *bool // RSA-arm override; nil ⇒ serve `present` for <slug>-market-pub
	stateful    bool
	keyServe    string // the last key the probe was asked for
	keysServed  []string
	probeErr    error // served for the AEAD-arm probe (the refused class)
	pubProbeErr error // served for the RSA-arm probe (the refused class)
	ensureErr   error // served by EnsurePerPurposeKeys when set (the refused class)
	ensured     []string
}

func (f *marketKEKFake) KeyPresent(slug, key string) (bool, error) {
	f.calls = append(f.calls, "PROBE "+slug+"/keys/"+key)
	f.keyServe = key
	f.keysServed = append(f.keysServed, key)
	if strings.HasSuffix(key, "-market-pub") {
		if f.pubProbeErr != nil {
			return false, f.pubProbeErr
		}
		if f.pubPresent != nil {
			return *f.pubPresent, nil
		}
		return f.present, nil
	}
	if f.probeErr != nil {
		return false, f.probeErr
	}
	return f.present, nil
}

func (f *marketKEKFake) EnsurePerPurposeKeys(slug string) error {
	f.calls = append(f.calls, "ENSURE "+slug)
	if f.ensureErr != nil {
		return f.ensureErr
	}
	f.ensured = append(f.ensured, slug)
	if f.stateful {
		f.present = true
		if f.pubPresent != nil {
			*f.pubPresent = true
		}
	}
	return nil
}

const sweepScratchSlug = "transit-backfill-scratch"

func TestEnsureMarketKEKProvisionedWhenKeyPresent(t *testing.T) {
	f := &marketKEKFake{present: true}
	pro, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err != nil {
		t.Fatalf("EnsureMarketKEK() error = %v, want nil", err)
	}
	if !pro {
		t.Error("EnsureMarketKEK() provisioned = false, want true (key present)")
	}
	if len(f.ensured) != 0 {
		t.Errorf("EnsureMarketKEK() made Transit write(s) %v on the provisioned path — want zero writes", f.ensured)
	}
	if f.keyServe != sweepScratchSlug+"-market-pub" {
		t.Errorf("probe key = %q, want byte-exact %q (the RSA arm probes second, in AllPurposes declaration order)", f.keyServe, sweepScratchSlug+"-market-pub")
	}
	if len(f.keysServed) != 2 || f.keysServed[0] != sweepScratchSlug+"-market" || f.keysServed[1] != sweepScratchSlug+"-market-pub" {
		t.Errorf("keysServed = %v, want [<slug>-market <slug>-market-pub] in AllPurposes declaration order", f.keysServed)
	}
	if len(f.calls) != 2 || f.calls[0] != "PROBE "+sweepScratchSlug+"/keys/"+sweepScratchSlug+"-market" || f.calls[1] != "PROBE "+sweepScratchSlug+"/keys/"+sweepScratchSlug+"-market-pub" {
		t.Errorf("calls = %v, want exactly two byte-checked probes (aead first, rsa-pub second)", f.calls)
	}
}

func TestEnsureMarketKEKBackfilledWhenKeyAbsent(t *testing.T) {
	f := &marketKEKFake{present: false}
	pro, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err != nil {
		t.Fatalf("EnsureMarketKEK() error = %v, want nil", err)
	}
	if pro {
		t.Error("EnsureMarketKEK() provisioned = true, want false (key created by the sweep)")
	}
	if len(f.ensured) != 1 || f.ensured[0] != sweepScratchSlug {
		t.Errorf("ensured = %v, want exactly one ensure for %q", f.ensured, sweepScratchSlug)
	}
	wantCalls := []string{"PROBE " + sweepScratchSlug + "/keys/" + sweepScratchSlug + "-market",
		"PROBE " + sweepScratchSlug + "/keys/" + sweepScratchSlug + "-market-pub",
		"ENSURE " + sweepScratchSlug}
	if len(f.calls) != len(wantCalls) {
		t.Fatalf("calls = %v, want %v", f.calls, wantCalls)
	}
	for i := range wantCalls {
		if f.calls[i] != wantCalls[i] {
			t.Fatalf("calls = %v, want %v", f.calls, wantCalls)
		}
	}
}

func TestEnsureMarketKEKBackfillsMissingPubArm(t *testing.T) {
	pub := false
	f := &marketKEKFake{present: true, pubPresent: &pub, stateful: true}
	pro, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err != nil {
		t.Fatalf("EnsureMarketKEK() error = %v, want nil", err)
	}
	if pro {
		t.Error("EnsureMarketKEK() provisioned = true with the RSA arm absent, want false (backfilled)")
	}
	if len(f.ensured) != 1 {
		t.Fatalf("ensured = %v, want exactly one ensure pass creating the missing RSA arm", f.ensured)
	}
	// The stateful fake models Transit after the ensure: both arms now
	// present. The repeat sweep must be a pure read — zero Transit writes.
	pro, err = backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err != nil {
		t.Fatalf("second EnsureMarketKEK() error = %v, want nil", err)
	}
	if !pro {
		t.Error("second EnsureMarketKEK() provisioned = false, want true (both arms present)")
	}
	if len(f.ensured) != 1 {
		t.Errorf("second unchanged sweep ensured = %v, want zero additional Transit writes", f.ensured)
	}
}

func TestEnsureMarketKEKBackfillsMissingAEADArm(t *testing.T) {
	pub := true
	f := &marketKEKFake{present: false, pubPresent: &pub, stateful: true}
	pro, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err != nil {
		t.Fatalf("EnsureMarketKEK() error = %v, want nil", err)
	}
	if pro {
		t.Error("EnsureMarketKEK() provisioned = true with the AEAD arm absent, want false (backfilled)")
	}
	if len(f.ensured) != 1 {
		t.Fatalf("ensured = %v, want exactly one ensure pass creating the missing AEAD arm", f.ensured)
	}
	pro, err = backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err != nil {
		t.Fatalf("second EnsureMarketKEK() error = %v, want nil", err)
	}
	if !pro {
		t.Error("second EnsureMarketKEK() provisioned = false, want true (both arms present)")
	}
	if len(f.ensured) != 1 {
		t.Errorf("second unchanged sweep ensured = %v, want zero additional Transit writes", f.ensured)
	}
}

func TestEnsureMarketKEKRefusedWhenProbeErrors(t *testing.T) {
	f := &marketKEKFake{probeErr: errors.New("transit unreachable")}
	pro, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err == nil {
		t.Fatal("EnsureMarketKEK() error = nil, want refused-class error on Transit probe failure")
	}
	if pro {
		t.Error("EnsureMarketKEK() provisioned = true on the refused path — want false")
	}
	if len(f.ensured) != 0 {
		t.Errorf("EnsureMarketKEK() ensure-called on the refused path (%v) — want no writes", f.ensured)
	}
	// The raw Transit error text is carried by the error chain (the verb
	// prints class-only tokens; the error chain is never printed raw).
	if !strings.Contains(err.Error(), "probe") {
		t.Errorf("error = %q, want it to scope the probe arm", err)
	}
}

func TestEnsureMarketKEKRefusedWhenPubProbeErrors(t *testing.T) {
	f := &marketKEKFake{present: true, pubProbeErr: errors.New("transit unreachable")}
	pro, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err == nil {
		t.Fatal("EnsureMarketKEK() error = nil, want refused-class error on RSA-arm probe failure")
	}
	if pro {
		t.Error("EnsureMarketKEK() provisioned = true on the refused path — want false")
	}
	if len(f.ensured) != 0 {
		t.Errorf("EnsureMarketKEK() ensure-called on the refused path (%v) — want no writes", f.ensured)
	}
	wantCalls := []string{"PROBE " + sweepScratchSlug + "/keys/" + sweepScratchSlug + "-market",
		"PROBE " + sweepScratchSlug + "/keys/" + sweepScratchSlug + "-market-pub"}
	if len(f.calls) != len(wantCalls) || f.calls[0] != wantCalls[0] || f.calls[1] != wantCalls[1] {
		t.Errorf("calls = %v, want [aead probe, rsa-pub probe] and nothing else", f.calls)
	}
	if !strings.Contains(err.Error(), "probe") {
		t.Errorf("error = %q, want it to scope the probe arm", err)
	}
}

func TestEnsureMarketKEKRefusedWhenEnsureErrors(t *testing.T) {
	f := &marketKEKFake{present: false, ensureErr: errors.New("transit unavailable")}
	pro, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, "transit-backfill")
	if err == nil {
		t.Fatal("EnsureMarketKEK() error = nil, want refused-class error on ensure failure")
	}
	if pro {
		t.Error("EnsureMarketKEK() provisioned = true on the refused path — want false")
	}
	if len(f.ensured) != 0 {
		t.Errorf("ensured = %v, want no recorded ensure (the ensure failed)", f.ensured)
	}
	if got := fmt.Sprint(f.calls); strings.Count(got, "ENSURE") != 1 {
		t.Errorf("calls = %v, want exactly one ensure attempt (no retry loop, no backoff)", f.calls)
	}
}

func TestEnsureMarketKEKRefusesEmptyCaller(t *testing.T) {
	f := &marketKEKFake{present: true}
	if _, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, f, ""); err == nil {
		t.Fatal("EnsureMarketKEK() with empty caller: want a fail-closed refusal, got nil")
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v, want zero calls on a refused caller", f.calls)
	}
}

func TestEnsureMarketKEKRefusesNilClient(t *testing.T) {
	if _, err := backfill.EnsureMarketKEK(context.Background(), sweepScratchSlug, nil, "transit-backfill"); err == nil {
		t.Fatal("EnsureMarketKEK() with nil client: want a fail-closed refusal, got nil")
	}
}

func TestEnsureMarketKEKRefusesInvalidSlug(t *testing.T) {
	f := &marketKEKFake{present: true}
	if _, err := backfill.EnsureMarketKEK(context.Background(), "Not A Slug", f, "transit-backfill"); err == nil {
		t.Fatal("EnsureMarketKEK() with invalid slug: want a fail-closed refusal, got nil")
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v, want zero calls on a refused slug", f.calls)
	}
}

func TestVerdictStatusByteExactClasses(t *testing.T) {
	_, _ = backfill.VerdictStatusForSweep(true, nil) // compile-pin
	for _, tc := range []struct {
		provisioned bool
		sweepErr    error
		want        string
	}{
		{true, nil, "provisioned"},
		{false, nil, "backfilled"},
		{true, errors.New("x"), "refused"},
		{false, errors.New("x"), "refused"},
	} {
		if got := backfill.VerdictStatus(tc.provisioned, tc.sweepErr); got != tc.want {
			t.Errorf("VerdictStatus(%v, %v) = %q, want %q", tc.provisioned, tc.sweepErr, got, tc.want)
		}
	}
	status, detail := backfill.VerdictStatusForSweep(false, errors.New("x"))
	if status != "refused" {
		t.Errorf("VerdictStatusForSweep status = %q, want refused", status)
	}
	if want := `{"class":"transit_unreachable"}`; string(detail) != want {
		t.Errorf("refused detail = %q, want byte-exact %q", string(detail), want)
	}
	for _, prov := range []bool{true, false} {
		if s, d := backfill.VerdictStatusForSweep(prov, nil); d != nil {
			t.Errorf("VerdictStatusForSweep(%v, nil) detail = %q, want NULL", prov, string(d))
		} else if s != "provisioned" && s != "backfilled" {
			t.Errorf("VerdictStatusForSweep(%v, nil) status = %q, want provisioned|backfilled", prov, s)
		}
	}
}

func TestUpsertTransitVerdictInputValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := backfill.UpsertTransitVerdict(ctx, nil, backfill.TransitVerdict{TenantID: uuid.New(), MountSlug: sweepScratchSlug, Status: "provisioned"}); err == nil {
		t.Error("nil db: want a fail-closed refusal, got nil")
	}
	if _, err := backfill.UpsertTransitVerdict(ctx, nil, backfill.TransitVerdict{TenantID: uuid.Nil, MountSlug: sweepScratchSlug, Status: "provisioned"}); err == nil {
		t.Error("nil tenant id: want a fail-closed refusal, got nil")
	}
	if _, err := backfill.UpsertTransitVerdict(ctx, nil, backfill.TransitVerdict{TenantID: uuid.New(), MountSlug: sweepScratchSlug, Status: "bogus"}); err == nil {
		t.Error("unknown status: want a fail-closed refusal, got nil")
	}
	if _, err := backfill.UpsertTransitVerdict(ctx, nil, backfill.TransitVerdict{TenantID: uuid.New(), MountSlug: sweepScratchSlug, Status: "provisioned", DetailJSONB: []byte(`{"class":"transit_unreachable"}`)}); err == nil {
		t.Error("non-refused verdict with non-nil detail: want a fail-closed refusal, got nil")
	}
	if _, err := backfill.UpsertTransitVerdict(ctx, nil, backfill.TransitVerdict{TenantID: uuid.New(), MountSlug: "Not A Slug", Status: "provisioned"}); err == nil {
		t.Error("invalid mount slug: want a fail-closed refusal, got nil")
	}
}

// ---------------------------------------------------------------------------
// Venue half — the ledger rehearsal on pgtest :15432. Skips cleanly when
// the venue is unreachable; the legs are reported NOT RUN in that case.
// ---------------------------------------------------------------------------

func ledgerVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		t.Skipf("CSPRNG_RLS_TEST_DATABASE_URL not set — the 000056 rehearsal legs are NOT RUN (venue closed at dispatch; they ride the close fold when the venue is reachable)")
		return "", false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN is not a parseable postgres URL")
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on 15432 (never 5432)", parsed.Port())
	}
	redact := func(u *url.URL) string {
		u2 := *u
		if u2.User != nil {
			u2.User = url.User(u2.User.Username())
		}
		return u2.String()
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%s) — the 000056 rehearsal legs are NOT RUN; probe port 15432 before concluding the venue is down", redact(parsed))
		return "", false
	}
	return base, true
}

func TestMarketTransitVerdictLedgerRehearsal(t *testing.T) {
	base, ok := ledgerVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, "openbao_transit_backfill")

	upBytes, err := os.ReadFile("../../migrations/000056_public_market_transit_verdicts.up.sql")
	if err != nil {
		t.Fatalf("read 000056 up migration: %v", err)
	}
	downBytes, err := os.ReadFile("../../migrations/000056_public_market_transit_verdicts.down.sql")
	if err != nil {
		t.Fatalf("read 000056 down migration: %v", err)
	}

	sqlDB, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	// The scratch database carries no schema — scaffold the two objects
	// the rehearsal needs: the verdicts table from the up.sql bytes (the
	// artifact under test), and a minimal public.tenants so the sweep's
	// slug→tenant_id resolution has a row (no FK exists on the verdicts
	// slot by contract; nothing else is created).
	scaffold := `
CREATE TABLE IF NOT EXISTS public.tenants (
    id     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug   text UNIQUE NOT NULL,
    status text NOT NULL DEFAULT 'active'
);
`
	if _, err := sqlDB.ExecContext(ctx, scaffold); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("scaffold public.tenants: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, string(upBytes)); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("apply 000056 up migration: %v", err)
	}
	defer func() {
		if _, err := sqlDB.ExecContext(context.Background(), string(downBytes)); err != nil {
			t.Errorf("apply 000056 down migration: %v", err)
		}
		_, _ = sqlDB.ExecContext(context.Background(), `DROP TABLE IF EXISTS public.tenants`)
		_ = sqlDB.Close()
	}()

	var tid uuid.UUID
	if err := sqlDB.QueryRowContext(ctx,
		`INSERT INTO public.tenants (slug, status) VALUES ($1, 'active') RETURNING id`, sweepScratchSlug).Scan(&tid); err != nil {
		t.Fatalf("seed scratch tenant row: %v", err)
	}

	dsn := scratchDSN + "&default_query_exec_mode=exec"
	publicDB, err := models.NewSchemaScopedDB(dsn, "public")
	if err != nil {
		t.Fatalf("open public-schema handle: %v", err)
	}
	defer func() { _ = publicDB.Close() }()

	sweep := func(f *marketKEKFake) (bool, string, error) {
		t.Helper()
		pro, sweepErr := backfill.EnsureMarketKEK(ctx, sweepScratchSlug, f, "transit-backfill")
		status, detail := backfill.VerdictStatusForSweep(pro, sweepErr)
		_, wErr := backfill.UpsertTransitVerdict(ctx, publicDB, backfill.TransitVerdict{
			TenantID:    tid,
			MountSlug:   sweepScratchSlug,
			Status:      status,
			DetailJSONB: detail,
		})
		if wErr != nil {
			t.Fatalf("UpsertTransitVerdict() error = %v", wErr)
		}
		return pro, status, wErr
	}

	nowRow := func() (status string, act int, scope string, checkedAt time.Time, detail []byte, detailClass string) {
		t.Helper()
		// Read as the B1 shape the sweep writes with: the table is FORCE
		// RLS with a USING-only policy whose app.current_tenant arm reads
		// the GUC without missing-ok, so a bare SELECT without the GUCs
		// aborts (SQLSTATE 42704). Set them first-in-tx, like the writer.
		err := publicDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.NewRaw(`SELECT set_config('app.current_tenant', '00000000-0000-0000-0000-000000000000', true), set_config('app.is_b1_admin', 'true', true)`).Exec(ctx); err != nil {
				return err
			}
			return tx.QueryRowContext(ctx,
				`SELECT status, migration_time_act, scope, checked_at, detail_jsonb, coalesce(detail_jsonb->>'class', '') FROM public.market_transit_verdicts WHERE tenant_id = ?`, tid).
				Scan(&status, &act, &scope, &checkedAt, &detail, &detailClass)
		})
		if err != nil {
			t.Fatalf("read verdict row: %v", err)
		}
		return status, act, scope, checkedAt, detail, detailClass
	}

	// (a) fresh insert on backfilled
	if _, status, err := sweep(&marketKEKFake{present: false}); err != nil {
		t.Fatal(err)
	} else if status != "backfilled" {
		t.Fatalf("first sweep verdict = %q, want backfilled", status)
	}
	status, act, scope, checkedAt1, detail, _ := nowRow()
	if status != "backfilled" || act != 1 || scope != "tenant_market" {
		t.Errorf("stored row = (status=%q migration_time_act=%d scope=%q), want (backfilled, 1, tenant_market)", status, act, scope)
	}
	if detail != nil {
		t.Errorf("stored detail_jsonb = %q, want NULL on the backfilled path", string(detail))
	}

	// (b) second unchanged sweep: zero writes, checked_at frozen.
	// (The stored row is backfilled and the repeat verdict is
	// backfilled — same status, same NULL detail class — so the
	// compare-and-skip must refuse the write. This is the
	// still-absent edge; the common repeat path is (d).)
	repeatFake := &marketKEKFake{present: false}
	pro, sweepErr := backfill.EnsureMarketKEK(ctx, sweepScratchSlug, repeatFake, "transit-backfill")
	status2, detail2 := backfill.VerdictStatusForSweep(pro, sweepErr)
	// status2 is backfilled again — but the stored row is backfilled and
	// the detail class is identical ('' == ''), so the compare-and-skip
	// must refuse the write.
	written, wErr := backfill.UpsertTransitVerdict(ctx, publicDB, backfill.TransitVerdict{
		TenantID: tid, MountSlug: sweepScratchSlug, Status: status2, DetailJSONB: detail2,
	})
	if wErr != nil {
		t.Fatalf("second sweep upsert error = %v", wErr)
	}
	if written {
		t.Error("second unchanged sweep wrote a row — want zero writes (compare-and-skip)")
	}
	statusB, _, _, checkedAt2, _, _ := nowRow()
	if statusB != "backfilled" {
		t.Errorf("row status after repeat = %q, want backfilled", statusB)
	}
	if !checkedAt2.Equal(checkedAt1) {
		t.Errorf("checked_at advanced on an unchanged sweep (%s -> %s) — want frozen until a state transition", checkedAt1, checkedAt2)
	}

	// (c) backfilled → provisioned transition: flips status, refreshes
	// checked_at, mount_slug untouched.
	if _, status, err := sweep(&marketKEKFake{present: true}); err != nil {
		t.Fatal(err)
	} else if status != "provisioned" {
		t.Fatalf("transition sweep verdict = %q, want provisioned", status)
	}
	statusC, actC, scopeC, checkedAt3, detailC, _ := nowRow()
	if statusC != "provisioned" {
		t.Errorf("row status after transition = %q, want provisioned", statusC)
	}
	if actC != 1 || scopeC != "tenant_market" {
		t.Errorf("row (migration_time_act=%d scope=%q) drifted across a transition — both are pinned", actC, scopeC)
	}
	if detailC != nil {
		t.Errorf("row detail_jsonb after transition = %q, want NULL on the provisioned path", string(detailC))
	}

	// (d) repeat provisioned: zero writes, checked_at frozen.
	repeatProvFake := &marketKEKFake{present: true}
	pro, sweepErr = backfill.EnsureMarketKEK(ctx, sweepScratchSlug, repeatProvFake, "transit-backfill")
	statusD, detailD := backfill.VerdictStatusForSweep(pro, sweepErr)
	written, wErr = backfill.UpsertTransitVerdict(ctx, publicDB, backfill.TransitVerdict{
		TenantID: tid, MountSlug: sweepScratchSlug, Status: statusD, DetailJSONB: detailD,
	})
	if wErr != nil {
		t.Fatalf("repeat provisioned upsert error = %v", wErr)
	}
	if written {
		t.Error("repeat provisioned sweep wrote a row — want zero writes (byte-identical persist)")
	}
	_, _, _, checkedAt4, _, _ := nowRow()
	if !checkedAt4.Equal(checkedAt3) {
		t.Errorf("checked_at advanced on a byte-identical provisioned sweep — want frozen")
	}

	// (e) refused persisted only on Transit error, with the closed
	// class token; repeat identical refused is a no-op write.
	pro, sweepErr = backfill.EnsureMarketKEK(ctx, sweepScratchSlug, &marketKEKFake{probeErr: errors.New("transit unreachable")}, "transit-backfill")
	statusE, detailE := backfill.VerdictStatusForSweep(pro, sweepErr)
	if statusE != "refused" {
		t.Fatalf("refused sweep verdict = %q, want refused", statusE)
	}
	if string(detailE) != `{"class":"transit_unreachable"}` {
		t.Fatalf("refused detail = %q, want the closed transit_unreachable class token", string(detailE))
	}
	written, wErr = backfill.UpsertTransitVerdict(ctx, publicDB, backfill.TransitVerdict{
		TenantID: tid, MountSlug: sweepScratchSlug, Status: statusE, DetailJSONB: detailE,
	})
	if wErr != nil {
		t.Fatalf("refused upsert error = %v", wErr)
	}
	if !written {
		t.Error("refused upsert over a provisioned stored row wrote nothing — want a state transition write")
	}
	statusF, _, _, _, detailF, detailClassF := nowRow()
	if statusF != "refused" || detailClassF != "transit_unreachable" {
		t.Errorf("stored row after refused sweep = (status=%q class=%q), want (refused, transit_unreachable class)", statusF, detailClassF)
	}
	if detailF == nil {
		t.Errorf("stored detail_jsonb is NULL after a refused sweep — want the closed transit_unreachable class token")
	}
	written, wErr = backfill.UpsertTransitVerdict(ctx, publicDB, backfill.TransitVerdict{
		TenantID: tid, MountSlug: sweepScratchSlug, Status: statusE, DetailJSONB: detailE,
	})
	if wErr != nil {
		t.Fatalf("repeat refused upsert error = %v", wErr)
	}
	if written {
		t.Error("repeat identical refused sweep wrote a row — want zero writes")
	}

	// (f) AC7: a schema cannot be persuaded to accept a second row per
	// tenant — duplicate insert rejected by UNIQUE (tenant_id).
	errDup := publicDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewRaw(`SELECT set_config('app.current_tenant', '00000000-0000-0000-0000-000000000000', true), set_config('app.is_b1_admin', 'true', true)`).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewRaw(`INSERT INTO public.market_transit_verdicts (tenant_id, status, mount_slug) VALUES (?, 'backfilled', ?)`, tid, sweepScratchSlug).Exec(ctx)
		return err
	})
	if errDup == nil {
		t.Fatal("duplicate insert of a second row for one tenant succeeded — want UNIQUE (tenant_id) violation")
	}
	if !strings.Contains(errDup.Error(), "market_transit_verdicts_tenant_id_key") && !strings.Contains(errDup.Error(), "duplicate key") {
		t.Errorf("duplicate insert error = %v, want a UNIQUE (tenant_id) violation", errDup)
	}
}
