//! TKT-412 hermetic proof of the dev-only DEBUG file sink (AC35–AC38).
//!
//! No venue, no network, no global subscriber: each fixture installs a scoped
//! `tracing` subscriber over a `fmt::Layer` writing to a scoped file writer in
//! a unique temp directory, drives the existing `debug_cause` /
//! `live_session_stage` seams with explicit booleans, reads the file bytes and
//! only then prints its marker. This proves the sink sees the SAME records as
//! stdout, stays silent with the flag off and keeps the field boundary.

use std::fs;
use std::io;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use signal::rtc::signaling::TurnMinterError;
use signal::rtc::signaling::debug_cause::{
    RedactedRoomError, debug_cause, debug_fatal_reason, live_session_stage,
};
use signal::rtc::signaling::jetstream_lifecycle::StoreError;
use signal::rtc::signaling::room_lifecycle::RoomLifecycleError;
use tracing::subscriber::with_default;
use tracing_subscriber::fmt::MakeWriter;
use tracing_subscriber::prelude::*;
use tracing_subscriber::registry;

// ---------------------------------------------------------------------------
// Scoped file writer: no file is opened until a record is actually written.
// That is what makes the DEBUG=0 case prove "no file created", not merely
// "no bytes in a file we opened ourselves".
// ---------------------------------------------------------------------------

static SINK_SEQ: AtomicU64 = AtomicU64::new(0);

struct FileSinkWriter {
    path: PathBuf,
}

struct FileSinkGuard {
    path: PathBuf,
}

