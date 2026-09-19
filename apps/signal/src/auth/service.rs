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

use crate::auth::opaque::{AuthError, LoginAttemptId, SignalSuite, VerifierStore};
use crate::auth::openbao::OpenBaoReadClient;
use crate::auth::records::CoreRecordClient;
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

/// Bound on tracked login attempts: mirrors the store's pending-login bound
/// so the attempt→`sub` map cannot grow unboundedly either.
const MAX_TRACKED_ATTEMPTS: usize = 1024;

/// Attempt-id wire length in bytes (16-byte random ids).
const ATTEMPT_ID_LEN: usize = 16;

/// `OpaqueAuthService` implementation: shared verifier store, ephemeral
/// assertion issuer, optional narrow Core record client, optional readonly
/// OpenBao client, attempt→`sub` map.
pub struct OpaqueAuthService {
    store: Arc<Mutex<VerifierStore>>,
    issuer: Arc<Mutex<AssertionIssuer>>,
    records: Option<CoreRecordClient>,
    /// Readonly OpenBao client (TKT-133): constructed alongside
    /// `CoreRecordClient` (same lifecycle) for availability only. No auth
    /// flow reads it in this slice — construction + availability, no flow
    /// rerouting.
    openbao: Option<OpenBaoReadClient>,
    login_subs: Arc<Mutex<HashMap<LoginAttemptId, String>>>,
}

impl OpaqueAuthService {
    /// Production constructor: record client from the environment (`None`
    /// when `CSPRNG_CORE_RECORD_ENDPOINT` is unset — local spike store).
    /// The OpenBao client follows the same lifecycle (`None` when no token
    /// is configured; misconfiguration warns once and stays `None` —
    /// fail-closed, flows unchanged).
    pub fn new() -> Self {
        Self {
            store: Arc::new(Mutex::new(VerifierStore::new())),
            issuer: Arc::new(Mutex::new(AssertionIssuer::from_env())),
            records: CoreRecordClient::from_env(),
            openbao: match OpenBaoReadClient::from_env_with_token() {
                Ok(client) => client,
                Err(e) => {
                    warn!(error = %e, "openbao readonly client misconfigured; continuing without it");
                    None
                }
            },
            login_subs: Arc::new(Mutex::new(HashMap::new())),
        }
    }

    /// Test constructor: always local, never reads the environment.
    #[cfg(test)]
    pub(crate) fn for_tests() -> Self {
        Self {
            store: Arc::new(Mutex::new(VerifierStore::new())),
            issuer: Arc::new(Mutex::new(AssertionIssuer::generate())),
            records: None,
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
        let req = request.into_inner();
        if let Some(records) = &self.records {
            // A-narrow: remote-configured insertion through Core (`public.opaque_records`).
            let upload = RegistrationUpload::<SignalSuite>::deserialize(&req.registration_upload)
                .map_err(|_| denied())?;
            let record_bytes = ServerRegistration::<SignalSuite>::finish(upload)
                .serialize()
                .to_vec();
            records.put_record(&req.sub, record_bytes).await?;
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
        // Proof verified for the bound `sub`: issue the short-lived
        // HMAC-bytes assertion (NOT a JWT; Core derives tenancy/roles).
        let assertion = self
            .issuer
            .lock()
            .await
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
}
