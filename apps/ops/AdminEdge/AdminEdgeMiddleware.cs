// AdminEdgeMiddleware.cs - Auth / CORS / CSRF middleware (TKT-277a, D6(a)-(d))
//
// The admin edge's three enforcement layers, in pipeline order:
//   1. AdminCorsPolicyMiddleware — CORS policy (D6(b)); only the two
//      admin-surface origins may make cross-origin calls.
//   2. AdminCsrfMiddleware — CSRF protection on state-changing HTTP methods
//      (D6(c)), per-origin cookie namespaces (D8).
//   3. AdminAuthMiddleware — OPAQUE-first auth enforcement (D6(a) per ADR-017)
//      with operator allowlist enforcement (ADR-025 §1).
//
// gRPC traffic (content-type: application/grpc) is mesh-internal and held to
// the D6(d) mTLS/service-identity hop standard — NOT the browser session
// model — so it is excluded from the cookie auth and CSRF layers.

using System;
using System.Security.Claims;
using System.Threading.Tasks;
using CsPrng.Ops.TenantJourney;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// OPAQUE-first auth enforcement at the edge (D6(a), per ADR-017). Requests to
/// protected endpoints without a valid server-side session are rejected 401;
/// a session whose operator identity is not on the operator allowlist (the
/// ADR-025 §1 operator trust function) is rejected 403. Sliding renewal
/// re-issues the session cookie. The ceremony itself (OPAQUE PAKE via Signal,
/// assertion verification) is the platform auth path — the edge only ever sees
/// the minted session; zero password material crosses this boundary
/// (ADR-017 §1).
/// </summary>
public sealed class AdminAuthMiddleware
{
    private readonly RequestDelegate _next;
    private readonly AdminEdgeOptions _options;
    private readonly AdminSessionStore _sessions;
    private readonly IPassportBacking _passports;
    private readonly ILogger<AdminAuthMiddleware> _logger;

    public AdminAuthMiddleware(
        RequestDelegate next,
        AdminEdgeOptions options,
        AdminSessionStore sessions,
        IPassportBacking passports,
        ILogger<AdminAuthMiddleware> logger)
    {
        _next = next;
        _options = options;
        _sessions = sessions;
        _passports = passports;
        _logger = logger;
    }

    public async Task InvokeAsync(HttpContext context)
    {
        if (AdminEdgeHttp.IsGrpcRequest(context) || AdminEdgeEndpoints.IsPublicPath(context.Request.Path.Value ?? string.Empty))
        {
            await _next(context);
            return;
        }

        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, _options);
        if (origin is null)
        {
            await RejectAsync(context, StatusCodes.Status401Unauthorized, "unauthenticated");
            return;
        }

        // Bootstrap-journey passthrough (TKT-320 Item 1, origin-scoped by
        // TKT-352a / ADR-041 D4; widened to the tenant origin by TKT-316z /
        // ADR-027a D1): on the OPERATOR and the TENANT origin, a matching
        // method+path WITH an Authorization: Bearer … header skips the
        // session-cookie check and forwards the bearer untouched downstream
        // (Core ValidateBootstrapCredential verifies). A matching route
        // WITHOUT a bearer falls through to the session check below — the
        // same generic 401 as today, no enumeration oracle. The edge never
        // parses, verifies, or logs the bearer. On any unknown/unclassified
        // origin the predicate returns false: the bypass is dead there.
        if (AdminEdgeHttp.HasBootstrapBearer(context)
            && AdminEdgeEndpoints.IsBootstrapJourneyForOrigin(
                context.Request.Method,
                context.Request.Path.Value ?? string.Empty,
                origin))
        {
            await _next(context);
            return;
        }

        // TKT-316o: resolve the session, rehydrating a tenant-origin session
        // from the live Core passport when the in-memory session is gone
        // (30-minute lifetime or an ops restart) but the durable resume cookie
        // is present. Operator-origin misses are untouched (no resume path).
        var session = await ResolveSessionAsync(context, origin.Value);
        if (session is null)
        {
            await RejectAsync(context, StatusCodes.Status401Unauthorized, "unauthenticated");
            return;
        }

