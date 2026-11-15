// Payment RPCs (TKT-316g, ADR-047 D-Ext-Cred / D-Ext-Sub at the
// 2026-11-15 dispatch). The first-admin money gate: creating the
// SetupIntent the browser confirms, and the save leg that stores the
// confirmed pm id (mask-only thereafter) and fires the ordinary SaaS
// subscription against the operator-pinned plan cell read back from
// the tenant record.
//
// Discipline:
//   - the accepted window read is the STAGE half —
//     stage ∈ {wizard_in_progress, provisioning} — enforced at the
//     service for both session classes; the ROLE half rides the
//     assertion gate at the server layer (never a token discriminator,
//     never a label, never a routing literal). Out-of-window refuses
//     with the accept-family denial (CodeForbidden → PermissionDenied
//     → generic 404 at the edge), indistinguishable from unknown-slug,
//     never stronger than /accept.
//   - the pm id and the client secret are never logged, never audited,
//     never serialized anywhere; the idempotency key is payload-carried
//     verbatim end to end (request-level Stripe Idempotency-Key on the
//     attach/swap leg) and never inspected, never logged.
//   - the subscription fire reads the plan cell from the tenant record
//     only — never from the client, never re-selected here; the plan
//     cell stays ABSENT (or 'starter'-class) until the activation
//     confirm writes it (ADR-012a D-12 ruling, activation-time); a
//     cell with no sellable Price fail-closes the fire — never a
//     default, never an inference.
//   - NO other tenant-row field is patched: payment_method_id +
//     UpdatedAt only. The subscription id is NOT persisted here (the
//     pin is exact: stores the pm id, patches nothing else); re-entry
//     is keyed off the row's subscription_id once a persistence writer
//     exists elsewhere in the family.
//   - Neither RPC emits audit rows. The charge rides the ADR-012a D8
//     TenantPlanConfirmed/Failed pair at the confirm seam (the
//     activation confirm, admitPlanConfirm) — minting pm-save audit
//     residue here is forbidden by the no-new-audit-classes pin.
package journey

import (
	"context"
	"errors"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/payments"
)

const (
	paymentMethodIDPrefix    = "pm_"
	paymentMethodIDMaxLength = 255
	paymentIdempotencyMinLen = 1
	paymentIdempotencyMaxLen = 255
)

// paymentStageIncomplete reports whether the tenant org phase is
// incomplete — the accepted window for tenant-bound payment seams.
func paymentStageIncomplete(s TenantStatus) bool {
	return s == StatusWizardInProgress || s == StatusProvisioning
}

// authorizePaymentWindow enforces the stage half of the accepted
// discriminant for every caller reaching the service. The role half is
// the server-layer assertion gate's; both are fail-closed, and the
// denial is byte-compatible with the accept family's (forbidden →
// PermissionDenied → generic 404 at the edge; no oracle).
func (s *Service) authorizePaymentWindow(t *Tenant) error {
	if t == nil {
		return &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if !paymentStageIncomplete(t.Status) {
		return &JourneyError{Code: CodeForbidden, Message: "payment is only available while the tenant org phase is incomplete", HTTPStatus: 403}
	}
	return nil
}

// paymentSession loads the tenant row for a payment RPC: resolves
// slug → id, enforces the caller's own-row/tenant-admin binding and
// the stage window, adopts the continuation binding for mutating
// callers, and rejects a missing/blank idempotency key on the money
// path. The role half of the discriminant has already run at the
// server layer for the assertion leg (assertion ⇒ b2.org_admin gate).
func (s *Service) paymentSession(ctx context.Context, sess *authz.BootstrapSession, slug string) (*Tenant, error) {
	if sess == nil || sess.Subject == "" {
		return nil, &JourneyError{Code: CodeUnauthorized, Message: "authentication required", HTTPStatus: 401}
	}
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return nil, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return nil, err
	}
	if err := s.adoptContinuation(sess, t.ID); err != nil {
		return nil, err
	}
	if err := s.authorizePaymentWindow(t); err != nil {
		return nil, err
	}
	return t, nil
}

