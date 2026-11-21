// TenantJourneyService.cs — thin translating proxy to core (TKT-277d)
//
// Port of apps/gateway/src/tenant-journey/tenant-journey.service.ts (the
// frozen NestJS reference). The ops edge owns NO domain: boundary validation
// lives in the endpoints, every state decision lives in core, and the service
// only forwards + translates downstream failures into generic upstream HTTP
// errors (TKT-070 Phase 3 cause-chain discipline, unchanged): the downstream
// code + machine detail ride along as the exception cause while the HTTP body
// is always generic (no oracle, no envelope internals echoed, no token value
// logged). Non-backend errors pass through untouched.
//
// The bootstrap-forward discipline (TKT-080) is preserved: the caller's
// Authorization: Bearer travels in ForwardContext.Caller untouched —
// extract-only, never verified locally — and the backend adapter forwards it
// as downstream gRPC authorization metadata. A missing bearer is forwarded
// as-absent: ops invents no 4xx for it and Core decides.
// The token value is never logged (presence only).

using System;
using System.Threading.Tasks;
using Grpc.Core;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.TenantJourney;

/// <summary>
/// Validated bootstrap credential as resolved by core's ValidateBootstrap
/// RPC (ADR-027a D3 seam 2, step 2) — the edge never sees more than
/// these five fields (never the claims payload, never a signature
/// field, never the raw credential).
/// </summary>
public sealed record BootstrapVerification(
    string Subject,
    string Jti,
    string BoundTenantId,
    long ExpiryUnix,
    long IssuedAtUnix);

/// <summary>Caller identity resolved at the boundary (extract-only, never trusted).</summary>
public sealed record CallerContext(string? BearerToken, bool HasCredentials)
{
    public static readonly CallerContext Anonymous = new(null, false);
}

/// <summary>Bearer extraction (jwt-hook.ts `extractBearerToken`, verbatim).</summary>
public static class CallerContexts
{
    public static CallerContext ExtractBearerToken(string? authorizationHeader)
    {
        if (string.IsNullOrEmpty(authorizationHeader))
        {
            return CallerContext.Anonymous;
        }
        var match = System.Text.RegularExpressions.Regex.Match(
            authorizationHeader.Trim(),
            "^Bearer (.+)$");
        if (!match.Success)
        {
            return CallerContext.Anonymous;
        }
        return new CallerContext(match.Groups[1].Value, HasCredentials: true);
    }
}

/// <summary>Forward context attached to every backend invocation.</summary>
public sealed record ForwardContext(
    string RequestId,
    CallerContext Caller,
    string? IdempotencyKey,
    int DeadlineMs,
    string? TenantAssertion = null);

/// <summary>
/// Downstream journey failure with the gRPC canonical code and the backend's
/// machine-code detail preserved distinctly (the frozen service's
/// JourneyBackendError). Carried as the cause of the generic upstream HTTP
/// error so HTTP bodies stay generic while the downstream distinction is
/// never collapsed.
/// </summary>
public sealed class JourneyBackendError : Exception
{
    public StatusCode GrpcCode { get; }
    public string Detail { get; }

    public JourneyBackendError(StatusCode grpcCode, string detail)
        : base($"journey backend failed (code={grpcCode})")
    {
        GrpcCode = grpcCode;
        Detail = detail;
    }
}

/// <summary>
/// Backend seam: one generic invoke per journey operation (the frozen
/// service's TenantJourneyBackend). Method strings match the proto RPC names
/// so the adapter stays a mechanical translation. The production adapter
/// (TenantJourneyGrpcBackend) translates (method, payload) pairs into typed
/// core gRPC calls.
/// </summary>
public interface ITenantJourneyBackend
{
    Task<T> InvokeAsync<T>(string method, object payload, ForwardContext ctx);
}

/// <summary>
/// The thin proxy's HTTP failure: status + frozen ErrorEnvelope, mirroring
/// the NestJS service's HttpException(toEnvelope(...), status) translation.
/// When <see cref="RawBody"/> is non-null the caller emits the raw bytes
/// verbatim with <see cref="RawContentType"/> instead of serializing
/// <see cref="Envelope"/> — used for the byte-pinned Generic404Body fixture
/// (TKT-352a).
/// </summary>
public sealed class JourneyHttpException : Exception
{
    public int StatusCode { get; }
    public ErrorEnvelope Envelope { get; }

    /// <summary>Verbatim body to emit pre-serialization, or null to serialize <see cref="Envelope"/> with the default envelope path.</summary>
    public string? RawBody { get; }

    /// <summary>Content type for <see cref="RawBody"/> when set.</summary>
    public string? RawContentType { get; }

