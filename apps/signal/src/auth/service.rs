//! `OpaqueAuthService` gRPC handlers (TKT-070 Phase 2).
//!
//! Thin boundary over the existing [`VerifierStore`](crate::auth::opaque)
//! + [`AssertionIssuer`](crate::token) logic (no logic fork: every handler
//!   delegates to those modules and only shapes RPC I/O). RPC-only surface —
//!   no HTTP handlers exist or may be added here (Repair R2).
//!
//! Fail-closed contract: every semantic denial maps to UNAUTHENTICATED with
//! the single generic message `"Authentication failed"` (no enumeration
//! oracle). The asserted `sub` is bound server-side: `StartLogin` records
//! attempt → `sub`, and `FinishLogin` carries no `sub`, so a proven session
//! cannot mint an assertion for another `sub`. Attempts are one-shot at both
//! layers (this map and the store's pending state are consumed on finish),
//! so replays are rejected with the same generic denial.
//!
//! A-narrow edge: when `CSPRNG_CORE_RECORD_ENDPOINT` is set, login reads go
//! to Core via [`CoreRecordClient`] and enrollment fails closed UNAVAILABLE
//! (no `PutRecord` RPC exists yet — writing locally would split-brain state
//! Core can never see). Unset (spike default): the local ephemeral store.

use std::collections::HashMap;
use std::sync::Arc;

use tokio::sync::Mutex;
use tonic::{Request, Response, Status};
use tracing::{info, warn};

use crate::auth::opaque::{AuthError, LoginAttemptId, SetupLoadError, SignalSuite, VerifierStore};
use crate::auth::openbao::{ASSERTION_TRANSIT_MOUNT, OpenBaoReadClient};
use crate::auth::records::{CoreRecordClient, invite_token_from_request};
use crate::grpc::signal::{
    FinishLoginRequest, FinishLoginResponse, FinishRegistrationRequest, FinishRegistrationResponse,
    GetPublicInfoRequest, GetPublicInfoResponse, StartLoginRequest, StartLoginResponse,
    StartRegistrationRequest, StartRegistrationResponse,
    opaque_auth_service_server::OpaqueAuthService as OpaqueAuthProto,
};
use crate::token::{AssertionIssuer, TokenError, now_secs};
use opaque_ke::{RegistrationUpload, ServerRegistration};

/// Single generic denial: the only semantic failure surface (no oracle).
fn denied() -> Status {
    Status::unauthenticated("Authentication failed")
}

fn map_auth(_: AuthError) -> Status {
    denied()
}

fn map_token(_: TokenError) -> Status {
    denied()
}

/// Pure export→issuer mapping (TKT-138; network-free unit seam): a
/// successful export gates through the 32-byte key parser, while ANY fetch
/// failure (network/403/404/shape) or malformed material yields `None`
/// (caller denies generically). The caller owns logging; nothing secret is
/// formatted here.
fn issuer_from_export(exported: Result<String, openbao::Error>) -> Option<AssertionIssuer> {
    AssertionIssuer::from_key_str(&exported.ok()?)
}

/// Bound on tracked login attempts: mirrors the store's pending-login bound
/// so the attempt→`sub` map cannot grow unboundedly either.
const MAX_TRACKED_ATTEMPTS: usize = 1024;

/// Attempt-id wire length in bytes (16-byte random ids).
const ATTEMPT_ID_LEN: usize = 16;

/// `OpaqueAuthService` implementation: shared verifier store, lazily-held
/// assertion issuer, optional narrow Core record client, optional readonly
/// OpenBao client, attempt→`sub` map.
pub struct OpaqueAuthService {
    store: Arc<Mutex<VerifierStore>>,
    /// Process-held assertion issuer (TKT-138): `None` until the first
    /// `finish_login` needing issuance exports the key via `openbao`
    /// (fetch-once-then-hold inside the existing `Arc<Mutex<..>>` shape).
    /// `issue()` itself stays sync; any fetch failure denies generically —
    /// never a silent locally-minted key.
    issuer: Arc<Mutex<Option<AssertionIssuer>>>,
    records: Option<CoreRecordClient>,
    /// Readonly OpenBao client (TKT-133; TKT-138 issuance source):
    /// constructed alongside `CoreRecordClient` (same lifecycle) for
    /// availability. The assertion key is exported through it lazily at
    /// first issuance — never at construction.
    openbao: Option<OpenBaoReadClient>,
    login_subs: Arc<Mutex<HashMap<LoginAttemptId, String>>>,
}

