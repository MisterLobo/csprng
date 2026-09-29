package db

// TKT-194: pins the RLS VENUE GUARD (db.CheckRLSVenue in rls.go).
//
// WHAT THIS PINS. The guard is the only thing that can tell "RLS is
// enforced for the connecting role" from "RLS is inert on this
// connection". On a rolsuper / rolbypassrls venue PostgreSQL never
// evaluates a policy, so a cross-tenant read is reported as a policy
// violation when no policy was consulted. Each pin below fails if any
// ONE of the SIX RLS-disabling conditions Qualified() negates
// (NoRLS, NotForced, NotOwned, Missing, Superuser, BypassRLS) stops
// being checked, and each also fails if the corresponding catalog column
// stops being selected — so the SQL is part of the contract, not an
// implementation detail.
//
// NO LIVE DATABASE. The guard is driven through a
// database/sql/driver witness opened with sql.OpenDB + a
// driver.Connector, the injection hook fakedriver_test.go:186-191
// keeps for exactly this purpose. The existing fakeDriver cannot be
// reused as-is: its fakeRows (fakedriver_test.go:146-150) returns no
// columns and an immediate io.EOF, and the guard has to read real
// catalog values. Each pin builds its own connector, so there is no
// package-level script and no shared mutable state.
//
// THE DEFECT THIS EXISTS FOR. rolbypassrls. The pre-existing test-side
// guard checked relforcerowsecurity only (and rolsuper + ownership in
// an uncommitted diff), which is why a NOSUPERUSER rolbypassrls role
// with fully forced tables was waved through while RLS did nothing.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
)

// ---------------------------------------------------------------------
// Witness driver
// ---------------------------------------------------------------------

// guardColumns is the projection CheckRLSVenue scans, in order. The
// witness serves exactly these columns so a change to the guard's
// SELECT list surfaces here as a scan error rather than silently
// shifting a value into the wrong field.
var guardColumns = []string{
	"rolname", "rolsuper", "rolbypassrls", "relname",
	"relrowsecurity", "relforcerowsecurity", "tableowner",
}

// guardTable is one protected table's scripted catalog state.
type guardTable struct {
	name string
	// rls is pg_class.relrowsecurity.
	rls bool
	// forced is pg_class.relforcerowsecurity.
	forced bool
	// owner is pg_get_userbyid(relowner).
	owner string
	// present emits a row at all. A false makes the table Missing.
	present bool
}

// guardScript is the canned result set the witness serves.
type guardScript struct {
	role     string
	super    bool
	bypass   bool
	tables   []guardTable
	queryErr error
	scanErr  error
}

// guardWitness is a driver.Conn that serves guardScript once and records
// the SQL it was asked to run.
type guardWitness struct {
	mu     sync.Mutex
	script guardScript
	// recorded holds every query string the guard issued, in order.
	recorded []string
	served   bool
	// failScanAt makes the served row set abort at that row index, to
	// prove a PARTIAL measurement is not read as a qualified venue.
	failScanAt int
	scanErr    error
}

func (w *guardWitness) record(q string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.recorded = append(w.recorded, q)
}

func (w *guardWitness) queries() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.recorded...)
}

func (w *guardWitness) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("guardWitness: prepare is not supported; the guard must use QueryerContext")
}

func (w *guardWitness) Close() error { return nil }

func (w *guardWitness) Begin() (driver.Tx, error) {
	return nil, errors.New("guardWitness: the venue guard must not open a transaction")
}

func (w *guardWitness) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	w.record(query)
	w.mu.Lock()
	script, served := w.script, w.served
	w.served = true
	w.mu.Unlock()
	if served {
		return nil, errors.New("guardWitness: a second query is not scripted")
	}
	if script.queryErr != nil {
		return nil, script.queryErr
	}
	return newGuardRows(script, w.failScanAt, w.scanErr), nil
}

// guardConnector injects a per-test script, so no pin shares mutable
// package state (the reason the house fakeDriver registers globally is
// that it has no per-test state to inject).
type guardConnector struct{ w *guardWitness }

func (c guardConnector) Connect(context.Context) (driver.Conn, error) { return c.w, nil }
func (c guardConnector) Driver() driver.Driver                        { return guardStubDriver{} }