// paymentKeyShape validates the caller-minted idempotency key at the
// boundary: non-empty, bounded, no whitespace or control material.
// The key is passed verbatim downstream; this is a shape check, never
// an inspection.
func paymentKeyShape(key string) error {
	k := strings.TrimSpace(key)
	if len(k) < paymentIdempotencyMinLen || len(k) > paymentIdempotencyMaxLen {
		return errValidationf("idempotency_key must be 1-%d chars", paymentIdempotencyMaxLen)
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if c < 0x21 || c > 0x7e {
			return errValidationf("idempotency_key carries unsafe material")
		}
	}
	return nil
}

// paymentMethodIDShape validates the pm_…-class reference at the
// boundary: the closed prefix, bounded, opaque, no whitespace/control.
// The value is never echoed on any response or log line.
func paymentMethodIDShape(id string) error {
	id = strings.TrimSpace(id)
	if !strings.HasPrefix(id, paymentMethodIDPrefix) {
		return errValidationf("payment_method_id must be a pm_…-class reference")
	}
	if len(id) > paymentMethodIDMaxLength {
		return errValidationf("payment_method_id must be at most %d chars", paymentMethodIDMaxLength)
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c < 0x21 || c > 0x7e {
			return errValidationf("payment_method_id carries unsafe material")
		}
	}
	return nil
}

// paymentBackendUnavailable is the fail-closed 503 for an absent or
// unavailable payment seam (the production wiring at HEAD constructs
// no sibling ports — the honest backend-absent state) — availability,
// never a fabricated success.
func paymentBackendUnavailable(msg string) error {
	if msg == "" {
		msg = "payment backend unavailable"
	}
	return &JourneyError{Code: CodePaymentBackendUnavailable, Message: msg, HTTPStatus: 503}
}

// paymentRefSelection reports whether a subscription anchor already
// exists on the tenant row (the re-entry case: attach/swap rather
// than a second create — never a duplicate subscription).
func paymentRefSelection(t *Tenant) (string, bool) {
	if t == nil || t.SubscriptionID == nil {
		return "", false
	}
	s := strings.TrimSpace(*t.SubscriptionID)
	if s == "" {
		return "", false
	}
	return s, true
}

// CreatePaymentSetupIntent mints the SetupIntent the browser confirms
// against the tenant-anchored platform customer (get-or-create, keyed
// to the canonical tenants.id; a D5 retry never double-creates the
// customer). The client secret is returned and never logged.
func (s *Service) CreatePaymentSetupIntent(ctx context.Context, sess *authz.BootstrapSession, slug, idemKey string) (PaymentSetupIntentResponse, error) {
	var empty PaymentSetupIntentResponse
	t, err := s.paymentSession(ctx, sess, slug)
	if err != nil {
		return empty, err
	}
	if err := paymentKeyShape(idemKey); err != nil {
		return empty, err
	}
	key := strings.TrimSpace(idemKey)
	op := "setup_intent:" + t.ID
	var replayed PaymentSetupIntentResponse
	if hit, _, err := s.replay(ctx, op, key, &replayed); err != nil {
		return empty, err
	} else if hit {
		return replayed, nil
	}

	if s.Payment == nil {
		return empty, paymentBackendUnavailable("")
	}
	cust, err := s.Payment.GetOrCreateCustomer(ctx, payments.GetOrCreateCustomerRequest{
		TenantID:       t.ID,
		IdempotencyKey: key,
	})
	if err != nil {
		return empty, paymentBackendUnavailable("")
	}
	si, err := s.Payment.CreateSetupIntent(ctx, payments.CreateSetupIntentRequest{
		CustomerRef:    cust.CustomerRef,
		IdempotencyKey: key,
	})
	if err != nil {
		return empty, paymentBackendUnavailable("")
	}
	if si.ClientSecret == "" {
		return empty, paymentBackendUnavailable("")
	}
	out := PaymentSetupIntentResponse{ClientSecret: si.ClientSecret}
	s.storeOutcome(ctx, op, key, 200, out)
	return out, nil
}

