// Production SendApprovalLink hook (TKT-331k): wires the
// journey approval-send unit (ADR-040 D7 Step 2) to the tenant
// schema so SubmitEvidence's empty-set automatic-release path
// returns a non-empty redemption_token in production.
//
// The hook signature carries only the submission_key, so tenancy
// arrives the same way SubmitEvidence itself receives it: the
// interceptor-attached TenantContext on ctx. The hook resolves
// the tenant-scoped handle through the SAME OpenTenant opener
// production wires for the pending-record write (directory-
// resolved schema, never derived), closes it after the call, and
// drives one journey.Service whose two stores are the Bun
// adapters over that handle (journey/approval_send_bun.go).
//
// Decrypt and mailer stay nil in production, which selects the
// journey defaults: OpenBao Transit `pii-email` decrypt at the
// SMTP boundary and the env-gated mailer (silent in prod unless
// forced — the token-bearing body is never printed in prod).
// Tests inject fakes through the same parameters.
//
// Fail-closed: a missing tenant context, a nil opener, or a nil
// handle is an error (SubmitEvidence maps it to UNAVAILABLE with
// the pending row intact), never a skipped send. The bare token
// is returned to the caller and never stored — only its SHA-256
// hash reaches provider_redemption_tokens.
package providerjourney

import (
	"context"
	"fmt"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/journey"
	"github.com/uptrace/bun"
)

// NewProductionSendApprovalLink builds the Deps.SendApprovalLink
// hook over openTenant. decrypt and mailer are test seams; nil
// in production selects the journey production defaults.
func NewProductionSendApprovalLink(openTenant func(tenantID string) (*bun.DB, error), decrypt func(ctx context.Context, ciphertext string) (string, error), mailer journey.EmailSender) func(ctx context.Context, submissionKey string) (string, error) {
	return func(ctx context.Context, submissionKey string) (string, error) {
		tc, ok := authz.TenantContextFrom(ctx)
		if !ok || tc == nil || tc.TenantID == "" {
			return "", fmt.Errorf("providerjourney: approval-send without tenant context")
		}
		if openTenant == nil {
			return "", fmt.Errorf("providerjourney: approval-send tenant opener unavailable")
		}
		handle, err := openTenant(tc.TenantID)
		if err != nil || handle == nil {
			return "", fmt.Errorf("providerjourney: approval-send open tenant: %w", err)
		}
		defer func() { _ = handle.Close() }()
		svc := &journey.Service{
			ApprovalSubmissions: journey.NewBunApprovalSubmissionStore(handle),
			ApprovalTokens:      journey.NewBunApprovalTokenStore(handle),
			DecryptEmail:        decrypt,
			Mail:                mailer,
		}
		return svc.SendApprovalLink(ctx, submissionKey)
	}
}
