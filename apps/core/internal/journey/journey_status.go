// The server-derived universal journey view (ADR-041d D1, TKT-316m
// Implementation details 1).
//
// `JourneyStatus` is assembled on demand at the seam from the HEAD record.
// It is never client-invented, never serialized onto `tenants.status`, never
// returned as a new wire message, and never stored. `GetStatus` keeps
// returning `TenantStatusResponse` exactly as-is; the universal `stage`
// field is derived here and only here.
package journey

import (
	"fmt"
	"time"
)

// JourneyStatus is the server-derived universal view over one journey.
//
//   - Stage is the D2 universal closed set (StagePending … StageAbandoned),
//     derived on demand via the mapping seam — never stored, never a wire
//     token.
//   - Status is the HEAD wire value verbatim (`tenants.status`).
//   - UpdatedAt is the commit-time transition stamp carried by the row.
type JourneyStatus struct {
	TenantID  string
	Slug      string
	Stage     Stage
	Status    TenantStatus
	UpdatedAt time.Time
}

// JourneyStatusForTenant assembles the server-derived view from the HEAD
// record. It fails closed (error, no view) when the row's wire status has no
// D2 mapping — e.g. `deleted` is out-of-family — so no caller can mint a
// stage that the mapping table does not license.
func JourneyStatusForTenant(t *Tenant) (JourneyStatus, error) {
	if t == nil {
		return JourneyStatus{}, fmt.Errorf("journey status: nil tenant record")
	}
	stage, ok := UniversalStageFor(t.Status)
	if !ok {
		return JourneyStatus{}, fmt.Errorf("journey status: wire status %q has no D2 mapping (out-of-family or unknown)", string(t.Status))
	}
	return JourneyStatus{
		TenantID:  t.ID,
		Slug:      t.Slug,
		Stage:     stage,
		Status:    t.Status,
		UpdatedAt: t.UpdatedAt,
	}, nil
}
