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
// What starts when the gate is truthy:
//   - the outbox relay goroutine: drains public.mint_outbox rows whose
//     pub_at IS NULL to the MARKETPLACE JetStream stream (SELECT … FOR
//     UPDATE SKIP LOCKED, bounded batch, publish with Nats-Msg-Id
//     market.mint:<snapshot_uuid>, pub_at set only after the PubAck —
//     in the same pg transaction that claimed the row). Poll cadence is
//     the pinned constant (mint.OutboxRelayPollInterval, 250 ms); no
//     env flag. The MARKETPLACE stream is created here add-if-missing
//     only — an existing stream is byte-untouched (ops owns it).
//   - the mint consumer goroutine — ONLY when the market custody seam
//     is configured (see marketMintWiring). The composition binding
//     (Stage C-3) is landed below: at message receipt, per invocation,
//     it builds a dedicated payments.MarketCataloguePort for the bound
//     tenant — TransitClient against the slug-derived `tenant/<slug>`
//     mount, kid `tenant/<tid>/kek/market/v{n}` derived by the port from
//     the opaque tenants.id and bound byte-exact as the Transit context
//     (AAD), unwrapper openbao.MarketTransitUnwrapper, one audit receipt
//     per unwrap (internal/audit — action tenant_unwrap_op) — and hands
//     it to HandleMint. The port materialises ONLY when the first
//     message arrives; never at process start.
//
// What fails closed when the gate is truthy:
//   - the mint consumer goroutine: it starts ONLY when an unwrapping
//     pathway is configured. The wrapped restricted key's at-rest carrier
//     (tenant/<slug> kek/market ciphertext; wrap ceremony TKT-316r — an
//     unlanded draft at HEAD) does not exist in-tree, so the production
//     wiring passes a nil lookup by default. With the lookup absent — or
//     with OPENBAO_ADDR / OPENBAO_TOKEN unset, or the Transit client
//     refused at construction — the gate logs one loud ERROR naming the
//     missing atom(s) and starts NOTHING (the relay half still runs).
//     Silence is never an option; a half-wired consumer would dead-letter
//     every legitimate Save into a D13(b) marker for state that never
//     reached the wire.
//
// The unwrapping binding is one function, one gated composition site
// (marketMintWiring.port). Nothing outside this file wires the market
// mint; test stubs never ship in a production binary (the scripted
// transport / fake Transit knobs are same-package test seams with
// fail-closed production defaults).
import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/mint"
	"github.com/csprng/core/internal/openbao"
	"github.com/csprng/core/internal/payments"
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

	// Consumer goroutine — starts ONLY when the market custody seam is
	// configured; one loud ERROR naming the missing atom(s) and zero
	// registration otherwise. A half-wired consumer dead-letters every
	// legitimate Save into a D13(b) marker for state that never reached
	// the wire; fail-closed instead (the relay half above still runs).
	wiring := marketMintWiring{sqldb: sqldb, wrappedKeyLookup: newMarketWrappedKeyLookup(cfg.DatabaseURL)}
	if ok, loud := wiring.startDecision(); !ok {
		slog.Error("market_mint_consumer NOT STARTED: " + loud)
		return func() {
			client.Close()
			_ = publicDB.Close()
		}
	} else {
		slog.Info("market_mint consumer starting",
			"stream", mint.StreamName, "consumer", mint.ConsumerName)
		go func() {
			if err := mint.RunConsumer(ctx, js, wiring.newDeps(publicDB, cfg.DatabaseURL)); err != nil {
				slog.Error("market_mint consumer stopped", "err", err)
			}
		}()
	}

	return func() {
		client.Close()
		_ = publicDB.Close()
	}
}

// marketWrappedKeyLookup resolves one tenant's Transit-wrapped restricted
// market key (the opaque ciphertext plus the kek version {n}) for the
// `<slug>` mount's `<slug>-market-pub` RSA sibling (2026-11-18 OAEP
// ruling). Landed fact as of 2026-11-18: the RSA-arm OAEP sibling exists
// (internal/openbao/market_unwrap_rsa.go) and TKT-316y wires the
// production lookup below; the gate still fails closed without full env
// (OPENBAO_ADDR / OPENBAO_TOKEN and the DATABASE_URL-driven lookup). The
// venue wiring test injects a scripted lookup; test stubs never ship in a
// production binary (the zero wiring is fail-closed).
type marketWrappedKeyLookup func(ctx context.Context, binding mint.TenantBinding) (wrapped []byte, version uint32, err error)

