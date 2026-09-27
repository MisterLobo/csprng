package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
)

// ---------------------------------------------------------------------
// Test harness: a statement WITNESS, not a database.
//
// backfillOpaqueRecords' load-bearing TKT-192 property lives in the SQL
// TEXT it emits, so the assertion surface is the emitted statements.
// witnessFixture records every statement and its args, serves the
// candidate list and the users resolution from the fixture, and answers
// the write with the fixture's rows-affected. It is the same
// "witness, not a protocol" pattern as internal/db/fakedriver_test.go
// and internal/authz/bun_repo_test.go: no network, no Postgres, no rows
// beyond the fixture.
//
// It is FAIL-LOUD on any statement it does not recognise (see
// witnessConn.dispatch), so a change in the emitted SQL surfaces as a
// test error instead of a vacuous green — the F1 lesson restated.
// ---------------------------------------------------------------------

// witnessStmt is one statement the fixture saw: its text (as the driver
// received it, un-normalized) and its bound args.
type witnessStmt struct {
	query string
	args  []driver.Value
}

// witnessFixture is the per-test configuration and the recording.
type witnessFixture struct {
	// subs are returned by the candidate SELECT, in order.
	subs []string
	// resolve maps a FOLDED sub (lowercase, trimmed — the shape the
	// resolution step binds) to the public.users.id it resolves to. A
	// sub absent from this map resolves to no row (sql.ErrNoRows), the
	// orphan-skip path.
	resolve map[string]string
	// affected is the RowsAffected the write statement reports. 1 is a
	// write that landed; 0 is the fence holding (a guarded no-op).
	affected int64

	mu   sync.Mutex
	seen []witnessStmt
}

func (f *witnessFixture) record(query string, args []driver.NamedValue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]driver.Value, len(args))
	for i, a := range args {
		cp[i] = a.Value
	}
	f.seen = append(f.seen, witnessStmt{query: query, args: cp})
}

// statements returns a copy of the recorded statements, oldest first.
func (f *witnessFixture) statements() []witnessStmt {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]witnessStmt, len(f.seen))
	copy(out, f.seen)
	return out
}

// normalized is the whitespace-collapsed statement text. The pins assert
// against this so SQL reformatting cannot hide a semantic change.
func normalized(query string) string { return strings.Join(strings.Fields(query), " ") }

// witnessDriver / witnessConnector exist to satisfy sql.OpenDB. The
// fixture is reached through the connector, so no package-level
// registration and no test-order coupling is needed.
type witnessDriver struct{ f *witnessFixture }

func (d witnessDriver) Open(string) (driver.Conn, error) { return &witnessConn{f: d.f}, nil }

type witnessConnector struct{ f *witnessFixture }

func (c witnessConnector) Connect(context.Context) (driver.Conn, error) {
	return &witnessConn{f: c.f}, nil
}
func (c witnessConnector) Driver() driver.Driver { return witnessDriver{f: c.f} }

// newWitnessDB opens a *sql.DB on the fixture, closed via t.Cleanup.
func newWitnessDB(t *testing.T, f *witnessFixture) *sql.DB {
	t.Helper()
	db := sql.OpenDB(witnessConnector{f: f})
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type witnessConn struct{ f *witnessFixture }

func (c *witnessConn) Prepare(query string) (driver.Stmt, error) {
	return &witnessPrepared{conn: c, query: query}, nil
}
func (c *witnessConn) Close() error { return nil }
func (c *witnessConn) Begin() (driver.Tx, error) {
	return nil, fmt.Errorf("witness: unexpected transaction")
}

// witnessPrepared satisfies the prepared path too, so the harness does not
// depend on database/sql choosing the Execer/Queryer fast path.
type witnessPrepared struct {
	conn  *witnessConn
	query string
}

func (s *witnessPrepared) Close() error  { return nil }
func (s *witnessPrepared) NumInput() int { return -1 }

func (s *witnessPrepared) Exec(args []driver.Value) (driver.Result, error) {
	res, rows, err := s.conn.handle(s.query, args)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, fmt.Errorf("witness: %q is a query, not an exec", normalized(s.query))
	}
	_ = rows
	return res, nil
}

