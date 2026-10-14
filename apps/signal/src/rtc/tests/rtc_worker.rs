//! Bounded worker spawn (TKT-207b AC3).
//!
//! Proves the bound is real: the pool spawns up to `max_workers`, refuses the
//! next spawn with a typed `capacity_exceeded` error, and a refusal leaves the
//! pool exactly as it was (no half-spawned worker, no raised bound). The
//! workers are real mediasoup C++ worker threads.

#[path = "support.rs"]
mod support;

use signal::rtc::{RtcConfig, WorkerPool, WorkerSpawnError};

/// Spawning `max_workers` workers succeeds and the count tracks it.
#[tokio::test(flavor = "multi_thread")]
async fn spawns_up_to_the_bound() {
    let max = 2;
    let pool = WorkerPool::new(support::loopback_config(max));

    assert_eq!(pool.worker_count(), 0, "a fresh pool holds no worker");
    assert_eq!(pool.max_workers(), max, "the bound is the configured one");

    let first = pool.spawn_worker().await.expect("first worker spawns");
    println!("worker_count=1 spawn=ok id={first}");

    let second = pool.spawn_worker().await.expect("second worker spawns");
    println!("worker_count=2 spawn=ok id={second}");

    assert_eq!(pool.worker_count(), max, "both workers are live");
    assert_ne!(first, second, "each worker gets its own id");
    assert_eq!(
        pool.worker_ids().len(),
        max,
        "the pool reports both worker ids"
    );
}

/// The spawn *past* the bound is refused, and refused as a typed error.
#[tokio::test(flavor = "multi_thread")]
async fn over_cap_spawn_is_refused() {
    let max = 1;
    let pool = WorkerPool::new(support::loopback_config(max));

    pool.spawn_worker().await.expect("the one worker spawns");

    let refusal = pool
        .spawn_worker()
        .await
        .expect_err("the spawn past the bound must be refused");

    match &refusal {
        WorkerSpawnError::CapacityExceeded {
            max: seen_max,
            live,
        } => {
            assert_eq!(*seen_max, max, "the refusal names the configured bound");
            assert_eq!(*live, max, "the refusal names the live count");
        }
        other => panic!("expected CapacityExceeded, got {other:?}"),
    }

    println!("over_cap_refused err={refusal}");
    assert!(
        refusal.to_string().contains("capacity_exceeded"),
        "the refusal is self-describing: {refusal}"
    );
    assert_eq!(
        pool.worker_count(),
        max,
        "a refusal must not change the live count"
    );
}

/// The bound is the pool's own count, not the number of handles callers hold:
/// dropping a caller's clone does not free a slot.
#[tokio::test(flavor = "multi_thread")]
async fn caller_dropping_a_handle_does_not_free_a_slot() {
    let max = 1;
    let pool = WorkerPool::new(support::loopback_config(max));

    let worker_id = pool.spawn_worker().await.expect("the one worker spawns");
    let refusal = pool.spawn_worker().await.expect_err("bound is enforced");
    println!("capacity_exceeded live={}", pool.worker_count());

    {
        let handle = pool.worker(worker_id).expect("worker is in the pool");
        drop(handle);
    }

    let still_refused = pool
        .spawn_worker()
        .await
        .expect_err("the pool still owns the worker, so the bound still applies");
    assert_eq!(
        still_refused, refusal,
        "dropping a caller's clone must not raise the pool's own bound"
    );
    assert_eq!(pool.worker_count(), max, "still exactly at the bound");
}

/// Two pools do not share a bound, so the cap is per-SFU and not global.
#[tokio::test(flavor = "multi_thread")]
async fn the_bound_is_per_pool() {
    let first = WorkerPool::new(support::loopback_config(1));
    let second = WorkerPool::new(support::loopback_config(1));

    first.spawn_worker().await.expect("pool one spawns");
    second
        .spawn_worker()
        .await
        .expect("pool two spawns independently");

    assert!(
        first.spawn_worker().await.is_err(),
        "pool one is still at its own bound"
    );
    assert!(
        second.spawn_worker().await.is_err(),
        "pool two is still at its own bound"
    );
    println!(
        "worker_count={} per_pool_bound=enforced",
        first.worker_count() + second.worker_count()
    );
}