// SavePaymentMethod stores the confirmed pm id on the tenant row
// (mask-only thereafter; NO other fields patched), then fires the
// ordinary SaaS subscription against the plan cell read back from the
// tenant record: attach/swap (UpdateSubscriptionPlan) when a
// subscription already anchors the row, create otherwise — never a
// second subscription on re-entry. The caller key rides both legs and
// the attach/swap leg carries it as Stripe's request-level
// Idempotency-Key; it never enters metadata or logs; neither the
// client secret nor the pm id is ever logged.
func (s *Service) SavePaymentMethod(ctx context.Context, sess *authz.BootstrapSession, slug, paymentMethodID, idemKey string) (SavePaymentMethodResponse, error) {
	var empty SavePaymentMethodResponse
	t, err := s.paymentSession(ctx, sess, slug)
	if err != nil {
		return empty, err
	}
	if err := paymentMethodIDShape(paymentMethodID); err != nil {
		return empty, err
	}
	if err := paymentKeyShape(idemKey); err != nil {
		return empty, err
	}
	pmID := strings.TrimSpace(paymentMethodID)
	key := strings.TrimSpace(idemKey)
	op := "save_method:" + t.ID
	var replayed SavePaymentMethodResponse
	if hit, _, err := s.replay(ctx, op, key, &replayed); err != nil {
		return empty, err
	} else if hit {
		return replayed, nil
	}
	if s.Payment == nil {
		return empty, paymentBackendUnavailable("")
	}

	cust, err := s.Payment.GetOrCreateCustomer(ctx, payments.GetOrCreateCustomerRequest{
		TenantID:       t.ID,
		IdempotencyKey: key,
	})
	if err != nil {
		return empty, paymentBackendUnavailable("")
	}
	if _, err := s.Payment.SavePaymentMethod(ctx, payments.SavePaymentMethodRequest{
		CustomerRef:      cust.CustomerRef,
		PaymentMethodRef: pmID,
		IdempotencyKey:   key,
	}); err != nil {
		return empty, paymentBackendUnavailable("")
	}

	// Store the pm id — the ONE field (plus UpdatedAt) this RPC may
	// write. Re-reads of the row project payment_method_present from
	// here; the raw id never crosses a boundary.
	t.PaymentMethodID = &pmID
	t.UpdatedAt = s.clock()
	if err := s.Tenants.Update(ctx, t); err != nil {
		return empty, paymentBackendUnavailable("")
	}

	// Fire the ordinary SaaS subscription against the plan cell read
	// back from the tenant record. Attach/swap when a subscription
	// already anchors the row — never a second create on re-entry.
	if s.Subscriptions == nil {
		return empty, paymentBackendUnavailable("")
	}
	subRef, hasSub := paymentRefSelection(t)
	if hasSub {
		_, err = s.Subscriptions.UpdateSubscriptionPlan(ctx, payments.UpdateSubscriptionPlanRequest{
			SubscriptionRef:  subRef,
			PlanKey:          t.Plan,
			PaymentMethodRef: pmID,
			IdempotencyKey:   key,
		})
	} else {
		_, err = s.Subscriptions.CreateSubscription(ctx, payments.CreateSubscriptionRequest{
			CustomerRef:      cust.CustomerRef,
			PlanKey:          t.Plan,
			PaymentMethodRef: pmID,
			IdempotencyKey:   key,
		})
	}
	if err != nil {
		return empty, paymentFireError(err)
	}

	out := SavePaymentMethodResponse{Saved: true}
	s.storeOutcome(ctx, op, key, 200, out)
	return out, nil
}

// paymentFireError maps a subscription fire failure onto the closed
// error discipline: the deterministic price-resolution refusals are
// 422-class (the operator-pinned plan has no sellable Price — a
// refusal a retry cannot fix); everything else is the fail-closed 503
// availability signal. The D8 plan-confirm pair belongs to the
// activation confirm (admitPlanConfirm), never here.
func paymentFireError(err error) error {
	switch {
	case errors.Is(err, payments.ErrPlanPriceUnresolved),
		errors.Is(err, payments.ErrPlanPriceAmbiguous),
		errors.Is(err, payments.ErrPlanPriceMetadataMismatch):
		return &JourneyError{Code: CodePlanConfirmRefused, Message: "the plan change could not be confirmed", HTTPStatus: 422}
	case errors.Is(err, payments.ErrNotFound):
		// The stored subscription anchor is unresolvable — never
		// silently fall back to a second create; reconciliation is the
		// operator's call.
		return paymentBackendUnavailable("")
	default:
		return paymentBackendUnavailable("")
	}
}
