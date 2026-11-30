// MarketWrapEndpoints.cs — the tenant market restricted-key wrap absorber (TKT-316r)
//
// The thin ops→core hop for the browser-side envelope wrap wire: the
// admin paste ceremony encrypts the restricted key against the TENANT'S
// Transit-managed market KEK public half (kek/market/v{n}); the ops edge
// serves (a) the public half read and (b) the opaque-cell absorber. Ops
// owns NO domain here: no plaintext is ever accepted, inspected, or
// logged; ciphertext bytes pass through verbatim; tenancy is decided once
// at core (the row from public.tenants, tid byte-compare + slug ordinal
// compare + b2.org_admin membership) — never re-read at the edge.
//
// Thin-endpoint discipline (the journey siblings'): validate input at the
// boundary (400 validation_failed), resolve request context (request id,
// caller, session-bound tenant assertion minted at THIS seam exactly as
// the siblings mint it), delegate everything else to the gRPC backend.
//
// Status mapping (pinned, TKT-316r / ADR-041f):
//   200 OK                 — gRPC OK. POST body is `{wrapped: true, wrap_kid: <echo>}`;
//                            GET returns the response DER bytes verbatim
//                            (application/octet-stream) — never re-serialized,
//                            never logged.
//   400 BadRequest         — boundary validation (`validation_failed`, the
//                            sibling's frozen ErrorEnvelope, byte-exact)
//   404 NotFound           — the edge assertion gate (RequireMatchingTenant)
//                            refuses, or gRPC Unauthenticated (sibling
//                            Generic404-class, byte-identical body)
//   503 ServiceUnavailable — any other gRPC failure or backend exception
//                            (anything not named above collapses here;
//                            the upstream never leaks its class)
//   422/409                — DO NOT EXIST on this wire (never emitted)
//
// Assertion: `x-tenant-assertion` minted once per forward at this seam —
// never regenerated, never logged, never on HTTP responses. The wrap
// wire carries NO idempotency key (the backstop is the cell's composite
// PRIMARY KEY at core; a re-paste overwrites byte-for-byte). No audit
// hook rides this surface (the only identity reference is the protocol
// class named at registration, below).

using System;
using System.Collections.Generic;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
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
/// The 200 body of POST /market-wrap — `{wrapped: true, wrap_kid: <echo>}`.
/// `wrap_kid` echoes the full kid the backend committed (the RPC response
/// field's exact spelling); nothing else rides the body (no tid, no other cell).
/// The verdict is carried by HTTP status alone on this wire; there is no
/// in-band class set (nothing on this wire can raise a floor/shape or
/// snapshot verdict).
/// </summary>
public sealed record MarketWrapAcceptedResponse(
    [property: JsonPropertyName("wrapped")] bool Wrapped,
    [property: JsonPropertyName("wrap_kid")] string WrapKid);

/// <summary>The store verdict (200-class only; every failure is a gRPC/HTTP status, never an in-band class).</summary>
public readonly struct MarketWrapStoreResult
{
    public bool Stored { get; }
    public string WrapKid { get; }

    public MarketWrapStoreResult(bool stored, string wrapKid)
    {
        Stored = stored;
        WrapKid = wrapKid ?? string.Empty;
    }
}

/// <summary>
/// The pubkey seam: one Transit PUBLIC-half read per call. The
/// production adapter (MarketWrapGrpcBackend) rides the gitignored
/// Grpc.Tools client stubs for CatalogAdminService.ExportMarketPubkey;
/// test venues replace it wholesale (RemoveAll + AddSingleton), per the
/// journey precedent.
/// </summary>
public interface IPubkeyBackend
{
    /// <summary>
    /// Reads the public half of the tenant's market KEK. <paramref name="slug"/>
    /// is the route parameter (already validated); the returned bytes ride the
    /// HTTP response verbatim — never re-serialized, never logged.
    /// </summary>
    Task<byte[]> ExportMarketPubkey(
        CancellationToken cancellationToken,
        string slug,
        ForwardContext? ctx = null);
}

