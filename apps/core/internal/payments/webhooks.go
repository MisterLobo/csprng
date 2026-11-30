package payments

// TKT-316i (S2) — the Stripe Webhooks ingress (tenant lane, this cut).
//
// POST /api/v1/webhooks/stripe/<whp_uuid> (gateway forwards raw bytes
// unparsed; core verifies). Pinned flow (ADR-041 D11; R1–R15):
//
//   1. Lane comes from the edge-set X-Webhook-Lane header ONLY (never
//      from client input); only "tenant" is admitted at this cut.
//   2. Raw-body bound: 256 KiB enforced on the raw bytes pre-parse
//      (defense in depth; the gateway enforces it first).
//   3. Stripe-Signature header parsed for (t, v1…).
//   4. Candidate selection (S-6/R13): the path hint selects the
//      candidate; it is a routing token, NEVER authorization. Only when
//      NO hint is present (structurally unreachable at this cut's door —
//      the route grammar requires the hint segment) does the
//      single provider-signed top-level `account` key select the
//      candidate, validating against an enrolled connected_account_id.
//      Hint wins over account when both are present; account is never
//      consulted when a hint is present.
//   5. Verify executes in core: Transit decrypt of the endpoint row's
//      secret_ciphertext (verify-time only; never logged, serialized,
//      returned, or echoed) → HMAC-SHA256 over "<unix-ts>.<payload>"
//      with a ±300s server-clock tolerance → the caller's v1s tried in
//      order.
//   6. Attribution row (lane, scope, integration_type, event.id) BEFORE
//      any ack (receipt-before-wire; AC6): a forced sink failure refuses
//      the delivery — no 200, no dedup row.
//   7. Dedup INSERT … ON CONFLICT (event_id, mode, lane) DO NOTHING
//      (R10): one insert wins a redelivery race; losers no-op to 200.
//   8. Whitelisted or not, a verified event resolves as 200 {"ok":true}
//      — un-whitelisted types are recorded no-ops (R9), never denials,
//      never mutations, and never a different body.
//
// Uniform refusal (R2/F-2/S-1): EVERY pre-application failure —
// malformed hint, unknown hint, platform-lane row at this door, bad
// signature, stale timestamp, oversized body, wrong lane, limiter (at
// the edge), decrypt failure, attribution sink failure, insert failure —
// collapses onto ONE refusal class: status 403, body
// {"error":"webhook_refused"} byte-identical everywhere, content type
// application/json. Never 404, never a reason token, never differential.
// The class is minted exactly once, here.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// WebhookMaxBodyBytes is the pinned raw-body bound (R3; 256 KiB; re-pinned 2026-11-19 by user ruling).
const WebhookMaxBodyBytes = 256 * 1024

// UniformRefusalStatusCode / UniformRefusalBody are the single minted
// refusal class. Every pre-application failure returns exactly these
// bytes. Tests assert byte-identity across all failure classes (R2).
const (
	UniformRefusalStatusCode = 403
	UniformRefusalBody       = `{"error":"webhook_refused"}`
	WebhookOKBody            = `{"ok":true}`
	WebhookContentType       = "application/json"
)

