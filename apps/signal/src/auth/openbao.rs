//! Readonly Signal→OpenBao client (TKT-133; TKT-138 export carve-out).
//!
//! Least-privilege read surface over the vendored `openbao = "=2.1.8"` crate:
//! KVv2 secret reads, Transit key-metadata probes, Transit HMAC datum
//! operations, and — since TKT-138 — the single assertion-key export below.
//! Nothing else is exposed here by construction.
//!
//! ## Allowed surface
//!
//! - [`OpenBaoReadClient::kv_read`] / [`OpenBaoReadClient::kv_read_optional`]
//!   — KVv2 read (plus the 404-tolerant variant).
//! - [`OpenBaoReadClient::trk_metadata`] — Transit key-metadata probe: a
//!   GET on the named key path, which returns key metadata only. No key
//!   material is ever returned by this endpoint.
//! - [`OpenBaoReadClient::hmac`] — Transit HMAC datum operation on a
//!   caller-supplied named key path. The caller passes the live per-slug
//!   mount (Core mounts Transit AT `<slug>/`, TKT-089) plus the key
//!   name; this module hardcodes no mount prefix and never the legacy
//!   `transit/...` template.
//! - [`OpenBaoReadClient::export_hmac_key`] — TKT-138 PLANNED carve-out: the
//!   one export call in the module, pinned to the frozen
//!   `signal-assertion` HMAC key on the caller-supplied platform mount.
//!   Local HMAC on both sides requires raw bytes, which Transit yields only
//!   via export on an `exportable` key; containment is the dedicated key
//!   (no other data under it) plus the single-path policy grant (TKT-138
//!   owns the grant + negative test). No other export shape exists here.
//!
//! Plaintext-returning, mutating, and administrative operations beyond that
//! single pinned export are absent by construction: this module never calls
//! the crate's other plaintext, key lifecycle, mount, or policy paths. A
//! reviewer can confirm with a source grep over `apps/signal/src` for those
//! call shapes; the readonly pin is additionally asserted by
//! `tests/openbao_readonly_scope.rs` (which allowlists exactly this one
//! export call shape with a TKT-138 citation).
//!
//! ## Environment plumbing
//!
//! Mirrors the fail-closed discipline of
//! [`CoreRecordClient::from_env`](crate::auth::records::CoreRecordClient::from_env)
//! with explicit errors instead of silent absence where misconfiguration
//! must be loud:
//!
//! - `OPENBAO_ADDR`, default `https://localhost:8200`. A value with a
//!   plaintext `http://` scheme is a hard [`OpenBaoConfigError`] —
//!   never silently accepted, not even for loopback (TKT-089 HTTPS-only
//!   posture). Blank means the default.
//! - `OPENBAO_TOKEN`, else `OPENBAO_TOKEN_FILE`. Unset or blank both means
//!   the client is absent: [`OpenBaoReadClient::from_env_with_token`]
//!   returns `Ok(None)` and callers proceed without OpenBao, exactly like
//!   the record-client discipline. A set-but-unreadable token file is an
//!   error, never silent.
//! - `OPENBAO_CACERT`, optional. When set, the PEM bundle is loaded and
//!   installed as the ONLY trust root
//!   ([`OpenBaoConfig::only_root_certificates`](openbao::OpenBaoConfig::only_root_certificates)),
//!   replacing — never merging with — the platform roots. This
//!   copies Core's `transit.go` fail-closed pattern: a missing file or bad
//!   PEM is an error, never a fallback to system roots. When unset, the
//!   crate's platform-root default applies.
//!
//! ## Dependency footprint (accepted, TKT-133 Decision log)
//!
//! `openbao` is pinned exact (`=2.1.8`) with `default-features = false` plus
//! `kv2`, `transit`, and `rustls-tls`, so unused auth/engine surface and
//! OpenSSL stay out of the build. Accepted consequence: dual TLS providers
//! in the tree (ring via this crate's `rustls 0.23`, aws-lc-rs via
//! openbao's `reqwest 0.13` stack) and `reqwest` 0.12 (direct) + 0.13 (via
//! openbao) coexistence. Unification, if ever wanted, is a follow-up spike.
//!
//! ## Logging
//!
//! Token material is never logged or formatted: [`OpenBaoConfigError`]
//! carries only paths and static messages, and the client's [`std::fmt::Debug`]
//! impl prints the address alone.

