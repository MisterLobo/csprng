// CatalogAdminEndpoints.cs — the market-catalog authoring Save edge (TKT-316q)
//
// The thin ops→core hop for ADR-041f D4's SaveOverrides: the tenant admin
// authors the marketplace catalogue override batch in the admin edge; the
// edge forwards it server-side to core as one all-at-once, all-or-nothing
// commit. Tenancy is decided once at core (the row from public.tenants,
// tid byte-compare + slug ordinal compare + b2.org_admin membership) —
// never re-read at the edge. Ops owns no domain here: no amounts are
// interpreted, no floor is enforced, no Stripe call exists on this path.
//
// Thin-endpoint discipline (the journey siblings'): validate input at the
// boundary (400 validation_failed), resolve request context (request id,
// caller, session-bound tenant assertion minted at this seam exactly as
// MetadataForJourney does), delegate everything else to the gRPC backend.
//
// Status mapping (pinned, TKT-316q / ADR-041f):
//   200 OK                 — gRPC OK, accepted=true ("auction_shape_v1"); the
//                            body carries the SaveOverridesResponse projection
//                            (accepted + snapshot_id + refusal_class + failed_rung
//                            + policy_version) in-band — empty strings on accept
//   409 Conflict           — accepted=false, refusal_class=snapshot_mismatch
//                            (bare code+message+request_id; never the payload)
//   422 UnprocessableEntity— accepted=false, refusal_class=floor_escalation|shape_check
//                            (code carries the refusal class; SaveOverridesResponse populated;
//                            failed_rung rides through verbatim — empty string otherwise)
//   404 NotFound           — gRPC non-OK with code Unauthenticated, or in-band
//                            subject_rejected (generic denial, never a slug-shape oracle)
//   503 ServiceUnavailable — override_insert_failed|outbox_insert_failed|unknown
//                            refusal class|any other gRPC failure (upstream outage);
//                            anything not named above collapses here
//
// Idempotency-Key: the HTTP header rides the ops→core hop verbatim TWICE, by
// design: (a) as the BINARY metadata key `idempotency-key-bin` (raw bytes, never
// parsed, never logged) — the in-flight C-2a design, preserved; and (b) as the
// request proto's `bytes idempotency_key = 4` field (TKT-316q Scope item 2 pin /
// pin I) — both pass-through, never parsed, never logged.
// Assertion: `x-tenant-assertion` minted once per forward at this seam — never
// regenerated, never logged, never on HTTP responses.

using System;
using System.Collections.Generic;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using Google.Protobuf;
using Grpc.Core;
using Grpc.Net.Client;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Microsoft.Extensions.Logging;
using Proto = global::Csprng.CatalogAdmin.V1;

namespace CsPrng.Ops.TenantJourney;

/// <summary>
/// One authored override tuple (the wire shape of proto OverrideItem).
/// Currency is byte-exact ISO 4217 alpha-3; interval ∈ {month, year};
/// unit_amount_minor fits the INTEGER cell 0..2147483647.
/// </summary>
public sealed record OverrideItem(string RungKey, string Interval, long UnitAmountMinor, string Currency);

/// <summary>
/// The Save verdict. Custom struct (pinned): accepted=false carries the
/// refusal class and (for per-item refusals) the failing rung key; the
/// policy literal bound to the authored rows rides on every verdict.
/// </summary>
public readonly struct SaveOverridesResult
{
    public bool Accepted { get; }
    public string RefusalClass { get; }
    public string? FailedRung { get; }
    public string PolicyVersion { get; }

    public SaveOverridesResult(bool accepted, string refusalClass, string? failedRung, string policyVersion)
    {
        Accepted = accepted;
        RefusalClass = refusalClass ?? string.Empty;
        FailedRung = failedRung;
        PolicyVersion = policyVersion ?? string.Empty;
    }
}