/// <summary>
/// The absorber seam: one opaque-cell upsert per call. The production
/// adapter rides CatalogAdminService.StoreMarketWrap; test venues
/// replace it wholesale (RemoveAll + AddSingleton).
/// </summary>
public interface IMarketWrapBackend
{
    /// <summary>
    /// Stores the opaque wrap cell. <paramref name="ct"/> is the
    /// browser-wrapped ciphertext (a direct RSA-OAEP-SHA256 wrap of the
    /// restricted-key plaintext against the Transit exported public half;
    /// user ruling 2026-11-18), never inspected; <paramref name="wrapKid"/>
    /// is the caller-minted full kid. Re-posting the same (tid, wrap_kid)
    /// overwrites byte-for-byte at core. No nonce rides this wire — OAEP is
    /// randomized, so every paste yields a fresh ct by construction.
    /// </summary>
    Task<MarketWrapStoreResult> StoreMarketWrap(
        CancellationToken cancellationToken,
        string slug,
        string wrapKid,
        byte[] ct,
        ForwardContext? ctx = null);
}

/// <summary>Market-wrap backend options (mirrors the sibling chain: MARKET_WRAP_GRPC_URL → TENANT_JOURNEY_GRPC_URL → CORE_GRPC_URL → mesh default).</summary>
public sealed record MarketWrapOptions
{
    /// <summary>Core CatalogAdmin gRPC endpoint (default localhost:50051, the mesh-internal core port — the proto's trust boundary).</summary>
    public required string CoreGrpcUrl { get; init; }

    /// <summary>Builds the options from environment variables with a mesh-internal default.</summary>
    public static MarketWrapOptions FromEnvironment() => new()
    {
        CoreGrpcUrl =
            Environment.GetEnvironmentVariable("MARKET_WRAP_GRPC_URL")
            ?? Environment.GetEnvironmentVariable("TENANT_JOURNEY_GRPC_URL")
            ?? Environment.GetEnvironmentVariable("CORE_GRPC_URL")
            ?? "localhost:50051",
    };
}

/// <summary>
/// Production adapter: GrpcChannel-per-process (lazy — no connection until
/// the first call) over the mesh-internal insecure channel, exactly the
/// sibling's construction pattern. The bootstrap bearer is not forwarded
/// (the session-bound tenant assertion is the credential); no idempotency
/// key rides this wire. The token value is never logged.
/// </summary>
public sealed class MarketWrapGrpcBackend : IPubkeyBackend, IMarketWrapBackend, IDisposable
{
    private readonly ILogger<MarketWrapGrpcBackend> _logger;
    private readonly GrpcChannel _channel;
    private readonly Proto.CatalogAdminService.CatalogAdminServiceClient _client;

    public MarketWrapGrpcBackend(MarketWrapOptions options, ILogger<MarketWrapGrpcBackend> logger)
    {
        _logger = logger;
        _logger.LogInformation("MarketWrap backend target: {Target}", options.CoreGrpcUrl);
        _channel = GrpcChannel.ForAddress($"http://{options.CoreGrpcUrl}");
        _client = new Proto.CatalogAdminService.CatalogAdminServiceClient(_channel);
    }

