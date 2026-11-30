package authz

// TKT-416e: hermetic proof of the durable session-row write path and the
// committed-state family adapter. Every test runs with fakes: no DSN, no
// venue, no service. The validated refresh branch is driven through the
// same ExchangeAssertionRefresh seam TKT-416a owns.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// authSessionTestDirectory is the F3 id-keyed door's fake: it reports the
// row's own slug/schema so ResolveTenantChannelByID performs its real F3
// cross-check, and it never accepts a caller-supplied schema.
type authSessionTestDirectory struct {
	id     uuid.UUID
	slug   string
	schema string
	err    error
}

func (d authSessionTestDirectory) ResolveTenant(context.Context, string, ...string) (TenantResolution, error) {
	return TenantResolution{}, ErrEnrollmentDenied
}

func (d authSessionTestDirectory) ResolveTenantByID(_ context.Context, id uuid.UUID) (TenantResolution, error) {
	if d.err != nil {
		return TenantResolution{}, d.err
	}
	if id != d.id {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	return TenantResolution{ID: d.id, Slug: d.slug, SchemaName: d.schema}, nil
}

// authSessionTxRecorder records the fail-closed statement order without a
// handle. The production tx constructor issues SET LOCAL first; the fake
// begin function below does the same so the order is asserted end to end.
type authSessionTxRecorder struct {
	calls     []string
	current   string
	schema    string
	upsertErr error
	rows      []AuthSessionRow
}

func (r *authSessionTxRecorder) SetSearchPath(_ context.Context, schema string) error {
	r.calls = append(r.calls, "set:"+schema)
	return nil
}

func (r *authSessionTxRecorder) CurrentSchema(context.Context) (string, error) {
	r.calls = append(r.calls, "current_schema")
	return r.current, nil
}

func (r *authSessionTxRecorder) Upsert(_ context.Context, row AuthSessionRow) error {
	r.calls = append(r.calls, "upsert")
	if r.upsertErr != nil {
		return r.upsertErr
	}
	r.rows = append(r.rows, row)
	return nil
}

func (r *authSessionTxRecorder) Commit() error {
	r.calls = append(r.calls, "commit")
	return nil
}

func (r *authSessionTxRecorder) Close() error {
	r.calls = append(r.calls, "close")
	return nil
}

func (r *authSessionTxRecorder) callString() string {
	out := ""
	for _, c := range r.calls {
		if out != "" {
			out += ","
		}
		out += c
	}
	return out
}

func refreshCfgWithWriter(f *refreshFixture, w AuthSessionWriter) RefreshExchangeConfig {
	cfg := f.cfg()
	cfg.Writer = w
	return cfg
}

func rotateWithWriter(t *testing.T, f *refreshFixture, raw string, cfg RefreshExchangeConfig) *RefreshExchangeResult {
	t.Helper()
	res, err := ExchangeAssertionRefresh(context.Background(), raw, cfg, f.ex, f.mint, f.repo)
	if err != nil {
		t.Fatalf("ExchangeAssertionRefresh: %v", err)
	}
	if res == nil || res.AccessToken == "" || res.RefreshToken == "" || res.Claims == nil {
		t.Fatal("rotation returned an incomplete pair")
	}
	return res
}

func rotatedClaimsFor(t *testing.T, f *refreshFixture, res *RefreshExchangeResult) *Claims {
	t.Helper()
	claims, err := ValidateClaims(res.RefreshToken, f.validate)
	if err != nil {
		t.Fatalf("ValidateClaims(rotated refresh): %v", err)
	}
	return claims
}

func authSessionTestRow(sid, family string, expiry int64) AuthSessionRow {
	return AuthSessionRow{
		SessionID:       sid,
		Sub:             "tenant-local-sub",
		RefreshFamilyID: family,
		ExpiresAt:       time.Unix(expiry, 0).UTC(),
	}
}

// TestAuthSessionRowWrittenOnRememberedMint is the live-defect carrier:
// a remembered mint/rotation produces exactly one row in the durable fake
// auth_sessions store, keyed by the minted sid, not merely a writer call.
func TestAuthSessionRowWrittenOnRememberedMint(t *testing.T) {
	f := newRefreshFixture(t)
	w := newMemoryAuthSessionWriter()
	cfg := refreshCfgWithWriter(f, w)

	raw := f.mintRefresh(t, "sess-write-mint", "family-write-mint", "jti-write-mint-1")
	res := rotateWithWriter(t, f, raw, cfg)
	rotated := rotatedClaimsFor(t, f, res)

	key := rotated.Subject + "|" + rotated.SessionID
	row, ok := w.rows[key]
	if !ok {
		t.Fatalf("no durable row for %q; rows = %v", key, w.rows)
	}
	if w.writes != 1 {
		t.Fatalf("writes = %d, want exactly one", w.writes)
	}
	if row.SessionID != "sess-write-mint" || row.Sub != rotated.Subject {
		t.Fatalf("row identity = (%q, %q), want (%q, %q)", row.SessionID, row.Sub, "sess-write-mint", rotated.Subject)
	}
	if row.RefreshFamilyID != "family-write-mint" {
		t.Fatalf("row family = %q, want family-write-mint", row.RefreshFamilyID)
	}
	if !row.ExpiresAt.Equal(time.Unix(rotated.Expiry, 0).UTC()) {
		t.Fatalf("row expiry = %v, want credential expiry %v", row.ExpiresAt, rotated.Expiry)
	}
}

// TestAuthSessionRowUpsertedOnRotation rotates twice and proves the second
// accepted mint updates the SAME (sub, session_id) row rather than adding
// a duplicate.
func TestAuthSessionRowUpsertedOnRotation(t *testing.T) {
	f := newRefreshFixture(t)
	w := newMemoryAuthSessionWriter()
	cfg := refreshCfgWithWriter(f, w)

	first := f.mintRefresh(t, "sess-rotate-row", "family-rotate-row", "jti-rotate-row-1")
	res1 := rotateWithWriter(t, f, first, cfg)
	res2 := rotateWithWriter(t, f, res1.RefreshToken, cfg)
	rotated := rotatedClaimsFor(t, f, res2)

	if w.writes != 2 {
		t.Fatalf("writes = %d, want one per accepted rotation", w.writes)
	}
	if len(w.rows) != 1 {
		t.Fatalf("rows = %d, want one row for (sub, session_id)", len(w.rows))
	}
	row := w.rows[rotated.Subject+"|"+rotated.SessionID]
	if row.SessionID != "sess-rotate-row" {
		t.Fatalf("rotated row sid = %q, want sess-rotate-row", row.SessionID)
	}
	if row.RefreshFamilyID != "family-rotate-row" {
		t.Fatalf("rotated row family = %q, want family-rotate-row", row.RefreshFamilyID)
	}
	if !row.ExpiresAt.Equal(time.Unix(rotated.Expiry, 0).UTC()) {
		t.Fatalf("rotated row expiry = %v, want %v", row.ExpiresAt, rotated.Expiry)
	}
}

// TestFamilyRevokeSurvivesRestart discards the adapter (and every in-memory
// tracker) and rebuilds it over the committed backend, then revokes every
// member from that fresh adapter.
func TestFamilyRevokeSurvivesRestart(t *testing.T) {
	f := newRefreshFixture(t)
	backend := newMemoryRefreshFamilyBackend()
	expiry := f.now.Add(f.mint.TTL).Unix()
	clock := func() int64 { return f.now.Unix() }

	first := NewDurableRefreshFamily("tenant_acme", backend)
	first.SetClock(clock)
	first.Record("jti-restart-1", "family-restart", "sid-restart-a", expiry)
	backend.seedSession("family-restart", "sid-restart-b")
	if got := first.FamilyOf("jti-restart-1"); got != "family-restart" {
		t.Fatalf("pre-restart FamilyOf = %q, want family-restart", got)
	}

	// Simulated restart: no in-memory tracker survives; only committed
	// bindings and committed auth_sessions rows remain.
	restarted := NewDurableRefreshFamily("tenant_acme", backend)
	restarted.SetClock(clock)
	members := restarted.Members("family-restart")
	want := []string{"sid-restart-a", "sid-restart-b"}
	if len(members) != len(want) {
		t.Fatalf("members after restart = %v, want %v", members, want)
	}
	for i := range want {
		if members[i] != want[i] {
			t.Fatalf("members after restart = %v, want %v", members, want)
		}
	}
	if got := restarted.FamilyOf("jti-restart-1"); got != "family-restart" {
		t.Fatalf("post-restart FamilyOf = %q, want family-restart", got)
	}
	if got := restarted.FamilyOf("jti-unknown"); got != "" {
		t.Fatalf("unknown jti family = %q, want empty (fail closed)", got)
	}

	denied := NewDenylist()
	revokeRefreshFamily(restarted, denied, "family-restart", expiry)
	for _, sid := range want {
		if !denied.IsRevoked(sid) {
			t.Errorf("family member %s was not revoked from committed state", sid)
		}
	}
}

// TestAuthSessionRowUsesValidatedCredentialFields proves provenance and
// that the nullable hints are informational only: changing them cannot
// change an authorization decision.
func TestAuthSessionRowUsesValidatedCredentialFields(t *testing.T) {
	f := newRefreshFixture(t)
	w := newMemoryAuthSessionWriter()
	ua, ip := "informational-agent", "informational-address"
	cfg := refreshCfgWithWriter(f, w)
	cfg.UserAgent = &ua
	cfg.LastIP = &ip

	raw := f.mintRefresh(t, "sess-fields", "family-fields", "jti-fields-1")
	res := rotateWithWriter(t, f, raw, cfg)
	rotated := rotatedClaimsFor(t, f, res)
	row := w.rows[rotated.Subject+"|"+rotated.SessionID]
	if row.SessionID != rotated.SessionID || row.Sub != rotated.Subject {
		t.Fatalf("row identity (%q, %q) != validated credential (%q, %q)", row.SessionID, row.Sub, rotated.SessionID, rotated.Subject)
	}
	if row.RefreshFamilyID != rotated.RefreshFamilyID {
		t.Fatalf("row family %q != validated family %q", row.RefreshFamilyID, rotated.RefreshFamilyID)
	}
	if !row.ExpiresAt.Equal(time.Unix(rotated.Expiry, 0).UTC()) {
		t.Fatalf("row expiry %v != validated expiry %v", row.ExpiresAt, rotated.Expiry)
	}
	if row.UserAgent == nil || *row.UserAgent != ua || row.LastIP == nil || *row.LastIP != ip {
		t.Fatalf("informational hints were not copied into columns: %+v", row)
	}

	// No authorization predicate reads the hint columns: removing both
	// hints and rotating again still succeeds, and the sid stays clean.
	cfg.UserAgent = nil
	cfg.LastIP = nil
	res2 := rotateWithWriter(t, f, res.RefreshToken, cfg)
	next := rotatedClaimsFor(t, f, res2)
	if SessionRevoked(next, f.denied) {
		t.Fatal("changing informational hints changed the revocation decision")
	}
	if hintRow := w.rows[next.Subject+"|"+next.SessionID]; hintRow.UserAgent != nil || hintRow.LastIP != nil {
		t.Fatalf("nullable hints must stay nullable: %+v", hintRow)
	}
}

// TestAuthSessionWriteDeniesOnStoreError covers both error-deny seams:
// the injected memory writer fails inside the validated branch, and the
// production writer's tenant transaction fails at the upsert.
func TestAuthSessionWriteDeniesOnStoreError(t *testing.T) {
	f := newRefreshFixture(t)
	w := newMemoryAuthSessionWriter()
	w.setFail(errors.New("store unavailable"))
	cfg := refreshCfgWithWriter(f, w)
	raw := f.mintRefresh(t, "sess-deny-store", "family-deny-store", "jti-deny-store-1")

	res, err := ExchangeAssertionRefresh(context.Background(), raw, cfg, f.ex, f.mint, f.repo)
	expectRefreshDenied(t, err)
	if res != nil {
		t.Fatal("store failure returned a mint result")
	}
	if w.writes != 0 {
		t.Fatalf("writes = %d, want none on store failure", w.writes)
	}

	id := uuid.New()
	rec := &authSessionTxRecorder{current: "tenant_acme", upsertErr: errors.New("write failed")}
	writer := &pgAuthSessionWriter{
		dsn:     "hermetic-dsn",
		tenants: authSessionTestDirectory{id: id, slug: "acme", schema: "tenant_acme"},
		begin: func(ctx context.Context, _, schema string, _ func(string, string) (*bun.DB, error)) (authSessionTenantTx, error) {
			if err := rec.SetSearchPath(ctx, schema); err != nil {
				return nil, err
			}
			return rec, nil
		},
	}
	err = writer.Upsert(context.Background(),
		AuthSessionScope{TenantID: id.String()},
		authSessionTestRow("sess-prod-deny", "family-prod-deny", f.now.Add(f.mint.TTL).Unix()))
	if !errors.Is(err, ErrAuthSessionWriteDenied) {
		t.Fatalf("production writer error = %v, want ErrAuthSessionWriteDenied", err)
	}
	if rec.callString() != "set:tenant_acme,current_schema,upsert,close" {
		t.Fatalf("statement order = %q, want no commit on store error", rec.callString())
	}
}

// TestAuthSessionWriteUsesResolvedTenantChannel proves the channel comes
// from the F3 id-keyed resolver, the schema is used first in SET LOCAL
// search_path, current_schema() is verified before the write, and a
// mismatch or an unresolvable id denies without an upsert.
func TestAuthSessionWriteUsesResolvedTenantChannel(t *testing.T) {
	f := newRefreshFixture(t)
	id := uuid.New()
	var begunSchema, begunDSN string
	rec := &authSessionTxRecorder{current: "tenant_acme"}
	writer := &pgAuthSessionWriter{
		dsn:     "hermetic-dsn",
		tenants: authSessionTestDirectory{id: id, slug: "acme", schema: "tenant_acme"},
		begin: func(ctx context.Context, dsn, schema string, _ func(string, string) (*bun.DB, error)) (authSessionTenantTx, error) {
			begunDSN, begunSchema = dsn, schema
			if err := rec.SetSearchPath(ctx, schema); err != nil {
				return nil, err
			}
			return rec, nil
		},
	}
	row := authSessionTestRow("sess-channel", "family-channel", f.now.Add(f.mint.TTL).Unix())
	if err := writer.Upsert(context.Background(), AuthSessionScope{TenantID: id.String()}, row); err != nil {
		t.Fatalf("resolved-channel Upsert: %v", err)
	}
	if begunDSN != "hermetic-dsn" || begunSchema != "tenant_acme" {
		t.Fatalf("begin(dsn=%q, schema=%q), want resolved tenant_acme", begunDSN, begunSchema)
	}
	if rec.callString() != "set:tenant_acme,current_schema,upsert,commit,close" {
		t.Fatalf("statement order = %q", rec.callString())
	}
	if len(rec.rows) != 1 || rec.rows[0] != row {
		t.Fatalf("committed rows = %v, want exactly the validated row", rec.rows)
	}

	// A caller cannot name a schema: only the validated tenant id reaches
	// the resolver, and an unverified id denies before a handle opens.
	if err := writer.Upsert(context.Background(), AuthSessionScope{TenantID: uuid.NewString()}, row); !errors.Is(err, ErrAuthSessionWriteDenied) {
		t.Fatalf("unresolved tenant id error = %v, want denial", err)
	}

	mismatch := &authSessionTxRecorder{current: "tenant_other"}
	mismatchWriter := &pgAuthSessionWriter{
		dsn:     "hermetic-dsn",
		tenants: authSessionTestDirectory{id: id, slug: "acme", schema: "tenant_acme"},
		begin: func(ctx context.Context, _, schema string, _ func(string, string) (*bun.DB, error)) (authSessionTenantTx, error) {
			if err := mismatch.SetSearchPath(ctx, schema); err != nil {
				return nil, err
			}
			return mismatch, nil
		},
	}
	if err := mismatchWriter.Upsert(context.Background(), AuthSessionScope{TenantID: id.String()}, row); !errors.Is(err, ErrAuthSessionWriteDenied) {
		t.Fatalf("current_schema mismatch error = %v, want denial", err)
	}
	if mismatch.callString() != "set:tenant_acme,current_schema,close" {
		t.Fatalf("mismatch statement order = %q, want no upsert", mismatch.callString())
	}
}