/// <summary>
/// The market-catalog seam: one Save call per authored batch. The
/// production adapter (CatalogAdminGrpcBackend) rides the gitignored
/// Grpc.Tools client stubs; test venues replace it wholesale
/// (RemoveAll + AddSingleton stub), per the journey precedent.
/// </summary>
public interface ICatalogAdminBackend
{
    /// <summary>
    /// Commits one override batch. <paramref name="idempotencyKey"/> is the
    /// caller's raw idempotency material — passed through verbatim, never
    /// parsed, never logged, never echoed.
    /// </summary>
    /// <param name="cancellationToken">Caller abort token (forwarded from the HTTP request).</param>
    /// <param name="slug">Tenant slug (route parameter, already validated).</param>
    /// <param name="snapshotID">Caller-minted snapshot identity (validated v4 UUID).</param>
    /// <param name="items">The authored override tuples (validated non-empty).</param>
    /// <param name="idempotencyKey">Raw idempotency-key header value, or null when absent.</param>
    /// <param name="ctx">
    /// Forward context (request id + assertion). Defaults to null; production
    /// callers always pass it so the downstream hop carries correlation +
    /// the session-bound tenant assertion. Trailing optional parameter keeps
    /// the pinned call shape source-compatible.
    /// </param>
    Task<SaveOverridesResult> SaveOverrides(
        CancellationToken cancellationToken,
        string slug,
        string snapshotID,
        IReadOnlyList<OverrideItem> items,
        string? idempotencyKey,
        ForwardContext? ctx = null);
}

/// <summary>CatalogAdmin backend options (mirrors the journey chain: CATALOG_ADMIN_GRPC_URL → TENANT_JOURNEY_GRPC_URL → CORE_GRPC_URL → mesh default).</summary>
public sealed record CatalogAdminOptions
{
    /// <summary>Core CatalogAdmin gRPC endpoint (default localhost:50051, the mesh-internal core port — the proto's trust boundary).</summary>
    public required string CoreGrpcUrl { get; init; }

    /// <summary>Builds the options from environment variables with a mesh-internal default.</summary>
    public static CatalogAdminOptions FromEnvironment() => new()
    {
        CoreGrpcUrl =
            Environment.GetEnvironmentVariable("CATALOG_ADMIN_GRPC_URL")
            ?? Environment.GetEnvironmentVariable("TENANT_JOURNEY_GRPC_URL")
            ?? Environment.GetEnvironmentVariable("CORE_GRPC_URL")
            ?? "localhost:50051",
    };
}

/// <summary>
/// Production adapter: GrpcChannel-per-process (lazy — no connection until
/// the first call) over the mesh-internal insecure channel, exactly the
/// TenantJourneyGrpcBackend construction pattern. The bootstrap bearer is
/// not forwarded (the session-bound tenant assertion is the credential);
/// the idempotency key rides binary metadata verbatim (and, per pin I, the
/// request proto's bytes idempotency_key = 4); the token value is never
/// logged.
/// </summary>
public sealed class CatalogAdminGrpcBackend : ICatalogAdminBackend, IDisposable
{
    /// <summary>Downstream metadata key for the raw idempotency bytes (binary metadata, `-bin` suffix required by gRPC).</summary>
    public const string IdempotencyKeyBinMetadataKey = "idempotency-key-bin";

    private readonly ILogger<CatalogAdminGrpcBackend> _logger;
    private readonly GrpcChannel _channel;
    private readonly Proto.CatalogAdminService.CatalogAdminServiceClient _client;

    public CatalogAdminGrpcBackend(CatalogAdminOptions options, ILogger<CatalogAdminGrpcBackend> logger)
    {
        _logger = logger;
        _logger.LogInformation("CatalogAdmin backend target: {Target}", options.CoreGrpcUrl);
        _channel = GrpcChannel.ForAddress($"http://{options.CoreGrpcUrl}");
        _client = new Proto.CatalogAdminService.CatalogAdminServiceClient(_channel);
    }

    /// <summary>
    /// The exact outbound metadata for one Save call. Public so the task
    /// pins the binary-key discipline (idempotency-key-bin carries the raw
    /// bytes verbatim) with a deterministic unit assertion — never the
    /// network.
    /// </summary>
    public static Metadata BuildOutboundMetadata(
        string? requestId,
        string? tenantAssertion,
        string? idempotencyKey)
    {
        var metadata = new Metadata();
        if (!string.IsNullOrEmpty(requestId))
        {
            metadata.Add("x-request-id", requestId);
        }
        if (tenantAssertion is not null)
        {
            // TKT-352a / ADR-041 D3: the ops-minted session-bound tenant
            // assertion rides the ops→core hop ONLY when the call site minted
            // it. Never regenerated here, never logged.
            metadata.Add(TenantSessionMint.MetadataKey, tenantAssertion);
        }
        if (idempotencyKey is not null)
        {
            // Raw bytes, verbatim — never parsed, never logged. The key is
            // opaque header material; the edge treats it as raw bytes only.
            metadata.Add(IdempotencyKeyBinMetadataKey, Encoding.UTF8.GetBytes(idempotencyKey));
        }
        return metadata;
    }