use openbao::secrets::{kv2, transit};
use openbao::{ExposeSecret as _, SecretString};
use serde::de::DeserializeOwned;

/// Default OpenBao address when `OPENBAO_ADDR` is unset or blank (TKT-089
/// HTTPS-only posture; plaintext never the default).
pub const DEFAULT_ADDR: &str = "https://localhost:8200";

/// TKT-138 frozen contract: platform Transit mount holding the
/// Signal-assertion HMAC key. The crate normalizes mount paths
/// (`transit` ≡ `transit/`), so this addresses mount `transit/`.
pub const ASSERTION_TRANSIT_MOUNT: &str = "transit";

/// TKT-138 frozen contract: the dedicated exportable HMAC key whose raw
/// bytes back local assertion HMAC on both sides. No other data lives under
/// this key; the policy grant covers this path alone.
pub const ASSERTION_KEY_NAME: &str = "signal-assertion";

/// Fail-closed configuration errors for [`OpenBaoReadClient::from_env_with_token`].
///
/// Secret-free by construction: variants carry file paths and static
/// messages only, never token or PEM material.
#[derive(Debug)]
pub enum OpenBaoConfigError {
    /// `OPENBAO_ADDR` used a plaintext `http://` scheme (any host, loopback
    /// included). Fail closed; never silently accepted.
    HttpSchemeRejected,
    /// `OPENBAO_TOKEN_FILE` was set but unreadable. The payload is
    /// `<path>: <io detail>`.
    TokenFile(String),
    /// `OPENBAO_CACERT` was set but unreadable or held no valid PEM
    /// certificates. The payload is `<path>: <detail>`. Never falls back
    /// to system roots.
    CaCert(String),
    /// The `openbao` crate rejected the address, token, or TLS config.
    /// The payload is the crate's message (secret-free; the crate redacts
    /// secret values).
    Client(String),
}

impl std::fmt::Display for OpenBaoConfigError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::HttpSchemeRejected => write!(
                f,
                "openbao: OPENBAO_ADDR must use https://; plaintext http was refused"
            ),
            Self::TokenFile(detail) => write!(f, "openbao: token file: {detail}"),
            Self::CaCert(detail) => write!(f, "openbao: CA bundle: {detail}"),
            Self::Client(detail) => write!(f, "openbao: client: {detail}"),
        }
    }
}

impl std::error::Error for OpenBaoConfigError {}

/// Readonly OpenBao client: KVv2 reads, Transit key-metadata probes, and
/// Transit HMAC datum operations. No other crate surface is reachable
/// through this type.
pub struct OpenBaoReadClient {
    client: openbao::Client<openbao::Authenticated>,
}

/// Secret-free debug: address only, never token or key material.
impl std::fmt::Debug for OpenBaoReadClient {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("OpenBaoReadClient")
            .field("addr", &self.client.base_url().as_str())
            .finish()
    }
}

fn read_addr() -> Result<String, OpenBaoConfigError> {
    let addr = std::env::var("OPENBAO_ADDR")
        .ok()
        .filter(|v| !v.trim().is_empty())
        .map(|v| v.trim().to_string())
        .unwrap_or_else(|| DEFAULT_ADDR.to_string());
    if addr.to_ascii_lowercase().starts_with("http://") {
        return Err(OpenBaoConfigError::HttpSchemeRejected);
    }
    Ok(addr)
}

/// Resolve the token: `OPENBAO_TOKEN` first, else `OPENBAO_TOKEN_FILE`.
/// `Ok(None)` means absent (fail-closed: the caller proceeds without
/// OpenBao, mirroring `CoreRecordClient::from_env`).
fn read_token() -> Result<Option<String>, OpenBaoConfigError> {
    if let Some(token) = std::env::var("OPENBAO_TOKEN")
        .ok()
        .filter(|v| !v.trim().is_empty())
        .map(|v| v.trim().to_string())
    {
        return Ok(Some(token));
    }
    let path = match std::env::var("OPENBAO_TOKEN_FILE")
        .ok()
        .filter(|v| !v.trim().is_empty())
        .map(|v| v.trim().to_string())
    {
        Some(path) => path,
        None => return Ok(None),
    };
    let raw = std::fs::read_to_string(&path)
        .map_err(|e| OpenBaoConfigError::TokenFile(format!("cannot read {path}: {e}")))?;
    let token = raw.trim().to_string();
    if token.is_empty() {
        return Ok(None);
    }
    Ok(Some(token))
}

