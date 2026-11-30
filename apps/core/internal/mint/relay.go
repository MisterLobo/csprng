// TKT-316n Stage C-2 — the market-mint outbox relay (ADR-042 D4/D5).
//
// The Save transaction (internal/catalog.CommitOverrides) commits the
// authored override rows and exactly one public.mint_outbox row in one
// pg transaction, publish-after-commit by construction. This relay is
// the pre-publish half of that pin: it drains committed rows whose
// pub_at IS NULL to JetStream (MARKETPLACE stream, subject
// marketplace.<slug>.mint) and only THEN stamps pub_at — inside the
// same pg transaction that claimed the rows, after the PubAck.
//
// At-least-once delivery. A publish that never reaches the ack leaves
// pub_at NULL and the row is claimed again on the next pass; JetStream
// collapses the duplicate at the stream (Duplicates window, StreamConfig)
// and the consumer's pre-insert dedup ledger absorbs anything that
// leaks through (same-digest replay ⇒ no-op ack). A row the relay cannot
// parse or whose payload names a different snapshot than the row is
// TERMINAL for this lane: the relay logs it and leaves pub_at NULL —
// the D13(b) unminted marker is the consumer's act, never the relay's
// (ADR-041f D13 / TKT-316n). Unparseable rows never block well-formed
// rows claimed in the same batch.
//
// Never creates or updates the stream, never touches public.market_template,
// never writes a value of any class. The poll cadence is pinned once,
// here; the loop lives beside the drain so the unit is testable without
// a broker.
package mint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
)

const (
	// OutboxRelayBatchSize bounds one drain pass: at most this many
	// rows are claimed (FOR UPDATE SKIP LOCKED) and published per call.
	OutboxRelayBatchSize = 10
	// OutboxRelayPollInterval is the loop cadence between drain passes.
	// Pinned once, here; cmd/mint-relay may override via env at the
	// call site (never inline).
	OutboxRelayPollInterval = 250 * time.Millisecond
)

// Publisher is the narrow publish seam the relay drains through.
// *nats.JetStreamContext satisfies it (variadic PubOpt); tests inject a
// recording stub. The relay never calls AddStream/UpdateStream — the
// MARKETPLACE stream is ensured at boot by the service that boots it
// (`cmd/core` via `internal/audit/relay`'s exported EnsureStream,
// create-or-update, config-only; see TKT-316y R11).
type Publisher interface {
	PublishMsg(msg *nats.Msg, opts ...nats.PubOpt) (*nats.PubAck, error)
}

// Relay drains public.mint_outbox into JetStream. The zero value is
// not usable — construct with NewRelay.
type Relay struct {
	db        *bun.DB
	publisher Publisher
	batch     int
}

// NewRelay builds a Relay. db must be bound to the platform database
// (public schema); publisher is typically the JetStream context. A
// non-positive batchSize selects OutboxRelayBatchSize.
func NewRelay(db *bun.DB, publisher Publisher, batchSize int) (*Relay, error) {
	if db == nil {
		return nil, errors.New("mint relay: nil database handle")
	}
	if publisher == nil {
		return nil, errors.New("mint relay: nil publisher")
	}
	if batchSize <= 0 {
		batchSize = OutboxRelayBatchSize
	}
	return &Relay{db: db, publisher: publisher, batch: batchSize}, nil
}

// claimedOutboxRow is one row claimed FOR UPDATE by a drain pass.
// Payload is the raw committed JSONB object byte-for-byte — the relay
// validates its shape and publishes it verbatim.
type claimedOutboxRow struct {
	ID           uuid.UUID       `bun:"id"`
	Subject      string          `bun:"subject"`
	Payload      json.RawMessage `bun:"payload"`
	SnapshotUUID uuid.UUID       `bun:"snapshot_uuid"`
}