// marketMintWiring carries the composition-site atoms for the market
// mint consumer (TKT-316n, Stage C-3). The zero value is fail-closed:
// no lookup ⇒ no consumer start, one loud ERROR row naming the atom.
// httpClient/stripeBaseURL/getenv are same-package test seams with
// production defaults (nil ⇒ default Stripe transport; nil getenv ⇒
// os.Getenv); they never loosen the fail-closed decision.
type marketMintWiring struct {
	sqldb            *sql.DB
	wrappedKeyLookup marketWrappedKeyLookup
	// auditSinkFor overrides the production platform-audit sink in tests.
	// nil ⇒ the house pipeline (PlatformAuditLogger on the platform
	// handle + platform Transit signing key) — repo-discoverable under
	// internal/audit.
	auditSinkFor  func(binding mint.TenantBinding) (payments.MarketUnwrapAuditSink, error)
	httpClient    *http.Client
	stripeBaseURL string
	getenv        func(string) string
}

func (w marketMintWiring) env(key string) string {
	if w.getenv != nil {
		return w.getenv(key)
	}
	return os.Getenv(key)
}

// missingUnwrapAtoms lists, loudly, every missing unwrapping-pathway atom.
// Called at the gate (consumer-start decision) and at message receipt
// (port build) — silence is never an option at either site.
func (w marketMintWiring) missingUnwrapAtoms() []string {
	var missing []string
	if w.wrappedKeyLookup == nil {
		missing = append(missing,
			"wrapped market-key lookup (tenant/<slug> kek/market ciphertext carrier — wired since TKT-316y)")
	}
	if strings.TrimSpace(w.env("OPENBAO_ADDR")) == "" {
		missing = append(missing, "OPENBAO_ADDR (Transit addr for the tenant/<slug> mount)")
	}
	if strings.TrimSpace(w.env("OPENBAO_TOKEN")) == "" {
		missing = append(missing, "OPENBAO_TOKEN (Transit auth for the tenant/<slug> mount)")
	}
	return missing
}

// configured reports whether an unwrapping pathway is wired at all.
func (w marketMintWiring) configured() bool {
	return len(w.missingUnwrapAtoms()) == 0
}

// startDecision is the consumer-start gate, pure and testable: env
// truthiness is checked by the caller (mintPipelineGateTruthy); this
// answers whether the custody seam is configured. The bool is the only
// thing that authorises RunConsumer; the string is the one-row loud pin.
func (w marketMintWiring) startDecision() (bool, string) {
	missing := w.missingUnwrapAtoms()
	if len(missing) > 0 {
		return false, fmt.Sprintf(
			"gate CSPRNG_MARKET_MINT_CONSUMER is truthy but the market custody seam is not wired: %s. "+
				"No Save is minted; the relay half runs. TKT-316n Stage C-3 — fail-closed.",
			strings.Join(missing, "; "))
	}
	// Construction-only probe: NewTransitClient performs no network I/O
	// (TLS material is validated locally); a refused build names its atom.
	if _, err := w.transitClient(); err != nil {
		return false, fmt.Sprintf(
			"gate CSPRNG_MARKET_MINT_CONSUMER is truthy but the unwrapping pathway refused to build: %v. "+
				"No Save is minted; the relay half runs. TKT-316n Stage C-3 — fail-closed.", err)
	}
	return true, ""
}

// transitClient builds the Transit client against the slug-derived mount
// family. It performs no dial; a build failure is a construction-time
// refusal naming its atom.
func (w marketMintWiring) transitClient() (*openbao.TransitClient, error) {
	cfg := openbao.TransitClientConfig{
		Addr:       strings.TrimSpace(w.env("OPENBAO_ADDR")),
		Token:      strings.TrimSpace(w.env("OPENBAO_TOKEN")),
		CACertPath: strings.TrimSpace(w.env("OPENBAO_CACERT")),
		Timeout:    10 * time.Second,
	}
	client, err := openbao.NewTransitClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("market mint: Transit client build failed (tenant/<slug> mount): %w", err)
	}
	return client, nil
}

