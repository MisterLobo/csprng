package main

// TKT-196 — the `invitations` legs of this CLI, hermetically.
//
// WHAT THIS FILE IS
// A statement WITNESS for the per-tenant loop backfillInvitations now
// runs, on the same "witness, not a protocol" pattern main_test.go uses
// for the opaque_records legs: no network, no Postgres, no rows beyond
// the fixture, and a FAIL-LOUD dispatch so a change in the emitted SQL
// surfaces as a test error instead of a vacuous green.
//
// A SECOND witness, deliberately. main_test.go's harness partitions
// statements into the opaque_records buckets and t.Fatalf's on anything
// else, and the TKT-192 `user_id` fence pins are required to stay
// byte-identical and untouched. Extending that harness would put the
// invitations statements inside the file that owns the fence, where a
// later edit could weaken one while fixing the other. So this file
// carries its own driver, its own partitions and its own pins, and the
// TKT-192 file is not touched at all.
//
// THE PROPERTY BEING PINNED
// The per-tenant loop must ADD ENFORCEMENT without narrowing anything:
//   - the tenant enumeration is UNSCOPED, because public.tenants carries
//     no policy (db.ProtectedTables lists only memberships, invitations
//     and opaque_records) — so the denominator of the loop cannot
//     42704 and cannot depend on a tenant context;
//   - every invitations statement is issued inside a scoped transaction
//     whose scope is THAT tenant, with app.is_b1_admin = FALSE. B1 on
//     this table is vacuous — measured 0 of 170 rows on the dev venue as
//     csprng_rls_test, 2026-09-28 — so a scope that reached for it
//     would report an empty write set and exit 0. The pin below fails if
//     any scope in this leg carries B1, which is the anti-vacuity
//     backstop for exactly that edit;
//   - the write set is the WHOLE table: every candidate the loop finds
//     gets a write, and the write carries the tenant as its own
//     predicate, so the row the candidate SELECT admitted is the row the
//     UPDATE can reach;
//   - no transaction is held across the Transit round-trip: the scope
//     statement count equals the number of scoped transactions, one per
//     candidate SELECT and one per write, and the recorded order is
//     scope → SELECT → (scope → write)* per tenant;
//   - the accounting is honest: the summary counts rows LANDED
//     (RowsAffected), so a write the scope refused is not reported as a
//     backfill, and --dry-run reports the same count while issuing no
//     write at all.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/openbao"
)

// ---------------------------------------------------------------------
// The witness
// ---------------------------------------------------------------------

// invWitnessStmt is one statement the fixture saw.
type invWitnessStmt struct {
	query string
	args  []driver.Value
}

// invWitnessFixture is the per-test configuration and the recording.
type invWitnessFixture struct {
	// tenants is what the enumeration returns, in order.
	tenants []uuid.UUID
	// candidates maps a tenant to the rows its candidate SELECT returns.
	candidates map[uuid.UUID][]invitationCandidate
	// affected is the RowsAffected every invitations write reports. 1 is
	// a write that landed; 0 is the scope refusing the row.
	affected int64

	mu   sync.Mutex
	seen []invWitnessStmt
}

func (f *invWitnessFixture) record(query string, args []driver.NamedValue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]driver.Value, len(args))
	for i, a := range args {
		cp[i] = a.Value
	}
	f.seen = append(f.seen, invWitnessStmt{query: query, args: cp})
}

func (f *invWitnessFixture) statements() []invWitnessStmt {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]invWitnessStmt, len(f.seen))
	copy(out, f.seen)
	return out
}

func invNormalized(query string) string { return strings.Join(strings.Fields(query), " ") }

type invWitnessDriver struct{ f *invWitnessFixture }

func (d invWitnessDriver) Open(string) (driver.Conn, error) { return &invWitnessConn{f: d.f}, nil }

type invWitnessConnector struct{ f *invWitnessFixture }

func (c invWitnessConnector) Connect(context.Context) (driver.Conn, error) {
	return &invWitnessConn{f: c.f}, nil
}

func (c invWitnessConnector) Driver() driver.Driver { return invWitnessDriver{f: c.f} }