/// Load the `OPENBAO_CACERT` PEM bundle when set. `Ok(None)` means unset
/// (crate platform-root default applies). Set-but-bad is an error, never a
/// fallback to system roots.
fn read_ca_pem() -> Result<Option<Vec<u8>>, OpenBaoConfigError> {
    let path = match std::env::var("OPENBAO_CACERT")
        .ok()
        .filter(|v| !v.trim().is_empty())
        .map(|v| v.trim().to_string())
    {
        Some(path) => path,
        None => return Ok(None),
    };
    let pem = std::fs::read(&path)
        .map_err(|e| OpenBaoConfigError::CaCert(format!("cannot read {path}: {e}")))?;
    Ok(Some(pem))
}

impl OpenBaoReadClient {
    /// Build from the environment (crate `from_env_with_token` shape with
    /// Signal's fail-closed policy).
    ///
    /// - Token unset/blank → `Ok(None)`: client absent, caller proceeds
    ///   without OpenBao.
    /// - `http://` address, unreadable token file, or bad CA bundle →
    ///   `Err`: misconfiguration is loud, never silent.
    pub fn from_env_with_token() -> Result<Option<Self>, OpenBaoConfigError> {
        let addr = read_addr()?;
        let token = match read_token()? {
            Some(token) => token,
            None => return Ok(None),
        };
        let mut config = openbao::OpenBaoConfig::new(addr.as_str())
            .map_err(|e| OpenBaoConfigError::Client(e.to_string()))?;
        if let Some(pem) = read_ca_pem()? {
            let path = std::env::var("OPENBAO_CACERT").unwrap_or_default();
            let certs = openbao::Certificate::from_pem_bundle(&pem)
                .map_err(|e| OpenBaoConfigError::CaCert(format!("bad PEM in {path}: {e}")))?;
            if certs.is_empty() {
                return Err(OpenBaoConfigError::CaCert(format!(
                    "no valid certificates in {path}"
                )));
            }
            // Root-only trust: the bundle REPLACES platform roots (Core
            // `transit.go` parity). Never merges, never falls back.
            config = config
                .only_root_certificates(certs)
                .map_err(|e| OpenBaoConfigError::Client(e.to_string()))?;
        }
        let unauthenticated = openbao::Client::from_config(config)
            .map_err(|e| OpenBaoConfigError::Client(e.to_string()))?;
        let client = unauthenticated
            .try_with_token(SecretString::from(token))
            .map_err(|e| OpenBaoConfigError::Client(e.to_string()))?;
        Ok(Some(Self { client }))
    }

    /// Read a KVv2 secret at `<mount>/data/<path>`.
    pub async fn kv_read<T>(
        &self,
        mount: &str,
        path: &str,
    ) -> Result<kv2::Kv2Secret<T>, openbao::Error>
    where
        T: DeserializeOwned,
    {
        self.client.kv2(mount)?.read(path).await
    }

    /// Read a KVv2 secret, returning `None` when OpenBao answers 404.
    pub async fn kv_read_optional<T>(
        &self,
        mount: &str,
        path: &str,
    ) -> Result<Option<kv2::Kv2Secret<T>>, openbao::Error>
    where
        T: DeserializeOwned,
    {
        self.client.kv2(mount)?.read_optional(path).await
    }

    /// Probe Transit key metadata with a GET on the named key path
    /// (`<mount>/keys/<key>`). Returns metadata only; the endpoint yields
    /// no key material.
    pub async fn trk_metadata(
        &self,
        mount: &str,
        key: &str,
    ) -> Result<transit::TransitKeyInfo, openbao::Error> {
        self.client.transit(mount)?.read_key(key).await
    }

