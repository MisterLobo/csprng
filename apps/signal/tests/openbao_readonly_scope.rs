//! Readonly-surface pin (TKT-133, backend-qa owned negative policy test
//! lives with policy provisioning — this file only pins the *client* API
//! shape, no live server).
//!
//! The Signal OpenBao module (`src/auth/openbao.rs`) must expose exactly:
//! KVv2 read (+ read_optional), TRK metadata probe, Transit HMAC datum op,
//! the env constructor, and — since TKT-138 — the single pinned assertion
//! HMAC-key export. Plaintext-returning, mutating, or admin call shapes
//! beyond that one allowlisted export must not appear in `apps/signal/src`
//! at all, so a reviewer grep stays at zero for everything else. This test
//! reads the module source and asserts both directions; it performs no
//! network I/O.

use std::path::PathBuf;

fn module_source() -> String {
    let path = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("src/auth/openbao.rs");
    std::fs::read_to_string(&path).expect("read readonly OpenBao module source")
}

#[test]
fn exposes_exactly_the_readonly_surface() {
    let src = module_source();
    for allowed in [
        "pub fn from_env_with_token",
        "pub async fn kv_read",
        "pub async fn kv_read_optional",
        "pub async fn trk_metadata",
        "pub async fn hmac",
        // TKT-138 PLANNED surface change (expected, not a regression): the
        // single pinned assertion-HMAC-key export.
        "pub async fn export_hmac_key",
    ] {
        assert!(
            src.contains(allowed),
            "readonly surface missing expected API: {allowed}"
        );
    }
}

#[test]
fn export_call_shape_allowlisted_once_for_tkt138() {
    // TKT-138 PLANNED surface change (expected, not a regression): the
    // readonly client exports the ONE dedicated assertion HMAC key
    // (`signal-assertion`, `HmacKey`, latest version) so both sides can HMAC
    // locally. Pinned here to exactly one call site with the frozen key
    // type — any second `export_key(` shape fails this test by design.
    let src = module_source();
    assert_eq!(
        src.matches("export_key(").count(),
        1,
        "readonly module must contain exactly the TKT-138 export call"
    );
    assert!(
        src.contains("TransitExportKeyType::HmacKey"),
        "export must be pinned to the HMAC key type"
    );
    assert!(
        src.contains("ASSERTION_KEY_NAME"),
        "export must be pinned to the frozen assertion key name"
    );
}

#[test]
fn contains_no_admin_or_plaintext_call_shapes() {
    let src = module_source();
    // Call-shaped denylist: each pattern requires the call paren so prose
    // discussion cannot trip it, and the module itself never needs these.
    // NOTE: this denylist lives in `tests/`, not `src/`, precisely so a
    // reviewer grep over `apps/signal/src` reports zero hits.
    // NOTE (TKT-138): `export_key(` is deliberately ABSENT from this list —
    // the single pinned assertion-key export is allowlisted in
    // `export_call_shape_allowlisted_once_for_tkt138` above instead.
    for forbidden in [
        ".decrypt(",
        ".encrypt(",
        "create_key(",
        "delete_key(",
        "rotate_key(",
        "update_key(",
        "import_key(",
        "backup_key(",
        "restore_key(",
        "rewrap(",
        "data_key(",
        "batch_decrypt(",
        "batch_encrypt(",
        ".sign(",
        ".verify(",
        ".sys(",
        "wrapping_key(",
        "unwrap(",
        "mount(",
        "unseal(",
    ] {
        assert!(
            !src.contains(forbidden),
            "readonly module must not contain call shape: {forbidden}"
        );
    }
}