func (s *witnessPrepared) Query(args []driver.Value) (driver.Rows, error) {
	res, rows, err := s.conn.handle(s.query, args)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, fmt.Errorf("witness: %q is an exec, not a query", normalized(s.query))
	}
	_ = res
	return rows, nil
}

func (c *witnessConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.f.record(query, args)
	return c.resultFor(query)
}

func (c *witnessConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.f.record(query, args)
	vals := make([]driver.Value, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	_, rows, err := c.handle(query, vals)
	return rows, err
}

// handle is the single dispatch: it records, then answers with exactly
// one of a result or a row set. Any statement the fixture does not
// recognise is an ERROR, never a silent empty answer.
func (c *witnessConn) handle(query string, args []driver.Value) (driver.Result, driver.Rows, error) {
	res, err := c.resultFor(query)
	if err == nil {
		return res, nil, nil
	}
	rows, rowsErr := c.rowsFor(query, args)
	if rowsErr != nil {
		return nil, nil, fmt.Errorf("witness: unrecognized statement: %s", normalized(query))
	}
	return nil, rows, nil
}

// resultFor answers the write. rowsFor answers the two SELECTs.
func (c *witnessConn) resultFor(query string) (driver.Result, error) {
	if strings.HasPrefix(normalized(query), "UPDATE public.opaque_records") {
		return witnessResult{affected: c.f.affected}, nil
	}
	return nil, fmt.Errorf("witness: not an exec: %s", normalized(query))
}

func (c *witnessConn) rowsFor(query string, args []driver.Value) (driver.Rows, error) {
	switch n := normalized(query); {
	case strings.HasPrefix(n, "SELECT sub FROM public.opaque_records"):
		return &witnessRows{cols: []string{"sub"}, vals: c.f.subs}, nil
	case strings.HasPrefix(n, "SELECT id FROM public.users"):
		return c.resolveRow(args), nil
	}
	return nil, fmt.Errorf("witness: not a query: %s", normalized(query))
}

// resolveRow answers the users resolution for the folded email bound as
// $1: the fixture's mapping, or no rows (sql.ErrNoRows) for an orphan.
func (c *witnessConn) resolveRow(args []driver.Value) driver.Rows {
	if len(args) == 0 {
		return &witnessRows{cols: []string{"id"}}
	}
	email, _ := args[0].(string)
	id, ok := c.f.resolve[email]
	if !ok {
		return &witnessRows{cols: []string{"id"}}
	}
	return &witnessRows{cols: []string{"id"}, vals: []string{id}}
}

type witnessResult struct{ affected int64 }

func (witnessResult) LastInsertId() (int64, error) { return 0, nil }
func (r witnessResult) RowsAffected() (int64, error) {
	return r.affected, nil
}

type witnessRows struct {
	cols []string
	vals []string
	pos  int
}

func (r *witnessRows) Columns() []string { return r.cols }
func (r *witnessRows) Close() error      { return nil }

func (r *witnessRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.vals) {
		return io.EOF
	}
	dest[0] = r.vals[r.pos]
	r.pos++
	return nil
}

// The statements backfillOpaqueRecords must emit. Written out here, in
// the test, so the pin states the required SQL independently of the
// production source: a weakening of either statement in main.go fails
// here without the test being edited alongside it.
const (
	// wantCandidateSelect: the fence is carried in the SELECT as well so
	// --dry-run counts exactly the rows a live run would write.
	wantCandidateSelect = `SELECT sub FROM public.opaque_records WHERE tenant_id IS NULL AND user_id IS NULL AND sub LIKE '%@%'`
	// wantUserResolution: unchanged by the fence; pinned so a future edit
	// that re-targets the resolution is caught here.
	wantUserResolution = `SELECT id FROM public.users WHERE LOWER(email) = $1`
	// wantUserIDWrite: THE PIN. `AND tenant_id IS NULL` is the fence.
	// Its absence is TKT-192 residual R1 — a tenant-blind write that
	// re-populates the demoted rows migration 000027 erased.
	wantUserIDWrite = `UPDATE public.opaque_records SET user_id = $1 WHERE sub = $2 AND tenant_id IS NULL AND user_id IS NULL`
)

const (
	operatorSub = "operator@example.com"
	legacySub   = "legacy.user@example.com"
	operatorID  = "11111111-1111-4111-8111-111111111111"
)

