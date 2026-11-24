// Ordinary SaaS confirm binding (TKT-316g, ADR-012a D5/D6/D8 — the
// dispatch-corrections ruling 3 replacement for the fail-closed
// production binding, authorized 2026-11-15).
//
// The binding is the ONLY producer of PlanConfirmAccepted besides the
// test stub seam, and it is built strictly on the sibling ports and the
// confirm-seam discipline — never on a webhook, never on a raw webhook
// flip, never on a client-supplied cell:
//
//   - the tenant's `tenants.subscription_id` anchor is read from the
//     tenant record (never from the client, never from Stripe metadata);
//   - the subscription must report a mapped `active` (or `incomplete`)
//     status through the port's closed vocabulary — the activation-time
//     D-12 corroboration (2026-11-15 dispatch ruling pin 3): the plan
//     cell is written at the activation confirm, so a lapsed/unpaid/
//     canceled subscription corroborates nothing and is refused;
//   - the plan cell must re-resolve to exactly one active sellable
//     Price whose `metadata.plan_key` equals it (ADR-012a D5);
//   - any read failure, undecidable state, zero/multiple Price, or
//     mismatched metadata refuses — never a guess, never a fabricated
//     accepted (refusal classes stay sanity_undecidable-class wherever
//     the state is undecidable; metadata classes ride the D8 closed
//     vocabulary where the state is decidable);
//   - no webhook is read; no raw webhook flips anything; the audit
//     pair (TenantPlanConfirmed / TenantPlanConfirmedFailed) is
//     emitted by admitPlanConfirm strictly around the verdict, exactly
//     as for the fail-closed binding — this seam mints no new classes.
//
// Wiring discipline: the production composition root sets this binding
// on Service.PlanConfirm only when the platform sibling ports were
// constructed through the composed wiring seam (TKT-316j/k, extended by
// TKT-316g). Otherwise the nil PlanConfirm keeps the fail-closed
// default (FailClosedPlanConfirmSeam) — every confirm refuses, no
// verdict is ever fabricated. Handlers never construct this binding.
package journey

import (
	"context"
	"errors"
	"github.com/csprng/core/internal/coreexit"
	"strings"

	"github.com/csprng/core/internal/payments"
)

// PlanPriceResolver is the confirm-time price corroboration the
// ordinary SaaS binding requires (ADR-012a D5): the plan cell must
// resolve to exactly one active sellable Price whose metadata.plan_key
// equals it. *payments.StripeSubscriptionPort satisfies it in
// production; tests inject stubs.
type PlanPriceResolver interface {
	ResolveSellablePrice(ctx context.Context, planKey string) error
}

// subscriptionCorroborator is the subscription-status read the ordinary
// SaaS binding requires — the closed-vocabulary SubscriptionStatus
// surface, satisfied by payments.SubscriptionPort. Named separately so
// the corroboration contract is explicit at the seam.
type subscriptionCorroborator interface {
	SubscriptionStatus(ctx context.Context, req payments.SubscriptionStatusRequest) (payments.SubscriptionStatusResult, error)
}

// OrdinarySaaSPlanConfirm is the ordinary SaaS confirm binding. The
// zero value refuses every confirm (fail-closed by construction): no
// dependency is ever guessed, and a missing leg never yields an
// accepted verdict.
type OrdinarySaaSPlanConfirm struct {
	// Tenants resolves the addressed tenant row — the only carrier of
	// the subscription anchor this seam reads.
	Tenants TenantStore
	// Subscriptions is the platform ordinary SaaS subscription port;
	// only the closed-vocabulary read is consumed here.
	Subscriptions subscriptionCorroborator
	// Prices re-resolves the plan cell at confirm time.
	Prices PlanPriceResolver
}

var _ PlanConfirmSeam = OrdinarySaaSPlanConfirm{}

// ConfirmPlan implements PlanConfirmSeam. Any undecidable state — a
// missing/blank plan cell, an unreadable tenant record, an absent
// subscription anchor, a failed/unmapped subscription read, or an
// unresolvable price cell — refuses with a fail-closed verdict, never
// PlanConfirmAccepted.
func (o OrdinarySaaSPlanConfirm) ConfirmPlan(ctx context.Context, tenantID, planKey string) PlanConfirmVerdict {
	plan := strings.TrimSpace(planKey)
	if plan == "" {
		coreexit.LogCoreExit("journey.ConfirmPlan", coreexit.ReasonValidationFailed, coreexit.CauseInvalidRequest, coreexit.StatusError)
		return PlanConfirmRefusedSanityUndecidable
	}
	if o.Tenants == nil || o.Subscriptions == nil || o.Prices == nil {
		// A missing leg can never corroborate — fail closed, never a
		// fabricated accepted.
		return PlanConfirmRefusedSanityUndecidable
	}
	row, err := o.Tenants.FindByID(ctx, tenantID)
	if err != nil || row == nil {
		// An indeterminate tenant read is undecidable — never a guess.
		return PlanConfirmRefusedSanityUndecidable
	}
	anchor, ok := paymentRefSelection(row)
	if !ok {
		// No subscription anchored on the record: there is no
		// attach/swap to corroborate, so the confirm cannot pass.
		return PlanConfirmRefusedSanityUndecidable
	}
	st, err := o.Subscriptions.SubscriptionStatus(ctx, payments.SubscriptionStatusRequest{SubscriptionRef: anchor})
	if err != nil {
		// A failed or unmapped read is undecidable — never a guess.
		return PlanConfirmRefusedSanityUndecidable
	}
	switch st.Status {
	case payments.SubscriptionActive, payments.SubscriptionIncomplete:
		// Corroborating per the activation-time D-12 ruling: the plan
		// cell is written at the activation confirm, against a
		// subscription that is active or still completing.
	default:
		// past_due / canceled / unpaid — a lapsed, canceled or unpaid
		// subscription corroborates no grant; refuse.
		return PlanConfirmRefusedSanityUndecidable
	}
	if err := o.Prices.ResolveSellablePrice(ctx, plan); err != nil {
		switch {
		case errors.Is(err, payments.ErrPlanPriceUnresolved):
			return PlanConfirmRefusedMetadataAbsent
		case errors.Is(err, payments.ErrPlanPriceMetadataMismatch):
			return PlanConfirmRefusedMetadataMismatch
		case errors.Is(err, payments.ErrPlanPriceAmbiguous):
			// Multiple sellable Prices carry the cell — the seam never
			// guesses a winner.
			return PlanConfirmRefusedSanityUndecidable
		default:
			// Read failure, circuit open, or anything else undecidable.
			return PlanConfirmRefusedSanityUndecidable
		}
	}
	return PlanConfirmAccepted
}
