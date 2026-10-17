package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

type gatewayFunc func(context.Context, GatewayEnvelope) error

func (f gatewayFunc) Route(ctx context.Context, env GatewayEnvelope) error { return f(ctx, env) }

func TestEncryptBeforeDeliver(t *testing.T) {
	box := AESGCMBox{}
	sessionKey := bytes.Repeat([]byte{7}, sessionKeyLen)

	payload := ResultPayload{
		TenantID:       "t_9f3k",
		CandidateCount: 2,
		Ranked: []RankedResult{
			{ProviderID: "p_secret_provider", Rank: 1},
			{ProviderID: "p_other", Rank: 2},
		},
	}

	var routed GatewayEnvelope
	var routedCalls int
	gw := gatewayFunc(func(_ context.Context, env GatewayEnvelope) error {
		routed = env
		routedCalls++
		return nil
	})

	env, err := Deliver(context.Background(), gw, box, sessionKey, "tenant/t_9f3k/org/o_7q2m/booking/v3", payload)
	if err != nil {
		t.Fatalf("Deliver: %v", err)
	}
	if routedCalls != 1 {
		t.Fatalf("gateway route calls = %d, want 1", routedCalls)
	}

	// The gateway receives only ciphertext: the serialized envelope must
	// not contain the raw ranked result content. The kid is non-secret
	// routing material (crypto-layers.md §4) and may carry the opaque
	// tenant/org/purpose segments.
	raw, err := json.Marshal(routed)
	if err != nil {
		t.Fatalf("marshal gateway envelope: %v", err)
	}
	for _, secret := range []string{"p_secret_provider", "p_other"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("gateway envelope leaked plaintext result %q: %s", secret, raw)
		}
	}
	if bytes.Contains(raw, []byte(`"ranked"`)) || bytes.Contains(raw, []byte(`"candidate_count"`)) {
		t.Errorf("gateway envelope exposed a plaintext payload field: %s", raw)
	}
	if len(env.Ciphertext) == 0 {
		t.Fatal("ciphertext is empty")
	}
	if env.Ciphertext == nil || len(env.Nonce) == 0 {
		t.Fatal("nonce is empty")
	}
	if env.KID != "tenant/t_9f3k/org/o_7q2m/booking/v3" {
		t.Errorf("kid = %q, want the session key id", env.KID)
	}

	// The client (which holds the session key) can recover the payload.
	plaintext, err := box.Open(sessionKey, env.Ciphertext, env.Nonce)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	var got ResultPayload
	if err := json.Unmarshal(plaintext, &got); err != nil {
		t.Fatalf("unmarshal decrypted payload: %v", err)
	}
	if got.TenantID != payload.TenantID || got.CandidateCount != payload.CandidateCount || len(got.Ranked) != 2 {
		t.Fatalf("round-trip payload mismatch: %+v", got)
	}
	if got.Ranked[0].ProviderID != "p_secret_provider" || got.Ranked[0].Rank != 1 {
		t.Fatalf("round-trip ranked mismatch: %+v", got.Ranked)
	}

	// A wrong key must fail closed rather than return garbage.
	if _, err := box.Open(bytes.Repeat([]byte{9}, sessionKeyLen), env.Ciphertext, env.Nonce); err == nil {
		t.Fatal("Open with wrong key succeeded; AEAD must reject")
	}
}

func TestEncryptResultRejectsBadKeyLength(t *testing.T) {
	_, err := EncryptResult(AESGCMBox{}, []byte("short"), "kid", ResultPayload{})
	if err == nil {
		t.Fatal("expected error for non-32-byte session key")
	}
}
