package providerjourney

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// fakeVerification is the hermetic VerificationWriter: states are
// keyed by tenant+user+role (mirroring the schema-scoped handle —
// the same subject in another tenant is a miss), and every save is
// recorded. SubmitEvidence no longer reads or writes it (ADR-040
// D6); the anonymous tests assert it stays untouched, which is the
// "no memberships row created" bar.
type fakeVerification struct {
	states       map[string]policy.VerificationState
	saved        []savedVerification
	membershipID string
	loadErr      error
	saveErr      error
	loads        int
}

type savedVerification struct {
	tenant, user, role string
	state              policy.VerificationState
}

func newFakeVerification() *fakeVerification {
	return &fakeVerification{
		states:       map[string]policy.VerificationState{},
		membershipID: "membership-1",
	}
}

func verKey(tenant, user, role string) string { return tenant + "\x00" + user + "\x00" + role }

func (f *fakeVerification) LoadVerification(ctx context.Context, _ *bun.DB, userID, role string) (policy.VerificationState, string, error) {
	f.loads++
	if f.loadErr != nil {
		return policy.VerificationState{}, "", f.loadErr
	}
	state, ok := f.states[verKey(tenantOf(ctx), userID, role)]
	if !ok {
		return policy.VerificationState{}, "", ErrVerificationNotInTenant
	}
	return state, f.membershipID, nil
}

func (f *fakeVerification) SaveVerification(ctx context.Context, _ *bun.DB, userID, role string, state policy.VerificationState) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append(f.saved, savedVerification{tenant: tenantOf(ctx), user: userID, role: role, state: state})
	f.states[verKey(tenantOf(ctx), userID, role)] = state
	return nil
}

// pendingRecord is one row of the fake provider_evidence_submissions
// table.
type pendingRecord struct {
	id, key, setKey, status, emailLookup, encryptedEmail string
}

// fakePendingDriver is a hermetic database/sql driver standing in
// for the tenant schema's provider_evidence_submissions table. It
// understands exactly the two statements the handler issues
// (SELECT by submission_key, INSERT of the pending record) and
// keeps an in-memory table, so duplicate and keyless behavior are
// exercised end to end with no infra. Evidence values never reach
// it: the tests assert the recorded insert args carry no value.
type fakePendingDriver struct {
	mu       sync.Mutex
	rows     map[string]pendingRecord
	tokens   map[string]bool
	inserts  int
	queries  []string
	inserted [][]driver.Value
}

type pendingDriver struct{ store *fakePendingDriver }

func (d pendingDriver) Open(string) (driver.Conn, error) {
	return &pendingConn{store: d.store}, nil
}

// pendingDriver also satisfies driver.Connector (sql.OpenDB).
func (d pendingDriver) Connect(context.Context) (driver.Conn, error) {
	return &pendingConn{store: d.store}, nil
}
func (d pendingDriver) Driver() driver.Driver { return d }

type pendingConn struct{ store *fakePendingDriver }

func (c *pendingConn) Prepare(query string) (driver.Stmt, error) {
	return &pendingStmt{store: c.store, query: query}, nil
}
func (c *pendingConn) Close() error              { return nil }
func (c *pendingConn) Begin() (driver.Tx, error) { return nil, errors.New("fake: no tx") }

type pendingStmt struct {
	store *fakePendingDriver
	query string
}

func (s *pendingStmt) Close() error  { return nil }
func (s *pendingStmt) NumInput() int { return -1 }

type fakeResult struct{ n int64 }

func (r fakeResult) LastInsertId() (int64, error) { return 0, errors.New("fake: no last insert id") }
func (r fakeResult) RowsAffected() (int64, error) { return r.n, nil }

