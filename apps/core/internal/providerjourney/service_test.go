package providerjourney

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	tenantA  = "tenant-a"
	tenantB  = "tenant-b"
	subject  = "user-subject-1"
	provider = "provider-1"
)

// fakeStore is a hermetic Store+BlockReader+writers+settings+subject
// resolver. The subject map is keyed by tenant+subject, mirroring the
// tenant-scoped providers table: the same subject in another tenant
// resolves to that tenant's row (or misses).
type fakeStore struct {
	providers  map[string]availability.Provider // key tenant\x00subject
	schedule   map[string]availability.Schedule
	blocks     map[string]availability.BlockRecord
	settings   map[string]availability.Settings
	err        error
	lastTenant string
}

func newFake() *fakeStore {
	return &fakeStore{
		providers: map[string]availability.Provider{},
		schedule:  map[string]availability.Schedule{},
		blocks:    map[string]availability.BlockRecord{},
		settings:  map[string]availability.Settings{},
	}
}

func tenantOf(ctx context.Context) string {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok {
		return ""
	}
	return tc.TenantID
}

func (f *fakeStore) ResolveProvider(ctx context.Context, providerID string) (availability.Provider, error) {
	return availability.Provider{}, availability.ErrProviderNotFound
}

func (f *fakeStore) LoadSchedule(ctx context.Context, providerID string, _, _ time.Time) (availability.Schedule, error) {
	f.lastTenant = tenantOf(ctx)
	if f.err != nil {
		return availability.Schedule{}, f.err
	}
	sched, ok := f.schedule[tenantOf(ctx)+"\x00"+providerID]
	if !ok {
		return availability.Schedule{}, availability.ErrProviderNotFound
	}
	return sched, nil
}

func (f *fakeStore) ReadOverride(ctx context.Context, overrideID string) (availability.OverrideRecord, error) {
	return availability.OverrideRecord{}, availability.ErrOverrideNotFound
}

func (f *fakeStore) ReadBlock(ctx context.Context, blockID string) (availability.BlockRecord, error) {
	f.lastTenant = tenantOf(ctx)
	if f.err != nil {
		return availability.BlockRecord{}, f.err
	}
	rec, ok := f.blocks[tenantOf(ctx)+"\x00"+blockID]
	if !ok {
		return availability.BlockRecord{}, availability.ErrBlockNotFound
	}
	return rec, nil
}

func (f *fakeStore) ResolveProviderBySubject(ctx context.Context, subj string) (availability.Provider, error) {
	p, ok := f.providers[tenantOf(ctx)+"\x00"+subj]
	if !ok {
		return availability.Provider{}, availability.ErrProviderNotFound
	}
	return p, nil
}

func (f *fakeStore) InsertBlock(ctx context.Context, callerTenant string, block availability.Block, _ int) (availability.Block, error) {
	if f.err != nil {
		return availability.Block{}, f.err
	}
	f.blocks[tenantOf(ctx)+"\x00"+block.ID] = availability.BlockRecord{Block: block}
	return block, nil
}

func (f *fakeStore) UpdateBlock(ctx context.Context, callerTenant, providerID string, block availability.Block, _ int) (availability.Block, error) {
	if f.err != nil {
		return availability.Block{}, f.err
	}
	return block, nil
}

func (f *fakeStore) DeleteBlock(ctx context.Context, callerTenant, providerID, blockID string) error {
	return f.err
}

func (f *fakeStore) InsertOverride(ctx context.Context, callerTenant string, o availability.Override, _ int) (availability.Override, error) {
	if f.err != nil {
		return availability.Override{}, f.err
	}
	return o, nil
}

func (f *fakeStore) UpdateOverride(ctx context.Context, callerTenant, providerID string, o availability.Override, _ int) (availability.Override, error) {
	if f.err != nil {
		return availability.Override{}, f.err
	}
	return o, nil
}

func (f *fakeStore) DeleteOverride(ctx context.Context, callerTenant, providerID, overrideID string) error {
	return f.err
}

func (f *fakeStore) GetSettings(ctx context.Context, providerID string) (availability.Settings, error) {
	s, ok := f.settings[tenantOf(ctx)+"\x00"+providerID]
	if !ok {
		return availability.Settings{}, availability.ErrSettingsNotFound
	}
	return s, nil
}

func (f *fakeStore) PutSettings(ctx context.Context, callerTenant string, s availability.Settings) (availability.Settings, error) {
	if f.err != nil {
		return availability.Settings{}, f.err
	}
	f.settings[tenantOf(ctx)+"\x00"+s.ProviderID] = s
	return s, nil
}

func ctxFor(tenant, subj string, roles ...authz.Role) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID: subj, TenantID: tenant, Roles: roles,
	})
}

