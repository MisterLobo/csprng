package providerjourney

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
)

// fakeSubmissionEmails is the in-memory SubmissionEmailReader.
type fakeSubmissionEmails struct {
	cipher []byte
	reads  int
}

func (f *fakeSubmissionEmails) FindEncryptedEmail(_ context.Context, _ string) ([]byte, error) {
	f.reads++
	return f.cipher, nil
}

// fakeAuditLogger records every Log call (audit.AuditLogger seam).
type fakeAuditLogger struct {
	actions []string
}

func (f *fakeAuditLogger) Log(_ context.Context, action string, _ audit.Actor, _ audit.Resource, _ ...audit.Option) error {
	f.actions = append(f.actions, action)
	return nil
}

func (f *fakeAuditLogger) Verify(_ context.Context, _ uuid.UUID) (bool, error) {
	return true, nil
}

func adminCtx(roles ...authz.Role) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID: "user-1", TenantID: "11111111-1111-1111-1111-111111111111", Roles: roles,
	})
}

func adminSvc(reader *fakeSubmissionEmails, logger *fakeAuditLogger, decryptCalls *int) *Service {
	return NewService(Deps{
		SubmissionEmails: reader,
		DecryptEmail: func(_ context.Context, ciphertext string) (string, error) {
			*decryptCalls++
			return "applicant@example.com", nil
		},
		Audit: logger,
	})
}

// AC12 — A non-admin caller is denied with no decrypt.
func TestViewSubmissionEmailDeniesNonAdmin(t *testing.T) {
	reader := &fakeSubmissionEmails{cipher: []byte("fake:applicant@example.com")}
	logger := &fakeAuditLogger{}
	decrypts := 0
	s := adminSvc(reader, logger, &decrypts)
	if _, err := s.ViewSubmissionEmail(adminCtx(authz.RoleOrgMember), "sub-1"); err == nil {
		t.Fatal("ViewSubmissionEmail as org member: want a denial, got nil")
	}
	if decrypts != 0 {
		t.Errorf("decrypt calls = %d, want 0 (denied before decrypt)", decrypts)
	}
	if reader.reads != 0 {
		t.Errorf("reader reads = %d, want 0", reader.reads)
	}
	if len(logger.actions) != 0 {
		t.Errorf("audit records = %d, want 0", len(logger.actions))
	}
}

// AC13 — Each successful view emits exactly one submission.email.read.
func TestViewSubmissionEmailAuditsEachView(t *testing.T) {
	reader := &fakeSubmissionEmails{cipher: []byte("fake:applicant@example.com")}
	logger := &fakeAuditLogger{}
	decrypts := 0
	s := adminSvc(reader, logger, &decrypts)
	ctx := adminCtx(authz.RoleOrgAdmin)
	for i := 0; i < 2; i++ {
		got, err := s.ViewSubmissionEmail(ctx, "sub-1")
		if err != nil {
			t.Fatalf("view %d: %v", i, err)
		}
		if got != "applicant@example.com" {
			t.Errorf("view %d email = %q, want the decrypted address", i, got)
		}
	}
	if len(logger.actions) != 2 {
		t.Fatalf("audit records = %d, want exactly 2 (one per view)", len(logger.actions))
	}
	for _, a := range logger.actions {
		if a != "submission.email.read" {
			t.Errorf("audit action = %q, want submission.email.read", a)
		}
	}
}
