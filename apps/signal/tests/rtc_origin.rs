//! AC4 — `Origin` allowlist fails closed.
//!
//! Pass bar: `cargo test -p signal --test rtc_origin -- --nocapture` exits 0,
//! its output contains the exact lines `ORIGIN_DROP_MISSING`, `ORIGIN_DROP_NON_ALLOWLISTED`,
//! and `ORIGIN_DROP_NATIVE_NO_ORIGIN`.

use signal::rtc::signaling::origin::OriginAllowlist;

#[test]
fn origin_drop_missing() {
    let mut allowed = std::collections::HashSet::new();
    allowed.insert("https://example.com".to_string());
    let allowlist = OriginAllowlist::new(allowed);

    // Missing Origin header → drop.
    let result = allowlist.check(None);
    assert!(result.is_err());

    println!("ORIGIN_DROP_MISSING");
}

#[test]
fn origin_drop_non_allowlisted() {
    let mut allowed = std::collections::HashSet::new();
    allowed.insert("https://example.com".to_string());
    let allowlist = OriginAllowlist::new(allowed);

    // Non-allowlisted Origin → drop.
    let result = allowlist.check(Some("https://evil.com"));
    assert!(result.is_err());

    println!("ORIGIN_DROP_NON_ALLOWLISTED");
}

#[test]
fn origin_drop_native_no_origin() {
    // Native clients get no bypass: a ticket-alone connection without an
    // allowlisted Origin is dropped. A native client presents an allowlisted
    // Origin value via its handshake headers.
    let mut allowed = std::collections::HashSet::new();
    allowed.insert("https://native-app.example.com".to_string());
    let allowlist = OriginAllowlist::new(allowed);

    // Native client with no Origin → dropped.
    let result = allowlist.check(None);
    assert!(result.is_err());

    // Native client with allowlisted Origin → accepted.
    let result = allowlist.check(Some("https://native-app.example.com"));
    assert!(result.is_ok());

    println!("ORIGIN_DROP_NATIVE_NO_ORIGIN");
}
