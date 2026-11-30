// AdminInviteAcceptService.cs — invite-token capability + accept transition (TKT-277d, D5/D8)
//
// The admin-surface accept endpoints' domain seam: token capability
// validation and the token→session transition. Built to the TKT-277b ruling:
//   - R1: the entry point is UNAUTHENTICATED and TOKEN-AUTHORIZED — the
//     invite token IS the capability; the tenant-scoped session is CREATED at
//     accept, on the tenant origin.
//   - R2: unknown / expired / consumed / wrong-audience / email-mismatch ALL
//     collapse onto the ONE generic denial (AdminAcceptDenials.DenyInviteAsync,
//     which takes no reason parameter). This service returns a plain false
//     for every capability failure — the specific reason is never surfaced,
//     so no enumeration is possible from this seam either.
//   - D8: the accept-to-session transition is session-fixation-relevant:
//     (1) the token is single-use and consumed AT accept, atomically with
//     the transition; (2) the session is created server-side and NO
//     client-supplied session identifier is accepted; (3) the session is
//     bound to the tenant established by the accept, never to pre-accept
//     state or a caller-claimed tenant; (4) token and session are never
//     concurrently valid on the tenant origin (consume-then-create under
//     one lock).
//
// The token store is a seam (IAdminInviteTokenStore) with an in-process
// implementation — the same seam-first layering as the denial-audit sink and
// the session store: the production adapter (forwarding to core's
// AcceptInvite/DeclineInvite once exposed over gRPC) plugs in behind the
// same interface. The backend accept path (apps/core/internal/authz/
// tenant_invite.go) is UNCHANGED by this slice (ticket out-of-scope); this
// seam is the edge-side capability port. The in-process store ships EMPTY
// and fail-closed: an unknown token is the generic denial, never a
// fabricated accept.

using System;
using System.Collections.Generic;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// One invite-token record as the edge knows it (keyed by token HASH — a raw
/// bearer capability is never stored). The tenant/role/email/audience are
/// the invite's bound facts, established when the invitation was issued
/// (core-side); the accept transition binds the session to exactly these,
/// never to caller-claimed values.
/// </summary>
/// <param name="TokenHash">SHA-256 of the presented token (see AdminAcceptDenial.HashToken).</param>
/// <param name="TenantId">The tenant (tenants.id UUID) the invite addresses — the session's binding.</param>
/// <param name="Role">The issued role (RBAC matrix: c.provider, b2.org_admin, b2.org_member; B1 first-admin).</param>
/// <param name="Email">The invite's bound email (normalized) — email-mismatch collapses to the generic denial.</param>
/// <param name="ExpiresAt">Expiry; an expired token collapses to the generic denial.</param>
/// <param name="Consumed">Single-use marker: accept or decline consumes the token (D8 invariant 1).</param>
public sealed record AdminInviteRecord(
    string TokenHash,
    string TenantId,
    string Role,
    string Email,
    DateTimeOffset ExpiresAt,
    bool Consumed);

/// <summary>
/// The invite-token store seam. All operations are atomic under the store's
/// lock: check-and-consume is ONE step, so the token→session transition has
/// no window in which the token is still valid after the session exists
/// (D8 invariant 4).
/// </summary>
public interface IAdminInviteTokenStore
{
    /// <summary>Seeds a token record (invite issuance; production adapter registers core-issued invites here).</summary>
    void Add(AdminInviteRecord record);

    /// <summary>
    /// Peek without consuming: the record when the token exists, is
    /// unconsumed, and is unexpired. Used by the token-addressed view.
    /// </summary>
    bool TryPeek(string tokenHash, DateTimeOffset now, out AdminInviteRecord record);

    /// <summary>
    /// Atomically validate + consume: the record is returned and marked
    /// consumed (single-use) ONLY when it exists, is unconsumed, is
    /// unexpired, and passes the caller's acceptance predicate
    /// (audience + email binding). Any failure → false, nothing consumed,
    /// no reason surfaced. The predicate runs INSIDE the lock, so there is
    /// no check-then-consume race.
    /// </summary>
    bool TryConsumeIf(
        string tokenHash,
        Func<AdminInviteRecord, bool> accept,
        DateTimeOffset now,
        out AdminInviteRecord record);
}

/// <summary>
/// The edge's in-process invite-token store — the landed port the production
/// core adapter plugs into. Ships empty and fail-closed (no fabricated
/// accepts); issuance registers records via Add.
/// </summary>
public sealed class InMemoryAdminInviteTokenStore : IAdminInviteTokenStore
{
    private readonly object _gate = new();
    private readonly Dictionary<string, AdminInviteRecord> _records = new(StringComparer.Ordinal);

    public void Add(AdminInviteRecord record)
    {
        lock (_gate)
        {
            _records[record.TokenHash] = record;
        }
    }

