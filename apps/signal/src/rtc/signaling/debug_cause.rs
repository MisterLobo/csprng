//! Hermetic DEBUG=1 cause logging seams (TKT-412).
//!
//! This module is deliberately free of environment reads, clocks and IO at
//! the seam boundary: `DEBUG` and `LOCO_ENV` are read once at the composition
//! root (`src/bin/main.rs`), the pure functions below take plain booleans,
//! and the startup boolean is carried to every call site through
//! [`install_startup_debug_enabled`] / [`startup_debug_enabled`]. No code
//! under `apps/signal/src/rtc/**` re-reads an environment variable here.
//!
//! `Backtrace::force_capture()` is `std` — no `tracing-error`, `anyhow` or
//! third-party backtrace crate is adopted. The capture happens only on the
//! enabled path.

use std::fmt::Display;
use std::sync::atomic::{AtomicBool, Ordering};

use super::room_lifecycle::RoomLifecycleError;

/// The startup-carried switch. Written once by the composition root before
/// any listener, relay, consumer or subscriber starts; read as a plain
/// boolean by call sites thereafter.
static STARTUP_DEBUG_ENABLED: AtomicBool = AtomicBool::new(false);

/// Install the boolean computed by `signal_debug_enabled` at startup.
///
/// This is the only mutation of the switch. It is not an environment read or
/// a re-evaluation of the gate: the composition root has already done both.
pub fn install_startup_debug_enabled(enabled: bool) {
    STARTUP_DEBUG_ENABLED.store(enabled, Ordering::Relaxed);
}

/// The startup boolean, carried to a call site without a second gate check.
#[must_use]
pub fn startup_debug_enabled() -> bool {
    STARTUP_DEBUG_ENABLED.load(Ordering::Relaxed)
}

/// Pure mirror of the `DEBUG == "1"` gate. The composition root is the only
/// caller; every helper under `rtc/**` consumes the resulting boolean.
#[must_use]
pub fn signal_debug_enabled(debug_flag: bool) -> bool {
    debug_flag
}

/// The filter directive: `RUST_LOG` wins verbatim; with the switch on the
/// fallback maximizes useful signal/`rtc` output; otherwise stay quiet.
#[must_use]
pub fn debug_filter_directive(debug_flag: bool, rust_log: Option<&str>) -> String {
    match rust_log {
        Some(directive) => directive.to_owned(),
        None if debug_flag => "debug,signal=trace".to_owned(),
        None => "info".to_owned(),
    }
}

/// Fail-closed boot guard. Raw causes and stacks are diagnosis tools, never
/// production telemetry: only `(true, true)` refuses boot.
#[must_use]
pub fn debug_fatal_reason(debug_flag: bool, is_production: bool) -> Option<&'static str> {
    match (debug_flag, is_production) {
        (true, true) => Some(
            "FATAL: DEBUG=1 is forbidden in production; raw error causes and stacks must never ship",
        ),
        _ => None,
    }
}

/// Emit exactly one DEBUG record with the closed `site` token, the raw
/// `Display` of the underlying error, and a structured `stack` captured on
/// the enabled path only. `target`, `file` and `line` come from tracing's
/// own event metadata — the helper invents none of them.
pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool) {
    if !debug_enabled {
        return;
    }
    let stack = std::backtrace::Backtrace::force_capture();
    tracing::error!(%site, cause = %err, stack = %stack, root_cause = "LIVE_SESSION_ROOT_CAUSE");
}

/// Emit exactly one DEBUG record carrying a closed live-session stage token
/// as the structured `live_session_stage` field (TKT-412 R12/R13).
///
/// The boolean is the same startup-carried value consumed by [`debug_cause`]:
/// no environment is read here and nothing is captured when it is false. Each
/// indicator marks one stage of the join → room → peers → presence →
/// leave/disconnect progression; the `_FAILED` counterparts are paired at the
/// call site with a [`debug_cause`] carrying the raw underlying error.
pub fn live_session_stage(token: &'static str, debug_enabled: bool) {
    if !debug_enabled {
        return;
    }
    tracing::debug!(live_session_stage = %token);
}

/// Display adapter for the one disclosed redaction exception (TKT-412 R8 /
/// R5a). `PeerNotInRoom` embeds room/peer ids, which may resolve to
/// participant PII: the raw variant is kept, only that substring becomes
/// `<redacted>`. Every other variant is rendered byte-for-byte by its own
/// `Display`.
pub struct RedactedRoomError<'a>(pub &'a RoomLifecycleError);

impl Display for RedactedRoomError<'_> {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self.0 {
            RoomLifecycleError::PeerNotInRoom { .. } => {
                f.write_str("peer_not_in_room: <redacted>/<redacted>")
            }
            other => write!(f, "{other}"),
        }
    }
}
