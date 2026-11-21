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
        // TKT-316o: the wizard-render refresh seam — EVERY authentic
        // wizard page render refreshes the passport TTL (M-Refresh-Binding
        // ruling 2026-11-18) and advances the furthest-step marker
        // (forward-only). Session-bound tenant-origin route (allowlisted
        // in AdminEdgeEndpoints.IsTenantAdminRouteFor); never public.
        // The tenant is resolved from the SESSION binding (no path slug) —
        // byte-compatible with the frontend lane's landed refresh hook
        // (ee865a7b, PASSPORT_REFRESH_PATH = '/v1/passport/refresh').
        endpoints.MapPost("/v1/passport/refresh", RefreshPassport);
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
        // TKT-316g / ADR-027b D15/D16 Deferred row 7: the PRE-confirm
        // Customer-details seam. Same gate/posture as save-method, called
        // by the page before confirmSetup consumes the single-use token.
        endpoints.MapPost("/v1/tenants/{slug}/payment/customer-details", UpdateCustomerDetails);
        return endpoints;
    }

    // -- context / envelope helpers (frozen controller ports) -----------------

    private static ForwardContext Context(HttpContext context, string? idempotencyKey, int deadlineMs = TenantJourneyService.ForwardDeadlineMs)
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
            deadlineMs,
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
    ///
    /// TKT-316z / ADR-027a D5 — the founder (bootstrap-bearer) rides
    /// <c>Items[BootstrapSessionItemKey]</c>: a sessionless request
    /// admitted at the D3 seam emits exactly one handler row carrying
    /// <c>founder</c> identity class, the SHA-256 bearer digest (never
    /// the raw bearer, never a role), and the same binding/authorizer/
    /// verdict trio as the gate row. The session-bound path is unchanged
    /// at every byte (no <c>authorizer</c> field, ever).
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
            // TKT-316z — the founder rides the bootstrap carrier: one
            // handler row per admitted request, never a double-write of
            // the gate row (the gate row lands pre-forward at the D3
            // seam; this handler row lands post-forward). Requests with
            // neither a session nor an admit carrier are not attributed
            // (the null-session early return stays).
            var founder = AdminTenantScope.FounderOf(context);
            if (founder is null)
            {
                return;
            }
            audit.Record(new AdminJourneyAuditRecord(
                DateTimeOffset.UtcNow,
                origin.Value,
                AdminJourneyAuditIdentity.Founder,
                founder.BearerDigest,
                action,
                $"{detail},binding={founder.Binding},authorizer=bearer,verdict=admit"));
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
        // TKT-316z — the SaaS-lane admit pins (F-DISPATCH-2, admit-time
        // bound, lane-scoped to the tenant-origin bootstrap-bearer leg):
        // a missing/invalid class, or a present-invalid plan, refuses
        // byte-identically 404 — never a discriminating refusal, never
        // reached by the operator leg or shared path (D14).
        var tenantBootstrapLeg = false;
        var pinOptions = context.RequestServices?.GetService<AdminEdgeOptions>();
        if (pinOptions is not null
            && AdminSurfaceOrigins.ForHost(context.Request.Host.Host, pinOptions) == AdminSurfaceOrigin.Tenant
            && AdminEdgeHttp.HasBootstrapBearer(context))
        {
            tenantBootstrapLeg = true;
        }
        if (tenantBootstrapLeg
            && TenantJourneyValidators.ValidateSaaSLaneCreatePins(body.Value) is not null)
        {
            return Generic404();
        }
        // TKT-316z / ADR-027a D1 row 1 + D3 — the orphan-authorized
        // route: the founder leg admits an unbound credential here and
        // nowhere else (byte-identical 404 on deny); the operator leg
        // passes through unchanged.
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, request.Slug, "CreateTenant"))
        {
            return Generic404();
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
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "GetTenant"))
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
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "PatchTenant"))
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
        // TKT-316g: admit the two payment-owing stages of the accepted
        // two-phase lifecycle (ADR-011a D11 / ADR-049 / ADR-027b). On
        // invite accept the tenant is waiting_for_payment, where the
        // first-admin card is added for the unactivated shell. The
        // 2026-11-15 `active` venue-trial bypass was a working-tree
        // affordance for the older lifecycle, superseded by the
        // accepted fold; terminal/out-of-window stages still fail
        // closed to the one generic denial.
        if (tenant.Status is not ("wizard_in_progress" or "provisioning" or "pending_accept" or "waiting_for_payment"))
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
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "CreatePaymentSetupIntent"))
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
        var ctx = Context(context, Header(context, "idempotency-key"), TenantJourneyService.SavePaymentMethodDeadlineMs);
        var slugFailure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (slugFailure is not null)
        {
            return Fail(slugFailure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "SavePaymentMethod"))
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

    private static async Task<IResult> UpdateCustomerDetails(
        HttpContext context,
        string slug,
        TenantJourneyService journey,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions)
    {
        // Same Stripe-calling posture as save-method: both make outbound
        // Stripe trips, so both get the extended forward deadline.
        var ctx = Context(context, Header(context, "idempotency-key"), TenantJourneyService.SavePaymentMethodDeadlineMs);
        var slugFailure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (slugFailure is not null)
        {
            return Fail(slugFailure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "UpdateCustomerDetails"))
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
        var failure = TenantJourneyValidators.ValidateUpdateCustomerDetails(body.Value, out var confirmationTokenId);
        if (failure is not null || confirmationTokenId is null)
        {
            return Fail(
                failure ?? new ValidationFailure("validation_failed", "request body must be an object"),
                ctx.RequestId,
                StatusCodes.Status422UnprocessableEntity);
        }
        // The token ref is OPAQUE (ctoken_…, not PII) but is still never
        // echoed, logged or audited — audit detail carries slug only.
        return await Forward(
            context,
            journey.UpdateCustomerDetailsAsync(slug, new UpdateCustomerDetailsPayload(confirmationTokenId), ctx),
            StatusCodes.Status200OK,
            "UpdateCustomerDetails",
            $"slug={slug}",
            audit,
            edgeOptions);
    }

    // -- provisioning status / completion / retry -----------------------------

    /// <summary>
    /// TKT-316o: the wizard-render refresh seam (M-Refresh-Binding ruling
    /// 2026-11-18, verbatim: EVERY authentic wizard page render refreshes
    /// the passport TTL — sliding). Tenant-origin, session-bound: the
    /// tenant is resolved from the SESSION'S OWN binding (no path slug,
    /// no caller-supplied tenant) — the seam is byte-compatible with the
    /// frontend lane's landed refresh hook (ee865a7b). The session must
    /// carry a passport binding. Refreshes expires_at by the mint-time
    /// lifetime and, when <c>step</c> is present and inside the closed
    /// walk vocabulary, advances the furthest-step marker (forward-only).
    /// Fail-closed: an expired/invalidated passport is a 404 with the ONE
    /// generic body — the page family fails closed and never learns why.
    /// The refresh write is a single parameterized UPDATE (no
    /// read-then-write); the furthest-step write rides the same
    /// transaction; failure posture is a loud 503 — never a silent 200.
    /// </summary>
    private static async Task<IResult> RefreshPassport(
        HttpContext context,
        AdminEdgeOptions edgeOptions,
        IPassportBacking passports)
    {
        var ctx = Context(context, Header(context, "idempotency-key"));

        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Tenant)
        {
            // The refresh seam serves the tenant-origin walk only.
            return Generic404();
        }
        var session = SessionOf(context);
        if (session is null || string.IsNullOrEmpty(session.PassportID)
            || !Guid.TryParse(session.PassportID, out var passportId))
        {
            return Generic404();
        }
        var slug = session.TenantSlug;
        if (string.IsNullOrEmpty(slug))
        {
            return Generic404();
        }

        var body = await ReadBodyAsync(context);
        string? step = null;
        if (body is { ValueKind: JsonValueKind.Object } doc
            && doc.TryGetProperty("step", out var stepElement)
            && stepElement.ValueKind == JsonValueKind.String)
        {
            step = stepElement.GetString()?.Trim();
            if (step is not null && FirstAdminPassportWalk.IndexOf(step) == 0)
            {
                return Fail(
                    new ValidationFailure("validation_failed", "step must be one of the walk's pinned steps"),
                    ctx.RequestId,
                    StatusCodes.Status422UnprocessableEntity);
            }
        }

        var (status, newExpiry) = await passports.RefreshAsync(
            passportId,
            slug,
            step,
            context.RequestAborted);
        switch (status)
        {
            case PassportStoreStatus.Ok:
                return Results.Json(new
                {
                    status = "ok",
                    expires_at = newExpiry.ToString("yyyy-MM-ddTHH:mm:ss.fff'Z'"),
                });
            case PassportStoreStatus.InvalidStep:
                return Fail(
                    new ValidationFailure("validation_failed", "step must be one of the walk's pinned steps"),
                    ctx.RequestId,
                    StatusCodes.Status422UnprocessableEntity);
            case PassportStoreStatus.NotFound:
                // Expired/invalidated — the ONE generic denial (no oracle).
                return Generic404();
            default:
                // The durable backing is unavailable — loud 503, never a
                // silent 200 on the hot render path (AC2a).
                return Results.Json(
                    new ErrorEnvelope("upstream_unavailable", "the session service is unavailable", ctx.RequestId),
                    statusCode: StatusCodes.Status503ServiceUnavailable);
        }
    }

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
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "GetStatus"))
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
        AdminEdgeOptions edgeOptions,
        IPassportBacking passports,
        ILoggerFactory loggerFactory)
    {
        var logger = loggerFactory.CreateLogger("AdminJourney.Complete");
        var ctx = Context(context, Header(context, "idempotency-key"));
        var failure = TenantJourneyValidators.ValidateSlugParam(slug);
        if (failure is not null)
        {
            return Fail(failure, ctx.RequestId, StatusCodes.Status400BadRequest);
        }

        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "Complete"))
        {
            return Generic404();
        }
        // TKT-316o (2026-11-18 user ruling, verbatim: "Add tenant-origin,
        // scoped"): scoped tenant-origin admission — org_admin tenant
        // sessions whose tenant is in stage ∈ {wizard_in_progress,
        // provisioning} (the ADR-011 pre-`active` stages) only; the
        // operator/bootstrap leg passes straight through. Any mismatch,
        // unknown stage, or unresolved session ⇒ the ONE generic
        // 404-style denial (no oracle), zero writes, zero core call.
        var completeDenial = await CompleteStageGate.RequireCompleteStageWindowAsync(context, slug, ctx, journey);
        if (completeDenial is not null)
        {
            return completeDenial;
        }

        // TKT-316o (M-Invalidation-Carrier ruling, build pre-flight, by
        // addition): the D3 invalidation at /complete. The core forward
        // commits FIRST (the stage is the source of truth — never the
        // reverse), then the D3 flip's passport half lands here: every
        // live passport in this tenant's schema is tombstoned
        // (invalidated_at/invalidated_reason='completed'), its walk
        // positions destroyed, its invite bindings destroyed. By
        // record-id scoped; this one schema only; no cross-tenant
        // writes; the permanent b2.org_admin minting rides the existing
        // D3 lane, untouched.
        //
        // Failure posture (by addition): if the invalidation fails
        // AFTER core has committed the flip — an unconfigured backing
        // or a Postgres error — the handler returns 202 with the
        // forward's body, an error log, and an audit Complete row
        // carrying passport=invalidation_failed — never a 500 that
        // strands the D3 flip (org provisioning must not be held
        // hostage to a bookkeeping store), never a silent pass. A
        // stranded passport admits nothing anyway: the resume seam
        // refuses outside wizard_in_progress (the walk is over at
        // /complete by the pinned machine), and expiry is authoritative
        // at read.
        CompleteTenantResponse accepted;
        try
        {
            accepted = await journey.CompleteTenantAsync(slug, ctx);
        }
        catch (JourneyHttpException ex)
        {
            if (ex.RawBody is not null)
            {
                return new RawBodyResult(ex.StatusCode, ex.RawBody, ex.RawContentType ?? TenantJourneyService.Generic404ContentType);
            }
            return Results.Json(ex.Envelope, statusCode: ex.StatusCode);
        }

        var (invStatus, tombstoned) = await passports.InvalidateLiveForTenantAsync(
            slug,
            "completed",
            context.RequestAborted);
        if (invStatus != PassportStoreStatus.Ok)
        {
            // Loud, never blocking: error log + audit Complete with
            // passport=invalidation_failed; the D3 flip's 202 stands.
            Audit(context, edgeOptions, audit, "Complete", $"slug={slug},passport=invalidation_failed");
            logger.LogError(
                "Passport invalidation at /complete failed for tenant {TenantSlug} — the flip stands; a stranded passport admits nothing (resume refuses outside wizard_in_progress)",
                slug);
            return Results.Json(accepted, statusCode: StatusCodes.Status202Accepted);
        }

        Audit(context, edgeOptions, audit, "Complete", $"slug={slug},passport=invalidated:{tombstoned}");
        return Results.Json(accepted, statusCode: StatusCodes.Status202Accepted);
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
        // TKT-316z / ADR-027a D1 row 9 + R5 — the own-row handler seam:
        // the operator leg passes through unchanged; the founder leg
        // admits via the D3 bound-row compare (byte-identical 404 on
        // deny). Adding the compare does not change operator-origin
        // behavior (short-circuit true) and the tenant origin never
        // reached this handler for B2 sessions (the allowlist
        // denies pre-handler).
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "Retry"))
        {
            return Generic404();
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
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "CreateInvitation"))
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
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "ListInvitations"))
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
        AdminEdgeOptions edgeOptions,
        IPassportBacking passports,
        TenantJourneyService journey)
    {
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Tenant)
        {
            // The accept entry point lives on the tenant origin only (D8).
            return Results.StatusCode(StatusCodes.Status404NotFound);
        }
        if (accept.TryView(token, out var record))
        {
            return Results.Json(new
            {
                role = record.Role,
                status = "pending",
                expires_at = record.ExpiresAt.ToString("yyyy-MM-ddTHH:mm:ss.fff'Z'"),
            });
        }

        // TKT-316o (resume seam): the 2026-11-16 resume amendment,
        // discharged by the M-Carrier/M-Record-Side rulings (2026-11-18).
        // A consumed invite whose invitee binding still holds a LIVE
        // passport for the org resumes the walk; validity governs
        // everything — unknown, expired, revoked, and completed all
        // collapse onto the ONE generic denial, byte-identical to
        // pre-change behaviour. No oracle: the response for a token
        // with no live passport is exactly DenyInviteAsync's, always.
        var tokenHash = AdminAcceptDenial.HashToken(token);
        var (resumeStatus, binding) = await passports.FindLiveByTokenHashAsync(tokenHash, context.RequestAborted);
        if (resumeStatus == PassportStoreStatus.Ok && binding is not null)
        {
            // M-Admittance-Read ruling (TKT-316o build pre-flight, by
            // addition): the resume seam admits ONLY stage ==
            // "wizard_in_progress". The D1 window {wizard_in_progress,
            // provisioning} continues to govern the facet/fence (page
            // fences — unchanged); it does NOT bind this seam, because
            // the ONLY edge into "provisioning" is the /complete CTA
            // itself — the walk is over there by the pinned machine,
            // and AC6c (resume refuses forever for that org) is enforced
            // here even if the /complete tombstone never landed. The
            // walk is in flight exactly while the tenant sits at
            // wizard_in_progress; an unreadable stage never routes
            // anyone into the walk (fail-closed on any error).
            // By addition 2026-11-21 (TKT-380 P0 regression, Refs TKT-316o):
            // the invite-accept fact now lands the tenant at "pending_accept"
            // (ADR-011a D2 row 7); admit it here too or the accept 404s. The
            // "ONLY" sentence above is superseded for this seam by that row.
            // ADR-004b's window pin needs a separate architect amendment —
            // not edited here; see TKT-316o's Decision log.
            var stageCtx = Context(context, idempotencyKey: null);
            string stage;
            try
            {
                stage = (await journey.GetTenantAsync(binding.TenantSlug, stageCtx)).Status ?? string.Empty;
            }
            catch (Exception)
            {
                stage = string.Empty;
            }
            if (!string.Equals(stage, "wizard_in_progress", StringComparison.Ordinal)
                && !string.Equals(stage, "pending_accept", StringComparison.Ordinal))
            {
                await denials.DenyInviteAsync(context, origin.Value, token);
                return Results.Empty;
            }

            // The resume answer mints a fresh tenant-origin session bound
            // to the EXISTING passport (never a new passport, never a
            // re-grant, never a fresh one-shot; the accept action is not
            // repeatable as a mint — this attaches a disposable 30-minute
            // credential to the already-existing passport session, which
            // is what "routes into an existing passport session" means at
            // the HTTP edge). The token is not re-authorized for any new
            // grant; the walk continues with the same binding.
            var resumeIdentity = FounderIdentityForResume(binding);
            var resumeSession = context.RequestServices
                .GetRequiredService<AdminSessionStore>()
                .Create(
                    AdminSurfaceOrigin.Tenant,
                    resumeIdentity,
                    binding.TenantId,
                    binding.TenantSlug,
                    binding.Role,
                    binding.InviteeEmail,
                    binding.PassportId.ToString(),
                    binding.ExpiresAt);
            AdminSessionCookies.Append(context, edgeOptions, AdminSurfaceOrigin.Tenant, resumeSession);

            var resumeRoute = BuildResumeRoute(binding);
            return Results.Json(new
            {
                role = binding.Role,
                status = "resume",
                tenant_slug = binding.TenantSlug,
                resume_route = resumeRoute,
                furthest_step = binding.Step,
                expires_at = binding.ExpiresAt.ToString("yyyy-MM-ddTHH:mm:ss.fff'Z'"),
            });
        }

        // Not a live passport (unknown/expired/revoked/completed), or the
        // durable backing is unavailable: the ONE generic denial, byte-identical.
        await denials.DenyInviteAsync(context, origin.Value, token);
        return Results.Empty;
    }

    /// <summary>
    /// The tenant-scoped founder identity of a resumed passport binding —
    /// byte-identical in shape to the accept-minted identity
    /// (<c>tenant:{tid}:{email}</c>), re-derived from the durable binding
    /// (plus the registry's tenant id, resolved inside the backing),
    /// never from caller input.
    /// </summary>
    private static string FounderIdentityForResume(PassportBinding binding) =>
        $"tenant:{binding.TenantId}:{binding.InviteeEmail}";

    /// <summary>The resume route: the furthest saved step, or the welcome-fresh binding when no step is saved.</summary>
    private static string BuildResumeRoute(PassportBinding binding)
    {
        var step = binding.Step;
        if (step is not null && FirstAdminPassportWalk.IndexOf(step) > 0)
        {
            return $"/tenant-onboard/{step}?slug={Uri.EscapeDataString(binding.TenantSlug)}";
        }
        return $"/tenant-onboard/welcome?slug={Uri.EscapeDataString(binding.TenantSlug)}";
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
        ILoggerFactory loggerFactory,
        IPassportBacking passports)
    {
        var logger = loggerFactory.CreateLogger("AdminJourney.Accept");
        // TKT-316o diagnostics: correlate every decision with a SHA-256 token
        // FINGERPRINT (the audit port's hashed-actor shape), never the bearer
        // capability itself. No token bytes, email, record, subject or passport
        // id travels in any of these log lines.
        var tokenFp = AdminAcceptDenial.HashToken(token);
        var origin = AdminSurfaceOrigins.ForHost(context.Request.Host.Host, edgeOptions);
        logger.LogInformation(
            "accept.entry event=accept.entry origin_class={OriginClass} token_fp={TokenFp}",
            origin?.ToString() ?? "unresolved", tokenFp);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Tenant)
        {
            // No accept entry point on the operator origin (D8): routing 404.
            logger.LogWarning(
                "accept.origin_denied event=accept.origin_denied origin_class={OriginClass} token_fp={TokenFp}",
                origin?.ToString() ?? "unresolved", tokenFp);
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
        logger.LogInformation(
            "accept.body event=accept.body email_present={EmailPresent} record_len={RecordLen} token_fp={TokenFp}",
            !string.IsNullOrWhiteSpace(email), opaqueRecord?.Length ?? 0, tokenFp);
        if (string.IsNullOrWhiteSpace(email) || opaqueRecord is null || opaqueRecord.Length == 0)
        {
            logger.LogWarning(
                "accept.shape_invalid event=accept.shape_invalid email_present={EmailPresent} record_len={RecordLen} token_fp={TokenFp}",
                !string.IsNullOrWhiteSpace(email), opaqueRecord?.Length ?? 0, tokenFp);
            await denials.DenyInvalidRequestAsync(context, origin.Value, token);
            return Results.Empty;
        }

        // Capability peek WITHOUT consuming: unknown/expired/consumed
        // tokens deny here without a Core hop (same generic 404).
        if (!accept.TryView(token, out _))
        {
            logger.LogWarning(
                "accept.view event=accept.view result=fail token_fp={TokenFp}", tokenFp);
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }
        logger.LogInformation(
            "accept.view event=accept.view result=pass token_fp={TokenFp}", tokenFp);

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
        catch (JourneyHttpException e)
        {
            // TKT-316o: the stray Console.WriteLine is replaced by the
            // handler's structured logger. The envelope message is the frozen
            // generic reason (never token, email or record bytes).
            logger.LogWarning(
                "accept.forward event=accept.forward result=denied status_code={StatusCode} reason={Reason} message={Message} token_fp={TokenFp}",
                e.StatusCode, e.Envelope.Code, e.Message, tokenFp);
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }
        logger.LogInformation(
            "accept.forward event=accept.forward result=ok tenant_slug={TenantSlug} status={Status} token_fp={TokenFp}",
            accepted.TenantSlug, accepted.Status, tokenFp);

        // D8 order is load-bearing: consume the token FIRST (invariant 1),
        // then create the session (invariant 4 — no window where both
        // authorize). The session id is server-minted (invariant 2 — no
        // client-supplied identifier is read anywhere in this handler) and
        // bound to the tenant the accept materializes (invariant 3).
        if (!accept.TryAccept(token, email, out var record))
        {
            logger.LogWarning(
                "accept.consume event=accept.consume result=fail token_fp={TokenFp}", tokenFp);
            await denials.DenyInviteAsync(context, origin.Value, token);
            return Results.Empty;
        }
        logger.LogInformation(
            "accept.consume event=accept.consume result=pass token_fp={TokenFp}", tokenFp);

        // TKT-316o (2026-11-21 P0 root-cause fix): there is NO stage gate
        // here. The removed gate read stage through journey.GetTenantAsync,
        // whose Forward called Context() -> MaybeMintAssertion(SessionOf(context)).
        // At accept there is NO session yet (sessions.Create is below), so
        // MaybeMintAssertion returned null; the unauthenticated journeySession
        // forward was refused by core, the catch collapsed stage to "", and
        // MintOrJoinAsync was NEVER CALLED — leaving a session with no passport.
        // The invite capability was already validated by TryView above, and
        // core's AcceptInvitationAsync is the authority (it already rejects
        // out-of-window / expired tokens). Mint unconditionally for the
        // first-admin seat; a first-admin accept that cannot mint is denied
        // rather than turned into a sessionless, unresumable session.
        // A mint happens only for the first-admin seat (b2.org_admin) —
        // never beyond first-admin; any other role's accept proceeds
        // exactly as at HEAD (AC11a/AC11b: byte-identical behaviour).
        var firstAdminSeat = string.Equals(record.Role, "b2.org_admin", StringComparison.Ordinal);
        // Role CLASS only — the role string is not needed for diagnosis and
        // is kept out of the log line (defense in depth).
        logger.LogInformation(
            "accept.role_class event=accept.role_class role_class={RoleClass} first_admin_seat={FirstAdminSeat} token_fp={TokenFp}",
            firstAdminSeat ? "first_admin" : "non_first_admin", firstAdminSeat, tokenFp);
        var firstAdmin = false;
        var passportOutcome = "not_applicable";
        var passportId = string.Empty;
        var passportExpires = default(DateTimeOffset);
        // TKT-316o: the durable resume credential is the invite-token HASH
        // (never the raw token). Core's only passport lookup is by that hash,
        // so the browser must hold it to survive an ops restart / session
        // expiry. Kept empty for non-first-admin accepts — no passport, no
        // cookie, byte-identical behavior on that leg.
        var resumeTokenHash = string.Empty;
        if (firstAdminSeat)
        {
            firstAdmin = true;
            var tokenHash = AdminAcceptDenial.HashToken(token);
            resumeTokenHash = tokenHash;
            var (mintStatus, binding, disposition) = await passports.MintOrJoinAsync(
                new PassportMintRequest(
                    accepted.TenantSlug,
                    record.TenantId,
                    record.Role,
                    record.Email,
                    tokenHash,
                    record.ExpiresAt),
                context.RequestAborted);
            if (mintStatus != PassportStoreStatus.Ok || binding is null)
            {
                // TKT-316o diagnostics: pin WHICH non-Ok branch fired. Enum
                // and disposition only — the passport id and token never
                // travel in a log line (bearer material).
                logger.LogWarning(
                    "accept.mint event=accept.mint mint_status={MintStatus} disposition={Disposition} binding_present={BindingPresent} token_fp={TokenFp}",
                    mintStatus, disposition, binding is not null, tokenFp);
                var mintBranch = mintStatus switch
                {
                    PassportStoreStatus.NotFound => "not_found",
                    PassportStoreStatus.Unavailable => "unavailable",
                    _ => "non_ok",
                };
                logger.LogWarning(
                    "accept.mint.denied event=accept.mint.denied branch={Branch} mint_status={MintStatus} token_fp={TokenFp}",
                    mintBranch, mintStatus, tokenFp);
                // No passport means no resumable walk. Fail loudly with the
                // ONE generic denial — no session, no cookies, no half-built
                // state. A spent/replayed invite that core already accepted
                // is the RESUME seam's job (GetInvitationView re-attaches the
                // EXISTING passport without re-minting); a live passport is
                // joined by MintOrJoin's idempotent `resumed` branch above.
                await denials.DenyInviteAsync(context, origin.Value, token);
                return Results.Empty;
            }
            logger.LogInformation(
                "accept.mint event=accept.mint mint_status={MintStatus} disposition={Disposition} binding_present={BindingPresent} token_fp={TokenFp}",
                mintStatus, disposition, true, tokenFp);
            passportId = binding.PassportId.ToString();
            passportExpires = binding.ExpiresAt;
            // minted | resumed — idempotent re-issue; a successor invite
            // joins the same passport (ADR-004b D4: one passport per
            // (email, tenant)), never a second one.
            passportOutcome = disposition;
        }

        var founderIdentity = AdminInviteAcceptService.FounderIdentityFor(record);
        var session = sessions.Create(
            AdminSurfaceOrigin.Tenant,
            founderIdentity,
            record.TenantId,
            accepted.TenantSlug,
            record.Role,
            record.Email,
            passportId,
            passportExpires);
        // Boolean only — the passport id is bearer material and is NEVER
        // written to a log line.
        logger.LogInformation(
            "accept.session event=accept.session passport_id_present={PassportIdPresent} token_fp={TokenFp}",
            !string.IsNullOrEmpty(passportId), tokenFp);
        AdminSessionCookies.Append(context, edgeOptions, AdminSurfaceOrigin.Tenant, session);
        // TKT-316o (2026-11-21 P0 CSRF fix): the accept POST is anonymous, so
        // AdminCsrfMiddleware validated a double-submit and did NOT reissue the
        // CSRF cookie; the jar still holds the pre-auth token while the freshly
        // created session carries a different CsrfToken. Mirror the session's
        // token into the tenant CSRF cookie here so the pair matches and the
        // subsequent /v1/passport/refresh POST (which echoes this cookie) is
        // accepted by the session-bound sync-token check.
        AdminSessionCookies.AppendCsrf(context, edgeOptions, AdminSurfaceOrigin.Tenant, session);
        // TKT-316o: the durable passport-resume cookie carries ONLY the token
        // hash, with the passport's own TTL as MaxAge. It is the browser-held
        // lookup key the auth middleware uses to rehydrate this tenant session
        // after the 30-minute in-memory session dies or ops restarts. Never
        // logged, never audited — the InviteAccept audit row below carries the
        // disposition only, never a bearer-shaped value.
        if (!string.IsNullOrEmpty(resumeTokenHash))
        {
            AdminSessionCookies.AppendPassportResume(context, edgeOptions, resumeTokenHash, passportExpires);
        }

        // M-Audit-Action ruling (build pre-flight): the passport outcome
        // rides the EXISTING InviteAccept act's detail cell — no new audit
        // class is minted (the D6 vocabulary is closed; security rules any
        // wider vocabulary at close).
        audit.Record(new AdminJourneyAuditRecord(
            DateTimeOffset.UtcNow,
            AdminSurfaceOrigin.Tenant,
            AdminJourneyAuditIdentity.Founder,
            founderIdentity,
            "InviteAccept",
            $"role={record.Role},passport={passportOutcome}"));

        logger.LogInformation(
            "Invite accepted: tenant={TenantId} role={Role} origin={Origin} passport={PassportOutcome}",
            record.TenantId, record.Role, origin.Value, passportOutcome);
        return Results.Json(new
        {
            status = "accepted",
            role = record.Role,
            tenant_id = record.TenantId,
            tenant_slug = accepted.TenantSlug,
            // TKT-316o (additive; pre-change bytes are a strict subset):
            // the frontend accept page reads first_admin to route fresh
            // first-admin accepts to /tenant-onboard/welcome, and resume
            // to land a succession accept back into the walk.
            first_admin = firstAdmin,
            passport = passportOutcome,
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
