package server

// Hermetic unit tests for the PassportService handler (TKT-316o) —
// nil-substrate fail-closed posture, shape validation, and the
// in-band status mapping. Venue proofs for the real Postgres substrate
// live in internal/passport (pgtest :15432, drop-at-start scratch DB
// csprngtest_passport).

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/passport"
)

func TestPassportNilSubstrateFailsClosedEverywhere(t *testing.T) {
	s := &PassportGRPCServer{Store: nil}
	ctx := context.Background()

	mintResp, err := s.MintOrJoinPassport(ctx, &tenantv1.MintOrJoinPassportRequest{
		InviteExpiresAt: timestamppb.Now(),
	})
	if err != nil {
		t.Fatalf("mint: unexpected rpc error: %v", err)
	}
	if mintResp.GetStatus() != tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE {
		t.Fatalf("mint: status = %v, want UNAVAILABLE", mintResp.GetStatus())
	}
	if mintResp.GetDisposition() != "unavailable" {
		t.Fatalf("mint: disposition = %q, want \"unavailable\"", mintResp.GetDisposition())
	}

	findResp, err := s.FindLivePassport(ctx, &tenantv1.FindLivePassportRequest{InviteTokenHash: "hash"})
	if err != nil {
		t.Fatalf("find: unexpected rpc error: %v", err)
	}
	if findResp.GetStatus() != tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE {
		t.Fatalf("find: status = %v, want UNAVAILABLE", findResp.GetStatus())
	}

	refreshResp, err := s.RefreshPassport(ctx, &tenantv1.RefreshPassportRequest{
		PassportId: uuid.NewString(), TenantSlug: "acme",
	})
	if err != nil {
		t.Fatalf("refresh: unexpected rpc error: %v", err)
	}
	if refreshResp.GetStatus() != tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE {
		t.Fatalf("refresh: status = %v, want UNAVAILABLE", refreshResp.GetStatus())
	}

	invResp, err := s.InvalidatePassports(ctx, &tenantv1.InvalidatePassportsRequest{
		TenantSlug: "acme", Reason: "completed",
	})
	if err != nil {
		t.Fatalf("invalidate: unexpected rpc error: %v", err)
	}
	if invResp.GetStatus() != tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE {
		t.Fatalf("invalidate: status = %v, want UNAVAILABLE", invResp.GetStatus())
	}
	if invResp.GetTombstoned() != 0 {
		t.Fatalf("invalidate: tombstoned = %d, want 0", invResp.GetTombstoned())
	}
}

func TestPassportMintRequiresInviteExpiresAt(t *testing.T) {
	s := &PassportGRPCServer{Store: passport.NewStore(nil, nil)}
	_, err := s.MintOrJoinPassport(context.Background(), &tenantv1.MintOrJoinPassportRequest{
		TenantSlug: "acme",
	})
	if err == nil {
		t.Fatal("mint without invite_expires_at must be refused")
	}
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", status.Code(err))
	}
}

func TestPassportRefreshRefusesMalformedPassportID(t *testing.T) {
	s := &PassportGRPCServer{Store: passport.NewStore(nil, nil)}
	_, err := s.RefreshPassport(context.Background(), &tenantv1.RefreshPassportRequest{
		PassportId: "not-a-uuid", TenantSlug: "acme",
	})
	if err == nil {
		t.Fatal("refresh with malformed passport_id must be refused")
	}
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", status.Code(err))
	}
}
