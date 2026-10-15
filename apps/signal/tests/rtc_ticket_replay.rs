//! AC3 — Ticket is single-use; replayed `jti` refused.
//!
//! Pass bar: `cargo test -p signal --test rtc_ticket_replay -- --nocapture` exits 0,
//! its output contains the exact lines `TICKET_REPLAY_REFUSED` and `TICKET_RACE_SECOND_REFUSED`.

use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::auth::{TicketClaims, TicketValidator, build_test_jwt, seed_test_jwks};

#[test]
fn ticket_replay_refused() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;
    seed_test_jwks(&validator, now);
    let claims = TicketClaims {
        sub: "peer1".to_string(),
        aud: "room1".to_string(),
        tenant: "tenant1".to_string(),
        jti: "jti-replay-001".to_string(),
        iat: now,
        exp: now + 600,
    };

    let jwt = build_test_jwt(&claims);

    // First use succeeds.
    let first = validator.validate_ticket(&jwt, now);
    assert!(first.is_ok(), "first use should succeed");

    // Second use is refused — the jti is already consumed.
    let second = validator.validate_ticket(&jwt, now);
    assert!(second.is_err(), "replayed jti should be refused");
    assert_eq!(
        second.unwrap_err(),
        signal::rtc::signaling::auth::AuthError::ReplayedJti
    );

    println!("TICKET_REPLAY_REFUSED");
}

#[test]
fn ticket_race_second_refused() {
    // Concurrent two-claimant case: exactly one winner, the loser refused.
    // The atomicity is provided by the Mutex<HashSet> in the validator.
    let config = SignalingConfig::default();
    let validator = std::sync::Arc::new(TicketValidator::new(&config));

    let now = 1_700_000_000;
    seed_test_jwks(&validator, now);
    let claims = TicketClaims {
        sub: "peer1".to_string(),
        aud: "room1".to_string(),
        tenant: "tenant1".to_string(),
        jti: "jti-race-001".to_string(),
        iat: now,
        exp: now + 600,
    };

    let jwt = build_test_jwt(&claims);

    // Spawn two concurrent validation attempts.
    let v1 = validator.clone();
    let v2 = validator.clone();
    let jwt1 = jwt.clone();
    let jwt2 = jwt.clone();

    let h1 = std::thread::spawn(move || v1.validate_ticket(&jwt1, now));
    let h2 = std::thread::spawn(move || v2.validate_ticket(&jwt2, now));

    let r1 = h1.join().unwrap();
    let r2 = h2.join().unwrap();

    // Exactly one succeeds, one fails.
    let successes = [r1.is_ok(), r2.is_ok()].iter().filter(|&&x| x).count();
    assert_eq!(successes, 1, "exactly one claimant should win");

    // The loser is refused with ReplayedJti.
    let loser = if r1.is_ok() { &r2 } else { &r1 };
    assert_eq!(
        loser.as_ref().unwrap_err(),
        &signal::rtc::signaling::auth::AuthError::ReplayedJti
    );

    println!("TICKET_RACE_SECOND_REFUSED");
}
