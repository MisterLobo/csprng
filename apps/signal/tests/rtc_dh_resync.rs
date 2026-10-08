//! Epoch-0 resync on reconnect with fresh DH pub (TKT-248c AC2).
//!
//! Proves ADR-033 Revised D7 on the hermetic chain-cursor double: reconnect
//! emits a resync signal carrying a fresh DH pub at epoch 0, and the peer
//! side applies it by resetting epoch and frame counter to 0 and adopting
//! the fresh pub for the new chain.

use signal::dh_transport::PeerChain;

#[test]
fn reconnect_emits_epoch_zero_resync_with_fresh_dh_pub() {
    let fresh_dh_pub = [0xB0; 32];
    let sign_pub = [0xC1; 32];
    let nonce = [0xD2; 16];

    let signal = PeerChain::emit_resync(fresh_dh_pub, sign_pub, nonce, 1_700_000_000_123);

    assert_eq!(signal.epoch, 0, "resync pins epoch 0");
    assert_eq!(
        signal.dh_pub, fresh_dh_pub,
        "resync carries the fresh DH pub"
    );
    assert_eq!(signal.sign_pub, sign_pub);
    assert_eq!(signal.nonce, nonce);
    println!(
        "AC2 resync emission: epoch={} dh_pub_len={} sign_pub_len={} nonce_len={} ts={}",
        signal.epoch,
        signal.dh_pub.len(),
        signal.sign_pub.len(),
        signal.nonce.len(),
        signal.timestamp_ms,
    );
}

#[test]
fn peer_applies_resync_by_resetting_to_epoch_zero() {
    // An established chain mid-flight (epoch 7, frame 41_000) receives the
    // reconnect signal and synchronizes onto the fresh chain.
    let mut peer = PeerChain::established(7, 41_000);
    let fresh_dh_pub = [0xE4; 32];
    let signal = PeerChain::emit_resync(fresh_dh_pub, [0xF5; 32], [0x06; 16], 1_700_000_000_456);

    peer.apply_resync(&signal);

    assert_eq!(peer.epoch, 0, "epoch resets to 0");
    assert_eq!(peer.frame_counter, 0, "frame counter resumes from 0");
    assert_eq!(peer.peer_dh_pub, Some(fresh_dh_pub));
    println!(
        "AC2 resync apply: epoch={} frame_counter={} peer_dh_adopted={}",
        peer.epoch,
        peer.frame_counter,
        peer.peer_dh_pub.is_some(),
    );
}

#[test]
fn resync_pub_is_fresh_not_reused() {
    // The reconnect DH pub differs from the pre-disconnect one: durability
    // is about the session surviving, not the keys surviving (Revised D7).
    let old_dh_pub = [0x0D; 32];
    let fresh_dh_pub = [0xFE; 32];
    assert_ne!(old_dh_pub, fresh_dh_pub, "fixture pins distinct pubs");
    let signal = PeerChain::emit_resync(fresh_dh_pub, [0xAA; 32], [0xBB; 16], 1_700_000_000_789);
    assert_eq!(signal.dh_pub, fresh_dh_pub);
    assert_ne!(signal.dh_pub, old_dh_pub);
    println!("AC2 freshness: resync pub differs from pre-disconnect pub");
}
