package server

// ProviderActivated wiring (TKT-331q): the JetStream relay + consumer
// goroutines for provider.activated, started from RunWithDeps beside the
// HTTP/gRPC servers — no separate Deployment, no new binary, no new
// image. The consumer runs the landed providersync.SyncProvider per
// message over durable consumer provider-activated-core; the relay
// publishes committed provider_activation_outbox rows to the PROVIDER
// stream and marks them processed only after the PubAck.
//
// Boot posture (house criterion D, two running modes): the hermetic
// mode is the providersync package suite (fake NATS seam, fake
// SyncProvider deps — no infra, `go test ./...` passes with no DSN and
// no NATS). The production mode dials cfg.NATSURL and opens tenant
// handles from cfg.DatabaseURL. A missing/unreachable NATS at boot is
// warn-and-continue (the DB-open convention in RunWithDeps): the
// server still boots, the goroutines are absent, and the absence is
// logged — never a silent in-memory fallback. The outbox rows remain
// unprocessed until the relay runs, so nothing is lost, only delayed.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/config"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/providersync"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
)

// providerActivatedConsumer mirrors providersync.ConsumerName: the
// durable consumer the goroutine below subscribes as.
const providerActivatedConsumer = "provider-activated-core"

// providerActivatedRelayInterval is the relay pass cadence (the retired
// poller's PROVIDER_SYNC_POLL_INTERVAL successor, env-overridable).
const defaultProviderActivatedRelayInterval = 30 * time.Second

// providerActivatedNATSOptions mirrors cmd/audit-relay's dev-CA trust:
// NATS_TLS_CA when set, else the dev CA when present.
func providerActivatedNATSOptions() []nats.Option {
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

// startProviderActivated ensures the PROVIDER stream and starts the relay
// + consumer goroutines. embeddingClient is the server's already-built
// G→P embedding client (newEmbeddingServiceClient), reused as the
// consumer's generation seam — never re-dialed; nil means the embedding
// leg skips-and-logs (SyncProvider semantics). It returns a stop func
// closing the NATS connection; nil database handle or unreachable NATS
// logs a warning and returns a no-op stop (warn-and-continue, never a
// boot failure).
func startProviderActivated(ctx context.Context, cfg *config.Config, publicDB *bun.DB, embeddingClient searchv1.EmbeddingServiceClient) func() {
	noop := func() {}
	if publicDB == nil {
		log.Warn("server: provider.activated relay/consumer skipped (no database handle)")
		return noop
	}
	if cfg == nil || strings.TrimSpace(cfg.NATSURL) == "" {
		log.Warn("server: provider.activated relay/consumer skipped (no NATS URL configured)")
		return noop
	}

	client, err := relay.NewNATSClient(cfg.NATSURL, providerActivatedNATSOptions()...)
	if err != nil {
		log.Warn("server: provider.activated relay/consumer skipped (NATS unreachable)", zap.Error(err))
		return noop
	}
	js, err := client.JetStream()
	if err != nil {
		log.Warn("server: provider.activated relay/consumer skipped (JetStream unavailable)", zap.Error(err))
		client.Close()
		return noop
	}
	if err := relay.EnsureStream(js, providersync.StreamConfig()); err != nil {
		log.Warn("server: provider.activated stream ensure failed", zap.Error(err))
		client.Close()
		return noop
	}

	opener := func(tenantID string) (*bun.DB, error) {
		return models.NewTenantDB(cfg.DatabaseURL, tenantID)
	}
	// Persist adapter onto the TKT-106n seam (PersistEmbeddings),
	// mirroring the retired cmd/provider-sync. The opener here is
	// slug-keyed (the TKT-331g tenant_id semantics), matching the
	// outbox row's tenant_id.
	retrieval := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	persist := func(ctx context.Context, tenantID string, items []providersync.EmbeddingItem) (int, int, error) {
		serverItems := make([]EmbeddingItem, 0, len(items))
		for _, it := range items {
			serverItems = append(serverItems, EmbeddingItem{
				ProviderID:   it.ProviderID,
				Vector:       it.Vector,
				ModelVersion: it.ModelVersion,
			})
		}
		return retrieval.PersistEmbeddings(ctx, tenantID, serverItems)
	}
	// Generation goes via the existing embedding gRPC seam (the same
	// client the composed search uses). Embedding generation itself is
	// owned by the P/AI runtime; Core only calls the seam. A nil client
	// leaves the generator nil, so the embedding leg skips-and-logs.
	var generator providersync.EmbeddingGenerator
	if embeddingClient != nil {
		generator = &providersync.GRPCEmbeddingGenerator{Client: embeddingClient}
	} else {
		log.Warn("server: no embedding client — provider.activated embedding leg will skip")
	}

	newDeps := func(ctx context.Context, tenantID string) (providersync.Deps, func(), error) {
		tdb, err := opener(tenantID)
		if err != nil {
			return providersync.Deps{}, nil, fmt.Errorf("open tenant db %q: %w", tenantID, err)
		}
		cleanup := func() { _ = tdb.Close() }
		return providersync.Deps{
			TenantID:     tenantID,
			Providers:    providersync.BunProviderStore{DB: tdb},
			Generator:    generator,
			Persist:      persist,
			Graph:        providersync.BunGraph{DB: tdb},
			AgeChecker:   providersync.BunAgeChecker{DB: tdb},
			GraphPrepare: providersync.BunGraphPrepare{DB: tdb},
			Outbox:       providersync.BunOutboxStore{DB: tdb},
		}, cleanup, nil
	}

	interval := defaultProviderActivatedRelayInterval
	if v := strings.TrimSpace(config.GetEnv("PROVIDER_ACTIVATED_POLL_INTERVAL", "")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			interval = d
		}
	}

	log.Info("server: provider.activated relay+consumer starting",
		zap.String("consumer", providerActivatedConsumer),
		zap.String("stream", providersync.StreamName))
	go providersync.RunRelay(ctx, client,
		func(ctx context.Context) ([]string, error) {
			return providersync.DiscoverTenantSlugs(ctx, publicDB)
		},
		func(tenantID string) (providersync.OutboxStore, func(), error) {
			tdb, err := opener(tenantID)
			if err != nil {
				return nil, nil, err
			}
			return providersync.BunOutboxStore{DB: tdb}, func() { _ = tdb.Close() }, nil
		},
		interval, 100)
	go func() {
		if err := providersync.RunConsumer(ctx, js, newDeps); err != nil {
			log.Warn("server: provider.activated consumer stopped", zap.Error(err))
		}
	}()

	return func() { client.Close() }
}
