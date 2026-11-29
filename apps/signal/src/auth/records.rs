//! Narrow Signal→Core record-read client (TKT-070 Phase 2, A-narrow model).
//!
//! Signal computes, Core stores: on the login path the record lives in Core
//! (which resolves `sub` → tenant → record), so Signal fetches it over the
//! narrow [`OpaqueRecordService::GetRecord`](crate::grpc::signal) RPC with a
//! `sub`-only request — never tenancy (Repair R3 derives it server-side at
//! Core mint time).
//!
//! Core-backlog: Core implements the server side; this module ships the
//! client only, and no server implementation may be added here. Fail-closed
//! discipline (no-stub rule): when the Core endpoint is absent the client is
//! not constructed at all ([`CoreRecordClient::from_env`] returns `None`);
//! when constructed but Core is unreachable or denies, every failure maps to
//! `UNAVAILABLE` — never a mocked record, never a default. The sole exception
//! is `PutRecord`'s `ALREADY_EXISTS` (Core's already-ruled `email is already
//! taken` conflict, TKT-331), preserved verbatim so the Gateway can answer
//! HTTP 409 `email_taken` (TKT-331i); every other code stays generic. A
//! well-formed `found = false` yields `None` so the caller takes its
//! constant-time dummy-record path (unknown/known-`sub` timing matches by
//! construction).

use std::time::Duration;

use tonic::metadata::{Ascii, MetadataValue};
use tonic::{Request, Status};

use crate::auth::opaque::MAX_SUB_LEN;
use crate::grpc::signal::{
    GetRecordRequest, PutRecordRequest, opaque_record_service_client::OpaqueRecordServiceClient,
};

/// Per-call deadline for the record read (matches the TKT-049 5s
/// fail-fast precedent for mesh-internal dials).
const RECORD_RPC_TIMEOUT_SECS: u64 = 5;

/// Single generic denial for this edge: transport shape stays
/// indistinguishable whether Core is down, slow, or misconfigured.
fn unavailable() -> Status {
    Status::unavailable("Authentication failed")
}

/// Metadata key the gateway presents the invite capability under. Signal is
/// a pure relay: Core owns verification and the token-presence branch.
pub(crate) const INVITE_TOKEN_KEY: &str = "x-invite-token";

/// Pure relay of the incoming metadata value: clone the opaque bytes as-is.
/// No parse, decode, validation, length check, interpretation or logging.
/// `None` when the header is absent, so the normal consumer path is unchanged.
pub(crate) fn invite_token_from_request<T>(request: &Request<T>) -> Option<MetadataValue<Ascii>> {
    request.metadata().get(INVITE_TOKEN_KEY).cloned()
}

/// Narrow record-read client: holds only the Core endpoint. No cache, no
/// fallback, no mock.
#[derive(Debug, Clone)]
pub struct CoreRecordClient {
    endpoint: String,
}

impl CoreRecordClient {
    /// Build from the environment. Returns `None` when
    /// `CSPRNG_CORE_RECORD_ENDPOINT` is unset or blank — the caller then uses
    /// the local spike store and this client is never constructed.
    pub fn from_env() -> Option<Self> {
        std::env::var("CSPRNG_CORE_RECORD_ENDPOINT")
            .ok()
            .filter(|v| !v.trim().is_empty())
            .map(|endpoint| Self { endpoint })
    }

    /// Test constructor: bind directly to a hermetic fake Core endpoint.
    /// Never reads the environment, so it cannot race the env-owned fixture.
    #[cfg(test)]
    pub(crate) fn for_tests(endpoint: String) -> Self {
        Self { endpoint }
    }

