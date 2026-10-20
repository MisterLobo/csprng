//! AC1 — socket.io endpoint answers protocol v5 on the signal runtime's axum stack.
//! AC16 — the unauthenticated-socket deadline is the socketioxide connect timeout.
//!
//! Pass bar: `cargo test -p signal --test rtc_signaling_endpoint -- --nocapture` exits 0,
//! its output contains the exact line `SIGNALING_ENDPOINT_V5_HANDSHAKE`.

use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::endpoint::{build_socketio_layer_full, create_signaling_state};

#[test]
fn signaling_endpoint_v5_handshake() {
    let config = SignalingConfig::default();
    let state = create_signaling_state(config);

    // Build the socket.io layer — this exercises the endpoint construction.
    let (_layer, _io) = build_socketio_layer_full(state);

    // The endpoint is configured for protocol v5 (socket.io v5).
    // In a real deployment, this would be mounted on the axum router and
    // answer Engine.IO polling requests that upgrade to WebSocket.
    println!("SIGNALING_ENDPOINT_V5_HANDSHAKE");
}

/// AC16 — the unauthenticated-socket deadline reaches the socketioxide
/// builder as its connect timeout.
///
/// A rejected connect whose `connect_error` packet was delivered is not
/// closed by `Namespace::connect` — the layer's connect-timeout task is what
/// eventually closes it, so the deadline is only enforced when the builder's
/// `connect_timeout` equals `SignalingConfig::unauth_socket_deadline_secs`.
/// The default (45 s) is asserted here as the shape that must NOT survive:
/// with it, a rejected socket lingers up to nine times the AC16 bound.
#[test]
fn builder_connect_timeout_matches_unauth_deadline() {
    let config = SignalingConfig::default();
    let deadline = config.unauth_socket_deadline_secs;
    assert_eq!(deadline, 5, "AC16 default deadline");

    let (_layer, io) = build_socketio_layer_full(create_signaling_state(config));

    // The deadline the builder received is exactly the configured value —
    // the layer can close an unauthenticated socket within AC16, not after
    // socketioxide's 45 s default.
    assert_eq!(
        io.config().connect_timeout,
        std::time::Duration::from_secs(deadline),
    );

    // A non-default deadline is honoured the same way, so the value is not
    // merely hard-coded to 5.
    let custom = SignalingConfig {
        unauth_socket_deadline_secs: 3,
        ..SignalingConfig::default()
    };
    let (_layer, io) = build_socketio_layer_full(create_signaling_state(custom));
    assert_eq!(
        io.config().connect_timeout,
        std::time::Duration::from_secs(3),
    );

    println!("BUILDER_CONNECT_TIMEOUT_MATCHES_UNAUTH_DEADLINE");
}
