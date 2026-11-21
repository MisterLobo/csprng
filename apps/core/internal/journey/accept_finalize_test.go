// TKT-368b — close-bar fixtures for the invite-accept fact's final status write
// (D2 row 7). All fixtures run infra-free on the in-package fakes; no DSN, no
// Temporal. Symmetric to TKT-380's invite_finalize_test.go.
package journey

import (
	"context"
	"testing"
	"time"
)

// oldPendingAcceptTenant is a pending_accept row seeded with a stamped-down
// UpdatedAt so the post-write assertion can prove the row actually advanced.
func oldPendingAcceptTenant(id, slug string) *Tenant {
	t := provisioningTenant(id, slug)
	t.Status = StatusPendingAccept
	t.UpdatedAt = time.Now().Add(-time.Hour)
	return t
}

// (a) The accept fact transitions pending_accept → waiting_for_payment, the
// row actually changes, and exactly one D9 accept_fact receipt lands.
func TestAcceptFactFinalStatusWrite(t *testing.T) {
	ctx := context.Background()
	if !D2HandlerRegistered(StatusPendingAccept, StatusWaitForPayment) {
		t.Fatal("D2 row 7 must be un-gated (D2HandlerRegistered false)")
	}
	before := oldPendingAcceptTenant(testTenantID, testSlug)
	svc, store, sink := newFinalizeFixture(t, before)

	old, err := store.FindByID(ctx, testTenantID)
	if err != nil || old.Status != StatusPendingAccept {
		t.Fatalf("arrange: row = %+v, err = %v", old, err)
	}
	if err := svc.ApplyAcceptFactStatus(ctx, testTenantID); err != nil {
		t.Fatalf("ApplyAcceptFactStatus: %v", err)
	}

	after, err := store.FindByID(ctx, testTenantID)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	if after.Status != StatusWaitForPayment {
		t.Errorf("status = %q, want %q", after.Status, StatusWaitForPayment)
	}
	if !after.UpdatedAt.After(old.UpdatedAt) {
		t.Errorf("updated_at did not advance: before=%v after=%v", old.UpdatedAt, after.UpdatedAt)
	}
	if len(sink.rows) != 1 {
		t.Fatalf("D9 receipts = %d, want 1", len(sink.rows))
	}
	r := sink.rows[0]
	if r.action != ActionTenantStatusTransition {
		t.Errorf("receipt action = %q, want %q", r.action, ActionTenantStatusTransition)
	}
	if r.outbox["class"] != ClassAcceptFact ||
		r.outbox["effect"] != string(StatusWaitForPayment) ||
		r.outbox["verdict"] != VerdictTransitioned {
		t.Errorf("receipt tuple = %+v, want (%s, %s, %s)", r.outbox,
			ClassAcceptFact, StatusWaitForPayment, VerdictTransitioned)
	}
}

// (b) Repeated accept of a successor invite when the tenant is already
// waiting_for_payment: verify-and-return success, no rewind, no new receipt.
func TestAcceptFactFinalStatusIdempotentWhenAlreadyAtTarget(t *testing.T) {
	ctx := context.Background()
	atTarget := oldPendingAcceptTenant(testTenantID, testSlug)
	atTarget.Status = StatusWaitForPayment
	svc, store, sink := newFinalizeFixture(t, atTarget)

	if err := svc.ApplyAcceptFactStatus(ctx, testTenantID); err != nil {
		t.Fatalf("already-at-target must be idempotent success: %v", err)
	}
	row, err := store.FindByID(ctx, testTenantID)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	if row.Status != StatusWaitForPayment {
		t.Errorf("idempotent path rewound the row: status = %q", row.Status)
	}
	if !row.UpdatedAt.Equal(atTarget.UpdatedAt) {
		t.Errorf("idempotent path rewrote the row: before=%v after=%v", atTarget.UpdatedAt, row.UpdatedAt)
	}
	if len(sink.rows) != 0 {
		t.Errorf("idempotent re-issue wrote %d receipts, want 0", len(sink.rows))
	}
}

// A row beyond the target and a missing row both fail closed — no false
// success, no rewind.
func TestAcceptFactFinalStatusFailsClosedBeyondTargetAndMissing(t *testing.T) {
	ctx := context.Background()
	beyond := oldPendingAcceptTenant(testTenantID, testSlug)
	beyond.Status = StatusActive
	svc, store, _ := newFinalizeFixture(t, beyond)
	if err := svc.ApplyAcceptFactStatus(ctx, testTenantID); err == nil {
		t.Fatal("status beyond the target must surface as an error")
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusActive {
		t.Errorf("fail-closed path moved the row: status = %q", row.Status)
	}

	svc2, _, _ := newFinalizeFixture(t, nil)
	if err := svc2.ApplyAcceptFactStatus(ctx, testTenantID); err == nil {
		t.Fatal("missing row must fail closed")
	}
}

// (d) Gated-before / ungated-after regression: with D2 row 7 gated the accept
// fact refuses (zero writes); un-gated it commits. The equal-set shape is
// unchanged — only the Gated bit flips.
func TestAcceptFactFinalStatusGatedRegression(t *testing.T) {
	ctx := context.Background()
	orig := D2R2Table[6].Gated
	t.Cleanup(func() { D2R2Table[6].Gated = orig })

	D2R2Table[6].Gated = true
	if D2HandlerRegistered(StatusPendingAccept, StatusWaitForPayment) {
		t.Fatal("gated row 7 must not be handler-registered")
	}
	svc, store, _ := newFinalizeFixture(t, oldPendingAcceptTenant(testTenantID, testSlug))
	if err := svc.ApplyAcceptFactStatus(ctx, testTenantID); err == nil {
		t.Fatal("gated edge must refuse closed")
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusPendingAccept {
		t.Errorf("gated path wrote the row: status = %q", row.Status)
	}

	D2R2Table[6].Gated = false
	if !D2HandlerRegistered(StatusPendingAccept, StatusWaitForPayment) {
		t.Fatal("un-gated row 7 must be handler-registered")
	}
	svc2, store2, _ := newFinalizeFixture(t, oldPendingAcceptTenant(testTenantID, testSlug))
	if err := svc2.ApplyAcceptFactStatus(ctx, testTenantID); err != nil {
		t.Fatalf("un-gated accept fact: %v", err)
	}
	row2, _ := store2.FindByID(ctx, testTenantID)
	if row2.Status != StatusWaitForPayment {
		t.Errorf("status = %q, want waiting_for_payment", row2.Status)
	}
}
