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
use std::sync::Arc;

use dotenv::dotenv;
use loco_rs::cli;
use rustls::crypto::CryptoProvider;
use tracing::info;
use tracing_subscriber::fmt::writer::{BoxMakeWriter, MakeWriterExt};

use signal::app::App;
use signal::rtc::signaling::debug_cause::{
    debug_fatal_reason, debug_filter_directive, install_startup_debug_enabled, signal_debug_enabled,
};

#[tokio::main]
async fn main() -> loco_rs::Result<()> {
    dotenv().ok();

    // TKT-412: the only reads of the diagnostic switch live at this
    // composition root, never under `apps/signal/src/rtc/**`.
    let debug_flag = env::var("DEBUG").as_deref() == Ok("1");
    let debug_enabled = signal_debug_enabled(debug_flag);
    let is_production = env::var("LOCO_ENV").as_deref() == Ok("production");

    // Fail closed before any subscriber, listener, relay or consumer starts:
    // a refused boot cannot leave a partially started service behind.
    if let Some(reason) = debug_fatal_reason(debug_enabled, is_production) {
        eprintln!("{reason}");
        std::process::exit(1);
    }
    install_startup_debug_enabled(debug_enabled);

    let filter = debug_filter_directive(debug_enabled, env::var("RUST_LOG").ok().as_deref());
    let log_filter = tracing_subscriber::EnvFilter::try_new(&filter).unwrap();

    let is_json = env::var("LOG_FORMAT").as_deref() == Ok("json");

    // TKT-412 R22: with DEBUG=1 in a non-production venue, tee the SAME
    // formatted events to a dev-only file. The file is opened ONCE here at
    // the composition root (append-or-create, no rotation/truncation policy
    // in code); `tmp/` is already gitignored (root .gitignore:5). DEBUG=0
    // opens nothing, and the production FATAL gate above has already exited
    // before this point.
    let debug_file: Option<Arc<std::fs::File>> = if debug_enabled {
        std::fs::create_dir_all("tmp").expect("DEBUG=1: cannot create tmp/");
        Some(Arc::new(
            std::fs::OpenOptions::new()
                .create(true)
                .append(true)
                .open("tmp/signal-debug.log")
                .expect("DEBUG=1: cannot open tmp/signal-debug.log"),
        ))
    } else {
        None
    };
    // Type-erased so both subscriber arms below use the same fanout shape:
    // stdout always, plus the one open file when DEBUG=1. `.and()` is the
    // `MakeWriterExt` composition from the already-pinned tracing-subscriber.
    let make_writer = || match debug_file.as_ref() {
        Some(file) => BoxMakeWriter::new(std::io::stdout.and(Arc::clone(file))),
        None => BoxMakeWriter::new(std::io::stdout),
    };

    // One subscriber configuration, installed in BOTH modes. `LOG_FORMAT`
    // changes the format only; console mode must still get a subscriber.
    if is_json {
        tracing_subscriber::fmt()
            .with_env_filter(log_filter)
            .with_writer(make_writer())
            .with_target(true)
            .with_file(true)
            .with_line_number(true)
            .json()
            .init();
    } else {
        tracing_subscriber::fmt()
            .with_env_filter(log_filter)
            .with_writer(make_writer())
            .with_target(true)
            .with_file(true)
            .with_line_number(true)
            .init();
    }

    let mode = match is_json {
        true => "json",
        false => "console",
    };
    info!("Starting csprng-signal with cli::main::<App>().await");
    tracing::info!("tracing subscriber initialized ({mode} mode)");

    CryptoProvider::install_default(rustls::crypto::ring::default_provider()).unwrap();

    // Serve HTTP through Loco (blocks until shutdown).
    cli::main::<App>().await
}
