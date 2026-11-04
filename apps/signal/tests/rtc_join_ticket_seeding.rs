//! TKT-207u — wave-1 join-ticket key provisioning into signal.
//!
//! Three token-coupled tests (F1): each asserts behaviour first and
//! prints its token only at the end, after its assertions. Whole-file
//! runs (no `-t` filter) so an absent test yields a missing token.

use signal::initializers::initialize_socketio::{
    JOIN_TICKET_KID, dev_route_registered, seed_join_ticket_kid, startup_refused,
};
use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::auth::{TicketClaims, TicketValidator};

#[test]
fn unset_secret_with_flag_unset_refuses_startup() {
    // Flag not exactly `=1` + no key material -> refuse (fail-closed).
    assert!(startup_refused(false, false));
    // Key material present -> serve.
    assert!(!startup_refused(false, true));
    // Dev flag exactly `=1` -> dev posture unchanged, no refusal.
    assert!(!startup_refused(true, false));
    assert!(!startup_refused(true, true));

    println!("RTC_JOIN_TICKET_UNSET_REFUSES_START");
}

#[test]
fn dev_route_suppressed_when_flag_unset() {
    // Registered only with the flag exactly `=1`.
    assert!(dev_route_registered(true));
    assert!(!dev_route_registered(false));

    println!("RTC_JOIN_TICKET_DEV_ROUTE_SUPPRESSED_WHEN_FLAG_UNSET");
}

#[test]
fn seeded_kid_verifies_core_minted_ticket_shape() {
    use base64::Engine;
    use hmac::{Hmac, Mac};
    use sha2::Sha256;

    type HmacSha256 = Hmac<Sha256>;

    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);
    let now = 1_700_000_000;
    let material = "test-join-ticket-material-207u";

    // Seed the wave-1 kid through the production seam.
    seed_join_ticket_kid(&validator, material, now);
    assert!(!validator.is_kid_stale(JOIN_TICKET_KID, now));

    // Build a Core-minted ticket shape: HS256 JWT with the wave-1 kid,
    // signed with the seeded material.
    let claims = TicketClaims {
        sub: "peer-207u".to_string(),
        aud: "room-207u".to_string(),
        tenant: "tenant-207u".to_string(),
        jti: "jti-207u-001".to_string(),
        iat: now,
        exp: now + 600,
    };
    let header = format!(r#"{{"alg":"HS256","typ":"JWT","kid":"{JOIN_TICKET_KID}"}}"#);
    let payload = serde_json::to_string(&claims).unwrap();
    let header_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(header);
    let payload_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(payload);
    let signing_input = format!("{header_b64}.{payload_b64}");
    let mut mac =
        HmacSha256::new_from_slice(material.as_bytes()).expect("HMAC accepts any key length");
    mac.update(signing_input.as_bytes());
    let sig_b64 =
        base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(mac.finalize().into_bytes());
    let jwt = format!("{signing_input}.{sig_b64}");

    let validated = validator
        .validate_ticket(&jwt, now)
        .expect("seeded kid must verify a Core-minted ticket shape");
    assert_eq!(validated.sub, "peer-207u");
    assert_eq!(validated.aud, "room-207u");
    assert_eq!(validated.jti, "jti-207u-001");

    println!("RTC_JOIN_TICKET_SEEDED_KID_VERIFIES");
}
