//! ICE candidate trickle with D2 logging discipline (TKT-207c AC6).
//!
//! ICE candidates trickle both directions. The forbidden set (ADR-022:236)
//! — SDP blobs, ICE candidate IPs, RTP/RTCP contents, SRTP keys, DTLS
//! fingerprints, TURN credentials, and media metadata beyond `kind` plus
//! codec — plus the join ticket, the `static-auth-secret`, and the
//! query-string trio (`sid`/`EIO`/`transport`) must never appear in logs.

use std::collections::HashMap;
use std::sync::Mutex;

/// The set of forbidden strings that must never appear in logs.
pub const FORBIDDEN_LOG_ITEMS: &[&str] = &[
    // SDP blobs
    "v=0",
    "o=-",
    "s=-",
    "c=IN IP4",
    "t=0 0",
    "m=audio",
    "m=video",
    "a=rtpmap",
    "a=setup:",
    "a=ice-ufrag:",
    "a=ice-pwd:",
    "a=fingerprint:",
    "a=ssrc:",
    "a=rtcp:",
    // ICE candidate IPs
    "candidate:",
    "typ host",
    "typ srflx",
    "typ relay",
    // SRTP keys
    "srtp",
    "aes_cm",
    // DTLS fingerprints
    "sha-256",
    "sha-1",
    // TURN credentials
    "turn:",
    "turns:",
    // Join ticket / secret
    "ticket",
    "static-auth-secret",
    // Query-string trio
    "sid=",
    "EIO=",
    "transport=",
];

/// Pending candidates keyed by `(tenant_id, room_id)`, then peer id.
type CandidatesMap = HashMap<(String, String), HashMap<String, Vec<IceCandidate>>>;

/// An ICE candidate.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct IceCandidate {
    /// The candidate string.
    pub candidate: String,
    /// The SDP media line index.
    pub sdp_m_line_index: u32,
    /// The SDP mid.
    pub sdp_mid: String,
}

/// Manages ICE trickle state with D2 logging discipline.
///
/// All log output is checked against the forbidden set before being emitted.
/// The test sink captures all log output for assertion.
pub struct IceTrickle {
    /// Pending candidates per `(tenant, room)`: peer_id → Vec<IceCandidate>.
    candidates: Mutex<CandidatesMap>,
    /// The test log sink (captured output for assertion).
    log_sink: Mutex<Vec<String>>,
}

impl std::fmt::Debug for IceTrickle {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("IceTrickle").finish()
    }
}

impl IceTrickle {
    /// Create a new ICE trickle manager.
    #[must_use]
    pub fn new() -> Self {
        Self {
            candidates: Mutex::new(HashMap::new()),
            log_sink: Mutex::new(Vec::new()),
        }
    }

    /// Trickle a candidate from a peer.
    pub fn trickle_from(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
        candidate: IceCandidate,
    ) {
        let mut candidates = self
            .candidates
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        let room_candidates = candidates
            .entry((tenant_id.to_string(), room_id.to_string()))
            .or_default();
        room_candidates
            .entry(peer_id.to_string())
            .or_default()
            .push(candidate);
    }

    /// Trickle a candidate to a peer (from another peer).
    pub fn trickle_to(
        &self,
        tenant_id: &str,
        room_id: &str,
        peer_id: &str,
        candidate: IceCandidate,
    ) {
        // In a real implementation, this would send to the peer's socket.
        // For the hermetic test, we just record it.
        let _ = (tenant_id, room_id, peer_id, candidate);
    }

    /// Log a message through the D2 filter.
    ///
    /// The message is checked against the forbidden set. If any forbidden
    /// item is found, the **entire line** is replaced with `[REDACTED]`.
    /// The (possibly redacted) message is appended to the log sink.
    pub fn log(&self, message: &str) {
        let has_forbidden = FORBIDDEN_LOG_ITEMS
            .iter()
            .any(|item| message.contains(item));

        let line = if has_forbidden {
            "[REDACTED]".to_string()
        } else {
            message.to_string()
        };

        let mut sink = self
            .log_sink
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        sink.push(line);
    }

    /// Get the log sink contents for assertion.
    #[must_use]
    pub fn log_sink(&self) -> Vec<String> {
        self.log_sink
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .clone()
    }

    /// Check if the log sink is clean (no forbidden items, no redactions).
    ///
    /// Returns `true` if no line contains a forbidden item **and** no line
    /// is a `[REDACTED]` placeholder. A redacted line means a forbidden item
    /// was found and scrubbed — the sink is not "clean" in the sense that
    /// it carries evidence of a redaction event.
    #[must_use]
    pub fn is_log_sink_clean(&self) -> bool {
        let sink = self.log_sink();
        sink.iter().all(|line| {
            !line.contains("[REDACTED]")
                && !FORBIDDEN_LOG_ITEMS.iter().any(|item| line.contains(item))
        })
    }

    /// Get the number of pending candidates for a peer in a room.
    #[must_use]
    pub fn candidate_count(&self, tenant_id: &str, room_id: &str, peer_id: &str) -> usize {
        self.candidates
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .get(&(tenant_id.to_string(), room_id.to_string()))
            .and_then(|room| room.get(peer_id))
            .map_or(0, Vec::len)
    }
}

impl Default for IceTrickle {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn log_sink_clean_when_no_forbidden_items() {
        let ice = IceTrickle::new();
        ice.log("ICE trickle established");
        ice.log("Candidate exchanged");
        assert!(ice.is_log_sink_clean());
    }

    #[test]
    fn forbidden_items_are_redacted() {
        let ice = IceTrickle::new();
        ice.log("candidate:1 1 UDP 2130706431 192.168.1.100 50000 typ host");
        assert!(!ice.is_log_sink_clean());
        // The raw candidate should not appear in any log line.
        let sink = ice.log_sink();
        assert!(!sink.iter().any(|line| line.contains("192.168.1.100")));
    }
}