        if (origin.Value == AdminSurfaceOrigin.Operator && !_options.OperatorAllowlist.Contains(session.Identity))
        {
            _logger.LogWarning("Operator session rejected: {Identity} is not on the operator allowlist", session.Identity);
            await RejectAsync(context, StatusCodes.Status403Forbidden, "forbidden");
            return;
        }

        // Tenant-admin operation allowlist (TKT-352a / ADR-041 D4): an
        // authenticated tenant-origin call outside the exact allowlist
        // denies with the ONE generic 404-style envelope, byte-identical
        // to unknown-slug (no oracle; retryTenant/createTenant are
        // operator-only provisioning lifecycle operations and are never
        // allowlisted here; completeTenant is allowlisted scoped per
        // the 2026-11-18 user ruling — see IsTenantAdminRouteFor and
        // CompleteStageGate). Fail-closed for any journey
        // verb added later that nobody remembered to allowlist.
        if (origin.Value == AdminSurfaceOrigin.Tenant
            && !AdminEdgeEndpoints.IsTenantAdminRouteFor(
                context.Request.Method,
                context.Request.Path.Value ?? string.Empty))
        {
            await AdminTenantScope.RejectWithGeneric404Async(context);
            return;
        }

        if (_sessions.TryRenew(session))
        {
            AdminSessionCookies.Append(context, _options, origin.Value, session);
        }

        context.Items[AdminEdgeEndpoints.AdminSessionItemKey] = session;
        var identity = new ClaimsIdentity("admin-edge");
        identity.AddClaim(new Claim(ClaimTypes.NameIdentifier, session.Identity));
        identity.AddClaim(new Claim("admin_origin", origin.Value.ToString().ToLowerInvariant()));
        identity.AddClaim(new Claim("session_id", session.SessionId));
        context.User = new ClaimsPrincipal(identity);

        await _next(context);
    }

    /// <summary>
    /// Session resolution for the auth gate. The ordinary path is byte-for-byte
    /// the request-cookie → in-memory lookup. On a MISS the tenant origin alone
    /// gets one extra chance: rehydrate from the live passport addressed by the
    /// durable resume cookie. Rehydration is deliberately here (the auth gate)
    /// and NOT in <see cref="AdminCsrfMiddleware.ResolveSession"/>: the CSRF
    /// layer runs FIRST in the pipeline, and on a stale-session POST its
    /// double-submit fallback must validate against the token still in the
    /// browser jar before the auth layer rotates the cookies. Rehydrating there
    /// would mint a fresh CsrfToken and turn that first post-restart POST into a
    /// 400. Rehydrating here appends the fresh session + CSRF cookies so the
    /// jar and the session agree from the next request onward.
    /// </summary>
    private async Task<AdminSessionEntry?> ResolveSessionAsync(HttpContext context, AdminSurfaceOrigin origin)
    {
        var sessionId = context.Request.Cookies[origin.SessionCookieName()];
        if (sessionId is not null && _sessions.TryGet(origin, sessionId, out var existing))
        {
            return existing;
        }
        // Operator origin (and any future non-tenant origin) has no passport
        // and never reads the resume cookie: its miss stays the same 401.
        return origin == AdminSurfaceOrigin.Tenant
            ? await TryRehydrateFromPassportAsync(context)
            : null;
    }

    /// <summary>
    /// TKT-316o: re-resolve a LIVE passport from the durable resume cookie and
    /// mint a fresh disposable tenant-origin session bound to it (the same
    /// identity/binding shape the accept seam mints). The passport row is the
    /// authority: expiry and invalidation are decided at read inside Core, so a
    /// dead/passed/completed passport collapses to NotFound and the caller
    /// emits the existing generic 401 — no oracle, no partial session, no new
    /// passport mint and no grant. No token, hash, passport id, email or cookie
    /// value is logged; the only log the rehydration path could reach is the
    /// generic rejection in <see cref="InvokeAsync"/>, which carries none of them.
    /// </summary>
    private async Task<AdminSessionEntry?> TryRehydrateFromPassportAsync(HttpContext context)
    {
        var hash = context.Request.Cookies[AdminSurfaceOrigins.TenantPassportResumeCookieName];
        if (string.IsNullOrEmpty(hash))
        {
            return null;
        }

        PassportStoreStatus status;
        PassportBinding? binding;
        try
        {
            (status, binding) = await _passports.FindLiveByTokenHashAsync(hash, context.RequestAborted);
        }
        catch (Exception)
        {
            // Fail closed: any transport/shape error is the same generic denial.
            return null;
        }
        if (status != PassportStoreStatus.Ok || binding is null)
        {
            return null;
        }

        // Fresh disposable session bound to the EXISTING passport — identity
        // byte-identical to the accept-minted tenant:{tid}:{email} shape. No
        // passport write, no TTL re-arm, no re-grant (resume never mints).
        var session = _sessions.Create(
            AdminSurfaceOrigin.Tenant,
            $"tenant:{binding.TenantId}:{binding.InviteeEmail}",
            binding.TenantId,
            binding.TenantSlug,
            binding.Role,
            binding.InviteeEmail,
            binding.PassportId.ToString(),
            binding.ExpiresAt);
        AdminSessionCookies.Append(context, _options, AdminSurfaceOrigin.Tenant, session);
        AdminSessionCookies.AppendCsrf(context, _options, AdminSurfaceOrigin.Tenant, session);
        context.Items[AdminEdgeEndpoints.AdminSessionItemKey] = session;
        return session;
    }

    private static async Task RejectAsync(HttpContext context, int statusCode, string error)
    {
        context.Response.StatusCode = statusCode;
        await context.Response.WriteAsJsonAsync(new { error });
    }
}

