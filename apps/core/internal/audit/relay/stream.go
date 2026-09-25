package relay

import (
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
)

// StreamName is the JetStream stream that carries audit events.
const StreamName = "AUDIT"

// StreamSubjects is the subject filter for the AUDIT stream.
// Wildcard matches all tenant-specific audit subjects: audit.slug.event_type
var StreamSubjects = []string{"audit.>"}

// StreamConfig returns the NATS JetStream stream configuration for the
// audit pipeline. The stream:
//   - Uses file-based persistence for durability
//   - Enables deduplication with a 2-minute window (per ADR-009)
//   - Retains messages for the configured duration (default 7 days)
//   - Limits message size to 8MB (matches NATS helm max_payload)
func StreamConfig(name string, maxAge time.Duration) *nats.StreamConfig {
	if maxAge <= 0 {
		maxAge = 7 * 24 * time.Hour // 7 days default
	}
	return &nats.StreamConfig{
		Name:       name,
		Subjects:   StreamSubjects,
		Storage:    nats.FileStorage,       // durable, survives restarts
		Retention:  nats.LimitsPolicy,      // enforce max age + size
		MaxAge:     maxAge,                 // auto-purge after retention period
		MaxBytes:   5 * 1024 * 1024 * 1024, // 5GB max stream size
		MaxMsgSize: 8 * 1024 * 1024,        // 8MB max per message
		Discard:    nats.DiscardOld,        // drop oldest when full
		Duplicates: 2 * time.Minute,        // dedup window (ADR-009)
		Replicas:   1,                      // single replica for dev; 3 for prod
	}
}

// EnsureStream creates the JetStream stream if it doesn't exist, or
// updates its configuration if it does. It is idempotent.
func EnsureStream(js nats.JetStreamContext, cfg *nats.StreamConfig) error {
	if cfg == nil {
		return fmt.Errorf("relay: stream config is nil")
	}

	info, err := js.StreamInfo(cfg.Name)
	if err != nil {
		// Stream doesn't exist — create it.
		_, err := js.AddStream(cfg)
		if err != nil {
			return fmt.Errorf("relay: create stream %q: %w", cfg.Name, err)
		}
		return nil
	}

	// Stream exists — update config.
	_, err = js.UpdateStream(cfg)
	if err != nil {
		return fmt.Errorf("relay: update stream %q: %w", cfg.Name, err)
	}
	_ = info
	return nil
}

// ConsumerConfig builds the consumer config for the B1 audit store.
// Uses explicit acknowledgment and delivers all available messages.
func ConsumerConfig(stream, name string) *nats.ConsumerConfig {
	return &nats.ConsumerConfig{
		Durable:       name,
		Description:   "B1 audit store consumer",
		AckPolicy:     nats.AckExplicitPolicy,
		MaxDeliver:    3,                     // retry failed messages 3 times
		AckWait:       30 * time.Second,      // wait for ack before redelivery
		DeliverPolicy: nats.DeliverAllPolicy, // catch up from beginning
		ReplayPolicy:  nats.ReplayInstantPolicy,
	}
}
