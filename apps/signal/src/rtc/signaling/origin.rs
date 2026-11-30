//! Origin allowlist — fail-closed, exact-match only (TKT-207c AC4).
//!
//! The allowlist loads from a single exact-name config key. No wildcards,
//! no default-allow. A missing or `null` Origin is dropped. Native clients
//! get no bypass.

/// Errors from origin checking.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum OriginError {
    /// No Origin header was presented.
    Missing,
    /// The Origin is not on the allowlist.
    NotAllowlisted,
}

impl std::fmt::Display for OriginError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Missing => write!(f, "missing"),
            Self::NotAllowlisted => write!(f, "not_allowlisted"),
        }
    }
}

impl std::error::Error for OriginError {}

/// A fail-closed Origin allowlist.
///
/// Exact-match only. No wildcards. Default-deny. `null`/missing → drop.
#[derive(Debug, Clone)]
pub struct OriginAllowlist {
    allowed: std::collections::HashSet<String>,
}

impl OriginAllowlist {
    /// Create an empty allowlist (deny all).
    #[must_use]
    pub fn empty() -> Self {
        Self {
            allowed: std::collections::HashSet::new(),
        }
    }

    /// Create an allowlist from a set of allowed origins.
    #[must_use]
    pub fn new(allowed: std::collections::HashSet<String>) -> Self {
        Self { allowed }
    }

    /// Check if an Origin is allowed.
    ///
    /// Returns `Ok(())` if the origin is on the allowlist, `Err(OriginError)` otherwise.
    /// A `None` origin is always denied (fail-closed).
    pub fn check(&self, origin: Option<&str>) -> Result<(), OriginError> {
        match origin {
            None => Err(OriginError::Missing),
            Some(o) => {
                if self.allowed.contains(o) {
                    Ok(())
                } else {
                    Err(OriginError::NotAllowlisted)
                }
            }
        }
    }

    /// Returns the number of allowed origins.
    #[must_use]
    pub fn len(&self) -> usize {
        self.allowed.len()
    }

    /// Returns true if the allowlist is empty.
    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.allowed.is_empty()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn empty_allowlist_denies_everything() {
        let allowlist = OriginAllowlist::empty();
        assert!(allowlist.check(None).is_err());
        assert!(allowlist.check(Some("https://example.com")).is_err());
    }

    #[test]
    fn exact_match_allowed() {
        let mut allowed = std::collections::HashSet::new();
        allowed.insert("https://example.com".to_string());
        let allowlist = OriginAllowlist::new(allowed);
        assert!(allowlist.check(Some("https://example.com")).is_ok());
    }

    #[test]
    fn no_wildcard_matching() {
        let mut allowed = std::collections::HashSet::new();
        allowed.insert("https://example.com".to_string());
        let allowlist = OriginAllowlist::new(allowed);
        assert!(allowlist.check(Some("https://sub.example.com")).is_err());
        assert!(
            allowlist
                .check(Some("https://example.com.evil.com"))
                .is_err()
        );
    }

    #[test]
    fn missing_origin_denied() {
        let mut allowed = std::collections::HashSet::new();
        allowed.insert("https://example.com".to_string());
        let allowlist = OriginAllowlist::new(allowed);
        assert!(allowlist.check(None).is_err());
    }
}