func (s *pendingStmt) Exec(args []driver.Value) (driver.Result, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	s.store.queries = append(s.store.queries, s.query)
	if !strings.Contains(s.query, "INSERT") {
		return nil, fmt.Errorf("fake: unexpected Exec query: %s", s.query)
	}
	s.store.inserts++
	// Bun's pgdialect formats values into the query string itself,
	// so the driver receives no args: parse the VALUES literals
	// (in the explicit Column order) back out.
	vals := quotedLiterals(s.query)
	if len(vals) < 6 {
		return nil, fmt.Errorf("fake: cannot parse insert values from %q", s.query)
	}
	s.store.inserted = append(s.store.inserted, []driver.Value{vals[0], vals[1], vals[2], vals[3], vals[4], vals[5]})
	s.store.rows[vals[1]] = pendingRecord{id: vals[0], key: vals[1], setKey: vals[2], status: vals[3], emailLookup: vals[4], encryptedEmail: vals[5]}
	return fakeResult{n: 1}, nil
}

// quotedLiterals extracts the single-quoted string literals from a
// bun-formatted query, in order, undoing ” escaping.
func quotedLiterals(query string) []string {
	var out []string
	rest := query
	for {
		start := strings.Index(rest, "'")
		if start < 0 {
			return out
		}
		rest = rest[start+1:]
		var b strings.Builder
		for {
			end := strings.Index(rest, "'")
			if end < 0 {
				return out
			}
			b.WriteString(rest[:end])
			if strings.HasPrefix(rest[end:], "''") {
				b.WriteString("'")
				rest = rest[end+2:]
				continue
			}
			rest = rest[end+1:]
			break
		}
		out = append(out, b.String())
	}
}

func (s *pendingStmt) Query(args []driver.Value) (driver.Rows, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	s.store.queries = append(s.store.queries, s.query)
	if !strings.Contains(s.query, "SELECT") {
		return nil, fmt.Errorf("fake: unexpected Query query: %s", s.query)
	}
	key := ""
	if idx := strings.Index(s.query, "submission_key = "); idx >= 0 {
		if vals := quotedLiterals(s.query[idx:]); len(vals) > 0 {
			key = vals[0]
		}
	}
	// The released-outcome lookup reads provider_redemption_tokens
	// by submission_key: a minted token row is the recorded proof
	// that the key's submission was auto-released (its pending row
	// was hard-deleted). The fake's fake send hook registers here.
	if strings.Contains(s.query, "provider_redemption_tokens") {
		if s.store.tokens[key] {
			return &pendingRows{cols: []string{"submission_key"}, rows: [][]driver.Value{{key}}}, nil
		}
		return &pendingRows{cols: []string{"submission_key"}, rows: nil}, nil
	}
	rec, ok := s.store.rows[key]
	var rows [][]driver.Value
	if ok {
		rows = [][]driver.Value{{rec.id, rec.key, rec.setKey, rec.status}}
	}
	return &pendingRows{cols: []string{"id", "submission_key", "requirement_set_key", "status"}, rows: rows}, nil
}

type pendingRows struct {
	cols []string
	rows [][]driver.Value
	pos  int
}

func (r *pendingRows) Columns() []string { return r.cols }
func (r *pendingRows) Close() error      { return nil }
func (r *pendingRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.pos])
	r.pos++
	return nil
}

// newFakePending returns a fresh in-memory pending store plus an
// OpenTenant opener over it. Each opener call returns a new bun
// handle (the handler closes its handle), all sharing the store.
func newFakePending(t *testing.T) (*fakePendingDriver, func(string) (*bun.DB, error), *[]string) {
	t.Helper()
	store := &fakePendingDriver{rows: map[string]pendingRecord{}, tokens: map[string]bool{}}
	var opened []string
	opener := func(tenantID string) (*bun.DB, error) {
		opened = append(opened, tenantID)
		sqldb := sql.OpenDB(pendingDriver{store: store})
		return bun.NewDB(sqldb, pgdialect.New()), nil
	}
	return store, opener, &opened
}

// evidenceSvc wires a Service for the anonymous slice: the
// Verification seam is the (asserted-untouched) fake, Engine is
// real, OpenTenant is the caller's opener.
// fakeSeal records the normalized email it received and returns
// deterministic tag + ciphertext (never containing the plaintext).
type fakeSeal struct {
	calls []string
	err   error
}