    /// Narrow read: `sub` in, stored record bytes out.
    ///
    /// Returns `Ok(None)` for unknown `sub` (well-formed `found = false` —
    /// caller takes the dummy path); `Err(UNAVAILABLE)` for every transport
    /// or Core-side denial. Malformed `sub` is denied before dialing so no
    /// invalid request ever leaves the process.
    pub async fn get_record(&self, sub: &str) -> Result<Option<Vec<u8>>, Status> {
        if sub.is_empty() || sub.len() > MAX_SUB_LEN {
            return Err(Status::unauthenticated("Authentication failed"));
        }
        let channel = tonic::transport::Endpoint::from_shared(self.endpoint.clone())
            .map_err(|_| unavailable())?
            .timeout(Duration::from_secs(RECORD_RPC_TIMEOUT_SECS))
            .connect()
            .await
            .map_err(|_| unavailable())?;
        let mut client = OpaqueRecordServiceClient::new(channel);
        let response = client
            .get_record(GetRecordRequest {
                sub: sub.to_string(),
                // TKT-191: the tenant channel the read was presented
                // through (opaque tenant id). Sent EMPTY here, which is
                // the channel-less regime and is byte-identical to every
                // pre-TKT-191 request: the B1/operator shared login and
                // the legacy single-scope rows resolve server-side exactly
                // as before. This call site has NO resolved channel in
                // scope — Signal's `start_login` is keyed by `sub` alone,
                // and the tenant context the gateway resolves
                // (TKT-129) has not been threaded into the OPAQUE RPCs —
                // so the honest shape is the channel-less one rather than
                // a guess. Core resolves a PRESENTED id through the
                // tenant directory and fails a present-but-unresolvable
                // one closed, so when the channel does arrive here it
                // cannot name a schema. Follow-up for the S3b/S5 lanes:
                // thread the channel into this call once Signal's entry
                // carries one.
                tenant_id: String::new(),
            })
            .await
            .map_err(|_| unavailable())?
            .into_inner();
        if response.found {
            Ok(Some(response.record))
        } else {
            Ok(None)
        }
    }

    /// Narrow write: `sub` + record bytes in; upserts.
    /// An optional invite-token metadata value is relayed verbatim — Signal
    /// never inspects it; Core decides whether it authorizes the write.
    /// Returns `Err(UNAVAILABLE)` for transport/Core-side denials, except a
    /// Core `ALREADY_EXISTS` conflict, which is preserved verbatim for the
    /// Gateway's HTTP 409 mapping.
    pub async fn put_record(
        &self,
        sub: &str,
        record: Vec<u8>,
        invite_token: Option<&MetadataValue<Ascii>>,
    ) -> Result<(), Status> {
        if sub.is_empty() || sub.len() > MAX_SUB_LEN {
            return Err(Status::unauthenticated("Authentication failed"));
        }
        let channel = tonic::transport::Endpoint::from_shared(self.endpoint.clone())
            .map_err(|_| unavailable())?
            .timeout(Duration::from_secs(RECORD_RPC_TIMEOUT_SECS))
            .connect()
            .await
            .map_err(|_| unavailable())?;
        let mut client = OpaqueRecordServiceClient::new(channel);
        let mut request = Request::new(PutRecordRequest {
            sub: sub.to_string(),
            record,
        });
        if let Some(token) = invite_token {
            request
                .metadata_mut()
                .insert(INVITE_TOKEN_KEY, token.clone());
        }
        client.put_record(request).await.map_err(|status| {
            if status.code() == tonic::Code::AlreadyExists {
                status
            } else {
                unavailable()
            }
        })?;
        Ok(())
    }
}

/// Hermetic in-process fake Core + log capture used by the relay fixtures
/// here and in the `finish_registration` fixture in `auth::service`.
#[cfg(test)]
pub(crate) mod test_support {
    use std::sync::{Arc, Mutex};

    use tonic::metadata::MetadataMap;

    use super::{GetRecordRequest, PutRecordRequest, Request, Status};
    use crate::grpc::signal::{
        GetRecordResponse, PutRecordResponse,
        opaque_record_service_server::{OpaqueRecordService, OpaqueRecordServiceServer},
    };

    #[derive(Debug)]
    pub(crate) struct CapturedPut {
        pub(crate) metadata: MetadataMap,
        pub(crate) sub: String,
        pub(crate) record: Vec<u8>,
    }

    #[derive(Clone, Default)]
    pub(crate) struct CapturingCore {
        pub(crate) puts: Arc<Mutex<Vec<CapturedPut>>>,
        put_error: Arc<Mutex<Option<(tonic::Code, String)>>>,
    }

    impl CapturingCore {
        /// Inject the status the fake Core returns from `PutRecord`. Unset by
        /// default, so every existing fixture still sees a successful write.
        pub(crate) fn set_put_error(&self, code: tonic::Code, message: &str) {
            *self.put_error.lock().expect("put-error lock") = Some((code, message.to_string()));
        }
    }

    #[tonic::async_trait]
    impl OpaqueRecordService for CapturingCore {
        async fn get_record(
            &self,
            _request: Request<GetRecordRequest>,
        ) -> Result<tonic::Response<GetRecordResponse>, Status> {
            Ok(tonic::Response::new(GetRecordResponse {
                record: Vec::new(),
                found: false,
            }))
        }

