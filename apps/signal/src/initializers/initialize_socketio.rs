//! socket.io server initializer (TKT-207c).

use axum::Router as AxumRouter;
use axum::routing::get;
use loco_rs::prelude::*;
use std::net::SocketAddr;

/// Wave-1 join-ticket kid (TKT-207u, ADR-022b D2).
pub const JOIN_TICKET_KID: &str = "join-ticket-phase1-hs256";

/// Dev-issuer gate, exact semantics (TKT-207u F7): the flag counts as
/// set ONLY when `CSPRNG_DEV_ISSUER` equals exactly `"1"`.
#[must_use]
pub fn dev_issuer_enabled() -> bool {
    std::env::var("CSPRNG_DEV_ISSUER").as_deref() == Ok("1")
}

/// Read the wave-1 join-ticket key material from the environment.
/// No fallback value: unset or empty yields `None`.
#[must_use]
pub fn read_join_ticket_secret() -> Option<String> {
    match std::env::var("CSPRNG_JOIN_TICKET_SECRET") {
        Ok(v) if !v.is_empty() => Some(v),
        _ => None,
    }
}

/// Fail-closed unset posture (TKT-207u): a non-dev composition
/// (`dev_enabled == false`) with no key material present refuses
/// startup. With the dev flag exactly `=1` the dev posture is
/// unchanged — no refusal, regardless of key material.
#[must_use]
pub fn startup_refused(dev_enabled: bool, secret_present: bool) -> bool {
    !dev_enabled && !secret_present
}

/// Explicit code-level opt-in to silence the dev missing-material diagnostic
/// (TKT-410c R1). Deliberately `false`: there is no new `CSPRNG_*` env name,
/// and this seam has no effect outside the dev posture, where production
/// refusal is owned by [`startup_refused`] and stays unchanged. Flip in
/// source only for a deliberate local experiment.
pub const JOIN_TICKET_DEV_LOUD_OVERRIDE: bool = false;

/// Loud startup diagnostic for missing join-ticket key material in dev
/// (TKT-410c R1). Pure by construction: no env read, no clock read, no IO.
///
/// Returns the exact marker only for the dev posture with absent material
/// and no explicit override; every production posture and the deliberate
/// override return `None`. The real startup path calls this SAME function.
#[must_use]
pub fn join_ticket_startup_diagnostic(
    dev_enabled: bool,
    secret_present: bool,
    dev_loud_override: bool,
) -> Option<&'static str> {
    if dev_enabled && !secret_present && !dev_loud_override {
        Some("JOIN_TICKET_SECRET_MISSING: CSPRNG_JOIN_TICKET_SECRET is unset")
    } else {
        None
    }
}

/// Dev-route registration gate (TKT-207u): the dev mint route is
/// registered only when the dev flag is exactly `=1`.
#[must_use]
pub fn dev_route_registered(dev_enabled: bool) -> bool {
    dev_enabled
}

/// Seed the wave-1 join-ticket kid into the validator's kid-cache.
pub fn seed_join_ticket_kid(
    validator: &crate::rtc::signaling::auth::TicketValidator,
    material: &str,
    now: u64,
) {
    validator.cache_kid(JOIN_TICKET_KID, material, now);
}

/// Refresh cadence for the join-ticket kid (TKT-410c R2): ceiling of half the
/// validator's JWKS max-age, always at least one second so a zero config
/// cannot busy-loop. Single source of truth for both the decision seam and
/// the ticker period, so they cannot drift apart.
#[must_use]
fn join_ticket_refresh_interval(max_age_secs: u64) -> u64 {
    if max_age_secs == 0 {
        1
    } else {
        max_age_secs / 2 + max_age_secs % 2
    }
}

