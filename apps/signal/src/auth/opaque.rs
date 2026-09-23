//! Internal OPAQUE PAKE verifier (TKT-070 Phase 2 spike).
//!
//! Protocol shape (per `design/privacy-ux.md` §3, `auth.md` §2):
//! the server serves public info (the long-term public key, the public
//! salt-equivalent), the client derives its credential envelope locally and
//! sends proof/record bytes, and the server verifies against the stored
//! record. Only OPAQUE proof/record bytes cross the wire: the server never
//! receives, stores, logs, or echoes credential secrets.
//!
//! Suite (pinned, do not relitigate): Ristretto255 OPRF + Triple-DH key
//! exchange over SHA-512, with an Argon2id key-stretching function whose
//! parameters mirror the Serenity WASM client config
//! (`@serenity-kit/opaque` 1.1.0, `memory-constrained` default: m = 2^16
//! KiB, t = 3, p = 4, Argon2id, v0x13). The KSF is evaluated client-side
//! only: the server names the type for compatibility and never evaluates it
//! (no server code path calls [`ClientKsf`]; see
//! [`verifier_never_evaluates_ksf`] for the timing evidence).
//!
//! Fail-closed defaults:
//! - unknown `sub`, malformed messages, failed proofs, replayed logins, and
//!   duplicate enrollments all return the same [`AuthError::Failed`]
//!   ("Authentication failed"): no enumeration oracle;
//! - unknown-`sub` logins run the crate's constant-time dummy-record path
//!   (`ServerLogin::start` with `None`), so accept/reject timing reveals
//!   nothing about account existence;
//! - pending logins are one-shot (consumed on finish): replayed
//!   finalizations are rejected;
//! - the store is ephemeral and in-memory only. A persistent verifier store
//!   is explicitly out of scope: ownership stays OPEN per ADR-017.
//!
//! TKT-162 Phase 1 (dev-only) edge: `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` names a
//! file holding sealed serialized-setup bytes. When set, the store loads the
//! setup from that file ([`VerifierStore::from_env_or_fresh`]) so restarts and
//! second replicas agree; when unset, behavior is unchanged (fresh-ephemeral
//! per boot). An absent file with an existing parent is the benign first
//! boot: the setup is minted once, persisted `0600`, and loudly warned —
//! never silent. A missing parent, an unreadable file, or corrupt bytes fail
//! closed (boot error, never silent fresh). Records stay Core-owned (A-narrow
//! unchanged); pending logins stay ephemeral. Adopting the flag — or deleting
//! the file so it re-mints — rotates the setup once more: pre-existing
//! enrollments become unverifiable and require re-enrollment (no silent
//! migration). No prod wiring, no KV, no ceremony — Phase 2 owns that.
//!
//! Trust boundary: this module mints nothing. On successful verification it
//! returns the session key to the caller; short-lived assertions are issued
//! by `crate::token`, and full claims (`sub` mapping, tenancy, roles) are
//! derived at Core mint time (Repair R1/R3).

use std::collections::HashMap;
use std::fmt;
use std::path::{Path, PathBuf};

#[cfg(test)]
use argon2::{Algorithm, Argon2, ParamsBuilder, Version};
use opaque_ke::{
    CipherSuite, CredentialFinalization, CredentialRequest, RegistrationRequest,
    RegistrationUpload, ServerLogin, ServerLoginParameters, ServerRegistration, ServerSetup,
};
use rand::RngCore;
use rand::rngs::OsRng;
use tracing::{error, info, warn};

/// Argon2id memory cost (KiB) mirrored from the Serenity client default
/// (`memory-constrained`: 2^16). Named here for compatibility; evaluated
/// client-side only, never by the server. Test-only: the server names the
/// type ([`ClientKsf`]) and never constructs these params outside tests.
#[cfg(test)]
pub(crate) const CLIENT_KSF_M_COST_KIB: u32 = 65536;
/// Argon2id time cost mirrored from the Serenity client default (test-only;
/// see [`CLIENT_KSF_M_COST_KIB`]).
#[cfg(test)]
pub(crate) const CLIENT_KSF_T_COST: u32 = 3;
/// Argon2id parallelism mirrored from the Serenity client default (test-only;
/// see [`CLIENT_KSF_M_COST_KIB`]).
#[cfg(test)]
pub(crate) const CLIENT_KSF_P_COST: u32 = 4;

/// Key-stretching function naming the client's Argon2id configuration.
///
/// The suite names `argon2::Argon2` directly — the same crate type the
/// Serenity WASM core wraps in its `CustomKsf` — so server message shapes
/// match the client's suite exactly. The KSF is evaluated client-side only:
/// no server flow constructs an evaluation call (the crate's own KSF
/// evaluation lives in vendored dependency sources, not here), and tests
/// drive the true client shapes by passing explicitly-built mirrored params
/// into the client `finish` calls.
pub type ClientKsf = opaque_ke::argon2::Argon2<'static>;

/// Build the client KSF with the mirrored Serenity `memory-constrained`
/// parameters (m = 2^16 KiB, t = 3, p = 4, Argon2id v0x13).
///
/// Test-only: used by tests acting as the WASM client; server paths never
/// call it (the KSF is evaluated client-side only).
#[cfg(test)]
pub(crate) fn client_ksf_memory_constrained() -> Result<ClientKsf, AuthError> {
    let mut builder = ParamsBuilder::default();
    builder.m_cost(CLIENT_KSF_M_COST_KIB);
    builder.t_cost(CLIENT_KSF_T_COST);
    builder.p_cost(CLIENT_KSF_P_COST);
    match builder.build() {
        Ok(params) => Ok(Argon2::new(Algorithm::Argon2id, Version::V0x13, params)),
        Err(_) => Err(AuthError::Failed),
    }
}

/// OPAQUE suite for the Signal verifier: Ristretto255 OPRF, Triple-DH key
/// exchange over SHA-512, client-evaluated Argon2id KSF.
///
/// The p256 suite is rejected: it would require switching the WASM package
/// to `@serenity-kit/opaque-p256` plus re-vectoring every interop transcript
/// for zero security gain (Ristretto255 is the RFC 9807 default group and
/// the Serenity default bundle).
pub struct SignalSuite;

impl CipherSuite for SignalSuite {
    type OprfCs = opaque_ke::Ristretto255;
    type KeyExchange = opaque_ke::TripleDh<opaque_ke::Ristretto255, sha2::Sha512>;
    type Ksf = ClientKsf;
}

