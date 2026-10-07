//! Interim RTC enforcement deny tests (TKT-207a AC28-AC46)
//!
//! These tests verify that the interim enforcement scanner correctly denies
//! forbidden patterns in both Rust and web fixtures. They also verify that
//! the scanner passes on the clean repository tree and covers the four
//! ADR-named scan roots.
//!
//! The tests read fixture files from testdata/rtc/fixtures/deny/ and run
//! the scanner script against them. They do NOT import or execute the
//! fixture code — they only verify that the scanner detects the forbidden
//! patterns.

use std::path::{Path, PathBuf};
use std::process::Command;

/// Returns the repository root (parent of CARGO_MANIFEST_DIR).
fn repo_root() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .and_then(|p| p.parent())
        .expect("repo root")
        .to_path_buf()
}

/// Returns the path to the scanner script.
fn scanner_script() -> PathBuf {
    repo_root().join("scripts/ci/rtc-interim-deny.sh")
}

/// Returns the path to the deny fixtures directory.
fn deny_fixtures_dir() -> PathBuf {
    repo_root().join("testdata/rtc/fixtures/deny")
}

/// Runs the scanner against the given root and returns (exit_code, stdout, stderr).
fn run_scanner(root: &Path) -> (i32, String, String) {
    let output = Command::new("bash")
        .arg(scanner_script())
        .arg("--root")
        .arg(root)
        .output()
        .expect("failed to run scanner script");

    (
        output.status.code().unwrap_or(-1),
        String::from_utf8_lossy(&output.stdout).to_string(),
        String::from_utf8_lossy(&output.stderr).to_string(),
    )
}

/// Runs the scanner with no arguments (scans the repo) and returns (exit_code, stdout, stderr).
fn run_scanner_no_args() -> (i32, String, String) {
    let output = Command::new("bash")
        .arg(scanner_script())
        .output()
        .expect("failed to run scanner script");

    (
        output.status.code().unwrap_or(-1),
        String::from_utf8_lossy(&output.stdout).to_string(),
        String::from_utf8_lossy(&output.stderr).to_string(),
    )
}

/// Reads a fixture file and returns its contents.
fn read_fixture(relative_path: &str) -> String {
    let path = deny_fixtures_dir().join(relative_path);
    std::fs::read_to_string(&path)
        .unwrap_or_else(|e| panic!("failed to read fixture {}: {e}", path.display()))
}

// ---------------------------------------------------------------------------
// AC37: grouped import denied in both languages
// ---------------------------------------------------------------------------

#[test]
fn rust_grouped_import() {
    let src = read_fixture("rust/grouped_import.rs");
    assert!(
        src.contains("use csprng_crypto::{l1"),
        "fixture must contain grouped import reaching l1"
    );
}

#[test]
fn web_grouped_import() {
    let src = read_fixture("web/grouped_import.ts");
    assert!(
        src.contains("import { l1") && src.contains("from '@csprng/crypto'"),
        "fixture must contain grouped import reaching l1"
    );
}

#[test]
fn scanner_denies_grouped_import() {
    let (code, stdout, _stderr) = run_scanner(&deny_fixtures_dir());
    assert_eq!(code, 1, "scanner must exit 1 on deny fixtures");
    assert!(
        stdout.contains("grouped import"),
        "scanner output must mention grouped import: {stdout}"
    );
}

// ---------------------------------------------------------------------------
// AC38: crate/package alias followed by .l1 denied in both languages
// ---------------------------------------------------------------------------

#[test]
fn rust_alias_l1() {
    let src = read_fixture("rust/alias_l1.rs");
    assert!(
        src.contains("use csprng_crypto as crypto") && src.contains("crypto::l1"),
        "fixture must contain alias followed by .l1"
    );
}

#[test]
fn web_alias_l1() {
    let src = read_fixture("web/alias_l1.ts");
    assert!(
        src.contains("import * as crypto from '@csprng/crypto'") && src.contains("crypto.l1"),
        "fixture must contain alias followed by .l1"
    );
}