    /// <summary>
    /// The exact outbound request for one Save call. Public so the binary
    /// idempotency-key discipline (bytes idempotency_key = 4 per C-2a / pin I) can be
    /// asserted with a deterministic unit test — never the network. The key
    /// rides verbatim: raw bytes, never parsed, never logged.
    /// </summary>
    public static Proto.SaveOverridesRequest BuildSaveRequest(
        string slug,
        string snapshotID,
        IReadOnlyList<OverrideItem> items,
        string? idempotencyKey)
    {
        var request = new Proto.SaveOverridesRequest
        {
            TenantSlug = slug,
            SnapshotId = snapshotID,
        };
        foreach (var item in items)
        {
            request.Items.Add(new Proto.OverrideItem
            {
                RungKey = item.RungKey,
                Interval = item.Interval,
                UnitAmountMinor = item.UnitAmountMinor,
                Currency = item.Currency,
            });
        }
        if (idempotencyKey is not null)
        {
            request.IdempotencyKey = ByteString.CopyFrom(Encoding.UTF8.GetBytes(idempotencyKey));
        }
        return request;
    }

    public async Task<SaveOverridesResult> SaveOverrides(
        CancellationToken cancellationToken,
        string slug,
        string snapshotID,
        IReadOnlyList<OverrideItem> items,
        string? idempotencyKey,
        ForwardContext? ctx = null)
    {
        var request = BuildSaveRequest(slug, snapshotID, items, idempotencyKey);

        var callOptions = new CallOptions(
            BuildOutboundMetadata(ctx?.RequestId, ctx?.TenantAssertion, idempotencyKey),
            deadline: DateTime.UtcNow.AddMilliseconds(ctx?.DeadlineMs ?? TenantJourneyService.ForwardDeadlineMs),
            cancellationToken: cancellationToken);

        var response = await _client.SaveOverridesAsync(request, callOptions).ConfigureAwait(false);
        return new SaveOverridesResult(
            response.Accepted,
            response.RefusalClass,
            string.IsNullOrEmpty(response.FailedRung) ? null : response.FailedRung,
            response.PolicyVersion);
    }

    public void Dispose()
    {
        _channel?.Dispose();
    }
}

/// <summary>
/// Success body (200): the SaveOverridesResponse projection in-band — accepted,
/// the echoed snapshot identity, the verdict fields (empty strings on accept).
/// The client reads the verdict from the body, never from the status alone.
/// </summary>
public sealed record CatalogSaveAcceptedResponse(
    [property: JsonPropertyName("accepted")] bool Accepted,
    [property: JsonPropertyName("snapshot_id")] string SnapshotId,
    [property: JsonPropertyName("refusal_class")] string RefusalClass,
    [property: JsonPropertyName("failed_rung")] string FailedRung,
    [property: JsonPropertyName("policy_version")] string PolicyVersion);

/// <summary>
/// Refusal body (422, floor_escalation|shape_check): the refusal class in
/// `code`, the fixed `validation failed` message, the request id, and the
/// SaveOverridesResponse fields populated. `failed_rung` rides through
/// verbatim — the empty string when core reported no failing rung (never
/// an omitted key, never a guessed value).
/// </summary>
public sealed record CatalogSaveRefusalResponse(
    [property: JsonPropertyName("code")] string Code,
    [property: JsonPropertyName("message")] string Message,
    [property: JsonPropertyName("request_id")] string RequestId,
    [property: JsonPropertyName("accepted")] bool Accepted,
    [property: JsonPropertyName("snapshot_id")] string SnapshotId,
    [property: JsonPropertyName("refusal_class")] string RefusalClass,
    [property: JsonPropertyName("failed_rung")] string FailedRung,
    [property: JsonPropertyName("policy_version")] string PolicyVersion);