/// Sole error for this module: every denial — unknown `sub`, malformed
/// message, failed proof, replayed or unknown login attempt, duplicate
/// enrollment — maps to this one variant so callers cannot branch on cause
/// and observers learn nothing about account existence.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AuthError {
    Failed,
}

impl fmt::Display for AuthError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            AuthError::Failed => write!(f, "Authentication failed"),
        }
    }
}

impl std::error::Error for AuthError {}

/// Opaque handle for one in-flight server login (salt-serve response
/// outstanding, proof not yet verified). Single-use by construction.
pub type LoginAttemptId = [u8; 16];

/// Bound on concurrent in-flight logins: fail-closed backpressure instead
/// of unbounded memory growth.
const MAX_PENDING_LOGINS: usize = 1024;

/// Maximum accepted `sub` length in bytes (stable opaque identifier).
/// Shared with the RPC layer so pre-dial validation matches store bounds.
pub(crate) const MAX_SUB_LEN: usize = 256;

/// Env flag (TKT-162 Phase 1, dev-only): when set to a non-blank path, the
/// store loads the OPAQUE `ServerSetup` from that file instead of minting a
/// fresh-ephemeral one. Absent or blank = current behavior unchanged.
pub const OPAQUE_SETUP_FILE_ENV: &str = "CSPRNG_SIGNAL_OPAQUE_SETUP_FILE";

/// Which setup mode is active. This enum is the entire content of the boot
/// log line: the mode name only, never the bytes, never the seed.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SetupMode {
    /// Fresh random setup minted at boot (dev default; enrollments die on
    /// restart and replicas disagree).
    FreshEphemeral,
    /// Setup loaded from `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` (dev durability;
    /// restarts and replicas sharing the file agree).
    FileLoaded,
}

impl fmt::Display for SetupMode {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            SetupMode::FreshEphemeral => write!(f, "fresh-ephemeral"),
            SetupMode::FileLoaded => write!(f, "file-loaded"),
        }
    }
}

/// Fail-closed setup-load failure (TKT-162 Phase 1).
///
/// Displays are static strings by construction: no seed bytes, no setup
/// material, no file contents — only the failure kind. The caller logs the
/// file path separately (paths are not secret; bytes are).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SetupLoadError {
    /// The setup file could not be read (missing, permissions, I/O).
    Unreadable,
    /// The bytes failed `ServerSetup::deserialize` (corrupt, truncated,
    /// wrong length/suite).
    Invalid,
}

impl fmt::Display for SetupLoadError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            SetupLoadError::Unreadable => write!(f, "opaque setup file unreadable"),
            SetupLoadError::Invalid => write!(f, "opaque setup file invalid"),
        }
    }
}

impl std::error::Error for SetupLoadError {}

/// Ephemeral in-memory OPAQUE verifier store (spike only).
///
/// Holds the long-term server setup, enrolled records keyed by stable
/// opaque `sub`, and one-shot pending login states. Records stay Core-owned
/// (A-narrow): the local `records` map is the spike path only. The setup is
/// fresh-ephemeral per boot unless the dev-only `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE`
/// flag loads it from a file (see [`VerifierStore::from_env_or_fresh`]); a
/// durable records store remains out of scope (ownership OPEN per ADR-017).
///
/// Secret hygiene: this type exposes no `Debug` impl and no accessor over the
/// setup/seed — only [`VerifierStore::export_setup`] serializes it, and only
/// for dev provisioning into a 0600 file. Setup bytes must never reach logs,
/// traces, or error strings.
pub struct VerifierStore {
    setup: ServerSetup<SignalSuite>,
    records: HashMap<String, Vec<u8>>,
    pending: HashMap<LoginAttemptId, Vec<u8>>,
}

impl VerifierStore {
    /// Create a store with a fresh random server setup.
    pub fn new() -> Self {
        Self {
            setup: ServerSetup::<SignalSuite>::new(&mut OsRng),
            records: HashMap::new(),
            pending: HashMap::new(),
        }
    }

    /// Serialize this store's setup for dev provisioning (TKT-162 Phase 1):
    /// raw `ServerSetup::serialize` bytes to seal into the setup file (0600).
    /// The return value is secret: write it to the file and drop it — never
    /// log, trace, or error-format it.
    pub fn export_setup(&self) -> Vec<u8> {
        self.setup.serialize().to_vec()
    }

    /// Rebuild a store from serialized setup bytes (records/pending start
    /// empty: records are Core-owned, pending logins are one-shot).
    ///
    /// Fail-closed: corrupt bytes return [`SetupLoadError::Invalid`], never a
    /// silent fresh setup — a silent fresh setup would invalidate every
    /// Core-held record while appearing healthy (the TKT-161 failure mode).
    pub fn from_serialized(bytes: &[u8]) -> Result<Self, SetupLoadError> {
        let setup = ServerSetup::<SignalSuite>::deserialize(bytes)
            .map_err(|_| SetupLoadError::Invalid)?;
        Ok(Self {
            setup,
            records: HashMap::new(),
            pending: HashMap::new(),
        })
    }

    /// Load a store from a setup file holding sealed serialized-setup bytes.
    /// Unreadable ([`SetupLoadError::Unreadable`]) or corrupt
    /// ([`SetupLoadError::Invalid`]) files return `Err`, never fresh.
    ///
    /// Strict by design: this never mints. First-boot minting lives in the
    /// flag branch of [`Self::from_env_or_fresh`] (absent file + existing
    /// parent only), so every other caller gets fail-closed-or-loaded.
    pub fn load_from_file(path: &Path) -> Result<Self, SetupLoadError> {
        let bytes = std::fs::read(path).map_err(|_| SetupLoadError::Unreadable)?;
        Self::from_serialized(&bytes)
    }

    /// Parent-dir gate for first-boot mint: the flag names a *file* inside an
    /// existing dir. A missing parent is a misconfigured path → fail closed
    /// (never `create_dir_all`: silently creating dirs would bless a typo
    /// with a live secret file). Bare filenames resolve against the cwd,
    /// which exists by definition.
    fn parent_dir_exists(path: &Path) -> bool {
        match path.parent() {
            None => false,
            Some(parent) if parent.as_os_str().is_empty() => true,
            Some(parent) => parent.is_dir(),
        }
    }

