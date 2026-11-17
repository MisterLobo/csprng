package main

// Market mint pipeline wiring (TKT-316n, Stage C-2/C-3) — relay +
// consumer as in-process goroutines, exactly the provider-activated
// shape (internal/server/provider_activated.go). No standalone relay
// binary: one process, one env gate.
//
// CSPRNG_MARKET_MINT_CONSUMER truthy ⇒ the market-mint goroutines are
// registered in this process. Absent/empty/any other value ⇒ neither
// starts — the fail-closed default. Environment only; there is no
// --mint flag on any production path.
//
// What starts for real when the gate is truthy:
//   - the outbox relay goroutine: drains public.mint_outbox rows whose
//     pub_at IS NULL to the MARKETPLACE JetStream stream (SELECT … FOR
//     UPDATE SKIP LOCKED, bounded batch, publish with Nats-Msg-Id
//     market.mint:<snapshot_uuid>, pub_at set only after the PubAck —
//     in the same pg transaction that claimed the row). Poll cadence is
//     the pinned constant (mint.OutboxRelayPollInterval, 250 ms); no
//     env flag. The MARKETPLACE stream is created here add-if-missing
//     only — an existing stream is byte-untouched (ops owns it).
//
// What fails closed when the gate is truthy:
//   - the mint consumer goroutine: the production market custody seam is
//     not built in-tree. RunConsumer's per-message dependency set needs a
//     Market factory that builds the per-call-unwrap payments.MarketCataloguePort
//     for the bound tenant — that factory needs the wrapped restricted key at
//     rest under `tenant/<tid>/kek/market/v{n}` (ADR-041c), and the wrap
//     ceremony + the wrapped-ciphertext lookup do not exist yet (TKT-316n
//     Stage B forks (10)/(11), owed to security at the wiring dispatch).
//     Starting the consumer against a custody-less Market factory would turn
//     every legitimate Save into either an artefact_create_failed verdict
//     (deps.Market == nil path) or a delivery-budget exhaustion that
//     dead-letters the message and writes a D13(b) unminted marker for state
//     that never reached the wire — a false refusal on the money path, with
//     the operator paged for a wiring gap. Fail-closed instead: the gate
//     validates config, opens and pings the platform handle and the NATS
//     connection (proving the relay half of the chain), logs one loud ERROR
//     naming the missing atoms, and registers nothing. Not a half-wired
//     consumer; the venue e2e (internal/mint/composition_test.go) proves
//     the full Save → outbox → relay → consumer → stubbed-Stripe path on
//     pgtest 15432.
//
// When the custody lane lands, this file is the ONLY place that changes:
// build the Market factory from the bound tenant's wrapped key (Transit
// unwrap, kek/market/v{n}, per-call at the call site) and start
//
//	go mint.RunConsumer(ctx, js, func(ctx context.Context, slug string) (mint.Deps, func(), error) {
//	    return mint.Deps{
//	        Public:    mint.NewSQLPublicReader(publicDB),
//	        OpenStore: mint.NewPGMintStoreOpener(cfg.DatabaseURL),
//	        Market:    func(ctx context.Context, binding mint.TenantBinding) (mint.ArtefactPort, error) { ... },
//	    }, func() {}, nil
//	})
// That is the Stage C-3 diff; nothing else on the path changes.
import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/mint"
)

// mintPipelineGateEnv is the fail-closed environment gate for BOTH the
// relay and the consumer. Only an explicit truthy value registers them;
// everything else leaves the pipeline unstarted.
const mintPipelineGateEnv = "CSPRNG_MARKET_MINT_CONSUMER"

func mintPipelineGateTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// mintPipelineNATSOptions mirrors the dev-CA trust pattern used by the
// provider-activated wiring (NATS_TLS_CA, else the dev CA when present).
func mintPipelineNATSOptions() []nats.Option {
	opts := []nats.Option{}
	ca := os.Getenv("NATS_TLS_CA")
	if ca == "" {
		ca = "infrastructure/certs/dev-ca.crt"
	}
	if _, err := os.Stat(ca); err == nil {
		opts = append(opts, nats.RootCAs(ca))
	}
	return opts
}

