//! TKT-410c — hermetic join-ticket key hardening fixture.
//!
//! Each test asserts behavior first and prints its marker only afterwards,
//! so a whole-file run surfaces every marker exactly once. Every decision is
//! driven by explicit booleans/timestamps through the pinned pure seams: no
//! env census, no wall-clock wait, and no live Service.

use signal::initializers::initialize_socketio::{
    JOIN_TICKET_KID, join_ticket_refresh_due, join_ticket_startup_diagnostic, seed_join_ticket_kid,
    startup_refused,
};
use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::auth::{AuthError, TicketValidator};

#[test]
fn missing_secret_is_loud_in_dev() {
    const MISSING: &str = "JOIN_TICKET_SECRET_MISSING: CSPRNG_JOIN_TICKET_SECRET is unset";

    // Dev + missing material + no override -> loud, exact marker.
    assert_eq!(
        join_ticket_startup_diagnostic(true, false, false),
        Some(MISSING)
    );
    // Every other posture is silent: material present, explicit override,
    // and all production postures.
    assert_eq!(join_ticket_startup_diagnostic(true, true, false), None);
    assert_eq!(join_ticket_startup_diagnostic(true, false, true), None);
    assert_eq!(join_ticket_startup_diagnostic(true, true, true), None);
    assert_eq!(join_ticket_startup_diagnostic(false, false, false), None);
    assert_eq!(join_ticket_startup_diagnostic(false, true, false), None);
    assert_eq!(join_ticket_startup_diagnostic(false, false, true), None);
    assert_eq!(join_ticket_startup_diagnostic(false, true, true), None);

    println!("DEV_MISSING_SECRET_IS_LOUD=1");
}

#[test]
fn dev_override_is_inert_in_prod() {
    // Production refusal is owned by the legacy seam and is untouched.
    assert!(startup_refused(false, false));
    assert!(!startup_refused(false, true));
    // The override can neither create nor silence a diagnostic in prod.
    assert_eq!(join_ticket_startup_diagnostic(false, false, false), None);
    assert_eq!(join_ticket_startup_diagnostic(false, false, true), None);
    assert_eq!(join_ticket_startup_diagnostic(false, true, true), None);
    // It only has an effect in the dev posture.
    assert_eq!(join_ticket_startup_diagnostic(true, false, true), None);
    assert!(join_ticket_startup_diagnostic(true, false, false).is_some());

    println!("DEV_OVERRIDE_REFUSED_IN_PROD=1");
}

#[test]
fn kid_stays_fresh_past_jwks_max_age() {
    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);
    let material = "test-join-ticket-material-410c";
    let boot = 1_700_000_000u64;
    let max_age = validator.jwks_max_age_secs();
    assert_eq!(max_age, 3600);
    let interval = max_age / 2 + max_age % 2;
    assert_eq!(interval, 1800);

    // No dev-flag input: the decision is pure timestamps + max-age.
    assert!(!join_ticket_refresh_due(boot + interval - 1, boot, max_age));
    assert!(join_ticket_refresh_due(boot + interval, boot, max_age));
    assert!(!join_ticket_refresh_due(boot, boot, max_age));

    // The once-seeded kid lapses past the old single-seed window.
    seed_join_ticket_kid(&validator, material, boot);
    assert!(!validator.is_kid_stale(JOIN_TICKET_KID, boot + interval));
    assert!(validator.is_kid_stale(JOIN_TICKET_KID, boot + max_age + 1));

    // Re-anchor at each due boundary through the production seed seam;
    // the kid is then fresh beyond the original 3600 s window.
    let first_refresh = boot + interval;
    seed_join_ticket_kid(&validator, material, first_refresh);
    assert!(!join_ticket_refresh_due(
        first_refresh,
        first_refresh,
        max_age
    ));
    assert!(join_ticket_refresh_due(
        first_refresh + interval,
        first_refresh,
        max_age
    ));
    let second_refresh = first_refresh + interval;
    seed_join_ticket_kid(&validator, material, second_refresh);
    assert!(!validator.is_kid_stale(JOIN_TICKET_KID, boot + max_age + 1));

    // Clock moving backwards never triggers a refresh; a zero max-age is
    // bounded to a one-second interval, never a busy loop.
    assert!(!join_ticket_refresh_due(boot, second_refresh, max_age));
    assert!(!join_ticket_refresh_due(6, 6, 0));
    assert!(join_ticket_refresh_due(7, 6, 0));

    println!("KID_FRESH_PAST_MAX_AGE=1");
}

#[test]
fn refresh_failure_keeps_unknown_kid_refused() {
    use base64::Engine;

    let config = SignalingConfig::default();
    let validator = TicketValidator::new(&config);
    let now = 1_700_000_000u64;

    // No refresh landed: no due tick advanced the stamp, no seed happened.
    assert!(!join_ticket_refresh_due(
        now,
        now,
        validator.jwks_max_age_secs()
    ));
    assert!(validator.is_kid_stale(JOIN_TICKET_KID, now));

    // Even once a tick is due, an unrefreshed kid is still refused until the
    // seed through the production seam actually lands.
    let due = now + 1800;
    assert!(join_ticket_refresh_due(
        due,
        now,
        validator.jwks_max_age_secs()
    ));
    assert!(validator.is_kid_stale(JOIN_TICKET_KID, due));

    let header = r#"{"alg":"HS256","typ":"JWT","kid":"unknown-410c"}"#;
    let payload = r#"{"sub":"peer","aud":"room","tenant":"tenant","jti":"jti-410c","iat":1700000000,"exp":1700000600}"#;
    let header_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(header);
    let payload_b64 = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(payload);
    let jwt = format!("{header_b64}.{payload_b64}.signature");
    assert!(matches!(
        validator.validate_ticket(&jwt, due),
        Err(AuthError::StaleKid)
    ));

    seed_join_ticket_kid(&validator, "material-410c", due);
    assert!(!validator.is_kid_stale(JOIN_TICKET_KID, due));

    println!("REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1");
}

#[test]
fn production_startup_posture_is_unchanged() {
    // Legacy refusal truth table stays exactly as landed.
    assert!(startup_refused(false, false));
    assert!(!startup_refused(false, true));
    assert!(!startup_refused(true, false));
    assert!(!startup_refused(true, true));
    // No dev-loud diagnostic leaks into production, override or not.
    assert_eq!(join_ticket_startup_diagnostic(false, false, false), None);
    assert_eq!(join_ticket_startup_diagnostic(false, false, true), None);
    assert_eq!(join_ticket_startup_diagnostic(false, true, false), None);
    assert_eq!(join_ticket_startup_diagnostic(false, true, true), None);
    // The refresh decision has no production/dev split.
    assert!(join_ticket_refresh_due(1800, 0, 3600));
    assert!(!join_ticket_refresh_due(1799, 0, 3600));

    println!("PROD_POSTURE_UNCHANGED=1");
}