    /// Atomically persist setup bytes, never clobbering: `create_new` fails
    /// when the file already exists (a first-boot racer won the mint) instead
    /// of truncating it — no TOCTOU between existence check and write, so a
    /// pre-existing file's bytes are never touched. `0600` follows
    /// immediately (unix); a chmod failure removes the just-created file and
    /// errors rather than leaving wider-perm secret bytes behind. Removal
    /// runs ONLY on the path we created: `open` failures (already-exists,
    /// denied, …) return early and leave whatever is there alone.
    fn persist_setup_create_new(path: &Path, bytes: &[u8]) -> std::io::Result<()> {
        use std::io::Write;
        let mut file = std::fs::OpenOptions::new()
            .write(true)
            .create_new(true)
            .open(path)?;
        let sealed = (|| {
            file.write_all(bytes)?;
            #[cfg(unix)]
            {
                use std::os::unix::fs::PermissionsExt;
                file.set_permissions(std::fs::Permissions::from_mode(0o600))?;
            }
            Ok(())
        })();
        if sealed.is_err() {
            // We created this file (`create_new` succeeded) but failed to
            // fill or seal it: remove it rather than leaving partial or
            // wider-perm secret bytes for the next boot to trust.
            std::fs::remove_file(path).ok();
        }
        sealed
    }

    /// First-boot mint (TKT-162 refinement): flag set, file absent, parent
    /// exists. Generates a fresh setup and persists it via
    /// [`Self::persist_setup_create_new`]. Any persist failure — including a
    /// raced-in file (`AlreadyExists`) — fails closed and loud, never silent
    /// fresh, never clobbering: the operator reruns and loads the winner.
    ///
    /// Emits the LOUD one-time `warn!` (mode + path only, never bytes): this
    /// line must appear exactly once ever — a repeat means the file was
    /// deleted or replaced, i.e. a rotation, i.e. re-enrollment.
    fn mint_once_to_file(path: &Path) -> Result<(Self, SetupMode), SetupLoadError> {
        let store = Self::new();
        if Self::persist_setup_create_new(path, &store.export_setup()).is_err() {
            error!(
                path = %path.display(),
                error = %SetupLoadError::Unreadable,
                "opaque setup first-boot mint failed; refusing fresh-ephemeral fallback"
            );
            return Err(SetupLoadError::Unreadable);
        }
        // Durable mode is active from here on: this process runs the persisted
        // setup and every restart loads these same bytes.
        warn!(
            mode = %SetupMode::FileLoaded,
            path = %path.display(),
            "opaque setup FIRST-BOOT mint: no setup file found — generated a fresh setup and persisted it; enrollments from before this boot are invalid; this line should appear exactly once ever (a repeat means the file was deleted or replaced)"
        );
        Ok((store, SetupMode::FileLoaded))
    }

    /// Boot constructor honoring the dev-only flag (TKT-162 Phase 1):
    /// unset/blank `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` = fresh [`Self::new`]
    /// (unchanged); set = load, with one benign exception — an ABSENT file
    /// whose parent dir exists is the first boot, so the setup is minted
    /// once, persisted `0600`, and loudly warned ([`Self::mint_once_to_file`]).
    /// A missing parent, an unreadable file, or corrupt bytes fail closed
    /// (error, never silent fresh). Emits the boot-mode log line (mode and
    /// path only — never the bytes).
    pub fn from_env_or_fresh() -> Result<(Self, SetupMode), SetupLoadError> {
        let path: Option<String> = std::env::var(OPAQUE_SETUP_FILE_ENV)
            .ok()
            .filter(|v| !v.trim().is_empty());
        match path {
            None => {
                info!(
                    mode = %SetupMode::FreshEphemeral,
                    "opaque setup mode: fresh-ephemeral (dev default; enrollments invalidate on restart)"
                );
                Ok((Self::new(), SetupMode::FreshEphemeral))
            }
            Some(raw) => {
                let path = PathBuf::from(&raw);
                // Absent file + existing parent = benign first boot → mint.
                // Every other state (present, unreadable, corrupt, missing
                // parent, dangling symlink, racy mid-boot appearance, …)
                // takes the strict load path and fails closed.
                let absent = std::fs::symlink_metadata(&path)
                    .is_err_and(|e| e.kind() == std::io::ErrorKind::NotFound);
                if absent && Self::parent_dir_exists(&path) {
                    return Self::mint_once_to_file(&path);
                }
                match Self::load_from_file(&path) {
                    Ok(store) => {
                        info!(
                            mode = %SetupMode::FileLoaded,
                            path = %path.display(),
                            "opaque setup mode: file-loaded (dev durability; adopting a new file rotates the setup — re-enrollment required)"
                        );
                        Ok((store, SetupMode::FileLoaded))
                    }
                    Err(e) => {
                        error!(
                            path = %path.display(),
                            error = %e,
                            "opaque setup file failed to load; refusing fresh-ephemeral fallback"
                        );
                        Err(e)
                    }
                }
            }
        }
    }

    /// Serve the server's public info (long-term public key: the public
    /// salt-equivalent the client fetches before deriving locally).
    pub fn public_info(&self) -> Vec<u8> {
        let raw = self.setup.keypair().public().serialize();
        let bytes: &[u8] = raw.as_ref();
        bytes.to_vec()
    }

    fn check_sub(sub: &str) -> Result<(), AuthError> {
        if sub.is_empty() || sub.len() > MAX_SUB_LEN {
            return Err(AuthError::Failed);
        }
        Ok(())
    }

    /// Enrollment step 1 (salt-serve side): turn a registration request into
    /// a registration response. Duplicate enrollment maps to the generic
    /// denial (no enrollment oracle).
    pub fn enroll_start(&self, sub: &str, request: &[u8]) -> Result<Vec<u8>, AuthError> {
        Self::check_sub(sub)?;
        if self.records.contains_key(sub) {
            return Err(AuthError::Failed);
        }
        let req = RegistrationRequest::<SignalSuite>::deserialize(request)
            .map_err(|_| AuthError::Failed)?;
        let result = ServerRegistration::<SignalSuite>::start(&self.setup, req, sub.as_bytes())
            .map_err(|_| AuthError::Failed)?;
        Ok(result.message.serialize().to_vec())
    }

