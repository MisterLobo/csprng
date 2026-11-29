//! Hermetic proof that the announced RTC address flows from `SignalingConfig`
//! into the ICE `ListenInfo` used by both signaling compositions (TKT-207ao).
//!
//! No worker, socket, venue or service is started: the assertions use the pure
//! `listen_info_from_config` seam, `SignalingConfig::from_env()` and a focused
//! source needle on the two constructors.

use std::net::IpAddr;

use crate::rtc::RtcConfig;
use crate::rtc::signaling::SignalingConfig;
use crate::rtc::transport::listen_info_from_config;

#[test]
#[allow(non_snake_case)]
fn RTC_ANNOUNCED_ADDRESS_FROM_CONFIG() {
    // (a) The pure `ListenInfo` seam carries the exact announced address.
    let rtc_config = RtcConfig {
        announced_address: Some("127.0.0.1".to_owned()),
        ..RtcConfig::default()
    };
    let listen_info = listen_info_from_config(&rtc_config);
    assert_eq!(listen_info.announced_address.as_deref(), Some("127.0.0.1"));

    // (b) The startup default announces loopback with no ambient override.
    // Save/clear/restore keeps this deterministic in any test environment.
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

    // (c) Both constructors pass the config's RTC settings to `Sfu` before
    // `config` is moved into `wire_signaling_state`.
    let endpoint = include_str!("../signaling/endpoint.rs");
    let wired = endpoint
        .matches("Sfu::new(config.rtc_config.clone())")
        .count();
    assert_eq!(
        wired, 2,
        "both create_signaling_state* paths must wire config.rtc_config"
    );

    println!("    RTC_ANNOUNCED_ADDRESS_FROM_CONFIG=1");
}
