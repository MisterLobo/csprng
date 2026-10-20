//! socket.io server initializer (TKT-207c).

use axum::Router as AxumRouter;
use axum::routing::get;
use loco_rs::prelude::*;
use std::net::SocketAddr;

use crate::rtc::signaling::SignalingConfig;
use crate::rtc::signaling::endpoint::create_signaling_state;

async fn mint_dev_ticket(
    axum::extract::State(state): axum::extract::State<
        crate::rtc::signaling::endpoint::SignalingState,
    >,
) -> impl axum::response::IntoResponse {
    use axum::{response::IntoResponse, Json};
    use crate::rtc::signaling::auth::{TicketClaims, build_test_jwt, seed_test_jwks};
    let dev_flag = std::env::var("CSPRNG_DEV_ISSUER").ok();
    eprintln!("[/mint] hit; CSPRNG_DEV_ISSUER={:?}", dev_flag);
    if dev_flag.as_deref() != Some("1") {
        eprintln!("[/mint] disabled: env flag not 1");
        return (axum::http::StatusCode::FORBIDDEN,
                "dev issuer disabled (set CSPRNG_DEV_ISSUER=1)").into_response();
    }
    eprintln!("[/mint] issuing test ticket...");
    let now = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    // Re-seed the test JWKS on every mint (2026-10-20, user-directed Option
    // A): the seeded kid goes stale after `jwks_max_age_secs` (3600) because
    // the dev path has no JWKS refresh, which made every dev ticket refuse
    // with the generic `unauthorized` one hour after process boot. Re-seeding
    // resets the freshness window so the ticket minted and the validator
    // always agree within the same process. Dev issuer only — the validator's
    // fail-closed contract (stale kid refused) is untouched.
    seed_test_jwks(state.validator.as_ref(), now);
    let claims = TicketClaims {
        sub: "dev-peer".to_owned(),
        aud: "dev-room".to_owned(),
        tenant: "dev-tenant".to_owned(),
        jti: format!("dev-{now}"),
        iat: now,
        exp: now + 3600,
    };
    let ticket = build_test_jwt(&claims);
    Json(serde_json::json!({ "ticket": ticket })).into_response()
}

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
            // Signaling state (state contains Arc<TicketValidator> custom).
            let state = crate::rtc::signaling::endpoint::create_signaling_state(
                crate::rtc::signaling::SignalingConfig::default(),
            );
            if std::env::var("CSPRNG_DEV_ISSUER").as_deref() == Ok("1") {
                use crate::rtc::signaling::auth::seed_test_jwks;
                let now = std::time::SystemTime::now()
                    .duration_since(std::time::UNIX_EPOCH)
                    .map(|d| d.as_secs())
                    .unwrap_or(0);
                seed_test_jwks(state.validator.as_ref(), now);
                println!("dev issuer: seeded TEST_JWKS (CSPRNG_DEV_ISSUER=1)");
            }

            let timeout = std::time::Duration::from_secs(state.config.unauth_socket_deadline_secs);
            let (layer, io) = socketioxide::SocketIo::builder()
                .connect_timeout(timeout)
                .with_state(state.clone())
                .build_layer();
            crate::rtc::signaling::endpoint::attach_signal_handlers(io, state.clone());

            let cors = tower_http::cors::CorsLayer::permissive();
            let app = AxumRouter::new()
                .route("/mint", get(mint_dev_ticket))
                .layer(layer)
                .layer(cors)
                .with_state(state);

            let addr = SocketAddr::from(([0, 0, 0, 0], socketio_port));
            println!("socket.io server listening on {socketio_port}");

            let listener = tokio::net::TcpListener::bind(addr).await.unwrap();
            axum::serve(listener, app)
                .with_graceful_shutdown(loco_rs::boot::shutdown_signal())
                .await
                .unwrap();
        });

        Ok(router)
    }
}
