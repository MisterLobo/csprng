//! AC1 — dev-mint freshness survival (TKT-207i).
//!
//! The dev-gated `/mint` plane repairs the measured one-hour refusal: the
//! seeded test JWKS entry is re-stamped through the period task's
//! deterministic seam [`re_stamp_test_jwks`] so a ticket signed by the dev
//! key is accepted even long after the original stamp lapsed
//! `jwks_max_age_secs` — while an UNKNOWN `kid` is still refused
//! (fail-closed intact).

use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::auth::{
    AuthError, TicketClaims, TicketValidator, build_dev_mint_claims, build_test_jwt,
    re_stamp_test_jwks, seed_test_jwks,
};

/// AC1 path: seed + stamp at `t0`, advance well past `jwks_max_age_secs`
/// (3600) with NO mint, re-stamp via `re_stamp_test_jwks` at `t_late`, and
/// a ticket signed by the dev key is still ACCEPTED.
#[test]
fn dev_mint_freshness_survives_past_max_age() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let t0 = 1_700_000_000;
    seed_test_jwks(&validator, t0);

    // Advance well past the JWKS max-age with no mint in between: the
    // seeded entry is now stale, so an un-refreshed dev ticket refuses on
    // the connect path — the failure this ticket repairs.
    let t_late = t0 + validator.jwks_max_age_secs() + 7200;
    let stale_probe = build_dev_mint_claims(None, t_late, "dev-freshness-stale-probe");
    let stale_probe_jwt = build_test_jwt(&stale_probe);
    assert!(
        matches!(
            validator.validate_ticket(&stale_probe_jwt, t_late),
            Err(AuthError::StaleKid)
        ),
        "an un-refreshed dev key is stale past jwks_max_age_secs (fail-closed baseline)"
    );

    // The periodic re-stamp tick: the spawned dev task calls exactly this
    // seam with the wall clock. Here the test advances the timestamp
    // directly — deterministic, no real-time race.
    re_stamp_test_jwks(&validator, t_late);

    let fresh_claims = build_dev_mint_claims(None, t_late, "dev-freshness-001");
    let fresh_jwt = build_test_jwt(&fresh_claims);
    assert!(
        validator.validate_ticket(&fresh_jwt, t_late).is_ok(),
        "a ticket signed by the re-stamped dev key is accepted well past \
         the original stamp's max-age"
    );

    eprintln!("FRESHNESS_SURVIVES");
}

/// AC1 fail-closed half: a ticket carrying an UNKNOWN `kid` is still
/// refused after the dev re-stamp — refreshing the seeded entry must never
/// exempt other kids.
#[test]
fn unknown_kid_still_refused() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);

    let now = 1_700_000_000;
    seed_test_jwks(&validator, now);
    re_stamp_test_jwks(&validator, now);

    // A token carrying a kid the cache never saw. `build_test_jwt` always
    // carries the seeded `TEST_JWT_KID`, so the unknown-kid shape is built
    // here with the same HS256 machinery and a rogue kid.
    let claims = TicketClaims {
        sub: "dev-peer".to_owned(),
        aud: "dev-room".to_owned(),
        tenant: "dev-tenant".to_owned(),
        jti: "dev-unknown-kid-001".to_owned(),
        iat: now,
        exp: now + 3600,
    };
    let rogue_jwt = build_jwt_with_kid(&claims, "rogue-unknown-kid");

    assert!(
        matches!(
            validator.validate_ticket(&rogue_jwt, now),
            Err(AuthError::StaleKid)
        ),
        "an unknown kid is still refused after the dev re-stamp (fail-closed intact)"
    );

    eprintln!("UNKNOWN_KID_STILL_REFUSED");
}

/// Build a signed HS256 JWT exactly like [`build_test_jwt`] but carrying
/// `kid` instead of the seeded [`TEST_JWT_KID`] — the unknown-kid shape.
fn build_jwt_with_kid(claims: &TicketClaims, kid: &str) -> String {
    use base64::Engine;
    use hmac::{Hmac, Mac};
    use sha2::Sha256;

    let header = format!(r#"{{"alg":"HS256","typ":"JWT","kid":"{kid}"}}"#);
    let payload = serde_json::to_string(claims).unwrap();

    let header_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(header);
    let payload_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(payload);

    let signing_input = format!("{header_b64}.{payload_b64}");
    let mut mac =
        Hmac::<Sha256>::new_from_slice(signal::rtc::signaling::auth::TEST_JWT_KEY.as_bytes())
            .expect("HMAC accepts any key length");
    mac.update(signing_input.as_bytes());
    let sig = mac.finalize().into_bytes();
    let sig_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(sig);

    format!("{signing_input}.{sig_b64}")
}
