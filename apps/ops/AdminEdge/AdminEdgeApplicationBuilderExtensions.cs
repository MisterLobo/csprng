// AdminEdgeApplicationBuilderExtensions.cs - Admin-edge pipeline + auth surface (TKT-277a)
//
// Adds the admin edge's security pipeline and auth surface to the ops runtime.
// ADDITIVE: the TKT-061 runtime's health/metrics/Signal-proxy baseline is
// unchanged; the edge wraps it.

using System;
using System.Text.Json;
using System.Threading.Tasks;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// Wires the admin-edge security pipeline and auth surface (TKT-277a).
/// </summary>
public static class AdminEdgeApplicationBuilderExtensions
{
    /// <summary>
    /// Registers the admin-edge middleware pipeline: rate-limit → CORS → CSRF →
    /// auth. Must be called before any endpoint mapping so every request is
    /// gated (default-deny at the edge).
    /// </summary>
    public static WebApplication UseAdminEdge(this WebApplication app)
    {
        app.UseRateLimiter();
        app.UseMiddleware<AdminCorsPolicyMiddleware>();
        app.UseCors(AdminEdgeServiceCollectionExtensions.CorsPolicyName);
        app.UseMiddleware<AdminCsrfMiddleware>();
        app.UseMiddleware<AdminAuthMiddleware>();
        return app;
    }

    /// <summary>
    /// Maps the admin auth surface — the operator login ceremony, logout, the
    /// protected session probe, and the default-deny fallback. The journey REST
    /// APIs (TKT-277d) extend this surface on the hardened edge.
    /// </summary>
    public static IEndpointRouteBuilder MapAdminEdgeEndpoints(this IEndpointRouteBuilder endpoints)
    {
        endpoints.MapPost("/auth/login", HandleLogin);
        endpoints.MapPost("/auth/logout", HandleLogout);
        endpoints.MapGet("/auth/session", HandleSession);
        endpoints.MapMethods(
            "{*path}",
            new[] { "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD" },
            HandleFallback);
        return endpoints;
    }

    /// <summary>Operator login ceremony seam (OPAQUE-first per ADR-017, D6(a)).</summary>
    private static async Task<IResult> HandleLogin(HttpContext context, AdminSessionStore sessions, AdminEdgeOptions options, ILoggerFactory loggerFactory)
    {
        var logger = loggerFactory.CreateLogger("AdminEdge.Auth");

        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Operator)
        {
            // Unknown host, or the tenant origin: tenant sessions are minted by
            // the accept flow (TKT-277b/277d), never by this ceremony. Generic
            // 404 — no enumeration of hosts or endpoints.
            return Results.StatusCode(StatusCodes.Status404NotFound);
        }

        LoginRequest? request;
        try
        {
            request = await context.Request.ReadFromJsonAsync<LoginRequest>();
        }
        catch (JsonException ex)
        {
            logger.LogDebug(ex, "Login request body is not valid JSON");
            return Results.StatusCode(StatusCodes.Status400BadRequest);
        }

        if (request is null || string.IsNullOrWhiteSpace(request.Identity) ||
            string.IsNullOrWhiteSpace(request.Assertion) || request.Assertion.Length > 512)
        {
            return Results.StatusCode(StatusCodes.Status400BadRequest);
        }

        if (!options.OperatorAllowlist.Contains(request.Identity))
        {
            logger.LogWarning("Login rejected: {Identity} is not on the operator allowlist", request.Identity);
            return Results.StatusCode(StatusCodes.Status403Forbidden);
        }

