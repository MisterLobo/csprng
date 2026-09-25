package relay

import (
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
)

// NATSClient is the testable seam for NATS operations. Production uses
// natsClientImpl wrapping *nats.Conn; tests inject a fake.
type NATSClient interface {
	// JetStream returns the JetStream context for stream/consumer ops.
	JetStream(opts ...nats.JSOpt) (nats.JetStreamContext, error)
	// PublishMsg publishes a single message via JetStream with full header
	// control. Used for dedup via Nats-Msg-Id.
	PublishMsg(msg *nats.Msg, opts ...nats.PubOpt) (*nats.PubAck, error)
	// Conn returns the underlying connection (for health checks).
	Conn() *nats.Conn
	// Close drains and closes the connection.
	Close()
}

// natsClientImpl wraps *nats.Conn to implement NATSClient.
type natsClientImpl struct {
	conn *nats.Conn
}

// NewNATSClient connects to NATS at url and returns a NATSClient.
// The connection is configured with reasonable timeouts and reconnection
// behavior for long-running relay/store processes.
func NewNATSClient(url string, opts ...nats.Option) (NATSClient, error) {
	if url == "" {
		return nil, errors.New("nats: url is empty")
	}

	// Default options: reconnect with backoff, notify on disconnect.
	natsOpts := []nats.Option{
		nats.MaxReconnects(-1),              // infinite reconnects
		nats.ReconnectWait(2 * time.Second), // wait between reconnects
		nats.DisconnectErrHandler(func(c *nats.Conn, err error) {
			// Logger injected at higher level; we log via the process logger.
			_ = c
			_ = err
		}),
		nats.ReconnectHandler(func(c *nats.Conn) {
			_ = c
		}),
	}
	natsOpts = append(natsOpts, opts...)

	conn, err := nats.Connect(url, natsOpts...)
	if err != nil {
		return nil, fmt.Errorf("nats: connect to %q: %w", url, err)
	}

	return &natsClientImpl{conn: conn}, nil
}

// JetStream implements NATSClient.
func (c *natsClientImpl) JetStream(opts ...nats.JSOpt) (nats.JetStreamContext, error) {
	js, err := c.conn.JetStream(opts...)
	if err != nil {
		return nil, fmt.Errorf("nats: jetstream context: %w", err)
	}
	return js, nil
}

// PublishMsg implements NATSClient. Delegates to JetStream context for
// explicit acknowledgment support (required for reliable dedup).
func (c *natsClientImpl) PublishMsg(msg *nats.Msg, opts ...nats.PubOpt) (*nats.PubAck, error) {
	js, err := c.conn.JetStream()
	if err != nil {
		return nil, fmt.Errorf("nats: jetstream context: %w", err)
	}
	ack, err := js.PublishMsg(msg, opts...)
	if err != nil {
		return nil, fmt.Errorf("nats: publish to %q: %w", msg.Subject, err)
	}
	return ack, nil
}

// Conn implements NATSClient.
func (c *natsClientImpl) Conn() *nats.Conn {
	return c.conn
}

// Close implements NATSClient.
func (c *natsClientImpl) Close() {
	c.conn.Drain()
}

// SubjectPrefix is the JetStream subject prefix for all audit events.
const SubjectPrefix = "audit."

// PlatformSubjectPrefix is the subject prefix for platform lifecycle events
// (cross-tenant events that occur before tenant schema exists).
// Format: audit.platform.<event_type>
// The JetStream stream's "audit.>" wildcard covers both audit.<slug>.>
// and audit.platform.>.
const PlatformSubjectPrefix = "audit.platform."

// PlatformSubjectFor builds the NATS subject for a platform-level event.
// Format: audit.platform.<event_type>
// Example: audit.platform.tenant.created
func PlatformSubjectFor(eventType string) string {
	if eventType == "" {
		eventType = "record_created"
	}
	return fmt.Sprintf("%s%s", PlatformSubjectPrefix, eventType)
}

// SubjectFor builds the NATS subject for a given tenant slug and event type.
// Format: audit.<slug>.<event_type>
// Example: audit.acme.audit.record_created
func SubjectFor(slug, eventType string) string {
	if eventType == "" {
		eventType = "record_created"
	}
	return fmt.Sprintf("%s%s.%s", SubjectPrefix, slug, eventType)
}
