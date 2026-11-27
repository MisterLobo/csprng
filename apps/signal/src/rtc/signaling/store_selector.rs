//! TKT-207ah — `USE_JETSTREAM_STORE_DEFAULT` room-lifecycle selector.
//!
//! The flag is read once at the composition seam, BEFORE the ambient
//! `SIGNAL_JETSTREAM_URL` selector, and one decision drives BOTH halves:
//! the room lifecycle and the presence publisher. There is no independent
//! publisher override, no second environment name and no venue check.
//!
//! The selector itself is pure; the live-composition outcome is classified
//! through a narrow seam ([`finish_live_attempt`]) so connect success, NATS
//! unavailability and internal composition errors are all testable without
//! opening a connection.

/// The single new environment name introduced under this footer.
pub const USE_JETSTREAM_STORE_DEFAULT: &str = "USE_JETSTREAM_STORE_DEFAULT";

/// The closed vocabulary of the flag. Only byte-exact lowercase values
/// count; unset or empty means "no override".
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StoreDefault {
    /// Force live JetStream KV + `JetStreamPresencePublisher` in any venue.
    ForceJetStream,
    /// Actively force in-memory lifecycle + `InMemoryPresencePublisher`
    /// in any venue, overriding a set `SIGNAL_JETSTREAM_URL`.
    ForceInMemory,
    /// Unset/empty: no override; follow the ambient URL selector.
    Ambient,
    /// Anything else: fail closed, refuse to serve.
    Invalid,
}

/// Pure parse of the raw flag value. No defaulting for malformed values.
#[must_use]
pub fn parse_store_default(value: Option<&str>) -> StoreDefault {
    match value {
        Some("true") => StoreDefault::ForceJetStream,
        Some("false") => StoreDefault::ForceInMemory,
        None | Some("") => StoreDefault::Ambient,
        Some(_) => StoreDefault::Invalid,
    }
}

/// The composition target, decided before any connect is attempted.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StoreTarget {
    /// Live KV lifecycle + JetStream publisher over one cloned context.
    LiveJetStream,
    /// In-memory lifecycle + in-memory publisher.
    InMemory,
    /// Invalid flag value: refuse to serve, no listener bind.
    RefuseInvalid,
    /// Forced live without the URL carrier: refuse to serve.
    RefuseMissingUrl,
}

/// Pure selector: flag first, ambient URL second. `false` overrides a set
/// URL in ANY venue; only unset/empty falls through to the ambient choice.
#[must_use]
pub fn select_store_target(flag: Option<&str>, url: Option<&str>) -> StoreTarget {
    let has_url = url.is_some_and(|url| !url.is_empty());
    match parse_store_default(flag) {
        StoreDefault::Invalid => StoreTarget::RefuseInvalid,
        StoreDefault::ForceInMemory => StoreTarget::InMemory,
        StoreDefault::ForceJetStream => {
            if has_url {
                StoreTarget::LiveJetStream
            } else {
                StoreTarget::RefuseMissingUrl
            }
        }
        StoreDefault::Ambient => {
            if has_url {
                StoreTarget::LiveJetStream
            } else {
                StoreTarget::InMemory
            }
        }
    }
}

/// Typed failure classes from a live composition attempt. Keeping the
/// NATS connect class distinct is what makes degradation NARROW: a
/// missing JetStream context is an internal error and still fails closed.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LiveComposeError {
    /// NATS unavailable / the connect attempt failed.
    Connect(String),
    /// Internal composition error (e.g. no JetStream context for presence).
    Internal(String),
}

impl std::fmt::Display for LiveComposeError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Connect(e) => write!(f, "NATS/JetStream connect failed: {e}"),
            Self::Internal(e) => write!(f, "internal JetStream composition failure: {e}"),
        }
    }
}

impl std::error::Error for LiveComposeError {}

/// A decision to refuse to serve. The caller logs it loudly and returns
/// before binding the listener; no in-memory fallback is applied here.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum StoreRefusal {
    Invalid(String),
    MissingUrl,
    Internal(String),
}

impl std::fmt::Display for StoreRefusal {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Invalid(value) => write!(
                f,
                "invalid {USE_JETSTREAM_STORE_DEFAULT}={value:?}; expected exact lowercase true or false"
            ),
            Self::MissingUrl => write!(
                f,
                "{USE_JETSTREAM_STORE_DEFAULT}=true requires SIGNAL_JETSTREAM_URL; no URL carrier is set"
            ),
            Self::Internal(e) => write!(f, "internal JetStream composition failure ({e})"),
        }
    }
}

impl std::error::Error for StoreRefusal {}

/// The result of a live attempt interpreted through [`finish_live_attempt`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Composition<T> {
    /// The composed signaling state.
    pub state: T,
    /// Whether the live JetStream pair (KV lifecycle + JetStream publisher)
    /// is active. False for the in-memory pair and for a degraded boot.
    pub live: bool,
    /// Present only on the NATS connect-failure branch: a LOUD warning
    /// distinct from a refusal, emitted while continuing to serve.
    pub degradation_warning: Option<String>,
}

/// Interpret a live-composition attempt behind an injectable seam.
///
/// The in-memory fallback is used ONLY for [`LiveComposeError::Connect`]
/// (NATS unavailable). `Ok` keeps the live pair; [`LiveComposeError::Internal`]
/// fails closed — a missing JetStream context is not a NATS outage and is
/// never folded into the degradation branch. Callers that have not attempted
/// a live connect do not reach this function, so an invalid flag value can
/// never degrade either.
pub fn finish_live_attempt<T>(
    attempt: Result<T, LiveComposeError>,
    fallback: impl FnOnce() -> T,
) -> Result<Composition<T>, StoreRefusal> {
    match attempt {
        Ok(state) => Ok(Composition {
            state,
            live: true,
            degradation_warning: None,
        }),
        Err(LiveComposeError::Connect(e)) => Ok(Composition {
            state: fallback(),
            live: false,
            degradation_warning: Some(format!(
                "WARNING: NATS/JetStream unavailable ({e}); DEGRADED to in-memory room lifecycle + InMemoryPresencePublisher and CONTINUING to serve; grace timers stop following peers while degraded"
            )),
        }),
        Err(LiveComposeError::Internal(e)) => Err(StoreRefusal::Internal(e)),
    }
}