/// <summary>409 body (snapshot_mismatch): bare — code + message only, never the SaveOverridesResponse payload.</summary>
public sealed record CatalogSaveSnapshotMismatchResponse(
    [property: JsonPropertyName("code")] string Code,
    [property: JsonPropertyName("message")] string Message,
    [property: JsonPropertyName("request_id")] string RequestId);

/// <summary>The boundary validation failure (400): the frozen ErrorEnvelope shape, fixed `validation_failed` literal.</summary>
public sealed record CatalogSaveValidationFailure(string Code, string Message);

/// <summary>
/// DI + mapping for the market-catalog Save endpoint (TKT-316q). One
/// static class: registration (AddCatalogAdmin) and the route mapper
/// (MapCatalogAdminEndpoints). TryAddSingleton per seam — test venues
/// replace via RemoveAll + AddSingleton.
/// </summary>
public static class CatalogAdminEndpoints
{
    /// <summary>
    /// Registers the catalog-admin surface: the gRPC backend behind the
    /// ICatalogAdminBackend seam (TryAddSingleton — test venues swap
    /// wholesale). No other seams are touched.
    /// </summary>
    public static IServiceCollection AddCatalogAdmin(this IServiceCollection services)
    {
        services.AddSingleton(CatalogAdminOptions.FromEnvironment());
        services.TryAddSingleton<ICatalogAdminBackend, CatalogAdminGrpcBackend>();
        return services;
    }

    /// <summary>Maps POST /v1/tenants/{slug}/market-catalog/save.</summary>
    public static IEndpointRouteBuilder MapCatalogAdminEndpoints(this IEndpointRouteBuilder endpoints)
    {
        endpoints.MapPost("/v1/tenants/{slug}/market-catalog/save", Save);
        return endpoints;
    }

    // -- context / envelope helpers (journey siblings' patterns) ----------

    private static string RequestIdOf(HttpContext context)
    {
        var requestId = context.Request.Headers["x-request-id"].ToString().Trim();
        return string.IsNullOrEmpty(requestId) ? Guid.NewGuid().ToString() : requestId;
    }

    private static string? Header(HttpContext context, string name)
    {
        var value = context.Request.Headers[name].ToString();
        return string.IsNullOrEmpty(value) ? null : value;
    }

    private static AdminSessionEntry? SessionOf(HttpContext context) =>
        context.Items.TryGetValue(AdminEdgeEndpoints.AdminSessionItemKey, out var raw)
        && raw is AdminSessionEntry session
            ? session
            : null;

    private static IResult FailValidation(string requestId) =>
        Results.Json(
            new ErrorEnvelope("validation_failed", "validation failed", requestId),
            statusCode: StatusCodes.Status400BadRequest);

    private static IResult UpstreamUnavailable(string requestId) =>
        Results.Json(
            new ErrorEnvelope("upstream_unavailable", "upstream unavailable", requestId),
            statusCode: StatusCodes.Status503ServiceUnavailable);

    private static IResult Generic404() =>
        new RawBodyResult(StatusCodes.Status404NotFound, TenantJourneyService.Generic404Body, TenantJourneyService.Generic404ContentType);