// TestBackfillOpaqueRecordsCannotWriteUserIDOntoDemotedTenantBoundRows
// is the TKT-192 R1 fence pin.
//
// It drives backfillOpaqueRecords against the witness and asserts that
// the write it issues is NOT the tenant-blind `WHERE sub = $2`: the
// statement must refuse every tenant-bound row, so a re-run of this CLI
// on a demoted database cannot re-populate the user_id values migration
// 000027 erased, and AC-187's "nothing else in the tree rewrites those
// values" becomes true of the tree rather than only of the migrations.
//
// ANTI-VACUITY, same test: the fixture resolves the sub, so the write
// path is genuinely exercised — a fence that degraded into "never write
// anything" in Go would issue no statement at all and fail the exec
// count below, and a fence that kept the write but dropped the operator
// population would fail the SELECT assertion.
func TestBackfillOpaqueRecordsCannotWriteUserIDOntoDemotedTenantBoundRows(t *testing.T) {
	f := &witnessFixture{
		subs:     []string{operatorSub, legacySub},
		resolve:  map[string]string{operatorSub: operatorID, legacySub: "22222222-2222-4222-8222-222222222222"},
		affected: 1,
	}
	db := newWitnessDB(t, f)

	stats := &backfillStats{}
	if err := backfillOpaqueRecords(context.Background(), db, false, stats); err != nil {
		t.Fatalf("backfillOpaqueRecords: %v", err)
	}

	selects, resolutions, writes := splitWitnessStatements(t, f.statements())

	// The fence, named as the defect it closes.
	for _, s := range writes {
		if strings.Contains(normalized(s.query), "WHERE sub = $2 AND tenant_id IS NULL") {
			continue
		}
		t.Errorf("TKT-192 R1: the user_id write is not fenced against demoted tenant-bound rows.\n"+
			"got:  %s\nwant: %s\n"+
			"migration 000027 erased user_id on every tenant_id IS NOT NULL row; a write whose\n"+
			"predicate admits tenant_id IS NOT NULL re-populates them and invalidates the\n"+
			"42->0 census.", normalized(s.query), wantUserIDWrite)
	}
	if len(writes) == 0 {
		t.Fatal("no user_id write was issued at all: the fence must refuse demoted rows, not suppress the operator backfill")
	}

	// Exact statements, as the anti-decoy backstop. Whitespace-collapsed
	// equality also kills a predicate that ADMITS the demoted shape
	// through precedence, e.g. `... WHERE sub = $2 AND tenant_id IS NULL
	// OR user_id IS NULL`, which a substring check for the fence would
	// happily pass.
	if got := normalized(writes[0].query); got != wantUserIDWrite {
		t.Errorf("user_id write statement\n got: %s\nwant: %s", got, wantUserIDWrite)
	}
	if got := normalized(selects[0].query); got != wantCandidateSelect {
		t.Errorf("candidate SELECT\n got: %s\nwant: %s", got, wantCandidateSelect)
	}
	if got := normalized(resolutions[0].query); got != wantUserResolution {
		t.Errorf("users resolution\n got: %s\nwant: %s", got, wantUserResolution)
	}

	// The fence narrows the WRITE SET, it does not re-target it: the
	// value bound is still the resolved anchor and the row selector is
	// still the sub, as $1/$2 in that order.
	if len(writes) != len(f.subs) {
		t.Fatalf("write count = %d, want one per candidate (%d)", len(writes), len(f.subs))
	}
	for i, s := range writes {
		if len(s.args) != 2 {
			t.Fatalf("write %d: args = %v, want 2 (user_id, sub)", i, s.args)
		}
		if s.args[0] != f.resolve[f.subs[i]] {
			t.Errorf("write %d: $1 = %v, want the resolved anchor id %v", i, s.args[0], f.resolve[f.subs[i]])
		}
		if s.args[1] != f.subs[i] {
			t.Errorf("write %d: $2 = %v, want the scanned sub %v", i, s.args[1], f.subs[i])
		}
	}

	// ANTI-VACUITY, the other half: the operator row is still written.
	// The fence must not have become a blanket refusal.
	if stats.RecordsUpdated != int64(len(f.subs)) {
		t.Errorf("RecordsUpdated = %d, want %d: the operator (tenant-less) backfill must still happen",
			stats.RecordsUpdated, len(f.subs))
	}
}