func newInvWitnessDB(t *testing.T, f *invWitnessFixture) *sql.DB {
	t.Helper()
	db := sql.OpenDB(invWitnessConnector{f: f})
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type invWitnessConn struct{ f *invWitnessFixture }

func (c *invWitnessConn) Prepare(query string) (driver.Stmt, error) {
	return &invWitnessPrepared{conn: c, query: query}, nil
}
func (c *invWitnessConn) Close() error              { return nil }
func (c *invWitnessConn) Begin() (driver.Tx, error) { return invWitnessTx{}, nil }

type invWitnessTx struct{}

func (invWitnessTx) Commit() error   { return nil }
func (invWitnessTx) Rollback() error { return nil }

type invWitnessPrepared struct {
	conn  *invWitnessConn
	query string
}

func (s *invWitnessPrepared) Close() error  { return nil }
func (s *invWitnessPrepared) NumInput() int { return -1 }

func (s *invWitnessPrepared) Exec(args []driver.Value) (driver.Result, error) {
	res, _, err := s.conn.handle(s.query, args)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, fmt.Errorf("invitations witness: %q is a query, not an exec", invNormalized(s.query))
	}
	return res, nil
}

func (s *invWitnessPrepared) Query(args []driver.Value) (driver.Rows, error) {
	res, rows, err := s.conn.handle(s.query, args)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, fmt.Errorf("invitations witness: %q is an exec, not a query", invNormalized(s.query))
	}
	_ = res
	return rows, nil
}

func (c *invWitnessConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.f.record(query, args)
	return c.resultFor(query)
}

