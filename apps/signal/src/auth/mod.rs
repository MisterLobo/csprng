//! Internal credential-verification modules (TKT-070 Phase 2 spike).
//!
//! [`opaque`] is the OPAQUE PAKE verifier: salt-serve, proof verification,
//! and record storage against an ephemeral in-memory store. Internal only —
//! it exposes no public surface (Repair R2: no `/api/v1/auth/*` on Signal).
//! Assertion issuance lives in `crate::token`, not here.
//!
//! [`records`] is the narrow Signal→Core record-read client (A-narrow
//! model; Core-backlog server side — client only here, fail-closed).
//! [`openbao`] is the readonly Signal→OpenBao client (TKT-133: KVv2 reads,
//! Transit key-metadata probes, Transit HMAC datum ops — no admin surface).
//! [`service`] is the thin `OpaqueAuthService` gRPC boundary over both.

pub mod opaque;
pub mod openbao;
pub mod records;
pub mod service;
