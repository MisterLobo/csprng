package booking

import (
	"reflect"
	"strings"
	"testing"

	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
)

// TestBookingProtoBansCallerSuppliedIdentityFields asserts that the booking
// proto request messages carry no caller-supplied identity/authority field:
// no consumer_id, no tenant_id, no actor/org/provider-authority. The browser's
// identity is claim-derived, never body-supplied (ADR-039 D9c/D19b).
func TestBookingProtoBansCallerSuppliedIdentityFields(t *testing.T) {
	reqTypes := []reflect.Type{
		reflect.TypeOf((*bookingv1.CreateBookingRequest)(nil)).Elem(),
		reflect.TypeOf((*bookingv1.GetBookingRequest)(nil)).Elem(),
		reflect.TypeOf((*bookingv1.ConfirmBookingRequest)(nil)).Elem(),
		reflect.TypeOf((*bookingv1.RejectBookingRequest)(nil)).Elem(),
		reflect.TypeOf((*bookingv1.CancelBookingRequest)(nil)).Elem(),
		reflect.TypeOf((*bookingv1.ApplyPaymentSignalRequest)(nil)).Elem(),
	}
	banned := []string{"consumerid", "tenantid", "userid", "actorid", "actor", "orgid", "sub", "kid", "role", "createdby", "cancelledby", "canceledby"}
	for _, rt := range reqTypes {
		t.Run(rt.Name(), func(t *testing.T) {
			for i := 0; i < rt.NumField(); i++ {
				f := rt.Field(i)
				// skip proto internals
				if f.PkgPath != "" {
					continue
				}
				norm := normalizeFieldName(f.Name)
				for _, b := range banned {
					if norm == b {
						t.Errorf("proto request %s carries banned identity field %q", rt.Name(), f.Name)
					}
				}
				// also consumer/tenant anywhere
				if strings.Contains(norm, "consumer") || strings.Contains(norm, "tenant") {
					t.Errorf("proto request %s carries consumer/tenant field %q", rt.Name(), f.Name)
				}
			}
		})
	}
}
