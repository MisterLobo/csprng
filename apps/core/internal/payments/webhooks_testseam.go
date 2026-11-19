package payments

// TKT-316i — test-only seams wired ONLY under APP_ENV=test at the
// composition root (server.Run). Never wired in any production posture
// (prod/production/staging wires nothing); never compiled behind a
// build tag so the wiring can be reviewed in-tree.

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// TestPlainDecrypter is the in-envelope decrypt for the APP_ENV=test
// canned-envelope handshake: secret_ciphertext bytes ARE the webhook
// secret plaintext (e.g. the canned test fixture stored by the test
// harness). There is no Transit round-trip; there is no KMS. This type
// MUST NOT be wired outside APP_ENV=test — the composition root gates
// it, and any production posture refuses it at Run (no Transit path
// shape is pinned until TKT-316ad).
type TestPlainDecrypter struct{}

// Decrypt returns the ciphertext bytes verbatim. Empty input refuses.
func (TestPlainDecrypter) Decrypt(_ context.Context, ciphertext []byte, _ string) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, errors.New("payments: empty in-envelope ciphertext")
	}
	return append([]byte(nil), ciphertext...), nil
}

// TestLoggingAttributionSink is the APP_ENV=test attribution receipt:
// one stderr line per verify-time decrypt, carrying EXACTLY the pinned
// class fields (lane, scope, integration_type, event_id) — never body
// bytes, never secret material, never PII. It exists so the canned-
// envelope handshake transcript carries the receipt AC4 asserts; it is
// not an audit store and is never wired in production.
type TestLoggingAttributionSink struct{}

// WriteIntegrationAttribution prints the pinned four-field receipt.
func (TestLoggingAttributionSink) WriteIntegrationAttribution(_ context.Context, row IntegrationAttribution) error {
	if row.Lane == "" || row.Scope == "" || row.IntegrationType == "" || row.EventID == "" {
		return errors.New("payments: test attribution sink refuses an incomplete pinned payload")
	}
	fmt.Fprintf(os.Stderr, "integration_attribution {\"lane\":%q,\"scope\":%q,\"integration_type\":%q,\"event_id\":%q}\n",
		row.Lane, row.Scope, row.IntegrationType, row.EventID)
	return nil
}
