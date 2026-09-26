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
//! `UNAVAILABLE` — never a mocked record, never a default. A well-formed
//! `found = false` yields `None` so the caller takes its constant-time
//! dummy-record path (unknown/known-`sub` timing matches by construction).

use std::time::Duration;

use tonic::Status;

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
    /// Returns `Err(UNAVAILABLE)` for transport/Core-side denials.
    pub async fn put_record(&self, sub: &str, record: Vec<u8>) -> Result<(), Status> {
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
        client
            .put_record(PutRecordRequest {
                sub: sub.to_string(),
                record,
            })
            .await
            .map_err(|_| unavailable())?;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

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
}
