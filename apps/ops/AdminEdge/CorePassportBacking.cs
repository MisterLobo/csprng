// CorePassportBacking.cs — the production IPassportBacking: a thin
// gRPC client for the core PassportService (TKT-316o; 2026-11-18 user
// ruling: apps/ops has NO direct database access — core holds the sole
// and direct database access, and the passport RPCs live on the new
// PassportService, never on TenantJourneyService).
//
// Transport posture mirrors CorePendingAdminInviteClient (D6(d)):
// mesh-internal, GrpcChannel insecure, no app-layer TLS, mesh-managed
// mTLS. Same CORE_GRPC_URL the other Core clients use; 5-second
// deadline per call; async end-to-end (no sync-over-async). The raw
// invite token never travels this hop — the edge hashes at the seam
// (AdminAcceptDenial.HashToken shape) and core stores hashes only.
//
// Fail-closed discipline (mirrors the .NET backing this replaces):
//   - ANY transport/RPC error ⇒ Unavailable (never an exception escapes
//     the seam, never an in-memory fallback, never a fabricated Ok).
//   - Domain outcomes travel in-band as the PassportStatus enum and
//     map 1:1 onto PassportStoreStatus — Ok stays Ok; zero hits /
//     expired / revoked / completed all collapse onto NotFound in core
//     and stay that way here; InvalidStep stays InvalidStep.
//   - A response whose status is Ok but whose payload fails the shape
//     invariants (unparseable passport id, missing expiry) is refused
//     as Unavailable — never a half-built binding.
//   - Errors are logged class-only: no passport payload, no invitee
//     email, no token hash, no driver strings.

using System;
using System.Threading;
using System.Threading.Tasks;
using CsPrng.Ops.TenantJourney;
using Grpc.Net.Client;
using Microsoft.Extensions.Logging;
using Proto = global::Csprng.Tenant.V1;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// Production passport backing: TenantJourneyService's sibling
/// PassportService over the mesh-internal insecure channel (same
/// TenantJourneyOptions CORE_GRPC_URL posture as the other Core
/// clients). Registered as the <see cref="IPassportBacking"/> singleton
/// by the admin edge DI. Disposing disposes the channel.
/// </summary>
public sealed class CorePassportBacking : IPassportBacking, IDisposable
{
    private readonly GrpcChannel _channel;
    private readonly Proto.PassportService.PassportServiceClient _passports;
    private readonly ILogger<CorePassportBacking> _logger;

    public CorePassportBacking(TenantJourneyOptions options, ILogger<CorePassportBacking> logger)
        : this(GrpcChannel.ForAddress($"http://{options.CoreGrpcUrl}"), logger)
    {
    }

    internal CorePassportBacking(GrpcChannel channel, ILogger<CorePassportBacking> logger)
    {
        _channel = channel;
        _passports = new Proto.PassportService.PassportServiceClient(_channel);
        _logger = logger;
    }