impl OpaqueAuthService {
    /// Production constructor: record client from the environment (`None`
    /// when `CSPRNG_CORE_RECORD_ENDPOINT` is unset — local spike store).
    /// The OpenBao client follows the same lifecycle (`None` when no token
    /// is configured; misconfiguration warns once and stays `None` —
    /// fail-closed, flows unchanged). The assertion issuer starts EMPTY and
    /// is exported once via OpenBao at first issuance (TKT-138
    /// fetch-once-then-hold): construction performs no I/O and mints no
    /// key, so a missing/unreachable OpenBao can never silently fall back
    /// to a per-boot key in the prod path.
    ///
    /// Fail-closed on setup misconfiguration (TKT-162 Phase 1): a set-but-
    /// unreadable/corrupt `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` panics instead of
    /// booting fresh-ephemeral — a silent fresh setup would invalidate every
    /// Core-held record while appearing healthy (the TKT-161 failure mode).
    /// Panic is the only option in this infallible initializer seam (the
    /// gRPC task dies, so auth is unavailable rather than wrong); Phase 2
    /// threads `Result` through the initializer. See [`Self::try_new`] for
    /// the fallible, testable constructor.
    pub fn new() -> Self {
        match Self::try_new() {
            Ok(svc) => svc,
            Err(e) => panic!(
                "opaque setup misconfigured ({e}); refusing fresh-ephemeral fallback (TKT-162)"
            ),
        }
    }

    /// Fallible constructor (TKT-162 Phase 1): the verifier store honors
    /// `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` (file-loaded) or mints fresh
    /// (flag absent); the boot-mode log line fires inside
    /// `VerifierStore::from_env_or_fresh`. All other wiring matches `new`.
    pub fn try_new() -> Result<Self, SetupLoadError> {
        let (store, _mode) = VerifierStore::from_env_or_fresh()?;
        Ok(Self {
            store: Arc::new(Mutex::new(store)),
            issuer: Arc::new(Mutex::new(None)),
            records: CoreRecordClient::from_env(),
            openbao: match OpenBaoReadClient::from_env_with_token() {
                Ok(client) => client,
                Err(e) => {
                    warn!(error = %e, "openbao readonly client misconfigured; continuing without it");
                    None
                }
            },
            login_subs: Arc::new(Mutex::new(HashMap::new())),
        })
    }

    /// Test constructor: always local, never reads the environment.
    #[cfg(test)]
    pub(crate) fn for_tests() -> Self {
        Self::for_tests_with_records(None)
    }

    /// Test constructor with an injectable narrow record client. `Some`
    /// drives enrollment through Core (the relay path); `None` keeps the
    /// local spike store. Never reads the environment.
    #[cfg(test)]
    pub(crate) fn for_tests_with_records(records: Option<CoreRecordClient>) -> Self {
        // Fixed 32-byte test vector (same bytes as the
        // `export_success_wires_deterministic_key` unit's key): a held test
        // issuer gated through the SAME construction seam production uses
        // for the Transit export ("never random per-boot `generate()`",
        // per TKT-214 R1's AC3.11 finding: `for_tests()` must stay
        // env-free). The real L3 `signal-assertion` key is fetched by
        // `ensure_issuer()` at first issuance; a test client with no key
        // deployed and none held takes the `issuer.take()` + `openbao:
        // None` path (`absent_client_without_cached_key_denies_...`)
        // instead of a constructor that could never read OpenBao.
        const TEST_ISSUER_KEY_HEX: &str =
            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
        Self {
            store: Arc::new(Mutex::new(VerifierStore::new())),
            issuer: Arc::new(Mutex::new(AssertionIssuer::from_key_str(
                TEST_ISSUER_KEY_HEX,
            ))),
            records,
            openbao: None,
            login_subs: Arc::new(Mutex::new(HashMap::new())),
        }
    }

    /// Readonly OpenBao availability (TKT-133): `true` when a token was
    /// configured and the client constructed. No auth flow reads the
    /// client in this slice — availability hook for follow-ups only.
    pub fn openbao_available(&self) -> bool {
        self.openbao.is_some()
    }

