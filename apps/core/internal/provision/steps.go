// Per-step provisioning entry points (TKT-049 slice B).
//
// Provision.Provision runs the full five-step sequence for the
// provision-slug CLI. The TenantProvisioning workflow (TKT-049 slice B,
// apps/core/internal/journey/provision_workflow*.go) needs the SAME steps
// as individually invokable activities — one activity per infra artifact
// with per-activity retry. RunStep exposes exactly that WITHOUT forking
// logic: it dispatches to the same unexported step funcs (temporal,
// postgres, openBao, valkey, tenants) with the same stored addresses that
// Provision uses. One unit, two entry points (CLI + workflow activities),
// typed errors on both, no subprocess exec anywhere.
package provision

import (
	"context"
	"fmt"
)

// StepName identifies one idempotent infrastructure step. The string
// values intentionally match the frozen T4 polling vocabulary
// (contracts_draft.go ProvisioningStep.Name:
// temporal_namespace|postgres_schema|openbao_path|valkey_prefix|tenant_row)
// so workflow step records project onto GET …/status steps[] verbatim.
type StepName string

const (
	// StepTemporalNamespace ensures the Temporal namespace {slug}.
	StepTemporalNamespace StepName = "temporal_namespace"
	// StepPostgresSchema ensures the Postgres schema tenant_{slug} AND its
	// tables (provisionPostgresSchema: pgx CREATE SCHEMA IF NOT EXISTS
	// followed by models.EnsureTenantSchema over a Bun handle — both
	// idempotent, so pre-existing empty schemas converge and re-runs
	// are no-ops). Extended in place (TKT-090) rather than added as a
	// neighboring step so the journey executor and its frozen step
	// vocabulary need no change; CLI Provision and journey RunStep share
	// the same p.postgres func.
	StepPostgresSchema StepName = "postgres_schema"
	// StepOpenBaoPath ensures the OpenBao transit mount + key {slug}/.
	StepOpenBaoPath StepName = "openbao_path"
	// StepValkeyPrefix verifies Valkey and marks {slug}:provisioned.
	StepValkeyPrefix StepName = "valkey_prefix"
	// StepTenantRow ensures the tenants registry row for slug
	// (create path — INSERT … ON CONFLICT (subdomain); updates to an
	// existing row go through UpdateTenantByID, never this step).
	StepTenantRow StepName = "tenant_row"
)

// OrderedSteps is the canonical activity order. It mirrors the Provision
// sequence: Temporal namespace first (the most likely to fail fast on a
// down scheduler), tenants row last (the registry row must reflect infra
// the earlier steps already ensured).
var OrderedSteps = []StepName{
	StepTemporalNamespace,
	StepPostgresSchema,
	StepOpenBaoPath,
	StepValkeyPrefix,
	StepTenantRow,
}

// RunStep runs exactly one provisioning step for slug. It shares the step
// funcs, addresses, slug validation, and error prefixes of Provision —
// callers observe identical behaviour to a full Provision run restricted
// to that step. Every step is idempotent; re-running a successful step is
// safe, which is what makes per-activity retry (max 3, exponential
// backoff per ADR-011 §6) sound.
//
// An unknown step name is a programmer error and returns an error
// without touching infrastructure.
func (p *DefaultProvisioner) RunStep(ctx context.Context, step StepName, slug string) error {
	if err := ValidateSlug(slug); err != nil {
		return fmt.Errorf("invalid slug: %w", err)
	}
	switch step {
	case StepTemporalNamespace:
		if err := p.temporal(ctx, p.temporalAddr, slug); err != nil {
			return fmt.Errorf("temporal: %w", err)
		}
		return nil
	case StepPostgresSchema:
		if err := p.postgres(ctx, p.dbURL, slug); err != nil {
			return fmt.Errorf("postgres: %w", err)
		}
		return nil
	case StepOpenBaoPath:
		if p.openBaoClient != nil {
			if err := provisionOpenBaoTransitWithClient(p.openBaoClient, p.openBaoAddr, slug); err != nil {
				return fmt.Errorf("openbao: %w", err)
			}
			return nil
		}
		if err := p.openBao(p.openBaoAddr, slug); err != nil {
			return fmt.Errorf("openbao: %w", err)
		}
		return nil
	case StepValkeyPrefix:
		if err := p.valkey(p.valkeyAddr, slug); err != nil {
			return fmt.Errorf("valkey: %w", err)
		}
		return nil
	case StepTenantRow:
		if err := p.tenants(ctx, p.dbURL, slug); err != nil {
			return fmt.Errorf("tenants table: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unknown provisioning step %q", string(step))
	}
}
