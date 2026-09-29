package authz

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TKT-192 AC :190, fourth conjunct — "Forward invariant pinned: a
// tenant-less write leaves `user_id` NULL (F2 clause (e), TKT-141:133
// — cite the test ID at implementation)".
//
// THE TEST ID: TestPutRecordRefusesTenantlessRecordCarryingUserID
// (this file). The invariant is a FORWARD rule, so it is pinned at the
// seam every forward write crosses — OpaqueRecordStore.PutRecord, in
// both its implementations — not at one caller and not at the
// migration, which is a one-time data step and cannot govern what
// happens after it.
//
// The rule is F2 clause (e), cited rather than re-decided: since
// `public.opaque_records` is demoted to operator verifiers, a row that
// is tenant-less AND carries a `user_id` is reachable by anchor-id
// authority (the operator read arm serves exactly that shape,
// pii.go's tenant-less loop over GetRecordsByUserID), so writing one
// would make the demotion a lie. F2 weighed and rejected the opposite
// choice — setting `user_id` on the operator write BECAUSE the operator
// arm reads by it — so the accepted consequence is that the switched
// arm's tenant-less serve is legacy data from here on.
//
// Falsifiability is the point of the shape below. Every subtest is one
// of two things: a CONTROL proving the gate does not fire on a
// compliant write (so a green cannot mean "refuses everything"), or
// the VIOLATION whose reintroduction must turn this test red.
func TestPutRecordRefusesTenantlessRecordCarryingUserID(t *testing.T) {
	ctx := context.Background()
	violation := OpaqueRecord{
		Sub:    "test-hmac:operator@example.com",
		Record: []byte("opaque-envelope-operator"),
	}

	// --- the in-memory double (what the server package wires) ---

	t.Run("violation: tenant-less write carrying a user_id is refused", func(t *testing.T) {
		store := NewInMemoryOpaqueRecordStore()
		uid := uuid.New()
		rec := violation
		rec.UserID = &uid

		err := store.PutRecord(ctx, rec)
		if !errors.Is(err, ErrTenantlessRecordCarriesUserID) {
			t.Fatalf("want ErrTenantlessRecordCarriesUserID, got %v", err)
		}
		// A refusal, not a silent normalization: the row must NOT be
		// there. If a future change laundered the input into a
		// compliant row, the invariant would be unenforced AND the
		// test would still be green without this read-back.
		if _, err := store.GetRecord(ctx, rec.Sub); !errors.Is(err, ErrRecordNotFound) {
			t.Fatalf("refused write must leave no row behind, got err=%v", err)
		}
	})

	t.Run("control: compliant tenant-less write is accepted and stores user_id NULL", func(t *testing.T) {
		store := NewInMemoryOpaqueRecordStore()
		rec := violation
		if err := store.PutRecord(ctx, rec); err != nil {
			t.Fatalf("compliant operator write must be accepted, got %v", err)
		}
		back, err := store.GetRecord(ctx, rec.Sub)
		if err != nil {
			t.Fatalf("GetRecord: %v", err)
		}
		if back.TenantID != nil || back.UserID != nil {
			t.Errorf("stored operator row must carry neither id, got tenant=%v user=%v", back.TenantID, back.UserID)
		}
		if string(back.Record) != string(rec.Record) {
			t.Errorf("record bytes mismatch: %q", back.Record)
		}
	})

	t.Run("control: tenant-bound write carrying a user_id is accepted", func(t *testing.T) {
		// The gate is about the COMBINATION, not about user_id. The
		// TKT-127 dual-write shape (tenant-bound + user_id) is the
		// C-side/enrollment path and must keep working, or this gate
		// would be over-broad and the pin would be buying the
		// invariant with a regression.
		store := NewInMemoryOpaqueRecordStore()
		tid, uid := uuid.New(), uuid.New()
		rec := OpaqueRecord{Sub: "c-side-tag", TenantID: &tid, UserID: &uid, Record: []byte("r")}
		if err := store.PutRecord(ctx, rec); err != nil {
			t.Fatalf("tenant-bound dual-write must be accepted, got %v", err)
		}
	})

	// --- the production repo (BunOpaqueRecordRepository) ---
	//
	// The double is a test double: a green here would be no evidence
	// about the table. So the same two facts are pinned on the writer
	// that actually issues the upsert, hermetically — the fake driver
	// registered in bun_repo_test.go — because the gate fires BEFORE
	// any SQL, which is both the property we want and what makes this
	// measurable without a live venue (residual R3's complaint about a
	// render-only diff does not apply to a refusal that never renders).

	t.Run("violation: the production repo refuses the shape before any SQL", func(t *testing.T) {
		repo := NewBunOpaqueRecordRepository(fakeRecordDB(t))
		uid := uuid.New()
		rec := violation
		rec.UserID = &uid

		err := repo.PutRecord(ctx, rec)
		if !errors.Is(err, ErrTenantlessRecordCarriesUserID) {
			t.Fatalf("want ErrTenantlessRecordCarriesUserID, got %v", err)
		}
		// "Before any SQL" is asserted, not assumed: the DB path
		// wraps every failure as "authz: put opaque record: …", so
		// the absence of that prefix means the query was never
		// reached.
		if strings.Contains(err.Error(), "put opaque record") {
			t.Errorf("gate must fire before the query, got DB-path error: %v", err)
		}
	})

	t.Run("control: the production repo lets compliant writes through the gate", func(t *testing.T) {
		repo := NewBunOpaqueRecordRepository(fakeRecordDB(t))
		// The fake driver has no transaction backend, so this write
		// fails DOWNSTREAM — which is the assertion. Getting the
		// wrapped DB-path error proves the gate let it past; getting
		// the gate sentinel would mean the gate over-refuses.
		err := repo.PutRecord(ctx, violation)
		if err == nil {
			t.Fatalf("fake driver cannot satisfy the upsert; a nil error means the test is vacuous")
		}
		if errors.Is(err, ErrTenantlessRecordCarriesUserID) {
			t.Fatalf("compliant tenant-less write must pass the gate, got %v", err)
		}
		if !strings.Contains(err.Error(), "put opaque record") {
			t.Errorf("compliant write should reach the DB path, got %v", err)
		}

		// Same for the tenant-bound dual-write shape.
		tid, uid := uuid.New(), uuid.New()
		rec := OpaqueRecord{Sub: "c-side-tag", TenantID: &tid, UserID: &uid, Record: []byte("r")}
		if err := repo.PutRecord(ctx, rec); errors.Is(err, ErrTenantlessRecordCarriesUserID) {
			t.Fatalf("tenant-bound dual-write must pass the gate, got %v", err)
		}
	})

	// --- the legacy loader, which is the ONLY way the shape now
	// enters a store, and only in tests ---

	t.Run("control: the demotion-era shape is reachable only as named legacy data", func(t *testing.T) {
		store := NewInMemoryOpaqueRecordStore()
		uid := uuid.New()
		rec := violation
		rec.UserID = &uid

		if err := store.SeedDemotedLegacyRecord(rec); err != nil {
			t.Fatalf("legacy loader must accept the pre-demotion shape, got %v", err)
		}
		back, err := store.GetRecord(ctx, rec.Sub)
		if err != nil {
			t.Fatalf("GetRecord: %v", err)
		}
		if back.UserID == nil || *back.UserID != uid {
			t.Errorf("legacy row must keep its user_id, got %v", back.UserID)
		}
		// The asymmetry that keeps the loader honest: the same shape
		// through the forward path is refused on the very next line.
		if err := store.PutRecord(ctx, rec); !errors.Is(err, ErrTenantlessRecordCarriesUserID) {
			t.Errorf("forward path must still refuse the legacy shape, got %v", err)
		}
	})
}
