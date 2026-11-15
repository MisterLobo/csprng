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

// TestAccountToSiblingPortsConsumerCall proves the sibling ports are
// reachable across the package boundary through the same hoisted hop:
// one hop (NewAccount), N thin ports (NewCredentialingPort,
// NewSubscriptionPort) — the D9 "per account once, N thin ports"
// call path at TKT-316g's landing. No Stripe behavior is asserted
// beyond construction and interface satisfaction.
func TestAccountToSiblingPortsConsumerCall(t *testing.T) {
	creds := payments.Credentials{
		APIKey:        "sk_test_consumer_000000000000000000000002",
		WebhookSecret: "testsecret-consumer-000000000000000000000002",
		AccountRef:    "acct_consumer_siblings",
	}
	acct, err := payments.NewAccount(creds)
	if err != nil {
		t.Fatalf("NewAccount: %v", err)
	}
	credentialing, err := payments.NewCredentialingPort(acct)
	if err != nil {
		t.Fatalf("NewCredentialingPort: %v", err)
	}
	if credentialing == nil {
		t.Fatal("NewCredentialingPort returned a nil port")
	}
	var _ payments.CredentialingPort = credentialing

	subscription, err := payments.NewSubscriptionPort(acct)
	if err != nil {
		t.Fatalf("NewSubscriptionPort: %v", err)
	}
	if subscription == nil {
		t.Fatal("NewSubscriptionPort returned a nil port")
	}
	var _ payments.SubscriptionPort = subscription
}