        async fn put_record(
            &self,
            request: Request<PutRecordRequest>,
        ) -> Result<tonic::Response<PutRecordResponse>, Status> {
            let metadata = request.metadata().clone();
            let body = request.into_inner();
            self.puts.lock().expect("capture lock").push(CapturedPut {
                metadata,
                sub: body.sub,
                record: body.record,
            });
            let put_error = self.put_error.lock().expect("put-error lock").clone();
            if let Some((code, message)) = put_error {
                return Err(Status::new(code, message));
            }
            Ok(tonic::Response::new(PutRecordResponse {}))
        }
    }

    /// Bind a loopback-only fake Core; return its endpoint, the capture
    /// handle, and the serving task (abort it at fixture end).
    pub(crate) async fn spawn_capturing_core()
    -> (String, CapturingCore, tokio::task::JoinHandle<()>) {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0")
            .await
            .expect("loopback listener binds");
        let addr = listener.local_addr().expect("local addr");
        let core = CapturingCore::default();
        let service = core.clone();
        let incoming = async_stream::stream! {
            loop {
                match listener.accept().await {
                    Ok((stream, _)) => yield Ok::<_, std::io::Error>(stream),
                    Err(err) => yield Err(err),
                }
            }
        };
        let task = tokio::spawn(async move {
            tonic::transport::Server::builder()
                .add_service(OpaqueRecordServiceServer::new(service))
                .serve_with_incoming(incoming)
                .await
                .expect("fake Core serves");
        });
        (format!("http://{addr}"), core, task)
    }

    /// Thread-scoped tracing writer so a fixture can assert that no emitted
    /// log line carries the relayed token value.
    #[derive(Clone, Default)]
    pub(crate) struct LogCapture(pub(crate) Arc<Mutex<Vec<u8>>>);

    pub(crate) struct LogCaptureWriter(Arc<Mutex<Vec<u8>>>);

    impl std::io::Write for LogCaptureWriter {
        fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
            self.0.lock().expect("log lock").extend_from_slice(buf);
            Ok(buf.len())
        }

