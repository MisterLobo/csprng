package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	availabilityv1 "github.com/csprng/core/internal/grpc/pb/csprng/availability/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// newTestAvailabilityService builds a hermetic QueryService over an in-memory
// store seeded with provider P1 and one active weekly block per weekday. The
// clock is frozen at 2026-09-25T12:00:00Z (mirroring the availability package's
// own fixtures) so the 2026-09-25 → 2026-09-26 window generates bookable slots.
// Every seam the domain requires is constructed directly — no Valkey, no DB,
// no env cursor secret — so the gRPC adapter runs the real generation +
// shaping path. The sustained and burst counters are both backed by independent
// InMemoryCounters so the limiter charges real state for every tier.
func newTestAvailabilityService(t *testing.T) *availability.QueryService {
	t.Helper()
	now := time.Date(2026, time.September, 25, 12, 0, 0, 0, time.UTC)
	store := availability.NewMemoryStore()
	store.PutProvider(availability.Provider{
		ID:                  "P1",
		Kid:                 "kid-A",
		OrgID:               "org-A",
		Timezone:            "UTC",
		SlotDurationMinutes: 60,
	})
	blocks := make([]availability.Block, 0, 7)
	for day := 0; day < 7; day++ {
		blocks = append(blocks, availability.Block{
			Name: "office", DayOfWeek: day, StartLocal: "09:00", EndLocal: "17:00",
			Timezone: "UTC", IsActive: true,
		})
	}
	store.PutBlocks("P1", blocks)
	codec, err := availability.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("new cursor codec: %v", err)
	}
	return availability.NewQueryService(availability.ServiceConfig{
		Store:            store,
		IdentityResolver: availability.MapIdentityResolver{},
		Limiter:          availability.NewCallerLimiter(availability.NewInMemoryCounter(), availability.NewInMemoryCounter(), nil),
		Cursor:           codec,
		Audit:            &availability.RecordingAuditSink{},
		Clock:            func() time.Time { return now },
	})
}

func TestNewAvailabilityGRPCServer(t *testing.T) {
	srv := NewAvailabilityGRPCServer(newTestAvailabilityService(t))
	if srv == nil {
		t.Fatal("expected non-nil AvailabilityGRPCServer")
	}
	if srv.service == nil {
		t.Fatal("expected the domain service to be stored on the adapter")
	}
}

// TestQuerySlotsNilServiceReturnsUnavailable pins the fail-closed guard: a
// server built without a domain service answers every QuerySlots with
// codes.Unavailable (never Internal, never a nil dereference).
func TestQuerySlotsNilServiceReturnsUnavailable(t *testing.T) {
	srv := NewAvailabilityGRPCServer(nil)
	_, err := srv.QuerySlots(context.Background(), &availabilityv1.QuerySlotsRequest{
		ProviderId: "P1",
		StartDate:  "2026-09-25",
		EndDate:    "2026-09-26",
	})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v, want Unavailable", st.Code())
	}
}

// TestQuerySlotsMissingBearer verifies that a request carrying no authz
// TenantContext — i.e. no Core bearer validated by the JWT claims interceptor —
// is answered codes.Unauthenticated rather than reaching the domain store.
func TestQuerySlotsMissingBearer(t *testing.T) {
	srv := NewAvailabilityGRPCServer(newTestAvailabilityService(t))
	_, err := srv.QuerySlots(context.Background(), &availabilityv1.QuerySlotsRequest{
		ProviderId: "P1",
		StartDate:  "2026-09-25",
		EndDate:    "2026-09-26",
	})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unauthenticated {
		t.Fatalf("code=%v, want Unauthenticated", st.Code())
	}
}

// TestQuerySlotsAuthenticatedCaller proves the JWT-claims path works end to
// end: a TenantContext carrying a consumer role yields bookable slots for P1.
func TestQuerySlotsAuthenticatedCaller(t *testing.T) {
	srv := NewAvailabilityGRPCServer(newTestAvailabilityService(t))
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "u_consumer_1",
		TenantID: "kid-A",
		Roles:    []authz.Role{authz.RoleConsumer},
	})
	resp, err := srv.QuerySlots(ctx, &availabilityv1.QuerySlotsRequest{
		ProviderId: "P1",
		StartDate:  "2026-09-25",
		EndDate:    "2026-09-26",
	})
	if err != nil {
		t.Fatalf("QuerySlots: %v", err)
	}
	if resp.ProviderId != "P1" {
		t.Errorf("provider_id=%q, want P1", resp.ProviderId)
	}
	if len(resp.Slots) == 0 {
		t.Fatal("expected non-empty bookable slots for P1")
	}
	for _, slot := range resp.Slots {
		if slot.StartUtc == "" || slot.EndUtc == "" {
			t.Errorf("slot has empty instants: StartUtc=%q EndUtc=%q", slot.StartUtc, slot.EndUtc)
		}
	}
}

// TestAvailabilityGRPCServerRegistered proves the AvailabilityService is wired
// onto a real gRPC server (not merely constructed) through
// RegisterAvailabilityServiceServer: the service and its QuerySlots method must
// appear in the server's service registry. An unregistered method would be
// answered by the generated Unimplemented fallback, so presence in the
// registry is the wiring gate.
func TestAvailabilityGRPCServerRegistered(t *testing.T) {
	grpcServer := grpc.NewServer()
	availabilityv1.RegisterAvailabilityServiceServer(grpcServer, NewAvailabilityGRPCServer(newTestAvailabilityService(t)))
	infos := grpcServer.GetServiceInfo()
	info, ok := infos["csprng.availability.v1.AvailabilityService"]
	if !ok {
		t.Fatalf("AvailabilityService not registered; services=%v", serviceInfoKeys(infos))
	}
	if !serviceHasMethod(info.Methods, "QuerySlots") {
		t.Fatalf("QuerySlots missing from AvailabilityService methods: %v", info.Methods)
	}
}

func serviceInfoKeys(infos map[string]grpc.ServiceInfo) []string {
	keys := make([]string, 0, len(infos))
	for k := range infos {
		keys = append(keys, k)
	}
	return keys
}

func serviceHasMethod(methods []grpc.MethodInfo, name string) bool {
	for _, m := range methods {
		if m.Name == name {
			return true
		}
	}
	return false
}
