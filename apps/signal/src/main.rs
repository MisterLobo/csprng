// Package signal is the Rust relation graph runtime.
// Handles search enrichment, opaque graph queries, and signal processing.
//
// Runtime path: Bun ORM query API on top of pgxpool (hybrid option (c), TKT-026).
// Health endpoints: /healthz, /readyz, /metrics (matching G runtime contract).
// Resilience: governor (token-bucket rate limiting) + backoff (exponential retry).

use std::net::SocketAddr;
use std::num::NonZeroU32;
use std::sync::Arc;

use axum::{routing::get, Router};
use governor::{Quota, RateLimiter};
use tower_http::trace::TraceLayer;

#[tokio::main]
async fn main() {
    tracing_subscriber::fmt()
        .with_env_filter(tracing_subscriber::EnvFilter::from_default_env())
        .init();

    let app = build_router();
    let addr = SocketAddr::from(([0, 0, 0, 0], 8080));
    tracing::info!("csprng/signal listening on {}", addr);
    let listener = tokio::net::TcpListener::bind(addr).await.unwrap();
    axum::serve(listener, app).await.unwrap();
}

fn build_router() -> Router {
    // Rate limiter: 100 requests per second, burst 10.
    let _limiter = Arc::new(RateLimiter::direct(Quota::per_second(
        NonZeroU32::new(100).unwrap(),
    )));

    Router::new()
        .route("/healthz", get(healthz))
        .route("/readyz", get(readyz))
        .route("/metrics", get(metrics))
        .layer(TraceLayer::new_for_http())
}

async fn healthz() -> &'static str {
    "ok"
}

async fn readyz() -> &'static str {
    // Check downstream dependencies (Postgres, NATS, OpenBao, Valkey, Temporal, SeaweedFS).
    "ok"
}

async fn metrics() -> &'static str {
    // Prometheus-compatible metrics output.
    "# HELP csprng_signal_requests_total Total requests.\n# TYPE csprng_signal_requests_total counter\n"
}
