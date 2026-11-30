// TenantJourneyGrpcBackend.cs — TenantJourney gRPC backend seam (TKT-277d)
//
// Port of apps/gateway/src/tenant-journey/backends.ts (the frozen NestJS
// reference, read at implement time): insecure mesh-internal credentials,
// per-call deadline, request-id/bearer metadata, code-preserving errors,
// proto→REST translation (snake_case, wire status strings, ISO timestamps).
//
// The ops→core hop is held to the same mTLS/service-identity/network-policy
// standard as the gateway's hop (D6(d)): mesh-internal, mTLS delegated to the
// service mesh, no app-layer TLS — a network-layer posture, not app-layer
// code (the same recording as AdminEdgeServiceCollectionExtensions). The
// channel is created in the constructor (lazy — no connection until the
// first call) following the SignalProxy pattern.

using System;
using System.Globalization;
using System.Threading.Tasks;
using Proto = global::Csprng.Tenant.V1;
using Google.Protobuf.WellKnownTypes;
using Grpc.Core;
using Grpc.Net.Client;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.TenantJourney;

/// <summary>
/// Tenant-journey backend options (TKT-277d). The endpoint chain mirrors the
/// gateway's (TENANT_JOURNEY_GRPC_URL → CORE_GRPC_URL → default).
/// </summary>
public sealed record TenantJourneyOptions
{
    /// <summary>Core TenantJourney gRPC endpoint (default localhost:50051, the mesh-internal core port).</summary>
    public required string CoreGrpcUrl { get; init; }

    /// <summary>Builds the options from environment variables with a mesh-internal default.</summary>
    public static TenantJourneyOptions FromEnvironment() => new()
    {
        CoreGrpcUrl =
            Environment.GetEnvironmentVariable("TENANT_JOURNEY_GRPC_URL")
            ?? Environment.GetEnvironmentVariable("CORE_GRPC_URL")
            ?? "localhost:50051",
    };
}

/// <summary>
/// NestJS-adapter port for Core TenantJourneyService: insecure mesh-internal
/// credentials, per-call deadline, request-id/bearer metadata,
/// code-preserving errors. Proxy-only: no minting, no JWT state, no local
/// verification — the presented bootstrap bearer travels as downstream gRPC
/// authorization metadata verbatim and Core decides. The token value is
/// never logged; only its presence is.
/// </summary>
public sealed class TenantJourneyGrpcBackend : ITenantJourneyBackend, IDisposable
{
    private readonly ILogger<TenantJourneyGrpcBackend> _logger;
    private readonly GrpcChannel _channel;
    private readonly global::Csprng.Tenant.V1.TenantJourneyService.TenantJourneyServiceClient _journey;

    public TenantJourneyGrpcBackend(TenantJourneyOptions options, ILogger<TenantJourneyGrpcBackend> logger)
    {
        _logger = logger;
        _logger.LogInformation("TenantJourney backend target: {Target}", options.CoreGrpcUrl);
        _channel = GrpcChannel.ForAddress($"http://{options.CoreGrpcUrl}");
        _journey = new global::Csprng.Tenant.V1.TenantJourneyService.TenantJourneyServiceClient(_channel);
    }

    public async Task<T> InvokeAsync<T>(string method, object payload, ForwardContext ctx)
    {
        Task result = method switch
        {
            "SlugAvailable" => SlugAvailable(payload, ctx),
            "CreateTenant" => CreateTenant(payload, ctx),
            "GetTenant" => GetTenant(payload, ctx),
            "PatchTenant" => PatchTenant(payload, ctx),
            "GetStatus" => GetStatus(payload, ctx),
            "Complete" => Complete(payload, ctx),
            "Retry" => Retry(payload, ctx),
            "CreateInvitation" => CreateInvitation(payload, ctx),
            "ListInvitations" => ListInvitations(payload, ctx),
            "AcceptInvitation" => AcceptInvitation(payload, ctx),
            "CreatePaymentSetupIntent" => CreatePaymentSetupIntent(payload, ctx),
            "SavePaymentMethod" => SavePaymentMethod(payload, ctx),
            "UpdateCustomerDetails" => UpdateCustomerDetails(payload, ctx),
            "ValidateBootstrap" => ValidateBootstrap(payload, ctx),
            _ => throw new JourneyBackendError(
                StatusCode.Internal,
                $"invoke: unknown journey method {method}"),
        };
        await result.ConfigureAwait(false);
        return (T)((Task<T>)result).Result;
    }