/// Concurrent spawns against `max_workers = 1`: exactly one succeeds, the rest
/// are refused with `CapacityExceeded`, and the live count never exceeds the
/// bound. This is the regression test for the TOCTOU over-spawn defect.
#[tokio::test(flavor = "multi_thread")]
async fn concurrent_spawn_respects_the_bound() {
    let max = 1;
    let pool = std::sync::Arc::new(WorkerPool::new(support::loopback_config(max)));

    let mut handles = Vec::new();
    for _ in 0..4 {
        let pool = std::sync::Arc::clone(&pool);
        handles.push(tokio::spawn(async move { pool.spawn_worker().await }));
    }

    let mut oks = 0;
    let mut capacity_refusals = 0;
    for handle in handles {
        match handle.await.expect("task panicked") {
            Ok(_) => oks += 1,
            Err(WorkerSpawnError::CapacityExceeded { .. }) => capacity_refusals += 1,
            Err(other) => panic!("unexpected error: {other:?}"),
        }
    }

    assert_eq!(oks, 1, "exactly one spawn must succeed");
    assert_eq!(capacity_refusals, 3, "the rest must be refused");
    assert_eq!(
        pool.worker_count(),
        max,
        "the live count must never exceed the bound"
    );
    println!(
        "over_cap_refused concurrent_spawn oks={oks} capacity_refusals={capacity_refusals} worker_count={}",
        pool.worker_count()
    );
    assert_eq!(
        pool.worker_ids().len(),
        max,
        "the pool holds exactly one worker"
    );
}

/// Port ranges are disjoint per slot, which is what lets co-located workers
/// coexist without contending for a port.
#[test]
fn worker_slots_get_disjoint_port_ranges() {
    let config = RtcConfig {
        max_workers: 4,
        ..RtcConfig::default()
    };

    let ranges: Vec<_> = (0..4)
        .map(|slot| config.port_range_for_slot(slot).expect("slot has a range"))
        .collect();

    for (index, range) in ranges.iter().enumerate() {
        println!(
            "slot={index} rtc_port_range={}..={}",
            range.start(),
            range.end()
        );
    }

    for (left_index, left) in ranges.iter().enumerate() {
        for (right_index, right) in ranges.iter().enumerate().skip(left_index + 1) {
            assert!(
                left.end() < right.start() || right.end() < left.start(),
                "slots {left_index} and {right_index} overlap: {left:?} / {right:?}"
            );
        }
    }
}

/// A range that would run past `u16::MAX` is refused rather than truncated.
#[test]
fn port_range_exhaustion_is_reported_not_truncated() {
    // Slot 0 spans 64000..=64999, which fits inside `u16` (65535). Slot 1 would
    // span 65000..=65999, which does not, and must be reported as `None`
    // instead of being silently truncated to 65000..=65535 — a truncated range
    // would silently overlap the range of whatever worker owns the tail.
    let config = RtcConfig {
        max_workers: 4,
        rtc_port_base: 64_000,
        rtc_port_stride: 1_000,
        rtc_port_span: 999,
        ..RtcConfig::default()
    };

    assert_eq!(
        config.port_range_for_slot(0),
        Some(64_000..=64_999),
        "slot 0 fits inside u16"
    );
    assert!(
        config.port_range_for_slot(1).is_none(),
        "slot 1 does not fit and must be refused"
    );
    println!(
        "slot=0 range={:?} slot=1 range={:?}",
        config.port_range_for_slot(0),
        config.port_range_for_slot(1)
    );
}

/// A refused port-range lookup must not consume a slot. This is the regression
/// test for the reservation leak: the reservation used to be taken *before* the
/// port range was validated, so the `?` on an exhausted range returned early
/// with the slot still held and every such failure permanently shrank the pool.
#[tokio::test(flavor = "multi_thread")]
async fn a_failed_port_range_lookup_does_not_leak_a_slot() {
    // Slot 0 fits inside `u16` (64000..=64999); slot 1 would run past it
    // (65000..=65999) and is refused. Same geometry as
    // `port_range_exhaustion_is_reported_not_truncated`, so the failure is
    // reachable with a bound as small as 2.
    let config = RtcConfig {
        max_workers: 2,
        rtc_port_base: 64_000,
        rtc_port_stride: 1_000,
        rtc_port_span: 999,
        ..RtcConfig::default()
    };
    let pool = WorkerPool::new(config);

    // Slot 0 is valid, so the first spawn succeeds and occupies it.
    pool.spawn_worker().await.expect("slot 0 has a range");

    let exhausted = pool
        .spawn_worker()
        .await
        .expect_err("slot 1 has no range and must be refused");
    assert!(
        matches!(exhausted, WorkerSpawnError::PortRangeExhausted { slot: 1 }),
        "expected PortRangeExhausted at slot 1, got {exhausted:?}"
    );

    // One live worker and no reservation means capacity 2 still has a free slot,
    // so the next spawn must be refused for the PORT reason again. If the
    // reservation leaked, `occupied` would read 2 and this would come back as
    // CapacityExceeded instead -- which is exactly the defect this test pins.
    let after = pool
        .spawn_worker()
        .await
        .expect_err("slot 1 still has no range");
    assert!(
        matches!(after, WorkerSpawnError::PortRangeExhausted { slot: 1 }),
        "a leaked reservation would surface here as CapacityExceeded; got {after:?}"
    );

    println!(
        "port_range_exhausted_no_leak slot=1 refusals=2 worker_count={}",
        pool.worker_count()
    );
    assert_eq!(
        pool.worker_count(),
        1,
        "neither refusal may add or consume a worker slot"
    );
}