/// <summary>
/// CSRF protection on state-changing HTTP methods (POST/PUT/PATCH/DELETE) —
/// D6(c). Token model: a per-origin CSRF cookie namespace (D8) carrying a
/// session-bound token (sync-token pattern) — once a session exists, the
/// X-CSRF-Token header must match the token stored IN THE SESSION, so a
/// cross-site attacker cannot forge it (the cookie is always overwritten with
/// the session token for session-bound requests). Pre-auth (the login
/// ceremony) uses double-submit: the header must equal the issued cookie. The
/// token cookie is not HttpOnly so first-party JS can read it and echo it in
/// the header (the documented SPA antiforgery pattern).
/// </summary>
public sealed class AdminCsrfMiddleware
{
    private readonly RequestDelegate _next;
    private readonly AdminEdgeOptions _options;
    private readonly AdminSessionStore _sessions;

    public AdminCsrfMiddleware(RequestDelegate next, AdminEdgeOptions options, AdminSessionStore sessions)
    {
        _next = next;
        _options = options;
        _sessions = sessions;
    }

    public async Task InvokeAsync(HttpContext context)
    {
        if (AdminEdgeHttp.IsGrpcRequest(context) || AdminEdgeEndpoints.IsPlatformHealthPath(context.Request.Path.Value ?? string.Empty))
        {
            await _next(context);
            return;
        }

        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, _options);
        if (origin is null)
        {
            // Unknown host: no perimeter to protect — auth/fallback governs.
            await _next(context);
            return;
        }

        var csrfCookieName = origin.Value.CsrfCookieName();

        // Bootstrap-journey passthrough (TKT-320 Item 1, origin-scoped by
        // TKT-352a / ADR-041 D4; widened to the tenant origin by TKT-316z /
        // ADR-027a D1): a state-changing bootstrap-journey request
        // (operator or tenant origin — the same predicate as
        // AdminAuthMiddleware, bearer-gated) skips the session-bound CSRF
        // check for want of a session — otherwise the exempted POST/PATCH
        // still fails 400 before reaching Core. Safe-method handling below
        // is unchanged. On any unknown/unclassified origin the predicate
        // returns false: the passthrough never fires there. The CSRF leg
        // never exceeds the D1 admit (AC1b): state-changing requests
        // outside the nine combos fall through to the double-submit.
        if (IsStateChanging(context.Request.Method)
            && AdminEdgeHttp.HasBootstrapBearer(context)
            && AdminEdgeEndpoints.IsBootstrapJourneyForOrigin(
                context.Request.Method,
                context.Request.Path.Value ?? string.Empty,
                origin))
        {
            await _next(context);
            return;
        }

