// Payment RPCs (TKT-316g, ADR-047 D-Ext-Cred / D-Ext-Sub at the
// 2026-11-15 dispatch). The first-admin money gate: creating the
// SetupIntent the browser confirms, and the save leg that stores the
// confirmed pm id (mask-only thereafter) and fires the ordinary SaaS
// subscription against the operator-pinned plan cell read back from
// the tenant record.
//
// Discipline:
//   - the accepted window read is the STAGE half —
//     stage ∈ {wizard_in_progress, provisioning, pending_accept,
//     waiting_for_payment} — the org-phase-incomplete stages plus the
//     two payment-owing stages of the accepted two-phase tenant
//     lifecycle (ADR-011a D11, ADR-049, ADR-027b): on invite accept
//     the tenant is waiting_for_payment, where the first-admin card is
//     added for the unactivated shell. The 2026-11-15 `active`
//     venue-trial bypass was a working-tree affordance for the older
//     lifecycle and is superseded by the accepted, implemented
//     two-phase fold (docs/sessions/2026-11-15.md,
//     docs/sessions/2026-11-21.md) — enforced at the service for both
//     session classes; the ROLE half rides the assertion gate at the
//     server layer (never a token discriminator, never a label, never
//     a routing literal). Out-of-window refuses with the accept-family
//     denial (CodeForbidden → PermissionDenied → generic 404 at the
//     edge), indistinguishable from unknown-slug, never stronger than
//     /accept.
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
//   - the ONLY tenant-row fields patched are payment_method_id,
//     tenants.subscription_id and UpdatedAt (2026-11-15 dispatch-corrections
//     ruling 4: the subscription anchor is the one additional write —
//     the 'stores the pm id and patches nothing else' pin is superseded by
//     addition for the subscription anchor only). The anchor is written
//     when the fire creates or swaps the subscription; without it the
//     re-entry attach/swap rule is unreachable at runtime (a mid-save
//     reload could force a second CreateSubscription, duplicating the
//     subscription/charge — exactly what the B2 idempotency pin exists to
//     prevent).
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
	confirmationTokenPrefix  = "ctoken_"
	confirmationTokenMaxLen  = 255
	paymentIdempotencyMinLen = 1
	paymentIdempotencyMaxLen = 255
)

