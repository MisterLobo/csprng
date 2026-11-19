// TKT-316i (S2) — fiber wiring for the Stripe Webhooks ingress on
// core's mesh-internal HTTP port. The gateway forwards raw bytes
// unparsed to this exact route; verify executes here, in core
// (R1). Absent seams fail closed: every delivery answers with the
// byte-identical uniform refusal class (R2) — never a 404 shape,
// never a reason oracle.

package server

import (
	"database/sql"

	"github.com/gofiber/fiber/v3"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/payments"
)

// buildWebhookIngress wires the production ingress, or returns nil
// when any seam is absent (fail-closed). The Transit decrypt path shape
// for the whsec is pinned at TKT-316ad (endpoint creation), so Deps
// carries no production decrypter at this cut — every delivery refuses
// uniformly until that lane wires it. The attribution sink defaults to
// the house platform sink (public.platform_audit_log, the
// IntegrationAttribution action class; F-12/B-3) when deps.PlatformAudit
// is present — the named carrier. Tests inject seams via Deps.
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

// webhookUniformRefusal answers with the single minted refusal class —
// the same bytes as payments.UniformRefusalBody, always 403, always
// application/json. Never a 404, never a reason.
func webhookUniformRefusal(c fiber.Ctx) error {
	c.Set("Content-Type", payments.WebhookContentType)
	return c.Status(payments.UniformRefusalStatusCode).Send([]byte(payments.UniformRefusalBody))
}

// registerWebhookRoutes registers the hint-parameter route. The lane
// rides the X-Webhook-Lane header the edge sets from the route
// constant; it is never read from client input beyond that header.
func registerWebhookRoutes(app *fiber.App, ingress *payments.WebhookIngress) {
	app.Post("/api/v1/webhooks/stripe/:whp_segment", func(c fiber.Ctx) error {
		if ingress == nil {
			return webhookUniformRefusal(c)
		}
		body := append([]byte(nil), c.Request().Body()...) // copy: fasthttp slices recycle
		ctx := c.Context()
		resp := ingress.Handle(ctx, payments.WebhookIngressRequest{
			Lane:            c.Get("X-Webhook-Lane"),
			Hint:            c.Params("whp_segment"),
			RawBody:         body,
			StripeSignature: c.Get("Stripe-Signature"),
		})
		c.Set("Content-Type", resp.ContentType)
		return c.Status(resp.StatusCode).Send(resp.Body)
	})
}