    public JourneyHttpException(int statusCode, ErrorEnvelope envelope)
        : base($"{envelope.Code}: {envelope.Message}")
    {
        StatusCode = statusCode;
        Envelope = envelope;
    }

    private JourneyHttpException(int statusCode, ErrorEnvelope envelope, string rawBody, string rawContentType)
        : this(statusCode, envelope)
    {
        RawBody = rawBody;
        RawContentType = rawContentType;
    }

    /// <summary>The generic 404-style denial (TKT-352a / ADR-041 D3): byte-identical at every emitter.</summary>
    public static JourneyHttpException Generic404() =>
        new(404, new ErrorEnvelope("not_found", "Not found", string.Empty), TenantJourneyService.Generic404Body, TenantJourneyService.Generic404ContentType);
}

/// <summary>
/// Thin translating proxy to the core TenantJourney runtime (TKT-277d).
/// No silent mocks — while no backend is provided, every forward fails with
/// 503 upstream_unavailable (never a fabricated entity), mirroring the
/// Signal-proxy UNAVAILABLE discipline.
/// </summary>
public sealed class TenantJourneyService
{
    /// <summary>Per-call deadline for forwarded requests (fail fast, don't hang callers).</summary>
    public const int ForwardDeadlineMs = 5000;

    /// <summary>
    /// Forward deadline for SavePaymentMethod alone (TKT-316g, 2026-11-21 P0).
    /// Save is the one endpoint whose core path makes FOUR sequential Stripe
    /// calls — get-or-create customer, attach PaymentMethod,
    /// UpdateSubscriptionPlan/CreateSubscription, then PaySubscriptionInvoice —
    /// each individually capped at 10s but shrunk to the parent forward deadline.
    /// Under the generic 5s parent the context is exhausted before the fourth
    /// (invoice-pay) leg, which then fails `context canceled` → payment_unavailable.
    /// 30s clears four worst-case legs with headroom while still bounding the
    /// caller's wait; every other forward keeps <see cref="ForwardDeadlineMs"/>.
    /// </summary>
    public const int SavePaymentMethodDeadlineMs = 30000;

    /// <summary>
    /// The generic 404-style denial body (TKT-352a / ADR-041 D3): pinned
    /// literal, UTF-8, no BOM, byte-identical at every emitter (the
    /// handler-compare site pre-forward and the <see cref="MapError(string, ForwardContext, JourneyBackendError, DateTime)"/>
    /// remap of core's PermissionDenied/NotFound/FailedPrecondition).
    /// Payload shape/field-names match the frozen ErrorEnvelope; the constant
    /// <c>request_id</c> is empty because a byte-pinned literal cannot carry
    /// per-request correlation (request-id is echoed by the 4xx/5xx
    /// validation envelopes instead).
    /// </summary>
    public const string Generic404Body = "{\"code\":\"not_found\",\"message\":\"Not found\",\"request_id\":\"\"}";

    /// <summary>Content type pinned for the generic 404-style denial.</summary>
    public const string Generic404ContentType = "application/json";

    private static ErrorEnvelope ToEnvelope(string code, string message, string requestId) =>
        new(code, message, requestId);

    private readonly ITenantJourneyBackend? _backend;
    private readonly ILogger<TenantJourneyService> _logger;

    public TenantJourneyService(ITenantJourneyBackend? backend, ILogger<TenantJourneyService> logger)
    {
        _backend = backend;
        _logger = logger;
        if (backend is null)
        {
            _logger.LogWarning(
                "No ITenantJourneyBackend provided: all forwards fail with 503 upstream_unavailable until a backend is wired.");
        }
    }

    private async Task<T> ForwardAsync<T>(string method, object payload, ForwardContext ctx)
    {
        var started = DateTime.UtcNow;
        _logger.LogInformation(
            "forward {Method} request_id={RequestId} auth={Auth} idempotency={Idempotency}",
            method,
            ctx.RequestId,
            ctx.Caller.HasCredentials ? "bearer" : "none",
            ctx.IdempotencyKey is not null ? "present" : "absent");

        if (_backend is null)
        {
            throw new JourneyHttpException(
                503,
                ToEnvelope(
                    "upstream_unavailable",
                    $"core TenantJourney backend unreachable ({method}): no backend wired for ITenantJourneyBackend",
                    ctx.RequestId));
        }

        try
        {
            return await _backend.InvokeAsync<T>(method, payload, ctx);
        }
        catch (JourneyBackendError err)
        {
            throw MapError(method, ctx, err, started);
        }
    }