    private async Task<SlugAvailabilityResponse> SlugAvailable(object payload, ForwardContext ctx)
    {
        var slug = SlugOf(payload);
        try
        {
            var response = await _journey.SlugAvailableAsync(
                new Proto.SlugAvailableRequest { Slug = slug },
                Call(ctx));
            return new SlugAvailabilityResponse(
                Slug: response.Slug,
                Available: response.Available,
                ReservedUntil: response.ReservedUntil is not null
                    ? TimestampToIso(response.ReservedUntil)
                    : null,
                ReservationTtl: response.ReservationTtl);
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("SlugAvailable", err);
        }
    }

    private async Task<CreateTenantResponse> CreateTenant(object payload, ForwardContext ctx)
    {
        var body = (CreateTenantRequest)payload;
        try
        {
            var response = await _journey.CreateTenantAsync(
                new Proto.CreateTenantRequest
                {
                    Name = body.Name,
                    Slug = body.Slug,
                    AdminEmail = body.AdminEmail,
                    Industry = body.Industry ?? string.Empty,
                    Timezone = body.Timezone ?? string.Empty,
                    Currency = body.Currency ?? string.Empty,
                    Website = body.Website ?? string.Empty,
                    // TKT-316z R11: forward the SaaS-lane class admitted at
                    // the edge; null (out-of-lane/legacy) travels as 0.
                    Class = body.Class ?? 0,
                    IdempotencyKey = ctx.IdempotencyKey ?? string.Empty,
                    // No local verification in this slice: ops never derives
                    // the creator identity itself, so the JWT-derived
                    // actor_user_id travels empty and Core decides on the
                    // forwarded bearer metadata alone (the frozen adapter's
                    // discipline — actorUserId: '').
                    ActorUserId = string.Empty,
                },
                Call(ctx));
            return new CreateTenantResponse(
                Id: response.Id,
                Slug: response.Slug,
                Name: response.Name,
                Status: ToRestStatus(response.Status));
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("CreateTenant", err);
        }
    }

    private async Task<TenantDetail> GetTenant(object payload, ForwardContext ctx)
    {
        var slug = SlugOf(payload);
        try
        {
            var response = await _journey.GetTenantAsync(
                new Proto.GetTenantRequest { Slug = slug },
                Call(ctx));
            if (response.Tenant is null)
            {
                throw new JourneyBackendError(StatusCode.Internal, "GetTenant: backend returned no tenant");
            }
            return ToRestTenantDetail(response.Tenant);
        }
        catch (JourneyBackendError)
        {
            throw;
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("GetTenant", err);
        }
    }

    private async Task<PaymentSetupIntentResponse> CreatePaymentSetupIntent(object payload, ForwardContext ctx)
    {
        var slug = SlugOf(payload);
        try
        {
            var request = new Proto.CreatePaymentSetupIntentRequest { Slug = slug };
            if (ctx.IdempotencyKey is not null)
            {
                request.IdempotencyKey = ctx.IdempotencyKey;
            }
            var response = await _journey.CreatePaymentSetupIntentAsync(request, Call(ctx));
            return new PaymentSetupIntentResponse(response.ClientSecret);
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("CreatePaymentSetupIntent", err);
        }
    }

    private async Task<SavePaymentMethodResponse> SavePaymentMethod(object payload, ForwardContext ctx)
    {
        var flat = (JourneyPaymentSavePayload)payload;
        try
        {
            var request = new Proto.SavePaymentMethodRequest
            {
                Slug = flat.Slug,
                PaymentMethodId = flat.PaymentMethodId,
            };
            if (ctx.IdempotencyKey is not null)
            {
                request.IdempotencyKey = ctx.IdempotencyKey;
            }
            var response = await _journey.SavePaymentMethodAsync(request, Call(ctx));
            return new SavePaymentMethodResponse(response.Saved);
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("SavePaymentMethod", err);
        }
    }