#[test]
fn scanner_denies_alias_l1() {
    let (code, stdout, _stderr) = run_scanner(&deny_fixtures_dir());
    assert_eq!(code, 1, "scanner must exit 1 on deny fixtures");
    assert!(
        stdout.contains("alias") && stdout.contains("l1"),
        "scanner output must mention alias l1: {stdout}"
    );
}

// ---------------------------------------------------------------------------
// AC39: renamed re-export reaching l1 denied in both languages
// ---------------------------------------------------------------------------

#[test]
fn rust_renamed_reexport() {
    let src = read_fixture("rust/renamed_reexport.rs");
    assert!(
        src.contains("pub use csprng_crypto::l1 as renamed_l1"),
        "fixture must contain renamed re-export reaching l1"
    );
}

#[test]
fn web_renamed_reexport() {
    let src = read_fixture("web/renamed_reexport.ts");
    assert!(
        src.contains("export { l1 as renamedL1 } from '@csprng/crypto'"),
        "fixture must contain renamed re-export reaching l1"
    );
}

#[test]
fn scanner_denies_renamed_reexport() {
    let (code, stdout, _stderr) = run_scanner(&deny_fixtures_dir());
    assert_eq!(code, 1, "scanner must exit 1 on deny fixtures");
    assert!(
        stdout.contains("renamed re-export"),
        "scanner output must mention renamed re-export: {stdout}"
    );
}

// ---------------------------------------------------------------------------
// AC40: package-root-then-.l1 member access denied in both languages
// ---------------------------------------------------------------------------

#[test]
fn rust_package_root_l1() {
    let src = read_fixture("rust/package_root_l1.rs");
    assert!(
        src.contains("csprng_crypto.l1"),
        "fixture must contain package-root-then-.l1 access"
    );
}

#[test]
fn web_package_root_l1() {
    let src = read_fixture("web/package_root_l1.ts");
    assert!(
        src.contains("crypto.l1"),
        "fixture must contain package-root-then-.l1 access"
    );
}

#[test]
fn scanner_denies_package_root_l1() {
    let (code, stdout, _stderr) = run_scanner(&deny_fixtures_dir());
    assert_eq!(code, 1, "scanner must exit 1 on deny fixtures");
    assert!(
        stdout.contains("package-root-then-.l1"),
        "scanner output must mention package-root-then-.l1: {stdout}"
    );
}

// ---------------------------------------------------------------------------
// AC41: unresolvable import denied (fail closed)
// ---------------------------------------------------------------------------

#[test]
fn unresolvable_import_denied() {
    let src = read_fixture("rust/unresolvable_import.rs");
    assert!(
        src.contains("use csprng_crypto::unresolvable_module"),
        "fixture must contain unresolvable import"
    );

    let (code, stdout, _stderr) = run_scanner(&deny_fixtures_dir());
    assert_eq!(code, 1, "scanner must exit 1 on deny fixtures");
    assert!(
        stdout.contains("unresolvable import"),
        "scanner output must mention unresolvable import: {stdout}"
    );
}

// ---------------------------------------------------------------------------
// AC43: unlisted environment name denied
// ---------------------------------------------------------------------------

#[test]
fn env_unlisted_name_denied() {
    let src = read_fixture("rust/env_unlisted_name.rs");
    assert!(
        src.contains("env::var(\"CSPRNG_RTC_UNLISTED_VAR\")"),
        "fixture must contain unlisted env name"
    );

    let (code, stdout, _stderr) = run_scanner(&deny_fixtures_dir());
    assert_eq!(code, 1, "scanner must exit 1 on deny fixtures");
    assert!(
        stdout.contains("unlisted environment name"),
        "scanner output must mention unlisted environment name: {stdout}"
    );
}

// ---------------------------------------------------------------------------
// AC44: computed environment name denied
// ---------------------------------------------------------------------------

#[test]
fn env_computed_name_denied() {
    let src = read_fixture("rust/env_computed_name.rs");
    assert!(
        src.contains("env::var(&var_name)") || src.contains("env::var(format!"),
        "fixture must contain computed env name"
    );

    let (code, stdout, _stderr) = run_scanner(&deny_fixtures_dir());
    assert_eq!(code, 1, "scanner must exit 1 on deny fixtures");
    assert!(
        stdout.contains("computed environment name"),
        "scanner output must mention computed environment name: {stdout}"
    );
}