    /// <summary>
    /// The exact outbound metadata for one wrap call: request id (when
    /// present) + the session-bound tenant assertion (when minted at the
    /// seam). No idempotency-key binary metadata exists on this wire.
    /// </summary>
    public static Metadata BuildOutboundMetadata(string? requestId, string? tenantAssertion)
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
        return metadata;
    }

    /// <summary>The exact outbound pubkey request (slug only — tenancy is row-resolved at core).</summary>
    public static Proto.ExportMarketPubkeyRequest BuildExportRequest(string slug) =>
        new() { TenantSlug = slug };

    /// <summary>The exact outbound store request (slug, kid, ct; scope stays the server's constant).</summary>
    public static Proto.StoreMarketWrapRequest BuildStoreRequest(string slug, string wrapKid, byte[] ct) =>
        new()
        {
            TenantSlug = slug,
            WrapKid = wrapKid,
            Ct = Google.Protobuf.ByteString.CopyFrom(ct),
        };

    public async Task<byte[]> ExportMarketPubkey(
        CancellationToken cancellationToken,
        string slug,
        ForwardContext? ctx = null)
    {
        var callOptions = new CallOptions(
            BuildOutboundMetadata(ctx?.RequestId, ctx?.TenantAssertion),
            deadline: DateTime.UtcNow.AddMilliseconds(ctx?.DeadlineMs ?? TenantJourneyService.ForwardDeadlineMs),
            cancellationToken: cancellationToken);

        var response = await _client
            .ExportMarketPubkeyAsync(BuildExportRequest(slug), callOptions)
            .ConfigureAwait(false);
        // The DER bytes ride the wire verbatim — never re-serialized,
        // never logged.
        return response.PublicKeyDer.ToByteArray();
    }

    public async Task<MarketWrapStoreResult> StoreMarketWrap(
        CancellationToken cancellationToken,
        string slug,
        string wrapKid,
        byte[] ct,
        ForwardContext? ctx = null)
    {
        var callOptions = new CallOptions(
            BuildOutboundMetadata(ctx?.RequestId, ctx?.TenantAssertion),
            deadline: DateTime.UtcNow.AddMilliseconds(ctx?.DeadlineMs ?? TenantJourneyService.ForwardDeadlineMs),
            cancellationToken: cancellationToken);

        var response = await _client
            .StoreMarketWrapAsync(BuildStoreRequest(slug, wrapKid, ct), callOptions)
            .ConfigureAwait(false);
        return new MarketWrapStoreResult(response.Stored, response.WrapKid);
    }

    public void Dispose()
    {
        _channel?.Dispose();
    }
}

/// <summary>
/// Emits a raw byte body verbatim with a pinned content type and the
/// pinned status (200) — the pubkey route's response carrier. The bytes
/// are exactly what core returned; nothing re-serializes them.
/// </summary>
internal sealed class RawBytesResult : Microsoft.AspNetCore.Http.IResult
{
    private readonly byte[] _body;
    private readonly string _contentType;

    public RawBytesResult(byte[] body, string contentType)
    {
        _body = body;
        _contentType = contentType;
    }

    public async Task ExecuteAsync(Microsoft.AspNetCore.Http.HttpContext httpContext)
    {
        httpContext.Response.StatusCode = StatusCodes.Status200OK;
        httpContext.Response.ContentType = _contentType;
        await httpContext.Response.Body.WriteAsync(_body).ConfigureAwait(false);
    }
}

/// <summary>
/// DI + mapping for the market-wrap absorber routes (TKT-316r). One
/// static class: registration (AddMarketWrap) and the route mapper
/// (MapMarketWrapEndpoints). The protocol identity class at registration
/// is the tenant-admin origin (session-bound tenant-origin forwards) —
/// no per-call audit hook rides this surface, by pin.
/// </summary>
public static class MarketWrapEndpoints
{
    /// <summary>
    /// Registers the market-wrap surface: the gRPC backend behind the two
    /// seams (IPubkeyBackend / IMarketWrapBackend), one shared instance,
    /// TryAddSingleton — test venues swap wholesale.
    /// </summary>
    public static IServiceCollection AddMarketWrap(this IServiceCollection services)
    {
        services.AddSingleton(MarketWrapOptions.FromEnvironment());
        services.TryAddSingleton<MarketWrapGrpcBackend>();
        services.TryAddSingleton<IPubkeyBackend>(sp => sp.GetRequiredService<MarketWrapGrpcBackend>());
        services.TryAddSingleton<IMarketWrapBackend>(sp => sp.GetRequiredService<MarketWrapGrpcBackend>());
        return services;
    }