    private async Task<UpdateCustomerDetailsResponse> UpdateCustomerDetails(object payload, ForwardContext ctx)
    {
        var flat = (JourneyCustomerDetailsPayload)payload;
        try
        {
            // Only the OPAQUE ctoken_ ref crosses the wire — no billing PII.
            var request = new Proto.UpdateCustomerDetailsRequest
            {
                Slug = flat.Slug,
                ConfirmationTokenId = flat.ConfirmationTokenId,
            };
            if (ctx.IdempotencyKey is not null)
            {
                request.IdempotencyKey = ctx.IdempotencyKey;
            }
            var response = await _journey.UpdateCustomerDetailsAsync(request, Call(ctx));
            return new UpdateCustomerDetailsResponse(response.Updated);
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("UpdateCustomerDetails", err);
        }
    }

    private async Task<BootstrapVerification> ValidateBootstrap(object payload, ForwardContext ctx)
    {
        try
        {
            var response = await _journey.ValidateBootstrapAsync(
                new Proto.ValidateBootstrapRequest(),
                Call(ctx));
            return new BootstrapVerification(
                Subject: response.Subject,
                Jti: response.Jti,
                BoundTenantId: response.BoundTenantId,
                ExpiryUnix: response.ExpiryUnix,
                IssuedAtUnix: response.IssuedAtUnix);
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("ValidateBootstrap", err);
        }
    }

    private async Task<TenantDetail> PatchTenant(object payload, ForwardContext ctx)
    {
        var flat = (JourneyPatchPayload)payload;
        var body = flat.Body;
        var request = new Proto.PatchTenantRequest { Slug = flat.Slug };
        if (body.Name is not null) request.Name = body.Name;
        if (body.Industry is not null) request.Industry = body.Industry;
        if (body.Timezone is not null) request.Timezone = body.Timezone;
        if (body.Currency is not null) request.Currency = body.Currency;
        if (body.Website is not null) request.Website = body.Website;
        if (body.Plan is not null) request.Plan = body.Plan;
        // TKT-316f / ADR-012f: forward the fee fields verbatim. fee_value is
        // now an int64 (long?) with presence; a present 0 is a real value.
        // Ops adds no enum or money validation — core is the sole authority.
        if (body.FeeApplication is not null) request.FeeApplication = body.FeeApplication;
        if (body.FeeKind is not null) request.FeeKind = body.FeeKind;
        if (body.FeeValue is not null) request.FeeValue = body.FeeValue.Value;
        try
        {
            var response = await _journey.PatchTenantAsync(request, Call(ctx));
            if (response.Tenant is null)
            {
                throw new JourneyBackendError(StatusCode.Internal, "PatchTenant: backend returned no tenant");
            }
            return ToRestTenantDetail(response.Tenant);
        }
        catch (JourneyBackendError)
        {
            throw;
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("PatchTenant", err);
        }
    }

    private async Task<TenantStatusResponse> GetStatus(object payload, ForwardContext ctx)
    {
        var slug = SlugOf(payload);
        try
        {
            var response = await _journey.GetStatusAsync(
                new Proto.GetStatusRequest { Slug = slug },
                Call(ctx));
            return new TenantStatusResponse(
                Id: response.Id,
                Slug: response.Slug,
                Status: ToRestStatus(response.Status),
                Steps: response.Steps.Count > 0
                    ? System.Linq.Enumerable.ToList(System.Linq.Enumerable.Select(response.Steps, ToRestStep))
                    : null);
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("GetStatus", err);
        }
    }

    private async Task<CompleteTenantResponse> Complete(object payload, ForwardContext ctx)
    {
        var slug = SlugOf(payload);
        try
        {
            var response = await _journey.CompleteAsync(
                new Proto.CompleteRequest { Slug = slug, IdempotencyKey = ctx.IdempotencyKey ?? string.Empty },
                Call(ctx));
            return new CompleteTenantResponse(
                Id: response.Id,
                Slug: response.Slug,
                Status: ToRestStatus(response.Status));
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("Complete", err);
        }
    }

    private async Task<RetryTenantResponse> Retry(object payload, ForwardContext ctx)
    {
        var slug = SlugOf(payload);
        try
        {
            var response = await _journey.RetryAsync(
                new Proto.RetryRequest { Slug = slug, IdempotencyKey = ctx.IdempotencyKey ?? string.Empty },
                Call(ctx));
            return new RetryTenantResponse(
                Id: response.Id,
                Slug: response.Slug,
                Status: ToRestStatus(response.Status));
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("Retry", err);
        }
    }

