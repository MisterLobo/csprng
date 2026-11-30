// SaaS-lane structural Stripe shell mint (ADR-027b D1/D5/D9/D11/D16/D17).
//
// At plan confirm the SaaS lane mints three STRUCTURAL artefacts through
// the port family — an email-less Customer, an unactivated/incomplete
// Subscription, and that Subscription's unpaid first Invoice — never a
// charge, never a payment attempt, never an entitlement, never a direct
// SDK call in domain code. The Stripe SDK stays in internal/payments'
// adapters.
//
// The first Invoice is created BY STRIPE as part of `default_incomplete`
// subscription creation (the subscription adapter surfaces its opaque
// ref); there is no second explicit invoice create — that call was the
// HTTP 400 resource_missing source. The invoice ref is deliberately NOT
// persisted (ADR-027b D10, Deferred row 6).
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
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/csprng/core/internal/payments"
)

// The fixed provider params of each shell leg. These are part of the
// idempotency-key payload: Stripe binds a key to the params of its FIRST
// use and 400s if the same key later carries different params (observed
// 2026-11-20 when payment_behavior changed allow_incomplete →
// default_incomplete). ANY change to the adapter's request shape MUST
// change the matching token below so a replay never collides with a key
// bound to the old shape. The adapter-side wire tests pin these values.
const (
	shellCustomerShape     = "email_less|tenant_id_metadata_only|no_payment_method"
	shellSubscriptionShape = "payment_behavior=default_incomplete|collection_method=charge_automatically|no_default_payment_method"
)

// shellIdempotencyKey derives a per-REQUEST key for one shell leg. The
// namespace is the tenant row's own anchor scoped by act (ADR-027b D11:
// `shell-customer` / `shell-subscription`), and the suffix is a digest of
// the COMPLETE request payload — tenant anchor, act, the actual leg
// params (customer ref, plan/Price cell) and the fixed provider shape.
//
// This satisfies BOTH bindings without conflict:
//   - D11: never client-supplied; an IDENTICAL replay derives the SAME key,
//     so Stripe reuses the already-minted object instead of orphaning one;
//   - user ruling 2026-11-20 "DO NOT REUSE IDEMPOTENCY KEYS": a CHANGED
//     request (different plan/Price, customer, payment behavior or
//     collection method) derives a DIFFERENT key, so no key is ever reused
//     with different parameters.
//
// Length-prefixed fields prevent delimiter collisions between params.
func shellIdempotencyKey(tenantID, act string, params ...string) string {
	h := sha256.New()
	write := func(s string) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(s)))
		_, _ = h.Write(n[:])
		_, _ = h.Write([]byte(s))
	}
	write("shell")
	write(act)
	write(strings.TrimSpace(tenantID))
	for _, p := range params {
		write(p)
	}
	return "shell-" + act + "-" + hex.EncodeToString(h.Sum(nil)[:12])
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
	if s.Tenants == nil || s.Payment == nil || s.Subscriptions == nil {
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
		IdempotencyKey: shellIdempotencyKey(anchor, "customer", shellCustomerShape),
	})
	if err != nil {
		return err
	}
	// (b) Unactivated Subscription against that Customer. Stripe creates
	// the unpaid first Invoice as part of this call under
	// `default_incomplete` (no payment attempt, invoice auto_advance=false).
	// The adapter refuses a shell with no first Invoice ref; no separate
	// invoice create is made (it was the no-PM 400 source).
	subscription, err := s.Subscriptions.CreateUnactivatedSubscription(ctx, payments.CreateUnactivatedSubscriptionRequest{
		CustomerRef:    customer.CustomerRef,
		PlanKey:        planKey,
		IdempotencyKey: shellIdempotencyKey(anchor, "subscription", customer.CustomerRef, planKey, shellSubscriptionShape),
	})
	if err != nil {
		return err
	}
	if subscription.Status != payments.SubscriptionIncomplete || strings.TrimSpace(subscription.FirstInvoiceRef) == "" {
		return errors.New("shell mint: subscription is not an unactivated shell with a first invoice")
	}

	// ONE mutation fills BOTH projection cells (D17). The first invoice
	// ref is intentionally not carried by any tenant column (D10).
	ref := subscription.SubscriptionRef
	status := payments.SubscriptionIncomplete
	t.SubscriptionID = &ref
	t.SubscriptionStatus = &status
	return s.Tenants.Update(ctx, t)
}