func (f *fakeSeal) fn() func(ctx context.Context, email string) (string, string, error) {
	return func(_ context.Context, email string) (string, string, error) {
		f.calls = append(f.calls, email)
		if f.err != nil {
			return "", "", f.err
		}
		return "hmac-tag", "vault:v1:fake-ciphertext", nil
	}
}

func evidenceSvc(f *fakeStore, v *fakeVerification, opener func(string) (*bun.DB, error)) *Service {
	return evidenceSvcSeal(f, v, opener, &fakeSeal{})
}

func evidenceSvcSealIndustry(f *fakeStore, v *fakeVerification, opener func(string) (*bun.DB, error), seal *fakeSeal, reader *fakeIndustryReader) *Service {
	return NewService(Deps{
		Store:          f,
		Subject:        f,
		Verification:   v,
		Engine:         policy.NewEngine(),
		OpenTenant:     opener,
		SealEmail:      seal.fn(),
		TenantIndustry: reader,
	})
}

func evidenceSvcSeal(f *fakeStore, v *fakeVerification, opener func(string) (*bun.DB, error), seal *fakeSeal) *Service {
	return evidenceSvcSealIndustry(f, v, opener, seal, &fakeIndustryReader{industry: "general"})
}

const testEmail = "Applicant@Example.COM"
const testEmailNormalized = "applicant@example.com"

// validBundle satisfies the resolved list for the platform default
// vertical (the business triple).
func validBundle() map[string]string {
	return map[string]string{
		"business_registration":        "reg-123",
		"registering_authority":        "authority",
		"registered_practitioner_name": "Pat Practitioner",
	}
}

const (
	anonTenantA = "11111111-1111-1111-1111-111111111111"
	anonTenantB = "22222222-2222-2222-2222-222222222222"
)

// anonymousCtx builds the context the interceptor attaches for an
// anonymous SubmitEvidence call: TenantContext{UserID:"",
// Roles:[]} plus the caller's incoming metadata on top.
func anonymousCtx(tenantID string, mdPairs ...string) context.Context {
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:    "",
		TenantID:  tenantID,
		Roles:     []authz.Role{},
		RequestID: "req-1",
	})
	if len(mdPairs) > 0 {
		ctx = metadata.NewIncomingContext(ctx, metadata.Pairs(mdPairs...))
	}
	return ctx
}

func assertMembershipUntouched(t *testing.T, v *fakeVerification) {
	t.Helper()
	if v.loads != 0 || len(v.saved) != 0 {
		t.Errorf("verification seam loads=%d saves=%d, want zero writes (no memberships row)", v.loads, len(v.saved))
	}
}

// AC1 — Anonymous happy path: x-tenant-id metadata and no bearer
// succeeds, the pending row has status pending_review, and no
// memberships row is created.
func TestSubmitEvidenceAnonymousHappyPath(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, opened := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	ctx := anonymousCtx(anonTenantA, "x-tenant-id", anonTenantA)
	resp, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("SubmitEvidence: %v", err)
	}
	if resp.GetSubmissionId() == "" {
		t.Fatal("response id is empty, want the pending record id")
	}
	if len(*opened) != 1 || (*opened)[0] != anonTenantA {
		t.Errorf("OpenTenant tenants = %v, want [%s]", *opened, anonTenantA)
	}
	if store.inserts != 1 {
		t.Fatalf("inserts = %d, want exactly 1 pending record", store.inserts)
	}
	rec := store.rows[store.inserted[0][1].(string)]
	if rec.status != "pending_review" {
		t.Errorf("pending status = %q, want pending_review", rec.status)
	}
	if rec.id != resp.GetSubmissionId() {
		t.Errorf("stored id = %q, response id = %q, want equal", rec.id, resp.GetSubmissionId())
	}
	assertMembershipUntouched(t, v)
}

// AC2 — Absent tenant fails closed: the generic miss shape with
// no tenant context attached.
func TestSubmitEvidenceAbsentTenantFailsClosed(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	_, err := s.SubmitEvidence(context.Background(), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("absent-tenant code = %v, want NotFound (generic miss)", status.Code(err))
	}
	if status.Convert(err).Message() != "not found" {
		t.Errorf("absent-tenant message = %q, want %q", status.Convert(err).Message(), "not found")
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes with no tenancy", store.inserts)
	}
	assertMembershipUntouched(t, v)
}