// WhpHintRe is the URL grammar for the route hint: `whp_` + bare
// 128-bit uuid (lowercase hex, canonical hyphenation). The stored form
// carries no prefix; storage never sees the `whp_` prefix (R14).
var WhpHintRe = regexp.MustCompile(`^whp_([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

// WebhookLaneTenant is the only lane admitted at this cut (F-ROUTING-1).
const WebhookLaneTenant = "tenant"

// VerifyStripeSignature verifies a delivered signature against the
// decrypted whsec: HMAC-SHA256 over "<unix-ts>.<payload>" with a ±300s
// server-clock tolerance. Any failure is a uniform refusal; no state is
// touched. This is the TKT-156b verify primitive (StripePort.verify)
// exported for the webhook ingress seam — never re-derived.
//
// NOTE(TKT-316i, F-DISPATCH-4): the ticket pins
// `VerifyStripeSignature(rawBody []byte, whsec string, timestamp int64) error`,
// which cannot express a verification — the delivered signature bytes
// are missing from the signature. The landed shape carries the
// delivered v1 hex as a fourth parameter; everything else in the pin is
// unchanged (algorithm, ±300s tolerance, server clock, error strings).
func VerifyStripeSignature(rawBody []byte, whsec string, timestamp int64, signatureHex string) error {
	if timestamp == 0 {
		return errors.New("payments: missing event timestamp")
	}
	ts := time.Unix(timestamp, 0)
	age := time.Since(ts)
	if age < 0 {
		age = -age
	}
	if age > 300*time.Second {
		return errors.New("payments: event timestamp outside tolerance")
	}
	mac := hmac.New(sha256.New, []byte(whsec))
	_, _ = mac.Write([]byte(strconv.FormatInt(timestamp, 10) + "." + string(rawBody)))
	expected := mac.Sum(nil)
	got, err := hex.DecodeString(signatureHex)
	if err != nil {
		return errors.New("payments: invalid webhook signature")
	}
	if !hmac.Equal(got, expected) {
		return errors.New("payments: invalid webhook signature")
	}
	return nil
}

// IsWebhookEventWhitelisted is the closed R9 set:
// customer.subscription.* (class), invoice.payment_succeeded,
// invoice.payment_failed, account.updated,
// account.application.deauthorized, charge.dispute.created,
// charge.dispute.updated, charge.dispute.closed. Anything else resolves
// as a recorded no-op — never a denial, never a mutation.
func IsWebhookEventWhitelisted(eventType string) bool {
	if strings.HasPrefix(eventType, "customer.subscription.") {
		// the closed .* class — any non-empty suffix qualifies
		return len(eventType) > len("customer.subscription.")
	}
	switch eventType {
	case "invoice.payment_succeeded",
		"invoice.payment_failed",
		"account.updated",
		"account.application.deauthorized",
		"charge.dispute.created",
		"charge.dispute.updated",
		"charge.dispute.closed":
		return true
	default:
		return false
	}
}

// WebhookSecretDecrypter is the Transit seam for verify-time decrypt
// (R4): core-only, at verify-time. Implementations MUST NOT log or
// serialize the plaintext; tests fake this seam.
type WebhookSecretDecrypter interface {
	Decrypt(ctx context.Context, ciphertext []byte, kid string) ([]byte, error)
}

// IntegrationAttribution is the pinned attribution payload (AC6): one
// row per decrypt at verify-time, before any ack.
type IntegrationAttribution struct {
	Lane            string
	Scope           string
	IntegrationType string
	EventID         string
}

// IntegrationAttributionSink is receipt-before-wire: a sink failure
// refuses the delivery.
type IntegrationAttributionSink interface {
	WriteIntegrationAttribution(ctx context.Context, row IntegrationAttribution) error
}

// WebhookEndpointRecord is the resolved custody record. Secrets ride
// the bytea only; never serialized.
type WebhookEndpointRecord struct {
	TenantID           *uuid.UUID
	Mode               string
	Type               string
	WeID               string
	SecretCiphertext   []byte
	Kid                string
	ConnectedAccountID *string
	ActiveStatus       string
}

// WebhookEventInsert is the dedup ledger row. Exactly the pinned
// column set (R6) plus nothing else.
type WebhookEventInsert struct {
	EventID   string
	Mode      string
	Lane      string
	TenantID  *uuid.UUID
	EventType string
}

// WebhookEndpointStore is the persistence seam (real SQL: the Bun-free
// raw-SQL store in webhooks_store.go; faked in unit tests).
type WebhookEndpointStore interface {
	// ResolveByHint reads the custody row by hint via the service
	// (B1) arm. Returns (nil, nil) when no row matches — never an
	// error for the miss class (the caller refuses uniformly).
	ResolveByHint(ctx context.Context, hint uuid.UUID) (*WebhookEndpointRecord, error)
	// ResolveByConnectedAccount reads the custody row by enrolled
	// connected_account_id via the service arm. Consulted ONLY when
	// no hint is present.
	ResolveByConnectedAccount(ctx context.Context, account string) (*WebhookEndpointRecord, error)
	// InsertEventAbsent performs the dedup INSERT … ON CONFLICT DO
	// NOTHING under the caller's armed tenant context. Returns true
	// when this call inserted the row, false on conflict (loser no-op).
	InsertEventAbsent(ctx context.Context, tenantID *uuid.UUID, row WebhookEventInsert) (bool, error)
}

// WebhookIngressRequest is the transport-agnostic delivery envelope.
// Lane and Hint come from the edge (route constant / path segment);
// RawBody is the unparsed body; StripeSignature is the raw header.
type WebhookIngressRequest struct {
	Lane            string
	Hint            string
	RawBody         []byte
	StripeSignature string
}

// WebhookIngressResponse carries the exact bytes to answer with.
type WebhookIngressResponse struct {
	StatusCode  int
	Body        []byte
	ContentType string
}

func uniformRefusal() WebhookIngressResponse {
	return WebhookIngressResponse{StatusCode: UniformRefusalStatusCode, Body: []byte(UniformRefusalBody), ContentType: WebhookContentType}
}

func webhookOK() WebhookIngressResponse {
	return WebhookIngressResponse{StatusCode: 200, Body: []byte(WebhookOKBody), ContentType: WebhookContentType}
}

// WebhookIngress is the tenant-lane ingress (this cut). Nil dependencies
// fail closed: a missing store, decrypter, or attribution sink refuses
// every delivery with the uniform class — never a 200.
type WebhookIngress struct {
	Store       WebhookEndpointStore
	Decrypter   WebhookSecretDecrypter
	Attribution IntegrationAttributionSink
}

// NewWebhookIngress fails closed on missing dependencies (production
// refuses any dedup-downgrade knob at construction — there is no such
// knob anywhere in this type; APP_ENV=production carries no escape).
func NewWebhookIngress(store WebhookEndpointStore, decrypter WebhookSecretDecrypter, attribution IntegrationAttributionSink) (*WebhookIngress, error) {
	if store == nil || decrypter == nil || attribution == nil {
		return nil, errors.New("refusing to build: webhook ingress requires store, decrypter and attribution sink")
	}
	return &WebhookIngress{Store: store, Decrypter: decrypter, Attribution: attribution}, nil
}

type parsedStripeSignature struct {
	Timestamp  int64
	Signatures []string
}

func parseStripeSignatureHeader(header string) (parsedStripeSignature, bool) {
	var out parsedStripeSignature
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			return parsedStripeSignature{}, false
		}
		switch kv[0] {
		case "t":
			ts, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
			if err != nil || ts <= 0 {
				return parsedStripeSignature{}, false
			}
			out.Timestamp = ts
		case "v1":
			sig := strings.TrimSpace(kv[1])
			if sig == "" {
				return parsedStripeSignature{}, false
			}
			out.Signatures = append(out.Signatures, sig)
		default:
			// unknown keys are ignored byte-compatibly
		}
	}
	if out.Timestamp <= 0 || len(out.Signatures) == 0 {
		return parsedStripeSignature{}, false
	}
	return out, true
}

// parseWhpHint applies the URL grammar to the raw route segment; the
// stored form is the bare uuid (R14).
func parseWhpHint(segment string) (uuid string, ok bool) {
	m := WhpHintRe.FindStringSubmatch(segment)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// envelope is the post-verify minimal shape. Mirrors
// stripeEventEnvelope; parsed ONLY after HMAC passes.
type envelope struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// topAccount extracts the single top-level provider-signed `account`
// key — the candidate selector's only pre-verify payload read, and only
// when no hint is present (S-6).
func topAccount(rawBody []byte) (string, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &m); err != nil {
		return "", false
	}
	raw, ok := m["account"]
	if !ok {
		return "", false
	}
	var acct string
	if err := json.Unmarshal(raw, &acct); err != nil {
		return "", false
	}
	acct = strings.TrimSpace(acct)
	if acct == "" {
		return "", false
	}
	return acct, true
}

// Handle processes one delivery to its exact response bytes. Every
// failure path returns the uniform refusal; the only 200s are the
// verified-delivery acks (whitelisted or not — R2/R9).
func (w *WebhookIngress) Handle(ctx context.Context, req WebhookIngressRequest) WebhookIngressResponse {
	// (1) lane from the edge constant only; (2) raw-body bound.
	if req.Lane != WebhookLaneTenant {
		return uniformRefusal()
	}
	if len(req.RawBody) > WebhookMaxBodyBytes {
		return uniformRefusal()
	}
	// (3) signature header.
	sig, ok := parseStripeSignatureHeader(req.StripeSignature)
	if !ok {
		return uniformRefusal()
	}
	// (4) candidate selection — hint present wins over account.
	record, ok := w.selectCandidate(ctx, req)
	if !ok {
		return uniformRefusal()
	}
	// (5) verify: decrypt at verify-time only, then HMAC.
	if record.TenantID == nil {
		// platform-lane row at this door: refused byte-identically
		// (F-ROUTING-1 (i)).
		return uniformRefusal()
	}
	whsec, err := w.Decrypter.Decrypt(ctx, record.SecretCiphertext, record.Kid)
	if err != nil {
		return uniformRefusal()
	}
	verified := false
	for _, v1 := range sig.Signatures {
		if err := VerifyStripeSignature(req.RawBody, string(whsec), sig.Timestamp, v1); err == nil {
			verified = true
			break
		}
	}
	if !verified {
		return uniformRefusal()
	}
	var env envelope
	if err := json.Unmarshal(req.RawBody, &env); err != nil {
		return uniformRefusal()
	}
	env.ID = strings.TrimSpace(env.ID)
	env.Type = strings.TrimSpace(env.Type)
	if env.ID == "" || env.Type == "" {
		return uniformRefusal()
	}
	// (6) attribution BEFORE any ack — receipt-before-wire (AC6).
	scope := record.TenantID.String()
	attr := IntegrationAttribution{Lane: req.Lane, Scope: scope, IntegrationType: "stripe", EventID: env.ID}
	if err := w.Attribution.WriteIntegrationAttribution(ctx, attr); err != nil {
		// sink failure refuses the delivery: no 200, no dedup row.
		return uniformRefusal()
	}
	// (7) dedup ledger — one insert wins the race.
	_, err = w.Store.InsertEventAbsent(ctx, record.TenantID, WebhookEventInsert{
		EventID:   env.ID,
		Mode:      record.Mode,
		Lane:      req.Lane,
		TenantID:  record.TenantID,
		EventType: env.Type,
	})
	if err != nil {
		return uniformRefusal()
	}
	// (8) whitelisted or not: verified deliveries ack {"ok":true};
	// un-whitelisted types are recorded no-ops (R9).
	return webhookOK()
}

// selectCandidate resolves the endpoint row (S-6/R13). Hint present ⇒
// hint resolves-or-refuses; account is never consulted. No hint ⇒ the
// single provider-signed account key validates against an enrolled
// connected_account_id; anything else refuses.
func (w *WebhookIngress) selectCandidate(ctx context.Context, req WebhookIngressRequest) (*WebhookEndpointRecord, bool) {
	hintSegment := strings.TrimSpace(req.Hint)
	if hintSegment != "" {
		uuidStr, ok := parseWhpHint(hintSegment)
		if !ok {
			return nil, false
		}
		parsed, err := uuid.Parse(uuidStr)
		if err != nil {
			return nil, false
		}
		rec, err := w.Store.ResolveByHint(ctx, parsed)
		if err != nil {
			return nil, false
		}
		if rec == nil {
			return nil, false
		}
		return rec, true
	}
	// No hint: the account limb (structurally unreachable at this cut's
	// door — the route grammar requires the hint segment — but pinned
	// so the seam is complete).
	acct, ok := topAccount(req.RawBody)
	if !ok {
		return nil, false
	}
	rec, err := w.Store.ResolveByConnectedAccount(ctx, acct)
	if err != nil || rec == nil {
		return nil, false
	}
	return rec, true
}