    public async Task<(PassportStoreStatus Status, PassportBinding? Binding, string Disposition)> MintOrJoinAsync(
        PassportMintRequest request,
        CancellationToken cancellationToken)
    {
        if (string.IsNullOrWhiteSpace(request.InviteTokenHash) || string.IsNullOrWhiteSpace(request.InviteeEmail))
        {
            // Shape violations never leave the edge; refused before the hop.
            _logger.LogError("Passport mint refused: a required field is empty");
            return (PassportStoreStatus.Unavailable, null, "unavailable");
        }
        Proto.MintOrJoinPassportResponse response;
        try
        {
            response = await _passports.MintOrJoinPassportAsync(
                new Proto.MintOrJoinPassportRequest
                {
                    TenantSlug = request.TenantSlug,
                    InviteTokenHash = request.InviteTokenHash,
                    InviteeEmail = request.InviteeEmail,
                    Role = request.Role,
                    // The .NET backing embedded the closed literal in the INSERT
                    // (created_via = 'first_admin_accept'); the edge never widens it.
                    CreatedVia = "first_admin_accept",
                    InviteExpiresAt = Google.Protobuf.WellKnownTypes.Timestamp.FromDateTimeOffset(request.InviteExpiresAt.ToUniversalTime()),
                    TenantId = request.TenantId,
                },
                deadline: DateTime.UtcNow.AddSeconds(5),
                cancellationToken: cancellationToken);
        }
        catch (Exception ex)
        {
            _logger.LogError(
                "Passport mint/join failed for tenant {TenantSlug} ({Failure}) — the accept proceeds without a passport (fail-closed: no resume)",
                request.TenantSlug,
                ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, null, "unavailable");
        }

        var disposition = string.IsNullOrEmpty(response.Disposition)
            ? "unavailable"
            : response.Disposition;
        switch (response.Status)
        {
            case Proto.PassportStatus.Ok:
                if (TryMapBinding(response, request, out var binding))
                {
                    return (PassportStoreStatus.Ok, binding, disposition);
                }
                _logger.LogError("Passport mint/join for tenant {TenantSlug} answered Ok with a malformed binding — refusing fail-closed", request.TenantSlug);
                return (PassportStoreStatus.Unavailable, null, "unavailable");
            case Proto.PassportStatus.NotFound:
                // The invite's own TTL is spent at the mint point — the
                // accept itself already succeeded; no passport revival.
                return (PassportStoreStatus.NotFound, null, disposition);
            case Proto.PassportStatus.InvalidStep:
                // Unreachable at the mint seam; mapped honestly, never silently.
                return (PassportStoreStatus.InvalidStep, null, disposition);
            default:
                return (PassportStoreStatus.Unavailable, null, "unavailable");
        }
    }

    public async Task<(PassportStoreStatus Status, PassportBinding? Binding)> FindLiveByTokenHashAsync(
        string inviteTokenHash,
        CancellationToken cancellationToken)
    {
        if (string.IsNullOrWhiteSpace(inviteTokenHash))
        {
            return (PassportStoreStatus.NotFound, null);
        }
        Proto.FindLivePassportResponse response;
        try
        {
            response = await _passports.FindLivePassportAsync(
                new Proto.FindLivePassportRequest { InviteTokenHash = inviteTokenHash },
                deadline: DateTime.UtcNow.AddSeconds(5),
                cancellationToken: cancellationToken);
        }
        catch (Exception ex)
        {
            _logger.LogError("Passport resume read failed ({Failure}) — failing closed to the generic denial", ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, null);
        }

        switch (response.Status)
        {
            case Proto.PassportStatus.Ok:
                if (TryMapBinding(response, fallbackEmail: null, request: null, out var binding))
                {
                    return (PassportStoreStatus.Ok, binding);
                }
                _logger.LogError("Passport resume read answered Ok with a malformed binding — failing closed");
                return (PassportStoreStatus.Unavailable, null);
            case Proto.PassportStatus.InvalidStep:
                // Unreachable at the resume seam; mapped honestly, never silently.
                return (PassportStoreStatus.InvalidStep, null);
            case Proto.PassportStatus.NotFound:
                return (PassportStoreStatus.NotFound, null);
            default:
                return (PassportStoreStatus.Unavailable, null);
        }
    }

    public async Task<(PassportStoreStatus Status, DateTimeOffset ExpiresAt)> RefreshAsync(
        Guid passportId,
        string tenantSlug,
        string? step,
        CancellationToken cancellationToken)
    {
        if (step is not null && FirstAdminPassportWalk.IndexOf(step) == 0)
        {
            return (PassportStoreStatus.InvalidStep, DateTimeOffset.MinValue);
        }

        Proto.RefreshPassportRequest requestMessage = new()
        {
            PassportId = passportId.ToString(),
            TenantSlug = tenantSlug,
        };
        if (step is not null)
        {
            requestMessage.Step = step;
        }

        Proto.RefreshPassportResponse response;
        try
        {
            response = await _passports.RefreshPassportAsync(
                requestMessage,
                deadline: DateTime.UtcNow.AddSeconds(5),
                cancellationToken: cancellationToken);
        }
        catch (Exception ex)
        {
            _logger.LogError("Passport refresh failed ({Failure}) — the wizard render fails closed", ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, DateTimeOffset.MinValue);
        }

        switch (response.Status)
        {
            case Proto.PassportStatus.Ok:
                if (response.ExpiresAt is null)
                {
                    return (PassportStoreStatus.Unavailable, DateTimeOffset.MinValue);
                }
                return (PassportStoreStatus.Ok, response.ExpiresAt.ToDateTimeOffset());
            case Proto.PassportStatus.InvalidStep:
                return (PassportStoreStatus.InvalidStep, DateTimeOffset.MinValue);
            case Proto.PassportStatus.NotFound:
                return (PassportStoreStatus.NotFound, DateTimeOffset.MinValue);
            default:
                return (PassportStoreStatus.Unavailable, DateTimeOffset.MinValue);
        }
    }

