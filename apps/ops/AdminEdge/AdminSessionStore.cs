// AdminSessionStore.cs - Per-origin session stores (TKT-277a, D8)
//
// The two admin-surface origins use SEPARATE session stores (D8): a session
// id minted for one origin does not exist in the other origin's store, and the
// cookie namespaces are distinct — a credential, cookie, or session valid on
// one origin is meaningless on the other. The store is in-memory for this
// foundation slice; a durable implementation plugs in behind the same shape.

using System;
using System.Collections.Concurrent;
using System.Security.Cryptography;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// One server-side admin session (TKT-277a). Sessions are minted ONLY by an
/// authenticated ceremony (the operator login on the operator origin; the
/// accept flow on the tenant origin — 277b/277d) — never by client
/// self-assertion. The session id is a server-generated 256-bit random value:
/// no client-supplied identifier is accepted at creation (D8 session-fixation
/// invariant).
/// </summary>
public sealed class AdminSessionEntry
{
    /// <summary>256-bit random session id (base64url, no padding).</summary>
    public required string SessionId { get; init; }

    /// <summary>Authenticated identity (operator email; tenant-scoped identity from 277d).</summary>
    public required string Identity { get; init; }

    /// <summary>CSRF token bound to this session (sync-token pattern — D6(c)).</summary>
    public required string CsrfToken { get; init; }

    /// <summary>
    /// Bound tenant id (ADR-041 D3 items 1–2; TKT-352a). Empty on the
    /// operator leg (cross-tenant by job function, no binding); non-empty on
    /// tenant-origin sessions minted at accept. Never parsed out of
    /// <see cref="Identity"/> — the structured field is the binding.
    /// </summary>
    public string TenantID { get; init; } = string.Empty;

    /// <summary>Bound tenant slug (ordinal-compared against path slugs; see RequireMatchingTenant).</summary>
    public string TenantSlug { get; init; } = string.Empty;

    /// <summary>The invite's bound role at accept time (tenant-origin only; empty on the operator leg).</summary>
    public string Role { get; init; } = string.Empty;

    /// <summary>The invite's bound, normalized email at accept time (tenant-origin only; empty on the operator leg).</summary>
    public string Email { get; init; } = string.Empty;

    public DateTimeOffset CreatedAt { get; init; }

    /// <summary>Sliding expiry — renewed on each authenticated request (D6(c) renewal).</summary>
    public DateTimeOffset ExpiresAt { get; set; }

    public DateTimeOffset LastAccessedAt { get; set; }

    /// <summary>
    /// TKT-316o (M-Carrier ruling 2026-11-18): the durable first-admin
    /// passport binding — the tenant-schema
    /// <c>first_admin_passports</c> row id this session is bound to, or
    /// the empty string when the session carries no passport (operator
    /// leg, non-first-admin tenant sessions). Never trusted for
    /// admission: passport liveness is always re-read from Postgres at
    /// the seam that needs it (expiry authoritative at read; a mirrored
    /// or cached value never authenticates anything).
    /// </summary>
    public string PassportID { get; init; } = string.Empty;

    /// <summary>
    /// TKT-316o (M-Carrier ruling 2026-11-18): a mirror of the bound
    /// passport's expiry at mint/join time — informational ONLY
    /// (cookie diagnostics and the resume route's hint); never an
    /// admission input; never rendered; never logged.
    /// </summary>
    public DateTimeOffset PassportExpiresAt { get; init; }
}

/// <summary>
/// SEPARATE session stores per admin-surface origin (D8). Expiry, sliding
/// renewal, and invalidation are per-entry; the stores themselves never share
/// state.
/// </summary>
public sealed class AdminSessionStore
{
    private readonly AdminEdgeOptions _options;
    private readonly ConcurrentDictionary<string, AdminSessionEntry> _operatorSessions = new(StringComparer.Ordinal);
    private readonly ConcurrentDictionary<string, AdminSessionEntry> _tenantSessions = new(StringComparer.Ordinal);

    public AdminSessionStore(AdminEdgeOptions options)
    {
        _options = options;
    }

    /// <summary>Mints a server-side session for the identity on the given origin. The caller has already authorized the ceremony.</summary>
    public AdminSessionEntry Create(AdminSurfaceOrigin origin, string identity) =>
        Create(origin, identity, string.Empty, string.Empty, string.Empty, string.Empty, string.Empty, default);

