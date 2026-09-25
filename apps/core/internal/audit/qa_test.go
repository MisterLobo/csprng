package audit

import (
	"encoding/json"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Sign → Verify round-trip test
// ---------------------------------------------------------------------------

func TestSignVerifyRoundTrip(t *testing.T) {
	// An audit record signed with ed25519Signer must verify against the
	// same canonical form. This is the core tamper-evidence guarantee.
	kp, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("GenerateKeypair: %v", err)
	}
	signer := NewSigner(kp)

	rec := AuditRecord{
		Version:      "1",
		Action:       "booking_created",
		ActorType:    "user",
		ResourceType: "booking",
		ResourceID:   "b_xyz789",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"provider_id":"p_9f3k"}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	sig, err := signer.Sign(canon)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	valid, err := VerifySignature(kp.PublicKeyBytes(), canon, sig)
	if err != nil {
		t.Fatalf("VerifySignature: %v", err)
	}
	if !valid {
		t.Error("sign→verify round trip failed for valid signature")
	}
}

func TestSignVerifyRoundTrip_FullAuditRecord(t *testing.T) {
	// Round-trip with all nullable fields populated.
	kp, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("GenerateKeypair: %v", err)
	}
	signer := NewSigner(kp)

	actorID := "u_9f3k"
	failureReason := "none"
	envelopeHash := "sha256:abc123"

	rec := AuditRecord{
		Version:       "1",
		Action:        "payout_initiated",
		ActorType:     "service",
		ActorID:       &actorID,
		ResourceType:  "payout",
		ResourceID:    "po_123",
		Outcome:       "success",
		FailureReason: &failureReason,
		EnvelopeHash:  &envelopeHash,
		Metadata:      json.RawMessage(`{"amount_cents":5000,"currency":"USD"}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	sig, err := signer.Sign(canon)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	valid, err := VerifySignature(kp.PublicKeyBytes(), canon, sig)
	if err != nil {
		t.Fatalf("VerifySignature: %v", err)
	}
	if !valid {
		t.Error("sign→verify round trip failed for full audit record")
	}
}

// ---------------------------------------------------------------------------
// Tamper detection tests
// ---------------------------------------------------------------------------

func TestTamperDetection_ModifiedAction(t *testing.T) {
	// Modifying ANY field in the canonical form must cause verification to fail.
	kp, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("GenerateKeypair: %v", err)
	}
	signer := NewSigner(kp)

	rec := AuditRecord{
		Version:      "1",
		Action:       "booking_created",
		ActorType:    "user",
		ResourceType: "booking",
		ResourceID:   "b_xyz789",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"provider_id":"p_9f3k"}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	sig, err := signer.Sign(canon)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	// Tamper: change the action.
	rec.Action = "booking_cancelled"
	canonTampered, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm (tampered): %v", err)
	}

	valid, err := VerifySignature(kp.PublicKeyBytes(), canonTampered, sig)
	if err != nil {
		t.Fatalf("VerifySignature: %v", err)
	}
	if valid {
		t.Error("tampered action should fail verification")
	}
}

func TestTamperDetection_ModifiedMetadata(t *testing.T) {
	kp, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("GenerateKeypair: %v", err)
	}
	signer := NewSigner(kp)

	rec := AuditRecord{
		Version:      "1",
		Action:       "booking_created",
		ActorType:    "user",
		ResourceType: "booking",
		ResourceID:   "b_xyz789",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"provider_id":"p_9f3k","candidate_count":47}`),
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	sig, err := signer.Sign(canon)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	// Tamper: modify metadata.
	rec.Metadata = json.RawMessage(`{"provider_id":"p_9f3k","candidate_count":999}`)
	canonTampered, _ := rec.canonicalForm()

	valid, _ := VerifySignature(kp.PublicKeyBytes(), canonTampered, sig)
	if valid {
		t.Error("tampered metadata should fail verification")
	}
}

func TestTamperDetection_WrongKey(t *testing.T) {
	// A signature from one key must NOT verify against a different key.
	kp1, _ := GenerateKeypair()
	kp2, _ := GenerateKeypair()
	signer1 := NewSigner(kp1)

	rec := AuditRecord{
		Version:      "1",
		Action:       "test",
		ActorType:    "user",
		ResourceType: "test",
		ResourceID:   "t_1",
		Outcome:      "success",
	}

	canon, _ := rec.canonicalForm()
	sig, _ := signer1.Sign(canon)

	valid, _ := VerifySignature(kp2.PublicKeyBytes(), canon, sig)
	if valid {
		t.Error("signature from key 1 should NOT verify against key 2")
	}
}

func TestTamperDetection_ModifiedSignature(t *testing.T) {
	kp, _ := GenerateKeypair()
	signer := NewSigner(kp)

	rec := AuditRecord{
		Version:      "1",
		Action:       "test",
		ActorType:    "user",
		ResourceType: "test",
		ResourceID:   "t_1",
		Outcome:      "success",
	}

	canon, _ := rec.canonicalForm()
	sig, _ := signer.Sign(canon)

	// Tamper with the signature itself (flip the last TWO hex nibbles to a
	// guaranteed-different value each). Flipping a single nibble to a fixed
	// value is a ~1/16 no-op when the nibble already equals it
	// (hex.EncodeToString emits lowercase, so the old A/B toggle always
	// wrote "A" and was a no-op for nibble 0xA).
	if len(sig) > 1 {
		raw := []byte(sig)
		for _, i := range []int{len(raw) - 1, len(raw) - 2} {
			if raw[i] == '0' {
				raw[i] = '1'
			} else {
				raw[i] = '0'
			}
		}
		tamperedSig := string(raw)

		valid, _ := VerifySignature(kp.PublicKeyBytes(), canon, tamperedSig)
		if valid {
			t.Error("tampered signature should fail verification")
		}
	}
}

