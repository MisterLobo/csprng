// AdminSurfaceOrigins.cs - Two-origin admin surface model (TKT-277a, D8)
//
// The admin surface has TWO origins (ADR-027 amendment D8): operator staff on
// the operator origin (allowlist-authorized, cross-tenant by job function per
// ADR-025 §1) and tenant founders/tenant-admins on the tenant origin
// (tenant-scope-authorized). Both are served by apps/ops with SEPARATE auth
// perimeters and SEPARATE session stores/cookie namespaces: a credential,
// cookie, or session valid on one origin is meaningless on the other.

using System;
using System.Linq;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// The two origins of the admin surface (D8). Origin detection at the
/// application layer is by Host header (the amendment's non-blocking
/// implementation detail #1).
/// </summary>
public enum AdminSurfaceOrigin
{
    /// <summary>Operator origin — allowlist-authorized, cross-tenant (recommendation note: admin.csprng.io).</summary>
    Operator,

    /// <summary>Tenant-founder origin — tenant-scope-authorized (recommendation note: tenant.csprng.io).</summary>
    Tenant
}

/// <summary>
/// Per-origin resolution helpers: Host-header origin detection and the
/// per-origin cookie namespaces (D8 — distinct names per origin so the browser
/// itself keeps the two populations' cookies disjoint).
/// </summary>
public static class AdminSurfaceOrigins
{
    /// <summary>Operator-origin session cookie name (operator namespace).</summary>
    public const string OperatorSessionCookieName = "csprng.admin.session";

    /// <summary>Tenant-origin session cookie name (tenant namespace — distinct per D8).</summary>
    public const string TenantSessionCookieName = "csprng.tenant.session";

    /// <summary>Operator-origin CSRF token cookie name (readable by first-party JS).</summary>
    public const string OperatorCsrfCookieName = "csprng.admin.csrf";

    /// <summary>Tenant-origin CSRF token cookie name (distinct namespace per D8).</summary>
    public const string TenantCsrfCookieName = "csprng.tenant.csrf";

    /// <summary>
    /// Tenant-origin durable passport-resume cookie (TKT-316o). Carries the
    /// invite-token HASH (base64url-no-pad SHA-256 — never the raw token) so a
    /// post-restart in-memory session miss can re-resolve the LIVE passport at
    /// Core (whose only lookup seam is by token hash). Tenant namespace only
    /// (D8: the operator origin has no passport and never reads this name).
    /// HttpOnly — first-party JS never sees it; it is replayed by the browser
    /// only, exactly like the session cookie.
    /// </summary>
    public const string TenantPassportResumeCookieName = "csprng.tenant.passport-resume";

    /// <summary>
    /// Maps a request Host header value to an admin-surface origin, or
    /// <see langword="null"/> when the host is not one of the two admin-surface
    /// origins (port and case are ignored).
    /// </summary>
    public static AdminSurfaceOrigin? ForHost(string? host, AdminEdgeOptions options)
    {
        if (string.IsNullOrWhiteSpace(host))
        {
            return null;
        }
        // Each surface names a SET of origins (comma-separated env var); the host
        // matches the surface when it exact-matches (port/case ignored, never
        // prefix/wildcard) ANY entry in that surface's set.
        if (options.OperatorOrigin.Any(origin => MatchesOrigin(host, origin)))
        {
            return AdminSurfaceOrigin.Operator;
        }
        if (options.TenantOrigin.Any(origin => MatchesOrigin(host, origin)))
        {
            return AdminSurfaceOrigin.Tenant;
        }
        return null;
    }

    /// <summary>Session cookie namespace for the origin (D8 — separate namespaces).</summary>
    public static string SessionCookieName(this AdminSurfaceOrigin origin) =>
        origin == AdminSurfaceOrigin.Operator ? OperatorSessionCookieName : TenantSessionCookieName;

    /// <summary>CSRF token cookie namespace for the origin (D8 — separate namespaces).</summary>
    public static string CsrfCookieName(this AdminSurfaceOrigin origin) =>
        origin == AdminSurfaceOrigin.Operator ? OperatorCsrfCookieName : TenantCsrfCookieName;

    private static bool MatchesOrigin(string host, string configuredOrigin)
    {
        if (!Uri.TryCreate(configuredOrigin, UriKind.Absolute, out var uri))
        {
            return false;
        }
        return string.Equals(uri.Host, host, StringComparison.OrdinalIgnoreCase);
    }
}