    /// Lazy fetch-once-then-hold for the assertion key (TKT-138): the first
    /// issuance needing a key exports it via the readonly client and holds
    /// it for the process lifetime. No mutex is held across the network
    /// await (shared borrow of the client only; the issuer mutex is locked
    /// briefly to check, then again to store). Any failure — absent client,
    /// network/403/404/shape error, malformed material — denies generically
    /// via the module no-oracle contract with status-only server-side logs,
    /// never key material, never a silent local key.
    async fn ensure_issuer(&self) -> Result<(), Status> {
        if self.issuer.lock().await.is_some() {
            return Ok(());
        }
        let Some(client) = self.openbao.as_ref() else {
            warn!("signal assertion issuance denied: no openbao client held");
            return Err(denied());
        };
        let exported = client.export_hmac_key(ASSERTION_TRANSIT_MOUNT).await;
        if let Err(e) = &exported {
            warn!(error = %e, "signal assertion key export failed; denying issuance");
        }
        match issuer_from_export(exported) {
            Some(fetched) => {
                *self.issuer.lock().await = Some(fetched);
                Ok(())
            }
            None => {
                warn!("signal assertion issuance denied: no usable assertion key");
                Err(denied())
            }
        }
    }

    /// Enrollment writes through Core when configured (`CSPRNG_CORE_RECORD_ENDPOINT`);
    /// local spike store used only when remote is absent (interim). Fail-closed
    /// remains: unreachable Core or denied call surfaces UNAVAILABLE, never a mock.
    fn enrollment_allowed(&self) -> Result<(), Status> {
        Ok(())
    }
}

impl Default for OpaqueAuthService {
    fn default() -> Self {
        Self::new()
    }
}

#[tonic::async_trait]
impl OpaqueAuthProto for OpaqueAuthService {
    async fn get_public_info(
        &self,
        _request: Request<GetPublicInfoRequest>,
    ) -> Result<Response<GetPublicInfoResponse>, Status> {
        let public_info = self.store.lock().await.public_info();
        info!("opaque get_public_info served");
        Ok(Response::new(GetPublicInfoResponse { public_info }))
    }

    async fn start_registration(
        &self,
        request: Request<StartRegistrationRequest>,
    ) -> Result<Response<StartRegistrationResponse>, Status> {
        self.enrollment_allowed()?;
        let req = request.into_inner();
        let response = self
            .store
            .lock()
            .await
            .enroll_start(&req.sub, &req.registration_request)
            .map_err(map_auth)?;
        info!(sub = %req.sub, "opaque start_registration");
        Ok(Response::new(StartRegistrationResponse {
            registration_response: response,
        }))
    }

    async fn finish_registration(
        &self,
        request: Request<FinishRegistrationRequest>,
    ) -> Result<Response<FinishRegistrationResponse>, Status> {
        self.enrollment_allowed()?;
        // Pure relay: capture the opaque metadata value before consuming the
        // Request. No verification, interpretation or logging in Signal —
        // Core owns the token-presence branch and all verification.
        let invite_token = invite_token_from_request(&request);
        let req = request.into_inner();
        if let Some(records) = &self.records {
            // A-narrow: remote-configured insertion through Core (`public.opaque_records`).
            let upload = RegistrationUpload::<SignalSuite>::deserialize(&req.registration_upload)
                .map_err(|_| denied())?;
            let record_bytes = ServerRegistration::<SignalSuite>::finish(upload)
                .serialize()
                .to_vec();
            records
                .put_record(&req.sub, record_bytes, invite_token.as_ref())
                .await?;
        } else {
            self.store
                .lock()
                .await
                .enroll_finish(&req.sub, &req.registration_upload)
                .map_err(map_auth)?;
        }
        info!(sub = %req.sub, "opaque finish_registration");
        Ok(Response::new(FinishRegistrationResponse {}))
    }

