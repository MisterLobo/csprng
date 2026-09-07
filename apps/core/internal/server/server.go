// Package server provides the core HTTP+gRPC server for csprng/core.
package server

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/models"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	// Side-effect import: registers the "pg" database/sql driver.
	_ "github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/migrate"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.27.0"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health/grpc_health_v1"
)

var log *zap.Logger

// mustListen creates a TCP listener on the given address. It exits on failure.
func mustListen(addr string) net.Listener {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal("failed to listen", zap.String("addr", addr), zap.Error(err))
	}
	return lis
}

// ---------------------------------------------------------------------------
// OTEL tracer
// ---------------------------------------------------------------------------

// healthServer implements grpc_health_v1.HealthServer with a no-op Check.
type healthServer struct {
	grpc_health_v1.UnimplementedHealthServer
}

func (h *healthServer) Check(_ context.Context, _ *grpc_health_v1.HealthCheckRequest) (*grpc_health_v1.HealthCheckResponse, error) {
	return &grpc_health_v1.HealthCheckResponse{
		Status: grpc_health_v1.HealthCheckResponse_SERVING,
	}, nil
}

func initTracer(ctx context.Context, cfg *config.Config) (*sdktrace.TracerProvider, error) {
	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(cfg.OtelEndpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("create OTEL exporter: %w", err)
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("csprng-core"),
			semconv.ServiceVersion("0.1.0"),
		)),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	return tp, nil
}

// ---------------------------------------------------------------------------
// Server entry point
// ---------------------------------------------------------------------------

// Run starts the HTTP+gRPC server.
// The provided context is used for cancellation and tracer shutdown.
func Run(ctx context.Context) {
	var err error
	cfg := config.LoadConfig()

	if os.Getenv("DEBUG") == "1" {
		log, err = zap.NewDevelopment()
	} else {
		log, err = zap.NewProduction()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create logger: %v\n", err)
		os.Exit(1)
	}
	defer log.Sync()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	tp, err := initTracer(ctx, cfg)
	if err != nil {
		log.Warn("OTEL tracer init failed, continuing without tracing", zap.Error(err))
	} else {
		defer func() { _ = tp.Shutdown(ctx) }()
	}

	// Dev-only AutoMigrate. Wired behind CSPRNG_AUTO_MIGRATE because
	// the migration runner mutates schema directly without producing
	// versioned SQL files; per docs/architecture/table-schemas.md and
	// the migrate CLI's role, production deploys apply migrations via
	// `core migrate up` and must never reach this path. The gate is
	// intentionally off-by-default; developers must opt in by setting
	// the env var, and CI / staging / production environments must
	// leave it unset.
	if os.Getenv("CSPRNG_AUTO_MIGRATE") == "1" {
		if err := runDevAutoMigrate(ctx, cfg.DatabaseURL); err != nil {
			log.Warn("dev AutoMigrate failed; continuing without schema sync",
				zap.Error(err))
		} else {
			log.Info("dev AutoMigrate complete (public schema)")
		}
	}

	app := fiber.New(fiber.Config{
		AppName:      "csprng/core",
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	})

	app.Get("/healthz", handleLiveness)
	app.Get("/readyz", handleReadiness(cfg))
	app.Get("/metrics", handleMetrics)

	fiberHandler := adaptor.FiberApp(app)
	otelHandler := otelhttp.NewMiddleware("csprng-core")(fiberHandler)

	addr := fmt.Sprintf(":%s", cfg.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      otelHandler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// gRPC server with OTEL instrumentation.
	grpcAddr := fmt.Sprintf(":%s", cfg.GRPCPort)
	grpcServer := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler(
			otelgrpc.WithTracerProvider(otel.GetTracerProvider()),
		)),
	)
	grpc_health_v1.RegisterHealthServer(grpcServer, &healthServer{})

	go func() {
		log.Info("gRPC server starting", zap.String("addr", grpcAddr))
		if err := grpcServer.Serve(mustListen(grpcAddr)); err != nil {
			log.Error("gRPC server error", zap.Error(err))
			cancel()
		}
	}()

	go func() {
		log.Info("HTTP server starting", zap.String("addr", addr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server error", zap.Error(err))
			cancel()
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)
	select {
	case <-quit:
	case <-ctx.Done():
	}

	log.Info("shutting down servers...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	grpcServer.GracefulStop()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("HTTP server forced shutdown", zap.Error(err))
	}
	log.Info("servers stopped")
}

// runDevAutoMigrate applies the public-schema models to the connected
// database via Bun's AutoMigrator. It is invoked only when the env gate
// CSPRNG_AUTO_MIGRATE=1 is set; see Run() for the gate's rationale.
//
// The function opens a fresh *bun.DB on each call rather than reusing
// the readiness probe connection, so a transient DB outage during the
// dev hot-reload does not cascade into the long-running server. Errors
// are returned wrapped so the caller can log with full context.
//
// Tenant-scoped models are intentionally excluded: the per-tenant shape
// lives in tenant_template (via migrations) and is materialised per
// tenant by models.EnsureTenantSchema, not by an O(tenants) AutoMigrate
// cycle on every server start.
func runDevAutoMigrate(ctx context.Context, databaseURL string) error {
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is not set")
	}
	sqldb, err := sql.Open("pg", databaseURL)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer sqldb.Close()

	if err := sqldb.PingContext(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}

	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	am, err := migrate.NewAutoMigrator(db,
		migrate.WithSchemaName("public"),
		migrate.WithModel(models.PublicModels()...),
	)
	if err != nil {
		return fmt.Errorf("init auto-migrator: %w", err)
	}
	if _, err := am.Migrate(ctx); err != nil {
		return fmt.Errorf("apply auto-migrate: %w", err)
	}
	return nil
}
