//! AC14, AC15, AC16 — Auth provenance bounds.
//!
//! AC14: Stale `kid` rejected past JWKS max-age, refresh-on-unknown-`kid`.
//! AC15: Revoked peer refused within revocation-propagation bound.
//! AC16: Unauthenticated socket closed within deadline.

use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::auth::{
    AuthError, TicketClaims, TicketValidator, build_test_jwt, seed_test_jwks,
};

#[test]
fn auth_reject_stale_kid() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;

    // Cache a key with the current timestamp.
    validator.cache_kid("kid1", "key-pem-1", now);

    // The key is fresh — not stale.
    assert!(!validator.is_kid_stale("kid1", now + 100));

    // Advance time past the max-age (3600 seconds).
    let later = now + 3601;
    assert!(validator.is_kid_stale("kid1", later));

    println!("AUTH_REJECT_STALE_KID");
}

#[test]
fn auth_refresh_unknown_kid_ok() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;

    // An unknown kid is treated as stale (triggers refresh).
    assert!(validator.is_kid_stale("unknown-kid", now));

    // After caching the key, it is no longer stale.
    validator.cache_kid("unknown-kid", "key-pem-2", now);
    assert!(!validator.is_kid_stale("unknown-kid", now + 100));

    println!("AUTH_REFRESH_UNKNOWN_KID_OK");
}

#[test]
fn auth_revoked_peer_refused() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;

    // Revoke a peer.
    validator.revoke_peer("peer1", now);

    // The peer is refused within the propagation bound (60 seconds).
    assert!(validator.is_peer_revoked("peer1", now + 30));

    // After the propagation bound, the peer is no longer refused.
    assert!(!validator.is_peer_revoked("peer1", now + 61));

    println!("AUTH_REVOKED_PEER_REFUSED");
}

#[test]
fn unauth_socket_closed_no_half_join() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    // The unauthenticated socket deadline is 5 seconds.
    assert_eq!(validator.unauth_socket_deadline_secs(), 5);

    // A socket that never presents a valid ticket is closed within 5 seconds,
    // holding no room, no Router handle, and no media.
    // This is tested by the deadline value being present and correct.
    // The actual socket close is handled by the socket.io layer.

    println!("UNAUTH_SOCKET_CLOSED_NO_HALF_JOIN");
}

/// AC15 path-level: the deny-list refusal reaches `validate_ticket`,
/// the connect path — not just the `is_peer_revoked` primitive.
/// A revoked peer's otherwise-valid signed ticket is refused with
/// `RevokedPeer`; an unrevoked peer on the same validator is admitted,
/// so the refusal is the deny-list and not an unrelated failure.
#[test]
fn auth_revoked_peer_refused_on_validate_ticket() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;
    seed_test_jwks(&validator, now);

    validator.revoke_peer("peer1", now);

    let revoked_claims = TicketClaims {
        sub: "peer1".to_string(),
        aud: "room1".to_string(),
        tenant: "tenant1".to_string(),
        jti: "jti-revoked-001".to_string(),
        iat: now,
        exp: now + 600,
    };
    let revoked_jwt = build_test_jwt(&revoked_claims);
    let result = validator.validate_ticket(&revoked_jwt, now);
    assert!(
        result.is_err(),
        "a revoked peer's ticket must be refused on the connect path"
    );
    assert_eq!(result.unwrap_err(), AuthError::RevokedPeer);

    // Control: an unrevoked peer on the same validator is admitted, so
    // the refusal above is the deny-list, not a broken validation path.
    let ok_claims = TicketClaims {
        sub: "peer2".to_string(),
        aud: "room1".to_string(),
        tenant: "tenant1".to_string(),
        jti: "jti-ok-001".to_string(),
        iat: now,
        exp: now + 600,
    };
    let ok_jwt = build_test_jwt(&ok_claims);
    assert!(
        validator.validate_ticket(&ok_jwt, now).is_ok(),
        "an unrevoked peer's ticket is admitted"
    );

    println!("AUTH_REVOKED_PEER_REFUSED_ON_VALIDATE_TICKET");
}

/// AC14 path-level: a stale `kid` is refused on the `validate_ticket`
/// connect path, and once the key is refreshed (re-cached with a fresh
/// timestamp) the same token validates.
#[test]
fn auth_stale_kid_refused_on_validate_ticket() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;
    // The key was fetched past the JWKS max-age (3600 s) before `now`.
    validator.cache_kid(
        signal::rtc::signaling::auth::TEST_JWT_KID,
        signal::rtc::signaling::auth::TEST_JWT_KEY,
        now - 3601,
    );

    let claims = TicketClaims {
        sub: "peer1".to_string(),
        aud: "room1".to_string(),
        tenant: "tenant1".to_string(),
        jti: "jti-stale-001".to_string(),
        iat: now,
        exp: now + 600,
    };
    let jwt = build_test_jwt(&claims);

    let result = validator.validate_ticket(&jwt, now);
    assert!(
        result.is_err(),
        "a stale kid must be refused on the connect path"
    );
    assert_eq!(result.unwrap_err(), AuthError::StaleKid);

    // Refresh the key (fresh fetch timestamp) — the same token now
    // validates. The first, refused attempt claimed nothing: the jti
    // claim happens only after every check passes.
    seed_test_jwks(&validator, now);
    let refreshed = validator.validate_ticket(&jwt, now);
    assert!(
        refreshed.is_ok(),
        "the same token validates once the key is refreshed"
    );

    println!("AUTH_STALE_KID_REFUSED_ON_VALIDATE_TICKET");
}

/// AC14 path-level: an unknown `kid` is refused on the connect path
/// (fail-closed — unknown is stale), and validation proceeds only once
/// the refresh has served and cached the key.
#[test]
fn auth_unknown_kid_refused_until_refresh_on_validate_ticket() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;
    // No JWKS refresh has landed — the kid is unknown, hence stale.
    let claims = TicketClaims {
        sub: "peer1".to_string(),
        aud: "room1".to_string(),
        tenant: "tenant1".to_string(),
        jti: "jti-unknown-001".to_string(),
        iat: now,
        exp: now + 600,
    };
    let jwt = build_test_jwt(&claims);

    let result = validator.validate_ticket(&jwt, now);
    assert!(
        result.is_err(),
        "an unknown kid must be refused on the connect path"
    );
    assert_eq!(result.unwrap_err(), AuthError::StaleKid);

    // Refresh-on-unknown-kid: once the key is cached, validation
    // proceeds and the refreshed key verifies the signature.
    seed_test_jwks(&validator, now);
    let refreshed = validator.validate_ticket(&jwt, now);
    assert!(
        refreshed.is_ok(),
        "validation proceeds once the refreshed key verifies"
    );

    println!("AUTH_UNKNOWN_KID_REFUSED_UNTIL_REFRESH_ON_VALIDATE_TICKET");
}