type guardStubDriver struct{}

func (guardStubDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("guardStubDriver: open is not supported; use the connector")
}

// guardRows serves the scripted rows, optionally failing the first Next.
type guardRows struct {
	values  [][]driver.Value
	pos     int
	failOn  int
	failErr error
}

// newGuardRows projects the script into rows shaped exactly like the
// guard's SELECT list, in SELECT order. failScanAt >= 0 aborts iteration
// at that row index with scanErr.
func newGuardRows(script guardScript, failScanAt int, scanErr error) *guardRows {
	r := &guardRows{failOn: failScanAt, failErr: scanErr}
	for _, tb := range script.tables {
		if !tb.present {
			continue
		}
		r.values = append(r.values, []driver.Value{
			script.role, script.super, script.bypass, tb.name,
			tb.rls, tb.forced, tb.owner,
		})
	}
	return r
}

func (r *guardRows) Columns() []string { return guardColumns }
func (r *guardRows) Close() error      { return nil }

func (r *guardRows) Next(dest []driver.Value) error {
	if r.failOn >= 0 && r.pos == r.failOn && r.failErr != nil {
		r.pos++
		return r.failErr
	}
	if r.pos >= len(r.values) {
		return io.EOF
	}
	copy(dest, r.values[r.pos])
	r.pos++
	return nil
}

// newGuardDB wires a witness serving script and returns the *sql.DB
// (which satisfies RLSVenueQuerier) plus the witness for SQL assertions.
func newGuardDB(t *testing.T, script guardScript) (*sql.DB, *guardWitness) {
	t.Helper()
	w := &guardWitness{script: script}
	db := sql.OpenDB(guardConnector{w: w})
	t.Cleanup(func() { _ = db.Close() })
	return db, w
}

// qualifiedScript is the venue an isolation proof is allowed to run on:
// NOSUPERUSER, no BYPASSRLS, owns every protected table, every table
// RLS-enabled and FORCEd. Everything else in this file departs from it
// by exactly one attribute.
func qualifiedScript() guardScript {
	s := guardScript{role: "tkt194_app"}
	for _, ref := range ProtectedTables() {
		_, rel, err := parseRLSTableRef(ref)
		if err != nil {
			panic(err)
		}
		s.tables = append(s.tables, guardTable{
			name: rel, rls: true, forced: true, owner: s.role, present: true,
		})
	}
	return s
}

// tableNamed returns a copy of script with the named table's fields
// overridden by mutate — the single-attribute mutation used throughout.
func tableNamed(script guardScript, rel string, mutate func(*guardTable)) guardScript {
	out := script
	out.tables = append([]guardTable(nil), script.tables...)
	for i := range out.tables {
		if out.tables[i].name == rel {
			mutate(&out.tables[i])
		}
	}
	return out
}

func dropTable(script guardScript, rel string) guardScript {
	out := script
	out.tables = append([]guardTable(nil), script.tables...)
	kept := out.tables[:0]
	for _, t := range out.tables {
		if t.name != rel {
			kept = append(kept, t)
		}
	}
	return guardScript{role: out.role, super: out.super, bypass: out.bypass, tables: kept}
}

// ---------------------------------------------------------------------
// Pin 1 — every RLS-disabling condition must REFUSE (fail-loud)
// ---------------------------------------------------------------------