    /// <summary>Maps the two market-wrap routes.</summary>
    public static IEndpointRouteBuilder MapMarketWrapEndpoints(this IEndpointRouteBuilder endpoints)
    {
        endpoints.MapGet("/v1/tenants/{slug}/stripe/market-wrap-pubkey", Pubkey);
        endpoints.MapPost("/v1/tenants/{slug}/stripe/market-wrap", Wrap);
        return endpoints;
    }

    // -- context / envelope helpers (sibling patterns, verbatim class set) --

    private static string RequestIdOf(HttpContext context)
    {
        var requestId = context.Request.Headers["x-request-id"].ToString().Trim();
        return string.IsNullOrEmpty(requestId) ? Guid.NewGuid().ToString() : requestId;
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
    /// Operator legs and anonymous calls mint nothing. No idempotency
    /// material is read on this wire.
    /// </summary>
    private static ForwardContext ForwardContextFor(HttpContext context, string requestId)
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
            null,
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

    /// <summary>
    /// The full market kid grammar, tid segment a canonical UUID:
    /// `tenant/&lt;tid&gt;/kek/market/v{n}`, v{n} &gt;= 1. Byte-exact; no
    /// case folding, no trimming.
    /// </summary>
    private static readonly Regex WrapKidPattern = new(
        "^tenant/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/kek/market/v[1-9][0-9]{0,6}$",
        RegexOptions.CultureInvariant);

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

    private static bool TryGetBase64(JsonElement obj, string name, int? exactLength, int maxLength, out byte[] bytes)
    {
        bytes = Array.Empty<byte>();
        if (!TryGetString(obj, name, out var value) || value is null)
        {
            return false;
        }
        try
        {
            bytes = Convert.FromBase64String(value);
        }
        catch (FormatException)
        {
            return false;
        }
        if (exactLength.HasValue && bytes.Length != exactLength.Value)
        {
            return false;
        }
        return bytes.Length > 0 && bytes.Length <= maxLength;
    }

    /// <summary>
    /// Validates the wrap body (pinned bounds): object; exactly the keys
    /// ct/wrap_kid (unknown keys refused, fail-closed); ct non-empty, at
    /// most 65536 bytes (base64 in JSON); wrap_kid the pinned kid grammar.
    /// The client wraps the restricted-key plaintext with a direct
    /// RSA-OAEP-SHA256 against the Transit exported public half (user
    /// ruling 2026-11-18) — no AES-256-GCM, no HKDF, no nonce by
    /// construction. The scope cell is never client-supplied — the server
    /// pins the constant. Unknown keys refused (fail-closed).
    /// </summary>
    private static bool TryValidateWrap(
        JsonElement body,
        out byte[]? ct,
        out string? wrapKid)
    {
        ct = null;
        wrapKid = null;

        if (body.ValueKind != JsonValueKind.Object)
        {
            return false;
        }

        foreach (var property in body.EnumerateObject())
        {
            if (property.Name is not ("ct" or "wrap_kid"))
            {
                return false;
            }
        }

        if (!TryGetBase64(body, "ct", exactLength: null, maxLength: 65536, out var ctBytes))
        {
            return false;
        }
        if (!TryGetString(body, "wrap_kid", out var kid) || kid is null || !WrapKidPattern.IsMatch(kid))
        {
            return false;
        }

        ct = ctBytes;
        wrapKid = kid;
        return true;
    }

    // -- the pubkey endpoint ------------------------------------------------

    private static async Task<IResult> Pubkey(
        HttpContext context,
        string slug,
        IPubkeyBackend backend,
        ILoggerFactory loggerFactory)
    {
        var logger = loggerFactory.CreateLogger("MarketWrap.Pubkey");
        var requestId = RequestIdOf(context);

        if (!IsValidSlug(slug))
        {
            return FailValidation(requestId);
        }
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "MarketWrapExportPubkey"))
        {
            return Generic404();
        }

