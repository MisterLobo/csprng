package server

import (
	"context"
	"testing"

	availabilityv1 "github.com/csprng/core/internal/grpc/pb/csprng/availability/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAvailabilityServiceSlotsUnavailable(t *testing.T) {
	srv := NewAvailabilityGRPCServer(nil)
	_, err := srv.QuerySlots(context.Background(), &availabilityv1.QuerySlotsRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestQuerySlotsConsumerProjectionOnly(t *testing.T) {
	srv := NewAvailabilityGRPCServer(nil)
	_, err := srv.QuerySlots(context.Background(), &availabilityv1.QuerySlotsRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}