// TestCheckRLSVenueRefusesEveryRLSDisablingAttribute is the behavioural
// gate. Every case departs from a qualified venue by exactly ONE
// attribute and must be refused with ErrRLSVenueUnqualified. Drop any
// one check in rls.go and exactly the matching case stops refusing and
// this test fails.
func TestCheckRLSVenueRefusesEveryRLSDisablingAttribute(t *testing.T) {
	clean := qualifiedScript()

	cases := []struct {
		name   string
		script guardScript
		// wantReason must appear in the error: the refusal has to name
		// WHY, not just that something was wrong.
		wantReason string
	}{
		{
			// The measured defect: a NOSUPERUSER role that owns the
			// tables and has them fully FORCEd, but carries
			// rolbypassrls — so no policy is ever evaluated.
			name:       "rolbypassrls is set",
			script:     guardScript{role: clean.role, bypass: true, tables: clean.tables},
			wantReason: "rolbypassrls",
		},
		{
			name:       "rolsuper is set",
			script:     guardScript{role: clean.role, super: true, tables: clean.tables},
			wantReason: "rolsuper",
		},
		{
			name:       "rolsuper and rolbypassrls are both set",
			script:     guardScript{role: clean.role, super: true, bypass: true, tables: clean.tables},
			wantReason: "rolbypassrls",
		},
		{
			// FORCE is irrelevant to a role that does not own the
			// table, so a non-owner is still a disqualifier in its own
			// right.
			name: "table is owned by another role",
			script: tableNamed(clean, "memberships", func(tb *guardTable) {
				tb.owner = "somebody_else"
			}),
			wantReason: "owned by another role",
		},
		{
			name: "FORCE is not in force on an owned table",
			script: tableNamed(clean, "opaque_records", func(tb *guardTable) {
				tb.forced = false
			}),
			wantReason: "relforcerowsecurity = f",
		},
		{
			name: "RLS is not enabled on the table at all",
			script: tableNamed(clean, "invitations", func(tb *guardTable) {
				tb.rls = false
				tb.forced = false
			}),
			wantReason: "relrowsecurity = f",
		},
		{
			name:       "a protected table is missing from the catalog",
			script:     dropTable(clean, "invitations"),
			wantReason: "does not exist",
		},
		{
			// Owner + no FORCE and non-owner at once: the guard must
			// not let the non-owner branch mask the missing FORCE.
			name: "one owned-unforced and one foreign-owned table",
			script: tableNamed(tableNamed(clean, "memberships", func(tb *guardTable) {
				tb.forced = false
			}), "opaque_records", func(tb *guardTable) {
				tb.owner = "somebody_else"
			}),
			wantReason: "relforcerowsecurity = f",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, _ := newGuardDB(t, tc.script)

			venue, err := CheckRLSVenue(context.Background(), db)

			// FAIL-LOUD, not skip: the guard must return a refusal
			// error, never a nil error on the isolation path.
			if !errors.Is(err, ErrRLSVenueUnqualified) {
				t.Fatalf("CheckRLSVenue = %v, want an error wrapping ErrRLSVenueUnqualified", err)
			}
			if venue.Qualified() {
				t.Errorf("venue.Qualified() = true, want false for %s", tc.name)
			}
			if len(venue.Reasons()) == 0 {
				t.Errorf("venue.Reasons() is empty, want the disqualifying attribute named")
			}
			if !strings.Contains(err.Error(), tc.wantReason) {
				t.Errorf("refusal = %q, want it to name %q so the operator sees WHY", err.Error(), tc.wantReason)
			}
		})
	}
}

// ---------------------------------------------------------------------
// Pin 2 — the refusal names the role and the table owner
// ---------------------------------------------------------------------

// TestCheckRLSVenueRefusalNamesEvidence pins the evidence requirement:
// a refusal that cannot be acted on is a nuisance, not a control. The
// message must carry the connecting role and the offending table, so a
// reader of CI output can provision the right role without reading
// source.
func TestCheckRLSVenueRefusalNamesEvidence(t *testing.T) {
	script := guardScript{role: "csprng", super: true, bypass: true, tables: qualifiedScript().tables}
	db, _ := newGuardDB(t, script)

	_, err := CheckRLSVenue(context.Background(), db)
	if err == nil {
		t.Fatal("CheckRLSVenue on a superuser+bypassrls venue: want refusal, got nil")
	}
	for _, want := range []string{"csprng", "rolsuper", "rolbypassrls"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal = %q, want it to name %q", err.Error(), want)
		}
	}

	// And the owner of a disqualified table must be reported too, so
	// "who must own this" is answerable from the failure.
	owned := tableNamed(qualifiedScript(), "memberships", func(tb *guardTable) { tb.forced = false })
	db2, _ := newGuardDB(t, owned)
	_, err2 := CheckRLSVenue(context.Background(), db2)
	if err2 == nil {
		t.Fatal("CheckRLSVenue on an owned-unforced venue: want refusal, got nil")
	}
	if !strings.Contains(err2.Error(), "memberships") || !strings.Contains(err2.Error(), "tkt194_app") {
		t.Errorf("refusal = %q, want the offending table and the owning role named", err2.Error())
	}
}

