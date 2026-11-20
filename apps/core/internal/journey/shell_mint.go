// SaaS-lane structural Stripe shell mint (ADR-027b D1/D9/D11/D16/D17).
//
// At plan confirm the SaaS lane mints three STRUCTURAL artefacts through
// the port family — an email-less Customer, an unactivated/incomplete
// Subscription and an unpaid first Invoice — never a charge, never an
// entitlement, never a direct SDK call in domain code. The Stripe SDK
// stays in internal/payments' adapters.
//
// The mint writes BOTH tenant projection cells in ONE TenantStore.Update
// (D17): subscription_id = the minted opaque Subscription ref, and
// subscription_status = the mapped shell state (SubscriptionIncomplete).
// subscription_status is corroborating telemetry only — ConfirmPlan
// still reads status LIVE from the port (plan_confirm_saas.go), so this
// write changes no admission decision.
package journey

import (
	"context"
	"errors"
	"strings"

	"github.com/csprng/core/internal/payments"
)

// shellKeyScope derives the idempotency namespace from the tenant row's
// own anchor, scoped per act. The key is never client-supplied (ADR-027b
// D11): a replay of the same plan confirm reuses the already-minted
// Stripe objects instead of orphaning a second.
func shellKeyScope(tenantID, act string) string {
	return "shell-" + act + ":" + strings.TrimSpace(tenantID)
}

// mintStructuralShell mints the structural shell and persists its anchor
// BEFORE ConfirmPlan runs. Every failure — a missing leg, a refused mint,
// or a failed row write — is returned to admitPlanConfirm, which refuses
// audit-first and writes no plan/entitlement (D3/D11). Port errors carry
// opaque refs only; no email, key, or raw provider data enters them.
func (s *Service) mintStructuralShell(ctx context.Context, t *Tenant, plan string) error {
	if t == nil {
		return errors.New("shell mint: nil tenant row")
	}
	if s.Tenants == nil || s.Payment == nil || s.Subscriptions == nil || s.Invoices == nil {
		return errors.New("shell mint: a shell-mint leg is absent")
	}
	anchor := strings.TrimSpace(t.ID)
	if anchor == "" {
		return errors.New("shell mint: empty tenant anchor")
	}
	planKey := strings.TrimSpace(plan)
	if planKey == "" {
		return errors.New("shell mint: empty plan cell")
	}

	// (a) Email-less Customer — tenant-id metadata only, no PM (D16).
	customer, err := s.Payment.CreateShellCustomer(ctx, payments.CreateShellCustomerRequest{
		TenantID:       anchor,
		IdempotencyKey: shellKeyScope(anchor, "customer"),
	})
	if err != nil {
		return err
	}
	// (b) Unactivated Subscription against that Customer (D10).
	subscription, err := s.Subscriptions.CreateUnactivatedSubscription(ctx, payments.CreateUnactivatedSubscriptionRequest{
		CustomerRef:    customer.CustomerRef,
		PlanKey:        planKey,
		IdempotencyKey: shellKeyScope(anchor, "subscription"),
	})
	if err != nil {
		return err
	}
	if subscription.Status != payments.SubscriptionIncomplete {
		return errors.New("shell mint: subscription is not an unactivated shell")
	}
	// (c) Unpaid first Invoice — no payment method, never finalized.
	if _, err := s.Invoices.CreateUnpaidInvoice(ctx, payments.CreateUnpaidInvoiceRequest{
		CustomerRef:     customer.CustomerRef,
		SubscriptionRef: subscription.SubscriptionRef,
		IdempotencyKey:  shellKeyScope(anchor, "invoice"),
	}); err != nil {
		return err
	}

	// (d) ONE mutation fills BOTH projection cells (D17).
	ref := subscription.SubscriptionRef
	status := payments.SubscriptionIncomplete
	t.SubscriptionID = &ref
	t.SubscriptionStatus = &status
	return s.Tenants.Update(ctx, t)
}
