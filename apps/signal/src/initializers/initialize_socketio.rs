//! socket.io server initializer (TKT-207c).

use axum::Router as AxumRouter;
use axum::routing::get;
use loco_rs::prelude::*;
use std::net::SocketAddr;

async fn mint_dev_ticket(
    axum::extract::RawQuery(raw): axum::extract::RawQuery,
    axum::extract::State(state): axum::extract::State<
        crate::rtc::signaling::endpoint::SignalingState,
    >,
) -> impl axum::response::IntoResponse {
    use crate::rtc::signaling::auth::{
        build_dev_mint_claims, build_test_jwt, new_dev_mint_jti, parse_room_param, seed_test_jwks,
    };
    use axum::{Json, response::IntoResponse};
    let dev_flag = std::env::var("CSPRNG_DEV_ISSUER").ok();
    eprintln!("[/mint] hit; CSPRNG_DEV_ISSUER={:?}", dev_flag);
    if dev_flag.as_deref() != Some("1") {
        eprintln!("[/mint] disabled: env flag not 1");
        return (
            axum::http::StatusCode::FORBIDDEN,
            "dev issuer disabled (set CSPRNG_DEV_ISSUER=1)",
        )
            .into_response();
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
    // jti (TKT-207i): a fresh v4 UUID per mint — never time-derived, so two
    // mints in the same second cannot collide into a replay refusal. The
    // generator is the production `new_dev_mint_jti` seam, so the AC2 bar
    // exercises this exact site.
    let jti: String = new_dev_mint_jti();
    // Room binding (TKT-207i): aud honors `?room=<roomId>` — read from the
    // raw query string (axum 0.8 `RawQuery`, no crate precedent for
    // `axum::extract::Query`); no param (or an empty value) keeps today's
    // `dev-room`. The value is the raw form — a roomId is a plain ASCII
    // identifier on this dev surface; validation (length, ASCII, control
    // chars, path separators) happens in `build_dev_mint_claims`, which
    // resolves every non-conforming value back to `dev-room`. First
    // `room=` wins. The extraction is the production `parse_room_param`
    // seam, so the AC3 bar exercises this exact site.
    let room = parse_room_param(raw.as_deref());
    let claims = build_dev_mint_claims(room.as_deref(), now, &jti);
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
            // TKT-207r W2 production composition: with `SIGNAL_JETSTREAM_URL`
            // set, the lifecycle is backed by live JetStream KV; a connect
            // failure is fail-closed (refuse to serve with the volatile
            // in-memory mode — the dev mode must not be the prod mode).
            // Unset (default/empty): the hermetic in-memory-backed
            // JetStream composition above.
            let state = match std::env::var("SIGNAL_JETSTREAM_URL") {
                Ok(url) if !url.is_empty() => {
                    match crate::rtc::signaling::endpoint::create_signaling_state_jetstream(
                        crate::rtc::signaling::SignalingConfig::default(),
                        &url,
                    )
                    .await
                    {
                        Ok(state) => state,
                        Err(e) => {
                            eprintln!(
                                "signal jetstream connect failed ({e}); refusing to serve with in-memory lifecycle"
                            );
                            return;
                        }
                    }
                }
                _ => crate::rtc::signaling::endpoint::create_signaling_state(
                    crate::rtc::signaling::SignalingConfig::default(),
                ),
            };
            if std::env::var("CSPRNG_DEV_ISSUER").as_deref() == Ok("1") {
                use crate::rtc::signaling::auth::{re_stamp_test_jwks, seed_test_jwks};
                let now = std::time::SystemTime::now()
                    .duration_since(std::time::UNIX_EPOCH)
                    .map(|d| d.as_secs())
                    .unwrap_or(0);
                seed_test_jwks(state.validator.as_ref(), now);
                println!("dev issuer: seeded TEST_JWKS (CSPRNG_DEV_ISSUER=1)");

                // Periodic re-stamp (TKT-207i): re-anchor the seeded dev kid
                // every half of the validator's JWKS max-age so the
                // dev-gated seeded entry never lapses even when no mint
                // happens for > jwks_max_age_secs. Each tick delegates to
                // the deterministic `re_stamp_test_jwks` seam with the wall
                // clock; entries are refreshed, never exempted, and the
                // validator's fail-closed refusal is untouched. Dev gate
                // only — no task exists when `CSPRNG_DEV_ISSUER != 1`.
                let interval_secs = state.validator.jwks_max_age_secs() / 2;
                let task_validator = state.validator.clone();
                tokio::spawn(async move {
                    let mut ticker =
                        tokio::time::interval(std::time::Duration::from_secs(interval_secs));
                    loop {
                        ticker.tick().await;
                        let now = std::time::SystemTime::now()
                            .duration_since(std::time::UNIX_EPOCH)
                            .map(|d| d.as_secs())
                            .unwrap_or(0);
                        re_stamp_test_jwks(task_validator.as_ref(), now);
                    }
                });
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
