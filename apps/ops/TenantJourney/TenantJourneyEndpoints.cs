// TenantJourneyEndpoints.cs — admin-side journey REST endpoints (TKT-277d)
//
// The admin-side endpoints from TKT-049's frozen endpoint table,
// reimplemented in C# in apps/ops (ADR-027 D4; placement only, D7 — every
// contract field stands), plus the admin-surface accept endpoints (D5)
// built to the TKT-277b ruling and the D8 session-fixation invariants.
//
// Thin-endpoint discipline (the frozen controller's): validate input at the
// boundary (400/409/422 envelopes), resolve request/caller context, delegate
// everything else to TenantJourneyService. Success semantics per the frozen
// matrix: POST create/invite → 201, POST complete/retry → 202, else → 200.
//
// Auth posture: the edge is default-deny (TKT-277a) — journey endpoints
// (except the frozen-public slug availability) require a server-side
// session; the accept endpoints are UNAUTHENTICATED and token-authorized
// (D6(e), 277b ruling R1) and are already in the auth layer's public-path
// set. Per-identity audit attribution (D6(f)): every authenticated journey
// act and every accept writes an audit record naming BOTH origin and
// identity class.

using System;
using System.Text.Json;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.TenantJourney;

/// <summary>DI registration for the journey REST surface (TKT-277d).</summary>
public static class TenantJourneyServiceCollectionExtensions
{
    /// <summary>
    /// Registers the journey surface: the tenant-journey gRPC backend (the
    /// ops→core hop, D6(d) mesh posture — see TenantJourneyGrpcBackend), the
    /// thin service, the invite-token store + accept service, and the
    /// per-identity audit sink. TryAdd for the backend so test venues can
    /// replace it wholesale (RemoveAll + AddSingleton stub).
    /// </summary>
    public static IServiceCollection AddTenantJourney(this IServiceCollection services)
    {
        var options = TenantJourneyOptions.FromEnvironment();
        services.AddSingleton(options);
        services.TryAddSingleton<ITenantJourneyBackend>(sp => new TenantJourneyGrpcBackend(
            sp.GetRequiredService<TenantJourneyOptions>(),
            sp.GetRequiredService<ILogger<TenantJourneyGrpcBackend>>()));
        services.AddSingleton<TenantJourneyService>(sp => new TenantJourneyService(
            sp.GetService<ITenantJourneyBackend>(),
            sp.GetRequiredService<ILogger<TenantJourneyService>>()));

        services.AddSingleton<InMemoryAdminInviteTokenStore>();
        // TKT-277j: the production adapter replaces the empty
        // in-memory singleton registration behind IAdminInviteTokenStore.
        // It delegates to the SAME InMemory instance (so tests seeding
        // via the concrete store stay visible), and as IHostedService
        // it polls Core GetPendingAdminInvites at startup + every
        // 5 minutes, registering hashed records. Fail-closed: a failed
        // poll registers nothing.
        services.AddSingleton<CorePendingAdminInviteClient>(sp => new CorePendingAdminInviteClient(
            sp.GetRequiredService<TenantJourneyOptions>()));
        services.AddSingleton<ProductionAdminInviteTokenStoreAdapter>(sp => new ProductionAdminInviteTokenStoreAdapter(
            sp.GetRequiredService<InMemoryAdminInviteTokenStore>(),
            sp.GetRequiredService<CorePendingAdminInviteClient>(),
            sp.GetRequiredService<ILogger<ProductionAdminInviteTokenStoreAdapter>>()));
        services.AddSingleton<IAdminInviteTokenStore>(
            sp => sp.GetRequiredService<ProductionAdminInviteTokenStoreAdapter>());
        services.AddSingleton<IHostedService>(
            sp => sp.GetRequiredService<ProductionAdminInviteTokenStoreAdapter>());
        services.AddSingleton<AdminInviteAcceptService>();
        services.AddSingleton<InMemoryAdminJourneyAuditSink>();
        services.AddSingleton<IAdminJourneyAuditSink>(
            sp => sp.GetRequiredService<InMemoryAdminJourneyAuditSink>());
        services.AddSingleton(OpaqueRelayOptions.FromEnvironment());
        // TKT-352a / ADR-041 D13: the OPAQUE start-registration relay to
        // Signal. TryAdd so test venues can replace it wholesale (RemoveAll +
        // AddSingleton fake).
        services.TryAddSingleton<IOpaqueRegistrationRelay>(sp => new OpaqueSignalRelay(
            sp.GetRequiredService<OpaqueRelayOptions>(),
            sp.GetRequiredService<ILogger<OpaqueSignalRelay>>()));
        return services;
    }
}