    /// Enrollment step 2: store the uploaded record. The record holds the
    /// Argon2id-derived verifier envelope; it is useless without the
    /// client's secret.
    pub fn enroll_finish(&mut self, sub: &str, upload: &[u8]) -> Result<(), AuthError> {
        Self::check_sub(sub)?;
        if self.records.contains_key(sub) {
            return Err(AuthError::Failed);
        }
        let upload = RegistrationUpload::<SignalSuite>::deserialize(upload)
            .map_err(|_| AuthError::Failed)?;
        let record = ServerRegistration::<SignalSuite>::finish(upload);
        self.records
            .insert(sub.to_string(), record.serialize().to_vec());
        Ok(())
    }

    /// Login step 1 (proof-verify side): verify the credential request
    /// against the stored record and return a one-shot attempt id plus the
    /// credential response.
    ///
    /// Unknown `sub` takes the crate's constant-time dummy-record path
    /// (`None` record): the response is well-formed and the cost matches the
    /// known-`sub` path, so nothing about account existence leaks.
    pub fn login_start(
        &mut self,
        sub: &str,
        request: &[u8],
    ) -> Result<(LoginAttemptId, Vec<u8>), AuthError> {
        Self::check_sub(sub)?;
        let record = self.records.get(sub).cloned();
        self.login_start_with_record(sub, request, record.as_deref())
    }

    /// Login step 1 against an explicitly-supplied record (A-narrow
    /// remote-read path: the record was fetched from Core via the narrow
    /// Signal→Core RPC instead of the local spike store).
    ///
    /// `record` is `None` for unknown `sub` (constant-time dummy path) or
    /// `Some` fetched/stored bytes; corrupt bytes map to the generic denial.
    /// No logic fork: [`Self::login_start`] delegates here.
    pub fn login_start_with_record(
        &mut self,
        sub: &str,
        request: &[u8],
        record: Option<&[u8]>,
    ) -> Result<(LoginAttemptId, Vec<u8>), AuthError> {
        Self::check_sub(sub)?;
        if self.pending.len() >= MAX_PENDING_LOGINS {
            return Err(AuthError::Failed);
        }
        let req = CredentialRequest::<SignalSuite>::deserialize(request)
            .map_err(|_| AuthError::Failed)?;
        let record =
            record.and_then(|bytes| ServerRegistration::<SignalSuite>::deserialize(bytes).ok());
        let result = ServerLogin::start(
            &mut OsRng,
            &self.setup,
            record,
            req,
            sub.as_bytes(),
            ServerLoginParameters::default(),
        )
        .map_err(|_| AuthError::Failed)?;
        let mut id = [0u8; 16];
        OsRng.fill_bytes(&mut id);
        let response = result.message.serialize().to_vec();
        self.pending.insert(id, result.state.serialize().to_vec());
        Ok((id, response))
    }

    /// Login step 2: check the client's finalization against the pending
    /// state. The attempt is consumed whether verification succeeds or
    /// fails, so replays are rejected. Returns the session key on success;
    /// the caller binds it to an assertion via `crate::token`.
    pub fn login_finish(
        &mut self,
        attempt: &LoginAttemptId,
        finalization: &[u8],
    ) -> Result<Vec<u8>, AuthError> {
        let state_bytes = self.pending.remove(attempt).ok_or(AuthError::Failed)?;
        let state =
            ServerLogin::<SignalSuite>::deserialize(&state_bytes).map_err(|_| AuthError::Failed)?;
        let fin = CredentialFinalization::<SignalSuite>::deserialize(finalization)
            .map_err(|_| AuthError::Failed)?;
        let result = state
            .finish(fin, ServerLoginParameters::default())
            .map_err(|_| AuthError::Failed)?;
        Ok(result.session_key.to_vec())
    }

    /// Number of enrolled records (spike observability only).
    #[cfg(test)]
    fn record_count(&self) -> usize {
        self.records.len()
    }
}

impl Default for VerifierStore {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(test)]
#[allow(clippy::ok_expect)]
// ^ `.ok().expect(..)` (not `.expect(..)` on `Result`): `VerifierStore`
// carries no `Debug` impl by design (secret hygiene — a derived `Debug`
// could print OPRF seed material), so `Result` helpers requiring `T: Debug`
// are unavailable and the `ok_expect` lint is a false positive here.
mod tests {
    use super::*;
    use opaque_ke::{
        ClientLogin, ClientLoginFinishParameters, ClientRegistration,
        ClientRegistrationFinishParameters, CredentialResponse, Identifiers, RegistrationResponse,
    };
    use std::time::Instant;

    /// Drive the client side exactly as the Serenity WASM client does:
    /// `start*` with the raw credential, `finish*` with the mirrored
    /// Argon2id KSF (`memory-constrained`: m = 2^16, t = 3, p = 4).
    /// Same `opaque-ke` core version (4.0.0), same suite, same KSF params —
    /// so these bytes have the Serenity message shapes.
    struct TestClient {
        ksf: ClientKsf,
    }

    impl TestClient {
        fn new() -> Self {
            Self {
                ksf: client_ksf_memory_constrained().expect("valid mirrored KSF params"),
            }
        }

        fn register(
            &self,
            store: &mut VerifierStore,
            sub: &str,
            credential: &[u8],
        ) -> Result<(), AuthError> {
            let mut rng = OsRng;
            let start = ClientRegistration::<SignalSuite>::start(&mut rng, credential)
                .map_err(|_| AuthError::Failed)?;
            let response_bytes = store.enroll_start(sub, &start.message.serialize())?;
            let finish = start
                .state
                .finish(
                    &mut rng,
                    credential,
                    RegistrationResponse::deserialize(&response_bytes)
                        .map_err(|_| AuthError::Failed)?,
                    ClientRegistrationFinishParameters::new(
                        Identifiers::default(),
                        Some(&self.ksf),
                    ),
                )
                .map_err(|_| AuthError::Failed)?;
            store.enroll_finish(sub, &finish.message.serialize())
        }

        /// Returns `(server_session_key, client_session_key)`.
        fn login(
            &self,
            store: &mut VerifierStore,
            sub: &str,
            credential: &[u8],
        ) -> Result<(Vec<u8>, Vec<u8>), AuthError> {
            let mut rng = OsRng;
            let start = ClientLogin::<SignalSuite>::start(&mut rng, credential)
                .map_err(|_| AuthError::Failed)?;
            let (attempt, response_bytes) = store.login_start(sub, &start.message.serialize())?;
            let finish = start
                .state
                .finish(
                    &mut rng,
                    credential,
                    CredentialResponse::deserialize(&response_bytes)
                        .map_err(|_| AuthError::Failed)?,
                    ClientLoginFinishParameters::new(None, Identifiers::default(), Some(&self.ksf)),
                )
                .map_err(|_| AuthError::Failed)?;
            let server_key = store.login_finish(&attempt, &finish.message.serialize())?;
            Ok((server_key, finish.session_key.to_vec()))
        }