    private async Task<CreateInvitationResponse> CreateInvitation(object payload, ForwardContext ctx)
    {
        var flat = (JourneyInvitationPayload)payload;
        var body = flat.Body;
        try
        {
            var response = await _journey.CreateInvitationAsync(
                new Proto.CreateInvitationRequest
                {
                    Slug = flat.Slug,
                    Email = body.Email,
                    Role = body.Role,
                    IdempotencyKey = ctx.IdempotencyKey ?? string.Empty,
                },
                Call(ctx));
            if (response.Invitation is null)
            {
                throw new JourneyBackendError(StatusCode.Internal, "CreateInvitation: backend returned no invitation");
            }
            return new CreateInvitationResponse(ToRestInvitationView(response.Invitation));
        }
        catch (JourneyBackendError)
        {
            throw;
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("CreateInvitation", err);
        }
    }

    private async Task<ListInvitationsResponse> ListInvitations(object payload, ForwardContext ctx)
    {
        var slug = SlugOf(payload);
        try
        {
            var response = await _journey.ListInvitationsAsync(
                new Proto.ListInvitationsRequest { Slug = slug },
                Call(ctx));
            return new ListInvitationsResponse(
                System.Linq.Enumerable.ToList(System.Linq.Enumerable.Select(response.Invitations, ToRestInvitationView)));
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("ListInvitations", err);
        }
    }

    private async Task<AcceptInvitationResponse> AcceptInvitation(object payload, ForwardContext ctx)
    {
        var body = (AcceptInvitationPayload)payload;
        try
        {
            var response = await _journey.AcceptInvitationAsync(
                new Proto.AcceptInvitationRequest
                {
                    Token = body.Token,
                    Email = body.Email,
                    Record = Google.Protobuf.ByteString.CopyFrom(body.Record),
                },
                Call(ctx));
            return new AcceptInvitationResponse(response.TenantId, response.TenantSlug, response.Status);
        }
        catch (Exception err)
        {
            throw ToJourneyBackendError("AcceptInvitation", err);
        }
    }

    public void Dispose()
    {
        _channel?.Dispose();
    }

    // ------------------------------------------------------------------
    // Wire helpers (backends.ts ports)
    // ------------------------------------------------------------------

    private static CallOptions Call(ForwardContext ctx) =>
        new(
            MetadataForJourney(ctx),
            deadline: DateTime.UtcNow.AddMilliseconds(ctx.DeadlineMs));

    /// <summary>
    /// Downstream gRPC metadata for one forwarded call. The bootstrap bearer
    /// is attached when present and omitted entirely when absent (never an
    /// empty header — Core sees as-absent and denies generically).
    /// </summary>
    private static Metadata MetadataForJourney(ForwardContext ctx)
    {
        var metadata = new Metadata { { "x-request-id", ctx.RequestId } };
        if (ctx.Caller.BearerToken is not null)
        {
            metadata.Add("authorization", $"Bearer {EdgeDecode(ctx.Caller.BearerToken)}");
        }
        // TKT-352a / ADR-041 D3: the ops-minted session-bound tenant
        // assertion rides the ops→core hop ONLY when the call site minted
        // it (session-bound tenant-origin journey RPC). Never on HTTP
        // responses; operator legs and anonymous calls carry nothing.
        if (ctx.TenantAssertion is not null)
        {
            metadata.Add(TenantSessionMint.MetadataKey, ctx.TenantAssertion);
        }
        return metadata;
    }

    /// <summary>
    /// Base64 (standard or URL-safe) → UTF-8 JWT string; non-base64 passes
    /// through. Round-trip guard: real base64 re-encodes to itself;
    /// incidental strings decode to binary garbage that must NOT be
    /// forwarded. Verbatim keeps them failing closed downstream instead of
    /// crashing the forward.
    /// </summary>
    private static string EdgeDecode(string bearer)
    {
        var normalized = bearer.Replace('-', '+').Replace('_', '/');
        var padded = normalized + new string('=', (4 - (normalized.Length % 4)) % 4);
        if (padded.Length == 0)
        {
            return bearer;
        }
        foreach (var c in padded)
        {
            var isBase64 = c is >= 'A' and <= 'Z' or >= 'a' and <= 'z' or >= '0' and <= '9' or '+' or '/' or '=';
            if (!isBase64)
            {
                return bearer;
            }
        }
        string decoded;
        try
        {
            decoded = System.Text.Encoding.UTF8.GetString(Convert.FromBase64String(padded));
        }
        catch (FormatException)
        {
            return bearer;
        }
        if (Convert.ToBase64String(System.Text.Encoding.UTF8.GetBytes(decoded)) != padded)
        {
            return bearer;
        }
        return decoded;
    }