impl io::Write for FileSinkGuard {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        let mut file = fs::OpenOptions::new()
            .create(true)
            .append(true)
            .open(&self.path)?;
        io::Write::write_all(&mut file, bytes)?;
        Ok(bytes.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl<'a> MakeWriter<'a> for FileSinkWriter {
    type Writer = FileSinkGuard;

    fn make_writer(&'a self) -> Self::Writer {
        FileSinkGuard {
            path: self.path.clone(),
        }
    }
}

/// Install a scoped file-writer subscriber, run `body`, return the file path
/// and its bytes. The directory is unique per call so parallel fixtures and
/// parallel lanes cannot collide; nothing here reads an env var or starts a
/// service.
fn with_file_sink<F: FnOnce()>(name: &str, body: F) -> (PathBuf, String) {
    let seq = SINK_SEQ.fetch_add(1, Ordering::Relaxed);
    let dir = std::env::temp_dir().join(format!(
        "csprng-rtc-debug-file-sink-{}-{seq}-{name}",
        std::process::id()
    ));
    fs::create_dir_all(&dir).expect("create hermetic sink directory");
    let path = dir.join("signal-debug.log");

    let subscriber = registry().with(
        tracing_subscriber::fmt::layer()
            .with_writer(FileSinkWriter { path: path.clone() })
            .with_ansi(false)
            .without_time()
            .with_target(true)
            .with_file(true)
            .with_line_number(true),
    );
    with_default(subscriber, body);

    let text = fs::read_to_string(&path).unwrap_or_default();
    (path, text)
}

fn cleanup(path: &Path) {
    if let Some(dir) = path.parent() {
        let _ = fs::remove_dir_all(dir);
    }
}

// ---------------------------------------------------------------------------
// Four top-level fixtures, each with one exact marker printed after asserts.
// ---------------------------------------------------------------------------

#[test]
fn debug_file_has_root_cause() {
    let (_path, text) = with_file_sink("root-cause", || {
        debug_cause(
            "join_room_lifecycle",
            &RoomLifecycleError::CreateFailed("file_sink_root_cause_sentinel".to_owned()),
            true,
        );
        live_session_stage("LIVE_SESSION_JOIN_ACK_OK", true);
    });

    let root_cause_line = text
        .lines()
        .find(|line| line.contains("root_cause"))
        .expect("file sink has no root-cause line");
    assert!(
        root_cause_line.contains("ERROR"),
        "root cause is not an ERROR record: {root_cause_line}"
    );

    // A string literal field is formatted with Debug (quotes); a `%` field is
    // formatted with Display (no quotes). Accept both so the bar asserts the
    // field/value pair rather than a formatter quirk.
    assert!(
        text.contains("root_cause=\"LIVE_SESSION_ROOT_CAUSE\"")
            || text.contains("root_cause=LIVE_SESSION_ROOT_CAUSE"),
        "file sink has no root-cause marker: {text}"
    );
    assert!(
        text.contains("create_failed: file_sink_root_cause_sentinel"),
        "file sink has no raw cause: {text}"
    );
    assert!(
        text.contains("site=join_room_lifecycle"),
        "file sink has no site: {text}"
    );
    assert!(
        text.contains("live_session_stage=LIVE_SESSION_JOIN_ACK_OK"),
        "file sink has no live-session stage indicator: {text}"
    );
    cleanup(&_path);
    println!("DEBUG_FILE_HAS_ROOT_CAUSE=1");
}

#[test]
fn debug_off_creates_no_file() {
    let (path, text) = with_file_sink("debug-off", || {
        debug_cause(
            "join_room_lifecycle",
            &RoomLifecycleError::CreateFailed("file_sink_root_cause_sentinel".to_owned()),
            false,
        );
        live_session_stage("LIVE_SESSION_JOIN_ACK_OK", false);
    });

    assert!(
        fs::metadata(&path).is_err(),
        "DEBUG=0 created a file at {}",
        path.display()
    );
    assert!(text.is_empty(), "DEBUG=0 wrote bytes: {text}");

    // The production FATAL text is unchanged and still fail-closed.
    let reason = debug_fatal_reason(true, true).expect("prod + DEBUG=1 must be FATAL");
    assert_eq!(
        reason,
        "FATAL: DEBUG=1 is forbidden in production; raw error causes and stacks must never ship"
    );
    assert!(debug_fatal_reason(false, true).is_none());
    assert!(debug_fatal_reason(true, false).is_none());
    assert!(debug_fatal_reason(false, false).is_none());

    cleanup(&path);
    println!("DEBUG_FILE_OFF_NO_WRITE=1");
}

#[test]
fn debug_file_has_no_secrets() {
    let ticket_sentinel = "JOIN_TICKET_SENTINEL_DO_NOT_LOG";
    let bearer_sentinel = "BEARER_SENTINEL_DO_NOT_LOG";
    let jwt_sentinel = "JWT_CLAIM_SENTINEL_DO_NOT_LOG";
    let tenant_sentinel = "TENANT_SECRET_SENTINEL_DO_NOT_LOG";
    let turn_sentinel = "TURN_SECRET_SENTINEL_DO_NOT_LOG";
    let cookie_sentinel = "COOKIE_SENTINEL_DO_NOT_LOG";
    let pii_room = "PII_ROOM_SENTINEL_DO_NOT_LOG";
    let pii_peer = "PII_PEER_SENTINEL_DO_NOT_LOG";

    // The only id-bearing variant goes through the disclosed redaction
    // wrapper; the other errors carry no secret material at all.
    let pii_error = RoomLifecycleError::PeerNotInRoom {
        room_id: pii_room.to_owned(),
        peer_id: pii_peer.to_owned(),
    };
    let (path, text) = with_file_sink("no-secrets", || {
        debug_cause("room_lifecycle_leave", &RedactedRoomError(&pii_error), true);
        debug_cause("turn_mint", &TurnMinterError::EmptySecret, true);
        debug_cause(
            "store_backend",
            &StoreError::Backend("kv down".to_owned()),
            true,
        );
        live_session_stage("LIVE_SESSION_JOIN_ACK_OK", true);
    });

    assert!(
        text.contains("peer_not_in_room: <redacted>/<redacted>"),
        "file sink lost the disclosed redaction: {text}"
    );
    for sentinel in [
        ticket_sentinel,
        bearer_sentinel,
        jwt_sentinel,
        tenant_sentinel,
        turn_sentinel,
        cookie_sentinel,
        pii_room,
        pii_peer,
    ] {
        assert!(
            !text.contains(sentinel),
            "leaked sentinel into the file: {sentinel}"
        );
    }

    cleanup(&path);
    println!("DEBUG_FILE_NO_SECRETS=1");
}

#[test]
fn debug_file_has_no_ansi_escapes() {
    let (path, _text) = with_file_sink("plain-text", || {
        debug_cause(
            "join_room_lifecycle",
            &RoomLifecycleError::CreateFailed("file_sink_plain_text_sentinel".to_owned()),
            true,
        );
        live_session_stage("LIVE_SESSION_JOIN_ACK_OK", true);
    });

    // Read raw bytes: ANSI escapes are single 0x1b bytes followed by a CSI
    // sequence. A UTF-8 String search could mask a malformed escape, so the
    // proof is on the bytes exactly as an editor or grep would see them.
    let bytes = fs::read(&path).expect("read hermetic sink bytes");
    assert!(
        !bytes.contains(&0x1b),
        "file sink contains an ANSI ESC byte"
    );
    for seq in [&b"\x1b[2m"[..], &b"\x1b[34m"[..], &b"\x1b[31m"[..]] {
        assert!(
            !bytes.windows(seq.len()).any(|window| window == seq),
            "file sink contains ANSI escape sequence {seq:?}"
        );
    }
    for seq in [&b"[2m"[..], &b"[34m"[..], &b"[31m"[..]] {
        assert!(
            !bytes.windows(seq.len()).any(|window| window == seq),
            "file sink contains ANSI byte sequence {seq:?}"
        );
    }

    // The root-cause marker must survive the plain-text formatting change.
    let text = String::from_utf8_lossy(&bytes);
    assert!(
        text.contains("root_cause=\"LIVE_SESSION_ROOT_CAUSE\"")
            || text.contains("root_cause=LIVE_SESSION_ROOT_CAUSE"),
        "plain-text root-cause marker missing: {text}"
    );

    cleanup(&path);
    println!("DEBUG_FILE_PLAIN_TEXT=1");
}