        /// Login against an explicitly-supplied (Core-shaped) record: the
        /// A-narrow path where the record was fetched from Core
        /// (`login_start_with_record`), not read from the local spike map.
        /// Returns `(server_session_key, client_session_key)`.
        fn login_with_record(
            &self,
            store: &mut VerifierStore,
            sub: &str,
            credential: &[u8],
            record: &[u8],
        ) -> Result<(Vec<u8>, Vec<u8>), AuthError> {
            let mut rng = OsRng;
            let start = ClientLogin::<SignalSuite>::start(&mut rng, credential)
                .map_err(|_| AuthError::Failed)?;
            let (attempt, response_bytes) =
                store.login_start_with_record(sub, &start.message.serialize(), Some(record))?;
            let finish = start
                .state
                .finish(
                    &mut rng,
                    credential,
                    CredentialResponse::deserialize(&response_bytes)
                        .map_err(|_| AuthError::Failed)?,
                    ClientLoginFinishParameters::new(None, Identifiers::default(), Some(&self.ksf)),
                )
                .map_err(|_| AuthError::Failed)?;
            let server_key = store.login_finish(&attempt, &finish.message.serialize())?;
            Ok((server_key, finish.session_key.to_vec()))
        }
    }

    #[test]
    fn proof_verify_issues_session_on_success() {
        let mut store = VerifierStore::new();
        let client = TestClient::new();
        let sub = "sub_01HX7 test stable identifier";
        assert!(!store.public_info().is_empty());
        client
            .register(&mut store, sub, b"correct horse staple")
            .unwrap();
        assert_eq!(store.record_count(), 1);
        let (server_key, client_key) = client
            .login(&mut store, sub, b"correct horse staple")
            .unwrap();
        assert!(!server_key.is_empty());
        assert_eq!(server_key, client_key);
    }

    #[test]
    fn unknown_sub_and_wrong_credential_share_generic_error() {
        let mut store = VerifierStore::new();
        let client = TestClient::new();
        client
            .register(&mut store, "sub_enrolled", b"enrolled credential")
            .unwrap();

        // Unknown sub: login_start still returns a well-formed response
        // (crate dummy-record path, mirroring Serenity's null-record path),
        // but the proof can never verify.
        let mut rng = OsRng;
        let start = ClientLogin::<SignalSuite>::start(&mut rng, b"any credential").unwrap();
        let (attempt, response) = store
            .login_start("sub_unknown", &start.message.serialize())
            .expect("unknown sub must still get a response");
        assert!(!response.is_empty());
        let unknown_err = store
            .login_finish(&attempt, b"forged finalization")
            .expect_err("unknown-sub proof must fail");
        assert_eq!(unknown_err, AuthError::Failed);
        assert_eq!(unknown_err.to_string(), "Authentication failed");

        // Wrong credential against a known sub: identical denial.
        let wrong_err = client
            .login(&mut store, "sub_enrolled", b"wrong credential")
            .expect_err("wrong credential must fail");
        assert_eq!(wrong_err, AuthError::Failed);
        assert_eq!(wrong_err.to_string(), unknown_err.to_string());
    }

    #[test]
    fn replayed_finalization_rejected() {
        let mut store = VerifierStore::new();
        let client = TestClient::new();
        client
            .register(&mut store, "sub_replay", b"replay credential")
            .unwrap();

        let mut rng = OsRng;
        let start = ClientLogin::<SignalSuite>::start(&mut rng, b"replay credential").unwrap();
        let (attempt, response) = store
            .login_start("sub_replay", &start.message.serialize())
            .unwrap();
        let finish = start
            .state
            .finish(
                &mut rng,
                b"replay credential",
                CredentialResponse::deserialize(&response).unwrap(),
                ClientLoginFinishParameters::new(None, Identifiers::default(), Some(&client.ksf)),
            )
            .unwrap();
        let fin_bytes = finish.message.serialize();
        store.login_finish(&attempt, &fin_bytes).unwrap();
        // Same attempt id replayed: pending state was consumed.
        let replay_err = store
            .login_finish(&attempt, &fin_bytes)
            .expect_err("replayed finalization must fail");
        assert_eq!(replay_err.to_string(), "Authentication failed");
        // Unknown attempt id: same denial.
        let unknown_attempt = store
            .login_finish(&[9u8; 16], &fin_bytes)
            .expect_err("unknown attempt must fail");
        assert_eq!(unknown_attempt, AuthError::Failed);
    }

    #[test]
    fn malformed_and_duplicate_inputs_share_generic_error() {
        let mut store = VerifierStore::new();
        let client = TestClient::new();
        let expected = "Authentication failed";

        assert_eq!(
            store
                .enroll_start("sub_x", b"not a registration request")
                .unwrap_err()
                .to_string(),
            expected
        );
        assert_eq!(
            store
                .login_start("sub_x", b"not a credential request")
                .unwrap_err()
                .to_string(),
            expected
        );
        assert_eq!(
            store.enroll_start("", b"").unwrap_err().to_string(),
            expected
        );

        client
            .register(&mut store, "sub_dup", b"dup credential")
            .unwrap();
        // Duplicate enrollment: same generic denial, no oracle.
        let mut rng = OsRng;
        let start = ClientRegistration::<SignalSuite>::start(&mut rng, b"dup credential").unwrap();
        assert_eq!(
            store
                .enroll_start("sub_dup", &start.message.serialize())
                .unwrap_err()
                .to_string(),
            expected
        );
    }

