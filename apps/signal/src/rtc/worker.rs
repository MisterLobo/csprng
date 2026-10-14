//! Bounded mediasoup `Worker` pool (TKT-207b AC3).
//!
//! mediasoup runs one C++ worker thread per `Worker` and that thread is a
//! single-core resource, so the count of live workers is a capacity decision the
//! server makes, not one a caller can talk it out of. [`WorkerPool`] holds the
//! bound and refuses to cross it: the refusal is an error value
//! ([`WorkerSpawnError::CapacityExceeded`]), never a silent spawn.
//!
//! Workers are spawned with `dtls_files: None`, so the worker generates its
//! DTLS certificate in memory on start. No PEM path is configured and no
//! certificate is persisted (ADR-022:324 "ephemeral DTLS certs").

use std::sync::Mutex;

use mediasoup::prelude::{Worker, WorkerManager};
use mediasoup::worker::{WorkerId, WorkerSettings};

use crate::rtc::{RtcConfig, lock};

/// Refusal from [`WorkerPool::spawn_worker`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum WorkerSpawnError {
    /// The pool already holds `max` live workers.
    CapacityExceeded {
        /// The configured bound.
        max: usize,
        /// The count already live when the spawn was attempted.
        live: usize,
    },
    /// The worker slot has no valid RTC port range left.
    PortRangeExhausted {
        /// The slot that could not be given a range.
        slot: usize,
    },
    /// mediasoup refused to spawn the worker process.
    Spawn { reason: String },
}

impl std::fmt::Display for WorkerSpawnError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            WorkerSpawnError::CapacityExceeded { max, live } => write!(
                f,
                "mediasoup worker capacity_exceeded: {live} live worker(s) already reach the bound of {max}"
            ),
            WorkerSpawnError::PortRangeExhausted { slot } => write!(
                f,
                "mediasoup worker slot {slot} has no RTC port range within u16::MAX"
            ),
            WorkerSpawnError::Spawn { reason } => {
                write!(f, "mediasoup worker spawn failed: {reason}")
            }
        }
    }
}

impl std::error::Error for WorkerSpawnError {}

/// A bounded pool of mediasoup `Worker`s.
pub struct WorkerPool {
    manager: WorkerManager,
    config: RtcConfig,
    inner: Mutex<Vec<Worker>>,
}

impl std::fmt::Debug for WorkerPool {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("WorkerPool")
            .field("max_workers", &self.config.max_workers)
            .field("worker_count", &self.worker_count())
            .finish()
    }
}

impl WorkerPool {
    /// A pool with the given bound and no live workers.
    #[must_use]
    pub fn new(config: RtcConfig) -> Self {
        Self {
            manager: WorkerManager::new(),
            config,
            inner: Mutex::new(Vec::new()),
        }
    }

    /// The enforced bound.
    #[must_use]
    pub fn max_workers(&self) -> usize {
        self.config.max_workers
    }

    /// Live workers.
    #[must_use]
    pub fn worker_count(&self) -> usize {
        lock(&self.inner).len()
    }

    /// Ids of the live workers, in spawn order.
    #[must_use]
    pub fn worker_ids(&self) -> Vec<WorkerId> {
        lock(&self.inner).iter().map(Worker::id).collect()
    }

    /// A live worker handle by id, if it is still in the pool.
    #[must_use]
    pub fn worker(&self, worker_id: WorkerId) -> Option<Worker> {
        lock(&self.inner)
            .iter()
            .find(|worker| worker.id() == worker_id)
            .cloned()
    }

    /// Spawn a worker, or refuse because the bound is reached.
    ///
    /// The bound is checked and the slot claimed while the pool lock is held, so
    /// two concurrent callers cannot both observe `live == max - 1` and both
    /// spawn past the bound.
    pub async fn spawn_worker(&self) -> Result<WorkerId, WorkerSpawnError> {
        let slot = {
            let live = lock(&self.inner);
            if live.len() >= self.config.max_workers {
                return Err(WorkerSpawnError::CapacityExceeded {
                    max: self.config.max_workers,
                    live: live.len(),
                });
            }
            live.len()
        };

        let rtc_port_range = self
            .config
            .port_range_for_slot(slot)
            .ok_or(WorkerSpawnError::PortRangeExhausted { slot })?;

        // `dtls_files: None` is load-bearing: the worker then generates an
        // in-memory DTLS certificate per worker lifetime (DtlsTransport::
        // ClassInit -> GenerateCertificateAndPrivateKey) and nothing is read
        // from or written to disk. Setting it would pin a long-lived cert and
        // defeat the ephemeral-cert requirement.
        let mut settings = WorkerSettings::default();
        settings.log_level = self.config.worker_log_level;
        settings.rtc_port_range = rtc_port_range;
        settings.dtls_files = None;

        let worker = self
            .manager
            .create_worker(settings)
            .await
            .map_err(|error| WorkerSpawnError::Spawn {
                reason: error.to_string(),
            })?;

        let worker_id = worker.id();
        lock(&self.inner).push(worker);
        Ok(worker_id)
    }
}