// AC3 — Unresolvable tenant fails closed: the generic miss shape
// with no tenant context attached. A tenant id that is not a
// UUID cannot be the tenant the gateway resolved, so the handler
// fails closed exactly like the absent case.
func TestSubmitEvidenceUnresolvableTenantFailsClosed(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	ctx := anonymousCtx("not-a-tenant-uuid")
	_, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("unresolvable-tenant code = %v, want NotFound (generic miss)", status.Code(err))
	}
	if status.Convert(err).Message() != "not found" {
		t.Errorf("unresolvable-tenant message = %q, want %q (byte-identical to the absent case)", status.Convert(err).Message(), "not found")
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes with unresolvable tenancy", store.inserts)
	}
	assertMembershipUntouched(t, v)
}

// AC5 — Spoof refused: each of the four enumerated surfaces
// declaring a tenant is refused INVALID_ARGUMENT. Surfaces (3)
// gRPC metadata keys and (4) evidence-map keys are checked
// directly by Core; (1) REST body members and (2) HTTP headers
// reach Core only in translated form (as metadata keys / evidence
// keys — the gateway refuses the raw forms before forwarding,
// TKT-331c), so each subtest carries the surface's translated
// representation. (TKT-332: the former surface-4 slug-metadata
// case is deleted — the slug is now the legitimate gateway-set
// tenancy carrier, not a spoof surface.)
func TestSubmitEvidenceSpoofTenantRefused(t *testing.T) {
	cases := []struct {
		name string
		ctx  context.Context
		req  *providerv1.SubmitEvidenceRequest
	}{
		{"surface 1 REST body member tenant_id", anonymousCtx(anonTenantA),
			&providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: withKey(validBundle(), "tenant_id", anonTenantB)}},
		{"surface 2 HTTP header tenant_id", anonymousCtx(anonTenantA, "tenant_id", anonTenantB),
			&providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()}},
		{"surface 3 gRPC metadata tenantId", anonymousCtx(anonTenantA, "tenantid", anonTenantB),
			&providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()}},
		{"surface 4 evidence key tenantSlug", anonymousCtx(anonTenantA),
			&providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: withKey(validBundle(), "tenantSlug", anonTenantB)}},
	}
	for _, tc := range cases {
		f := seededFake()
		v := newFakeVerification()
		store, opener, _ := newFakePending(t)
		s := evidenceSvc(f, v, opener)

		_, err := s.SubmitEvidence(tc.ctx, tc.req)
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%s code = %v, want InvalidArgument (spoof refusal)", tc.name, status.Code(err))
		}
		if store.inserts != 0 {
			t.Errorf("%s: inserts = %d, want zero writes on spoof refusal", tc.name, store.inserts)
		}
		assertMembershipUntouched(t, v)
	}
}

func withKey(bundle map[string]string, key, value string) map[string]string {
	out := make(map[string]string, len(bundle)+1)
	for k, v := range bundle {
		out[k] = v
	}
	out[key] = value
	return out
}

// AC6 — Duplicate idempotent: a second submission with the same
// key returns the same id with byte-identical response shape.
func TestSubmitEvidenceDuplicateIdempotent(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	ctx := anonymousCtx(anonTenantA, "x-tenant-id", anonTenantA, "x-idempotency-key", "key-abc")
	first, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("first SubmitEvidence: %v", err)
	}
	second, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("second SubmitEvidence: %v", err)
	}
	if first.GetSubmissionId() != second.GetSubmissionId() {
		t.Errorf("duplicate id = %q, first id = %q, want the same id (idempotent return)", second.GetSubmissionId(), first.GetSubmissionId())
	}
	if store.inserts != 1 {
		t.Errorf("inserts = %d, want exactly 1 (the duplicate must not mint a second row)", store.inserts)
	}
	assertMembershipUntouched(t, v)
}

