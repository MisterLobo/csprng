// Package signal is the Rust relation graph runtime.
// Handles search enrichment, opaque graph queries, and signal processing.
//
// Runtime path: Bun ORM query API on top of pgxpool (hybrid option (c), TKT-026).
// HTTP layer: Loco 1.1 (on Axum 0.8) via `App` (TKT-057).
// Health endpoints: /healthz, /readyz, /metrics (matching G runtime contract).
// Resilience: governor (token-bucket rate limiting) + backoff (exponential retry).
// gRPC: Health check + Signal service on :50051 (matching G runtime contract),
// running as a sidecar task sharing Loco's Ctrl+C/SIGTERM shutdown signal.

use std::net::SocketAddr;

use loco_rs::{
    app::Hooks,
    boot::{self, StartMode},
    environment::{self, Environment},
};
use tracing::info;

mod app;
mod auth;
mod controllers;
mod grpc;
mod token;

use app::App;
use auth::service::OpaqueAuthService;
use grpc::{build_grpc_services, build_opaque_service};
use grpc::signal::opaque_auth_service_server::OpaqueAuthServiceServer;
use tonic_reflection::server::Builder as ReflectionBuilder;

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    // Logging stack is unchanged from the pre-Loco layout; `App::init_logger`
    // tells Loco not to install its own global subscriber on top of this one.
    tracing_subscriber::fmt()
        .with_env_filter(tracing_subscriber::EnvFilter::from_default_env())
        .init();

    // Loco environment + settings (`config/*.yaml`, `LOCO_ENV`/`RAILS_ENV`/
    // `NODE_ENV`, default `development`). HTTP port/binding come from
    // `server.port`/`server.binding`, which the yaml sources from
    // `PORT`/`BINDING` (defaults 8080/0.0.0.0).
    let environment: Environment = environment::resolve_from_env().into();
    let config = App::load_config(&environment).await?;

    // gRPC server address (from env or default 50051) — unchanged contract.
    let grpc_port = std::env::var("GRPC_PORT")
        .unwrap_or_else(|_| "50051".to_string())
        .parse::<u16>()?;
    let grpc_addr = SocketAddr::from(([0, 0, 0, 0], grpc_port));

    // Boot the Loco app (runs `before_run`, builds routes via `App::routes`).
    let boot_result = App::boot(StartMode::ServerOnly, &environment, config).await?;
    let serve_params = boot::ServeParams {
        port: boot_result.app_context.config.server.port,
        binding: boot_result.app_context.config.server.binding.clone(),
    };

    // Build gRPC services with health reporter (unchanged behavior).
    let (health_reporter, health_service, signal_service) = build_grpc_services();
    // OPAQUE PAKE handlers (TKT-070 Phase 2): thin RPC boundary over the
    // existing auth::opaque + token logic; mesh-internal, Gateway-dialed.
    let opaque_service = build_opaque_service();

    // Set initial health status for services
    health_reporter.set_serving::<grpc::health::health_server::HealthServer<tonic_health::server::HealthService>>().await;
    health_reporter.set_serving::<grpc::signal::signal_server::SignalServer<grpc::SignalService>>().await;
    health_reporter.set_serving::<OpaqueAuthServiceServer<OpaqueAuthService>>().await;

    // Build reflection service for gRPC service discovery (dev only).
    // descriptor.bin is emitted by build.rs into Cargo OUT_DIR (TKT-058).
    let descriptor_set = include_bytes!(concat!(env!("OUT_DIR"), "/descriptor.bin"));
    let reflection_service = ReflectionBuilder::configure()
        .register_encoded_file_descriptor_set(descriptor_set)
        .register_encoded_file_descriptor_set(tonic_reflection::pb::v1::FILE_DESCRIPTOR_SET)
        .build_v1()
        .expect("Failed to build reflection service");

    // Spawn the gRPC sidecar. It awaits Loco's shutdown signal (Ctrl+C +
    // SIGTERM) directly, so no relay channel is needed; `main` joins this
    // handle after the HTTP server stops instead of the old sleep+abort hack.
    let grpc_handle = tokio::spawn(async move {
        info!("gRPC server starting on {}", grpc_addr);
        tonic::transport::Server::builder()
            .add_service(health_service)
            .add_service(signal_service)
            .add_service(opaque_service)
            .add_service(reflection_service)
            .serve_with_shutdown(grpc_addr, boot::shutdown_signal())
            .await?;
        Ok::<(), tonic::transport::Error>(())
    });

    // Serve HTTP through Loco (blocks until Ctrl+C/SIGTERM, then shuts down
    // gracefully and runs `on_shutdown`).
    if let Err(err) = boot::start::<App>(boot_result, serve_params, false).await {
        grpc_handle.abort();
        return Err(err.into());
    }

    // HTTP is down; wait for the gRPC sidecar's graceful shutdown so
    // in-flight RPCs are not cut by process exit.
    grpc_handle.await??;

    info!("Servers stopped");
    Ok(())
}
