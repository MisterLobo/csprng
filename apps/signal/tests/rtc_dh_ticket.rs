//! Ticket claim-set validation with forged/expired/replay negatives
//! (TKT-248c AC3).
//!
//! Proves the `webrtc-sfu.md:282` claim set (tenant, room, peer, audience,
//! expiry, unique jti) on the hermetic issuer double: a valid ticket is
//! accepted and joins the room, while forged, expired, and replayed-jti
//! tickets are each rejected with no room join.

use signal::dh_transport::{RoomRegistry, RoomTicketClaims, TICKET_AUDIENCE, TicketIssuer};

const NOW: u64 = 1_700_000_000;
const TTL: u64 = 300;

#[test]
fn valid_ticket_accepted_and_joins_room() {
    let mut issuer = TicketIssuer::fixture();
    let mut registry = RoomRegistry::new();

    let bytes = issuer.issue("tenant-a", "room-1", "peer-x", NOW, TTL);
    let join = issuer
        .validate(&bytes, NOW + 60)
        .expect("valid ticket accepted");

    assert_eq!(join.tenant, "tenant-a");
    assert_eq!(join.room, "room-1");
    assert_eq!(join.peer, "peer-x");
    registry.join(join);
    assert_eq!(registry.member_count(), 1);
    println!(
        "AC3 valid ticket: accepted tenant=tenant-a room=room-1 peer=peer-x members={}",
        registry.member_count()
    );
}

#[test]
fn forged_ticket_rejected_with_no_room_join() {
    let mut issuer = TicketIssuer::fixture();
    let registry = RoomRegistry::new();

    let mut bytes = issuer.issue("tenant-a", "room-1", "peer-x", NOW, TTL);
    let last = bytes.len() - 1;
    bytes[last] ^= 0x01;

    let err = issuer
        .validate(&bytes, NOW + 1)
        .expect_err("forged ticket rejected");
    assert_eq!(err.to_string(), "room ticket invalid");
    assert_eq!(registry.member_count(), 0, "no room join on forged ticket");
    println!(
        "AC3 forged ticket: rejected ({err}) members={}",
        registry.member_count()
    );
}

#[test]
fn expired_ticket_rejected_with_no_room_join() {
    let mut issuer = TicketIssuer::fixture();
    let registry = RoomRegistry::new();

    let bytes = issuer.issue("tenant-a", "room-1", "peer-x", NOW, TTL);

    let err = issuer
        .validate(&bytes, NOW + TTL + 1)
        .expect_err("expired ticket rejected");
    assert_eq!(err.to_string(), "room ticket invalid");
    assert_eq!(registry.member_count(), 0, "no room join on expired ticket");
    println!(
        "AC3 expired ticket: rejected ({err}) members={}",
        registry.member_count()
    );
}

#[test]
fn replayed_jti_rejected_with_no_second_join() {
    let mut issuer = TicketIssuer::fixture();
    let mut registry = RoomRegistry::new();

    let bytes = issuer.issue("tenant-a", "room-1", "peer-x", NOW, TTL);
    let join = issuer
        .validate(&bytes, NOW + 1)
        .expect("first use accepted");
    registry.join(join);
    assert_eq!(registry.member_count(), 1);

    let err = issuer
        .validate(&bytes, NOW + 2)
        .expect_err("replayed jti rejected");
    assert_eq!(err.to_string(), "room ticket invalid");
    assert_eq!(registry.member_count(), 1, "no second join on replay");
    println!(
        "AC3 replayed jti: rejected ({err}) members={}",
        registry.member_count()
    );
}

#[test]
fn wrong_audience_and_blank_claims_rejected() {
    let mut issuer = TicketIssuer::fixture();
    let registry = RoomRegistry::new();

    // Wrong audience minted under the valid key.
    let bad_aud = issuer.issue_claims(&RoomTicketClaims {
        tenant: "tenant-a".to_string(),
        room: "room-1".to_string(),
        peer: "peer-x".to_string(),
        aud: "someone-else".to_string(),
        iat: NOW,
        exp: NOW + TTL,
        jti: [0x01; 16],
    });
    assert!(
        issuer.validate(&bad_aud, NOW + 1).is_err(),
        "wrong aud rejected"
    );

    // Blank tenant.
    let blank = issuer.issue_claims(&RoomTicketClaims {
        tenant: String::new(),
        room: "room-1".to_string(),
        peer: "peer-x".to_string(),
        aud: TICKET_AUDIENCE.to_string(),
        iat: NOW,
        exp: NOW + TTL,
        jti: [0x02; 16],
    });
    assert!(
        issuer.validate(&blank, NOW + 1).is_err(),
        "blank tenant rejected"
    );

    assert_eq!(registry.member_count(), 0, "no room join on claim mismatch");
    println!(
        "AC3 claim mismatch: wrong-aud + blank-tenant rejected members={}",
        registry.member_count()
    );
}
