package observability

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"log/slog"
)

// LogStageBoundary emits the per-stage boundary record at Info level.
//
// It is the single log call a pipeline stage makes per boundary; every
// key it emits comes from StageRecord.LogAttrs, so the privacy
// allow-list is enforced by construction. A nil logger is tolerated (no
// emission) rather than panicking — an unwired logger must not take down
// a search.
func LogStageBoundary(logger *slog.Logger, rec StageRecord) {
	if logger == nil {
		return
	}
	logger.Info("observability: stage boundary", rec.LogAttrs()...)
}

// LogHashedVector emits the ONLY sanctioned vector log line: the vector
// itself is never logged, only its deterministic hash plus the log-safe
// kid and scope labels (search-pipeline.md §1 Rule 3 and §2.4;
// crypto-layers.md §4 — "vectors are hashed in debug logs").
//
// The passed hash MUST come from HashVector. This function does not take
// the vector at all: the only way to get a hash here is to compute one,
// so the raw vector has no path into the log line.
func LogHashedVector(logger *slog.Logger, rec StageRecord, vectorHash string) {
	if logger == nil {
		return
	}
	logger.Debug("observability: vector hashed for debug log",
		KeyKID, rec.KID,
		"vector_hash", vectorHash,
		KeyScopeLabels, rec.ScopeLabels,
	)
}

// HashVector returns the deterministic SHA-256 hash of a quantized
// vector as lowercase hex. It is the watermark that may appear in a
// debug log; the vector itself never does. The encoding is fixed
// (little-endian int32 per element) so the hash is stable across
// platforms.
func HashVector(vector []int32) string {
	h := sha256.New()
	var buf [4]byte
	for _, v := range vector {
		binary.LittleEndian.PutUint32(buf[:], uint32(v))
		h.Write(buf[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}