// ---------------------------------------------------------------------------
// Canonical form immutability
// ---------------------------------------------------------------------------

func TestCanonicalForm_FieldOrderingDeterministic(t *testing.T) {
	// The canonical form must be deterministic regardless of how the record
	// is constructed (e.g., via Log() vs manual struct).
	rec1 := AuditRecord{
		Version:      "1",
		Action:       "booking_created",
		ActorType:    "user",
		ResourceType: "booking",
		ResourceID:   "b_xyz789",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{}`),
	}
	rec2 := AuditRecord{
		Outcome:      "success",
		ResourceID:   "b_xyz789",
		ResourceType: "booking",
		ActorType:    "user",
		Action:       "booking_created",
		Version:      "1",
		Metadata:     json.RawMessage(`{}`),
	}

	c1, _ := rec1.canonicalForm()
	c2, _ := rec2.canonicalForm()

	if string(c1) != string(c2) {
		t.Errorf("canonical form is not deterministic:\n%s\nvs\n%s", c1, c2)
	}
}

// ---------------------------------------------------------------------------
// Audit record with minimal fields
// ---------------------------------------------------------------------------

func TestSignVerify_MinimalRecord(t *testing.T) {
	kp, _ := GenerateKeypair()
	signer := NewSigner(kp)

	rec := AuditRecord{
		Version:      "1",
		Action:       "login",
		ActorType:    "user",
		ResourceType: "session",
		ResourceID:   "s_abc",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{}`),
	}

	canon, _ := rec.canonicalForm()
	sig, _ := signer.Sign(canon)

	valid, _ := VerifySignature(kp.PublicKeyBytes(), canon, sig)
	if !valid {
		t.Error("minimal record sign→verify failed")
	}
}

// ---------------------------------------------------------------------------
// Signature format validation
// ---------------------------------------------------------------------------

func TestSignature_IsHexEncoded(t *testing.T) {
	kp, _ := GenerateKeypair()
	signer := NewSigner(kp)

	rec := AuditRecord{
		Version:      "1",
		Action:       "test",
		ActorType:    "system",
		ResourceType: "test",
		ResourceID:   "t_1",
		Outcome:      "success",
	}

	canon, _ := rec.canonicalForm()
	sig, err := signer.Sign(canon)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	// Signature must be hex-encoded (ed25519 signatures are 64 bytes → 128 hex chars).
	if len(sig) != 128 {
		t.Errorf("signature length = %d, want 128 (64 bytes hex-encoded)", len(sig))
	}

	// Must be valid hex.
	for _, c := range sig {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Errorf("signature contains non-hex character: %q", string(c))
			break
		}
	}
}

// ---------------------------------------------------------------------------
// Verify the canonical form is the SAME for both signing and verification
// ---------------------------------------------------------------------------

func TestVerifyUsesSameCanonicalFormAsSign(t *testing.T) {
	// The SQLAuditLogger.Verify() reconstructs the canonical form from the
	// stored record. We verify that the reconstruction produces the same
	// bytes as the original signing path.
	kp, _ := GenerateKeypair()
	signer := NewSigner(kp)

	actorID := "u_test"
	original := AuditRecord{
		Version:      "1",
		Action:       "booking_created",
		ActorType:    "user",
		ActorID:      &actorID,
		ResourceType: "booking",
		ResourceID:   "b_xyz789",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"provider_id":"p_9f3k"}`),
	}

	// Sign path canonical form.
	canonSign, _ := original.canonicalForm()
	sig, _ := signer.Sign(canonSign)

	// Verify path: reconstruct from stored fields (simulates Verify()).
	// The Verify() method reads all fields except signature/signer_kid and
	// rebuilds canonical form.
	reconstructed := AuditRecord{
		Version:      original.Version,
		Action:       original.Action,
		ActorType:    original.ActorType,
		ActorID:      original.ActorID,
		ResourceType: original.ResourceType,
		ResourceID:   original.ResourceID,
		Outcome:      original.Outcome,
		Metadata:     original.Metadata,
	}

	canonVerify, _ := reconstructed.canonicalForm()

	if string(canonSign) != string(canonVerify) {
		t.Errorf("canonical form mismatch:\nsign:  %s\nverify: %s", canonSign, canonVerify)
	}

	// Verify signature against the reconstructed form.
	valid, _ := VerifySignature(kp.PublicKeyBytes(), canonVerify, sig)
	if !valid {
		t.Error("signature should verify against reconstructed canonical form")
	}
}

// ---------------------------------------------------------------------------
// PII audit: ensure no PII patterns appear in canonical form
// ---------------------------------------------------------------------------

func TestCanonicalForm_NoPIIPatterns(t *testing.T) {
	// The canonical form of any audit record must not contain email addresses,
	// phone numbers, or other PII patterns.
	rec := AuditRecord{
		Version:      "1",
		Action:       "booking_created",
		ActorType:    "user",
		ResourceType: "booking",
		ResourceID:   "b_xyz789",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"provider_id":"p_9f3k","candidate_count":47}`),
	}

	canon, _ := rec.canonicalForm()
	canonStr := string(canon)

	// No email addresses.
	if strings.Contains(canonStr, "@") {
		t.Error("canonical form must not contain email addresses")
	}

	// No phone number patterns (simple heuristic: no 10+ digit numbers).
	for _, word := range strings.FieldsFunc(canonStr, func(r rune) bool {
		return r == ',' || r == ':' || r == '{' || r == '}' || r == '"' || r == ' '
	}) {
		if len(word) >= 10 {
			allDigits := true
			for _, c := range word {
				if c < '0' || c > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				t.Errorf("canonical form may contain phone number-like value: %q", word)
			}
		}
	}
}
