package server

import (
	"testing"

	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
)

// TKT-381: every persisted journey.TenantStatus token must have a wire
// representation. A missing case used to fall through to UNSPECIFIED, which
// made the gateway/ops REST mappers throw and `/status` 404 on legitimate
// Phase 1/2 states (notably pending_accept after TKT-380).
func TestJourneyStatusToProtoCoversEveryPersistedStatus(t *testing.T) {
	cases := []struct {
		name     string
		status   journey.TenantStatus
		expected tenantv1.TenantStatus
	}{
		{"wizard_in_progress", journey.StatusWizardInProgress, tenantv1.TenantStatus_TENANT_STATUS_WIZARD_IN_PROGRESS},
		{"provisioning", journey.StatusProvisioning, tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING},
		{"active", journey.StatusActive, tenantv1.TenantStatus_TENANT_STATUS_ACTIVE},
		{"provisioning_failed", journey.StatusProvisioningFailed, tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING_FAILED},
		{"suspended", journey.StatusSuspended, tenantv1.TenantStatus_TENANT_STATUS_SUSPENDED},
		{"deleted", journey.StatusDeleted, tenantv1.TenantStatus_TENANT_STATUS_DELETED},
		{"abandoned", journey.StatusAbandoned, tenantv1.TenantStatus_TENANT_STATUS_ABANDONED},
		{"pending", journey.StatusPending, tenantv1.TenantStatus_TENANT_STATUS_PENDING},
		{"pending_accept", journey.StatusPendingAccept, tenantv1.TenantStatus_TENANT_STATUS_PENDING_ACCEPT},
		{"waiting_for_payment", journey.StatusWaitForPayment, tenantv1.TenantStatus_TENANT_STATUS_WAITING_FOR_PAYMENT},
		{"past_due", journey.StatusPastDue, tenantv1.TenantStatus_TENANT_STATUS_PAST_DUE},
		{"payment_failed", journey.StatusPaymentFailed, tenantv1.TenantStatus_TENANT_STATUS_PAYMENT_FAILED},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := journeyStatusToProto(tc.status)
			if got != tc.expected {
				t.Fatalf("journeyStatusToProto(%q) = %v (%d), want %v (%d)",
					tc.status, got, got, tc.expected, tc.expected)
			}
			if got == tenantv1.TenantStatus_TENANT_STATUS_UNSPECIFIED {
				t.Fatalf("journeyStatusToProto(%q) returned UNSPECIFIED for a persisted status", tc.status)
			}
		})
	}
}

// Unknown tokens still fail closed to UNSPECIFIED — the map is exhaustive
// over the pinned persisted set, not permissive.
func TestJourneyStatusToProtoUnknownFailsClosed(t *testing.T) {
	if got := journeyStatusToProto(journey.TenantStatus("not_a_persisted_status")); got != tenantv1.TenantStatus_TENANT_STATUS_UNSPECIFIED {
		t.Fatalf("unknown status mapped to %v, want UNSPECIFIED", got)
	}
}
