package server

import (
	"testing"

	booking "github.com/csprng/core/internal/booking"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestMapAPIErrorToGRPCStatusCoverage is the TKT-397 regression bar: every
// status constant defined in booking/errors.go must map to its pinned gRPC
// code, and the domain Message must survive unchanged. It is deliberately a
// single table-driven function with no t.Run subtests so the AC1 PASS-count
// guard sees exactly one "--- PASS:" line. Assertions use only status.Code
// and status.Convert(...).Message() -- never raw error strings or log text.
func TestMapAPIErrorToGRPCStatusCoverage(t *testing.T) {
	cases := []struct {
		name      string
		apiStatus int
		wantCode  codes.Code
	}{
		{"unauthorized 401", booking.StatusUnauthorized, codes.Unauthenticated},
		{"conflict 409", booking.StatusConflict, codes.Aborted},
		{"forbidden 403", booking.StatusForbidden, codes.PermissionDenied},
		{"not found 404", booking.StatusNotFound, codes.NotFound},
		{"unprocessable 422", booking.StatusUnprocessable, codes.FailedPrecondition},
		{"internal 500", booking.StatusInternal, codes.Internal},
		{"unavailable 503", booking.StatusUnavailable, codes.Unavailable},
	}

	for _, tc := range cases {
		apiErr := &booking.APIError{
			Status:  tc.apiStatus,
			Code:    "TEST_CODE",
			Message: "domain message: " + tc.name,
		}
		err := mapAPIErrorToGRPC(apiErr)
		require.Error(t, err)
		require.Equal(t, tc.wantCode, status.Code(err))
		require.Equal(t, apiErr.Message, status.Convert(err).Message())
	}
}