    /// <summary>
    /// The one outbound mint at this seam (never regenerated downstream,
    /// never logged): session + tenant origin → MaybeMintAssertion.
    /// Operator legs and anonymous calls mint nothing.
    /// </summary>
    private static ForwardContext ForwardContextFor(HttpContext context, string requestId, string? idempotencyKey)
    {
        var authorization = context.Request.Headers.Authorization.ToString();
        var caller = CallerContexts.ExtractBearerToken(
            string.IsNullOrEmpty(authorization) ? null : authorization);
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

    /// <summary>
    /// Reads the JSON body WITHOUT the framework's content-type check. A
    /// missing, empty, or malformed body is null → the handler's shape
    /// denial (400 validation_failed).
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

    // -- boundary validation (fail-closed, pinned literals) ----------------

    private static readonly Regex SlugPattern = new(
        "^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$",
        RegexOptions.CultureInvariant);

    /// <summary>Byte-exact slug grammar (pinned): lowercase DNS-class; the literal `platform` is refused.</summary>
    private static bool IsValidSlug(string? slug) =>
        !string.IsNullOrEmpty(slug)
        && slug.Length <= 63
        && SlugPattern.IsMatch(slug)
        && !string.Equals(slug, "platform", StringComparison.Ordinal);

    private static bool TryParseV4Uuid(string? value, out string canonical)
    {
        canonical = string.Empty;
        if (string.IsNullOrEmpty(value) || !Guid.TryParse(value, out var parsed))
        {
            return false;
        }
        var d = parsed.ToString("d");
        // Version nibble must be 4 and the variant nibble 8/9/a/b (RFC 4122).
        if (d[14] != '4' || (d[19] != '8' && d[19] != '9' && d[19] != 'a' && d[19] != 'b' && d[19] != 'A' && d[19] != 'B'))
        {
            return false;
        }
        return true;
    }

    private static bool TryGetString(JsonElement obj, string name, out string? value)
    {
        value = null;
        if (!obj.TryGetProperty(name, out var element) || element.ValueKind != JsonValueKind.String)
        {
            return false;
        }
        value = element.GetString();
        return true;
    }

    /// <summary>
    /// Validates the Save body (pinned bounds): object; snapshot_id a v4
    /// UUID; items a non-empty array of { rung_key (non-empty string),
    /// interval ∈ {month, year}, currency "USD" byte-exact,
    /// unit_amount_minor integer 0..2147483647 }. Unknown keys at either
    /// level are refused (fail-closed).
    /// </summary>
    private static CatalogSaveValidationFailure? ValidateSave(
        JsonElement body,
        out string? snapshotId,
        out List<OverrideItem> items)
    {
        snapshotId = null;
        items = new List<OverrideItem>();

        if (body.ValueKind != JsonValueKind.Object)
        {
            return new CatalogSaveValidationFailure("validation_failed", "validation failed");
        }

        foreach (var property in body.EnumerateObject())
        {
            if (property.Name is not ("snapshot_id" or "items"))
            {
                return new CatalogSaveValidationFailure("validation_failed", "validation failed");
            }
        }

        if (!TryGetString(body, "snapshot_id", out var snapshotElement) || !TryParseV4Uuid(snapshotElement, out _))
        {
            return new CatalogSaveValidationFailure("validation_failed", "validation failed");
        }
        snapshotId = snapshotElement;

        if (!body.TryGetProperty("items", out var itemsElement) || itemsElement.ValueKind != JsonValueKind.Array)
        {
            return new CatalogSaveValidationFailure("validation_failed", "validation failed");
        }

        var count = itemsElement.GetArrayLength();
        if (count == 0)
        {
            return new CatalogSaveValidationFailure("validation_failed", "validation failed");
        }

        foreach (var itemElement in itemsElement.EnumerateArray())
        {
            if (itemElement.ValueKind != JsonValueKind.Object)
            {
                return new CatalogSaveValidationFailure("validation_failed", "validation failed");
            }
            foreach (var property in itemElement.EnumerateObject())
            {
                if (property.Name is not ("rung_key" or "interval" or "unit_amount_minor" or "currency"))
                {
                    return new CatalogSaveValidationFailure("validation_failed", "validation failed");
                }
            }

            if (!TryGetString(itemElement, "rung_key", out var rungKey)
                || string.IsNullOrWhiteSpace(rungKey))
            {
                return new CatalogSaveValidationFailure("validation_failed", "validation failed");
            }

            if (!TryGetString(itemElement, "interval", out var interval)
                || (!string.Equals(interval, "month", StringComparison.Ordinal)
                    && !string.Equals(interval, "year", StringComparison.Ordinal)))
            {
                return new CatalogSaveValidationFailure("validation_failed", "validation failed");
            }

            if (!TryGetString(itemElement, "currency", out var currency)
                || !string.Equals(currency, "USD", StringComparison.Ordinal))
            {
                return new CatalogSaveValidationFailure("validation_failed", "validation failed");
            }

            if (!itemElement.TryGetProperty("unit_amount_minor", out var amountElement)
                || amountElement.ValueKind != JsonValueKind.Number
                || !amountElement.TryGetInt64(out var unitAmountMinor)
                || unitAmountMinor < 0
                || unitAmountMinor > 2147483647)
            {
                return new CatalogSaveValidationFailure("validation_failed", "validation failed");
            }

            items.Add(new OverrideItem(rungKey!, interval!, unitAmountMinor, currency!));
        }

        return null;
    }

    // -- the endpoint -------------------------------------------------------

    private static async Task<IResult> Save(
        HttpContext context,
        string slug,
        ICatalogAdminBackend backend,
        IAdminJourneyAuditSink audit,
        AdminEdgeOptions edgeOptions,
        ILoggerFactory loggerFactory)
    {
        var logger = loggerFactory.CreateLogger("CatalogAdmin.Save");
        var requestId = RequestIdOf(context);

        if (!IsValidSlug(slug))
        {
            return FailValidation(requestId);
        }
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "CatalogSave"))
        {
            return Generic404();
        }