func seededFake() *fakeStore {
	f := newFake()
	prov := availability.Provider{ID: provider, Kid: tenantA, Timezone: "UTC", SlotDurationMinutes: 60}
	f.providers[tenantA+"\x00"+subject] = prov
	f.providers[tenantB+"\x00"+subject] = availability.Provider{ID: "provider-b", Kid: tenantB, Timezone: "UTC", SlotDurationMinutes: 60}
	f.schedule[tenantA+"\x00"+provider] = availability.Schedule{
		Provider: prov,
		Blocks:   []availability.Block{{ID: "block-a", ProviderID: provider, Name: "A-block", DayOfWeek: 0, StartLocal: "09:00:00", EndLocal: "17:00:00", Timezone: "UTC", IsActive: true}},
	}
	f.schedule[tenantB+"\x00provider-b"] = availability.Schedule{
		Provider: availability.Provider{ID: "provider-b", Kid: tenantB},
		Blocks:   []availability.Block{{ID: "block-b", ProviderID: "provider-b", Name: "B-block", DayOfWeek: 1, StartLocal: "09:00:00", EndLocal: "17:00:00", Timezone: "UTC", IsActive: true}},
	}
	f.settings[tenantA+"\x00"+provider] = availability.Settings{ProviderID: provider, SlotDurationMinutes: 60, Timezone: "UTC"}
	return f
}

func svc(f *fakeStore) *Service {
	return NewService(Deps{Store: f, Blocks: f, Overrides: f, Settings: f, Subject: f})
}

func TestListAvailabilityIsTenantScoped(t *testing.T) {
	f := seededFake()
	s := svc(f)

	respA, err := s.ListAvailability(ctxFor(tenantA, subject, authz.RoleProvider), &providerv1.ListAvailabilityRequest{})
	if err != nil {
		t.Fatalf("ListAvailability A: %v", err)
	}
	if len(respA.Blocks) != 1 || respA.Blocks[0].Name != "A-block" {
		t.Errorf("tenant A blocks = %+v, want [A-block]", respA.Blocks)
	}
	if f.lastTenant != tenantA {
		t.Errorf("store saw tenant %q, want %q", f.lastTenant, tenantA)
	}

	respB, err := s.ListAvailability(ctxFor(tenantB, subject, authz.RoleProvider), &providerv1.ListAvailabilityRequest{})
	if err != nil {
		t.Fatalf("ListAvailability B: %v", err)
	}
	if len(respB.Blocks) != 1 || respB.Blocks[0].Name != "B-block" {
		t.Errorf("tenant B blocks = %+v, want [B-block] (no cross-tenant leak)", respB.Blocks)
	}

	// No tenant context at all → unauthenticated, store untouched.
	f.lastTenant = ""
	if _, err := s.ListAvailability(context.Background(), &providerv1.ListAvailabilityRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no-context ListAvailability code = %v, want Unauthenticated", status.Code(err))
	}
	if f.lastTenant != "" {
		t.Errorf("store was reached without a tenant context (%q)", f.lastTenant)
	}
}

func TestProviderRowResolutionInheritsFetchWrappedKeys(t *testing.T) {
	f := seededFake()
	s := svc(f)

	// Consumer-only caller: no provider leg → PermissionDenied.
	if _, err := s.ListAvailability(ctxFor(tenantA, subject, authz.RoleConsumer), &providerv1.ListAvailabilityRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("consumer ListAvailability code = %v, want PermissionDenied", status.Code(err))
	}

	// Provider role but unknown subject: the generic miss (NOT_FOUND),
	// same as FetchWrappedKeys' fetchWrappedKeysMiss — no oracle.
	if _, err := s.ListAvailability(ctxFor(tenantA, "nobody", authz.RoleProvider), &providerv1.ListAvailabilityRequest{}); status.Code(err) != codes.NotFound {
		t.Errorf("unknown-subject ListAvailability code = %v, want NotFound", status.Code(err))
	}

	// Provider role + known subject → served.
	if _, err := s.ListAvailability(ctxFor(tenantA, subject, authz.RoleProvider), &providerv1.ListAvailabilityRequest{}); err != nil {
		t.Errorf("provider ListAvailability err = %v", err)
	}

	// Independent provider role is provider-side too (IsProviderSide).
	if _, err := s.ListAvailability(ctxFor(tenantA, subject, authz.RoleIndependent), &providerv1.ListAvailabilityRequest{}); err != nil {
		t.Errorf("independent ListAvailability err = %v", err)
	}
}

func TestWriteStatusMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want codes.Code
	}{
		{"validation", &availability.ValidationError{Msg: "bad day"}, codes.InvalidArgument},
		{"cross-tenant", availability.ErrCrossTenantWrite, codes.PermissionDenied},
		{"block-not-found", availability.ErrBlockNotFound, codes.NotFound},
		{"provider-not-found", availability.ErrProviderNotFound, codes.NotFound},
		{"settings-not-found", availability.ErrSettingsNotFound, codes.NotFound},
		{"store-unavailable", availability.ErrStoreUnavailable, codes.Unavailable},
		{"unknown", errors.New("boom"), codes.Internal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := seededFake()
			f.err = tc.err
			s := svc(f)
			_, err := s.CreateAvailabilityBlock(ctxFor(tenantA, subject, authz.RoleProvider), &providerv1.CreateAvailabilityBlockRequest{
				Name: "x", DayOfWeek: 0, StartLocal: "09:00:00", EndLocal: "17:00:00", Timezone: "UTC", IsActive: true,
			})
			if status.Code(err) != tc.want {
				t.Errorf("CreateAvailabilityBlock code = %v, want %v (err %v)", status.Code(err), tc.want, err)
			}
		})
	}
}

