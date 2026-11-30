// AdminAcceptDenialAudit.cs — denial-audit sink for the unauthenticated accept
// entry point (TKT-277b, D6(e)/D6(f)).
//
// Every DENIED accept attempt — public-shape, rate-limited, or capability —
// writes ONE record to the sink. Per D6(f) (per-identity audit attribution)
// the record names BOTH the origin AND the identity class. For an
// UNAUTHENTICATED accept attempt there is NO identity to name: the ruling
// records what IS knowable (origin, identity class, generic reason class,
// rate-limit outcome, token hash) without inventing an identity.
//
// The sink is a seam, layered like the Go side's bookingconfig.DenialSink →
// SignedDenialSink adapter (TKT-150): the in-process observable implementation
// is the edge's landed port; production wiring forwards to the platform's
// signed audit lane behind the same interface. Writes are fire-and-forget:
// a sink failure never alters the denial (the denial stands; a lost audit is
// the sink implementer's shed signal, never a retry into the request path).

using System;
using System.Collections.Generic;
using System.Security.Cryptography;
using System.Text;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// The generic, non-enumerating vocabulary of the accept entry point's denial
/// surface (TKT-277b ruling R2/R3/R4). Every value is a CLASS — never a
/// specific reason — so a probe cannot distinguish unknown from expired from
/// consumed in the response OR in the audit trail.
/// </summary>
public static class AdminAcceptDenial
{
    /// <summary>
    /// The identity class for an unauthenticated, token-authorized accept
    /// attempt (D6(f)): the class of actor presenting a capability pre-session.
    /// No identity VALUE exists at this entry point and none is invented.
    /// </summary>
    public const string IdentityClassAnonymousInvitee = "anonymous_invitee";

    /// <summary>Public-shape rejection class (R2): empty/malformed token, malformed request fields.</summary>
    public const string ReasonClassInvalidRequest = "invalid_request";

    /// <summary>
    /// The ONE capability-denial class (R2): unknown / expired / consumed /
    /// wrong-audience / email-mismatch all collapse onto this single value.
    /// </summary>
    public const string ReasonClassInviteNotFound = "invite_not_found";

    /// <summary>Rate-limit rejection class (R3): the request exceeded a dimension's budget.</summary>
    public const string ReasonClassRateLimitExceeded = "rate_limit_exceeded";

    /// <summary>Rate-limit outcome: the request was within budget; the denial is shape/capability.</summary>
    public const string RateLimitOutcomeAllowed = "allowed";

    /// <summary>Rate-limit outcome: the denial IS the rate limit.</summary>
    public const string RateLimitOutcomeLimited = "rate_limited";

    /// <summary>
    /// Correlates attempts against the same capability WITHOUT revealing it:
    /// SHA-256 of the presented token, base64url (the audit port's hashed-actor
    /// practice — a raw bearer capability is never stored, logged, or keyed).
    /// </summary>
    public static string HashToken(string token)
    {
        var bytes = SHA256.HashData(Encoding.UTF8.GetBytes(token ?? string.Empty));
        return Convert.ToBase64String(bytes)
            .TrimEnd('=')
            .Replace('+', '-')
            .Replace('/', '_');
    }
}

/// <summary>
/// One denied accept attempt (TKT-277b ruling R4). The record carries exactly
/// six facts — there is deliberately NO identity-value field: an unauthenticated
/// attempt has no identity to name, and inventing one would fabricate
/// attribution (D6(f)).
/// </summary>
/// <param name="Timestamp">When the denial landed.</param>
/// <param name="Origin">The admin-surface origin the attempt arrived on.</param>
/// <param name="IdentityClass">Always <see cref="AdminAcceptDenial.IdentityClassAnonymousInvitee"/> at this entry point.</param>
/// <param name="ReasonClass">The generic class — never the specific reason (no enumeration).</param>
/// <param name="RateLimitOutcome">Whether the rate limit fired.</param>
/// <param name="TokenHash">SHA-256 of the presented token — correlation without the capability.</param>
public sealed record AdminAcceptDenialEvent(
    DateTimeOffset Timestamp,
    AdminSurfaceOrigin Origin,
    string IdentityClass,
    string ReasonClass,
    string RateLimitOutcome,
    string TokenHash);

/// <summary>
/// The denial-audit sink seam (R4). Implementations MUST be fire-and-forget:
/// Record never throws, never blocks the caller's denial, and never retries
/// into the request path (the Go side's shed-counter precedent — a lost audit
/// is counted for operator follow-up).
/// </summary>
public interface IAdminAcceptDenialSink
{
    void Record(AdminAcceptDenialEvent denial);
}

/// <summary>
/// The edge's in-process, observable denial-audit sink — the landed port the
/// production signed adapter plugs into (the same layering as the Go side's
/// DenialSink seam → SignedDenialSink adapter, TKT-150). Records survive
/// in-process so the edge's denial behavior is testable; production wiring
/// forwards to the platform's signed audit lane behind the same interface.
/// </summary>
public sealed class InMemoryAdminAcceptDenialSink : IAdminAcceptDenialSink
{
    private readonly object _gate = new();
    private readonly List<AdminAcceptDenialEvent> _records = new();

    public void Record(AdminAcceptDenialEvent denial)
    {
        lock (_gate)
        {
            _records.Add(denial);
        }
    }

    /// <summary>A snapshot of every recorded denial (test observability).</summary>
    public IReadOnlyList<AdminAcceptDenialEvent> Records
    {
        get
        {
            lock (_gate)
            {
                return _records.ToList();
            }
        }
    }
}