// paymentStageIncomplete reports whether the tenant is in a stage that
// still owes first payment — the accepted window for tenant-bound
// payment seams. The accepted two-phase lifecycle (ADR-011a D11,
// ADR-049, ADR-027b) places the first-admin card step at
// waiting_for_payment (reached from pending_accept on invite accept), so
// both payment-owing stages are admitted alongside the
// org-phase-incomplete stages. The 2026-11-15 `active` venue-trial
// bypass was a working-tree affordance for the older lifecycle and is
// superseded by the accepted, implemented two-phase fold
// (docs/sessions/2026-11-15.md, docs/sessions/2026-11-21.md); terminal
// and out-of-window stages still fail closed.
func paymentStageIncomplete(s TenantStatus) bool {
	return s == StatusWizardInProgress || s == StatusProvisioning ||
		s == StatusPendingAccept || s == StatusWaitForPayment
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

// confirmationTokenIDShape validates the OPAQUE ctoken_…-class reference
// at the boundary: closed prefix, bounded, printable ASCII only. It is a
// Stripe ref (NOT PII and not a secret); the token's billing details are
// retrieved from Stripe inside the adapter. The value is never echoed on
// a response or log line.
func confirmationTokenIDShape(id string) error {
	id = strings.TrimSpace(id)
	if !strings.HasPrefix(id, confirmationTokenPrefix) {
		return errValidationf("confirmation_token_id must be a ctoken_…-class reference")
	}
	if len(id) > confirmationTokenMaxLen {
		return errValidationf("confirmation_token_id must be at most %d chars", confirmationTokenMaxLen)
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c < 0x21 || c > 0x7e {
			return errValidationf("confirmation_token_id carries unsafe material")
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

// requestKey derives the per-endpoint request-level idempotency key.
// Stripe forbids one key presented to two different endpoints (400
// idempotency_error), so the caller's single save-intent key is split
// per outbound endpoint class; the caller key stays the identity
// anchor, and equal (caller, endpoint) pairs replay deterministically.
// Tags are closed and tiny; derived length exceeds Stripe's 255-byte
// cap only for callers already near it — no such caller exists on the
// money path (UUID-class caller keys).
func requestKey(caller, tag string) string {
	return caller + ":" + tag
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

// canonicalCustomerRef is the SINGLE source for the platform Customer on
// every payment path (TKT-316g, 2026-11-21 live-Stripe correction). No
// Customer ref is persisted anywhere in the DB, and GetOrCreateCustomer
// re-searches Stripe by metadata['tenant_id'] on each call; Stripe Customer
// Search is eventually consistent and may resolve a pre-existing Customer,
// so the subscription + invoice landed on one Customer while the payment
// SetupIntent/Elements/PM landed on another (invoice.pay 400: "customer
// does not have a payment method with the ID …"). The subscription ref IS
// canonical and persisted on tenants.subscription_id, so the Customer is
// derived from that anchor via one SubscriptionStatus read. Fails closed
// — no fabricated success — when the anchor, port or customer ref is
// absent. The ref is an opaque Stripe id used internally only: never
// logged, never on the wire, no PII in errors.
func (s *Service) canonicalCustomerRef(ctx context.Context, t *Tenant) (string, error) {
	subRef, hasSub := paymentRefSelection(t)
	if !hasSub || s.Subscriptions == nil {
		return "", paymentBackendUnavailable("")
	}
	st, err := s.Subscriptions.SubscriptionStatus(ctx, payments.SubscriptionStatusRequest{SubscriptionRef: subRef})
	if err != nil {
		return "", paymentBackendUnavailable("")
	}
	ref := strings.TrimSpace(st.CustomerRef)
	if ref == "" {
		return "", paymentBackendUnavailable("")
	}
	return ref, nil
}

// CreatePaymentSetupIntent mints the SetupIntent the browser confirms
// against the subscription-anchored canonical platform customer
// (TKT-316g, 2026-11-21): the Customer is derived from the tenant's
// anchored subscription, never re-searched by tenant metadata. The client
// secret is returned and never logged.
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
	custRef, err := s.canonicalCustomerRef(ctx, t)
	if err != nil {
		return empty, err
	}
	si, err := s.Payment.CreateSetupIntent(ctx, payments.CreateSetupIntentRequest{
		CustomerRef:    custRef,
		IdempotencyKey: requestKey(key, "setup_intents"),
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
// (mask-only thereafter), then fires the ordinary SaaS subscription
// against the plan cell read back from the tenant record:
// attach/swap (UpdateSubscriptionPlan) when a subscription already
// anchors the row, create otherwise — never a second subscription on
// re-entry. When the fire creates or swaps a subscription, the returned
// anchor is persisted on tenants.subscription_id (the ONE additional
// write ruling 4 authorizes) with UpdatedAt. The caller key rides both
// legs and the attach/swap leg carries it as Stripe's request-level
// Idempotency-Key; it never enters metadata or logs; neither the
// client secret nor the pm id is ever logged, and the subscription
// anchor is never logged either.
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

	// TKT-316g (2026-11-21, live-Stripe correction): the no-attach
	// optimization is REVERTED. CreateSetupIntent sets the Customer but no
	// setup_future_usage, so confirming the SetupIntent does NOT attach the
	// PM to that Customer; Stripe's V1Invoices.Pay then refuses with
	// invalid_request_error ("The payment method must be attached to the
	// customer" — param payment_method). The canonical Customer is therefore
	// derived from the anchored subscription and the PM explicitly attached
	// here, before the row write, the subscription fire and the invoice pay.
	// The pre-confirm UpdateCustomerDetails RPC is separate and unchanged.
	custRef, err := s.canonicalCustomerRef(ctx, t)
	if err != nil {
		return empty, err
	}
	if _, err := s.Payment.SavePaymentMethod(ctx, payments.SavePaymentMethodRequest{
		CustomerRef:      custRef,
		PaymentMethodRef: pmID,
		IdempotencyKey:   requestKey(key, "payment_methods"),
	}); err != nil {
		return empty, paymentBackendUnavailable("")
	}

	// Store the pm id. Plus UpdatedAt, this is the pre-fire anchor write;
	// tenants.subscription_id is persisted separately below, once the
	// fire returns it (ruling 4 — the subscription anchor is the one
	// additional write this RPC is authorized to make). Re-reads of the
	// row project payment_method_present from here; the raw id never
	// crosses a boundary.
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
	var subAnchor string
	if hasSub {
		res, uerr := s.Subscriptions.UpdateSubscriptionPlan(ctx, payments.UpdateSubscriptionPlanRequest{
			SubscriptionRef:  subRef,
			PlanKey:          t.Plan,
			PaymentMethodRef: pmID,
			IdempotencyKey:   requestKey(key, "subscriptions"),
		})
		if uerr != nil {
			return empty, paymentFireError(uerr)
		}
		subAnchor = res.SubscriptionRef
	} else {
		// Legacy create fallback: canonicalCustomerRef requires the
		// subscription anchor, so with the anchored-only resolution above
		// this branch is unreachable in practice (no anchor ⇒ fail closed).
		// It keeps its current behavior — a CreateSubscription on the same
		// canonical customer ref that the attach just used, with the new
		// anchor persisted below — should a caller ever reach it.
		res, cerr := s.Subscriptions.CreateSubscription(ctx, payments.CreateSubscriptionRequest{
			CustomerRef:      custRef,
			PlanKey:          t.Plan,
			PaymentMethodRef: pmID,
			IdempotencyKey:   requestKey(key, "subscriptions"),
		})
		if cerr != nil {
			return empty, paymentFireError(cerr)
		}
		subAnchor = res.SubscriptionRef
	}
	// 2026-11-15 dispatch-corrections ruling 4: persist the subscription
	// anchor when the fire created or swapped the subscription. The write
	// touches only tenants.subscription_id (+ UpdatedAt) — no other
	// tenant-row field is authorized. If the anchor cannot be persisted
	// the save reports failure honestly (503): the subscription exists at
	// Stripe, but the row does not know it — a retry with the same caller
	// key rides the request-level Idempotency-Key and replays rather
	// than duplicates the subscription. The anchor is never logged.
	if ref := strings.TrimSpace(subAnchor); ref != "" {
		t.SubscriptionID = &ref
		t.UpdatedAt = s.clock()
		if err := s.Tenants.Update(ctx, t); err != nil {
			return empty, paymentBackendUnavailable("")
		}
	}

	// P0 ruling 2026-11-21 (verbatim): "/payment captures and settles
	// first-bill Subscription" — pay the shell's already-open first
	// invoice against the PM just attached, on the SAME platform ordinary
	// account this port is bound to. Scope fence: the first-bill
	// Subscription only; add-ons / cart-preview are a separate future gate.
	//
	// The adapter resolves the first Invoice via latest_invoice and NEVER
	// persists the ref (ADR-027b D10). A distinct, stable key namespace
	// keeps this charge separate from the attach/swap leg, so one save
	// intent replay yields one charge. The verified pay result gates the
	// Saved ack below: no verified paid state ⇒ no fabricated success.
	if _, perr := s.Subscriptions.PaySubscriptionInvoice(ctx, payments.PaySubscriptionInvoiceRequest{
		SubscriptionRef:  subAnchor,
		PaymentMethodRef: pmID,
		IdempotencyKey:   key + ":invoice_pay",
	}); perr != nil {
		return empty, paymentFireError(perr)
	}

	out := SavePaymentMethodResponse{Saved: true}
	s.storeOutcome(ctx, op, key, 200, out)
	return out, nil
}

// UpdateCustomerDetails is the dedicated pre-confirm seam (ADR-027b
// D15/D16 + Deferred row 7, successor ruling 2026-11-21): the page calls
// it with the OPAQUE ctoken_…-class ref BEFORE confirmSetup consumes the
// single-use token, so Stripe's live token still carries the billing
// name/email the FA user entered on the Payment Element. The SAME
// canonical platform Customer (D8) — derived from the anchored
// subscription, never re-searched by tenant metadata (TKT-316g) — is
// updated by the port. No PII crosses our wire: only opaque refs;
// name/email are read from Stripe in memory and never logged, echoed,
// audited or persisted. Same window binding and replay discipline as the
// other payment RPCs; fail closed on every error.
func (s *Service) UpdateCustomerDetails(ctx context.Context, sess *authz.BootstrapSession, slug, confirmationTokenID, idemKey string) (UpdateCustomerDetailsResponse, error) {
	var empty UpdateCustomerDetailsResponse
	t, err := s.paymentSession(ctx, sess, slug)
	if err != nil {
		return empty, err
	}
	if err := confirmationTokenIDShape(confirmationTokenID); err != nil {
		return empty, err
	}
	if err := paymentKeyShape(idemKey); err != nil {
		return empty, err
	}
	tokenID := strings.TrimSpace(confirmationTokenID)
	key := strings.TrimSpace(idemKey)
	op := "customer_details:" + t.ID
	var replayed UpdateCustomerDetailsResponse
	if hit, _, err := s.replay(ctx, op, key, &replayed); err != nil {
		return empty, err
	} else if hit {
		return replayed, nil
	}
	if s.Payment == nil {
		return empty, paymentBackendUnavailable("")
	}

	custRef, err := s.canonicalCustomerRef(ctx, t)
	if err != nil {
		return empty, err
	}
	if _, err := s.Payment.UpdateCustomerDetailsFromConfirmationToken(ctx, payments.UpdateCustomerDetailsRequest{
		CustomerRef:          custRef,
		ConfirmationTokenRef: tokenID,
		IdempotencyKey:       key + ":customer_details",
	}); err != nil {
		return empty, paymentBackendUnavailable("")
	}

	out := UpdateCustomerDetailsResponse{Updated: true}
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
