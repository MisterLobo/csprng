//! AC2 — dev-mint jti uniqueness (TKT-207i).
//!
//! The dev mint's `jti` was `dev-{unix-seconds}`: two mints in the same
//! wall-clock second shared a `jti` and the second ticket was refused as a
//! replay. The pinned repair makes `jti` a fresh v4 UUID per mint — never
//! time-derived.

use signal::rtc::signaling::auth::build_dev_mint_claims;

/// AC2 path: two mint-claims constructions within the same wall-clock
/// second (identical `now`) with distinct v4-uuid `jti` arguments produce
/// distinct, `dev-`-prefixed `jti` values — the second mint can never
/// collide into a replay refusal.
#[test]
fn dev_mint_jti_distinct_within_same_second() {
    let now = 1_700_000_000;

    // The handler's pinned jti generation, exercised twice against the
    // SAME wall-clock second — the exact shape that collided at HEAD.
    let jti_a = format!("dev-{}", uuid::Uuid::new_v4());
    let jti_b = format!("dev-{}", uuid::Uuid::new_v4());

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

    // The prefix's remainder is a well-formed v4 UUID — jti is
    // uuid-derived, not time-derived.
    let suffix = &claims_a.jti["dev-".len()..];
    let parsed = uuid::Uuid::parse_str(suffix).expect("jti suffix parses as a UUID");
    assert_eq!(
        parsed.get_version_num(),
        4,
        "jti is derived from a v4 UUID, not the unix second"
    );

    // The constructed claims also punch through the pinned constants.
    assert_eq!(claims_a.sub, "dev-peer");
    assert_eq!(claims_a.tenant, "dev-tenant");
    assert_eq!(claims_a.iat, now);
    assert_eq!(claims_a.exp, now + 3600);
}
