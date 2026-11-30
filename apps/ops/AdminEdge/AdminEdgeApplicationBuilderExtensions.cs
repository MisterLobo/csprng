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
    /// HttpContext.Items key carrying the founder (bootstrap-bearer)
    /// admit carrier — the validated bound row returned by core's
    /// ValidateBootstrap RPC, plus the SHA-256 digest of the bearer
    /// (base64url-no-pad, trailing '=' only trimmed) for the audit
    /// receipts. Set by the handler seam (AdminTenantScope D3 admit)
    /// on the tenant origin; distinct from AdminSessionItemKey by
    /// construction. Never carries the raw bearer.
    /// </summary>
    public const string BootstrapSessionItemKey = "CsPrng.Ops.AdminEdge.BootstrapSession";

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

    /// <summary>
    /// Bootstrap-journey predicate, origin-scoped (TKT-352a / ADR-041 D4;
    /// widened to the tenant origin by TKT-316z / ADR-027a D1): the
    /// ops-edge equivalent of the gateway's <c>isBootstrapWizardRoute</c>
    /// (apps/gateway/src/auth/auth.middleware.ts:41-57), matched against
    /// the ops path form (<c>/v1/…</c>, no <c>/api</c> prefix). Exactly 9
    /// method+path routes — the gateway's 8
    /// tenant-journey own-row routes plus <c>GET /v1/policy/catalogue</c>
    /// (the onboarding organisation page's pre-read). Method matters — an
    /// arbitrary method on an otherwise exempt path is NOT exempt.
    ///
    /// Origin scoping is load-bearing (ADR-027a D1): the OPERATOR and the
    /// TENANT origin admit the same frozen nine-route set with identical
    /// semantics — one OR, never a second class, never a widened set,
    /// never a widened method. An unknown or unclassified origin
    /// (<null>) returns <see langword="false"/> — every call falls
    /// through to the session check.
    ///
    /// The predicate alone does not authenticate: callers must also present an
    /// <c>Authorization: Bearer …</c> header (see
    /// <see cref="AdminEdgeHttp.HasBootstrapBearer"/>); Core
    /// ValidateBootstrapCredential stays the sole verifier.
    /// </summary>
    internal static bool IsBootstrapJourneyForOrigin(string method, string path, AdminSurfaceOrigin? origin)
    {
        if (origin != AdminSurfaceOrigin.Operator && origin != AdminSurfaceOrigin.Tenant)
        {
            return false;
        }
        return IsBootstrapJourneyOperator(method, path);
    }

    /// <summary>The operator-origin 9-route set (verbatim from the pre-split IsBootstrapJourney).</summary>
    private static bool IsBootstrapJourneyOperator(string method, string path)
    {
        if (string.Equals(method, "POST", StringComparison.OrdinalIgnoreCase)
            && string.Equals(path, "/v1/tenants", StringComparison.Ordinal))
        {
            return true;
        }

        if (string.Equals(method, "GET", StringComparison.OrdinalIgnoreCase)
            && string.Equals(path, "/v1/policy/catalogue", StringComparison.Ordinal))
        {
            return true;
        }

        // /v1/tenants/{slug} and /v1/tenants/{slug}/{action}: split into
        // non-empty segments so {slug} is exactly one path segment
        // ([^/]+ in the gateway regexes).
        var segments = path.Split('/', StringSplitOptions.RemoveEmptyEntries);
        if (segments.Length < 3
            || !string.Equals(segments[0], "v1", StringComparison.Ordinal)
            || !string.Equals(segments[1], "tenants", StringComparison.Ordinal)
            || string.IsNullOrEmpty(segments[2]))
        {
            return false;
        }

        var isPost = string.Equals(method, "POST", StringComparison.OrdinalIgnoreCase);
        var isPatch = string.Equals(method, "PATCH", StringComparison.OrdinalIgnoreCase);
        var isGet = string.Equals(method, "GET", StringComparison.OrdinalIgnoreCase);

        if (segments.Length == 3)
        {
            return isPatch || isGet;
        }

        if (segments.Length == 4)
        {
            var action = segments[3];
            if (isPost)
            {
                return string.Equals(action, "complete", StringComparison.Ordinal)
                    || string.Equals(action, "retry", StringComparison.Ordinal)
                    || string.Equals(action, "invitations", StringComparison.Ordinal);
            }

            if (isGet)
            {
                return string.Equals(action, "status", StringComparison.Ordinal)
                    || string.Equals(action, "invitations", StringComparison.Ordinal);
            }
        }

        return false;
    }

    /// <summary>
    /// Tenant-origin operation allowlist (TKT-352a / ADR-041 D4): the EXACT
    /// set of tenant-admin operations served on the tenant origin — the
    /// methods+paths below and nothing else, plus (TKT-316g) the
    /// payment-step POSTs (/v1/tenants/{slug}/payment/setup-intent,
    /// …/save-method and …/customer-details), (TKT-316q) the market-catalog authoring Save
    /// POST (/v1/tenants/{slug}/market-catalog/save), and (TKT-316o,
    /// 2026-11-18 user ruling, verbatim: "Add tenant-origin, scoped")
    /// POST /v1/tenants/{slug}/complete. The /complete admission is
    /// SCOPED: it reaches the handler only for (i) org_admin tenant
    /// sessions and (ii) stage ∈ {wizard_in_progress, provisioning}
    /// (the ADR-011 pre-`active` stages). The scoping is enforced at
    /// the handler (CompleteTenant → CompleteStageGate), never here —
    /// this allowlist stays method+path only. Anything else returns
    /// <see langword="false"/>; the call hits the endpoint map, finds no
    /// match (or the journey-forward guard denies it pre-forward), and
    /// renders the generic 404-style denial. <c>retryTenant</c>/
    /// <c>createTenant</c> are operator-provisioning lifecycle operations —
    /// they are NOT here (operator-only; bootstrap leg).
    ///
    /// Slug positions match exactly one path segment (non-empty); method match
    /// is case-insensitive like the rest of the edge's predicates.
    /// </summary>
    internal static bool IsTenantAdminRouteFor(string method, string path)
    {
        var segments = path.Split('/', StringSplitOptions.RemoveEmptyEntries);
        var isGet = string.Equals(method, "GET", StringComparison.OrdinalIgnoreCase);
        var isPatch = string.Equals(method, "PATCH", StringComparison.OrdinalIgnoreCase);
        var isPost = string.Equals(method, "POST", StringComparison.OrdinalIgnoreCase);

        if (segments.Length == 3
            && string.Equals(segments[0], "v1", StringComparison.Ordinal)
            && string.Equals(segments[1], "tenants", StringComparison.Ordinal)
            && !string.IsNullOrEmpty(segments[2])
            && (isGet || isPatch))
        {
            return true;
        }

        if (segments.Length == 4
            && string.Equals(segments[0], "v1", StringComparison.Ordinal)
            && string.Equals(segments[1], "tenants", StringComparison.Ordinal)
            && !string.IsNullOrEmpty(segments[2]))
        {
            var action = segments[3];
            if (isGet && (string.Equals(action, "status", StringComparison.Ordinal)
                          || string.Equals(action, "invitations", StringComparison.Ordinal)))
            {
                return true;
            }
            if (isPost && string.Equals(action, "invitations", StringComparison.Ordinal))
            {
                return true;
            }
            // TKT-316o (2026-11-18 user ruling, verbatim: "Add
            // tenant-origin, scoped"): POST /v1/tenants/{slug}/complete
            // is admitted on the tenant origin, SCOPED — org_admin
            // tenant sessions with stage ∈ {wizard_in_progress,
            // provisioning} (the ADR-011 pre-`active` stages) only. The
            // scoping is enforced at the handler (CompleteTenant →
            // CompleteStageGate), never here; this allowlist stays
            // method+path only.
            if (isPost && string.Equals(action, "complete", StringComparison.Ordinal))
            {
                return true;
            }
        }

        // TKT-316g: the first-admin payment step (money gate). Two
        // tenant-admin POST operations on the path shape
        // /v1/tenants/{slug}/payment/{op} — session-bound tenant origin
        // only; core re-enforces the same window (the RPC refuses
        // out-of-window), and the operator origin is governed by the
        // bootstrap-journey predicate, not this allowlist.
        if (isPost
            && segments.Length == 5
            && string.Equals(segments[0], "v1", StringComparison.Ordinal)
            && string.Equals(segments[1], "tenants", StringComparison.Ordinal)
            && !string.IsNullOrEmpty(segments[2])
            && string.Equals(segments[3], "payment", StringComparison.Ordinal)
            && (string.Equals(segments[4], "setup-intent", StringComparison.Ordinal)
                || string.Equals(segments[4], "save-method", StringComparison.Ordinal)
                || string.Equals(segments[4], "customer-details", StringComparison.Ordinal)))
        {
            return true;
        }

        // TKT-316q: the market-catalog authoring Save (first-admin money
        // gate's authoring sibling). One tenant-admin POST on the path
        // shape /v1/tenants/{slug}/market-catalog/save — session-bound
        // tenant origin only; the edge forwards to core's
        // CatalogAdminService.SaveOverrides (tenancy decided once at core
        // from the assertion), and the operator origin is governed by the
        // bootstrap-journey predicate, not this allowlist.
        if (isPost
            && segments.Length == 5
            && string.Equals(segments[0], "v1", StringComparison.Ordinal)
            && string.Equals(segments[1], "tenants", StringComparison.Ordinal)
            && !string.IsNullOrEmpty(segments[2])
            && string.Equals(segments[3], "market-catalog", StringComparison.Ordinal)
            && string.Equals(segments[4], "save", StringComparison.Ordinal))
        {
            return true;
        }

        // TKT-316o: the wizard-render refresh seam. A tenant-admin POST on
        // the path shape /v1/passport/refresh — session-bound tenant origin
        // only; the tenant is resolved from the session's own binding (no
        // path slug); the refresh is the M-Refresh-Binding seam (every
        // authentic wizard render refreshes the passport TTL); the operator
        // origin is governed by the bootstrap-journey predicate, not this
        // allowlist. Byte-compatible with the frontend lane's landed
        // refresh hook (ee865a7b).
        if (isPost
            && segments.Length == 3
            && string.Equals(segments[0], "v1", StringComparison.Ordinal)
            && string.Equals(segments[1], "passport", StringComparison.Ordinal)
            && string.Equals(segments[2], "refresh", StringComparison.Ordinal))
        {
            return true;
        }

        // TKT-316r: the market-wrap absorber pair. A tenant-admin GET on
        // the path shape /v1/tenants/{slug}/stripe/market-wrap-pubkey (the
        // Transit public half of the tenant's market KEK) and a
        // tenant-admin POST on /v1/tenants/{slug}/stripe/market-wrap (the
        // opaque browser-wrapped cell; never plaintext) — session-bound
        // tenant origin only; the edge forwards to core's
        // CatalogAdminService.ExportMarketPubkey / StoreMarketWrap (tenancy
        // decided once at core from the assertion). The operator origin is
        // governed by the bootstrap-journey predicate, not this allowlist.
        if (segments.Length == 5
            && string.Equals(segments[0], "v1", StringComparison.Ordinal)
            && string.Equals(segments[1], "tenants", StringComparison.Ordinal)
            && !string.IsNullOrEmpty(segments[2])
            && string.Equals(segments[3], "stripe", StringComparison.Ordinal))
        {
            if (isGet && string.Equals(segments[4], "market-wrap-pubkey", StringComparison.Ordinal))
            {
                return true;
            }
            if (isPost && string.Equals(segments[4], "market-wrap", StringComparison.Ordinal))
            {
                return true;
            }
        }

        return false;
    }
}
