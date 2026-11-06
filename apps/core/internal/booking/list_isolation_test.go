package booking

import (
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
)

// TestListBunStore_TenantIsolation is the TKT-307a isolation proof on
// the sanctioned scratch venue (pgtest, port 15432 — never 5432):
// consumer A's list returns only A's rows, B's rows are absent, and a
// cross-tenant Get on B's id is ErrNotFound (the single-read 404 shape).
// It arms via venueDSN (CSPRNG_RLS_TEST_DATABASE_URL +
// CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1) and SKIPs unarmed, so a bare
// `go test` exit 0 asserts nothing.
func TestListBunStore_TenantIsolation(t *testing.T) {
	a := newItestFixture(t)
	b := newItestFixture(t)
	ctx := t.Context()

	start := a.slotStart()
	recA1 := a.record(start)
	recA2 := a.record(start.Add(2 * time.Hour))
	if err := a.store.Insert(ctx, recA1); err != nil {
		t.Fatalf("Insert A1: %v", err)
	}
	if err := a.store.Insert(ctx, recA2); err != nil {
		t.Fatalf("Insert A2: %v", err)
	}
	// A second consumer in tenant A: their rows must not leak into A's list.
	otherConsumer := uuid.New()
	if _, err := a.db.NewInsert().Model(&models.Consumer{
		ID:     otherConsumer,
		Status: "active",
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed other consumer: %v", err)
	}
	recOther := a.record(start.Add(4 * time.Hour))
	recOther.ConsumerID = otherConsumer.String()
	if err := a.store.Insert(ctx, recOther); err != nil {
		t.Fatalf("Insert other-consumer row: %v", err)
	}
	// Tenant B's own row, in B's schema.
	recB := b.record(b.slotStart())
	if err := b.store.Insert(ctx, recB); err != nil {
		t.Fatalf("Insert B: %v", err)
	}

	rows, next, err := a.store.ListByConsumer(ctx, a.tenantID, a.consumerID, "", 50)
	if err != nil {
		t.Fatalf("ListByConsumer A: %v", err)
	}
	if next != "" {
		t.Fatalf("next_cursor = %q, want empty on an exhausted page", next)
	}
	if len(rows) != 2 {
		t.Fatalf("A listed %d rows, want exactly 2 (A1, A2): %+v", len(rows), rows)
	}
	for _, r := range rows {
		if r.ConsumerID != a.consumerID {
			t.Fatalf("row %s carries consumer %q, want A %q", r.ID, r.ConsumerID, a.consumerID)
		}
		if r.ID == recB.ID || r.ID == recOther.ID {
			t.Fatalf("row %s from another consumer/tenant leaked into A's list", r.ID)
		}
	}
	// slot_start DESC: A2 (start+2h) before A1.
	if rows[0].ID != recA2.ID || rows[1].ID != recA1.ID {
		t.Fatalf("order = %s,%s want %s,%s", rows[0].ID, rows[1].ID, recA2.ID, recA1.ID)
	}

	// B sees exactly its own row.
	bRows, _, err := b.store.ListByConsumer(ctx, b.tenantID, b.consumerID, "", 50)
	if err != nil {
		t.Fatalf("ListByConsumer B: %v", err)
	}
	if len(bRows) != 1 || bRows[0].ID != recB.ID {
		t.Fatalf("B listed %+v, want exactly its own row %s", bRows, recB.ID)
	}

	// A cross-tenant Get on B's id is ErrNotFound — the same 404 shape
	// as the single-read path (no existence oracle).
	if _, err := a.store.Get(ctx, a.tenantID, recB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant Get on B's id = %v, want ErrNotFound", err)
	}
}
