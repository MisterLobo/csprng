// Package signal is the Rust relation graph runtime.
// Handles search enrichment, opaque graph queries, and signal processing.
//
// Runtime path: Bun ORM query API on top of pgxpool (hybrid option (c), TKT-026).
// HTTP layer: Loco 1.1 (on Axum 0.8) via `App` (TKT-057).
// Health endpoints: /healthz, /readyz, /metrics (matching G runtime contract).
// Resilience: tower-resilience Layers (TKT-078; backoff/governor dropped).
// gRPC: Health check + Signal service on :50051 (matching G runtime contract),
// running as a sidecar task sharing Loco's Ctrl+C/SIGTERM shutdown signal.

// TKT-215: this binary is its own crate root, so `lib.rs`'s attribute does NOT
// reach it — without this line the *shipped* `signal-cli` artifact would be the
// one target left unenforced. See `src/lib.rs` for why this is `forbid` inside
// `cfg_attr(not(test))` rather than a bare `forbid`.
#![cfg_attr(not(test), forbid(unsafe_code))]

use std::env;

use dotenv::dotenv;
use loco_rs::cli;
use rustls::crypto::CryptoProvider;
use tracing::info;

use signal::app::App;

#[tokio::main]
async fn main() -> loco_rs::Result<()> {
    dotenv().ok();

    info!("Starting csprng-signal with cli::main::<App>().await");

    let log_filter = tracing_subscriber::EnvFilter::try_from_default_env()
        .or_else(|_| tracing_subscriber::EnvFilter::try_new("debug"))
        .unwrap();

    let is_json = env::var("LOG_FORMAT").as_deref() == Ok("json");

    if is_json {
        tracing_subscriber::fmt()
            .with_env_filter(log_filter)
            .with_target(true)
            .with_file(true)
            .with_line_number(true)
            .json()
            .init();
    }

    tracing::info!("tracing subscriber initialized (OTLP + console)");

    CryptoProvider::install_default(rustls::crypto::ring::default_provider()).unwrap();

    // Serve HTTP through Loco (blocks until shutdown).
    cli::main::<App>().await
}