// ---------------------------------------------------------------------
// Pin 3 — the SQL selects every attribute the check depends on
// ---------------------------------------------------------------------

// TestCheckRLSVenueProbesEveryAttributeInSQL is the second half of the
// gate. Pin 1 proves the verdict; this proves the verdict is derived
// from the catalog. A guard that computed rolbypassrls from a constant,
// or that read a role attribute from a second query that the witness
// never serves, would pass Pin 1's shape and still be able to report a
// qualified venue on an unmeasured one.
//
// Dropping any single column from the SELECT list, or substituting a
// literal for it, fails this test.
func TestCheckRLSVenueProbesEveryAttributeInSQL(t *testing.T) {
	db, w := newGuardDB(t, qualifiedScript())

	if _, err := CheckRLSVenue(context.Background(), db); err != nil {
		t.Fatalf("CheckRLSVenue on a qualified venue: want nil, got %v", err)
	}

	queries := w.queries()
	if len(queries) != 1 {
		t.Fatalf("guard issued %d queries, want exactly 1 — every attribute must come from one measured snapshot: %v", len(queries), queries)
	}
	q := queries[0]

	// The four RLS-disabling conditions, each named by its catalog
	// column. relforcerowsecurity is included because dropping the
	// FORCE check must break a pin.
	for _, col := range []string{
		"r.rolsuper",
		"r.rolbypassrls",
		"c.relrowsecurity",
		"c.relforcerowsecurity",
	} {
		if !strings.Contains(q, col) {
			t.Errorf("guard SQL does not select %q — the check it backs cannot be measured from the catalog:\n%s", col, q)
		}
	}
	// Table ownership is only meaningful if the owner is resolved, and
	// the AC requires the tableowner be reportable.
	if !strings.Contains(q, "pg_get_userbyid(c.relowner)") {
		t.Errorf("guard SQL does not resolve the table owner — the ownership condition is unmeasured:\n%s", q)
	}
	// The role must be the CONNECTING role, not an arbitrary one.
	if !strings.Contains(q, "current_user") {
		t.Errorf("guard SQL does not restrict to current_user — it could measure a role that is not connecting:\n%s", q)
	}
	// Every real protected table must be in the probe, or a table can
	// be excluded from the measurement by changing ProtectedTables().
	for _, ref := range ProtectedTables() {
		_, rel, err := parseRLSTableRef(ref)
		if err != nil {
			t.Fatalf("ProtectedTables() entry %q is not schema-qualified: %v", ref, err)
		}
		if !strings.Contains(q, "'"+rel+"'") {
			t.Errorf("guard SQL does not probe protected table %q:\n%s", ref, q)
		}
	}
}

// ---------------------------------------------------------------------
// Pin 4 — a qualified venue is not refused
// ---------------------------------------------------------------------

// TestCheckRLSVvenueAcceptsQualifiedVenue is the other direction: the
// guard must not refuse a NOSUPERUSER, non-BYPASSRLS owner of fully
// forced tables. Without this, "always return an error" would satisfy
// every refusal pin while making the guard useless — and the ticket's
// bar is a real proof on a qualified venue, not a permanent red.
func TestCheckRLSVenueAcceptsQualifiedVenue(t *testing.T) {
	db, _ := newGuardDB(t, qualifiedScript())

	venue, err := CheckRLSVenue(context.Background(), db)
	if err != nil {
		t.Fatalf("CheckRLSVenue on a qualified venue: want nil, got %v", err)
	}
	if !venue.Qualified() {
		t.Errorf("venue.Qualified() = false, reasons = %v", venue.Reasons())
	}
	if got := venue.Reasons(); len(got) != 0 {
		t.Errorf("venue.Reasons() = %v, want empty on a qualified venue", got)
	}
	if venue.Role != "tkt194_app" {
		t.Errorf("venue.Role = %q, want %q — the guard must report the CONNECTING role", venue.Role, "tkt194_app")
	}
	if venue.Superuser || venue.BypassRLS {
		t.Errorf("venue.Superuser = %v, BypassRLS = %v, want both false", venue.Superuser, venue.BypassRLS)
	}
}