func TestSubmitEvidenceKeylessAlwaysMintsNew(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	ctx := anonymousCtx(anonTenantA)
	first, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("first SubmitEvidence: %v", err)
	}
	second, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("second SubmitEvidence: %v", err)
	}
	if first.GetSubmissionId() == second.GetSubmissionId() {
		t.Errorf("keyless ids equal (%q), want a fresh row per keyless submission", first.GetSubmissionId())
	}
	if store.inserts != 2 {
		t.Errorf("inserts = %d, want 2 (keyless always mints new)", store.inserts)
	}
}

func TestSubmitEvidenceRejectsUnknownAndMissingKeys(t *testing.T) {
	cases := []struct {
		name   string
		bundle map[string]string
	}{
		{"unknown key", map[string]string{
			"business_registration":        "reg-123",
			"registering_authority":        "authority",
			"registered_practitioner_name": "Pat Practitioner",
			"license_number":               "L-1",
		}},
		{"missing required key", map[string]string{
			"business_registration": "reg-123",
			"registering_authority": "authority",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := seededFake()
			v := newFakeVerification()
			store, opener, _ := newFakePending(t)
			s := evidenceSvc(f, v, opener)

			_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: tc.bundle})
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("%s code = %v, want InvalidArgument", tc.name, status.Code(err))
			}
			if store.inserts != 0 {
				t.Errorf("inserts = %d, want zero writes on invalid bundle", store.inserts)
			}
			assertMembershipUntouched(t, v)
		})
	}
}

func TestSubmitEvidenceStoresNoEvidenceValue(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	if _, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()}); err != nil {
		t.Fatalf("SubmitEvidence: %v", err)
	}
	// The handler + writer sources carry no evidence_ref
	// identifier anywhere.
	for _, file := range []string{"evidence.go", "bun_verification.go"} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		forbidden := "evidence" + "_ref"
		if strings.Contains(strings.ToLower(string(body)), forbidden) {
			t.Errorf("%s contains the forbidden identifier", file)
		}
	}
	// And the persisted row carries no evidence value: the insert
	// args are exactly (id, submission_key, requirement_set_key,
	// status, email_lookup, encrypted_email).
	if len(store.inserted) != 1 {
		t.Fatalf("inserted = %d, want 1", len(store.inserted))
	}
	args := store.inserted[0]
	if len(args) != 6 {
		t.Fatalf("insert args = %v, want exactly 6 columns", args)
	}
	for _, arg := range args {
		if s, ok := arg.(string); ok && strings.Contains(s, testEmailNormalized) {
			t.Errorf("insert carried plaintext email %q", s)
		}
	}
	for _, value := range validBundle() {
		for _, arg := range args {
			if s, ok := arg.(string); ok && s == value {
				t.Errorf("insert carried evidence value %q — values are validated and discarded, never stored", value)
			}
		}
	}
}

func TestSubmitEvidenceIsTenantScoped(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, opened := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	// The same anonymous caller arriving through tenancy B gets
	// its own pending row under B's handle — never a read or
	// write against tenancy A's.
	if _, err := s.SubmitEvidence(anonymousCtx(anonTenantB), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()}); err != nil {
		t.Fatalf("SubmitEvidence B: %v", err)
	}
	if len(*opened) != 1 || (*opened)[0] != anonTenantB {
		t.Errorf("OpenTenant tenants = %v, want [%s]", *opened, anonTenantB)
	}
	if store.inserts != 1 {
		t.Errorf("inserts = %d, want 1 under tenancy B", store.inserts)
	}
	assertMembershipUntouched(t, v)
}

func TestSubmitEvidenceNoTokenAttachesNowhere(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, opened := newFakePending(t)
	s := evidenceSvc(f, v, opener)

	// No interceptor tenancy: the generic denial, no opener, no
	// insert — nothing attaches to any (ind_ or tenant) scope and
	// no verification state is written.
	_, err := s.SubmitEvidence(context.Background(), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("no-token SubmitEvidence code = %v, want NotFound (generic miss)", status.Code(err))
	}
	if len(*opened) != 0 || store.inserts != 0 {
		t.Errorf("opened=%v inserts=%d, want zero writes with no tenancy", *opened, store.inserts)
	}
	assertMembershipUntouched(t, v)
}