        if (IsStateChanging(context.Request.Method))
        {
            var headerToken = context.Request.Headers["X-CSRF-Token"].ToString();
            var cookieToken = context.Request.Cookies[csrfCookieName];
            var session = ResolveSession(context, origin.Value);

            var valid = session is not null
                ? string.Equals(headerToken, session.CsrfToken, StringComparison.Ordinal)
                : !string.IsNullOrEmpty(headerToken) && string.Equals(headerToken, cookieToken, StringComparison.Ordinal);

            if (!valid)
            {
                context.Response.StatusCode = StatusCodes.Status400BadRequest;
                await context.Response.WriteAsJsonAsync(new { error = "csrf-validation-failed" });
                return;
            }

            await _next(context);
            return;
        }

        // Safe methods: ensure the CSRF cookie exists. For a session-bound
        // request it mirrors the session token (always overwrites any attacker-
        // or pre-auth-set cookie); pre-auth it carries a freshly issued token.
        var bound = ResolveSession(context, origin.Value);
        if (bound is not null)
        {
            AppendCsrfCookie(context, csrfCookieName, bound.CsrfToken);
        }
        else if (string.IsNullOrEmpty(context.Request.Cookies[csrfCookieName]))
        {
            AppendCsrfCookie(context, csrfCookieName, AdminSessionStore.NewToken());
        }

        await _next(context);
    }

    private AdminSessionEntry? ResolveSession(HttpContext context, AdminSurfaceOrigin origin)
    {
        var sessionId = context.Request.Cookies[origin.SessionCookieName()];
        if (sessionId is null)
        {
            return null;
        }
        return _sessions.TryGet(origin, sessionId, out var session) ? session : null;
    }

    private void AppendCsrfCookie(HttpContext context, string cookieName, string token)
    {
        context.Response.Cookies.Append(cookieName, token, new CookieOptions
        {
            HttpOnly = false,
            Secure = _options.SessionCookieSecure,
            SameSite = SameSiteMode.Lax,
            Path = "/",
            IsEssential = true,
        });
    }

    internal static bool IsStateChanging(string method) =>
        string.Equals(method, "POST", StringComparison.OrdinalIgnoreCase) ||
        string.Equals(method, "PUT", StringComparison.OrdinalIgnoreCase) ||
        string.Equals(method, "PATCH", StringComparison.OrdinalIgnoreCase) ||
        string.Equals(method, "DELETE", StringComparison.OrdinalIgnoreCase);
}

/// <summary>
/// CORS policy enforcement at the edge (D6(b) bounded replication). Only the
/// two admin-surface origins may make cross-origin calls; every other Origin
/// is rejected outright (403, no Access-Control-Allow-Origin header).
/// Dev-only exception: <c>AllowAnyOrigin</c> (ADMIN_EDGE_ALLOW_ANY_ORIGIN)
/// accepts and reflects any Origin — production never sets it. This
/// middleware runs FIRST so disallowed origins never reach the built-in CORS
/// middleware (registered by <see cref="AdminEdgeServiceCollectionExtensions"/>),
/// which emits the allow-credentials headers and short-circuits preflight for
/// the allowed origins.
/// </summary>
public sealed class AdminCorsPolicyMiddleware
{
    private readonly RequestDelegate _next;
    private readonly AdminEdgeOptions _options;

    public AdminCorsPolicyMiddleware(RequestDelegate next, AdminEdgeOptions options)
    {
        _next = next;
        _options = options;
    }

