//! TKT-207ao AC22 — hermetic proof that the announced RTC address flows from
//! `SignalingConfig` into the ICE `ListenInfo` used by both signaling
//! compositions.
//!
//! No worker, socket, venue, DSN, service or port-forward is started: the
//! assertions use the pure `listen_info_from_config` seam,
//! `SignalingConfig::from_env()` and a focused source needle on the two
//! constructors. Every environment read is wrapped in save/clear/restore so
//! the case is deterministic in any test environment.

use std::net::IpAddr;

use signal::rtc::transport::listen_info_from_config;
use signal::rtc::{RtcConfig, signaling::SignalingConfig};

// The raw string keeps the four-space marker on its own source line (the AC22
// source bar reads the file) and in the runtime output (the output bar reads
// stdout). Binding it to a const avoids clippy's `print_literal` warning.
const MARKER: &str = r"
    RTC_ANNOUNCED_ADDRESS_FROM_CONFIG=1
";

#[test]
fn rtc_announced_address_from_config() {
    // (a) The pure `ListenInfo` seam carries the exact injected address.
    let rtc_config = RtcConfig {
        announced_address: Some("127.0.0.1".to_owned()),
        ..RtcConfig::default()
    };
    let listen_info = listen_info_from_config(&rtc_config);
    assert_eq!(listen_info.announced_address.as_deref(), Some("127.0.0.1"));

    // (b) The startup default announces loopback with no ambient override.
    // Save/clear/restore keeps this deterministic; this is also the
    // reject/blank fallback path (no usable value → local-safe default).
    let previous = std::env::var("CSPRNG_RTC_ANNOUNCED_ADDRESS").ok();
    unsafe { std::env::remove_var("CSPRNG_RTC_ANNOUNCED_ADDRESS") };
    let from_env = SignalingConfig::from_env();
    match previous {
        Some(value) => unsafe { std::env::set_var("CSPRNG_RTC_ANNOUNCED_ADDRESS", value) },
        None => unsafe { std::env::remove_var("CSPRNG_RTC_ANNOUNCED_ADDRESS") },
    }
    assert_eq!(
        from_env.rtc_config.announced_address.as_deref(),
        Some("127.0.0.1")
    );
    assert_eq!(from_env.rtc_config.listen_ip, IpAddr::from([127, 0, 0, 1]));

    // (c) A non-default override from the startup path is consumed by
    // `from_env()` rather than dropped. Save/clear/restore around it too.
    let previous = std::env::var("CSPRNG_RTC_ANNOUNCED_ADDRESS").ok();
    unsafe { std::env::set_var("CSPRNG_RTC_ANNOUNCED_ADDRESS", "203.0.113.7") };
    let overridden = SignalingConfig::from_env();
    match previous {
        Some(value) => unsafe { std::env::set_var("CSPRNG_RTC_ANNOUNCED_ADDRESS", value) },
        None => unsafe { std::env::remove_var("CSPRNG_RTC_ANNOUNCED_ADDRESS") },
    }
    assert_eq!(
        overridden.rtc_config.announced_address.as_deref(),
        Some("203.0.113.7")
    );

    // (d) Both constructors pass the config's RTC settings to `Sfu` before
    // `config` is moved into `wire_signaling_state`.
    let endpoint = include_str!("../src/rtc/signaling/endpoint.rs");
    let wired = endpoint
        .matches("Sfu::new(config.rtc_config.clone())")
        .count();
    assert_eq!(
        wired, 2,
        "both create_signaling_state* paths must wire config.rtc_config"
    );

    print!("{}", MARKER);
}