// TestBackfillOpaqueRecordsReportsOnlyWhatLanded pins the accounting
// half of the fence. With the guard in place a no-op write is a legal
// outcome — the row passed the candidate SELECT and the resolution step
// before the write's predicate rejected it — so an unconditional
// `RecordsUpdated++` would print "records=1/1 updated" for a backfill
// that changed nothing. The operator-facing summary must count rows
// LANDED (RowsAffected), which is what makes a fenced re-run legible
// instead of a false claim.
func TestBackfillOpaqueRecordsReportsOnlyWhatLanded(t *testing.T) {
	for _, tc := range []struct {
		name        string
		affected    int64
		wantUpdated int64
	}{
		{"write landed", 1, 1},
		{"fence held, nothing written", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &witnessFixture{
				subs:     []string{operatorSub},
				resolve:  map[string]string{operatorSub: operatorID},
				affected: tc.affected,
			}
			db := newWitnessDB(t, f)

			stats := &backfillStats{}
			if err := backfillOpaqueRecords(context.Background(), db, false, stats); err != nil {
				t.Fatalf("backfillOpaqueRecords: %v", err)
			}
			if _, _, writes := splitWitnessStatements(t, f.statements()); len(writes) == 0 {
				t.Fatal("no write issued: the accounting test needs the write attempted, not skipped")
			}
			if stats.RecordsScanned != 1 {
				t.Errorf("RecordsScanned = %d, want 1", stats.RecordsScanned)
			}
			if stats.RecordsUpdated != tc.wantUpdated {
				t.Errorf("RecordsUpdated = %d, want %d (rows affected): a fenced no-op must not be "+
					"reported as an updated row", stats.RecordsUpdated, tc.wantUpdated)
			}
		})
	}
}

// TestBackfillOpaqueRecordsDryRunWritesNothing keeps the fence honest
// about the one remaining claim surface: --dry-run must report the rows
// the guarded statements WOULD write and must not touch the table.
func TestBackfillOpaqueRecordsDryRunWritesNothing(t *testing.T) {
	f := &witnessFixture{
		subs:     []string{operatorSub},
		resolve:  map[string]string{operatorSub: operatorID},
		affected: 1,
	}
	db := newWitnessDB(t, f)

	stats := &backfillStats{}
	if err := backfillOpaqueRecords(context.Background(), db, true, stats); err != nil {
		t.Fatalf("backfillOpaqueRecords(dry-run): %v", err)
	}
	selects, _, writes := splitWitnessStatements(t, f.statements())
	if len(writes) != 0 {
		t.Errorf("dry-run issued %d write statement(s): --dry-run must not write", len(writes))
	}
	if got := normalized(selects[0].query); got != wantCandidateSelect {
		t.Errorf("dry-run must count through the FENCED candidate SELECT, else it advertises a "+
			"backfill the fence declines.\n got: %s\nwant: %s", got, wantCandidateSelect)
	}
	if stats.RecordsUpdated != 1 {
		t.Errorf("dry-run RecordsUpdated = %d, want 1 (the one row the fenced live run would write)", stats.RecordsUpdated)
	}
}

// splitWitnessStatements partitions the recorded statements by verb and
// table, failing loudly if the shape is not the one the pins above
// expect. Every assertion in this file reads the emitted SQL through
// this function, so an empty or unexpected recording cannot produce a
// vacuous pass.
func splitWitnessStatements(t *testing.T, stmts []witnessStmt) (selects, resolutions, writes []witnessStmt) {
	t.Helper()
	for _, s := range stmts {
		switch n := normalized(s.query); {
		case strings.HasPrefix(n, "UPDATE public.opaque_records"):
			writes = append(writes, s)
		case strings.HasPrefix(n, "SELECT sub FROM public.opaque_records"):
			selects = append(selects, s)
		case strings.HasPrefix(n, "SELECT id FROM public.users"):
			resolutions = append(resolutions, s)
		default:
			t.Fatalf("unexpected statement for this harness: %s", n)
		}
	}
	if len(selects) != 1 {
		t.Fatalf("candidate SELECT count = %d, want exactly 1", len(selects))
	}
	return selects, resolutions, writes
}