        var ctx = ForwardContextFor(context, requestId);
        byte[] bytes;
        try
        {
            bytes = await backend.ExportMarketPubkey(context.RequestAborted, slug, ctx).ConfigureAwait(false);
        }
        catch (RpcException rpc)
        {
            // Any non-OK gRPC response collapses per the pinned table;
            // the detail text is never logged or echoed.
            logger.LogWarning(
                "MarketWrap pubkey upstream failure: request_id={RequestId} grpc_code={GrpcCode}",
                requestId,
                rpc.StatusCode);
            return rpc.StatusCode switch
            {
                StatusCode.Unauthenticated => Generic404(),
                _ => UpstreamUnavailable(requestId),
            };
        }
        catch (Exception err)
        {
            logger.LogWarning(
                "MarketWrap pubkey upstream failure: request_id={RequestId} exception={ExceptionType}",
                requestId,
                err.GetType().Name);
            return UpstreamUnavailable(requestId);
        }

        if (bytes.Length == 0)
        {
            // Never serve an empty body as a key half.
            logger.LogWarning("MarketWrap pubkey upstream returned no bytes: request_id={RequestId}", requestId);
            return UpstreamUnavailable(requestId);
        }

        // Byte-exact pass-through: the DER bytes ride the response as
        // core served them; nothing re-serializes, nothing logs them.
        return new RawBytesResult(bytes, "application/octet-stream");
    }

    // -- the absorber endpoint ----------------------------------------------

    private static async Task<IResult> Wrap(
        HttpContext context,
        string slug,
        IMarketWrapBackend backend,
        ILoggerFactory loggerFactory)
    {
        var logger = loggerFactory.CreateLogger("MarketWrap.Wrap");
        var requestId = RequestIdOf(context);

        if (!IsValidSlug(slug))
        {
            return FailValidation(requestId);
        }
        if (!await AdminTenantScope.RequireMatchingTenantAsync(context, slug, "MarketWrapSave"))
        {
            return Generic404();
        }

        var body = await ReadBodyAsync(context);
        if (body is null)
        {
            return FailValidation(requestId);
        }

        if (!TryValidateWrap(body.Value, out var ct, out var wrapKid))
        {
            // Mask-only refusal row: never the envelope body, never field values.
            logger.LogInformation(
                "MarketWrap rejected at boundary: request_id={RequestId} outcome=validation_failed",
                requestId);
            return FailValidation(requestId);
        }

        // No idempotency material on this wire; the composite PK is the backstop.
        var ctx = ForwardContextFor(context, requestId);
        MarketWrapStoreResult result;
        try
        {
            result = await backend.StoreMarketWrap(
                context.RequestAborted,
                slug,
                wrapKid!,
                ct!,
                ctx).ConfigureAwait(false);
        }
        catch (RpcException rpc)
        {
            // Any non-OK gRPC response collapses per the pinned table;
            // the detail text is never logged or echoed.
            logger.LogWarning(
                "MarketWrap store upstream failure: request_id={RequestId} grpc_code={GrpcCode}",
                requestId,
                rpc.StatusCode);
            return rpc.StatusCode switch
            {
                StatusCode.Unauthenticated => Generic404(),
                _ => UpstreamUnavailable(requestId),
            };
        }
        catch (Exception err)
        {
            logger.LogWarning(
                "MarketWrap store upstream failure: request_id={RequestId} exception={ExceptionType}",
                requestId,
                err.GetType().Name);
            return UpstreamUnavailable(requestId);
        }

        if (!result.Stored)
        {
            // Never claim success on a non-commit.
            logger.LogWarning("MarketWrap store reported not-stored: request_id={RequestId}", requestId);
            return UpstreamUnavailable(requestId);
        }

        logger.LogInformation("MarketWrap stored: request_id={RequestId}", requestId);
        return Results.Json(new MarketWrapAcceptedResponse(true, result.WrapKid), statusCode: StatusCodes.Status200OK);
    }
}