func TestAllRPCsHappyPath(t *testing.T) {
	f := seededFake()
	s := svc(f)
	ctx := ctxFor(tenantA, subject, authz.RoleProvider)

	// Settings read + write.
	gs, err := s.GetProviderSettings(ctx, &providerv1.GetProviderSettingsRequest{})
	if err != nil || gs.Settings.SlotDurationMinutes != 60 {
		t.Fatalf("GetProviderSettings = %+v, %v", gs, err)
	}
	ps, err := s.PutProviderSettings(ctx, &providerv1.PutProviderSettingsRequest{
		SlotDurationMinutes: 30, BookingPendingTimeoutMinutes: 10,
		ConfirmationTimeoutHours: 24, Timezone: "Asia/Singapore",
	})
	if err != nil || ps.Settings.SlotDurationMinutes != 30 || ps.Settings.Timezone != "Asia/Singapore" {
		t.Fatalf("PutProviderSettings = %+v, %v", ps, err)
	}

	// Block create/get/update/delete.
	cb, err := s.CreateAvailabilityBlock(ctx, &providerv1.CreateAvailabilityBlockRequest{
		Name: "Tue", DayOfWeek: 1, StartLocal: "09:00:00", EndLocal: "12:00:00",
		Timezone: "UTC", IsActive: true,
	})
	if err != nil {
		t.Fatalf("CreateAvailabilityBlock: %v", err)
	}
	f.blocks[tenantA+"\x00"+cb.Block.Id] = availability.BlockRecord{Block: availability.Block{
		ID: cb.Block.Id, ProviderID: provider, Name: "Tue", DayOfWeek: 1,
		StartLocal: "09:00:00", EndLocal: "12:00:00", Timezone: "UTC", IsActive: true,
	}}
	gb, err := s.GetAvailabilityBlock(ctx, &providerv1.GetAvailabilityBlockRequest{BlockId: cb.Block.Id})
	if err != nil || gb.Block.Name != "Tue" {
		t.Fatalf("GetAvailabilityBlock = %+v, %v", gb, err)
	}
	ub, err := s.UpdateAvailabilityBlock(ctx, &providerv1.UpdateAvailabilityBlockRequest{
		BlockId: cb.Block.Id, Name: "Tue PM", DayOfWeek: 1,
		StartLocal: "13:00:00", EndLocal: "17:00:00", Timezone: "UTC", IsActive: true,
	})
	if err != nil || ub.Block.Name != "Tue PM" {
		t.Fatalf("UpdateAvailabilityBlock = %+v, %v", ub, err)
	}
	db, err := s.DeleteAvailabilityBlock(ctx, &providerv1.DeleteAvailabilityBlockRequest{BlockId: cb.Block.Id})
	if err != nil || !db.Deleted {
		t.Fatalf("DeleteAvailabilityBlock = %+v, %v", db, err)
	}

	// Override create/update/delete.
	co, err := s.CreateAvailabilityOverride(ctx, &providerv1.CreateAvailabilityOverrideRequest{
		StartDate: "2026-12-01", EndDate: "2026-12-05", Timezone: "UTC", IsBlocking: true,
	})
	if err != nil {
		t.Fatalf("CreateAvailabilityOverride: %v", err)
	}
	uo, err := s.UpdateAvailabilityOverride(ctx, &providerv1.UpdateAvailabilityOverrideRequest{
		OverrideId: co.Override.Id, StartDate: "2026-12-01", EndDate: "2026-12-08",
		Timezone: "UTC", IsBlocking: true,
	})
	if err != nil || uo.Override.EndDate != "2026-12-08" {
		t.Fatalf("UpdateAvailabilityOverride = %+v, %v", uo, err)
	}
	do, err := s.DeleteAvailabilityOverride(ctx, &providerv1.DeleteAvailabilityOverrideRequest{OverrideId: co.Override.Id})
	if err != nil || !do.Deleted {
		t.Fatalf("DeleteAvailabilityOverride = %+v, %v", do, err)
	}

	// Another provider's block reads as the generic miss.
	f.blocks[tenantA+"\x00other"] = availability.BlockRecord{Block: availability.Block{ID: "other", ProviderID: "someone-else"}}
	if _, err := s.GetAvailabilityBlock(ctx, &providerv1.GetAvailabilityBlockRequest{BlockId: "other"}); status.Code(err) != codes.NotFound {
		t.Errorf("foreign GetAvailabilityBlock code = %v, want NotFound", status.Code(err))
	}
}