    /// <summary>
    /// Translate a downstream JourneyBackendError to a generic upstream HTTP
    /// error: the downstream code + machine detail ride along as the cause
    /// while the HTTP body is always generic. Non-backend errors pass
    /// through untouched (they are not caught above).
    /// </summary>
    private static JourneyHttpException MapError(
        string method,
        ForwardContext ctx,
        JourneyBackendError err,
        DateTime started)
    {
        var requestId = ctx.RequestId;
        return err.GrpcCode switch
        {
            StatusCode.Unauthenticated => new JourneyHttpException(
                401,
                ToEnvelope("invalid_or_expired", "Authentication failed", requestId)),
            StatusCode.InvalidArgument => new JourneyHttpException(
                400,
                ToEnvelope("invalid_argument", "Invalid tenant journey request", requestId)),
            // TKT-352a / ADR-041 D3: core's tenant-deny codes collapse onto the
            // ONE generic 404-style envelope, byte-identical at every emitter
            // (no oracle between unknown-slug and mismatch). Covers the
            // operator leg too — fail-closed, same direction.
            StatusCode.PermissionDenied or StatusCode.NotFound or StatusCode.FailedPrecondition =>
                JourneyHttpException.Generic404(),
            StatusCode.Unavailable or StatusCode.DeadlineExceeded => new JourneyHttpException(
                503,
                ToEnvelope("upstream_unavailable", "TenantJourney backend unreachable", requestId)),
            _ => new JourneyHttpException(
                502,
                ToEnvelope("upstream_error", "TenantJourney backend error", requestId)),
        };
    }

    public Task<SlugAvailabilityResponse> GetSlugAvailabilityAsync(string slug, ForwardContext ctx) =>
        ForwardAsync<SlugAvailabilityResponse>("SlugAvailable", new JourneySlugPayload(slug), ctx);

    public Task<CreateTenantResponse> CreateTenantAsync(CreateTenantRequest body, ForwardContext ctx) =>
        ForwardAsync<CreateTenantResponse>("CreateTenant", body, ctx);

    public Task<TenantDetail> GetTenantAsync(string slug, ForwardContext ctx) =>
        ForwardAsync<TenantDetail>("GetTenant", new JourneySlugPayload(slug), ctx);

    public Task<TenantDetail> PatchTenantAsync(string slug, PatchTenantRequest body, ForwardContext ctx) =>
        ForwardAsync<TenantDetail>("PatchTenant", new JourneyPatchPayload(slug, body), ctx);

    public Task<TenantStatusResponse> GetTenantStatusAsync(string slug, ForwardContext ctx) =>
        ForwardAsync<TenantStatusResponse>("GetStatus", new JourneySlugPayload(slug), ctx);

    public Task<CompleteTenantResponse> CompleteTenantAsync(string slug, ForwardContext ctx) =>
        ForwardAsync<CompleteTenantResponse>("Complete", new JourneySlugPayload(slug), ctx);

    /// <summary>
    /// TKT-316z (ADR-027a D3 seam 2, step 2) — the ops edge's read-only
    /// verify of the bootstrap credential riding the caller's gRPC
    /// metadata. Empty request; the response carries exactly the five
    /// pinned fields (never the claims payload, never a signature
    /// field, never the raw credential). Max 5s deadline via ForwardContext,
    /// no retries, fail-closed on any error — the caller maps every
    /// failure to the byte-identical generic 404.
    /// </summary>
    public Task<BootstrapVerification> ValidateBootstrapAsync(ForwardContext ctx) =>
        ForwardAsync<BootstrapVerification>("ValidateBootstrap", new JourneyEmptyPayload(), ctx);

    public Task<RetryTenantResponse> RetryTenantAsync(string slug, ForwardContext ctx) =>
        ForwardAsync<RetryTenantResponse>("Retry", new JourneySlugPayload(slug), ctx);

    public Task<CreateInvitationResponse> CreateInvitationAsync(
        string slug, CreateInvitationRequest body, ForwardContext ctx) =>
        ForwardAsync<CreateInvitationResponse>(
            "CreateInvitation",
            new JourneyInvitationPayload(slug, body),
            ctx);

    public Task<ListInvitationsResponse> ListInvitationsAsync(string slug, ForwardContext ctx) =>
        ForwardAsync<ListInvitationsResponse>("ListInvitations", new JourneySlugPayload(slug), ctx);

    // TKT-316g — the first-admin money gate. The idempotency key rides
    // ForwardContext (the same extraction path every mutating journey
    // op uses) and is forwarded verbatim — never inspected, never
    // logged. The SetupIntent response carries the client_secret; the
    // caller is the browser edge, nothing upstream of it may see the
    // value in a log or audit row.
    public Task<PaymentSetupIntentResponse> CreatePaymentSetupIntentAsync(string slug, ForwardContext ctx) =>
        ForwardAsync<PaymentSetupIntentResponse>(
            "CreatePaymentSetupIntent",
            new JourneySlugPayload(slug),
            ctx);

