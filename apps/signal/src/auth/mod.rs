//! Internal credential-verification modules (TKT-070 Phase 2 spike).
//!
//! [`opaque`] is the OPAQUE PAKE verifier: salt-serve, proof verification,
//! and record storage against an ephemeral in-memory store. Internal only —
//! it exposes no public surface (Repair R2: no `/api/v1/auth/*` on Signal).
//! Assertion issuance lives in `crate::token`, not here.

pub mod opaque;
