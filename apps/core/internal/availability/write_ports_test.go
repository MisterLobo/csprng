package availability

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
)

const (
	writeTestTenant = "tenant-write-1"
	writeTestProv   = "11111111-1111-1111-1111-111111111111"
)

func writeSeed() *MemoryStore {
	s := NewMemoryStore()
	s.PutProvider(Provider{ID: writeTestProv, Kid: writeTestTenant, Timezone: "UTC", SlotDurationMinutes: 60})
	s.PutProviderBySubject("user-1", writeTestProv)
	return s
}

func writeCtx() context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID: "user-1", TenantID: writeTestTenant, Roles: []authz.Role{authz.RoleProvider},
	})
}

func validBlock() Block {
	return Block{
		ProviderID: writeTestProv, Name: "Mon AM", DayOfWeek: 0,
		StartLocal: "09:00:00", EndLocal: "17:00:00", Timezone: "UTC",
		BufferMinutes: 0, IsActive: true,
	}
}

func validOverride() Override {
	return Override{
		ProviderID: writeTestProv, StartDate: "2026-12-01", EndDate: "2026-12-05",
		Timezone: "UTC", IsBlocking: true,
	}
}

func TestInsertBlock(t *testing.T) {
	s := writeSeed()
	got, err := s.InsertBlock(writeCtx(), writeTestTenant, validBlock(), 60)
	if err != nil {
		t.Fatalf("InsertBlock: %v", err)
	}
	if got.ID == "" {
		t.Fatal("InsertBlock returned empty id")
	}
	rec, err := s.ReadBlock(writeCtx(), got.ID)
	if err != nil {
		t.Fatalf("ReadBlock after insert: %v", err)
	}
	if rec.Block.Name != "Mon AM" {
		t.Errorf("stored name = %q", rec.Block.Name)
	}
}

func TestUpdateBlock(t *testing.T) {
	s := writeSeed()
	created, err := s.InsertBlock(writeCtx(), writeTestTenant, validBlock(), 60)
	if err != nil {
		t.Fatalf("seed InsertBlock: %v", err)
	}
	updated := validBlock()
	updated.ID = created.ID
	updated.Name = "Mon PM"
	got, err := s.UpdateBlock(writeCtx(), writeTestTenant, writeTestProv, updated, 60)
	if err != nil {
		t.Fatalf("UpdateBlock: %v", err)
	}
	if got.Name != "Mon PM" {
		t.Errorf("updated name = %q", got.Name)
	}
}

func TestDeleteBlock(t *testing.T) {
	s := writeSeed()
	created, err := s.InsertBlock(writeCtx(), writeTestTenant, validBlock(), 60)
	if err != nil {
		t.Fatalf("seed InsertBlock: %v", err)
	}
	if err := s.DeleteBlock(writeCtx(), writeTestTenant, writeTestProv, created.ID); err != nil {
		t.Fatalf("DeleteBlock: %v", err)
	}
	if _, err := s.ReadBlock(writeCtx(), created.ID); !errors.Is(err, ErrBlockNotFound) {
		t.Errorf("ReadBlock after delete err = %v, want ErrBlockNotFound", err)
	}
}

func TestInsertOverride(t *testing.T) {
	s := writeSeed()
	got, err := s.InsertOverride(writeCtx(), writeTestTenant, validOverride(), 60)
	if err != nil {
		t.Fatalf("InsertOverride: %v", err)
	}
	if got.ID == "" {
		t.Fatal("InsertOverride returned empty id")
	}
	rec, err := s.ReadOverride(writeCtx(), got.ID)
	if err != nil {
		t.Fatalf("ReadOverride after insert: %v", err)
	}
	if rec.Override.StartDate != "2026-12-01" {
		t.Errorf("stored start_date = %q", rec.Override.StartDate)
	}
}

func TestUpdateOverride(t *testing.T) {
	s := writeSeed()
	created, err := s.InsertOverride(writeCtx(), writeTestTenant, validOverride(), 60)
	if err != nil {
		t.Fatalf("seed InsertOverride: %v", err)
	}
	updated := validOverride()
	updated.ID = created.ID
	updated.EndDate = "2026-12-10"
	got, err := s.UpdateOverride(writeCtx(), writeTestTenant, writeTestProv, updated, 60)
	if err != nil {
		t.Fatalf("UpdateOverride: %v", err)
	}
	if got.EndDate != "2026-12-10" {
		t.Errorf("updated end_date = %q", got.EndDate)
	}
}

func TestDeleteOverride(t *testing.T) {
	s := writeSeed()
	created, err := s.InsertOverride(writeCtx(), writeTestTenant, validOverride(), 60)
	if err != nil {
		t.Fatalf("seed InsertOverride: %v", err)
	}
	if err := s.DeleteOverride(writeCtx(), writeTestTenant, writeTestProv, created.ID); err != nil {
		t.Fatalf("DeleteOverride: %v", err)
	}
	if _, err := s.ReadOverride(writeCtx(), created.ID); !errors.Is(err, ErrOverrideNotFound) {
		t.Errorf("ReadOverride after delete err = %v, want ErrOverrideNotFound", err)
	}
}