    public async Task<(PassportStoreStatus Status, int Tombstoned)> InvalidateLiveForTenantAsync(
        string tenantSlug,
        string reason,
        CancellationToken cancellationToken)
    {
        Proto.InvalidatePassportsResponse response;
        try
        {
            response = await _passports.InvalidatePassportsAsync(
                new Proto.InvalidatePassportsRequest
                {
                    TenantSlug = tenantSlug,
                    Reason = reason,
                },
                deadline: DateTime.UtcNow.AddSeconds(5),
                cancellationToken: cancellationToken);
        }
        catch (Exception ex)
        {
            _logger.LogError("Passport invalidation at /complete failed for tenant {TenantSlug} ({Failure})", tenantSlug, ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, 0);
        }

        switch (response.Status)
        {
            case Proto.PassportStatus.Ok:
                return (PassportStoreStatus.Ok, response.Tombstoned);
            default:
                // Unavailable / InvalidStep — the D3 flip proceeds; the
                // edge audits invalidation_failed (never a 500).
                return (PassportStoreStatus.Unavailable, 0);
        }
    }

    /// <summary>Maps a mint response binding onto PassportBinding. Tenant identity prefers the response echo; the accepted record is the authority.</summary>
    private static bool TryMapBinding(
        Proto.MintOrJoinPassportResponse response,
        PassportMintRequest request,
        out PassportBinding? binding) =>
        TryMapBinding(
            response.PassportId,
            string.IsNullOrEmpty(response.Role) ? request.Role : response.Role,
            string.IsNullOrEmpty(response.TenantSlug) ? request.TenantSlug : response.TenantSlug,
            string.IsNullOrEmpty(response.TenantId) ? request.TenantId : response.TenantId,
            string.IsNullOrEmpty(response.InviteeEmail) ? request.InviteeEmail : response.InviteeEmail,
            response.ExpiresAt,
            response.FurthestStepIndex,
            response.Step,
            out binding);

    /// <summary>Maps a resume response binding onto PassportBinding (core resolved the tenant id through public.tenants).</summary>
    private static bool TryMapBinding(
        Proto.FindLivePassportResponse response,
        string? fallbackEmail,
        PassportMintRequest? request,
        out PassportBinding? binding) =>
        TryMapBinding(
            response.PassportId,
            response.Role,
            response.TenantSlug,
            response.TenantId,
            string.IsNullOrEmpty(response.InviteeEmail) ? fallbackEmail ?? request?.InviteeEmail ?? string.Empty : response.InviteeEmail,
            response.ExpiresAt,
            response.FurthestStepIndex,
            response.Step,
            out binding);

    private static bool TryMapBinding(
        string passportId,
        string role,
        string tenantSlug,
        string tenantId,
        string inviteeEmail,
        Google.Protobuf.WellKnownTypes.Timestamp? expiresAt,
        int furthestStepIndex,
        string step,
        out PassportBinding? binding)
    {
        binding = null;
        if (!Guid.TryParse(passportId, out var id) || expiresAt is null)
        {
            return false;
        }
        binding = new PassportBinding(
            id,
            role,
            tenantSlug,
            tenantId,
            inviteeEmail,
            expiresAt.ToDateTimeOffset(),
            furthestStepIndex,
            string.IsNullOrEmpty(step) ? null : step);
        return true;
    }

    public void Dispose() => _channel.Dispose();
}