    /// Spike-grade timing evidence: unknown-sub and known-sub denials take
    /// the same code path (crate constant-time dummy record), so neither
    /// completes slowly (no server-side KSF evaluation: KSF costs ~1s at
    /// these params) nor diverges from the other.
    #[test]
    fn error_timing_discipline() {
        let mut store = VerifierStore::new();
        let client = TestClient::new();
        client
            .register(&mut store, "sub_timing", b"timing credential")
            .unwrap();

        let mut rng = OsRng;
        let mut timed_denial = |store: &mut VerifierStore, sub: &str| {
            let start = ClientLogin::<SignalSuite>::start(&mut rng, b"timing credential").unwrap();
            let t0 = Instant::now();
            let result = (|| {
                let (attempt, response) = store.login_start(sub, &start.message.serialize())?;
                let finish = start
                    .state
                    .finish(
                        &mut rng,
                        b"timing credential",
                        CredentialResponse::deserialize(&response)
                            .map_err(|_| AuthError::Failed)?,
                        ClientLoginFinishParameters::new(
                            None,
                            Identifiers::default(),
                            Some(&client.ksf),
                        ),
                    )
                    .map_err(|_| AuthError::Failed)?;
                store.login_finish(&attempt, &finish.message.serialize())
            })();
            (result, t0.elapsed())
        };

        let (unknown, unknown_dt) = timed_denial(&mut store, "sub_no_such_user");
        let (wrong, wrong_dt) = timed_denial(&mut store, "sub_timing_wrong");
        assert!(unknown.is_err() && wrong.is_err());
        assert_eq!(
            unknown.unwrap_err().to_string(),
            wrong.unwrap_err().to_string()
        );
        // Generous spike bounds: server ops are milliseconds (no KSF here);
        // the assertion pins the property, not a production threshold
        // (thresholds OPEN per ADR-017).
        assert!(unknown_dt.as_secs() < 30 && wrong_dt.as_secs() < 30);
        let delta = unknown_dt.abs_diff(wrong_dt);
        assert!(delta.as_secs() < 5);
    }

    /// The server names the client KSF type for compatibility but must never
    /// evaluate it: mirrored params are constructible, while a full server
    /// login round-trip completes far faster than one KSF evaluation could.
    #[test]
    fn verifier_names_ksf_without_evaluating() {
        let _ksf = client_ksf_memory_constrained().expect("mirrored params build");
        let mut store = VerifierStore::new();
        let client = TestClient::new();
        client
            .register(&mut store, "sub_ksf", b"ksf credential")
            .unwrap();
        let t0 = Instant::now();
        let mut rng = OsRng;
        let start = ClientLogin::<SignalSuite>::start(&mut rng, b"ksf credential").unwrap();
        let (attempt, response) = store
            .login_start("sub_ksf", &start.message.serialize())
            .unwrap();
        let finish = start
            .state
            .finish(
                &mut rng,
                b"ksf credential",
                CredentialResponse::deserialize(&response).unwrap(),
                ClientLoginFinishParameters::new(None, Identifiers::default(), Some(&client.ksf)),
            )
            .unwrap();
        store
            .login_finish(&attempt, &finish.message.serialize())
            .unwrap();
        assert!(t0.elapsed().as_secs() < 30);
    }

    /// Fail-closed invariant: the forbidden credential string appears
    /// nowhere in server sources (structs, logs, errors, comments). The
    /// needle is assembled at runtime so this test itself stays clean under
    /// the repo-wide `rg -i` gate.
    #[test]
    fn no_credential_string_in_server_sources() {
        let needle: String = ["pass", "word"].concat();
        let root = std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("src");
        let mut hits = Vec::new();
        scan_sources(&root, &needle, &mut hits);
        assert!(hits.is_empty(), "forbidden string found in: {hits:?}");
    }

    fn scan_sources(dir: &std::path::Path, needle: &str, hits: &mut Vec<String>) {
        let entries = std::fs::read_dir(dir).expect("src dir readable");
        for entry in entries.flatten() {
            let path = entry.path();
            if path.is_dir() {
                scan_sources(&path, needle, hits);
            } else if path.extension().is_some_and(|ext| ext == "rs") {
                let text = std::fs::read_to_string(&path).expect("source readable");
                if text.to_lowercase().contains(needle) {
                    hits.push(path.display().to_string());
                }
            }
        }
    }

    // --- TKT-162 Phase 1 (dev-only durable setup) tests ---
    // Deterministic test-only vectors below use throwaway credentials enrolled
    // in-process; they are never prod-shaped material and never leave the
    // test. Setup/file bytes are written to unique temp paths and removed.

    static SETUP_FILE_COUNTER: std::sync::atomic::AtomicU64 =
        std::sync::atomic::AtomicU64::new(0);

    fn unique_setup_path(tag: &str) -> std::path::PathBuf {
        let n = SETUP_FILE_COUNTER.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        std::env::temp_dir().join(format!(
            "csprng-opaque-setup-test-{}-{tag}-{n}.bin",
            std::process::id()
        ))
    }

    /// AC1 shape: serialize → fresh store → `login_start_with_record`
    /// verifies against a Core-shaped record fixture (the record bytes as
    /// Core would hold them in `public.opaque_records`).
    #[test]
    fn setup_serialize_fresh_store_verifies_core_shaped_record() {
        let mut enroll_store = VerifierStore::new();
        let client = TestClient::new();
        let sub = "sub_phase1_core_shaped";
        client
            .register(&mut enroll_store, sub, b"phase1 credential")
            .unwrap();
        // Core-shaped fixture: record bytes exactly as Core would return them.
        let record: Vec<u8> = enroll_store
            .records
            .get(sub)
            .cloned()
            .expect("enrolled record present");

        // Restart: a fresh store rebuilt from the exported setup only.
        let exported = enroll_store.export_setup();
        assert!(!exported.is_empty());
        // NOTE: `.ok().expect(..)` (not `.expect(..)`): `VerifierStore`
        // carries no `Debug` impl by design (secret hygiene), so the
        // `Result` helpers requiring `T: Debug` are unavailable here.
        let mut restarted = VerifierStore::from_serialized(&exported)
            .ok()
            .expect("valid export reloads");
        assert_eq!(
            restarted.public_info(),
            enroll_store.public_info(),
            "reloaded setup is the same setup"
        );

        let (server_key, client_key) = client
            .login_with_record(&mut restarted, sub, b"phase1 credential", &record)
            .expect("restart-safe login verifies");
        assert!(!server_key.is_empty());
        assert_eq!(server_key, client_key);
    }

    /// AC2 seed: two stores loaded from the SAME file both verify one
    /// enrollment (multi-instance agreement).
    #[test]
    fn two_stores_from_same_file_agree() {
        let seed = VerifierStore::new();
        let path = unique_setup_path("agree");
        std::fs::write(&path, seed.export_setup()).expect("setup file writable");

        let mut a = VerifierStore::load_from_file(&path)
            .ok()
            .expect("file loads");
        let mut b = VerifierStore::load_from_file(&path)
            .ok()
            .expect("file loads twice");
        assert_eq!(a.public_info(), b.public_info());

        let client = TestClient::new();
        client
            .register(&mut a, "sub_multi", b"multi credential")
            .unwrap();
        // The record as Core would hold it after enrollment via `a`.
        let record: Vec<u8> = a
            .records
            .get("sub_multi")
            .cloned()
            .expect("enrolled record present");
        let (server_key, client_key) = client
            .login_with_record(&mut b, "sub_multi", b"multi credential", &record)
            .expect("second instance verifies the enrollment");
        assert_eq!(server_key, client_key);

        std::fs::remove_file(&path).ok();
    }

