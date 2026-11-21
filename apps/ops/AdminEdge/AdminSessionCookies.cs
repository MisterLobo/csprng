// AdminSessionCookies.cs - Session cookie emission (TKT-277a, D6(c))
//
// Session cookies carry all three attributes — HttpOnly, Secure, SameSite
// (D6(c)) — under per-origin cookie namespaces (D8). Values come from
// AdminEdgeOptions, whose cookie posture is fixed (not a deployment dial).

using System;
using Microsoft.AspNetCore.Http;

namespace CsPrng.Ops.AdminEdge;

/// <summary>Emission and clearing of the per-origin session cookie.</summary>
internal static class AdminSessionCookies
{
    /// <summary>Sets the session cookie (creation and sliding renewal).</summary>
    public static void Append(HttpContext context, AdminEdgeOptions options, AdminSurfaceOrigin origin, AdminSessionEntry session)
    {
        context.Response.Cookies.Append(origin.SessionCookieName(), session.SessionId, new CookieOptions
        {
            HttpOnly = options.SessionCookieHttpOnly,
            Secure = options.SessionCookieSecure,
            SameSite = options.SessionCookieSameSite,
            Path = "/",
            MaxAge = options.SessionLifetime,
            IsEssential = true,
        });
    }

    /// <summary>
    /// Mirrors a session's bound CSRF token into the per-origin CSRF cookie
    /// (sync-token pattern — D6(c)). Used by ceremonies that CREATE a session
    /// inside the handler (invite accept): the CSRF middleware's POST branch
    /// validates the anonymous double-submit but never reissues the cookie,
    /// so without this the browser jar keeps the stale pre-auth token and the
    /// next session-bound POST (e.g. /v1/passport/refresh) is refused 400
    /// csrf-validation-failed. Cookie attributes mirror the middleware's own
    /// AppendCsrfCookie byte-for-byte.
    /// </summary>
    public static void AppendCsrf(
        HttpContext context,
        AdminEdgeOptions options,
        AdminSurfaceOrigin origin,
        AdminSessionEntry session)
    {
        context.Response.Cookies.Append(origin.CsrfCookieName(), session.CsrfToken, new CookieOptions
        {
            HttpOnly = false,
            Secure = options.SessionCookieSecure,
            SameSite = SameSiteMode.Lax,
            Path = "/",
            IsEssential = true,
        });
    }

    /// <summary>Clears the session cookie (invalidation — D6(c)).</summary>
    public static void Clear(HttpContext context, AdminSurfaceOrigin origin)
    {
        context.Response.Cookies.Delete(origin.SessionCookieName());
    }
}
