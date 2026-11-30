// AdminEdgeOptions.cs - Admin-edge security foundation options (TKT-277a)
//
// D6(a)-(d) + D8: OPAQUE-first auth per ADR-017, CORS policy, rate-limiting,
// session/cookie security, operator allowlist, per-origin session stores.
// Parameter VALUES (origins, lifetimes, allowlist format) are deployment
// decisions; the SECURITY POSTURE is fixed here: session cookies are always
// HttpOnly+Secure+SameSite, the operator allowlist is fail-closed (empty by
// default), and the edge is default-deny. Host values are recommendation notes
// (admin.csprng.io / tenant.csprng.io — NOT pinned, per the amendment).

using System;
using System.Linq;
using Microsoft.AspNetCore.Http;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// Security options for the ops admin edge (TKT-277a). Built from environment
/// variables with secure defaults via <see cref="FromEnvironment"/>.
/// </summary>
public sealed record AdminEdgeOptions
{
    /// <summary>
    /// Operator origins (recommendation note, not pinned — ADR-027 amendment D3).
    /// A SET: the env var is comma-separated so a deployment can name several
    /// origins for one surface (e.g. dev names the deployed host plus localhost).
    /// </summary>
    public required IReadOnlySet<string> OperatorOrigin { get; init; }

    /// <summary>
    /// Tenant-founder origins (recommendation note, not pinned — ADR-027 amendment D8).
    /// A SET: the env var is comma-separated so dev can name localhost alongside
    /// the deployed tenant host simultaneously.
    /// </summary>
    public required IReadOnlySet<string> TenantOrigin { get; init; }

    /// <summary>
    /// Operator identities (emails) permitted on the operator origin (ADR-025 §1
    /// operator trust function). The empty set is fail-closed: no operator may
    /// authenticate until the deployment names them.
    /// </summary>
    public required IReadOnlySet<string> OperatorAllowlist { get; init; }

    /// <summary>Sliding session lifetime (D6(c) renewal; default 30 minutes).</summary>
    public required TimeSpan SessionLifetime { get; init; }

    /// <summary>Edge-wide fixed-window rate limit: permits per client per window (default 100).</summary>
    public required int RateLimitPermits { get; init; }

    /// <summary>Edge-wide fixed-window rate limit window (default 1 minute).</summary>
    public required TimeSpan RateLimitWindow { get; init; }

    /// <summary>
    /// Origins permitted to make cross-origin calls to the admin edge — the union
    /// of the operator-origin and tenant-origin sets only (D6(b); every other
    /// origin is rejected).
    /// </summary>
    public IReadOnlySet<string> AllowedOrigins => new HashSet<string>(
        OperatorOrigin.Concat(TenantOrigin), StringComparer.OrdinalIgnoreCase);

    /// <summary>Session cookies are ALWAYS HttpOnly (D6(c) — fixed posture, not a deployment dial).</summary>
    public bool SessionCookieHttpOnly { get; init; } = true;

    /// <summary>
    /// Dev-only allow-any-origin switch (env <c>ADMIN_EDGE_ALLOW_ANY_ORIGIN</c>,
    /// default <c>false</c>). When true, the origin gate (CORS in
    /// <c>AdminCorsPolicyMiddleware</c> and the tenant-host check in
    /// <c>AdminAcceptGateMiddleware</c>) accepts any Origin/Host — it weakens
    /// ONLY that origin gate, never the session/allowlist/token checks.
    /// Production never sets this: the fail-closed default keeps the
    /// multi-origin sets above as the only permitted origins.
    /// </summary>
    public bool AllowAnyOrigin { get; init; } = false;

    /// <summary>
    /// Session cookies carry the Secure flag (D6(c)) — TLS terminates at the
    /// admin path in production; the test venue exercises the same
    /// configuration. Env-driven via <c>ADMIN_SESSION_COOKIE_SECURE</c>
    /// (default true) so native HTTP dev can serve the cookie storable
    /// over plain HTTP; production/deployed paths keep the Secure default.
    /// </summary>
    public bool SessionCookieSecure { get; init; } = true;

    /// <summary>
    /// Session cookies are ALWAYS SameSite=Strict (D6(c)) — admin acts are
    /// same-origin by construction (D8: no cross-origin session surface exists).
    /// </summary>
    public SameSiteMode SessionCookieSameSite { get; init; } = SameSiteMode.Strict;

    /// <summary>Builds the edge options from environment variables with secure defaults.</summary>
    public static AdminEdgeOptions FromEnvironment()
    {
        return new AdminEdgeOptions
        {
            OperatorOrigin = ParseOrigins("ADMIN_OPERATOR_ORIGIN", "https://admin.csprng.io"),
            TenantOrigin = ParseOrigins("ADMIN_TENANT_ORIGIN", "https://tenant.csprng.io"),
            OperatorAllowlist = ParseAllowlist(Environment.GetEnvironmentVariable("ADMIN_OPERATOR_ALLOWLIST")),
            AllowAnyOrigin = ParseBool("ADMIN_EDGE_ALLOW_ANY_ORIGIN", false),
            SessionCookieSecure = ParseBool("ADMIN_SESSION_COOKIE_SECURE", true),
            SessionLifetime = TimeSpan.FromMinutes(ParseInt("ADMIN_SESSION_LIFETIME_MINUTES", 30)),
            RateLimitPermits = ParseInt("ADMIN_EDGE_RATE_LIMIT_PERMITS", 100),
            RateLimitWindow = TimeSpan.FromSeconds(ParseInt("ADMIN_EDGE_RATE_LIMIT_WINDOW_SECONDS", 60)),
        };
    }

    /// <summary>
    /// Parses a comma-separated origin env var into the surface's origin set
    /// (same per-entry convention as <see cref="ParseAllowlist"/>: comma-split,
    /// trimmed). Falls back to the single default origin when the env var is
    /// unset or carries no entries, so the defaults stay single-origin.
    /// </summary>
    private static IReadOnlySet<string> ParseOrigins(string name, string defaultOrigin)
    {
        var parsed = ParseAllowlist(Environment.GetEnvironmentVariable(name));
        return parsed.Count > 0
            ? parsed
            : new HashSet<string>(StringComparer.OrdinalIgnoreCase) { defaultOrigin };
    }

    private static HashSet<string> ParseAllowlist(string? raw)
    {
        var allowlist = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        if (string.IsNullOrWhiteSpace(raw))
        {
            return allowlist;
        }
        foreach (var part in raw.Split(',', StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries))
        {
            allowlist.Add(part);
        }
        return allowlist;
    }

    private static int ParseInt(string name, int fallback)
    {
        var raw = Environment.GetEnvironmentVariable(name);
        return int.TryParse(raw, out var parsed) && parsed > 0 ? parsed : fallback;
    }

    private static bool ParseBool(string name, bool fallback)
    {
        var raw = Environment.GetEnvironmentVariable(name);
        return bool.TryParse(raw, out var parsed) ? parsed : fallback;
    }
}