    public async Task InvokeAsync(HttpContext context)
    {
        if (AdminEdgeHttp.IsGrpcRequest(context))
        {
            await _next(context);
            return;
        }

        var origin = context.Request.Headers.Origin.ToString();
        if (string.IsNullOrEmpty(origin))
        {
            // Non-browser / same-origin request — no CORS semantics apply.
            await _next(context);
            return;
        }

        if (_options.AllowAnyOrigin)
        {
            // Dev-only allow-any-origin (ADMIN_EDGE_ALLOW_ANY_ORIGIN): accept
            // any requesting origin and reflect it in permissive CORS headers
            // (the built-in policy below only knows the configured origins, so
            // reflect here for origins it would not emit). Session/auth/CSRF
            // checks downstream are untouched. Origins the built-in policy
            // already allows are left to it (no duplicate header).
            if (!_options.AllowedOrigins.Contains(origin))
            {
                var headers = context.Response.Headers;
                headers["Access-Control-Allow-Origin"] = origin;
                headers["Access-Control-Allow-Credentials"] = "true";
                headers["Vary"] = "Origin";
                if (string.Equals(context.Request.Method, "OPTIONS", StringComparison.OrdinalIgnoreCase)
                    && !string.IsNullOrEmpty(context.Request.Headers["Access-Control-Request-Method"]))
                {
                    headers["Access-Control-Allow-Methods"] =
                        context.Request.Headers["Access-Control-Request-Method"].ToString();
                    var requestedHeaders = context.Request.Headers["Access-Control-Request-Headers"].ToString();
                    headers["Access-Control-Allow-Headers"] = string.IsNullOrEmpty(requestedHeaders)
                        ? "Content-Type, X-CSRF-Token, Authorization, Idempotency-Key"
                        : requestedHeaders;
                    headers["Access-Control-Max-Age"] = "600";
                }
            }
            await _next(context);
            return;
        }

        if (!_options.AllowedOrigins.Contains(origin))
        {
            context.Response.StatusCode = StatusCodes.Status403Forbidden;
            await context.Response.WriteAsJsonAsync(new { error = "origin-not-allowed" });
            return;
        }

        await _next(context);
    }
}

/// <summary>
/// The founder (bootstrap-bearer) admit carrier (TKT-316z / ADR-027a D3
/// seam 2, step 6): the validated bound row returned by core's
/// ValidateBootstrap RPC plus the SHA-256 digest of the bearer
/// (base64url-no-pad, trailing '=' only trimmed) for the audit receipts
/// (D5). Handlers that need claimant identity read this carrier;
/// handlers that need tenant scope read <c>SessionOf</c>. The raw bearer
/// never rides the carrier.
/// </summary>
public sealed record BootstrapFounderItem(
    string Subject,
    string Jti,
    string BoundTenantId,
    long ExpiryUnix,
    long IssuedAtUnix,
    string BearerDigest,
    // The D5 binding class of the admitted credential: "bound" on the
    // own-row admit (BoundTenantId ordinal-equals the slug-resolved row),
    // "orphan" on the create admit (unbound; POST /v1/tenants only).
    string Binding);

/// <summary>
/// Slug↔session-tenant compare at the tenant-journey handler edge
/// (TKT-352a / ADR-041 D3 items 1–2; extended by TKT-316z / ADR-027a
/// D3 seam 2 — the sessionless bound-row founder admit). One call per
/// {slug}-taking tenant-admin handler, right after slug-shape
/// validation and before forwarding.
///
/// The operator leg passes through (cross-tenant by job function,
/// ADR-025 §1). On the tenant leg the path slug must equal the session's
/// bound TenantSlug (ordinal); any failure fails closed: the handler
/// returns the generic 404-style denial (byte-identical to unknown-slug),
/// and — for an authenticated tenant session — exactly one denial-audit
/// row lands in the invite-denial sink (IdentityClass
/// "authenticated_tenant_admin", ReasonClass "TenantJourneySlugMismatch",
/// TokenHash = SHA-256 of the session id). Unknown/unclassified origin is
/// unreachable in the pipeline (the auth middleware 401s first) and fails
/// closed regardless.
///
/// D3 (TKT-316z): when no session admits, a request carrying a bootstrap
/// bearer on the D1 nine-route set is admitted iff the validated
/// credential's BoundTenantId ordinal-equals the slug-resolved row (via
/// core GetTenant); the unbound credential is admitted only at
/// POST /v1/tenants (the orphan-authorized route). Every failure maps to
/// the same byte-identical generic 404 — never a discriminating refusal.
/// Every D3 decision emits exactly one gate row (IAdminJourneyAuditSink)
/// before the forward (admit) or before the 404 (deny): founder identity
/// class, SHA-256 bearer digest, `binding=bound|orphan|unbound`,
/// `authorizer=bearer`, `verdict=admit|deny`, `slug=<slug>` — never a
/// role, never the raw bearer, never the session. A request whose
/// session admits yields NO gate row (the session class is satisfied by
/// construction at HEAD — D5).
/// </summary>
internal static class AdminTenantScope
{
    internal static async Task<bool> RequireMatchingTenantAsync(HttpContext context, string slug, string action)
    {
        var options = context.RequestServices?.GetService<AdminEdgeOptions>();
        var origin = options is null
            ? null
            : AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
        if (origin is null)
        {
            return false;
        }
        if (origin.Value == AdminSurfaceOrigin.Operator)
        {
            return true;
        }

        var session = SessionOf(context);
        if (session is not null
            && session.TenantSlug.Length > 0
            && string.Equals(session.TenantSlug, slug, StringComparison.Ordinal))
        {
            return true;
        }

        if (AdminEdgeHttp.HasBootstrapBearer(context))
        {
            var outcome = await TryAdmitBoundRowAsync(context, slug, action).ConfigureAwait(false);
            if (outcome.Item is not null)
            {
                context.Items[AdminEdgeEndpoints.BootstrapSessionItemKey] = outcome.Item;
                return true;
            }
            return false;
        }

        RecordSlugMismatch(context, session);
        return false;
    }