/// <summary>
/// Maps the journey REST endpoints + the admin-surface accept endpoints.
/// </summary>
public static class TenantJourneyEndpoints
{
    /// <summary>
    /// Maps the admin-side journey endpoints (frozen /v1/* paths — no
    /// gateway api prefix, per the ticket's path recommendation) and the
    /// invite-entry accept endpoints (D5, TKT-277b surface).
    /// </summary>
    public static IEndpointRouteBuilder MapTenantJourneyEndpoints(this IEndpointRouteBuilder endpoints)
    {
        endpoints.MapGet("/v1/slugs/{slug}/available", GetSlugAvailability);
        endpoints.MapPost("/v1/tenants", CreateTenant);
        endpoints.MapGet("/v1/tenants/{slug}", GetTenant);
        endpoints.MapPatch("/v1/tenants/{slug}", PatchTenant);
        endpoints.MapGet("/v1/tenants/{slug}/status", GetTenantStatus);
        endpoints.MapPost("/v1/tenants/{slug}/complete", CompleteTenant);
        endpoints.MapPost("/v1/tenants/{slug}/retry", RetryTenant);
        endpoints.MapPost("/v1/tenants/{slug}/invitations", CreateInvitation);
        endpoints.MapGet("/v1/tenants/{slug}/invitations", ListInvitations);

        endpoints.MapGet("/v1/invitations/{token}", GetInvitationView);
        endpoints.MapPost("/v1/invitations/{token}/accept", AcceptInvitation);
        endpoints.MapPost("/v1/invitations/{token}/decline", DeclineInvitation);
        // TKT-352a / ADR-041 D13: the OPAQUE start-registration relay (thin,
        // token-authorized, never consumes the token; rides the invite-entry
        // prefix's CSRF double-submit and ADMIN_ACCEPT_* partitions).
        endpoints.MapPost("/v1/invitations/{token}/enroll/start", EnrollStart);
        // TKT-316g: the first-admin payment step (money gate). Session-bound
        // tenant-origin surface — same RequireMatchingTenant compare, same
        // CSRF double-submit, same rate-limit partition, same generic-404
        // denial posture as the sibling journey endpoints (never stronger
        // than /accept).
        endpoints.MapPost("/v1/tenants/{slug}/payment/setup-intent", CreatePaymentSetupIntent);
        endpoints.MapPost("/v1/tenants/{slug}/payment/save-method", SavePaymentMethod);
        return endpoints;
    }

    // -- context / envelope helpers (frozen controller ports) -----------------

    private static ForwardContext Context(HttpContext context, string? idempotencyKey)
    {
        // context(): requestIdHeader?.trim() || randomUUID() (frozen controller).
        var requestId = context.Request.Headers["x-request-id"].ToString().Trim();
        if (string.IsNullOrEmpty(requestId))
        {
            requestId = Guid.NewGuid().ToString();
        }
        var authorization = context.Request.Headers.Authorization.ToString();
        var caller = CallerContexts.ExtractBearerToken(
            string.IsNullOrEmpty(authorization) ? null : authorization);
        // TKT-352a / ADR-041 D3: mint the session-bound tenant assertion at
        // the journey-forwarding seam — only when this request is a
        // session-bound tenant-origin call (journey-RPC forward by
        // construction: every caller of this helper forwards one). Anonymous
        // calls and operator-origin legs mint nothing.
        var options = context.RequestServices?.GetService<AdminEdgeOptions>();
        var origin = options is null
            ? null
            : AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
        var assertion = TenantSessionMint.MaybeMintAssertion(SessionOf(context), origin);
        return new ForwardContext(
            requestId,
            caller,
            idempotencyKey,
            TenantJourneyService.ForwardDeadlineMs,
            assertion);
    }

    private static string? Header(HttpContext context, string name)
    {
        var value = context.Request.Headers[name].ToString();
        return string.IsNullOrEmpty(value) ? null : value;
    }

    private static IResult Fail(ValidationFailure failure, string requestId, int statusCode) =>
        Results.Json(
            new ErrorEnvelope(failure.Code, failure.Message, requestId),
            statusCode: statusCode);

    private static async Task<IResult> Forward<T>(
        HttpContext context,
        Task<T> forward,
        int successStatus,
        string action,
        string detail,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        try
        {
            var result = await forward;
            Audit(context, edgeOptions, audit, action, detail);
            return Results.Json(result, statusCode: successStatus);
        }
        catch (JourneyHttpException ex)
        {
            if (ex.RawBody is not null)
            {
                return new RawBodyResult(ex.StatusCode, ex.RawBody, ex.RawContentType ?? TenantJourneyService.Generic404ContentType);
            }
            return Results.Json(ex.Envelope, statusCode: ex.StatusCode);
        }
    }

    /// <summary>The ONE generic 404-style denial, byte-identical to the MapError remap.</summary>
    private static IResult Generic404() =>
        new RawBodyResult(StatusCodes.Status404NotFound, TenantJourneyService.Generic404Body, TenantJourneyService.Generic404ContentType);