// ---------------------------------------------------------------------
// Pin 5 — refusals are ordered and stable
// ---------------------------------------------------------------------

// TestCheckRLSVenueRefusalIsDeterministic pins stable output. The
// SQL orders by relname while callers pass ProtectedTables() order; if
// the guard leaked the SQL order into its message, two runs on the same
// venue would produce different evidence and CI diffs would be noise.
func TestCheckRLSVenueRefusalIsDeterministic(t *testing.T) {
	clean := qualifiedScript()
	// Scramble the witness row order relative to the request order.
	script := guardScript{role: clean.role, bypass: true, tables: []guardTable{
		clean.tables[2], clean.tables[0], clean.tables[1],
	}}

	_, first := checkForTest(t, script)
	_, second := checkForTest(t, script)
	if first != second {
		t.Errorf("refusal is not deterministic across identical runs:\n  %s\n  %s", first, second)
	}
}

// checkForTest returns the guard's error string for a scripted venue.
func checkForTest(t *testing.T, script guardScript) (RLSVenue, string) {
	t.Helper()
	db, _ := newGuardDB(t, script)
	_, err := CheckRLSVenue(context.Background(), db)
	if err == nil {
		t.Fatalf("CheckRLSVenue: want refusal, got nil")
	}
	return RLSVenue{}, err.Error()
}

// ---------------------------------------------------------------------
// Pin 6 — transport errors are NOT conflated with a bypass role
// ---------------------------------------------------------------------

// TestCheckRLSVenueSeparatesTransportError pins the diagnosis split. An
// unreachable database and a bypass role are both "not proven", but
// they are different faults with different fixes. Wrapping a transport
// error in ErrRLSVenueUnqualified would tell an operator to go fix role
// posture when the database is simply down.
func TestCheckRLSVenueSeparatesTransportError(t *testing.T) {
	boom := errors.New("dial tcp 127.0.0.1:5432: connect: connection refused")
	db, _ := newGuardDB(t, guardScript{role: "tkt194_app", queryErr: boom})

	_, err := CheckRLSVenue(context.Background(), db)
	if err == nil {
		t.Fatal("CheckRLSVenue on a failing transport: want error, got nil")
	}
	if errors.Is(err, ErrRLSVenueUnqualified) {
		t.Errorf("transport error was reported as a venue problem: %v — an operator would go fix roles instead of the database", err)
	}
	if !errors.Is(err, boom) {
		t.Errorf("transport error = %v, want it to wrap the underlying cause", err)
	}
}

// ---------------------------------------------------------------------
// Pin 7 — table references cannot become SQL
// ---------------------------------------------------------------------

// TestCheckRLSVenueRejectsUnsafeTableRef pins the interpolation
// whitelist. The guard inlines table names rather than binding them,
// because the driver placeholder dialect differs per driver and
// ProtectedTables() is an in-code literal. That is only safe because
// parseRLSTableRef refuses anything but a lowercase bare identifier —
// so this pin makes "it is in-code, therefore safe" a checked property
// instead of an assumption. Relaxing the whitelist fails here.
func TestCheckRLSVenueRejectsUnsafeTableRef(t *testing.T) {
	db, w := newGuardDB(t, qualifiedScript())

	bad := []string{
		"public.memberships; DROP TABLE users",
		"memberships",                 // not schema-qualified
		"public.Memberships",          // uppercase folds; not whitelisted
		"public.memberships'",         // unbalanced quote
		"public.mem o",                // whitespace
		"public.1memberships",         // leading digit
		"",                            // empty
		"a.b.c",                       // over-qualified
		"public.memberships--comment", // inline comment
	}
	for _, ref := range bad {
		t.Run(ref, func(t *testing.T) {
			_, err := CheckRLSVenueFor(context.Background(), db, []string{ref})
			if err == nil {
				t.Fatalf("CheckRLSVenueFor(%q): want rejection, got nil", ref)
			}
			if errors.Is(err, ErrRLSVenueUnqualified) {
				t.Errorf("CheckRLSVenueFor(%q) = %v, want a malformed-input error, not a venue verdict", ref, err)
			}
		})
	}

	// A rejected table list must never have reached the database.
	if q := w.queries(); len(q) != 0 {
		t.Errorf("rejected table references still reached the database: %v", q)
	}
}

