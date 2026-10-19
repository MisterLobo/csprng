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

    /// <summary>Clears the session cookie (invalidation — D6(c)).</summary>
    public static void Clear(HttpContext context, AdminSurfaceOrigin origin)
    {
        context.Response.Cookies.Delete(origin.SessionCookieName());
    }
}