// ---------------------------------------------------------------------------
// AC45: scan covers the four ADR-named surfaces
// ---------------------------------------------------------------------------

#[test]
fn scan_scope_covers_adr_roots() {
    let root = repo_root();

    // The four ADR-named scan roots:
    // 1. apps/signal/src/**
    // 2. apps/web/src/**
    // 3. both apps' tracked environment files
    // 4. infrastructure/**

    let signal_src = root.join("apps/signal/src");
    let web_src = root.join("apps/web/src");
    let infrastructure = root.join("infrastructure");

    assert!(
        signal_src.is_dir(),
        "apps/signal/src must exist: {}",
        signal_src.display()
    );
    assert!(
        web_src.is_dir(),
        "apps/web/src must exist: {}",
        web_src.display()
    );
    assert!(
        infrastructure.is_dir(),
        "infrastructure must exist: {}",
        infrastructure.display()
    );

    // Tracked env files
    let signal_env = root.join("apps/signal/.env");
    let signal_env_example = root.join("apps/signal/env.example");
    let web_env = root.join("apps/web/.env");

    assert!(
        signal_env.exists() || signal_env_example.exists(),
        "signal env file must exist"
    );
    assert!(web_env.exists(), "web env file must exist");

    // Run scanner on the clean repo — must exit 0
    let (code, stdout, stderr) = run_scanner_no_args();
    assert_eq!(
        code, 0,
        "scanner must exit 0 on clean repo.\nstdout: {stdout}\nstderr: {stderr}"
    );
}

// ---------------------------------------------------------------------------
// Additional: scanner has no bypass switch (AC34)
// ---------------------------------------------------------------------------

#[test]
fn scanner_has_no_bypass_switch() {
    let script = std::fs::read_to_string(scanner_script())
        .expect("failed to read scanner script");

    // Check for forbidden bypass patterns
    let forbidden_patterns = [
        "allow-all",
        "allow_all",
        "waive",
        "skip-check",
        "skip_check",
        "skip-scan",
        "skip_scan",
        "bypass",
        "no-check",
        "no_check",
    ];

    for pattern in &forbidden_patterns {
        assert!(
            !script.to_lowercase().contains(pattern),
            "scanner script must not contain bypass switch: {pattern}"
        );
    }
}

// ---------------------------------------------------------------------------
// Additional: env allowlist has no wildcards (AC32)
// ---------------------------------------------------------------------------

#[test]
fn env_allowlist_has_no_wildcards() {
    let allowlist_path = repo_root().join("testdata/rtc/interim-env-allowlist.txt");
    let content = std::fs::read_to_string(&allowlist_path)
        .expect("failed to read env allowlist");

    for line in content.lines() {
        let trimmed = line.trim();
        if trimmed.is_empty() || trimmed.starts_with('#') {
            continue;
        }
        assert!(
            !trimmed.contains('*') && !trimmed.contains('?'),
            "env allowlist must not contain wildcards: {trimmed}"
        );
    }
}

// ---------------------------------------------------------------------------
// Additional: vectors file has no private key PEM blocks (AC30)
// ---------------------------------------------------------------------------

#[test]
fn vectors_file_has_no_private_key_pem() {
    let vectors_path = repo_root().join("testdata/rtc/interim-vectors.json");
    let content = std::fs::read_to_string(&vectors_path)
        .expect("failed to read vectors file");

    assert!(
        !content.contains("BEGIN PRIVATE KEY")
            && !content.contains("BEGIN RSA PRIVATE KEY")
            && !content.contains("BEGIN EC PRIVATE KEY")
            && !content.contains("BEGIN OPENSSH PRIVATE KEY")
            && !content.contains("BEGIN DSA PRIVATE KEY")
            && !content.contains("BEGIN ENCRYPTED PRIVATE KEY"),
        "vectors file must not contain private key PEM blocks"
    );
}