    private static JourneyBackendError ToJourneyBackendError(string method, Exception err) =>
        new(
            err is RpcException rpc ? rpc.StatusCode : StatusCode.Unavailable,
            $"{method}: {(err is RpcException rpcEx ? rpcEx.Status.Detail : err.Message)}");

    private static string SlugOf(object payload) =>
        payload is JourneySlugPayload slug
            ? slug.Slug
            : throw new JourneyBackendError(
                StatusCode.Internal,
                "SlugOf: unexpected payload shape");

    private static string ToRestStatus(Proto.TenantStatus statusValue) => statusValue switch
    {
        Proto.TenantStatus.WizardInProgress => "wizard_in_progress",
        Proto.TenantStatus.Provisioning => "provisioning",
        Proto.TenantStatus.Active => "active",
        Proto.TenantStatus.ProvisioningFailed => "provisioning_failed",
        Proto.TenantStatus.Suspended => "suspended",
        Proto.TenantStatus.Deleted => "deleted",
        Proto.TenantStatus.Abandoned => "abandoned",
        Proto.TenantStatus.Pending => "pending",
        Proto.TenantStatus.PendingAccept => "pending_accept",
        Proto.TenantStatus.WaitingForPayment => "waiting_for_payment",
        Proto.TenantStatus.PastDue => "past_due",
        Proto.TenantStatus.PaymentFailed => "payment_failed",
        _ => throw new JourneyBackendError(
            StatusCode.Internal,
            $"mapStatus: unexpected TenantStatus {(int)statusValue}"),
    };

    private static TenantDetail ToRestTenantDetail(Proto.TenantDetail tenant) => new(
        Id: tenant.Id,
        Slug: tenant.Slug,
        Name: tenant.Name,
        Status: ToRestStatus(tenant.Status),
        Plan: tenant.Plan,
        Industry: EmptyToNull(tenant.Industry),
        Timezone: EmptyToNull(tenant.Timezone),
        Currency: EmptyToNull(tenant.Currency),
        Website: EmptyToNull(tenant.Website),
        SchemaName: tenant.SchemaName,
        CreatedAt: tenant.CreatedAt is not null ? TimestampToIso(tenant.CreatedAt) : string.Empty,
        UpdatedAt: tenant.UpdatedAt is not null ? TimestampToIso(tenant.UpdatedAt) : string.Empty,
        // Mask-only hop: presence only; raw id never decodes here.
        SubscriptionPresent: tenant.HasSubscriptionPresent ? tenant.SubscriptionPresent : (bool?)null,
        PaymentMethodPresent: tenant.HasPaymentMethodPresent ? tenant.PaymentMethodPresent : (bool?)null,
        // TKT-316f / ADR-012f: core emits int64 integer minor units (0 for a
        // no-fee tenant); decode verbatim — no ops-side reinterpretation, no
        // currency formatting (percent is hundredths, not a money amount).
        FeeApplication: tenant.FeeApplication,
        FeeKind: tenant.FeeKind,
        FeeValue: tenant.FeeValue);

    private static ProvisioningStep ToRestStep(Proto.ProvisioningStep step) => new(
        Name: step.Name,
        Status: step.Status,
        Error: EmptyToNull(step.Error));

    private static InvitationView ToRestInvitationView(Proto.InvitationView view) => new(
        Id: view.Id,
        Email: view.Email,
        Role: view.Role,
        Status: view.Status,
        ExpiresAt: view.ExpiresAt is not null ? TimestampToIso(view.ExpiresAt) : string.Empty,
        CreatedAt: view.CreatedAt is not null ? TimestampToIso(view.CreatedAt) : string.Empty);

    /// <summary>
    /// Proto Timestamp → ISO-8601 string (toISOString shape). Absent stays
    /// absent (the caller maps null to the frozen '' semantics).
    /// </summary>
    private static string TimestampToIso(Timestamp value) =>
        value.ToDateTime().ToString("yyyy-MM-ddTHH:mm:ss.fff'Z'", CultureInfo.InvariantCulture);

    private static string? EmptyToNull(string value) => value.Length == 0 ? null : value;
}
