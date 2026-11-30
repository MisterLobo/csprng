//! Shared harness for the TKT-207b SFU-core suites.
//!
//! Every suite drives a **real** mediasoup worker: the whole point of these
//! tests is that the C++ worker, its DTLS certificate generation, and its
//! router-scoped producer table are exercised, not modelled. The doubles that
//! live in `dh_transport.rs` are for the DH channel; the SFU core is not
//! hermetic and must not pretend to be.
//!
//! `RtcConfig::default()` binds the RTC port range 10000..=59999 and
//! `0.0.0.0`, which is what a deployed signal pod does. The tests below share
//! that range; mediasoup picks a free port per transport, so concurrent suites
//! do not collide on the single port they actually open.

use std::net::IpAddr;

use signal::rtc::RtcConfig;

/// A configuration bound to loopback, so tests never listen on a routable
/// address.
#[must_use]
pub fn loopback_config(max_workers: usize) -> RtcConfig {
    RtcConfig {
        max_workers,
        listen_ip: IpAddr::from([127, 0, 0, 1]),
        announced_address: None,
        ..RtcConfig::default()
    }
}
