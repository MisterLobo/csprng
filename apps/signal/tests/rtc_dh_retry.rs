//! Retry-budget exhaustion tears down with zero half-open state
//! (TKT-248c AC5).
//!
//! Proves the ADR-033 Amendment 1 failure handling on the hermetic session
//! double: the pinned budget (5 retries, 1s/2s/4s/8s/16s backoff capped at
//! 32s) is exhausted, the session terminates with its DH private material
//! zeroized, and the table reaps it so zero half-open state remains.

use signal::dh_transport::{
    HandshakeSession, MAX_HANDSHAKE_RETRIES, RetryOutcome, SessionState, SessionTable,
    backoff_for_attempt,
};

#[test]
fn backoff_schedule_matches_pinned_sequence() {
    assert_eq!(
        (1..=5).map(backoff_for_attempt).collect::<Vec<_>>(),
        vec![1, 2, 4, 8, 16]
    );
    println!("AC5 backoff schedule: 1s 2s 4s 8s 16s cap 32s");
}

#[test]
fn retry_exhaustion_terminates_with_zero_half_open() {
    let mut table = SessionTable::new();
    table.insert("sess-1", HandshakeSession::new_half_open(0x9A));
    assert_eq!(table.half_open_count(), 1);

    let mut waits = Vec::new();
    for attempt in 1..=MAX_HANDSHAKE_RETRIES {
        let session = table.get_mut("sess-1").expect("session held");
        match session.record_failure() {
            RetryOutcome::Retrying { wait_secs } => {
                waits.push(wait_secs);
                println!("AC5 attempt {attempt}: retrying after {wait_secs}s");
            }
            RetryOutcome::Terminated => {
                println!("AC5 attempt {attempt}: budget exhausted, session terminated");
            }
        }
    }

    // Terminated: DH private material zeroized at teardown.
    let session = table.get_mut("sess-1").expect("session held");
    assert_eq!(session.state(), SessionState::Terminated);
    assert_eq!(session.failures(), MAX_HANDSHAKE_RETRIES);
    assert_eq!(
        session.dh_priv(),
        &[0u8; 32],
        "dh_priv zeroized on termination"
    );
    assert_eq!(
        waits,
        vec![1, 2, 4, 8],
        "backoff precedes the terminal failure"
    );

    // Reaped: no half-open state survives.
    let reaped = table.reap_terminated();
    assert_eq!(reaped, 1);
    assert_eq!(table.half_open_count(), 0, "zero half-open sessions remain");
    assert!(table.is_empty(), "terminated session reaped from table");
    println!(
        "AC5 teardown: reaped={reaped} half_open={} table_len={}",
        table.half_open_count(),
        table.len(),
    );
}

#[test]
fn terminated_session_stays_terminated() {
    let mut session = HandshakeSession::new_half_open(0x3D);
    for _ in 0..MAX_HANDSHAKE_RETRIES {
        session.record_failure();
    }
    assert_eq!(session.state(), SessionState::Terminated);
    // Further failures cannot resurrect it.
    assert_eq!(session.record_failure(), RetryOutcome::Terminated);
    assert_eq!(session.state(), SessionState::Terminated);
    println!("AC5 terminal state is sticky: further failures stay terminated");
}
