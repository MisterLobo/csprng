//! AC2 — dev-mint jti uniqueness (TKT-207i).
//!
//! The dev mint's `jti` was `dev-{unix-seconds}`: two mints in the same
//! wall-clock second shared a `jti` and the second ticket was refused as a
//! replay. The pinned repair makes `jti` a fresh v4 UUID per mint — never
//! time-derived.

use signal::rtc::signaling::auth::{build_dev_mint_claims, new_dev_mint_jti};

/// AC2 path: two PRODUCTION mint-claims constructions within the same
/// wall-clock second (identical `now`) with distinct v4-uuid `jti`
/// arguments produce distinct, `dev-`-prefixed `jti` values — the second
/// mint can never collide into a replay refusal.
///
/// The `jti` comes from the production generator [`new_dev_mint_jti`], not
/// from a local re-implementation: a test that builds its own `jti` stays
/// green when the production site regresses to a time-derived value.
#[test]
fn dev_mint_jti_distinct_within_same_second() {
    let before = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .expect("system clock is after the epoch")
        .as_secs();
    let jti_a = new_dev_mint_jti();
    let jti_b = new_dev_mint_jti();
    let after = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .expect("system clock is after the epoch")
        .as_secs();
    assert_eq!(
        before, after,
        "both production jti generations must land in the same wall-clock second"
    );
    let now = before;

    let claims_a = build_dev_mint_claims(None, now, &jti_a);
    let claims_b = build_dev_mint_claims(None, now, &jti_b);

    assert_ne!(
        claims_a.jti, claims_b.jti,
        "two mints in the same second must never share a jti"
    );
    assert!(
        claims_a.jti.starts_with("dev-"),
        "jti carries the dev- prefix schema"
    );
    assert!(
        claims_b.jti.starts_with("dev-"),
        "jti carries the dev- prefix schema"
    );

    // The claims carry the production jti verbatim.
    assert_eq!(claims_a.jti, jti_a, "the jti reaches the claims unchanged");
    assert_eq!(claims_b.jti, jti_b, "the jti reaches the claims unchanged");

    // The prefix's remainder is a well-formed v4 UUID — the PRODUCTION jti
    // is uuid-derived, not time-derived.
    for jti in [&claims_a.jti, &claims_b.jti] {
        let suffix = &jti["dev-".len()..];
        let parsed = uuid::Uuid::parse_str(suffix).expect("jti suffix parses as a UUID");
        assert_eq!(
            parsed.get_version_num(),
            4,
            "the production jti is derived from a v4 UUID, not the unix second"
        );
    }

    // The constructed claims also punch through the pinned constants.
    assert_eq!(claims_a.sub, "dev-peer");
    assert_eq!(claims_a.tenant, "dev-tenant");
    assert_eq!(claims_a.iat, now);
    assert_eq!(claims_a.exp, now + 3600);
}
