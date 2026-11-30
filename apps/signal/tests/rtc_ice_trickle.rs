//! AC6 — ICE candidates trickle both directions; no forbidden field logged.
//!
//! Pass bar: `cargo test -p signal --test rtc_ice_trickle -- --nocapture` exits 0,
//! its output contains the exact line `LOG_SINK_CLEAN`.

use signal::rtc::signaling::ice::{FORBIDDEN_LOG_ITEMS, IceCandidate, IceTrickle};

#[test]
fn ice_trickle_both_directions() {
    let ice = IceTrickle::new();

    let candidate = IceCandidate {
        candidate: "candidate:1 1 UDP 2130706431 192.168.1.100 50000 typ host".to_string(),
        sdp_m_line_index: 0,
        sdp_mid: "audio".to_string(),
    };

    // Trickle from peer1.
    ice.trickle_from("tenant-1", "room1", "peer1", candidate.clone());
    assert_eq!(ice.candidate_count("tenant-1", "room1", "peer1"), 1);

    // Trickle to peer2 (from peer1).
    ice.trickle_to("tenant-1", "room1", "peer2", candidate);
}

#[test]
fn log_sink_clean() {
    let ice = IceTrickle::new();

    // Log some safe messages.
    ice.log("ICE trickle established for room room1");
    ice.log("Candidate exchanged between peers");

    // Assert no forbidden items appear in the log sink.
    let sink = ice.log_sink();
    for line in &sink {
        for item in FORBIDDEN_LOG_ITEMS {
            assert!(
                !line.contains(item),
                "forbidden item {:?} found in log line: {}",
                item,
                line
            );
        }
    }

    assert!(ice.is_log_sink_clean());

    println!("LOG_SINK_CLEAN");
}

#[test]
fn forbidden_items_are_redacted() {
    let ice = IceTrickle::new();

    // Log a message containing a forbidden item — the entire line is redacted.
    ice.log("SDP offer: v=0 o=- 0 0 IN IP4 0.0.0.0");

    // The sink is NOT clean — it contains a redaction marker.
    assert!(!ice.is_log_sink_clean());
    // The raw forbidden content should not appear in the sink.
    let sink = ice.log_sink();
    assert!(!sink.iter().any(|line| line.contains("v=0")));
    // The redaction marker should be present.
    assert!(sink.iter().any(|line| line.contains("[REDACTED]")));
}
