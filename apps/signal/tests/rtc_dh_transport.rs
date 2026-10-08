//! DH payload ticket-channel relay + SCTP refusal (TKT-248c AC1).
//!
//! Proves the ADR-033 Amendment 1 channel pin on the hermetic route-layer
//! double: a full handshake payload relays over the ticket channel, while a
//! fixture attempting SCTP carriage is refused with zero bytes forwarded.

use signal::dh_transport::{Channel, DhHandshakePayload, TicketChannelRelay, TransportError};

#[test]
fn full_handshake_payload_relayed_over_ticket_channel() {
    let mut relay = TicketChannelRelay::new();
    let payload = DhHandshakePayload::fixture(0x11);

    relay
        .send(Channel::Ticket, payload.clone())
        .expect("ticket channel relays");

    assert_eq!(relay.forwarded().len(), 1);
    assert_eq!(relay.forwarded()[0], payload);
    let got = &relay.forwarded()[0];
    assert_eq!(got.dh_pub, [0x11; 32]);
    assert_eq!(got.nonce.len(), 16);
    assert_eq!(got.signature.len(), 64);
    println!(
        "AC1 ticket-channel relay: dh_pub={} sign_pub={} nonce={} ts={} sig={} forwarded={}",
        got.dh_pub.len(),
        got.sign_pub.len(),
        got.nonce.len(),
        got.timestamp_ms,
        got.signature.len(),
        relay.forwarded().len(),
    );
}

#[test]
fn sctp_carriage_refused_with_no_bytes_forwarded() {
    let mut relay = TicketChannelRelay::new();
    let payload = DhHandshakePayload::fixture(0x22);

    let err = relay
        .send(Channel::SctpData, payload)
        .expect_err("SCTP carriage must be refused");

    assert_eq!(err, TransportError::SctpDhRefused);
    assert_eq!(
        err.to_string(),
        "DH carriage over SCTP data channel refused"
    );
    assert!(
        relay.forwarded().is_empty(),
        "nothing relayed from SCTP attempt"
    );
    assert_eq!(relay.sctp_bytes_forwarded(), 0, "zero bytes over SCTP");
    println!(
        "AC1 SCTP refusal: err={err} forwarded={} sctp_bytes={}",
        relay.forwarded().len(),
        relay.sctp_bytes_forwarded(),
    );
}

#[test]
fn ticket_channel_still_relays_after_sctp_refusal() {
    // Refusal is per-offer, not a channel shutdown: the ticket path keeps
    // working after a refused SCTP attempt.
    let mut relay = TicketChannelRelay::new();
    relay
        .send(Channel::SctpData, DhHandshakePayload::fixture(0x33))
        .expect_err("SCTP refused");
    relay
        .send(Channel::Ticket, DhHandshakePayload::fixture(0x44))
        .expect("ticket channel relays");

    assert_eq!(relay.forwarded().len(), 1);
    assert_eq!(relay.sctp_bytes_forwarded(), 0);
    println!(
        "AC1 post-refusal: ticket forwarded={} sctp_bytes={}",
        relay.forwarded().len(),
        relay.sctp_bytes_forwarded(),
    );
}
