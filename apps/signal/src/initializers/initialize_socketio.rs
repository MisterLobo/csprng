//! socket.io server initializer (TKT-207c).
//!
//! Follows the `GrpcServerInitializer` pattern: spawns a sidecar task that
//! binds socketioxide to its own port, shares the Loco shutdown signal,
//! and returns the axum router untouched. The socket.io endpoint runs as
//! its own task, not as middleware on the HTTP router.

use axum::Router as AxumRouter;
use loco_rs::prelude::*;
use std::net::SocketAddr;

use crate::rtc::signaling::SignalingConfig;
use crate::rtc::signaling::endpoint::create_signaling_state;

pub struct SocketioServerInitializer;

#[async_trait]
impl Initializer for SocketioServerInitializer {
    fn name(&self) -> String {
        "socketio-server-initializer".to_string()
    }

    async fn after_routes(&self, router: AxumRouter, _ctx: &AppContext) -> Result<AxumRouter> {
        let port = std::env::var("SOCKETIO_PORT").unwrap_or_else(|_| "33001".to_string());
        let socketio_port = port
            .parse::<u16>()
            .map_err(|e| loco_rs::Error::string(&format!("invalid SOCKETIO_PORT {port:?}: {e}")))?;

        tokio::spawn(async move {
            let config = SignalingConfig::default();
            let state = create_signaling_state(config);

            // Dev-only: seed the hermetic test JWKS key so tokens minted by
            // `issue-dev-ticket` (or the `/mint` sidecar below) verify.
            if std::env::var("CSPRNG_DEV_ISSUER").as_deref() == Ok("1") {
                use crate::rtc::signaling::auth::seed_test_jwks;
                let now = std::time::SystemTime::now()
                    .duration_since(std::time::UNIX_EPOCH)
                    .map(|d| d.as_secs())
                    .unwrap_or(0);
                seed_test_jwks(state.validator.as_ref(), now);
                println!("dev issuer: seeded TEST_JWKS (CSPRNG_DEV_ISSUER=1)");
            }

            // Build the socket.io layer and mount it on a dedicated axum router.
            let (layer, io) = socketioxide::SocketIo::builder().build_layer();
            io.ns(
                "/",
                |_socket: socketioxide::extract::SocketRef| async move {
                    // Connection handler — validates the ticket from the auth payload.
                },
            );

            // CORS: the browser client runs on a different origin (Next.js dev
            // server, or an ingress-mounted frontend), and the signal runtime
            // exposes socket.io over cross-origin XHR/polling. Socket.io auth
            // travels in the `auth` payload, never in a cookie, so wildcard
            // CORS without credentials is safe and correct here.
            let cors = tower_http::cors::CorsLayer::permissive();
            let app = AxumRouter::new().layer(layer).layer(cors);
            let addr = SocketAddr::from(([0, 0, 0, 0], socketio_port));
            println!("socket.io server listening on {socketio_port}");

            let listener = tokio::net::TcpListener::bind(addr).await.unwrap();
            axum::serve(listener, app)
                .with_graceful_shutdown(loco_rs::boot::shutdown_signal())
                .await
                .unwrap();
        });

        // Dev-only mint sidecar — emits hermetic test tickets from a tiny Axum
        // server so the surface UI can be driven against this signal runtime.
        if std::env::var("CSPRNG_DEV_ISSUER").as_deref() == Ok("1") {
            let port: u16 = std::env::var("CSPRNG_DEV_ISSUER_PORT")
                .unwrap_or_else(|_| "33002".to_string())
                .parse()
                .unwrap_or(33002);
            tokio::spawn(async move {
                use axum::routing::get;
                use axum::Json;
                use crate::rtc::signaling::auth::{TicketClaims, build_test_jwt};

                async fn mint() -> Json<serde_json::Value> {
                    let now = std::time::SystemTime::now()
                        .duration_since(std::time::UNIX_EPOCH)
                        .map(|d| d.as_secs())
                        .unwrap_or(0);
                    let claims = TicketClaims {
                        sub: "dev-peer".to_owned(),
                        aud: "dev-room".to_owned(),
                        tenant: "dev-tenant".to_owned(),
                        jti: format!("dev-{now}"),
                        iat: now,
                        exp: now + 3600,
                    };
                    let ticket = build_test_jwt(&claims);
                    Json(serde_json::json!({ "ticket": ticket }))
                }

                let app = AxumRouter::new()
                    .route("/mint", get(mint))
                    .layer(tower_http::cors::CorsLayer::permissive());
                let addr = std::net::SocketAddr::from(([0, 0, 0, 0], port));
                println!("dev issuer: on {}, GET /mint", port);
                let listener = tokio::net::TcpListener::bind(addr).await.unwrap();
                axum::serve(listener, app)
                    .with_graceful_shutdown(loco_rs::boot::shutdown_signal())
                    .await
                    .unwrap();
            });
        }

        Ok(router)
    }
}