// marketPort builds the per-message, per-invocation market artefact port
// for one bound tenant. It is called ONLY from inside HandleMint (step 8)
// — never at process start, never cached, never retained. The kid is
// derived by the port from the opaque tenants.id (tenant/<tid>/kek/market/v{n})
// and bound byte-exact as the Transit `context` (AAD); the mount rides the
// slug (tenant/<slug>). The fail-closed law holds at message receipt too:
// a port built without an unwrapping pathway is never constructed.
func (w marketMintWiring) marketPort(ctx context.Context, binding mint.TenantBinding) (mint.ArtefactPort, error) {
	missing := w.missingUnwrapAtoms()
	if len(missing) > 0 {
		return nil, fmt.Errorf("market mint: unwrapping pathway not configured: %s", strings.Join(missing, "; "))
	}
	wrapped, version, err := w.wrappedKeyLookup(ctx, binding)
	if err != nil {
		return nil, fmt.Errorf("market mint: wrapped market-key lookup failed for tenant %s: %w", binding.TenantID, err)
	}
	if len(wrapped) == 0 {
		return nil, fmt.Errorf("market mint: wrapped market-key lookup refused for tenant %s: empty ciphertext at tenant/%s/kek/market/v%d", binding.TenantID, binding.Slug, version)
	}
	if version < 1 {
		return nil, fmt.Errorf("market mint: wrapped market-key lookup refused for tenant %s: key version %d (<1)", binding.TenantID, version)
	}
	client, err := w.transitClient()
	if err != nil {
		return nil, err
	}
	mount := binding.Slug        // per-tenant TRK Transit mount (ADR-026 L2 discipline)
	key := mount + "-market-pub" // RSA sibling purpose KEK inside the mount (2026-11-18 OAEP ruling)
	unwrapper, err := openbao.NewMarketTransitRSAUnwrapper(client, mount, key)
	if err != nil {
		return nil, fmt.Errorf("market mint: market Transit unwrapper refused (mount %q, key %q): %w", mount, key, err)
	}
	sink, err := w.auditSink(binding)
	if err != nil {
		return nil, fmt.Errorf("market mint: audit receipt sink refused for tenant %s: %w", binding.TenantID, err)
	}
	port, err := payments.NewMarketCataloguePort(payments.MarketCatalogueConfig{
		AccountRef:       "market-mint",
		TenantID:         binding.TenantID,
		MarketKeyVersion: version,
		WrappedMarketKey: wrapped,
		PolicyVersion:    mint.PolicyVersion,
		Unwrap:           unwrapper,
		UnwrapAudit:      sink,
		BaseURL:          w.stripeBaseURL,
		HTTPClient:       w.httpClient,
	})
	if err != nil {
		return nil, fmt.Errorf("market mint: market catalogue port refused for tenant %s: %w", binding.TenantID, err)
	}
	return port, nil
}

// auditSink builds the production receipt sink for the unwrap call site.
// Production: the house pipeline — PlatformAuditLogger (public.platform_audit_log
// + transactional outbox) signed by the platform Transit key
// (transit/keys/platform-audit-signing), rendered as action tenant_unwrap_op
// by internal/audit.TenantUnwrapAuditSink. A receipt that cannot be built
// fails closed: the unwrap is refused before anything reaches Stripe.
func (w marketMintWiring) auditSink(binding mint.TenantBinding) (payments.MarketUnwrapAuditSink, error) {
	if w.auditSinkFor != nil {
		return w.auditSinkFor(binding)
	}
	if w.sqldb == nil {
		return nil, errors.New("platform database handle is nil")
	}
	transit, err := w.transitClient()
	if err != nil {
		return nil, err
	}
	logger, err := audit.NewPlatformAuditLogger(w.sqldb, transit)
	if err != nil {
		return nil, err
	}
	return audit.TenantUnwrapAuditSink{Logger: logger}, nil
}

// newDeps builds the per-message dependency set for RunConsumer. The
// Market factory is bound here and invoked inside HandleMint at step 8 —
// at message receipt, never at process start.
func (w marketMintWiring) newDeps(publicDB *bun.DB, dsn string) func(ctx context.Context, slug string) (mint.Deps, func(), error) {
	return func(ctx context.Context, slug string) (mint.Deps, func(), error) {
		return mint.Deps{
			Public:    mint.NewSQLPublicReader(publicDB),
			OpenStore: mint.NewPGMintStoreOpener(dsn),
			Market: func(ctx context.Context, binding mint.TenantBinding) (mint.ArtefactPort, error) {
				return w.marketPort(ctx, binding)
			},
		}, func() {}, nil
	}
}
