// Admin email view (ADR-040 D3, TKT-331f).
//
// ViewSubmissionEmail returns the decrypted email of one pending
// record to an org admin, under privilege + audit. The WHO bar is
// authz.RequireRole(ctx, authz.RoleOrgAdmin) — the highest-
// sensitivity field on the record goes to no lesser role — and
// every successful view emits exactly one submission.email.read
// via AuditLogger.Log, before the plaintext is returned. The
// plaintext is never cached, never logged, and never written to
// any store; the caller discards it after display. A non-admin
// caller is denied before any read or decrypt.
package providerjourney

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/openbao"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// SubmissionEmailReader reads one pending record's encrypted_email.
// The production Bun adapter (bunSubmissionEmailReader) resolves
// tenancy from the context and reads through the tenant handle;
// tests inject a fake.
type SubmissionEmailReader interface {
	FindEncryptedEmail(ctx context.Context, submissionID string) ([]byte, error)
}

// bunSubmissionEmailReader is the production SubmissionEmailReader:
// tenant-scoped Bun read of provider_evidence_submissions by id,
// explicit column list, never SELECT *.
type bunSubmissionEmailReader struct {
	open func(tenantID string) (*bun.DB, error)
}

func (r bunSubmissionEmailReader) FindEncryptedEmail(ctx context.Context, submissionID string) ([]byte, error) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return nil, errors.New("providerjourney: no tenancy")
	}
	handle, err := r.open(tc.TenantID)
	if err != nil || handle == nil {
		return nil, errors.New("providerjourney: tenant handle unavailable")
	}
	defer func() { _ = handle.Close() }()
	var row models.ProviderEvidenceSubmission
	err = handle.NewSelect().
		Model(&row).
		Column("id", "submission_key", "email_lookup", "encrypted_email", "status").
		Where("id = ?", submissionID).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("providerjourney: submission not found")
	}
	if err != nil {
		return nil, err
	}
	return row.EncryptedEmail, nil
}

// decryptSubmissionEmail resolves encrypted_email at the admin-view
// boundary. When Deps.DecryptEmail is set (tests) the seam is used;
// otherwise production builds the OpenBao Transit `pii-email`
// client. Fail-closed: any error means no plaintext, no fallback.
func (s *Service) decryptSubmissionEmail(ctx context.Context, ciphertext string) (string, error) {
	if s.deps.DecryptEmail != nil {
		return s.deps.DecryptEmail(ctx, ciphertext)
	}
	cfg := openbao.TransitClientConfig{
		Addr:       os.Getenv("OPENBAO_ADDR"),
		Token:      os.Getenv("OPENBAO_TOKEN"),
		CACertPath: os.Getenv("OPENBAO_CACERT"),
		Timeout:    10 * time.Second,
	}
	client, err := openbao.NewTransitClient(cfg)
	if err != nil {
		return "", fmt.Errorf("providerjourney: build transit client: %w", err)
	}
	pt, err := client.DecryptEmail(ciphertext)
	if err != nil {
		return "", fmt.Errorf("providerjourney: %w", err)
	}
	return string(pt), nil
}

// ViewSubmissionEmail returns the decrypted email of one pending
// record to a RoleOrgAdmin caller, emitting exactly one
// submission.email.read audit record per successful view. A
// non-admin caller is denied (PermissionDenied) with no read and
// no decrypt; a nil reader/decrypt/audit dep fails closed
// (Unavailable) — an unaudited plaintext view never succeeds.
func (s *Service) ViewSubmissionEmail(ctx context.Context, submissionID string) (string, error) {
	if err := authz.RequireRole(ctx, authz.RoleOrgAdmin); err != nil {
		return "", status.Error(codes.PermissionDenied, "org admin role required")
	}
	if s.deps.SubmissionEmails == nil || s.deps.Audit == nil {
		return "", status.Error(codes.Unavailable, "submission email view unavailable")
	}
	cipher, err := s.deps.SubmissionEmails.FindEncryptedEmail(ctx, submissionID)
	if err != nil || len(cipher) == 0 {
		return "", status.Error(codes.NotFound, "not found")
	}
	plain, err := s.decryptSubmissionEmail(ctx, string(cipher))
	if err != nil {
		return "", status.Error(codes.Unavailable, "submission email view unavailable")
	}
	tc, _ := authz.TenantContextFrom(ctx)
	actor := audit.Actor{Type: audit.ActorTypeUser, ID: tc.UserID}
	resource := audit.Resource{Type: "provider_evidence_submission", ID: submissionID}
	if err := s.deps.Audit.Log(ctx, "submission.email.read", actor, resource); err != nil {
		return "", status.Error(codes.Unavailable, "submission email view unavailable")
	}
	return plain, nil
}