    public bool TryPeek(string tokenHash, DateTimeOffset now, out AdminInviteRecord record)
    {
        lock (_gate)
        {
            if (_records.TryGetValue(tokenHash, out var candidate)
                && !candidate.Consumed
                && candidate.ExpiresAt > now)
            {
                record = candidate;
                return true;
            }
        }
        record = null!;
        return false;
    }

    public bool TryConsumeIf(
        string tokenHash,
        Func<AdminInviteRecord, bool> accept,
        DateTimeOffset now,
        out AdminInviteRecord record)
    {
        lock (_gate)
        {
            if (!_records.TryGetValue(tokenHash, out var candidate)
                || candidate.Consumed
                || candidate.ExpiresAt <= now
                || !accept(candidate))
            {
                record = null!;
                return false;
            }
            var consumed = candidate with { Consumed = true };
            _records[tokenHash] = consumed;
            record = consumed;
            return true;
        }
    }
}

/// <summary>
/// The accept transition (TKT-277d): capability validation + the D8
/// session-fixation invariants. Singleton; the session store, denial
/// responder, and audit sink are injected by the endpoint handlers.
/// </summary>
public sealed class AdminInviteAcceptService
{
    /// <summary>
    /// Roles accepted on the ADMIN surface (D5: b2.org_admin / b2.org_member /
    /// B1 first-admin). A c.provider token presented here is wrong-audience
    /// — it collapses onto the generic denial (provider invitees accept on
    /// the marketplace surface, gateway, unchanged).
    /// </summary>
    private static readonly HashSet<string> AdminSurfaceRoles = new(StringComparer.Ordinal)
    {
        "b2.org_admin",
        "b2.org_member",
        "b1.platform_admin",
    };

    private readonly IAdminInviteTokenStore _store;

    public AdminInviteAcceptService(IAdminInviteTokenStore store)
    {
        _store = store;
    }

    /// <summary>
    /// The tenant-scoped founder identity minted at accept: tenant_id-scoped
    /// (ADR-025) — the tenant the accept materializes plus the invitee's
    /// bound email. Never caller-claimed: both components come from the
    /// consumed invite record, not the request.
    /// </summary>
    public static string FounderIdentityFor(AdminInviteRecord record) =>
        $"tenant:{record.TenantId}:{record.Email}";

    /// <summary>
    /// Capability check WITHOUT consuming (the token-addressed view): true
    /// only for a known, unconsumed, unexpired, admin-surface token. Every
    /// failure (unknown / expired / consumed / wrong-audience) is the same
    /// false — the caller emits the ONE generic denial.
    /// </summary>
    public bool TryView(string token, out AdminInviteRecord record)
    {
        var tokenHash = AdminAcceptDenial.HashToken(token);
        if (!_store.TryPeek(tokenHash, DateTimeOffset.UtcNow, out record))
        {
            return false;
        }
        if (!AdminSurfaceRoles.Contains(record.Role))
        {
            record = null!;
            return false;
        }
        return true;
    }

    /// <summary>
    /// Accept (D5 + D8): atomically consume the token (single-use, invariant
    /// 1) when — and only when — it is known, unconsumed, unexpired,
    /// admin-surface, and the presented email matches the invite's bound
    /// email. Every capability failure (unknown / expired / consumed /
    /// wrong-audience / email-mismatch) is the same false — the caller
    /// routes it through AdminAcceptDenials.DenyInviteAsync, the ONE
    /// generic responder. On true, record is the consumed invite whose
    /// TenantId binds the session the caller creates next (invariant 3);
    /// the consume precedes the session creation (invariant 4 — no window
    /// where both authorize).
    /// </summary>
    public bool TryAccept(string token, string? presentedEmail, out AdminInviteRecord record)
    {
        var tokenHash = AdminAcceptDenial.HashToken(token);
        var email = presentedEmail?.Trim().ToLowerInvariant() ?? string.Empty;
        return _store.TryConsumeIf(
            tokenHash,
            candidate =>
                AdminSurfaceRoles.Contains(candidate.Role)
                && string.Equals(candidate.Email, email, StringComparison.Ordinal),
            DateTimeOffset.UtcNow,
            out record);
    }

    /// <summary>
    /// Decline: disposes the token (single-use consume) for a known,
    /// unconsumed, unexpired, admin-surface invite with a matching email.
    /// Same collapse discipline as accept.
    /// </summary>
    public bool TryDecline(string token, string? presentedEmail, out AdminInviteRecord record)
    {
        var tokenHash = AdminAcceptDenial.HashToken(token);
        var email = presentedEmail?.Trim().ToLowerInvariant() ?? string.Empty;
        // Decline consumes on the same terms as accept: the invite is
        // terminal either way, and a declined token must not be re-acceptable.
        return _store.TryConsumeIf(
            tokenHash,
            candidate =>
                AdminSurfaceRoles.Contains(candidate.Role)
                && string.Equals(candidate.Email, email, StringComparison.Ordinal),
            DateTimeOffset.UtcNow,
            out record);
    }
}