    /// <summary>
    /// D6(f) per-identity audit write: BOTH origin and identity class.
    /// Operator origin → operator-allowlist identity; tenant origin →
    /// founder tenant-scope identity. Fire-and-forget (the sink never
    /// throws into the act's outcome).
    /// </summary>
    private static void Audit(
        HttpContext context,
        AdminEdgeOptions edgeOptions,
        IAdminJourneyAuditSink audit,
        string action,
        string detail)
    {
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        if (origin is null)
        {
            return;
        }
        var session = SessionOf(context);
        if (session is null)
        {
            return;
        }
        var identityClass = origin.Value == AdminSurfaceOrigin.Operator
            ? AdminJourneyAuditIdentity.Operator
            : AdminJourneyAuditIdentity.Founder;
        audit.Record(new AdminJourneyAuditRecord(
            DateTimeOffset.UtcNow,
            origin.Value,
            identityClass,
            session.Identity,
            action,
            detail));
    }

    private static AdminSessionEntry? SessionOf(HttpContext context) =>
        context.Items.TryGetValue(AdminEdgeEndpoints.AdminSessionItemKey, out var raw)
        && raw is AdminSessionEntry session
            ? session
            : null;

    /// <summary>
    /// Reads the JSON body WITHOUT the framework's content-type check
    /// (ReadFromJsonAsync throws InvalidOperationException on a missing
    /// content type — the accept entry point's no-body shape violation
    /// must be the ruled 400 invalid_request, not a 500). A missing,
    /// empty, or malformed body is null → the handler's shape denial.
    /// </summary>
    private static async Task<JsonElement?> ReadBodyAsync(HttpContext context)
    {
        try
        {
            using var doc = await JsonDocument.ParseAsync(context.Request.Body);
            return doc.RootElement.Clone();
        }
        catch (JsonException)
        {
            return null;
        }
    }

    // -- slug availability (public: fail-fast UX per ADR-011, no auth) --------

