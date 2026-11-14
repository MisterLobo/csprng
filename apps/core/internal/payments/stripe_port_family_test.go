// Package payments_test is the compiled cross-package consumer proof
// for the construction seam. The wiring seam (TKT-316j,
// internal/server/stripe_wiring.go) calls exactly this call sequence:
// payments.NewAccount(creds) followed by payments.NewDepositPort(acct).
// This file proves the path compiles and constructs across the package
// boundary; it asserts nothing about Stripe wire behaviour.
package payments_test

import (
	"testing"

	"github.com/csprng/core/internal/payments"
)

// TestAccountToDepositPortConsumerCall performs the exact call sequence
// the wiring seam will make: one hop (NewAccount), one thin deposit
// port (NewDepositPort). One custody pass, no other seam touched.
func TestAccountToDepositPortConsumerCall(t *testing.T) {
	creds := payments.Credentials{
		APIKey:        "sk_test_consumer_000000000000000000000001",
		WebhookSecret: "testsecret-consumer-000000000000000000000001",
		AccountRef:    "acct_consumer",
	}
	acct, err := payments.NewAccount(creds)
	if err != nil {
		t.Fatalf("NewAccount: %v", err)
	}
	port, err := payments.NewDepositPort(acct)
	if err != nil {
		t.Fatalf("NewDepositPort: %v", err)
	}
	if port == nil {
		t.Fatal("NewDepositPort returned a nil port")
	}
	var _ payments.PaymentPort = port
}