        var body = await ReadBodyAsync(context);
        if (body is null)
        {
            return FailValidation(requestId);
        }

        var failure = ValidateSave(body.Value, out var snapshotId, out var items);
        if (failure is not null)
        {
            // Mask-only refusal row: never the envelope body, never field values.
            logger.LogInformation(
                "CatalogSave rejected at boundary: request_id={RequestId} outcome=validation_failed",
                requestId);
            return FailValidation(requestId);
        }

        // Idempotency key rides the context verbatim — forwarded, never inspected, never logged.
        var ctx = ForwardContextFor(context, requestId, Header(context, "Idempotency-Key"));
        SaveOverridesResult result;
        try
        {
            result = await backend.SaveOverrides(
                context.RequestAborted,
                slug,
                snapshotId!,
                items,
                ctx.IdempotencyKey,
                ctx);
        }
        catch (RpcException rpc)
        {
            // Any non-OK gRPC response collapses per the pinned table; the
            // detail text is never logged or echoed.
            logger.LogWarning(
                "CatalogSave upstream failure: request_id={RequestId} grpc_code={GrpcCode}",
                requestId,
                rpc.StatusCode);
            return rpc.StatusCode switch
            {
                // gRPC status is reserved for the transport/authn/authz plane;
                // the assertion-denial shape is the ONE generic denial. Every
                // other code (incl. InvalidArgument) collapses to 503 — the
                // pinned mapping admits only 400/404/409/422/503.
                StatusCode.Unauthenticated => Generic404(),
                _ => UpstreamUnavailable(requestId),
            };
        }
        catch (Exception err)
        {
            logger.LogWarning(
                "CatalogSave upstream failure: request_id={RequestId} exception={ExceptionType}",
                requestId,
                err.GetType().Name);
            return UpstreamUnavailable(requestId);
        }

        Audit(context, edgeOptions, audit, "CatalogSave", $"slug={slug}");

        if (result.Accepted)
        {
            logger.LogInformation(
                "CatalogSave committed: request_id={RequestId} item_count={ItemCount}",
                requestId,
                items.Count);
            return Results.Json(
                new CatalogSaveAcceptedResponse(
                    result.Accepted,
                    snapshotId!,
                    result.RefusalClass,
                    result.FailedRung ?? string.Empty,
                    result.PolicyVersion),
                statusCode: StatusCodes.Status200OK);
        }

        var refusal = result.RefusalClass;
        logger.LogInformation(
            "CatalogSave refused: request_id={RequestId} refusal_class={RefusalClass}",
            requestId,
            refusal);

        switch (refusal)
        {
            case "floor_escalation":
            case "shape_check":
                return Results.Json(
                    new CatalogSaveRefusalResponse(
                        Code: refusal,
                        Message: "validation failed",
                        RequestId: requestId,
                        Accepted: false,
                        SnapshotId: snapshotId!,
                        RefusalClass: refusal,
                        FailedRung: result.FailedRung ?? string.Empty,
                        PolicyVersion: result.PolicyVersion),
                    statusCode: StatusCodes.Status422UnprocessableEntity);
            case "snapshot_mismatch":
                return Results.Json(
                    new CatalogSaveSnapshotMismatchResponse(refusal, "snapshot mismatch", requestId),
                    statusCode: StatusCodes.Status409Conflict);
            case "subject_rejected":
                // Never a slug-shape or identity oracle: the ONE generic denial.
                return Generic404();
            case "override_insert_failed":
            case "outbox_insert_failed":
                return UpstreamUnavailable(requestId);
            default:
                // Unknown refusal class never masquerades as valid — collapse.
                return UpstreamUnavailable(requestId);
        }
    }

    /// <summary>
    /// D6(f)-class per-identity audit row: origin + identity class; the
    /// detail carries the slug only — never a snapshot id, never a key.
    /// Fire-and-forget.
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
}