// ensureStreamAddOnly creates the MARKETPLACE stream when it is absent and
// leaves an existing stream completely untouched — never an UpdateStream
// from a boot path.
func ensureStreamAddOnly(js nats.JetStreamContext, cfg *nats.StreamConfig) error {
	if _, err := js.StreamInfo(cfg.Name); err == nil {
		return nil
	} else if !errors.Is(err, nats.ErrStreamNotFound) {
		return fmt.Errorf("mint pipeline: stream info %q: %w", cfg.Name, err)
	}
	if _, err := js.AddStream(cfg); err != nil {
		return fmt.Errorf("mint pipeline: create stream %q: %w", cfg.Name, err)
	}
	return nil
}

// startMarketMint registers the market-mint goroutines when the gate is
// truthy and returns a stop func (closes the NATS connection + the public
// pool); a no-op stop is returned when the gate is closed or the wiring
// fails closed. Best-effort by design, exactly the provider-activated
// posture: a missing/unreachable dependency logs and the process boots
// without the pipeline — outbox rows stay open; nothing is lost, only
// delayed.
func startMarketMint(ctx context.Context) func() {
	noop := func() {}
	if !mintPipelineGateTruthy(os.Getenv(mintPipelineGateEnv)) {
		return noop
	}
	cfg := config.LoadConfig()
	if cfg == nil {
		slog.Error("market_mint skipped: nil config")
		return noop
	}
	if strings.TrimSpace(cfg.DatabaseURL) == "" || strings.TrimSpace(cfg.NATSURL) == "" {
		slog.Error("market_mint skipped: DATABASE_URL or NATS_URL is not set")
		return noop
	}

	// Open the platform handle (public.mint_outbox claim/mark; the mint
	// consumer's registry reads share it once custody lands).
	sqldb, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		slog.Error("market_mint skipped: open database failed", "err", err)
		return noop
	}
	pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := sqldb.PingContext(pingCtx); err != nil {
		pingCancel()
		_ = sqldb.Close()
		slog.Error("market_mint skipped: database unreachable", "err", err)
		return noop
	}
	pingCancel()
	publicDB := bun.NewDB(sqldb, pgdialect.New())

	client, err := relay.NewNATSClient(cfg.NATSURL, mintPipelineNATSOptions()...)
	if err != nil {
		_ = publicDB.Close()
		slog.Error("market_mint skipped: NATS unreachable", "err", err)
		return noop
	}
	js, err := client.JetStream()
	if err != nil {
		client.Close()
		_ = publicDB.Close()
		slog.Error("market_mint skipped: JetStream unavailable", "err", err)
		return noop
	}
	if err := ensureStreamAddOnly(js, mint.StreamConfig()); err != nil {
		client.Close()
		_ = publicDB.Close()
		slog.Error("market_mint skipped: MARKETPLACE stream ensure failed", "err", err)
		return noop
	}

	// Relay goroutine — real. The pre-publish half of Save → outbox →
	// relay is venue-proven; it never touches Stripe, never writes
	// market_template, never mints.
	r, err := mint.NewRelay(publicDB, js, mint.OutboxRelayBatchSize)
	if err != nil {
		client.Close()
		_ = publicDB.Close()
		slog.Error("market_mint skipped: relay build failed", "err", err)
		return noop
	}
	slog.Info("market_mint relay starting",
		"stream", mint.StreamName, "interval", mint.OutboxRelayPollInterval, "batch", mint.OutboxRelayBatchSize)
	go func() {
		if err := r.Run(ctx, mint.OutboxRelayPollInterval); err != nil {
			slog.Error("market_mint relay stopped", "err", err)
		}
	}()

	// Consumer goroutine — FAILS CLOSED until the market custody seam
	// lands (file header). A half-wired consumer dead-letters every
	// legitimate Save into a D13(b) marker; the owed wiring ruling is
	// TKT-316n forks (10)/(11) — security owns it at the wiring dispatch.
	slog.Error("market_mint_consumer NOT STARTED: gate " + mintPipelineGateEnv + " is truthy but the market custody seam is not built in-tree " +
		"(wrapped kek/market/v{n} lookup + wrap ceremony; TKT-316n forks (10)/(11) — owed by the custody lane + security ruling). " +
		"Build the Market factory and this gate starts the consumer; no Save is minted until then.")

	return func() {
		client.Close()
		_ = publicDB.Close()
	}
}
