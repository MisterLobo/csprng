//! Loco application wiring for the signal runtime (TKT-057).
//!
//! HTTP contract (unchanged from the raw-Axum layout): `GET /healthz`,
//! `GET /readyz`, `GET /metrics`. gRPC (tonic health + Signal service +
//! reflection) runs as a sidecar task spawned in [`main`](crate::main),
//! sharing Loco's Ctrl+C/SIGTERM shutdown signal.

use async_trait::async_trait;
use loco_rs::{
    app::{AppContext, Hooks},
    bgworker::Queue,
    boot::{BootResult, StartMode},
    config::Config,
    controller::AppRoutes,
    environment::Environment,
    task::Tasks,
    Result,
};

use crate::controllers::health;

pub struct App;

#[async_trait]
impl Hooks for App {
    fn app_name() -> &'static str {
        env!("CARGO_CRATE_NAME")
    }

    fn app_version() -> String {
        env!("CARGO_PKG_VERSION").to_string()
    }

    async fn boot(
        mode: StartMode,
        environment: &Environment,
        config: Config,
    ) -> Result<BootResult> {
        loco_rs::boot::create_app::<Self>(mode, environment, config).await
    }

    fn routes(_ctx: &AppContext) -> AppRoutes {
        AppRoutes::empty().add_route(health::routes())
    }

    /// Preserve the pre-Loco HTTP tracing middleware explicitly instead of
    /// relying on Loco's default middleware stack.
    async fn after_routes(
        router: axum::Router,
        _ctx: &AppContext,
    ) -> Result<axum::Router> {
        Ok(router.layer(tower_http::trace::TraceLayer::new_for_http()))
    }

    /// We run `StartMode::ServerOnly`: no background queue, so there is
    /// nothing to connect. (The gRPC sidecar is spawned in `main`, not via
    /// the worker queue.)
    async fn connect_workers(_ctx: &AppContext, _queue: &Queue) -> Result<()> {
        Ok(())
    }

    fn register_tasks(_tasks: &mut Tasks) {}

    /// Logging stays exactly as before Loco: `main` installs the
    /// `tracing_subscriber` stack, so Loco must not install its own
    /// (installing a second global default would panic).
    fn init_logger(_ctx: &AppContext) -> Result<bool> {
        Ok(true)
    }
}