        var session = sessions.Create(origin.Value, request.Identity);
        AdminSessionCookies.Append(context, options, origin.Value, session);
        logger.LogInformation("Operator session minted for {Identity} on the operator origin", request.Identity);
        return Results.Ok(new { identity = session.Identity, origin = "operator", expiresAt = session.ExpiresAt });
    }

    /// <summary>Logout — session invalidation (D6(c)).</summary>
    private static Task<IResult> HandleLogout(HttpContext context, AdminSessionStore sessions, AdminEdgeOptions options)
    {
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
        if (origin is not null)
        {
            if (context.Items.TryGetValue(AdminEdgeEndpoints.AdminSessionItemKey, out var raw) && raw is AdminSessionEntry session)
            {
                sessions.TryInvalidate(origin.Value, session.SessionId);
            }
            AdminSessionCookies.Clear(context, origin.Value);
        }
        return Task.FromResult(Results.StatusCode(StatusCodes.Status204NoContent));
    }

    /// <summary>Protected session probe — reports the authenticated identity (gated by the auth middleware).</summary>
    private static IResult HandleSession(HttpContext context)
    {
        if (!context.Items.TryGetValue(AdminEdgeEndpoints.AdminSessionItemKey, out var raw) || raw is not AdminSessionEntry session)
        {
            return Results.StatusCode(StatusCodes.Status401Unauthorized);
        }
        return Results.Ok(new
        {
            identity = session.Identity,
            origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, context.RequestServices.GetRequiredService<AdminEdgeOptions>())?.ToString().ToLowerInvariant(),
            sessionId = session.SessionId,
        });
    }

    /// <summary>Default-deny fallback: an authenticated caller on an unknown admin-edge path gets a generic 404.</summary>
    private static IResult HandleFallback() => Results.StatusCode(StatusCodes.Status404NotFound);

    /// <summary>Operator login ceremony request.</summary>
    /// <remarks>
    /// The <see cref="Assertion"/> is the OPAQUE ceremony artifact issued by
    /// Signal per ADR-017 §0 — the edge validates its shape and never sees
    /// password material (ADR-017 §1: zero password strings server-side).
    /// Verification of the assertion against Signal/Core is the platform auth
    /// path; this slice builds the edge enforcement the ceremony plugs into.
    /// </remarks>
    public sealed record LoginRequest
    {
        /// <summary>Operator identity (email) presenting the ceremony.</summary>
        public string Identity { get; init; } = string.Empty;

        /// <summary>OPAQUE ceremony artifact (bounded length).</summary>
        public string Assertion { get; init; } = string.Empty;
    }
}

/// <summary>Admin-edge endpoint helpers shared by the pipeline and the handlers.</summary>
internal static class AdminEdgeEndpoints
{
    /// <summary>HttpContext.Items key carrying the authenticated session entry.</summary>
    public const string AdminSessionItemKey = "CsPrng.Ops.AdminEdge.AdminSession";

    /// <summary>
    /// Public paths: the platform health contract (the unchanged TKT-061
    /// surface), the operator login ceremony (unauthenticated by definition —
    /// it is the ceremony that mints the session), the invite-entry surface
    /// (TKT-277b, D6(e): unauthenticated and token-authorized — the invite
    /// token IS the capability; no session is required to present it), and
    /// slug availability (TKT-277d: the frozen contract's public fail-fast
    /// UX per ADR-011 — no auth; still rate-limited by the edge-wide
    /// limiter). The accept gate (AdminAcceptGateMiddleware) governs the
    /// invite-entry surface on the tenant origin; the operator origin serves
    /// no accept entry point. TKT-277b's and TKT-277d's additive changes to
    /// this TKT-277a file: existing paths are unaffected.
    /// </summary>
    internal static bool IsPublicPath(string path) =>
        IsPlatformHealthPath(path)
        || path.StartsWith("/auth/login", StringComparison.Ordinal)
        || path.StartsWith(AdminAcceptPaths.InviteEntryPrefix, StringComparison.Ordinal)
        || path.StartsWith("/v1/slugs/", StringComparison.Ordinal);

    /// <summary>
    /// The platform health contract (the unchanged TKT-061 surface). Health
    /// responses stay clean: no CSRF cookie is issued on them. Every other
    /// path — including the login ceremony — is CSRF-governed.
    /// </summary>
    internal static bool IsPlatformHealthPath(string path) =>
        path.StartsWith("/healthz", StringComparison.Ordinal) ||
        path.StartsWith("/readyz", StringComparison.Ordinal) ||
        path.StartsWith("/metrics", StringComparison.Ordinal);
}
