// TKT-316m — `journey-status-stage-mapping-matches-wire` (ADR-041d
// Enforcement surface, docs/adr/ADR-041d-universal-journey-state-streaming.md:188).
//
// Every D2 row ↔ HEAD `tenants.status` value, single-sourced from
// stage_mapping.go; total over the closed set; `deleted` and any
// universal literal on the wire fail the mapping. Also carries the
// byte-check obligation on contracts_draft.go's constant block: the
// wire vocabulary and AllowedTransitions must stay byte-frozen.
package journey

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestJourneyStatusStageMappingMatchesWire(t *testing.T) {
	t.Run("journey-status-stage-mapping-matches-wire", func(t *testing.T) {
		// The D2 table, copied row-for-row from ADR-041d D2. If ADR-041d is
		// ever amended, this table moves with it — never independently.
		type d2Row struct {
			universal Stage
			wire      TenantStatus
			wantOK    bool
		}
		table := []d2Row{
			{StagePending, "", false},                     // invitation-derived; no carrier
			{StagePending, StatusWizardInProgress, false}, // pending has no carrier at all
			{StageWizardInProgress, StatusWizardInProgress, true},
			{StageProvisioning, StatusProvisioning, true},
			{StageComplete, StatusActive, true},
			{StageProvisioningFailed, StatusProvisioningFailed, true},
			{StageSuspended, StatusSuspended, true},
			{StageAbandoned, StatusAbandoned, true},
		}
		for _, row := range table {
			if row.universal == StagePending {
				// pending is the only D2 member with no carrier.
				if got, ok := HeadCarrierFor(StagePending); ok {
					t.Errorf("HeadCarrierFor(pending) = %q, true — want no carrier", got)
				}
				_ = row
				continue
			}
			got, ok := UniversalStageFor(row.wire)
			if ok != row.wantOK {
				t.Errorf("UniversalStageFor(%q) ok = %v, want %v", row.wire, ok, row.wantOK)
				continue
			}
			if ok && got != row.universal {
				t.Errorf("UniversalStageFor(%q) = %q, want %q", row.wire, got, row.universal)
			}
			inv, ok := HeadCarrierFor(row.universal)
			if !ok {
				t.Errorf("HeadCarrierFor(%q) ok = false, want the HEAD carrier", row.universal)
				continue
			}
			if inv != row.wire {
				t.Errorf("HeadCarrierFor(%q) = %q, want %q (round-trip)", row.universal, inv, row.wire)
			}
		}

		// Closed-set totality: every D2 universal member except `pending`
		// has exactly one HEAD carrier, and every carrier maps back.
		stages := UniversalStages()
		if len(stages) != 7 {
			t.Fatalf("UniversalStages() has %d members, want 7 (D2 closed set)", len(stages))
		}
		seen := map[Stage]bool{}
		for _, s := range stages {
			if seen[s] {
				t.Fatalf("UniversalStages() duplicates %q", s)
			}
			seen[s] = true
			if _, ok := HeadCarrierFor(s); !ok && s != StagePending {
				t.Errorf("HeadCarrierFor(%q) ok = false — totality over the closed set broken", s)
			}
		}

		// `deleted` is out-of-family on both directions.
		if got, ok := UniversalStageFor(StatusDeleted); ok {
			t.Errorf("UniversalStageFor(deleted) = %q, true — deleted must map out-of-family", got)
		}

		// The two universal-ONLY literals never resolve as wire values:
		// `pending` (invitation-derived, no row) and `complete` (universal
		// name for `active`) mint no wire token (ADR-041d D2). The other
		// five universal names coincide with HEAD wire literals BY the D2
		// table itself and map to themselves — that is the mapping, not a
		// leak.
		for _, universalOnly := range []Stage{StagePending, StageComplete} {
			if got, ok := UniversalStageFor(TenantStatus(universalOnly)); ok {
				t.Errorf("UniversalStageFor(universal-only literal %q) = %q, true — universal-only literals must not be wire values", universalOnly, got)
			}
		}

		// Byte-check obligation (AC3): the wire vocabulary and
		// AllowedTransitions in contracts_draft.go stay byte-frozen.
		src, err := os.ReadFile("contracts_draft.go")
		if err != nil {
			t.Fatalf("read contracts_draft.go: %v", err)
		}
		for _, lit := range []string{
			`StatusWizardInProgress TenantStatus = "wizard_in_progress"`,
			`StatusProvisioning TenantStatus = "provisioning"`,
			`StatusActive TenantStatus = "active"`,
			`StatusProvisioningFailed TenantStatus = "provisioning_failed"`,
			`StatusSuspended TenantStatus = "suspended"`,
			`StatusDeleted TenantStatus = "deleted"`,
			`StatusAbandoned TenantStatus = "abandoned"`,
			`map[TenantStatus][]TenantStatus{`,
			`StatusWizardInProgress:   {StatusProvisioning, StatusAbandoned},`,
			`StatusProvisioning:       {StatusActive, StatusProvisioningFailed},`,
			`StatusProvisioningFailed: {StatusProvisioning},`,
			`StatusActive:             {StatusSuspended, StatusDeleted},`,
			`StatusSuspended:          {StatusActive, StatusDeleted},`,
		} {
			if !strings.Contains(string(src), lit) {
				t.Errorf("contracts_draft.go byte-check FAILED: missing %q — the wire vocabulary and AllowedTransitions are byte-frozen (ADR-041d D1/D2; TKT-316m AC10)", lit)
			}
		}
		// No universal literal may ever appear as a TenantStatus value in
		// the wire block.
		for _, universal := range []string{`"complete"`, `"pending"`} {
			if strings.Contains(string(src), "TenantStatus = "+universal) {
				t.Errorf("contracts_draft.go mints universal literal %s as a wire value — forbidden (ADR-041d D2)", universal)
			}
		}

		// AllowedTransitions itself is not widened by this build.
		got := map[TenantStatus][]TenantStatus{}
		for k, v := range AllowedTransitions {
			cp := append([]TenantStatus(nil), v...)
			sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
			got[k] = cp
		}
		want := map[TenantStatus][]TenantStatus{
			StatusWizardInProgress:   {StatusAbandoned, StatusProvisioning},
			StatusProvisioning:       {StatusActive, StatusProvisioningFailed},
			StatusProvisioningFailed: {StatusProvisioning},
			StatusActive:             {StatusDeleted, StatusSuspended},
			StatusSuspended:          {StatusActive, StatusDeleted},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("AllowedTransitions widened or narrowed: got %v, want %v (frozen; ADR-041d D2)", got, want)
		}
	})
}

func TestJourneyStatusForTenantFailsClosedOnUnmapped(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	t.Run("journey-status-stage-mapping-matches-wire", func(t *testing.T) {
		if _, err := JourneyStatusForTenant(nil); err == nil {
			t.Error("nil record must fail closed")
		}
		deleted := &Tenant{ID: "id-1", Slug: "acme", Status: StatusDeleted, UpdatedAt: now}
		if _, err := JourneyStatusForTenant(deleted); err == nil {
			t.Error("deleted must fail closed (out-of-family)")
		}
		ok := &Tenant{ID: "id-1", Slug: "acme", Status: StatusActive, UpdatedAt: now}
		view, err := JourneyStatusForTenant(ok)
		if err != nil {
			t.Fatalf("active: %v", err)
		}
		if view.Stage != StageComplete || view.Status != StatusActive || view.TenantID != "id-1" || view.UpdatedAt != now {
			t.Errorf("view = %+v, want stage=complete status=active", view)
		}
	})
}
