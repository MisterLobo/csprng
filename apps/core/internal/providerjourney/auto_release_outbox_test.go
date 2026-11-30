package providerjourney

// TKT-331q producer: pure-helper pins for the outbox-insert obligation.
// The transactional proof (one row per release, same-tx rollback, rerun
// convergence) lives in auto_release_outbox_scratch_test.go behind the
// sanctioned scratch venue; this file keeps the hermetic gate covering
// the payload contract and the schema→slug derivation with no infra.

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestActivationOutboxPayloadShape(t *testing.T) {
	pid := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	payload, err := activationOutboxPayload(pid, "acme")
	if err != nil {
		t.Fatalf("activationOutboxPayload: %v", err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("payload must be valid JSON: %v", err)
	}
	if len(decoded) != 2 || decoded["provider_id"] != pid.String() || decoded["tenant_id"] != "acme" {
		t.Fatalf("payload = %s, want exactly provider_id=%s tenant_id=acme", payload, pid)
	}
}

func TestSlugFromTenantSchema(t *testing.T) {
	for _, tc := range []struct {
		schema  string
		want    string
		wantErr bool
	}{
		{"tenant_acme", "acme", false},
		{"tenant_itest-1a2b3c4d", "itest-1a2b3c4d", false},
		{"public", "", true},
		{"tenant_", "", true},
		{"", "", true},
	} {
		got, err := slugFromTenantSchema(tc.schema)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("slugFromTenantSchema(%q) = %q, want error", tc.schema, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("slugFromTenantSchema(%q) = %q, %v; want %q", tc.schema, got, err, tc.want)
		}
	}
}
