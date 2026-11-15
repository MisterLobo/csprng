package catalogprovision

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// VerifyReleasePin checks sha256(input) against the release/tag-pinned
// digest. An absent pin (empty/whitespace) is a refusal — never a
// skip, never a pass. A mismatch is a refusal. Errors name the class
// only; the pinned value is never echoed.
func VerifyReleasePin(input []byte, pinnedSHA256Hex string) error {
	pinned := strings.ToLower(strings.TrimSpace(pinnedSHA256Hex))
	if pinned == "" {
		return failClass(ClassReleasePinAbsent)
	}
	if len(pinned) != sha256.Size*2 {
		return failClass(ClassReleasePinMismatch)
	}
	if _, err := hex.DecodeString(pinned); err != nil {
		return failClass(ClassReleasePinMismatch)
	}
	sum := sha256.Sum256(input)
	got := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(got), []byte(pinned)) != 1 {
		return failClass(ClassReleasePinMismatch)
	}
	return nil
}