    /// <summary>The founder admit carrier, when this request was bootstrap-admitted at a handler seam.</summary>
    internal static BootstrapFounderItem? FounderOf(HttpContext context) =>
        context.Items.TryGetValue(AdminEdgeEndpoints.BootstrapSessionItemKey, out var raw)
        && raw is BootstrapFounderItem item
            ? item
            : null;

    // D3 admission logic (ADR-027a D3 seam 2). Order: SessionOf first
    // (at the call site), bound-row admit second (here). Every failure
    // maps to the byte-identical generic 404 — never a discriminating
    // refusal. Exactly one gate row per D3 decision on a D1 route (D5).
    private readonly record struct FounderAdmitOutcome(BootstrapFounderItem? Item);

    private static async Task<FounderAdmitOutcome> TryAdmitBoundRowAsync(HttpContext context, string slug, string action)
    {
        var method = context.Request.Method;
        var path = context.Request.Path.Value ?? string.Empty;
        var options = context.RequestServices?.GetService<AdminEdgeOptions>();
        var origin = options is null
            ? null
            : AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
        // The D3 seam applies only to the D1 nine-route set; a bearer on
        // any other route yields no admit and no row (the handler's own
        // denial posture, unchanged).
        if (!AdminEdgeEndpoints.IsBootstrapJourneyForOrigin(method, path, origin))
        {
            return new FounderAdmitOutcome(null);
        }

        var audit = context.RequestServices?.GetService<IAdminJourneyAuditSink>();
        // The sink is a seam-first fail-closed dependency (D5): absent
        // sink ⇒ the admission refuses — the audit leg never enters the
        // silent admitted path. The deny cannot write a row either.
        if (audit is null)
        {
            return new FounderAdmitOutcome(null);
        }

        var bearer = BearerOf(context);
        if (bearer is null)
        {
            return new FounderAdmitOutcome(null);
        }
        var digest = Digest(bearer);

        BootstrapVerification? verification;
        try
        {
            verification = await ValidateBootstrapAsync(context, bearer).ConfigureAwait(false);
        }
        catch (Exception)
        {
            // Core refused (malformed, expired, revoked, wrong-audience,
            // B2-pattern) — fail closed. The binding class is
            // unverifiable by construction; the deny row carries
            // binding=unbound as the fail-closed default (never orphan,
            // never bound — no binding can be asserted).
            RecordFounderGateRow(context, audit, action, digest, binding: "unbound", verdict: "deny", slug);
            return new FounderAdmitOutcome(null);
        }

        var isCreate = string.Equals(method, "POST", StringComparison.OrdinalIgnoreCase)
            && string.Equals(path, "/v1/tenants", StringComparison.Ordinal);
        if (isCreate)
        {
            if (verification.BoundTenantId.Length == 0)
            {
                // The orphan-authorized case: unbound credentials pass
                // only at POST /v1/tenants (R3 / D3 step 4).
                RecordFounderGateRow(context, audit, action, digest, "orphan", "admit", slug);
                return new FounderAdmitOutcome(new BootstrapFounderItem(
                    verification.Subject, verification.Jti, verification.BoundTenantId,
                    verification.ExpiryUnix, verification.IssuedAtUnix, digest, Binding: "orphan"));
            }
            // A bound credential cannot mint a second row — one token,
            // one row (authorizeCreate at the core seam agrees).
            RecordFounderGateRow(context, audit, action, digest, "bound", "deny", slug);
            return new FounderAdmitOutcome(null);
        }

        if (verification.BoundTenantId.Length == 0)
        {
            // Unbound at a non-create own-row path — never admits (R3 /
            // D3 step 4), even if core's continuation fallback would.
            RecordFounderGateRow(context, audit, action, digest, "unbound", "deny", slug);
            return new FounderAdmitOutcome(null);
        }

        TenantDetail? row = null;
        try
        {
            var ctx = FounderForwardContext(context, bearer);
            row = await GetTenantAsync(context, slug, ctx).ConfigureAwait(false);
        }
        catch (Exception)
        {
            // Row unresolvable or core refusal (incl. wrong-slug) — the
            // one byte-identical denial.
            RecordFounderGateRow(context, audit, action, digest, "bound", "deny", slug);
            return new FounderAdmitOutcome(null);
        }

        if (!Guid.TryParse(verification.BoundTenantId, out var boundId)
            || row is null
            || !Guid.TryParse(row.Id, out var rowId)
            || boundId != rowId)
        {
            RecordFounderGateRow(context, audit, action, digest, "bound", "deny", slug);
            return new FounderAdmitOutcome(null);
        }

        RecordFounderGateRow(context, audit, action, digest, "bound", "admit", slug);
        return new FounderAdmitOutcome(new BootstrapFounderItem(
            verification.Subject, verification.Jti, verification.BoundTenantId,
            verification.ExpiryUnix, verification.IssuedAtUnix, digest, Binding: "bound"));
    }

