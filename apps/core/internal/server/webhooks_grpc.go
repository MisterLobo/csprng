// TKT-316i (S2.5) — the webhook ingress seam on core :50051
// (mesh-internal gRPC, ADR-005). The gateway forwards raw Stripe
// deliveries here, unparsed, over the mesh-internal rail — core never
// serves this route on the frozen HTTP port (:8080 is probes/metrics
// only, ADR-005; fiber routes are never added to it). The handler is a
// transport adapter: every decision delegates to the payments ingress
// seam, identically to the retired HTTP framing pinned in plan history.
package server

import (
	"context"
	"database/sql"

	"github.com/csprng/core/internal/audit"
	webhookv1 "github.com/csprng/core/internal/grpc/pb/csprng/webhook/v1"
	"github.com/csprng/core/internal/payments"
)

// WebhookIngressGRPCServer implements csprng.webhook.v1.WebhookIngressService.
type WebhookIngressGRPCServer struct {
	webhookv1.UnimplementedWebhookIngressServiceServer

	// Ingress is the production delivery pipeline (verify + attribution
	// + dedup ledger). Nil fails every delivery closed with the uniform
	// refusal class — byte-identical to the edge's class.
	Ingress *payments.WebhookIngress
}

// HandleStripeWebhookIngress verifies one delivery. The response always
// carries the exact bytes to answer the native caller (200 {"ok":true}
// or the uniform refusal class); no error envelope is minted.
func (s *WebhookIngressGRPCServer) HandleStripeWebhookIngress(ctx context.Context, req *webhookv1.HandleStripeWebhookIngressRequest) (*webhookv1.HandleStripeWebhookIngressResponse, error) {
	if s == nil || s.Ingress == nil || req == nil {
		logCoreExit("webhook.HandleStripeWebhookIngress", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusError)
		return refusalWebhookResponse(), nil
	}
	resp := s.Ingress.Handle(ctx, payments.WebhookIngressRequest{
		Lane:            req.GetLane(),
		Hint:            req.GetHint(),
		RawBody:         req.GetRawBody(),
		StripeSignature: req.GetStripeSignatureHeader(),
	})
	return &webhookv1.HandleStripeWebhookIngressResponse{
		StatusCode:  int32(resp.StatusCode),
		ContentType: resp.ContentType,
		Body:        resp.Body,
	}, nil
}

func refusalWebhookResponse() *webhookv1.HandleStripeWebhookIngressResponse {
	return &webhookv1.HandleStripeWebhookIngressResponse{
		StatusCode:  payments.UniformRefusalStatusCode,
		ContentType: payments.WebhookContentType,
		Body:        []byte(payments.UniformRefusalBody),
	}
}

// buildWebhookIngress wires the production ingress, or returns nil
// when any seam is absent (fail-closed: every delivery answers with the
// byte-identical uniform refusal class). The Transit decrypt path shape
// for the whsec is pinned at TKT-316ad (endpoint creation), so Deps
// carries no production decrypter at this cut — every delivery refuses
// uniformly until that lane wires it. The attribution sink defaults to
// the house platform sink (public.platform_audit_log, the
// IntegrationAttribution action class; F-12/B-3) when deps.PlatformAudit
// is present; tests inject seams via Deps.
func buildWebhookIngress(db *sql.DB, deps Deps) *payments.WebhookIngress {
	if db == nil || deps.WebhookDecrypter == nil {
		return nil
	}
	attribution := deps.WebhookAttributionSink
	if attribution == nil && deps.PlatformAudit != nil {
		attribution = audit.IntegrationAttributionSink{Logger: deps.PlatformAudit}
	}
	if attribution == nil {
		return nil
	}
	store, err := payments.NewWebhookSQLStore(db)
	if err != nil {
		return nil
	}
	ingress, err := payments.NewWebhookIngress(store, deps.WebhookDecrypter, attribution)
	if err != nil {
		return nil
	}
	return ingress
}
