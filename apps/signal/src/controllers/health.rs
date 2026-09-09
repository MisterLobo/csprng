//! HTTP health controllers for the signal runtime (TKT-057).
//!
//! Contract (byte-identical to the pre-Loco router): `GET /healthz` → `ok`,
//! `GET /readyz` → `ok`, `GET /metrics` → Prometheus stub. Same paths, same
//! bodies, same 200 status.

use axum::routing::get;
use loco_rs::controller::Routes;

/// Route set mounted at `/` (no prefix) by [`crate::app::App::routes`].
/// Exposed as a free function so contract tests can assert on it without
/// booting a full [`loco_rs::app::AppContext`].
pub fn routes() -> Routes {
    Routes::new()
        .add("/healthz", get(healthz))
        .add("/readyz", get(readyz))
        .add("/metrics", get(metrics))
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

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn healthz_returns_ok() {
        assert_eq!(healthz().await, "ok");
    }

    #[tokio::test]
    async fn readyz_returns_ok() {
        assert_eq!(readyz().await, "ok");
    }

    #[tokio::test]
    async fn metrics_returns_prometheus_stub() {
        let body = metrics().await;
        assert!(body.contains("csprng_signal_requests_total"));
        assert!(body.contains("# TYPE csprng_signal_requests_total counter"));
    }

    #[test]
    fn routes_register_health_ready_metrics() {
        use loco_rs::controller::AppRoutes;
        let uris: Vec<String> = AppRoutes::empty()
            .add_route(routes())
            .collect()
            .iter()
            .map(ToString::to_string)
            .collect();
        let joined = uris.join("\n");
        assert!(joined.contains("/healthz"), "missing /healthz: {joined}");
        assert!(joined.contains("/readyz"), "missing /readyz: {joined}");
        assert!(joined.contains("/metrics"), "missing /metrics: {joined}");
    }

    /// End-to-end HTTP contract through the real Loco router
    /// (`AppRoutes::to_router::<App>` + default middleware stack + our
    /// `TraceLayer` from `after_routes`): same paths/status/bodies as the
    /// pre-Loco Axum router. Binds an ephemeral port; no `LOCO_ENV` or
    /// external services needed (`config/test.yaml` carries no infra).
    #[tokio::test]
    async fn http_contract_serves_200s_with_same_bodies() {
        use std::path::Path;

        use loco_rs::{
            app::{AppContext, Hooks},
            controller::AppRoutes,
            environment::Environment,
        };

        let environment = Environment::Test;
        let config = environment
            .load_from_folder(Path::new("config"))
            .expect("test config loads");
        let ctx = AppContext::builder(environment, config).build();

        let mut router = AppRoutes::empty()
            .add_route(routes())
            .to_router::<crate::app::App>(ctx.clone(), axum::Router::new())
            .expect("routes build");
        router = crate::app::App::after_routes(router, &ctx)
            .await
            .expect("after_routes layers apply");

        let listener = tokio::net::TcpListener::bind("127.0.0.1:0")
            .await
            .expect("ephemeral bind");
        let addr = listener.local_addr().expect("local addr");
        let server = tokio::spawn(async move {
            axum::serve(listener, router).await.expect("serve");
        });

        for (path, body_part) in [
            ("/healthz", "ok"),
            ("/readyz", "ok"),
            ("/metrics", "csprng_signal_requests_total"),
        ] {
            let res = reqwest::get(format!("http://{addr}{path}"))
                .await
                .expect("GET succeeds");
            assert_eq!(res.status(), 200, "status for {path}");
            let body = res.text().await.expect("body reads");
            assert!(
                body.contains(body_part),
                "body for {path} contains {body_part:?}: {body:?}"
            );
        }

        server.abort();
    }
}