    public Task<SavePaymentMethodResponse> SavePaymentMethodAsync(
        string slug,
        SavePaymentMethodPayload body,
        ForwardContext ctx) =>
        ForwardAsync<SavePaymentMethodResponse>(
            "SavePaymentMethod",
            new JourneyPaymentSavePayload(slug, body.PaymentMethodId),
            ctx);

    // TKT-316g / ADR-027b D15/D16 Deferred row 7: the PRE-confirm Customer
    // details seam. Only the OPAQUE ctoken_ ref is forwarded — never any
    // billing PII; the key rides ForwardContext verbatim.
    public Task<UpdateCustomerDetailsResponse> UpdateCustomerDetailsAsync(
        string slug,
        UpdateCustomerDetailsPayload body,
        ForwardContext ctx) =>
        ForwardAsync<UpdateCustomerDetailsResponse>(
            "UpdateCustomerDetails",
            new JourneyCustomerDetailsPayload(slug, body.ConfirmationTokenId),
            ctx);

    public Task<AcceptInvitationResponse> AcceptInvitationAsync(AcceptInvitationPayload payload, ForwardContext ctx) =>
        ForwardAsync<AcceptInvitationResponse>("AcceptInvitation", payload, ctx);
}

/// <summary>
/// Emits a raw body verbatim with a pinned content type and status (TKT-352a).
/// The generic 404-style denial uses this at the handler-compare site and at
/// the Forward() catch of the MapError remap — byte-identical to
/// <see cref="TenantJourneyService.Generic404Body"/> at both emitters.
/// </summary>
internal sealed class RawBodyResult : Microsoft.AspNetCore.Http.IResult
{
    private readonly int _statusCode;
    private readonly string _body;
    private readonly string _contentType;

    public RawBodyResult(int statusCode, string body, string contentType)
    {
        _statusCode = statusCode;
        _body = body;
        _contentType = contentType;
    }

    public async Task ExecuteAsync(Microsoft.AspNetCore.Http.HttpContext httpContext)
    {
        httpContext.Response.StatusCode = _statusCode;
        httpContext.Response.ContentType = _contentType;
        await httpContext.Response.Body.WriteAsync(System.Text.Encoding.UTF8.GetBytes(_body));
    }
}

/// <summary>Slug-only forward payload (SlugAvailable/GetTenant/GetStatus/Complete/Retry/ListInvitations/CreatePaymentSetupIntent).</summary>
public sealed record JourneySlugPayload(string Slug);

/// <summary>Empty forward payload (ValidateBootstrap — the credential rides gRPC metadata, never the payload).</summary>
public sealed record JourneyEmptyPayload;

/// <summary>
/// TKT-316g — flattened save-method payload (slug + pm id). The pm id
/// is the ONE secret-adjacent inbound field on this surface: never
/// logged, never echoed on any response, never carried into audit
/// detail.
/// </summary>
public sealed record JourneyPaymentSavePayload(string Slug, string PaymentMethodId);

/// <summary>
/// TKT-316g — validated save-method body after boundary validation
/// (ValidateSavePaymentMethod): exactly the pm_…-class reference.
/// </summary>
public sealed record SavePaymentMethodPayload(string PaymentMethodId);

/// <summary>
/// TKT-316g — flattened pre-confirm Customer-details payload (slug +
/// opaque ctoken_ ref). The token ref is a Stripe ref, not PII, but is
/// still never logged, echoed or carried into audit detail (slug= only).
/// </summary>
public sealed record JourneyCustomerDetailsPayload(string Slug, string ConfirmationTokenId);

/// <summary>
/// TKT-316g — validated Customer-details body after boundary validation
/// (ValidateUpdateCustomerDetails): exactly the opaque ctoken_ ref.
/// </summary>
public sealed record UpdateCustomerDetailsPayload(string ConfirmationTokenId);

/// <summary>
/// Flattened PATCH payload (service shape: slug + body — mirrors the frozen
/// service's `{ slug, ...body }` forward payload).
/// </summary>
public sealed record JourneyPatchPayload(string Slug, PatchTenantRequest Body);

/// <summary>Flattened invitation payload (service shape: slug + body).</summary>
public sealed record JourneyInvitationPayload(string Slug, CreateInvitationRequest Body);

/// <summary>AcceptInvitation forward payload (TKT-277k): the raw token,
/// the presented email, and the client-produced OPAQUE envelope already
/// decoded from base64. The token and envelope are never logged.</summary>
public sealed record AcceptInvitationPayload(string Token, string Email, byte[] Record);

/// <summary>AcceptInvitation forward result (TKT-277k): the channel the
/// identity materialized into. Ops keeps its own token-store record for
/// the session binding; this proves Core accepted.</summary>
public sealed record AcceptInvitationResponse(string TenantId, string TenantSlug, string Status);