    async fn start_login(
        &self,
        request: Request<StartLoginRequest>,
    ) -> Result<Response<StartLoginResponse>, Status> {
        let req = request.into_inner();
        {
            let subs = self.login_subs.lock().await;
            if subs.len() >= MAX_TRACKED_ATTEMPTS {
                return Err(denied());
            }
        }
        let (attempt, response) = if let Some(records) = &self.records {
            // A-narrow read: fetch the record from Core, then run the exact
            // local proof-verify path (`None` = unknown `sub` dummy path).
            // Transport/Core denials fail closed UNAVAILABLE via the client.
            let record = records.get_record(&req.sub).await?;
            self.store
                .lock()
                .await
                .login_start_with_record(&req.sub, &req.credential_request, record.as_deref())
                .map_err(map_auth)?
        } else {
            self.store
                .lock()
                .await
                .login_start(&req.sub, &req.credential_request)
                .map_err(map_auth)?
        };
        self.login_subs
            .lock()
            .await
            .insert(attempt, req.sub.clone());
        info!(sub = %req.sub, "opaque start_login");
        Ok(Response::new(StartLoginResponse {
            attempt_id: attempt.to_vec(),
            credential_response: response,
        }))
    }

    async fn finish_login(
        &self,
        request: Request<FinishLoginRequest>,
    ) -> Result<Response<FinishLoginResponse>, Status> {
        let req = request.into_inner();
        if req.attempt_id.len() != ATTEMPT_ID_LEN {
            return Err(denied());
        }
        let mut attempt = [0u8; ATTEMPT_ID_LEN];
        attempt.copy_from_slice(&req.attempt_id);
        // Consume the attempt→`sub` binding first: one-shot at this layer
        // too, so replays fail identically whether the store or this map is
        // consulted first.
        let sub = self
            .login_subs
            .lock()
            .await
            .remove(&attempt)
            .ok_or_else(denied)?;
        let _session_key = self
            .store
            .lock()
            .await
            .login_finish(&attempt, &req.credential_finalization)
            .map_err(map_auth)?;
        // Proof verified for the bound `sub`: ensure the Transit-fetched key
        // is held (TKT-138 fetch-once-then-hold; fail-closed denial when no
        // usable key), then issue the short-lived HMAC-bytes assertion (NOT
        // a JWT; Core derives tenancy/roles). `issue()` stays sync.
        self.ensure_issuer().await?;
        let assertion = self
            .issuer
            .lock()
            .await
            .as_mut()
            .ok_or_else(denied)?
            .issue(&sub, now_secs())
            .map_err(map_token)?;
        info!(sub = %sub, "opaque finish_login issued assertion");
        Ok(Response::new(FinishLoginResponse { assertion }))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use opaque_ke::{
        ClientLogin, ClientLoginFinishParameters, ClientRegistration,
        ClientRegistrationFinishParameters, CredentialResponse, Identifiers, RegistrationResponse,
    };
    use rand::rngs::OsRng;

    use crate::auth::opaque::{SignalSuite, client_ksf_memory_constrained};

    /// Test client driving the RPC handlers exactly as the Serenity WASM
    /// client does: `start*` with the raw credential, `finish*` with the
    /// mirrored Argon2id KSF. Same `opaque-ke` core (4.0.0), same suite, same
    /// KSF params — so these bytes have the Serenity message shapes.
    struct RpcTestClient {
        svc: OpaqueAuthService,
        ksf: crate::auth::opaque::ClientKsf,
    }

    impl RpcTestClient {
        fn new() -> Self {
            Self {
                svc: OpaqueAuthService::for_tests(),
                ksf: client_ksf_memory_constrained().expect("valid mirrored KSF params"),
            }
        }

        async fn register(&self, sub: &str, credential: &[u8]) {
            let mut rng = OsRng;
            let start = ClientRegistration::<SignalSuite>::start(&mut rng, credential).unwrap();
            let resp = self
                .svc
                .start_registration(Request::new(StartRegistrationRequest {
                    sub: sub.to_string(),
                    registration_request: start.message.serialize().to_vec(),
                }))
                .await
                .expect("start_registration succeeds")
                .into_inner();
            let finish = start
                .state
                .finish(
                    &mut rng,
                    credential,
                    RegistrationResponse::deserialize(&resp.registration_response).unwrap(),
                    ClientRegistrationFinishParameters::new(
                        Identifiers::default(),
                        Some(&self.ksf),
                    ),
                )
                .unwrap();
            self.svc
                .finish_registration(Request::new(FinishRegistrationRequest {
                    sub: sub.to_string(),
                    registration_upload: finish.message.serialize().to_vec(),
                }))
                .await
                .expect("finish_registration succeeds");
        }

        /// Full login through the RPC handlers; returns the assertion bytes.
        async fn login(&self, sub: &str, credential: &[u8]) -> Vec<u8> {
            let mut rng = OsRng;
            let start = ClientLogin::<SignalSuite>::start(&mut rng, credential).unwrap();
            let resp = self
                .svc
                .start_login(Request::new(StartLoginRequest {
                    sub: sub.to_string(),
                    credential_request: start.message.serialize().to_vec(),
                }))
                .await
                .expect("start_login succeeds")
                .into_inner();
            let finish = start
                .state
                .finish(
                    &mut rng,
                    credential,
                    CredentialResponse::deserialize(&resp.credential_response).unwrap(),
                    ClientLoginFinishParameters::new(None, Identifiers::default(), Some(&self.ksf)),
                )
                .unwrap();
            self.svc
                .finish_login(Request::new(FinishLoginRequest {
                    attempt_id: resp.attempt_id,
                    credential_finalization: finish.message.serialize().to_vec(),
                }))
                .await
                .expect("finish_login succeeds")
                .into_inner()
                .assertion
        }
    }

    /// Service-level relay fixture: a valid OPAQUE registration upload
    /// carrying an incoming `x-invite-token` must reach the fake Core
    /// byte-identically. Signal never parses, validates or logs the value.
    #[tokio::test]
    async fn finish_registration_relays_invite_token_to_core_verbatim() {
        const TOKEN: &str = "signed.service/token+value:xyz789==";
        let (endpoint, core, server) =
            crate::auth::records::test_support::spawn_capturing_core().await;
        let svc =
            OpaqueAuthService::for_tests_with_records(Some(CoreRecordClient::for_tests(endpoint)));

        let logs = crate::auth::records::test_support::LogCapture::default();
        let subscriber = tracing_subscriber::fmt()
            .with_writer(logs.clone())
            .with_ansi(false)
            .finish();
        let guard = tracing::subscriber::set_default(subscriber);

        // Drive a real OPAQUE registration (start + finish) through the RPC
        // handlers, attaching the opaque metadata to the finish request
        // exactly as the gateway presents it.
        let mut rng = OsRng;
        let sub = "sub_service_relay";
        let credential = b"service relay credential";
        let start = ClientRegistration::<SignalSuite>::start(&mut rng, credential).unwrap();
        let start_resp = svc
            .start_registration(Request::new(StartRegistrationRequest {
                sub: sub.to_string(),
                registration_request: start.message.serialize().to_vec(),
            }))
            .await
            .expect("start_registration succeeds")
            .into_inner();
        let finish = start
            .state
            .finish(
                &mut rng,
                credential,
                RegistrationResponse::deserialize(&start_resp.registration_response).unwrap(),
                ClientRegistrationFinishParameters::new(
                    Identifiers::default(),
                    Some(&client_ksf_memory_constrained().expect("valid mirrored KSF params")),
                ),
            )
            .unwrap();
        let mut finish_req = Request::new(FinishRegistrationRequest {
            sub: sub.to_string(),
            registration_upload: finish.message.serialize().to_vec(),
        });
        finish_req.metadata_mut().insert(
            crate::auth::records::INVITE_TOKEN_KEY,
            TOKEN.parse().expect("fixture header"),
        );
        svc.finish_registration(finish_req)
            .await
            .expect("finish_registration succeeds");
        drop(guard);
        server.abort();

        let puts = core.puts.lock().expect("capture lock");
        assert_eq!(puts.len(), 1, "exactly one PutRecord reached Core");
        let relayed = puts[0]
            .metadata
            .get(crate::auth::records::INVITE_TOKEN_KEY)
            .expect("x-invite-token attached on outgoing PutRecord");
        assert_eq!(
            relayed.as_bytes(),
            TOKEN.as_bytes(),
            "byte-identical relay through finish_registration"
        );
        assert_eq!(puts[0].sub, sub);
        assert!(!puts[0].record.is_empty(), "real OPAQUE record uploaded");

        let captured = logs.0.lock().expect("log lock");
        let text = String::from_utf8_lossy(&captured);
        assert!(!text.contains(TOKEN), "Signal must not log the token value");
    }

    /// Service-level proof: a Core `AlreadyExists` conflict reached through
    /// the RPC keeps its code and message instead of collapsing to the
    /// generic `UNAVAILABLE` every other denial maps to.
    #[tokio::test]
    async fn core_status_already_exists_surfaces_from_finish_registration() {
        let (endpoint, core, server) =
            crate::auth::records::test_support::spawn_capturing_core().await;
        core.set_put_error(tonic::Code::AlreadyExists, "email is already taken");
        let svc =
            OpaqueAuthService::for_tests_with_records(Some(CoreRecordClient::for_tests(endpoint)));

        let mut rng = OsRng;
        let sub = "sub_service_conflict";
        let credential = b"service conflict credential";
        let start = ClientRegistration::<SignalSuite>::start(&mut rng, credential).unwrap();
        let start_resp = svc
            .start_registration(Request::new(StartRegistrationRequest {
                sub: sub.to_string(),
                registration_request: start.message.serialize().to_vec(),
            }))
            .await
            .expect("start_registration succeeds")
            .into_inner();
        let finish = start
            .state
            .finish(
                &mut rng,
                credential,
                RegistrationResponse::deserialize(&start_resp.registration_response).unwrap(),
                ClientRegistrationFinishParameters::new(
                    Identifiers::default(),
                    Some(&client_ksf_memory_constrained().expect("valid mirrored KSF params")),
                ),
            )
            .unwrap();

        let err = svc
            .finish_registration(Request::new(FinishRegistrationRequest {
                sub: sub.to_string(),
                registration_upload: finish.message.serialize().to_vec(),
            }))
            .await
            .expect_err("Core conflict must surface through FinishRegistration");
        server.abort();

        assert_eq!(err.code(), tonic::Code::AlreadyExists);
        assert_eq!(err.message(), "email is already taken");
    }

    #[tokio::test]
    async fn registration_login_round_trip_through_rpc_issues_assertion() {
        let client = RpcTestClient::new();
        let sub = "sub_01HX7 rpc round trip";
        let info = client
            .svc
            .get_public_info(Request::new(GetPublicInfoRequest {}))
            .await
            .expect("public info served")
            .into_inner();
        assert!(!info.public_info.is_empty());

        client.register(sub, b"correct horse staple").await;
        let assertion = client.login(sub, b"correct horse staple").await;
        assert!(!assertion.is_empty());

        // The issued assertion verifies against the same issuer and binds
        // the enrolled `sub`.
        let bound = client
            .svc
            .issuer
            .lock()
            .await
            .as_mut()
            .expect("test issuer held")
            .verify(&assertion, now_secs())
            .expect("fresh assertion verifies");
        assert_eq!(bound, sub);
    }

    #[tokio::test]
    async fn unknown_sub_and_wrong_credential_share_generic_error() {
        let client = RpcTestClient::new();
        client
            .register("sub_enrolled", b"enrolled credential")
            .await;
        let expected = "Authentication failed";

        // Unknown `sub`: start still returns a well-formed response (crate
        // dummy-record path), but the proof can never verify.
        let mut rng = OsRng;
        let start = ClientLogin::<SignalSuite>::start(&mut rng, b"any credential").unwrap();
        let resp = client
            .svc
            .start_login(Request::new(StartLoginRequest {
                sub: "sub_unknown".to_string(),
                credential_request: start.message.serialize().to_vec(),
            }))
            .await
            .expect("unknown sub still gets a response")
            .into_inner();
        assert!(!resp.credential_response.is_empty());
        let err = client
            .svc
            .finish_login(Request::new(FinishLoginRequest {
                attempt_id: resp.attempt_id,
                credential_finalization: b"forged finalization".to_vec(),
            }))
            .await
            .expect_err("unknown-sub proof must fail");
        assert_eq!(err.code(), tonic::Code::Unauthenticated);
        assert_eq!(err.message(), expected);

        // Wrong credential against a known `sub`: identical denial shape.
        let mut rng = OsRng;
        let start = ClientLogin::<SignalSuite>::start(&mut rng, b"wrong credential").unwrap();
        let resp = client
            .svc
            .start_login(Request::new(StartLoginRequest {
                sub: "sub_enrolled".to_string(),
                credential_request: start.message.serialize().to_vec(),
            }))
            .await
            .expect("known-sub start succeeds")
            .into_inner();
        // The wrong credential fails client-side finalization first (the
        // server response is well-formed); assert the server-side denial
        // independently via a forged finalization on the live attempt.
        let err = client
            .svc
            .finish_login(Request::new(FinishLoginRequest {
                attempt_id: resp.attempt_id,
                credential_finalization: b"forged finalization".to_vec(),
            }))
            .await
            .expect_err("forged proof must fail");
        assert_eq!(err.code(), tonic::Code::Unauthenticated);
        assert_eq!(err.message(), expected);
    }

    #[tokio::test]
    async fn replayed_finish_rejected_generically() {
        let client = RpcTestClient::new();
        client.register("sub_replay", b"replay credential").await;

        let mut rng = OsRng;
        let start = ClientLogin::<SignalSuite>::start(&mut rng, b"replay credential").unwrap();
        let resp = client
            .svc
            .start_login(Request::new(StartLoginRequest {
                sub: "sub_replay".to_string(),
                credential_request: start.message.serialize().to_vec(),
            }))
            .await
            .expect("start succeeds")
            .into_inner();
        let finish = start
            .state
            .finish(
                &mut rng,
                b"replay credential",
                CredentialResponse::deserialize(&resp.credential_response).unwrap(),
                ClientLoginFinishParameters::new(None, Identifiers::default(), Some(&client.ksf)),
            )
            .unwrap();
        let fin_bytes = finish.message.serialize().to_vec();
        let first = client
            .svc
            .finish_login(Request::new(FinishLoginRequest {
                attempt_id: resp.attempt_id.clone(),
                credential_finalization: fin_bytes.clone(),
            }))
            .await
            .expect("first finish succeeds")
            .into_inner();
        assert!(!first.assertion.is_empty());

        // Same attempt replayed: consumed at both layers, same generic denial.
        let err = client
            .svc
            .finish_login(Request::new(FinishLoginRequest {
                attempt_id: resp.attempt_id,
                credential_finalization: fin_bytes,
            }))
            .await
            .expect_err("replayed finish must fail");
        assert_eq!(err.code(), tonic::Code::Unauthenticated);
        assert_eq!(err.message(), "Authentication failed");

        // Malformed attempt id and unknown attempt: same denial.
        let err = client
            .svc
            .finish_login(Request::new(FinishLoginRequest {
                attempt_id: b"short".to_vec(),
                credential_finalization: b"anything".to_vec(),
            }))
            .await
            .expect_err("malformed attempt must fail");
        assert_eq!(err.message(), "Authentication failed");
        let err = client
            .svc
            .finish_login(Request::new(FinishLoginRequest {
                attempt_id: vec![9u8; 16],
                credential_finalization: b"anything".to_vec(),
            }))
            .await
            .expect_err("unknown attempt must fail");
        assert_eq!(err.message(), "Authentication failed");
    }

    #[tokio::test]
    async fn malformed_and_duplicate_inputs_share_generic_error() {
        let client = RpcTestClient::new();
        let expected = "Authentication failed";

        let err = client
            .svc
            .start_registration(Request::new(StartRegistrationRequest {
                sub: "sub_x".to_string(),
                registration_request: b"not a registration request".to_vec(),
            }))
            .await
            .expect_err("malformed registration denied");
        assert_eq!(err.message(), expected);

        let err = client
            .svc
            .start_login(Request::new(StartLoginRequest {
                sub: "sub_x".to_string(),
                credential_request: b"not a credential request".to_vec(),
            }))
            .await
            .expect_err("malformed login denied");
        assert_eq!(err.message(), expected);

        client.register("sub_dup", b"dup credential").await;
        let mut rng = OsRng;
        let start = ClientRegistration::<SignalSuite>::start(&mut rng, b"dup credential").unwrap();
        let err = client
            .svc
            .start_registration(Request::new(StartRegistrationRequest {
                sub: "sub_dup".to_string(),
                registration_request: start.message.serialize().to_vec(),
            }))
            .await
            .expect_err("duplicate enrollment denied");
        assert_eq!(err.code(), tonic::Code::Unauthenticated);
        assert_eq!(err.message(), expected);
    }

    // --- TKT-138 Transit assertion-key tests ---
    // Offline and network-free: the export→issuer mapping is pure
    // (`issuer_from_export`), and the full-path tests hold `openbao: None`
    // (via `for_tests()`), so `ensure_issuer` short-circuits on the cached
    // issuer or the absent client without ever dialing. No env vars are
    // touched, so no `env_lock` serialization is needed.

    /// Deterministic Transit-export test vector: 32 bytes, hex-encoded
    /// (same bytes as `crate::token`'s `KNOWN_KEY_HEX` unit vector).
    const TRANSIT_TEST_KEY_HEX: &str =
        "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

    #[test]
    fn export_success_wires_deterministic_key() {
        let mut issuer =
            issuer_from_export(Ok(TRANSIT_TEST_KEY_HEX.to_string())).expect("known key gates");
        let now = now_secs();
        let bytes = issuer.issue("sub_transit", now).expect("issues");
        // Cross-verify against an independently gated issuer over the same
        // material: the wired key IS the exported key, byte for byte.
        let mut independent = AssertionIssuer::from_key_str(TRANSIT_TEST_KEY_HEX)
            .expect("same material gates independently");
        assert_eq!(independent.verify(&bytes, now + 60).unwrap(), "sub_transit");
    }

    #[test]
    fn export_failure_maps_to_no_issuer() {
        // Network/403/404/shape failures all deny: the mapping yields
        // nothing to hold, and the caller answers generically.
        let err = openbao::Error::InvalidParameter("tkt-138 test status".into());
        assert!(issuer_from_export(Err(err)).is_none());
    }

    #[test]
    fn export_malformed_material_maps_to_no_issuer() {
        for bad in ["", "not-a-valid-key", "0123456789abcdef"] {
            assert!(
                issuer_from_export(Ok(bad.to_string())).is_none(),
                "malformed export must not wire: {bad:?}"
            );
        }
    }

    #[tokio::test]
    async fn absent_client_without_cached_key_denies_finish_generically() {
        // Production posture in miniature: no OpenBao client, no held key.
        // Registration + start still serve (they never need the key), but
        // the proven login cannot mint: generic denial, never silent local
        // issuance.
        let client = RpcTestClient::new();
        assert!(!client.svc.openbao_available());
        client.svc.issuer.lock().await.take();
        assert!(client.svc.issuer.lock().await.is_none());

        let sub = "sub_absent_openbao";
        client.register(sub, b"absent openbao credential").await;

        let mut rng = OsRng;
        let start =
            ClientLogin::<SignalSuite>::start(&mut rng, b"absent openbao credential").unwrap();
        let resp = client
            .svc
            .start_login(Request::new(StartLoginRequest {
                sub: sub.to_string(),
                credential_request: start.message.serialize().to_vec(),
            }))
            .await
            .expect("start_login succeeds")
            .into_inner();
        let finish = start
            .state
            .finish(
                &mut rng,
                b"absent openbao credential",
                CredentialResponse::deserialize(&resp.credential_response).unwrap(),
                ClientLoginFinishParameters::new(None, Identifiers::default(), Some(&client.ksf)),
            )
            .unwrap();
        let err = client
            .svc
            .finish_login(Request::new(FinishLoginRequest {
                attempt_id: resp.attempt_id,
                credential_finalization: finish.message.serialize().to_vec(),
            }))
            .await
            .expect_err("issuance without a key must fail closed");
        assert_eq!(err.code(), tonic::Code::Unauthenticated);
        assert_eq!(err.message(), "Authentication failed");
        // Still nothing held: the denial minted no fallback key.
        assert!(client.svc.issuer.lock().await.is_none());
    }

    #[tokio::test]
    async fn wired_transit_key_issues_and_holds_without_openbao() {
        // Fetch-success in miniature: wire the deterministic export exactly
        // as `ensure_issuer` would store it, then prove (a) issuance works,
        // (b) each assertion verifies under the exported key, and (c) a
        // second login still issues with `openbao: None` — the hold, not a
        // per-issue fetch.
        let client = RpcTestClient::new();
        let fetched =
            issuer_from_export(Ok(TRANSIT_TEST_KEY_HEX.to_string())).expect("known key gates");
        *client.svc.issuer.lock().await = Some(fetched);

        let sub = "sub_wired_transit";
        client.register(sub, b"wired transit credential").await;
        let first = client.login(sub, b"wired transit credential").await;
        let second = client.login(sub, b"wired transit credential").await;
        assert_ne!(first, second, "fresh jti per issuance");

        for bytes in [&first, &second] {
            let mut independent = AssertionIssuer::from_key_str(TRANSIT_TEST_KEY_HEX)
                .expect("exported material gates independently");
            assert_eq!(independent.verify(bytes, now_secs()).unwrap(), sub);
        }
    }
}