    /// Compute HMAC-SHA256 over `input` with the named Transit key
    /// (`<mount>/hmac/<key>`). The mount is caller-supplied per-slug
    /// (Core mounts Transit AT `<slug>/`); no mount prefix is
    /// hardcoded here. Returns the Transit HMAC tag string.
    pub async fn hmac(
        &self,
        mount: &str,
        key: &str,
        input: &[u8],
    ) -> Result<String, openbao::Error> {
        use base64::Engine as _;
        let request = transit::TransitHmacRequest {
            input: SecretString::from(base64::engine::general_purpose::STANDARD.encode(input)),
            key_version: None,
        };
        let response = self
            .client
            .transit(mount)?
            .hmac(key, Some(transit::TransitHashAlgorithm::Sha2_256), &request)
            .await?;
        Ok(response.hmac.expose_secret().to_string())
    }

    /// Export the Signal-assertion HMAC key material (TKT-138).
    ///
    /// Calls `transit/export/hmac-key/signal-assertion` (latest version)
    /// on the caller-supplied mount — the service passes
    /// [`ASSERTION_TRANSIT_MOUNT`]; the key name is pinned to
    /// [`ASSERTION_KEY_NAME`], never caller-chosen, so this is the only
    /// key this client can ever export. Returns the exported material as a
    /// string for the caller to gate through the 32-byte key parser; the
    /// caller — never this method — decides what malformed material means.
    ///
    /// Secret discipline (same as the other four methods): errors carry
    /// status only, never key material (the crate redacts secrets; the
    /// empty-export error below is a static string), and nothing secret is
    /// logged here — not even the version selected.
    pub async fn export_hmac_key(&self, mount: &str) -> Result<String, openbao::Error> {
        let response = self
            .client
            .transit(mount)?
            .export_key(
                transit::TransitExportKeyType::HmacKey,
                ASSERTION_KEY_NAME,
                None,
            )
            .await?;
        // Version-keyed map: hold the latest numeric version (restart
        // re-fetches, so rotation is a restart away — TKT-138 deferred
        // rotation story). Non-numeric entries never select; an empty map
        // is a shape failure, surfaced as a static secret-free error.
        let latest = response
            .keys
            .keys()
            .filter_map(|version| version.parse::<u64>().ok().map(|n| (n, version)))
            .max_by_key(|(n, _)| *n)
            .map(|(_, version)| version.clone());
        match latest {
            Some(version) => Ok(response.keys[&version].expose_secret().to_string()),
            None => Err(openbao::Error::InvalidParameter(
                "openbao: transit export returned no key versions".into(),
            )),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::{Mutex, OnceLock};

    /// Serializes the env-plumbing tests: they mutate the shared process
    /// environment, so they must never run concurrently with each other.
    fn env_lock() -> &'static Mutex<()> {
        static LOCK: OnceLock<Mutex<()>> = OnceLock::new();
        LOCK.get_or_init(|| Mutex::new(()))
    }

    const VARS: [&str; 4] = [
        "OPENBAO_ADDR",
        "OPENBAO_TOKEN",
        "OPENBAO_TOKEN_FILE",
        "OPENBAO_CACERT",
    ];

    struct SavedEnv {
        saved: Vec<(String, Option<String>)>,
    }

    impl SavedEnv {
        fn take_and_clear() -> Self {
            let mut saved = Vec::new();
            for key in VARS {
                // SAFETY: held under `env_lock`; restores on drop even on
                // panic, so no other test observes a mutated environment.
                let prev = unsafe {
                    let prev = std::env::var(key).ok();
                    std::env::remove_var(key);
                    prev
                };
                saved.push((key.to_string(), prev));
            }
            Self { saved }
        }

        fn set(key: &str, value: &str) {
            // SAFETY: held under `env_lock` (caller holds the guard).
            unsafe {
                std::env::set_var(key, value);
            }
        }

        fn temp_file(name: &str, contents: &[u8]) -> std::path::PathBuf {
            let path = std::env::temp_dir()
                .join(format!("signal-openbao-test-{name}-{}", std::process::id()));
            std::fs::write(&path, contents).expect("write temp test file");
            path
        }
    }

    impl Drop for SavedEnv {
        fn drop(&mut self) {
            for (key, prev) in self.saved.drain(..) {
                // SAFETY: same discipline as setup; restores the exact
                // pre-test environment.
                unsafe {
                    if let Some(value) = prev {
                        std::env::set_var(&key, value);
                    } else {
                        std::env::remove_var(&key);
                    }
                }
            }
        }
    }

    #[test]
    fn absent_token_yields_no_client() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        // Default address applies; without a token the client stays absent.
        let client = OpenBaoReadClient::from_env_with_token().expect("absent token builds");
        assert!(client.is_none());
    }