    // Builds the forward context for the D3 GetTenant hop: carries the
    // raw bearer verbatim (core validates it and runs its own-row
    // authorizeRow pass-through — the R10 own-row proof), never logs it,
    // and pins the same 5s deadline every journey forward uses.
    private static ForwardContext FounderForwardContext(HttpContext context, string bearer)
    {
        var requestId = context.Request.Headers["x-request-id"].ToString().Trim();
        return new ForwardContext(
            string.IsNullOrEmpty(requestId) ? Guid.NewGuid().ToString() : requestId,
            new CallerContext(bearer, HasCredentials: true),
            IdempotencyKey: null,
            DeadlineMs: TenantJourneyService.ForwardDeadlineMs);
    }

    // The SHA-256 digest of the raw bearer, base64url-no-pad, trailing
    // '=' only trimmed (ADR-027a D5). Never the raw bearer, never the
    // JTI normative content.
    private static string Digest(string bearer)
    {
        var bytes = System.Security.Cryptography.SHA256.HashData(System.Text.Encoding.UTF8.GetBytes(bearer));
        return Convert.ToBase64String(bytes).TrimEnd('=').Replace('+', '-').Replace('/', '_');
    }

    private static string? BearerOf(HttpContext context)
    {
        var header = context.Request.Headers.Authorization.ToString().Trim();
        const string scheme = "Bearer";
        if (header.Length <= scheme.Length
            || !header.StartsWith(scheme, StringComparison.OrdinalIgnoreCase)
            || !char.IsWhiteSpace(header[scheme.Length]))
        {
            return null;
        }
        var token = header.Substring(scheme.Length).Trim();
        return string.IsNullOrEmpty(token) ? null : token;
    }

