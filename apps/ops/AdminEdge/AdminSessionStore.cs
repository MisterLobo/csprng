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

    public DateTimeOffset CreatedAt { get; init; }

    /// <summary>Sliding expiry — renewed on each authenticated request (D6(c) renewal).</summary>
    public DateTimeOffset ExpiresAt { get; set; }

    public DateTimeOffset LastAccessedAt { get; set; }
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
    public AdminSessionEntry Create(AdminSurfaceOrigin origin, string identity)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(identity);
        var now = DateTimeOffset.UtcNow;
        var entry = new AdminSessionEntry
        {
            SessionId = NewToken(),
            Identity = identity,
            CsrfToken = NewToken(),
            CreatedAt = now,
            ExpiresAt = now.Add(_options.SessionLifetime),
            LastAccessedAt = now,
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
