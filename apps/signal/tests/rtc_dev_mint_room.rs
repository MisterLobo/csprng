//! AC3 — dev-mint room binding (TKT-207i).
//!
//! The mint hard-coded `aud: "dev-room"` while the client surfaces join
//! the URL's `roomId`. The pinned repair honors `?room=<roomId>`: a valid
//! room binds exactly into the ticket's `aud`; an absent or non-conforming
//! room resolves to the default `"dev-room"`.

use signal::rtc::signaling::auth::{build_dev_mint_claims, parse_room_param};

const NOW: u64 = 1_700_000_000;

fn aud(room: Option<&str>) -> String {
    build_dev_mint_claims(room, NOW, "dev-room-binding-001").aud
}

/// AC3 path: the PRODUCTION `?room=` extraction, exercised through
/// [`parse_room_param`] — the same seam the mint handler calls.
///
/// Pinned semantics: an absent parameter yields `None`; a bare `room=`
/// (empty value) yields `None`; a plain value is taken verbatim; the FIRST
/// `room=` wins when several are present; the value is the RAW form — no
/// percent-decoding.
#[test]
fn dev_mint_room_parse_semantics() {
    assert_eq!(parse_room_param(None), None, "absent parameter");
    assert_eq!(
        parse_room_param(Some("")),
        None,
        "absent parameter (empty query)"
    );
    assert_eq!(
        parse_room_param(Some("room=")),
        None,
        "bare room= is dropped"
    );
    assert_eq!(
        parse_room_param(Some("room=abc")),
        Some("abc".to_owned()),
        "a plain room value is taken verbatim"
    );
    assert_eq!(
        parse_room_param(Some("room=a&room=b")),
        Some("a".to_owned()),
        "the first room= wins"
    );
    assert_eq!(
        parse_room_param(Some("room=a%20b")),
        Some("a%20b".to_owned()),
        "the raw value is NOT percent-decoded"
    );
    assert_eq!(
        parse_room_param(Some("other=1&room=xyz")),
        Some("xyz".to_owned()),
        "the room= pair is found among other parameters"
    );
}

/// The end-to-end contract: the parsed room reaches the ticket's `aud`
/// exactly when it conforms, and every non-conforming room resolves back
/// to the default `"dev-room"`.
#[test]
fn dev_mint_room_parsed_value_binds_aud() {
    let parsed = parse_room_param(Some("room=my-room"));
    assert_eq!(parsed.as_deref(), Some("my-room"));
    assert_eq!(
        build_dev_mint_claims(parsed.as_deref(), NOW, "dev-room-003").aud,
        "my-room",
        "the parsed room binds the aud exactly"
    );

    // A bare `room=` parses to None -> the default aud.
    assert_eq!(
        build_dev_mint_claims(
            parse_room_param(Some("room=")).as_deref(),
            NOW,
            "dev-room-004"
        )
        .aud,
        "dev-room",
        "a bare room= keeps the default aud"
    );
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
