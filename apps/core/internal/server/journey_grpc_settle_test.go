// TKT-087: production journey wiring must settle the tenant row.
// newJourneyService previously built a bare WorkflowProvisionStarter,
// leaving OnComplete nil so rows wedged at provisioning forever. These
// tests prove the WireProvisioning joint (same style as the journey
// package's TestWireProvisioningEndToEnd) without a live DB or server:
// openDB only opens (lazy) — no I/O runs here.
package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/journey"
	"github.com/google/uuid"
)

func TestNewJourneyServiceWiresSettleBack(t *testing.T) {
	svc := newJourneyService(authz.NewBootstrapRegistry(), config.LoadConfig())
	if svc == nil {
		t.Fatal("newJourneyService returned nil")
	}
	if svc.Exec == nil {
		t.Fatal("service Exec must be wired (in-process executor)")
	}
	if svc.Provisioner == nil {
		t.Fatal("service Provisioner must be wired")
	}

	// The starter must be the WireProvisioning joint over the SAME
	// executor the service serves status from — not a bare struct.
	starter, ok := svc.Provisioner.(*journey.WorkflowProvisionStarter)
	if !ok {
		t.Fatalf("Provisioner = %T, want *journey.WorkflowProvisionStarter", svc.Provisioner)
	}
	exec, ok := svc.Exec.(*journey.InProcessExecutor)
	if !ok {
		t.Fatalf("Exec = %T, want *journey.InProcessExecutor", svc.Exec)
	}
	if starter.Exec != exec {
		t.Error("starter must share the service executor (status + settle observe the same runs)")
	}

	// The structural fix: terminal runs settle the row. A nil hook
	// reproduces the TKT-087 wedge (row stuck at provisioning).
	if exec.OnComplete == nil {
		t.Error("executor OnComplete is nil: terminal workflow results would never settle the tenant row (TKT-087 row-wedge)")
	}
}

func TestNewJourneyServiceSettleTargetsServiceStore(t *testing.T) {
	// Settle must write the store the service reads — the SAME handle
	// passed to both Service.Tenants and WireProvisioning — never a
	// split-brain copy. Drive the wired OnComplete hook with a terminal
	// success and prove the row transitions in svc.Tenants.
	svc := newJourneyService(authz.NewBootstrapRegistry(), config.LoadConfig())
	exec, ok := svc.Exec.(*journey.InProcessExecutor)
	if !ok {
		t.Fatalf("Exec = %T, want *journey.InProcessExecutor", svc.Exec)
	}
	if exec.OnComplete == nil {
		t.Skip("OnComplete unwired (covered by TestNewJourneyServiceWiresSettleBack)")
	}

	mem, ok := svc.Tenants.(*journey.MemTenantStore)
	if !ok {
		// Bun branch (default config lazily opens a DB handle): no
		// live DB in unit tests per the ticket, so force the memstore
		// fallback (empty DatabaseURL) for the row-transition proof.
		// The hook-targeting argument holds by construction — both
		// branches pass their own Tenants handle to WireProvisioning.
		cfg := config.LoadConfig()
		cfg.DatabaseURL = ""
		svc = newJourneyService(authz.NewBootstrapRegistry(), cfg)
		exec, ok = svc.Exec.(*journey.InProcessExecutor)
		if !ok {
			t.Fatalf("Exec = %T, want *journey.InProcessExecutor", svc.Exec)
		}
		if exec.OnComplete == nil {
			t.Fatal("memstore branch must also wire OnComplete")
		}
		mem, ok = svc.Tenants.(*journey.MemTenantStore)
		if !ok {
			t.Fatalf("fallback store = %T, want *journey.MemTenantStore", svc.Tenants)
		}
	}

	ctx := context.Background()
	id := uuid.NewString()
	if err := mem.Insert(ctx, &journey.Tenant{
		ID: id, Slug: "settle-me", Subdomain: "settle-me", Name: "Settle",
		SchemaName: "tenant_settle-me", Status: journey.StatusProvisioning,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	exec.OnComplete(journey.ProvisionWorkflowInput{TenantID: id, Slug: "settle-me"},
		journey.WorkflowResult{Succeeded: true})

	row, err := svc.Tenants.FindByID(ctx, id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if row.Status != journey.StatusActive {
		t.Errorf("status = %q, want active: settle hook must target the service store", row.Status)
	}
}
