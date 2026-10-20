//! AC3 — dev-mint room binding (TKT-207i).
//!
//! The mint hard-coded `aud: "dev-room"` while the client surfaces join
//! the URL's `roomId`. The pinned repair honors `?room=<roomId>`: a valid
//! room binds exactly into the ticket's `aud`; an absent or non-conforming
//! room resolves to the default `"dev-room"`.

use signal::rtc::signaling::auth::build_dev_mint_claims;

const NOW: u64 = 1_700_000_000;

fn aud(room: Option<&str>) -> String {
    build_dev_mint_claims(room, NOW, "dev-room-binding-001").aud
}

/// Valid room binds exactly — the join path's aud matches the room the
/// client asked for.
#[test]
fn dev_mint_room_honors_provided_room() {
    assert_eq!(aud(Some("my-room")), "my-room");
}

/// No parameter keeps today's default `dev-room`.
#[test]
fn dev_mint_room_default_when_absent() {
    assert_eq!(aud(None), "dev-room");
}

/// Non-conforming rooms resolve to the default (every pinned invalid
/// class: >64 bytes, control char, path separator, non-ASCII).
#[test]
fn dev_mint_room_invalid_resolves_default() {
    // Length bound: 64 bytes is the inclusive maximum, 65 is refused.
    let boundary = "b".repeat(64);
    assert_eq!(aud(Some(&boundary)), boundary, "exactly 64 bytes is valid");
    assert_eq!(
        aud(Some(&"a".repeat(65))),
        "dev-room",
        ">64 bytes is invalid"
    );

    // Control character.
    assert_eq!(
        aud(Some("bad\u{7}room")),
        "dev-room",
        "a control character is invalid"
    );

    // Path separator.
    assert_eq!(aud(Some("a/b")), "dev-room", "a path separator is invalid");

    // Non-ASCII.
    assert_eq!(aud(Some("róóm")), "dev-room", "a non-ASCII room is invalid");
}

/// The default path also pins the remaining claim constants on one
/// construction (spot check — full shape in the jti suite).
#[test]
fn dev_mint_room_claims_shape() {
    let claims = build_dev_mint_claims(Some("my-room"), NOW, "dev-room-002");
    assert_eq!(claims.aud, "my-room");
    assert_eq!(claims.sub, "dev-peer");
    assert_eq!(claims.tenant, "dev-tenant");
    assert_eq!(claims.jti, "dev-room-002");
    assert_eq!(claims.iat, NOW);
    assert_eq!(claims.exp, NOW + 3600);
}