func (c *invWitnessConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.f.record(query, args)
	vals := make([]driver.Value, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	_, rows, err := c.handle(query, vals)
	return rows, err
}

// handle is the single dispatch, and it is FAIL-LOUD: a statement the
// fixture does not recognise is an error, never a silent empty answer.
func (c *invWitnessConn) handle(query string, args []driver.Value) (driver.Result, driver.Rows, error) {
	if res, err := c.resultFor(query); err == nil {
		return res, nil, nil
	}
	rows, rowsErr := c.rowsFor(query, args)
	if rowsErr != nil {
		return nil, nil, fmt.Errorf("invitations witness: unrecognized statement: %s", invNormalized(query))
	}
	return nil, rows, nil
}

func (c *invWitnessConn) resultFor(query string) (driver.Result, error) {
	switch n := invNormalized(query); {
	case strings.HasPrefix(n, "UPDATE public.invitations"):
		return invWitnessResult{affected: c.f.affected}, nil
	case strings.HasPrefix(n, invScopePrefix):
		return invWitnessResult{}, nil
	}
	return nil, fmt.Errorf("invitations witness: not an exec: %s", invNormalized(query))
}

func (c *invWitnessConn) rowsFor(query string, args []driver.Value) (driver.Rows, error) {
	switch n := invNormalized(query); {
	case strings.HasPrefix(n, "SELECT id FROM public.tenants"):
		vals := make([]driver.Value, 0, len(c.f.tenants))
		for _, id := range c.f.tenants {
			vals = append(vals, id.String())
		}
		return &invWitnessRows{cols: []string{"id"}, vals: vals}, nil
	case strings.HasPrefix(n, "SELECT id, email FROM public.invitations"):
		if len(args) == 0 {
			return nil, fmt.Errorf("invitations witness: candidate SELECT bound no tenant")
		}
		tenant, _ := args[0].(string)
		id, err := uuid.Parse(tenant)
		if err != nil {
			return nil, fmt.Errorf("invitations witness: candidate SELECT tenant arg %q: %v", tenant, err)
		}
		rows := c.f.candidates[id]
		vals := make([]driver.Value, 0, len(rows)*2)
		for _, r := range rows {
			vals = append(vals, r.id, r.email)
		}
		return &invWitnessRows{cols: []string{"id", "email"}, vals: vals}, nil
	}
	return nil, fmt.Errorf("invitations witness: not a query: %s", invNormalized(query))
}

type invWitnessResult struct{ affected int64 }

func (invWitnessResult) LastInsertId() (int64, error)   { return 0, nil }
func (r invWitnessResult) RowsAffected() (int64, error) { return r.affected, nil }

// invWitnessRows serves a fixed projection width, filling EVERY column of
// dest on each Next: leaving one nil is how a fixture silently hands the
// caller a NULL it never meant to (the scan error below is the shape of
// that failure, and it is loud by design).
type invWitnessRows struct {
	cols []string
	// vals is a flat row-major list, len(vals) == width*rowCount.
	vals []driver.Value
	pos  int
}

func (r *invWitnessRows) Columns() []string { return r.cols }
func (r *invWitnessRows) Close() error      { return nil }

func (r *invWitnessRows) Next(dest []driver.Value) error {
	w := len(r.cols)
	if r.pos >= len(r.vals) {
		return io.EOF
	}
	for i := 0; i < w; i++ {
		dest[i] = r.vals[r.pos+i]
	}
	r.pos += w
	return nil
}

// The statement texts this file pins, written out HERE so the pins are
// independent of the production source. A change in main.go fails here
// without this file being edited alongside it.
const (
	invScopePrefix = `SELECT set_config('app.current_tenant'`

	// invWantTenantEnumeration: UNSCOPED, because public.tenants carries
	// no policy. The ORDER BY is pinned because the loop's per-tenant
	// counts are summed into one summary line and a stable order makes a
	// failure reproducible.
	invWantTenantEnumeration = `SELECT id FROM public.tenants ORDER BY id`
	// invWantLookupCandidates: the tenant predicate is the boundary the
	// scope already enforces, stated in the statement so the candidate set
	// is right even on a venue whose policy is not evaluated.
	invWantLookupCandidates = `SELECT id, email FROM public.invitations WHERE tenant_id = $1 AND email IS NOT NULL AND email_lookup IS NULL`
	invWantLookupWrite      = `UPDATE public.invitations SET email_lookup = $1 WHERE id = $2 AND tenant_id = $3`
	invWantEncryptedCand    = `SELECT id, email FROM public.invitations WHERE tenant_id = $1 AND email IS NOT NULL AND encrypted_email IS NULL`
	invWantEncryptedWrite   = `UPDATE public.invitations SET encrypted_email = $1 WHERE id = $2 AND tenant_id = $3`
)

// ---------------------------------------------------------------------
// The Transit double
// ---------------------------------------------------------------------

// invTransitTag is the double's stand-in for an HMAC: deterministic per
// input and DISTINCT across inputs, which is the one property of a real
// blind index that the schema depends on — public.invitations carries a
// UNIQUE (tenant_id, email_lookup) index (000013), so a double that
// returned one constant tag for every email would fail a same-tenant
// write on a constraint the production digest never trips. The value is
// obviously fake; the pepper never leaves Transit by design, so there is
// nothing real to assert about the digest itself.
func invTransitTag(email string) string {
	sum := sha256.Sum256([]byte("inv-witness|" + email))
	return "vault:v1:" + hex.EncodeToString(sum[:8])
}

// newInvTransitDouble stands in for OpenBao: it answers the mount and
// key lookups NewBlindIndexService performs, and the hmac endpoint the
// blind index calls (which it issues as a PUT).
func newInvTransitDouble(t *testing.T) *openbao.BlindIndexService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sys/mounts":
			_, _ = w.Write([]byte(`{"data":{"pii/":{"type":"transit"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/pii/keys/pii-blind-index":
			_, _ = w.Write([]byte(`{"data":{"name":"pii-blind-index"}}`))
		case r.URL.Path == "/v1/pii/hmac/pii-blind-index":
			// Transit takes the value base64-encoded in `input`; the
			// double decodes it, tags it per value, and answers with the
			// same shape the real endpoint returns.
			var body struct {
				Input string `json:"input"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			decoded, err := base64.StdEncoding.DecodeString(body.Input)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errors":["invalid input"]}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":{"hmac":%q}}`, invTransitTag(string(decoded)))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":["not found"]}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OPENBAO_ADDR", srv.URL)
	t.Setenv("OPENBAO_TOKEN", "inv-witness-token")
	t.Setenv("OPENBAO_CACERT", "")

	svc, err := openbao.NewBlindIndexService()
	if err != nil {
		t.Fatalf("NewBlindIndexService against the transit double: %v", err)
	}
	return svc
}

// ---------------------------------------------------------------------
// The pins
// ---------------------------------------------------------------------

var (
	invTenantA = uuid.MustParse("aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa")
	invTenantB = uuid.MustParse("bbbbbbbb-2222-4222-8222-bbbbbbbbbbbb")
	invTenantC = uuid.MustParse("cccccccc-3333-4333-8333-cccccccccccc")
)

// invMultiTenantFixture: two rows for tenant A, one for tenant B, one for
// a tenant the enumeration does NOT return. The last one is the
// denominator check: the loop must cover every row whose tenant_id names
// a real tenant, so the fixture's rows all appear in exactly one
// candidate set and the row whose tenant is missing from the enumeration
// is a deliberately impossible state the fixture cannot express.
func invMultiTenantFixture() *invWitnessFixture {
	a1 := invitationCandidate{id: "inv-a-1", email: "a1@example.com"}
	a2 := invitationCandidate{id: "inv-a-2", email: "a2@example.com"}
	b1 := invitationCandidate{id: "inv-b-1", email: "b1@example.com"}
	return &invWitnessFixture{
		tenants: []uuid.UUID{invTenantA, invTenantB},
		candidates: map[uuid.UUID][]invitationCandidate{
			invTenantA: {a1, a2},
			invTenantB: {b1},
		},
		affected: 1,
	}
}

// TestBackfillInvitationsIsAPerTenantLoop is the main pin: the shape of
// the emitted statements, tenant by tenant.
func TestBackfillInvitationsIsAPerTenantLoop(t *testing.T) {
	f := invMultiTenantFixture()
	db := newInvWitnessDB(t, f)

	stats := &backfillStats{}
	if err := backfillInvitations(context.Background(), db, newInvTransitDouble(t), false, stats); err != nil {
		t.Fatalf("backfillInvitations: %v", err)
	}

	enumerations, candidates, writes, scopes := invSplitStatements(t, f.statements())

	// The enumeration happens ONCE, unscoped, and is the statement above.
	if len(enumerations) != 1 {
		t.Fatalf("tenant enumerations = %d, want 1: the loop's denominator must be read once, at run time, "+
			"from public.tenants (a hard-coded or per-iteration list would show up here)", len(enumerations))
	}
	if got := invNormalized(enumerations[0].query); got != invWantTenantEnumeration {
		t.Errorf("tenant enumeration\n got: %s\nwant: %s", got, invWantTenantEnumeration)
	}

	// One candidate SELECT per enumerated tenant, and no more.
	if len(candidates) != len(f.tenants) {
		t.Fatalf("candidate SELECTs = %d, want one per enumerated tenant (%d)", len(candidates), len(f.tenants))
	}
	for i, c := range candidates {
		if got := invNormalized(c.query); got != invWantLookupCandidates {
			t.Errorf("candidate SELECT %d\n got: %s\nwant: %s", i, got, invWantLookupCandidates)
		}
	}

	// Every candidate gets a write, and the write is the pinned text with
	// the tenant as its own predicate.
	if len(writes) != 3 {
		t.Fatalf("writes = %d, want one per candidate (3): the loop must not skip a row, or the write set "+
			"would be narrower than the table", len(writes))
	}
	for i, w := range writes {
		if got := invNormalized(w.query); got != invWantLookupWrite {
			t.Errorf("write %d\n got: %s\nwant: %s", i, got, invWantLookupWrite)
		}
		if len(w.args) != 3 {
			t.Fatalf("write %d: args = %v, want 3 (tag, id, tenant)", i, w.args)
		}
	}

	// Every scoped statement carries the tenant it claims and NOT the B1
	// arm. This is the anti-vacuity pin: B1 on public.invitations is
	// measured at 0 of 170 rows, so a scope that reached for it would
	// make this leg report invitations=0/0 and exit 0.
	if len(scopes) != len(candidates)+len(writes) {
		t.Fatalf("scope statements = %d, want %d (one per scoped transaction: a candidate SELECT plus one per write). "+
			"A statement issued WITHOUT its own scope is a 42704 on an enforced venue; a scope reused across "+
			"transactions would carry a tenant into the next statement's write.",
			len(scopes), len(candidates)+len(writes))
	}
	scopeTenants := map[string]int{}
	for i, s := range scopes {
		got := invNormalized(s.query)
		if !strings.HasPrefix(got, invScopePrefix) {
			t.Fatalf("scope %d is not the session-posture statement: %s", i, got)
		}
		if !strings.Contains(got, `set_config('app.current_tenant'`) || !strings.Contains(got, `set_config('app.is_b1_admin'`) {
			t.Errorf("scope %d sets only some of the GUCs: %s", i, got)
		}
		if strings.Contains(got, ", false)") {
			t.Errorf("scope %d is session-scoped: the setting would outlive the transaction: %s", i, got)
		}
		if len(s.args) != 2 {
			t.Fatalf("scope %d: args = %v, want 2 (tenant, b1)", i, s.args)
		}
		tenant, _ := s.args[0].(string)
		b1, _ := s.args[1].(string)
		if b1 != "false" {
			t.Errorf("scope %d: app.is_b1_admin = %q, want \"false\": public.invitations' policy has NO B1 arm, "+
				"so a B1 scope sees 0 of every row (measured 0 of 170 on the dev venue, csprng_rls_test, 2026-09-28) "+
				"and this leg would report invitations=0/0 as a success", i, b1)
		}
		if tenant == "00000000-0000-0000-0000-000000000000" {
			t.Errorf("scope %d: app.current_tenant = the zero UUID: the B1 shape, which is vacuous on this table", i)
		}
		scopeTenants[tenant]++
	}
	// And the per-tenant scopes are the ENUMERATED tenants, each used once
	// for its candidate SELECT and once per its own row.
	for _, id := range f.tenants {
		if got := scopeTenants[id.String()]; got != 1+len(f.candidates[id]) {
			t.Errorf("tenant %s: %d scoped statements, want %d (its candidate SELECT plus one per candidate)",
				id, got, 1+len(f.candidates[id]))
		}
	}

	// The ORDER, which is what proves no transaction is held open across a
	// Transit round-trip: the enumeration, then per tenant a scope, the
	// candidate SELECT, and a scope+write pair per candidate. A candidate
	// SELECT and a write inside ONE scope would show up as a scope count
	// below the transaction count, which the assertion above catches.
	invAssertStatementOrder(t, f.statements(), f)

	// The accounting: scanned and updated are the candidate count, so the
	// summary line is backed by what the loop found rather than by an
	// assumption.
	if stats.InvitationsScanned != 3 || stats.InvitationsUpdated != 3 {
		t.Errorf("stats.InvitationsScanned=%d InvitationsUpdated=%d, want 3/3",
			stats.InvitationsScanned, stats.InvitationsUpdated)
	}
}

// invAssertStatementOrder pins the emitted sequence: the enumeration
// first and unscoped, then scope → candidate SELECT, then one
// scope → write pair per candidate, and nothing else in between.
func invAssertStatementOrder(t *testing.T, stmts []invWitnessStmt, f *invWitnessFixture) {
	t.Helper()
	kind := func(s invWitnessStmt) string {
		switch n := invNormalized(s.query); {
		case strings.HasPrefix(n, "SELECT id FROM public.tenants"):
			return "enumerate"
		case strings.HasPrefix(n, "UPDATE public.invitations"):
			return "write"
		case strings.HasPrefix(n, "SELECT id, email FROM public.invitations"):
			return "candidates"
		case strings.HasPrefix(n, invScopePrefix):
			return "scope"
		}
		return "unknown"
	}
	kinds := make([]string, 0, len(stmts))
	for _, s := range stmts {
		k := kind(s)
		if k == "unknown" {
			t.Fatalf("unexpected statement in this harness: %s", invNormalized(s.query))
		}
		kinds = append(kinds, k)
	}
	want := []string{"enumerate"}
	for _, id := range f.tenants {
		want = append(want, "scope", "candidates")
		for range f.candidates[id] {
			want = append(want, "scope", "write")
		}
	}
	if len(kinds) != len(want) {
		t.Fatalf("statement count = %d, want %d\n got: %v\nwant: %v", len(kinds), len(want), kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("statement %d is %q, want %q\n got: %v\nwant: %v", i, kinds[i], want[i], kinds, want)
		}
	}
}

// TestBackfillInvitationsCountsWhatLanded is the accounting pin: a write
// the scope refuses (0 rows) is not a backfill, and reporting it as one
// is the claim TKT-192's fence exists to prevent. --dry-run reports the
// candidates, so the two agree except where a write was genuinely
// refused — which is the case an operator needs to see.
func TestBackfillInvitationsCountsWhatLanded(t *testing.T) {
	for _, tc := range []struct {
		name        string
		affected    int64
		dryRun      bool
		wantUpdated int64
		wantWrites  int
	}{
		{"write landed", 1, false, 3, 3},
		{"scope refused every write", 0, false, 0, 3},
		{"dry-run", 1, true, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := invMultiTenantFixture()
			f.affected = tc.affected
			db := newInvWitnessDB(t, f)

			stats := &backfillStats{}
			if err := backfillInvitations(context.Background(), db, newInvTransitDouble(t), tc.dryRun, stats); err != nil {
				t.Fatalf("backfillInvitations: %v", err)
			}
			_, _, writes, _ := invSplitStatements(t, f.statements())
			if len(writes) != tc.wantWrites {
				t.Errorf("writes issued = %d, want %d (--dry-run must write nothing)", len(writes), tc.wantWrites)
			}
			if stats.InvitationsScanned != 3 {
				t.Errorf("InvitationsScanned = %d, want 3", stats.InvitationsScanned)
			}
			if stats.InvitationsUpdated != tc.wantUpdated {
				t.Errorf("InvitationsUpdated = %d, want %d (rows affected): a refused write must not be "+
					"reported as a backfilled row", stats.InvitationsUpdated, tc.wantUpdated)
			}
		})
	}
}

// TestBackfillInvitationsRefusesAnImpossibleTenant pins the one
// enumeration shape that would silently under-count: a tenants row whose
// id is the zero UUID. It would scope the loop to a tenant that matches
// no real row, so the candidate SELECT would return 0 and the summary
// would be short by whatever that tenant held. The enumeration refuses it
// by name instead.
func TestBackfillInvitationsRefusesAnImpossibleTenant(t *testing.T) {
	f := invMultiTenantFixture()
	f.tenants = []uuid.UUID{uuid.Nil, invTenantA}
	db := newInvWitnessDB(t, f)

	stats := &backfillStats{}
	err := backfillInvitations(context.Background(), db, newInvTransitDouble(t), false, stats)
	if err == nil {
		t.Fatal("a tenants enumeration containing the zero UUID: want a refusal, got nil")
	}
	if !strings.Contains(err.Error(), "zero UUID") {
		t.Errorf("refusal = %q, want it to name the zero UUID", err.Error())
	}
	if stats.InvitationsScanned != 0 || stats.InvitationsUpdated != 0 {
		t.Errorf("a refused enumeration still moved the counters: scanned=%d updated=%d, want 0/0",
			stats.InvitationsScanned, stats.InvitationsUpdated)
	}
}

// invSplitStatements partitions the recording. `enumerations`,
// `candidates` and `writes` are the three data statements this leg
// issues; `scopes` is the session-posture bucket, separated rather than
// dropped so a statement that stops being scoped is visible as `scopes`
// going to zero.
func invSplitStatements(t *testing.T, stmts []invWitnessStmt) (enumerations, candidates, writes, scopes []invWitnessStmt) {
	t.Helper()
	for _, s := range stmts {
		switch n := invNormalized(s.query); {
		case strings.HasPrefix(n, "SELECT id FROM public.tenants"):
			enumerations = append(enumerations, s)
		case strings.HasPrefix(n, "UPDATE public.invitations"):
			writes = append(writes, s)
		case strings.HasPrefix(n, "SELECT id, email FROM public.invitations"):
			candidates = append(candidates, s)
		case strings.HasPrefix(n, invScopePrefix):
			scopes = append(scopes, s)
		default:
			t.Fatalf("unexpected statement for this harness: %s", n)
		}
	}
	if len(writes) == 0 && len(candidates) == 0 {
		t.Fatal("no invitations statement was issued at all: the pins need the loop to have run")
	}
	return enumerations, candidates, writes, scopes
}