// AC4 — Happy path seals and populates both columns: the fake
// seal received the normalized (not raw) email, the row carries
// the fake tag + ciphertext, and the plaintext appears nowhere
// in the stored row.
func TestSubmitEvidenceSealsEmail(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{}
	s := evidenceSvcSeal(f, v, opener, seal)

	resp, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: "  Applicant@Example.COM  ", Evidence: validBundle()})
	if err != nil {
		t.Fatalf("SubmitEvidence: %v", err)
	}
	if resp.GetSubmissionId() == "" {
		t.Fatal("response id is empty")
	}
	if len(seal.calls) != 1 || seal.calls[0] != testEmailNormalized {
		t.Fatalf("seal calls = %v, want exactly [%q] (normalized, not raw)", seal.calls, testEmailNormalized)
	}
	if store.inserts != 1 {
		t.Fatalf("inserts = %d, want 1", store.inserts)
	}
	args := store.inserted[0]
	if len(args) != 6 {
		t.Fatalf("insert args = %v, want exactly 6 columns", args)
	}
	if args[4] != "hmac-tag" {
		t.Errorf("email_lookup = %v, want the fake tag", args[4])
	}
	cipher := fmt.Sprintf("%v", args[5])
	if cipher != "vault:v1:fake-ciphertext" && !strings.Contains(cipher, "7661756c74") {
		t.Errorf("encrypted_email = %v, want the fake ciphertext", args[5])
	}
	for _, arg := range args {
		str := fmt.Sprintf("%v", arg)
		if strings.Contains(str, testEmailNormalized) || strings.Contains(str, testEmail) {
			t.Errorf("stored row carries plaintext email in %v", arg)
		}
	}
	assertMembershipUntouched(t, v)
}

// AC5 — Blank email fails closed: INVALID_ARGUMENT
// "email is required", zero inserts, zero seal calls.
func TestSubmitEvidenceRejectsBlankEmail(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{}
	s := evidenceSvcSeal(f, v, opener, seal)

	_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: "   ", Evidence: validBundle()})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("blank-email code = %v, want InvalidArgument", status.Code(err))
	}
	if status.Convert(err).Message() != "email is required" {
		t.Errorf("blank-email message = %q, want %q", status.Convert(err).Message(), "email is required")
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes on blank email", store.inserts)
	}
	if len(seal.calls) != 0 {
		t.Errorf("seal calls = %v, want zero", seal.calls)
	}
}

// AC6 — Malformed email fails closed: INVALID_ARGUMENT
// "email is invalid", zero inserts, zero seal calls.
func TestSubmitEvidenceRejectsMalformedEmail(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{}
	s := evidenceSvcSeal(f, v, opener, seal)

	_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: "not-an-email", Evidence: validBundle()})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("malformed-email code = %v, want InvalidArgument", status.Code(err))
	}
	if status.Convert(err).Message() != "email is invalid" {
		t.Errorf("malformed-email message = %q, want %q", status.Convert(err).Message(), "email is invalid")
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes on malformed email", store.inserts)
	}
	if len(seal.calls) != 0 {
		t.Errorf("seal calls = %v, want zero", seal.calls)
	}
}

// AC7 — Seal failure fails closed: UNAVAILABLE, zero inserts.
func TestSubmitEvidenceSealFailureFailsClosed(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{err: errors.New("fake: transit down")}
	s := evidenceSvcSeal(f, v, opener, seal)

	_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("seal-failure code = %v, want Unavailable", status.Code(err))
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes on seal failure", store.inserts)
	}
	if len(seal.calls) != 1 {
		t.Errorf("seal calls = %v, want exactly 1 attempt", seal.calls)
	}
}

