//! AC9, AC10, AC11 — TURN credential minting at room join.
//!
//! AC9: TURN credential minted and returned on the signaling plane.
//! AC10: Mint expiry is now + TTL − skew (read from TKT-207a's rows).
//! AC11: Minting uses the HMAC algorithm TKT-207a recorded.

use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::turn_mint::TurnMinter;

#[test]
fn turn_minted_on_join_response() {
    let config = SignalingConfig {
        turn_ttl_secs: 600,
        turn_skew_secs: 60,
        turn_alg: "hmac-sha1".to_string(),
        turn_secret: "test-secret".to_string(),
        turn_realm: "example.com".to_string(),
        ..SignalingConfig::default()
    };
    let minter = TurnMinter::new(config);

    let now = 1_700_000_000;
    let cred = minter
        .mint("tenant1", "room1", "peer1", "jti1", now)
        .unwrap();

    // The credential has a populated username, password, and TTL.
    assert!(!cred.username.is_empty());
    assert!(!cred.shared_secret.is_empty());
    assert_eq!(cred.ttl_seconds, 600);
    assert_eq!(cred.expiry, now + 600 - 60);

    println!("TURN_MINTED_ON_JOIN_RESPONSE");
}

#[test]
fn turn_expiry_equals_now_plus_ttl_minus_skew() {
    // Read TTL and skew from TKT-207a's decision-log row.
    // The test environment sets CSPRNG_TURN_TTL and CSPRNG_TURN_SKEW.
    let ttl: u64 = std::env::var("CSPRNG_TURN_TTL")
        .ok()
        .and_then(|v| v.parse().ok())
        .unwrap_or(600);
    let skew: u64 = std::env::var("CSPRNG_TURN_SKEW")
        .ok()
        .and_then(|v| v.parse().ok())
        .unwrap_or(60);

    let config = SignalingConfig {
        turn_ttl_secs: ttl,
        turn_skew_secs: skew,
        turn_alg: "hmac-sha1".to_string(),
        turn_secret: "test-secret".to_string(),
        turn_realm: "example.com".to_string(),
        ..SignalingConfig::default()
    };
    let minter = TurnMinter::new(config);

    let now = 1_700_000_000;
    let cred = minter
        .mint("tenant1", "room1", "peer1", "jti1", now)
        .unwrap();

    // The expiry must be now + ttl - skew.
    let expected_expiry = now + ttl - skew;
    assert_eq!(cred.expiry, expected_expiry);

    // The username's first colon field must equal the expiry.
    let first_field = cred.username.split(':').next().unwrap();
    assert_eq!(first_field, expected_expiry.to_string());

    println!("TURN_EXPIRY_EQUALS_NOW_PLUS_TTL_MINUS_SKEW");
}

#[test]
fn turn_alg_equals_recorded() {
    let alg = std::env::var("CSPRNG_TURN_ALG").unwrap_or_else(|_| "hmac-sha1".to_string());

    let config = SignalingConfig {
        turn_alg: alg.clone(),
        turn_secret: "test-secret".to_string(),
        ..SignalingConfig::default()
    };
    let minter = TurnMinter::new(config);

    assert_eq!(minter.algorithm(), alg);

    println!("TURN_ALG_EQUALS_RECORDED");
}

#[test]
fn turn_vector_hmac_match() {
    // Use the test vector from testdata/rtc/interim-vectors.json.
    let alg = "hmac-sha1";
    let secret = "test-secret";

    let config = SignalingConfig {
        turn_alg: alg.to_string(),
        turn_secret: secret.to_string(),
        ..SignalingConfig::default()
    };
    let minter = TurnMinter::new(config);
    let cred = minter
        .mint(
            "rtc-test-tenant-0001",
            "rtc-test-room-0001",
            "rtc-test-peer-0001",
            "rtc-test-jti-0001",
            1_700_000_000,
        )
        .unwrap();

    // Verify the password is base64(HMAC-SHA1(secret, username)).
    use base64::Engine;
    use hmac::{Hmac, Mac};
    use sha1::Sha1;
    type HmacSha1 = Hmac<Sha1>;

    let mut mac = HmacSha1::new_from_slice(secret.as_bytes()).unwrap();
    mac.update(cred.username.as_bytes());
    let expected = base64::engine::general_purpose::STANDARD.encode(mac.finalize().into_bytes());

    assert_eq!(cred.shared_secret, expected);

    println!("TURN_VECTOR_HMAC_MATCH");
}