    private static async Task<IResult> GetSlugAvailability(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, idempotencyKey: null);
        var failure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (failure is not null)
        {
            return Fail(failure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        return await Forward(
            context,
            journey.GetSlugAvailabilityAsync(slug, ctx),
            StatusCodes.Status200OK,
            "SlugAvailable",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    // -- wizard session (create / read / update) ------------------------------

    private static async Task<IResult> CreateTenant(
        HttpContext context,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));
        var body = await ReadBodyAsync(context);
        if (body is null)
        {
            return Fail(
                new ValidationFailure("validation_failed", "request body must be an object"),
                ctx.RequestId,
                StatusCodes.Status400BadRequest);
        }
        var failure = TenantJourneyValidators.ValidateCreateTenant(body.Value, out var request);
        if (failure is not null || request is null)
        {
            return Fail(failure ?? new ValidationFailure("validation_failed", "request body must be an object"), ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        return await Forward(
            context,
            journey.CreateTenantAsync(request, ctx),
            StatusCodes.Status201Created,
            "CreateTenant",
            $"slug={request.Slug}",
            audit,
            edgeOptions);
    }

    private static async Task<IResult> GetTenant(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, idempotencyKey: null);
        var failure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (failure is not null)
        {
            return Fail(failure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!AdminTenantScope.RequireMatchingTenant(context, slug))
        {
            return Generic404();
        }
        return await Forward(
            context,
            journey.GetTenantAsync(slug, ctx),
            StatusCodes.Status200OK,
            "GetTenant",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    private static async Task<IResult> PatchTenant(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));
        var slugFailure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (slugFailure is not null)
        {
            return Fail(slugFailure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!AdminTenantScope.RequireMatchingTenant(context, slug))
        {
            return Generic404();
        }
        var body = await ReadBodyAsync(context);
        if (body is null)
        {
            return Fail(
                new ValidationFailure("validation_failed", "request body must be an object"),
                ctx.RequestId,
                StatusCodes.Status422UnprocessableEntity);
        }
        var failure = TenantJourneyValidators.ValidatePatchTenant(body.Value, out var request);
        if (failure is not null || request is null)
        {
            var f = failure ?? new ValidationFailure("validation_failed", "request body must be an object");
            var status = f.Code == "slug_locked"
                ? StatusCodes.Status409Conflict
                : StatusCodes.Status422UnprocessableEntity;
            return Fail(f, ctx.RequestId, status);
        }
        // TKT-316h (ADR-012a D8/D-9): a plan-carrying confirm writes the
        // literal TenantPlanConfirmed action on the success path — the
        // ops-side counterpart carries the literal string, never a Go
        // constant, and stays fire-and-forget; the class-named failure
        // row (TenantPlanConfirmedFailed) is written core-side, before
        // any response, where the D8 refusal class exists. Mask-only
        // detail: slug + opaque plan_key — never a Subscription id.
        var isPlanConfirm = request.Plan is { Length: > 0 };
        return await Forward(
            context,
            journey.PatchTenantAsync(slug, request, ctx),
            StatusCodes.Status200OK,
            isPlanConfirm ? "TenantPlanConfirmed" : "PatchTenant",
            isPlanConfirm ? $"slug={slug},plan_key={request.Plan}" : $"slug={slug}",
            audit,
            edgeOptions);
    }

    /// <summary>
    /// TKT-316g — the accepted (tenant-origin role=b2.org_admin, stage in
    /// {wizard_in_progress, provisioning}) window, read at the ops edge.
    /// The role half reads the session-bound tenant session's Role claim
    /// (the only tenant-origin callers that pass are org_admin sessions);
    /// the stage half reads the tenant record's status through core (the
    /// same GetTenant hop every journey GET uses; fail-closed on any
    /// error — a read failure or an out-of-window stage yields the ONE
    /// generic 404-style denial, byte-identical to unknown-slug, never
    /// stronger than /accept). The operator origin passes straight to the
    /// forward (cross-tenant by job function, same posture as
    /// RequireMatchingTenant and the sibling journey endpoints).
    /// </summary>
    private static async Task<IResult?> RequirePaymentStageWindowAsync(
        HttpContext context,
        string slug,
        ForwardContext ctx,
        TenantJourneyService journey)
    {
        var options = context.RequestServices?.GetService<AdminEdgeOptions>();
        var origin = options is null
            ? null
            : AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
        if (origin is null)
        {
            // Unknown host — indistinguishable denial, fail closed.
            return Generic404();
        }
        if (origin.Value == AdminSurfaceOrigin.Operator)
        {
            return null;
        }

        var session = SessionOf(context);
        if (session is null)
        {
            return Generic404();
        }
        if (!string.Equals(session.Role, "b2.org_admin", StringComparison.Ordinal))
        {
            // Out-of-scope role class (e.g. b2.org_member) — never admitted.
            return Generic404();
        }

        TenantDetail tenant;
        try
        {
            tenant = await journey.GetTenantAsync(slug, ctx);
        }
        catch (Exception)
        {
            // Unreadable record — fail closed to the one generic denial.
            return Generic404();
        }
        if (tenant.Status is not ("wizard_in_progress" or "provisioning"))
        {
            return Generic404();
        }
        return null;
    }

    private static async Task<IResult> CreatePaymentSetupIntent(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));
        var slugFailure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (slugFailure is not null)
        {
            return Fail(slugFailure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!AdminTenantScope.RequireMatchingTenant(context, slug))
        {
            return Generic404();
        }
        var stageDenial = await RequirePaymentStageWindowAsync(context, slug, ctx, journey);
        if (stageDenial is not null)
        {
            return stageDenial;
        }
        // Idempotency key rides Context verbatim — forwarded, never inspected, never logged.
        return await Forward(
            context,
            journey.CreatePaymentSetupIntentAsync(slug, ctx),
            StatusCodes.Status200OK,
            "CreatePaymentSetupIntent",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    private static async Task<IResult> SavePaymentMethod(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));
        var slugFailure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (slugFailure is not null)
        {
            return Fail(slugFailure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!AdminTenantScope.RequireMatchingTenant(context, slug))
        {
            return Generic404();
        }
        var stageDenial = await RequirePaymentStageWindowAsync(context, slug, ctx, journey);
        if (stageDenial is not null)
        {
            return stageDenial;
        }
        var body = await ReadBodyAsync(context);
        if (body is null)
        {
            return Fail(
                new ValidationFailure("validation_failed", "request body must be an object"),
                ctx.RequestId,
                StatusCodes.Status422UnprocessableEntity);
        }
        var failure = TenantJourneyValidators.ValidateSavePaymentMethod(body.Value, out var paymentMethodId);
        if (failure is not null || paymentMethodId is null)
        {
            return Fail(
                failure ?? new ValidationFailure("validation_failed", "request body must be an object"),
                ctx.RequestId,
                StatusCodes.Status422UnprocessableEntity);
        }
        // The pm id is the one secret-adjacent inbound field: never echoed,
        // never logged, never audited — audit detail carries slug only.
        return await Forward(
            context,
            journey.SavePaymentMethodAsync(slug, new SavePaymentMethodPayload(paymentMethodId), ctx),
            StatusCodes.Status200OK,
            "SavePaymentMethod",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    // -- provisioning status / completion / retry -----------------------------

    private static async Task<IResult> GetTenantStatus(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, idempotencyKey: null);
        var failure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (failure is not null)
        {
            return Fail(failure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!AdminTenantScope.RequireMatchingTenant(context, slug))
        {
            return Generic404();
        }
        return await Forward(
            context,
            journey.GetTenantStatusAsync(slug, ctx),
            StatusCodes.Status200OK,
            "GetStatus",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    private static async Task<IResult> CompleteTenant(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));
        var failure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (failure is not null)
        {
            return Fail(failure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        return await Forward(
            context,
            journey.CompleteTenantAsync(slug, ctx),
            StatusCodes.Status202Accepted,
            "Complete",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    private static async Task<IResult> RetryTenant(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));
        var failure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (failure is not null)
        {
            return Fail(failure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        return await Forward(
            context,
            journey.RetryTenantAsync(slug, ctx),
            StatusCodes.Status202Accepted,
            "Retry",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    // -- team invites (issue + list; accept is the D5 surface below) ----------

    private static async Task<IResult> CreateInvitation(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));
        var slugFailure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (slugFailure is not null)
        {
            return Fail(slugFailure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!AdminTenantScope.RequireMatchingTenant(context, slug))
        {
            return Generic404();
        }
        var body = await ReadBodyAsync(context);
        if (body is null)
        {
            return Fail(
                new ValidationFailure("validation_failed", "request body must be an object"),
                ctx.RequestId,
                StatusCodes.Status422UnprocessableEntity);
        }
        var failure = TenantJourneyValidators.ValidateCreateInvitation(body.Value, out var request);
        if (failure is not null || request is null)
        {
            var f = failure ?? new ValidationFailure("validation_failed", "request body must be an object");
            var status = f.Code == "invalid_role"
                ? StatusCodes.Status400BadRequest
                : StatusCodes.Status422UnprocessableEntity;
            return Fail(f, ctx.RequestId, status);
        }
        return await Forward(
            context,
            journey.CreateInvitationAsync(slug, request, ctx),
            StatusCodes.Status201Created,
            "CreateInvitation",
            $"slug={slug} role={request.Role}",
            audit,
            edgeOptions);
    }

    private static async Task<IResult> ListInvitations(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        var ctx = Context(context, idempotencyKey: null);
        var failure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (failure is not null)
        {
            return Fail(failure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!AdminTenantScope.RequireMatchingTenant(context, slug))
        {
            return Generic404();
        }
        return await Forward(
            context,
            journey.ListInvitationsAsync(slug, ctx),
            StatusCodes.Status200OK,
            "ListInvitations",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    // -- admin-surface accept endpoints (D5; TKT-277b ruling R1-R5) -----------
    //
    // UNAUTHENTICATED and TOKEN-AUTHORIZED (R1): the invite token IS the
    // capability. Per-audience (D5): b2.org_admin / b2.org_member / B1
    // first-admin accept HERE; c.provider accepts on the gateway (unchanged).
    // Every capability rejection routes through AdminAcceptDenials (R2 — the
    // ONE generic responder, no reason parameter). The tenant-scoped session
    // is CREATED at accept on the tenant origin (D8 invariants 1-4; see
    // AdminInviteAcceptService).

    /// <summary>
    /// Decodes an opaque record forgivingly: the @serenity-kit/opaque WASM
    /// client emits base64url (URL-safe alphabet, padding optional), while
    /// <see cref="Convert.FromBase64String(string)"/> accepts only the
    /// standard alphabet with padding. Normalizes -_ to +/ and pads to a
    /// multiple of 4; empty/invalid still maps to null (the generic
    /// invalid_request denial at the call site).
    /// </summary>
    public static byte[]? DecodeOpaqueRecord(string? recordBase64)
    {
        if (string.IsNullOrWhiteSpace(recordBase64))
        {
            return null;
        }
        var normalized = recordBase64.Trim().Replace('-', '+').Replace('_', '/');
        switch (normalized.Length % 4)
        {
            case 2:
                normalized += "==";
                break;
            case 3:
                normalized += "=";
                break;
            case 1:
                return null;
        }
        try
        {
            return Convert.FromBase64String(normalized);
        }
        catch (FormatException)
        {
            return null;
        }
    }

    private static async Task<IResult> GetInvitationView(
        HttpContext context,
        string token,
        AdminInviteAcceptService accept,
        AdminAcceptDenials denials,
        AdminEdgeOptions edgeOptions)
    {
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Tenant)
        {
            // The accept entry point lives on the tenant origin only (D8).
            return Results.StatusCode(StatusCodes.Status404NotFound);
        }
        if (!accept.TryView(token, out var record))
        {
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }
        return Results.Json(new
        {
            role = record.Role,
            status = "pending",
            expires_at = record.ExpiresAt.ToString("yyyy-MM-ddTHH:mm:ss.fff'Z'"),
        });
    }

    private static async Task<IResult> AcceptInvitation(
        HttpContext context,
        string token,
        AdminInviteAcceptService accept,
        TenantJourneyService journey,
        AdminAcceptDenials denials,
        AdminSessionStore sessions,
        AdminEdgeOptions edgeOptions,
        IAdminJourneyAuditSink audit,
        ILoggerFactory loggerFactory)
    {
        var logger = loggerFactory.CreateLogger("AdminJourney.Accept");
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Tenant)
        {
            // No accept entry point on the operator origin (D8): routing 404.
            return Results.StatusCode(StatusCodes.Status404NotFound);
        }

        var body = await ReadBodyAsync(context);
        string? email = null;
        string? recordBase64 = null;
        if (body is { ValueKind: JsonValueKind.Object } doc)
        {
            if (doc.TryGetProperty("email", out var emailElement)
                && emailElement.ValueKind == JsonValueKind.String)
            {
                email = emailElement.GetString();
            }
            if (doc.TryGetProperty("record", out var recordElement)
                && recordElement.ValueKind == JsonValueKind.String)
            {
                recordBase64 = recordElement.GetString();
            }
        }
        // TKT-277k: the accept POST carries { email, record } — both
        // fields, record base64. A submission missing either is never
        // forwarded (public-shape violation, R2's shape class).
        var opaqueRecord = DecodeOpaqueRecord(recordBase64);
        if (string.IsNullOrWhiteSpace(email) || opaqueRecord is null || opaqueRecord.Length == 0)
        {
            await denials.DenyInvalidRequestAsync(context, origin.Value, token);
            return Results.Empty;
        }

        // Capability peek WITHOUT consuming: unknown/expired/consumed
        // tokens deny here without a Core hop (same generic 404).
        if (!accept.TryView(token, out _))
        {
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }

        // TKT-277k forward BEFORE the Ops consume: a Core denial (envelope
        // or email mismatch) must not burn the single-use Ops token.
        // Every forward failure collapses to the ONE generic denial — no
        // envelope internals echoed, the token and record never logged.
        // TKT-330: the forward result carries the tenant slug the frontend
        // consumes (tenant_slug); it is captured, not re-derived.
        AcceptInvitationResponse accepted;
        try
        {
            accepted = await journey.AcceptInvitationAsync(
                new AcceptInvitationPayload(token, email.Trim().ToLowerInvariant(), opaqueRecord),
                Context(context, Header(context, "idempotency-key")));
        }
        catch (JourneyHttpException)
        {
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }

        // D8 order is load-bearing: consume the token FIRST (invariant 1),
        // then create the session (invariant 4 — no window where both
        // authorize). The session id is server-minted (invariant 2 — no
        // client-supplied identifier is read anywhere in this handler) and
        // bound to the tenant the accept materializes (invariant 3).
        if (!accept.TryAccept(token, email, out var record))
        {
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }

        var founderIdentity = AdminInviteAcceptService.FounderIdentityFor(record);
        var session = sessions.Create(AdminSurfaceOrigin.Tenant, founderIdentity, record.TenantId, accepted.TenantSlug, record.Role, record.Email);
        AdminSessionCookies.Append(context, edgeOptions, AdminSurfaceOrigin.Tenant, session);

        audit.Record(new AdminJourneyAuditRecord(
            DateTimeOffset.UtcNow,
            AdminSurfaceOrigin.Tenant,
            AdminJourneyAuditIdentity.Founder,
            founderIdentity,
            "InviteAccept",
            $"role={record.Role}"));

        logger.LogInformation(
            "Invite accepted: tenant={TenantId} role={Role} origin={Origin}",
            record.TenantId, record.Role, origin.Value);
        return Results.Json(new
        {
            status = "accepted",
            role = record.Role,
            tenant_id = record.TenantId,
            tenant_slug = accepted.TenantSlug,
        });
    }

    /// <summary>
    /// TKT-352a / ADR-041 D13.1 — POST /v1/invitations/{token}/enroll/start:
    /// the accept ceremony's first network leg, relayed ops → Signal
    /// (OpaqueAuthService.StartRegistration). Capability posture mirrors the
    /// accept route: tenant origin only; the invite token IS the capability
    /// (TryView semantics — unknown/expired/consumed → the ONE generic
    /// 404-style denial, never a relay call, never a consume); the relay
    /// NEVER consumes the token; wire parity with the gateway edge (TKT-352d):
    /// the body is the JSON envelope {"sub","registration_request"} — the
    /// envelope is decoded at the edge (base64url-tolerant, strict alphabet,
    /// ≤ 16 KiB decoded frame) and the OPAQUE frame bytes are never parsed;
    /// sub is the invite's bound, normalized email — never caller-supplied;
    /// response is 200 application/json {"registration_response":
    /// &lt;base64url-no-pad&gt;}; a backend failure renders the uniform 503
    /// {"code":"upstream_unavailable",
    /// "message":"TenantJourney backend unreachable","request_id":&lt;id&gt;}
    /// envelope (the JourneyHttpException literal), no consume, one
    /// anonymous_invitee denial-audit row. Rides the /v1/invitations/ prefix:
    /// same CSRF double-submit and per-IP/per-token/per-origin ADMIN_ACCEPT_*
    /// partitions as the accept gate (by decision, not by scope creep).
    /// </summary>
    private static async Task<IResult> EnrollStart(
        HttpContext context,
        string token,
        AdminInviteAcceptService accept,
        IOpaqueRegistrationRelay relay,
        AdminAcceptDenials denials,
        IAdminAcceptDenialSink denialSink,
        AdminEdgeOptions edgeOptions,
        ILoggerFactory loggerFactory)
    {
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        if (origin is null)
        {
            // Unknown/unclassified origin: the fail-closed default — the
            // same 401 shape the auth middleware renders (TKT-352a AC3).
            return new RawBodyResult(
                StatusCodes.Status401Unauthorized,
                "{\"error\":\"unauthenticated\"}",
                "application/json");
        }
        if (origin.Value != AdminSurfaceOrigin.Tenant)
        {
            // The relay lives on the tenant origin only (D8/D13). Unknown
            // hosts are handled above; this is the routing 404 for the
            // operator origin (accept precedent).
            return Results.StatusCode(StatusCodes.Status404NotFound);
        }

        var logger = loggerFactory.CreateLogger("AdminJourney.EnrollRelay");
        var requestId = context.Request.Headers["x-request-id"].ToString().Trim();
        if (string.IsNullOrEmpty(requestId))
        {
            requestId = Guid.NewGuid().ToString();
        }

        // Shape check: non-empty envelope, ≤ 64 KiB. Empty/oversize is the
        // public-shape denial (400 invalid_request — the gate's shape
        // class, no oracle). The JSON envelope is decoded below, BEFORE
        // TryView (TKT-352d); the decoded OPAQUE frame bytes are never
        // parsed.
        var bodyBytes = await ReadCappedAsync(context, OpaqueRelayContract.MaxOpaqueFrameBytes + 1);
        if (bodyBytes.Length == 0 || bodyBytes.Length > OpaqueRelayContract.MaxOpaqueFrameBytes)
        {
            await denials.DenyInvalidRequestAsync(context, origin.Value, token);
            return Results.Empty;
        }

        // TKT-352d — gateway-parity edge decode: parse the JSON envelope
        // ({"sub","registration_request"}); client sub is required for shape
        // parity (UTF-8 byteLength 1..256) but NEVER forwarded — the relay
        // always receives the invite-bound record.Email. Any failure → the
        // same generic 400 invalid_request + anonymous_invitee row.
        if (!TryParseEnrollEnvelope(bodyBytes, out var frame))
        {
            await denials.DenyInvalidRequestAsync(context, origin.Value, token);
            return Results.Empty;
        }

        // Token-authorized, NO consume (the accept leg consumes the token;
        // the relay must not — after relay, ACCEPT still succeeds).
        if (!accept.TryView(token, out var record))
        {
            RecordRelayDenial(denialSink, token, AdminAcceptDenial.ReasonClassInviteNotFound);
            return new RawBodyResult(
                StatusCodes.Status404NotFound,
                TenantJourneyService.Generic404Body,
                TenantJourneyService.Generic404ContentType);
        }

        byte[] responseBytes;
        try
        {
            responseBytes = await relay.StartRegistrationAsync(record.Email, frame, context.RequestAborted);
        }
        catch (Exception err)
        {
            // Backend failure: one anonymous_invitee denial row, the
            // uniform 503 envelope, no consume, no envelope internals, no
            // token value logged.
            logger.LogWarning(
                "Enroll relay failed: request_id={RequestId} exception={ExceptionType}",
                requestId,
                err.GetType().Name);
            RecordRelayDenial(denialSink, token, "upstream_unavailable");
            return Results.Json(
                new ErrorEnvelope("upstream_unavailable", "TenantJourney backend unreachable", requestId),
                statusCode: StatusCodes.Status503ServiceUnavailable);
        }

        logger.LogInformation(
            "Enroll relay completed: request_id={RequestId} bytes_out={BytesOut}",
            requestId,
            responseBytes.Length);
        return new RawBodyResult(
            StatusCodes.Status200OK,
            "{\"registration_response\":\"" + Base64UrlEncodeNoPad(responseBytes) + "\"}",
            "application/json");
    }

    /// <summary>
    /// TKT-352d — gateway-parity JSON envelope decode for the enroll relay.
    /// System.Text.Json semantics (duplicate keys last-wins); the body must be
    /// a JSON object; <c>role</c> present regardless of value (including
    /// <c>role: null</c>) is rejected; <c>sub</c> is required for shape parity
    /// (UTF-8 byteLength 1..256 — never forwarded); <c>registration_request</c>
    /// is required and must be a base64url (tolerant) string that decodes to
    /// 1..16384 bytes. The decode is gated by a strict alphabet+padding regex
    /// (case-sensitive) AFTER normalizing <c>-</c>→<c>+</c>, <c>_</c>→<c>/</c>
    /// and padding to a multiple of 4 — a bare FromBase64String is
    /// non-conformant.
    /// </summary>
    private static bool TryParseEnrollEnvelope(byte[] bodyBytes, out byte[] frame)
    {
        frame = Array.Empty<byte>();
        JsonDocument document;
        try
        {
            document = JsonDocument.Parse(bodyBytes);
        }
        catch (JsonException)
        {
            return false;
        }

        using (document)
        {
            var root = document.RootElement;
            if (root.ValueKind != JsonValueKind.Object)
            {
                return false;
            }
            if (root.TryGetProperty("role", out _))
            {
                return false;
            }
            if (!root.TryGetProperty("sub", out var subElement)
                || subElement.ValueKind != JsonValueKind.String)
            {
                return false;
            }
            var subBytes = System.Text.Encoding.UTF8.GetByteCount(subElement.GetString()!);
            if (subBytes < 1 || subBytes > 256)
            {
                return false;
            }
            if (!root.TryGetProperty("registration_request", out var requestElement)
                || requestElement.ValueKind != JsonValueKind.String)
            {
                return false;
            }
            var decoded = DecodeBase64UrlField(requestElement.GetString()!, MaxDecodedFrameBytes);
            if (decoded is null)
            {
                return false;
            }
            frame = decoded;
            return true;
        }
    }

    /// <summary>Upper bound for the decoded OPAQUE registration_request (16 KiB, gateway MAX_FIELD_BYTES parity).</summary>
    private const int MaxDecodedFrameBytes = 16 * 1024;

    private static readonly Regex Base64UrlFieldRegex = new(
        "^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$",
        RegexOptions.CultureInvariant);

    /// <summary>
    /// Gateway-identical base64url decode: <c>-</c>→<c>+</c>, <c>_</c>→<c>/</c>,
    /// pad with <c>==</c>/<c>=</c> to a multiple of 4, strict alphabet+padding
    /// regex (case-sensitive), then decode; decoded length 1..maxBytes.
    /// </summary>
    private static byte[]? DecodeBase64UrlField(string value, int maxBytes)
    {
        var normalized = value.Replace('-', '+').Replace('_', '/');
        var padding = (4 - normalized.Length % 4) % 4;
        if (padding > 0)
        {
            normalized += new string('=', padding);
        }
        if (!Base64UrlFieldRegex.IsMatch(normalized))
        {
            return null;
        }
        byte[] decoded;
        try
        {
            decoded = Convert.FromBase64String(normalized);
        }
        catch (FormatException)
        {
            return null;
        }
        return decoded.Length is < 1 || decoded.Length > maxBytes ? null : decoded;
    }

    /// <summary>Base64url (no padding) encode — gateway parity (Node .toString('base64url')).</summary>
    private static string Base64UrlEncodeNoPad(byte[] bytes) =>
        Convert.ToBase64String(bytes).Replace('+', '-').Replace('/', '_').TrimEnd('=');

    private static void RecordRelayDenial(IAdminAcceptDenialSink sink, string token, string reasonClass) =>
        sink.Record(new AdminAcceptDenialEvent(
            DateTimeOffset.UtcNow,
            AdminSurfaceOrigin.Tenant,
            AdminAcceptDenial.IdentityClassAnonymousInvitee,
            reasonClass,
            AdminAcceptDenial.RateLimitOutcomeAllowed,
            AdminAcceptDenial.HashToken(token)));

    /// <summary>Reads the request body with a hard cap (limit); caller checks the cap. Never buffers unboundedly.</summary>
    private static async Task<byte[]> ReadCappedAsync(HttpContext context, int limit)
    {
        using var buffer = new MemoryStream();
        var chunk = new byte[8192];
        while (buffer.Length < limit)
        {
            var toRead = (int)Math.Min(chunk.Length, limit - buffer.Length);
            var read = await context.Request.Body.ReadAsync(chunk.AsMemory(0, toRead), context.RequestAborted);
            if (read == 0)
            {
                break;
            }
            await buffer.WriteAsync(chunk.AsMemory(0, read));
        }
        return buffer.ToArray();
    }

    private static async Task<IResult> DeclineInvitation(
        HttpContext context,
        string token,
        AdminInviteAcceptService accept,
        AdminAcceptDenials denials,
        AdminEdgeOptions edgeOptions)
    {
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Tenant)
        {
            return Results.StatusCode(StatusCodes.Status404NotFound);
        }

        var body = await ReadBodyAsync(context);
        var email = body is { ValueKind: JsonValueKind.Object } doc
            && doc.TryGetProperty("email", out var emailElement)
            && emailElement.ValueKind == JsonValueKind.String
            ? emailElement.GetString()
            : null;
        if (string.IsNullOrWhiteSpace(email))
        {
            await denials.DenyInvalidRequestAsync(context, origin.Value, token);
            return Results.Empty;
        }

        if (!accept.TryDecline(token, email, out _))
        {
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }
        return Results.Json(new { status = "declined" });
    }
}