// AC8 — Nil seal seam fails closed: UNAVAILABLE, zero inserts.
func TestSubmitEvidenceNilSealFailsClosed(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := NewService(Deps{
		Store:          f,
		Subject:        f,
		Verification:   v,
		Engine:         policy.NewEngine(),
		OpenTenant:     opener,
		SealEmail:      nil,
		TenantIndustry: &fakeIndustryReader{industry: "general"},
	})

	_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("nil-seal code = %v, want Unavailable", status.Code(err))
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes with nil SealEmail", store.inserts)
	}
}

// AC9 — Duplicate keyed re-submission does not re-seal: same
// id, zero seal calls on the duplicate, exactly 1 total.
func TestSubmitEvidenceDuplicateDoesNotReseal(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{}
	s := evidenceSvcSeal(f, v, opener, seal)

	ctx := anonymousCtx(anonTenantA, "x-tenant-id", anonTenantA, "x-idempotency-key", "key-seal")
	first, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("first SubmitEvidence: %v", err)
	}
	callsAfterFirst := len(seal.calls)
	second, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("second SubmitEvidence: %v", err)
	}
	if first.GetSubmissionId() != second.GetSubmissionId() {
		t.Errorf("duplicate id = %q, first id = %q, want the same id", second.GetSubmissionId(), first.GetSubmissionId())
	}
	if len(seal.calls)-callsAfterFirst != 0 {
		t.Errorf("duplicate sealed %d times, want zero", len(seal.calls)-callsAfterFirst)
	}
	if len(seal.calls) != 1 {
		t.Errorf("total seal calls = %d, want exactly 1 across first insert plus duplicate", len(seal.calls))
	}
	if store.inserts != 1 {
		t.Errorf("inserts = %d, want exactly 1", store.inserts)
	}
}

// TestSubmitEvidenceTutoringEmptySucceeds — unregulated (empty
// tutoring) POST with no evidence succeeds via the automatic
// release: the pending record is created, email sealed, then
// consumed inline (membership verified + provider active). The
// release assertions live in auto_release_test.go
// (TestSubmitEvidenceTutoringAutoReleases); this test keeps the
// intake-side bars (seal + response id).
func TestSubmitEvidenceTutoringEmptySucceeds(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, opened := newFakePending(t)
	seal := &fakeSeal{}
	reader := &fakeIndustryReader{industry: "tutoring"}
	s := evidenceSvcSealIndustry(f, v, opener, seal, reader)
	s.deps.AutoRelease = newFakeAutoRelease(store)

	resp, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	if err != nil {
		t.Fatalf("SubmitEvidence tutoring empty: %v", err)
	}
	if resp.GetSubmissionId() == "" {
		t.Fatal("response id is empty, want the consumed record id")
	}
	if store.inserts != 1 {
		t.Fatalf("inserts = %d, want exactly 1 pending record (created then consumed)", store.inserts)
	}
	if len(store.rows) != 0 {
		t.Errorf("pending rows = %d, want 0 (consumed by the automatic release)", len(store.rows))
	}
	if len(seal.calls) != 1 || seal.calls[0] != testEmailNormalized {
		t.Fatalf("seal calls = %v, want exactly [%q]", seal.calls, testEmailNormalized)
	}
	if len(*opened) != 1 || (*opened)[0] != anonTenantA {
		t.Errorf("OpenTenant tenants = %v, want [%s]", *opened, anonTenantA)
	}
}

// TestSubmitEvidenceUnknownTenancyGenericDeny — an unresolvable
// industry (unknown tenant) keeps the generic NOT_FOUND deny,
// zero inserts, zero seals.
func TestSubmitEvidenceUnknownTenancyGenericDeny(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{}
	reader := &fakeIndustryReader{err: errors.New("row missing")}
	s := evidenceSvcSealIndustry(f, v, opener, seal, reader)

	_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("unknown-tenancy code = %v, want NotFound", status.Code(err))
	}
	if status.Convert(err).Message() != "not found" {
		t.Errorf("unknown-tenancy message = %q, want %q", status.Convert(err).Message(), "not found")
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes", store.inserts)
	}
	if len(seal.calls) != 0 {
		t.Errorf("seal calls = %v, want zero", seal.calls)
	}
	assertMembershipUntouched(t, v)
}