    // The one D3 gate row (D5): founder identity class, digest identity,
    // binding/authorizer/verdict/slug — never a role, never the session,
    // never the raw bearer.
    private static void RecordFounderGateRow(
        HttpContext context,
        IAdminJourneyAuditSink audit,
        string action,
        string digest,
        string binding,
        string verdict,
        string slug)
    {
        try
        {
            var options = context.RequestServices?.GetService<AdminEdgeOptions>();
            var origin = options is null
                ? AdminSurfaceOrigin.Tenant
                : AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
            audit.Record(new AdminJourneyAuditRecord(
                DateTimeOffset.UtcNow,
                origin ?? AdminSurfaceOrigin.Tenant,
                AdminJourneyAuditIdentity.Founder,
                digest,
                action,
                $"binding={binding},authorizer=bearer,verdict={verdict},slug={slug}"));
        }
        catch
        {
            // Fire-and-forget discipline (D5): a sink failure never
            // alters the act's outcome — but see the admit-time sink
            // check in TryAdmitBoundRowAsync: no sink, no admit.
        }
    }

    private static Task<BootstrapVerification> ValidateBootstrapAsync(HttpContext context, string bearer)
    {
        var journey = context.RequestServices?.GetService<TenantJourneyService>()
            ?? throw new InvalidOperationException("TenantJourneyService is not registered");
        return journey.ValidateBootstrapAsync(FounderForwardContext(context, bearer));
    }

    private static Task<TenantDetail> GetTenantAsync(HttpContext context, string slug, ForwardContext ctx)
    {
        var journey = context.RequestServices?.GetService<TenantJourneyService>()
            ?? throw new InvalidOperationException("TenantJourneyService is not registered");
        return journey.GetTenantAsync(slug, ctx);
    }

    /// <summary>Emits the ONE generic 404-style denial (byte-pinned fixture).</summary>
    internal static async Task RejectWithGeneric404Async(HttpContext context)
    {
        context.Response.StatusCode = StatusCodes.Status404NotFound;
        context.Response.ContentType = TenantJourneyService.Generic404ContentType;
        await context.Response.Body.WriteAsync(System.Text.Encoding.UTF8.GetBytes(TenantJourneyService.Generic404Body));
    }

    private static void RecordSlugMismatch(HttpContext context, AdminSessionEntry? session)
    {
        if (session is null)
        {
            // No session to attribute — unreachable behind the auth middleware; fail closed.
            return;
        }
        try
        {
            var sink = context.RequestServices?.GetService<IAdminAcceptDenialSink>();
            sink?.Record(new AdminAcceptDenialEvent(
                DateTimeOffset.UtcNow,
                AdminSurfaceOrigin.Tenant,
                "authenticated_tenant_admin",
                "TenantJourneySlugMismatch",
                AdminAcceptDenial.RateLimitOutcomeAllowed,
                AdminAcceptDenial.HashToken(session.SessionId)));
        }
        catch
        {
            // Fire-and-forget discipline: a sink failure never alters the denial.
        }
    }

    private static AdminSessionEntry? SessionOf(HttpContext context) =>
        context.Items.TryGetValue(AdminEdgeEndpoints.AdminSessionItemKey, out var raw)
        && raw is AdminSessionEntry session
            ? session
            : null;
}

internal static class AdminEdgeHttp
{
    /// <summary>Mesh-internal gRPC traffic (D6(d)): content-type discriminator.</summary>
    public static bool IsGrpcRequest(HttpContext context) =>
        context.Request.Headers.ContentType.ToString().StartsWith("application/grpc", StringComparison.OrdinalIgnoreCase);

    /// <summary>
    /// Presence check only (TKT-320 Item 1): true when the request carries
    /// an <c>Authorization: Bearer …</c> header with a non-empty credential.
    /// The value is never parsed, verified, stored, or logged by the edge —
    /// Core <c>ValidateBootstrapCredential</c> is the sole verifier. Scheme
    /// match is case-insensitive, mirroring the gateway's
    /// <c>/^Bearer\s+(.+)$/i</c> extraction.
    /// </summary>
    public static bool HasBootstrapBearer(HttpContext context)
    {
        var header = context.Request.Headers.Authorization.ToString().Trim();
        const string scheme = "Bearer";
        return header.Length > scheme.Length
            && header.StartsWith(scheme, StringComparison.OrdinalIgnoreCase)
            && char.IsWhiteSpace(header[scheme.Length])
            && !string.IsNullOrWhiteSpace(header.Substring(scheme.Length));
    }
}