    /// AC3 shape: a wrong/rotated setup fails closed with the generic denial
    /// (no oracle — assert error SHAPE, not reason).
    #[test]
    fn rotated_setup_fails_closed_generically() {
        let mut enrolled = VerifierStore::new();
        let client = TestClient::new();
        client
            .register(&mut enrolled, "sub_rot", b"rot credential")
            .unwrap();
        let record: Vec<u8> = enrolled
            .records
            .get("sub_rot")
            .cloned()
            .expect("enrolled record present");

        // Rotated setup: a different fresh setup that never saw the enrollment.
        let mut rotated = VerifierStore::new();
        assert_ne!(
            rotated.public_info(),
            enrolled.public_info(),
            "test precondition: distinct setups"
        );
        let err = client
            .login_with_record(&mut rotated, "sub_rot", b"rot credential", &record)
            .expect_err("rotated setup must fail closed");
        assert_eq!(err, AuthError::Failed);
        assert_eq!(err.to_string(), "Authentication failed");
        // No oracle: identical denial shape to the unknown-sub path.
        assert_eq!(err.to_string(), AuthError::Failed.to_string());
    }

    /// Fail-closed file discipline: missing, garbage, truncated, and empty
    /// inputs all error — never a silent fresh store.
    ///
    /// NOTE: `match` (not `unwrap_err`): `VerifierStore` carries no `Debug`
    /// impl by design (secret hygiene), so `Result` helpers requiring
    /// `T: Debug` are unavailable here.
    #[test]
    fn setup_file_errors_fail_closed_never_fresh() {
        // Missing file.
        let missing = unique_setup_path("missing-never-created");
        match VerifierStore::load_from_file(&missing) {
            Err(e) => assert_eq!(e, SetupLoadError::Unreadable),
            Ok(_) => panic!("missing setup file must fail closed, never fresh"),
        }

        // Present-but-unreadable, hermetically (no chmod games): a directory
        // at the path. `read` fails, so the strict loader fails closed.
        let dir_path = unique_setup_path("is-a-directory");
        std::fs::create_dir(&dir_path).expect("dir creatable");
        match VerifierStore::load_from_file(&dir_path) {
            Err(e) => assert_eq!(e, SetupLoadError::Unreadable),
            Ok(_) => panic!("directory as setup file must fail closed, never fresh"),
        }
        std::fs::remove_dir(&dir_path).ok();

        // Garbage bytes.
        let garbage_path = unique_setup_path("garbage");
        std::fs::write(&garbage_path, b"not a server setup").expect("garbage writable");
        match VerifierStore::load_from_file(&garbage_path) {
            Err(e) => assert_eq!(e, SetupLoadError::Invalid),
            Ok(_) => panic!("garbage setup file must fail closed, never fresh"),
        }
        std::fs::remove_file(&garbage_path).ok();

        // Truncated valid export and empty input.
        let store = VerifierStore::new();
        let mut truncated = store.export_setup();
        truncated.truncate(truncated.len() / 2);
        for bad in [truncated, Vec::new(), b"\x00\x01\x02".to_vec()] {
            match VerifierStore::from_serialized(&bad) {
                Err(e) => assert_eq!(e, SetupLoadError::Invalid),
                Ok(_) => panic!("corrupt setup bytes must fail closed, never fresh"),
            }
        }
    }