    /// <summary>
    /// Mints a server-side session bound to a tenant (TKT-352a): the accept
    /// ceremony stamps the invite record's facts (<paramref name="tenantId"/>,
    /// <paramref name="tenantSlug"/>, <paramref name="role"/>,
    /// <paramref name="email"/>) so the tenant-forwarding seam can mint the
    /// D3 assertion without re-deriving them from the unstructured
    /// <c>tenant:{tid}:{email}</c> identity prefix (rejected by ADR-041 D3).
    /// Operator-leg callers use the 2-arg overload (all binding fields
    /// default to <c>""</c>).
    /// </summary>
    public AdminSessionEntry Create(
        AdminSurfaceOrigin origin,
        string identity,
        string tenantId,
        string tenantSlug,
        string role,
        string email) =>
        Create(origin, identity, tenantId, tenantSlug, role, email, string.Empty, default);

    /// <summary>
    /// TKT-316o (M-Carrier ruling 2026-11-18): the passport-bound mint —
    /// the same tenant-origin session as <see cref="Create(AdminSurfaceOrigin, string, string, string, string, string)"/>
    /// plus the durable passport binding fields. Passport state lives
    /// ONLY in Postgres (M-Record-Side ruling); the entry carries the
    /// binding (row id + mint-time expiry mirror) so the wizard-render
    /// refresh seam can resolve the passport without a token or a
    /// caller-supplied id. Per-origin stores stay separate (D8); the
    /// operator leg passes <see cref="string.Empty"/> and binds nothing.
    /// </summary>
    public AdminSessionEntry Create(
        AdminSurfaceOrigin origin,
        string identity,
        string tenantId,
        string tenantSlug,
        string role,
        string email,
        string passportId,
        DateTimeOffset passportExpiresAt)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(identity);
        var now = DateTimeOffset.UtcNow;
        var entry = new AdminSessionEntry
        {
            SessionId = NewToken(),
            Identity = identity,
            CsrfToken = NewToken(),
            TenantID = tenantId,
            TenantSlug = tenantSlug,
            Role = role,
            Email = email,
            CreatedAt = now,
            ExpiresAt = now.Add(_options.SessionLifetime),
            LastAccessedAt = now,
            PassportID = passportId ?? string.Empty,
            PassportExpiresAt = passportExpiresAt,
        };
        StoreFor(origin)[entry.SessionId] = entry;
        return entry;
    }

    /// <summary>Resolves a live (non-expired) session for the origin; expired sessions are meaningless.</summary>
    public bool TryGet(AdminSurfaceOrigin origin, string sessionId, out AdminSessionEntry entry)
    {
        if (string.IsNullOrEmpty(sessionId))
        {
            entry = null!;
            return false;
        }
        var found = StoreFor(origin).TryGetValue(sessionId, out var candidate);
        entry = candidate!;
        return found && entry.ExpiresAt > DateTimeOffset.UtcNow;
    }

    /// <summary>
    /// Sliding renewal (D6(c)): extends expiry when less than half the lifetime
    /// remains, and stamps last access. Returns false when the entry is expired.
    /// </summary>
    public bool TryRenew(AdminSessionEntry entry)
    {
        var now = DateTimeOffset.UtcNow;
        lock (entry)
        {
            if (entry.ExpiresAt <= now)
            {
                return false;
            }
            if (entry.ExpiresAt - now < _options.SessionLifetime / 2)
            {
                entry.ExpiresAt = now.Add(_options.SessionLifetime);
            }
            entry.LastAccessedAt = now;
        }
        return true;
    }

    /// <summary>Invalidation (D6(c) — logout / token consumption): the entry is removed from the origin's store.</summary>
    public bool TryInvalidate(AdminSurfaceOrigin origin, string sessionId)
    {
        if (string.IsNullOrEmpty(sessionId))
        {
            return false;
        }
        return StoreFor(origin).TryRemove(sessionId, out _);
    }

    /// <summary>256-bit random token, base64url-encoded (session ids and CSRF tokens).</summary>
    public static string NewToken() =>
        Convert.ToBase64String(RandomNumberGenerator.GetBytes(32))
            .TrimEnd('=')
            .Replace('+', '-')
            .Replace('/', '_');

    private ConcurrentDictionary<string, AdminSessionEntry> StoreFor(AdminSurfaceOrigin origin) =>
        origin == AdminSurfaceOrigin.Operator ? _operatorSessions : _tenantSessions;
}