func TestPutSettingsWritesTheTenantScopedRow(t *testing.T) {
	s := writeSeed()
	want := Settings{
		ProviderID: writeTestProv, SlotDurationMinutes: 30,
		BookingPendingTimeoutMinutes: 15, ConfirmationTimeoutHours: 48, Timezone: "Asia/Singapore",
	}
	got, err := s.PutSettings(writeCtx(), writeTestTenant, want)
	if err != nil {
		t.Fatalf("PutSettings: %v", err)
	}
	if got.SlotDurationMinutes != 30 || got.Timezone != "Asia/Singapore" {
		t.Errorf("PutSettings = %+v", got)
	}
	back, err := s.GetSettings(writeCtx(), writeTestProv)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if back != want {
		t.Errorf("GetSettings = %+v, want %+v", back, want)
	}
	// A second put overwrites the same tenant-scoped row.
	second := want
	second.SlotDurationMinutes = 45
	if _, err := s.PutSettings(writeCtx(), writeTestTenant, second); err != nil {
		t.Fatalf("second PutSettings: %v", err)
	}
	back, err = s.GetSettings(writeCtx(), writeTestProv)
	if err != nil || back.SlotDurationMinutes != 45 {
		t.Errorf("after overwrite GetSettings = %+v, %v", back, err)
	}
}

func TestCreateBlockCallsValidateBlock(t *testing.T) {
	s := writeSeed()
	bad := validBlock()
	bad.DayOfWeek = 9 // outside ValidateBlock's 0..6 domain
	if _, err := s.InsertBlock(writeCtx(), writeTestTenant, bad, 60); !IsValidationError(err) {
		t.Errorf("InsertBlock(invalid day) err = %v, want ValidationError from ValidateBlock", err)
	}
	bad = validBlock()
	bad.EndLocal = "08:00:00" // not after start
	if _, err := s.InsertBlock(writeCtx(), writeTestTenant, bad, 60); !IsValidationError(err) {
		t.Errorf("InsertBlock(end<=start) err = %v, want ValidationError", err)
	}
	// And nothing was stored.
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if sched, err := s.LoadSchedule(writeCtx(), writeTestProv, now, now.AddDate(0, 0, 7)); err != nil || len(sched.Blocks) != 0 {
		t.Errorf("invalid blocks leaked into store: %d blocks, %v", len(sched.Blocks), err)
	}
}

func TestCreateOverrideCallsValidateAvailabilityBlock(t *testing.T) {
	s := writeSeed()
	start, end := "09:00:00", "17:00:00"
	bad := validOverride()
	bad.StartLocal = &end // end before start: ValidateAvailabilityBlock rejects
	bad.EndLocal = &start
	if _, err := s.InsertOverride(writeCtx(), writeTestTenant, bad, 60); !IsValidationError(err) {
		t.Errorf("InsertOverride(end<start window) err = %v, want ValidationError from ValidateAvailabilityBlock", err)
	}
	bad = validOverride()
	bad.EndDate = "2026-11-30" // before start_date
	if _, err := s.InsertOverride(writeCtx(), writeTestTenant, bad, 60); !IsValidationError(err) {
		t.Errorf("InsertOverride(end<start date) err = %v, want ValidationError", err)
	}
}

func TestWriteScopeIsEnforced(t *testing.T) {
	s := writeSeed()
	// callerTenant differs from the ctx tenant → denied before any write.
	if _, err := s.InsertBlock(writeCtx(), "other-tenant", validBlock(), 60); !errors.Is(err, ErrCrossTenantWrite) {
		t.Errorf("InsertBlock cross-tenant err = %v, want ErrCrossTenantWrite", err)
	}
	if _, err := s.InsertOverride(writeCtx(), "other-tenant", validOverride(), 60); !errors.Is(err, ErrCrossTenantWrite) {
		t.Errorf("InsertOverride cross-tenant err = %v, want ErrCrossTenantWrite", err)
	}
	if _, err := s.PutSettings(writeCtx(), "other-tenant", Settings{ProviderID: writeTestProv, SlotDurationMinutes: 60, Timezone: "UTC"}); !errors.Is(err, ErrCrossTenantWrite) {
		t.Errorf("PutSettings cross-tenant err = %v, want ErrCrossTenantWrite", err)
	}
	if err := s.DeleteBlock(writeCtx(), "other-tenant", writeTestProv, "whatever"); !errors.Is(err, ErrCrossTenantWrite) {
		t.Errorf("DeleteBlock cross-tenant err = %v, want ErrCrossTenantWrite", err)
	}
}