    #[test]
    fn blank_token_and_file_yield_no_client() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        SavedEnv::set("OPENBAO_TOKEN", "   ");
        SavedEnv::set("OPENBAO_TOKEN_FILE", "");
        let client = OpenBaoReadClient::from_env_with_token().expect("blank token builds");
        assert!(client.is_none());
    }

    #[test]
    fn default_addr_applies_when_unset() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        SavedEnv::set("OPENBAO_TOKEN", "test-token");
        // Construction is offline (no probe at build time); Debug exposes
        // the address so the default is pinned without a live server.
        let client = OpenBaoReadClient::from_env_with_token()
            .expect("default addr builds")
            .expect("token present");
        assert!(
            format!("{client:?}").contains(DEFAULT_ADDR),
            "expected default addr in {client:?}"
        );
    }

    #[test]
    fn plaintext_http_addr_is_hard_error() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        SavedEnv::set("OPENBAO_TOKEN", "test-token");
        for addr in [
            "http://localhost:8200",
            "http://127.0.0.1:8200",
            "HTTP://localhost:8200",
        ] {
            SavedEnv::set("OPENBAO_ADDR", addr);
            let err = OpenBaoReadClient::from_env_with_token()
                .expect_err("plaintext http must be refused");
            assert!(
                matches!(err, OpenBaoConfigError::HttpSchemeRejected),
                "wrong error for {addr}: {err}"
            );
        }
    }

    #[test]
    fn missing_ca_file_is_error_never_fallback() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        SavedEnv::set("OPENBAO_TOKEN", "test-token");
        SavedEnv::set("OPENBAO_CACERT", "/nonexistent-certs-dir/dev-ca.crt");
        let err =
            OpenBaoReadClient::from_env_with_token().expect_err("missing CA file must fail closed");
        assert!(
            matches!(err, OpenBaoConfigError::CaCert(_)),
            "wrong error: {err}"
        );
        assert!(!format!("{err}").contains("test-token"));
    }

    #[test]
    fn invalid_ca_pem_is_error_never_fallback() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        SavedEnv::set("OPENBAO_TOKEN", "test-token");
        let ca = SavedEnv::temp_file("bad-ca.pem", b"not a PEM bundle");
        SavedEnv::set("OPENBAO_CACERT", ca.to_str().expect("temp path"));
        let err =
            OpenBaoReadClient::from_env_with_token().expect_err("bad CA PEM must fail closed");
        assert!(
            matches!(err, OpenBaoConfigError::CaCert(_)),
            "wrong error: {err}"
        );
        std::fs::remove_file(&ca).expect("remove temp CA file");
    }

    #[test]
    fn token_file_is_honored_and_missing_file_errors() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        let file = SavedEnv::temp_file("token", b"file-token\n");
        SavedEnv::set("OPENBAO_TOKEN_FILE", file.to_str().expect("temp path"));
        let client = OpenBaoReadClient::from_env_with_token()
            .expect("token file builds")
            .expect("token file present");
        assert!(format!("{client:?}").contains(DEFAULT_ADDR));
        std::fs::remove_file(&file).expect("remove temp token file");

        // File deleted after being configured: fail closed, never absent.
        let err = OpenBaoReadClient::from_env_with_token()
            .expect_err("missing token file must fail closed");
        assert!(
            matches!(err, OpenBaoConfigError::TokenFile(_)),
            "wrong error: {err}"
        );
    }

    #[test]
    fn error_display_carries_no_secret_material() {
        let _guard = env_lock().lock().expect("env lock");
        let _env = SavedEnv::take_and_clear();
        SavedEnv::set("OPENBAO_TOKEN", "super-secret-token");
        SavedEnv::set("OPENBAO_CACERT", "/nonexistent/dev-ca.crt");
        let err =
            OpenBaoReadClient::from_env_with_token().expect_err("missing CA must fail closed");
        let rendered = format!("{err:?} {err}");
        assert!(
            !rendered.contains("super-secret-token"),
            "secret leaked into error: {rendered}"
        );
    }
}