/// Bounded join-ticket kid refresh decision (TKT-410c R2). Pure and
/// dev-independent by construction: no dev-flag parameter, no env read, no
/// clock read, no IO. A clock that moved backwards never triggers a refresh.
#[must_use]
pub fn join_ticket_refresh_due(now: u64, last_stamp: u64, max_age_secs: u64) -> bool {
    let interval = join_ticket_refresh_interval(max_age_secs);
    now >= last_stamp && now - last_stamp >= interval
}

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
            // TKT-207ah: the boolean store selector is read FIRST, before
            // the ambient SIGNAL_JETSTREAM_URL selector below. One decision
            // drives BOTH the room lifecycle and the presence publisher; no
            // independent override, no second env name and no venue check.
            use crate::rtc::signaling::store_selector::{
                StoreTarget, USE_JETSTREAM_STORE_DEFAULT, finish_live_attempt, select_store_target,
            };
            let flag = std::env::var(USE_JETSTREAM_STORE_DEFAULT).ok();
            let url = std::env::var("SIGNAL_JETSTREAM_URL").ok();
            let effective_url = match select_store_target(flag.as_deref(), url.as_deref()) {
                StoreTarget::LiveJetStream => url,
                StoreTarget::InMemory => None,
                StoreTarget::RefuseInvalid => {
                    eprintln!(
                        "REFUSING TO SERVE: invalid {USE_JETSTREAM_STORE_DEFAULT}={flag:?}; expected exact lowercase true or false"
                    );
                    return;
                }
                StoreTarget::RefuseMissingUrl => {
                    eprintln!(
                        "REFUSING TO SERVE: {USE_JETSTREAM_STORE_DEFAULT}=true requires SIGNAL_JETSTREAM_URL; no URL carrier is set"
                    );
                    return;
                }
            };
            let state = match effective_url {
                Some(url) if !url.is_empty() => {
                    let config = crate::rtc::signaling::SignalingConfig::from_env();
                    let attempt =
                        crate::rtc::signaling::endpoint::create_signaling_state_jetstream(
                            config.clone(),
                            &url,
                        )
                        .await;
                    match finish_live_attempt(attempt, || {
                        crate::rtc::signaling::endpoint::create_signaling_state(config)
                    }) {
                        Ok(composed) => {
                            if let Some(warning) = composed.degradation_warning {
                                eprintln!("{warning}");
                            }
                            composed.state
                        }
                        Err(refusal) => {
                            eprintln!("REFUSING TO SERVE: {refusal}");
                            return;
                        }
                    }
                }
                _ => crate::rtc::signaling::endpoint::create_signaling_state(
                    crate::rtc::signaling::SignalingConfig::from_env(),
                ),
            };
            let dev_enabled = dev_issuer_enabled();
            let join_ticket_material = read_join_ticket_secret();
            // TKT-410c R1: the same pure diagnostic the hermetic suite drives
            // runs in the real startup path, so a dev process with missing
            // key material is loud on stderr instead of silently serving
            // with no seeded kid. Production refusal below is unchanged.
            if let Some(diagnostic) = join_ticket_startup_diagnostic(
                dev_enabled,
                join_ticket_material.is_some(),
                JOIN_TICKET_DEV_LOUD_OVERRIDE,
            ) {
                eprintln!("{diagnostic}");
            }
            if startup_refused(dev_enabled, join_ticket_material.is_some()) {
                eprintln!("refusing to serve: missing required join-ticket key material");
                std::process::exit(1);
            }
            if let Some(material) = join_ticket_material.as_deref() {
                let now = std::time::SystemTime::now()
                    .duration_since(std::time::UNIX_EPOCH)
                    .map(|d| d.as_secs())
                    .unwrap_or(0);
                seed_join_ticket_kid(state.validator.as_ref(), material, now);
            }
            if dev_enabled {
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

            // TKT-410c R2: re-anchor the join-ticket kid on a bounded interval
            // derived from the validator's JWKS max-age on EVERY startup,
            // outside the `if dev_enabled` block above. The dev-only TEST_JWKS
            // re-stamp is a separate surface and is not this refresh path.
            // Only the decision to seed is time-driven; an absent material
            // snapshot leaves the validator's fail-closed unknown-kid default
            // intact (no unsigned or in-memory fallback is introduced).
            let refresh_validator = state.validator.clone();
            let refresh_material = join_ticket_material.clone();
            let boot_now = std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_secs())
                .unwrap_or(0);
            let refresh_period = std::time::Duration::from_secs(join_ticket_refresh_interval(
                refresh_validator.jwks_max_age_secs(),
            ));
            tokio::spawn(async move {
                let Some(material) = refresh_material else {
                    return;
                };
                let mut last_stamp = boot_now;
                let mut ticker = tokio::time::interval(refresh_period);
                loop {
                    ticker.tick().await;
                    let now = std::time::SystemTime::now()
                        .duration_since(std::time::UNIX_EPOCH)
                        .map(|d| d.as_secs())
                        .unwrap_or(0);
                    if join_ticket_refresh_due(
                        now,
                        last_stamp,
                        refresh_validator.jwks_max_age_secs(),
                    ) {
                        seed_join_ticket_kid(refresh_validator.as_ref(), &material, now);
                        last_stamp = now;
                    }
                }
            });

            let timeout = std::time::Duration::from_secs(state.config.unauth_socket_deadline_secs);
            let (layer, io) = socketioxide::SocketIo::builder()
                .connect_timeout(timeout)
                .with_state(state.clone())
                .build_layer();
            crate::rtc::signaling::endpoint::attach_signal_handlers(io, state.clone());

            let cors = tower_http::cors::CorsLayer::permissive();
            let mut app = AxumRouter::new();
            if dev_route_registered(dev_enabled) {
                app = app.route("/mint", get(mint_dev_ticket));
            }
            let app = app.layer(layer).layer(cors).with_state(state);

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