// Drain claims up to r.batch unpublished rows (pub_at IS NULL) with
// SELECT … FOR UPDATE SKIP LOCKED, publishes each to JetStream under
// its committed subject with Nats-Msg-Id market.mint:<snapshot_uuid>,
// waits for the PubAck, and sets pub_at = now() inside the same pg
// transaction that claimed the rows. Rows that fail to publish —
// transient or terminal — keep pub_at NULL and are retried/logged on
// the next pass; un-claimed rows (pub_at already set, or locked by a
// concurrent drain) stay untouched. Returns the number of rows
// published in this pass plus a joined error over per-row failures;
// a nil error means every claimed row published and marked.
func (r *Relay) Drain(ctx context.Context) (int, error) {
	published := 0
	var rowErrs []error
	txErr := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var rows []claimedOutboxRow
		if err := tx.NewRaw(
			`SELECT id, subject, payload, snapshot_uuid
			   FROM public.mint_outbox
			  WHERE pub_at IS NULL
			  ORDER BY created_at, id
			  LIMIT ? FOR UPDATE SKIP LOCKED`, r.batch).
			Scan(ctx, &rows); err != nil {
			return fmt.Errorf("mint relay: claim: %w", err)
		}
		for i := range rows {
			row := &rows[i]
			if err := r.publishRow(ctx, row); err != nil {
				// Deterministic (subject/payload) or transient (publish):
				// leave pub_at NULL, keep the row open, do not block the
				// rest of the batch. The D13(b) marker is the consumer's
				// record, never the relay's.
				slog.Error("market_mint_relay_publish_failed", "id", row.ID, "err", err)
				rowErrs = append(rowErrs, err)
				continue
			}
			if _, err := tx.NewRaw(
				`UPDATE public.mint_outbox SET pub_at = now() WHERE id = ? AND pub_at IS NULL`,
				row.ID).Exec(ctx); err != nil {
				// The publish already happened but the mark failed: the
				// transaction aborts and ALL marks in this pass roll back.
				// Unmarked rows re-publish next pass; JetStream collapses
				// duplicates (Duplicates window) and the consumer no-ops
				// on matching ledger digests. Holding a broken transaction
				// open to keep publishing would be strictly worse.
				return fmt.Errorf("mint relay: mark published %s: %w", row.ID, err)
			}
			published++
		}
		return nil
	})
	if txErr != nil {
		rowErrs = append(rowErrs, txErr)
	}
	return published, errors.Join(rowErrs...)
}

// publishRow validates one claimed row and publishes it. Subject is
// strictly parsed (marketplace.<slug>.mint); the payload is strictly
// decoded (one key, snapshot_uuid, DisallowUnknownFields); the decoded
// snapshot must equal the row's snapshot_uuid. Any failure is an error
// — the row stays open. The published bytes are the committed payload,
// byte-for-byte.
func (r *Relay) publishRow(_ context.Context, row *claimedOutboxRow) error {
	if _, ok := parseMintSubject(row.Subject); !ok {
		return fmt.Errorf("mint relay: subject outside the pinned grammar (id %s)", row.ID)
	}
	snapshot, err := strictDecodeMintPayload(row.Payload)
	if err != nil {
		return fmt.Errorf("mint relay: payload rejected (id %s)", row.ID)
	}
	if snapshot != row.SnapshotUUID {
		return fmt.Errorf("mint relay: payload snapshot does not equal row snapshot_uuid (id %s)", row.ID)
	}
	msg := &nats.Msg{
		Subject: row.Subject,
		Data:    append([]byte(nil), row.Payload...),
		Header:  nats.Header{NatsMsgIDHeader: []string{MsgID(snapshot)}},
	}
	ack, err := r.publisher.PublishMsg(msg)
	if err != nil {
		return fmt.Errorf("mint relay: publish: %w", err)
	}
	if ack == nil {
		return errors.New("mint relay: publish: nil PubAck")
	}
	return nil
}

// Run drains on the pinned cadence until ctx is done. A failed pass is
// logged and the loop continues — transient pg/NATS unavailability
// delays the publish, never loses a committed row.
func (r *Relay) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = OutboxRelayPollInterval
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		if _, err := r.Drain(ctx); err != nil {
			slog.Error("market_mint_relay_drain_failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}