        fn flush(&mut self) -> std::io::Result<()> {
            Ok(())
        }
    }

    impl<'a> tracing_subscriber::fmt::MakeWriter<'a> for LogCapture {
        type Writer = LogCaptureWriter;

        fn make_writer(&'a self) -> Self::Writer {
            LogCaptureWriter(self.0.clone())
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::auth::records::test_support::{LogCapture, spawn_capturing_core};

    #[test]
    fn absent_endpoint_yields_no_client() {
        // SAFETY: this test runs in the same process as other tests, but the
        // var is owned by this slice and restored immediately; no other test
        // reads it (service tests use the env-free constructor).
        let saved = std::env::var("CSPRNG_CORE_RECORD_ENDPOINT").ok();
        unsafe {
            std::env::remove_var("CSPRNG_CORE_RECORD_ENDPOINT");
        }
        assert!(CoreRecordClient::from_env().is_none());
        unsafe {
            std::env::set_var("CSPRNG_CORE_RECORD_ENDPOINT", "");
        }
        assert!(CoreRecordClient::from_env().is_none());
        unsafe {
            if let Some(v) = saved {
                std::env::set_var("CSPRNG_CORE_RECORD_ENDPOINT", v);
            } else {
                std::env::remove_var("CSPRNG_CORE_RECORD_ENDPOINT");
            }
        }
    }

    #[tokio::test]
    async fn malformed_sub_denied_before_dial() {
        let client = CoreRecordClient {
            endpoint: "http://127.0.0.1:9".to_string(),
        };
        let err = client.get_record("").await.expect_err("empty sub denied");
        assert_eq!(err.code(), tonic::Code::Unauthenticated);
        assert_eq!(err.message(), "Authentication failed");
        let long = "s".repeat(MAX_SUB_LEN + 1);
        let err = client
            .get_record(&long)
            .await
            .expect_err("overlong sub denied");
        assert_eq!(err.code(), tonic::Code::Unauthenticated);
    }

    #[tokio::test]
    async fn unreachable_core_fails_closed_unavailable() {
        // Nothing listens on 9 (discard): connect refused → UNAVAILABLE,
        // never a mocked record, never a silent success.
        let client = CoreRecordClient {
            endpoint: "http://127.0.0.1:9".to_string(),
        };
        let err = client
            .get_record("sub_probe")
            .await
            .expect_err("unreachable Core must fail closed");
        assert_eq!(err.code(), tonic::Code::Unavailable);
        assert_eq!(err.message(), "Authentication failed");
    }

    #[tokio::test]
    async fn invalid_endpoint_fails_closed_unavailable() {
        let client = CoreRecordClient {
            endpoint: "://not-a-uri".to_string(),
        };
        let err = client
            .get_record("sub_probe")
            .await
            .expect_err("invalid endpoint must fail closed");
        assert_eq!(err.code(), tonic::Code::Unavailable);
        assert_eq!(err.message(), "Authentication failed");
    }

    #[tokio::test]
    async fn put_record_relays_invite_token_metadata_verbatim() {
        const TOKEN: &str = "signed.opaque/token+value:abc123==";
        let (endpoint, core, server) = spawn_capturing_core().await;

        // Gateway-shaped incoming Request: the relay helper clones the
        // opaque metadata value before the Request is consumed.
        let mut incoming = Request::new(());
        incoming
            .metadata_mut()
            .insert(INVITE_TOKEN_KEY, TOKEN.parse().expect("fixture header"));
        let token = invite_token_from_request(&incoming);

        let logs = LogCapture::default();
        let subscriber = tracing_subscriber::fmt()
            .with_writer(logs.clone())
            .with_ansi(false)
            .finish();
        let guard = tracing::subscriber::set_default(subscriber);
        tracing::info!("invite-token capture probe");

        let client = CoreRecordClient { endpoint };
        client
            .put_record("sub_relay", b"record bytes".to_vec(), token.as_ref())
            .await
            .expect("put_record succeeds");
        drop(guard);
        server.abort();

        let puts = core.puts.lock().expect("capture lock");
        assert_eq!(puts.len(), 1);
        let relayed = puts[0]
            .metadata
            .get(INVITE_TOKEN_KEY)
            .expect("x-invite-token attached on outgoing PutRecord");
        assert_eq!(
            relayed.as_bytes(),
            TOKEN.as_bytes(),
            "byte-for-byte relay, no interpretation"
        );
        assert_eq!(puts[0].sub, "sub_relay");
        assert_eq!(puts[0].record, b"record bytes");

        let captured = logs.0.lock().expect("log lock");
        let text = String::from_utf8_lossy(&captured);
        assert!(
            text.contains("invite-token capture probe"),
            "log capture works"
        );
        assert!(!text.contains(TOKEN), "Signal must not log the token value");
    }

    #[tokio::test]
    async fn put_record_without_token_sends_no_invite_metadata() {
        let (endpoint, core, server) = spawn_capturing_core().await;
        let incoming = Request::new(());
        let token = invite_token_from_request(&incoming);
        assert!(token.is_none(), "absent header yields no token");

        let client = CoreRecordClient { endpoint };
        client
            .put_record("sub_plain", vec![7, 8, 9], token.as_ref())
            .await
            .expect("put_record succeeds");
        server.abort();

        let puts = core.puts.lock().expect("capture lock");
        assert_eq!(puts.len(), 1);
        assert!(
            puts[0].metadata.get(INVITE_TOKEN_KEY).is_none(),
            "no-token path attaches no metadata"
        );
        assert_eq!(puts[0].sub, "sub_plain");
        assert_eq!(puts[0].record, vec![7, 8, 9]);
    }

    #[tokio::test]
    async fn core_status_already_exists_surfaces_from_put_record() {
        let (endpoint, core, server) = spawn_capturing_core().await;
        core.set_put_error(tonic::Code::AlreadyExists, "email is already taken");
        let client = CoreRecordClient { endpoint };

        let err = client
            .put_record("sub_conflict", vec![1, 2, 3], None)
            .await
            .expect_err("Core conflict must surface verbatim");
        server.abort();

        assert_eq!(err.code(), tonic::Code::AlreadyExists);
        assert_eq!(err.message(), "email is already taken");
    }

    #[tokio::test]
    async fn core_status_other_code_collapses_to_unavailable() {
        for code in [tonic::Code::Internal, tonic::Code::Unavailable] {
            let (endpoint, core, server) = spawn_capturing_core().await;
            core.set_put_error(code, "internal detail must not leak");
            let client = CoreRecordClient { endpoint };

            let err = client
                .put_record("sub_generic", vec![4, 5, 6], None)
                .await
                .expect_err("every non-conflict code must fail closed");
            server.abort();

            assert_eq!(err.code(), tonic::Code::Unavailable);
            assert_eq!(err.message(), "Authentication failed");
        }
    }
}