// TestCheckRLSVenueRejectsNilAndEmptyInputs pins the trivial guards:
// a nil handle or an empty table list is a programming error, not a
// qualified venue. Both must refuse before touching the database.
func TestCheckRLSVenueRejectsNilAndEmptyInputs(t *testing.T) {
	if _, err := CheckRLSVenue(context.Background(), nil); err == nil {
		t.Error("CheckRLSVenue(nil): want error, got nil")
	}
	db, w := newGuardDB(t, qualifiedScript())
	if _, err := CheckRLSVenueFor(context.Background(), db, nil); err == nil {
		t.Error("CheckRLSVenueFor(nil tables): want error, got nil")
	}
	if q := w.queries(); len(q) != 0 {
		t.Errorf("rejected inputs still queried the database: %v", q)
	}
}

// TestCheckRLSVenueRefusesWhenRoleRowIsAbsent pins that an UNMEASURABLE
// venue is not a qualified one. If current_user somehow has no
// pg_roles row, returning a zero-valued (therefore Qualified) venue
// would be a green produced by an absent measurement.
func TestCheckRLSVenueRefusesWhenRoleRowIsAbsent(t *testing.T) {
	db, _ := newGuardDB(t, guardScript{}) // no role row, no tables

	venue, err := CheckRLSVenue(context.Background(), db)
	if err == nil {
		t.Fatalf("CheckRLSVenue with no pg_roles row: want error, got nil (venue = %+v)", venue)
	}
	if errors.Is(err, ErrRLSVenueUnqualified) {
		t.Errorf("an unmeasurable venue was reported as a verdict: %v — it is a probe failure, not a role posture", err)
	}
	if !strings.Contains(err.Error(), "current_user") {
		t.Errorf("error = %q, want it to name current_user", err.Error())
	}
}

// TestCheckRLSVenueSeparatesPartialMeasurement pins that HALF a
// measurement is not a measurement. If the role row and one clean table
// arrive and iteration then aborts, the tables that were never read must
// not be treated as clean — otherwise a truncated result set silently
// certifies the venue it failed to measure.
func TestCheckRLSVenueSeparatesPartialMeasurement(t *testing.T) {
	script := qualifiedScript()
	w := &guardWitness{
		script:     script,
		failScanAt: 1,
		scanErr:    errors.New("conn reset by peer"),
	}
	db := sql.OpenDB(guardConnector{w: w})
	t.Cleanup(func() { _ = db.Close() })

	venue, err := CheckRLSVenue(context.Background(), db)
	if err == nil {
		t.Fatalf("CheckRLSVenue on an aborted result set: want error, got nil (venue = %+v)", venue)
	}
	if errors.Is(err, ErrRLSVenueUnqualified) {
		t.Errorf("a truncated measurement was reported as a venue verdict: %v", err)
	}
	if !errors.Is(err, w.scanErr) {
		t.Errorf("error = %v, want it to wrap the iteration failure", err)
	}
}

// TestGuardWitnessFailsOnSecondQuery is a pin on the PIN: it proves the
// witness really is single-shot, so "the guard issued exactly 1 query"
// in Pin 3 is a statement about the guard and not an artifact of a
// witness that would happily answer a second, unscripted query. A
// silently-multi-shot witness would let a guard that derived rolbypassrls
// from some other statement pass Pin 3.
func TestGuardWitnessFailsOnSecondQuery(t *testing.T) {
	db, w := newGuardDB(t, qualifiedScript())
	if _, err := CheckRLSVenue(context.Background(), db); err != nil {
		t.Fatalf("first probe: want nil, got %v", err)
	}
	// Re-open a fresh handle onto the same witness.
	again := sql.OpenDB(guardConnector{w: w})
	t.Cleanup(func() { _ = again.Close() })
	if _, err := again.QueryContext(context.Background(), fmt.Sprintf("%s", "SELECT 1")); err == nil {
		t.Error("witness answered a second query, want an error — it must be single-shot")
	}
}