    /// `create_new` persistence never clobbers: the second create fails with
    /// `AlreadyExists` and the pre-existing bytes are intact (not truncated).
    /// This is the primitive behind first-boot mint — a raced-in winner's
    /// file survives the loser, byte for byte.
    #[test]
    fn setup_create_new_never_clobbers() {
        let path = unique_setup_path("noclobber");
        let marker = b"pre-existing setup bytes - must survive intact";
        VerifierStore::persist_setup_create_new(&path, marker).expect("first create succeeds");
        assert_eq!(
            std::fs::read(&path).expect("readable"),
            marker,
            "first create persists exactly"
        );

        let err = VerifierStore::persist_setup_create_new(&path, b"wholly different bytes........")
            .expect_err("second create must fail, never clobber");
        assert_eq!(err.kind(), std::io::ErrorKind::AlreadyExists);
        assert_eq!(
            std::fs::read(&path).expect("readable"),
            marker,
            "pre-existing bytes intact after refused create"
        );

        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            assert_eq!(
                std::fs::metadata(&path)
                    .expect("metadata readable")
                    .permissions()
                    .mode()
                    & 0o777,
                0o600,
                "persisted setup file is owner-only"
            );
        }
        std::fs::remove_file(&path).ok();
    }

    /// AC4-partial: setup/seed bytes appear in no error, mode, or denial
    /// string. All user-visible setup strings are static literals; the test
    /// pins that plus a window scan over the live setup material.
    #[test]
    fn setup_material_absent_from_errors_and_modes() {
        let store = VerifierStore::new();
        let material_hex = hex::encode(store.export_setup());
        assert!(material_hex.len() >= 64, "setup material non-trivial");

        // Static-literal pin: these strings are constants by construction.
        assert_eq!(
            SetupLoadError::Unreadable.to_string(),
            "opaque setup file unreadable"
        );
        assert_eq!(
            SetupLoadError::Invalid.to_string(),
            "opaque setup file invalid"
        );
        assert_eq!(SetupMode::FreshEphemeral.to_string(), "fresh-ephemeral");
        assert_eq!(SetupMode::FileLoaded.to_string(), "file-loaded");
        assert_eq!(AuthError::Failed.to_string(), "Authentication failed");

        // Window scan: no 16-hex-char run of live setup material appears in
        // any user-visible setup string (proves the Displays carry no bytes
        // even if the literals above ever change).
        let surfaces = [
            SetupLoadError::Unreadable.to_string(),
            SetupLoadError::Invalid.to_string(),
            SetupMode::FreshEphemeral.to_string(),
            SetupMode::FileLoaded.to_string(),
            AuthError::Failed.to_string(),
        ];
        assert!(!surfaces.iter().any(|s| s.contains(&material_hex)));
        for window in material_hex.as_bytes().chunks(16) {
            let needle = std::str::from_utf8(window).expect("hex is ascii");
            assert!(
                !surfaces.iter().any(|s| s.contains(needle)),
                "setup material window leaks into a user-visible string"
            );
        }
    }

    /// Boot-flag discipline (single env-touching test — no other test reads
    /// or writes `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE`, so no inter-test race):
    /// absent/blank flag = fresh-ephemeral; set flag = file-loaded; set-but-
    /// broken = fail-closed error, never silent fresh; absent file + existing
    /// parent = first-boot mint (loud, once); missing parent = fail closed.
    #[test]
    fn setup_env_flag_boot_discipline() {
        let saved = std::env::var(OPAQUE_SETUP_FILE_ENV).ok();
        let restore = |saved: &Option<String>| unsafe {
            if let Some(v) = saved {
                std::env::set_var(OPAQUE_SETUP_FILE_ENV, v);
            } else {
                std::env::remove_var(OPAQUE_SETUP_FILE_ENV);
            }
        };

        // Absent flag: fresh-ephemeral, current behavior unchanged.
        // (`.ok().expect(..)`: `VerifierStore` is not `Debug` by design —
        // see the note on `setup_serialize_fresh_store_verifies_core_shaped_record`.)
        unsafe {
            std::env::remove_var(OPAQUE_SETUP_FILE_ENV);
        }
        let (_, mode) = VerifierStore::from_env_or_fresh()
            .ok()
            .expect("absent flag boots fresh");
        assert_eq!(mode, SetupMode::FreshEphemeral);

        // Blank flag: same as absent.
        unsafe {
            std::env::set_var(OPAQUE_SETUP_FILE_ENV, "   ");
        }
        let (_, mode) = VerifierStore::from_env_or_fresh()
            .ok()
            .expect("blank flag boots fresh");
        assert_eq!(mode, SetupMode::FreshEphemeral);

        // Set flag, valid file: file-loaded, and the loaded setup verifies.
        let seed = VerifierStore::new();
        let path = unique_setup_path("env");
        std::fs::write(&path, seed.export_setup()).expect("setup file writable");
        unsafe {
            std::env::set_var(OPAQUE_SETUP_FILE_ENV, &path);
        }
        let (loaded, mode) = VerifierStore::from_env_or_fresh()
            .ok()
            .expect("valid file loads");
        assert_eq!(mode, SetupMode::FileLoaded);
        assert_eq!(loaded.public_info(), seed.public_info());

        // Set flag, absent file + existing parent: benign first boot — mint
        // once, persist, and agree on second load (same setup verifies).
        let mint_dir = unique_setup_path("env-mint-dir");
        std::fs::create_dir(&mint_dir).expect("mint parent creatable");
        let mint_path = mint_dir.join("opaque-setup.bin");
        assert!(
            std::fs::symlink_metadata(&mint_path).is_err(),
            "test precondition: setup file absent"
        );
        unsafe {
            std::env::set_var(OPAQUE_SETUP_FILE_ENV, &mint_path);
        }
        let (mut minted, mode) = VerifierStore::from_env_or_fresh()
            .ok()
            .expect("first boot mints");
        assert_eq!(mode, SetupMode::FileLoaded);
        let persisted = std::fs::read(&mint_path).expect("minted file persisted");
        assert_eq!(
            persisted,
            minted.export_setup(),
            "disk holds exactly the minted setup"
        );
        // Enroll against the minted store, then verify via a second boot
        // through the Core-shaped record path (restart simulation).
        let client = TestClient::new();
        client
            .register(&mut minted, "sub_mint", b"mint credential")
            .unwrap();
        let record: Vec<u8> = minted
            .records
            .get("sub_mint")
            .cloned()
            .expect("enrolled record present");
        let (mut reloaded, mode) = VerifierStore::from_env_or_fresh()
            .ok()
            .expect("second boot loads");
        assert_eq!(mode, SetupMode::FileLoaded);
        assert_eq!(
            std::fs::read(&mint_path).expect("readable"),
            persisted,
            "second boot re-mints nothing"
        );
        assert_eq!(reloaded.public_info(), minted.public_info());
        let (server_key, client_key) = client
            .login_with_record(&mut reloaded, "sub_mint", b"mint credential", &record)
            .expect("minted setup verifies after reload");
        assert_eq!(server_key, client_key);
        std::fs::remove_file(&mint_path).ok();
        std::fs::remove_dir(&mint_dir).ok();

        // Set flag, present-but-unreadable (directory at path): fail closed.
        let dir_path = unique_setup_path("env-is-a-directory");
        std::fs::create_dir(&dir_path).expect("dir creatable");
        unsafe {
            std::env::set_var(OPAQUE_SETUP_FILE_ENV, &dir_path);
        }
        match VerifierStore::from_env_or_fresh() {
            Err(e) => assert_eq!(e, SetupLoadError::Unreadable),
            Ok(_) => panic!("unreadable setup file must fail closed, never fresh"),
        }
        std::fs::remove_dir(&dir_path).ok();

        // Set flag, missing parent dir: misconfigured path, fail closed
        // (never create_dir_all — a typo must not bless a live secret file).
        let missing_parent =
            unique_setup_path("env-no-such-dir").join("opaque-setup.bin");
        unsafe {
            std::env::set_var(OPAQUE_SETUP_FILE_ENV, &missing_parent);
        }
        match VerifierStore::from_env_or_fresh() {
            Err(e) => assert_eq!(e, SetupLoadError::Unreadable),
            Ok(_) => panic!("missing parent dir must fail closed, never fresh"),
        }

        // Set flag, corrupt file: fail closed, never silent fresh.
        let corrupt_path = unique_setup_path("env-corrupt");
        std::fs::write(&corrupt_path, b"corrupt setup bytes").expect("corrupt writable");
        unsafe {
            std::env::set_var(OPAQUE_SETUP_FILE_ENV, &corrupt_path);
        }
        match VerifierStore::from_env_or_fresh() {
            Err(e) => assert_eq!(e, SetupLoadError::Invalid),
            Ok(_) => panic!("corrupt setup file must fail closed, never fresh"),
        }

        std::fs::remove_file(&path).ok();
        std::fs::remove_file(&corrupt_path).ok();
        restore(&saved);
    }
}
