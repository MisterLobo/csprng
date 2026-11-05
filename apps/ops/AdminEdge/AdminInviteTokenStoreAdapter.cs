// AdminInviteTokenStoreAdapter.cs — production IAdminInviteTokenStore
// adapter reading Core pending admin invites (TKT-277j).
//
// A hosted registration source behind the landed seam: it polls the
// Core GetPendingAdminInvites enumeration RPC (ResolvePendingInvite
// family, proto/csprng/tenant/v1/tenant.proto) at startup and every
// 5 minutes and registers each listed item via the inner store's Add,
// keyed ONLY by AdminAcceptDenial.HashToken(item.Token). TryPeek /
// TryConsumeIf stay synchronous over the populated store — no
// per-request Core read, no sync-over-async in the request path.
//
// Transport matches TenantJourneyGrpcBackend (D6(d)): mesh-internal,
// GrpcChannel insecure, no app-layer TLS, mesh-managed mTLS. The raw
// token travels only on that hop to compute the hash; it is never
// logged and never persisted in the edge store. Email is trimmed +
// lowercased at registration, matching TryAccept normalization.
// Fail-closed: a failed poll registers nothing (never a fabricated
// accept); undecryptable/unknown rows never reach the list, so
// unknown/expired/consumed (= absent) tokens deny generically.

using System;
using System.Collections.Generic;
using System.Threading;
using System.Threading.Tasks;
using CsPrng.Ops.TenantJourney;
using Google.Protobuf.WellKnownTypes;
using Grpc.Core;
using Grpc.Net.Client;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;
using Proto = global::Csprng.Tenant.V1;

namespace CsPrng.Ops.AdminEdge;

/// <summary>One enumerated pending invite as returned by Core (decrypted server-side).</summary>
public sealed record PendingAdminInviteItem(
    string Token,
    string TenantId,
    string Role,
    string Email,
    DateTimeOffset ExpiresAt);

/// <summary>The Core enumeration seam (fake in tests, gRPC client in production).</summary>
public interface IPendingAdminInviteListClient
{
    Task<IReadOnlyList<PendingAdminInviteItem>> ListPendingAsync(CancellationToken cancellationToken);
}

/// <summary>
/// Production list client: TenantJourneyService.GetPendingAdminInvites
/// over the mesh-internal insecure channel (D6(d), same posture as
/// TenantJourneyGrpcBackend). Fail-closed: any transport error throws
/// and the adapter registers nothing for that poll.
/// </summary>
public sealed class CorePendingAdminInviteClient : IPendingAdminInviteListClient, IDisposable
{
    private readonly GrpcChannel _channel;
    private readonly Proto.TenantJourneyService.TenantJourneyServiceClient _journey;

    public CorePendingAdminInviteClient(TenantJourneyOptions options)
        : this(GrpcChannel.ForAddress($"http://{options.CoreGrpcUrl}"))
    {
    }

    internal CorePendingAdminInviteClient(GrpcChannel channel)
    {
        _channel = channel;
        _journey = new Proto.TenantJourneyService.TenantJourneyServiceClient(_channel);
    }

    public async Task<IReadOnlyList<PendingAdminInviteItem>> ListPendingAsync(CancellationToken cancellationToken)
    {
        var response = await _journey.GetPendingAdminInvitesAsync(
            new Proto.GetPendingAdminInvitesRequest(),
            deadline: DateTime.UtcNow.AddSeconds(5),
            cancellationToken: cancellationToken);
        var items = new List<PendingAdminInviteItem>(response.Invites.Count);
        foreach (var invite in response.Invites)
        {
            items.Add(new PendingAdminInviteItem(
                invite.Token,
                invite.TenantId,
                invite.Role,
                invite.Email,
                invite.ExpiresAt is not null ? invite.ExpiresAt.ToDateTime() : DateTimeOffset.MinValue));
        }
        return items;
    }

    public void Dispose() => _channel?.Dispose();
}

/// <summary>
/// Hosted production adapter: implements IAdminInviteTokenStore by
/// delegating to the inner (in-memory) store, and as IHostedService
/// polls Core at startup + every 5 minutes, registering each listed
/// item hashed via AdminAcceptDenial.HashToken.
/// </summary>
public sealed class ProductionAdminInviteTokenStoreAdapter
    : IAdminInviteTokenStore, IHostedService, IDisposable
{
    /// <summary>Poll cadence: startup + every 5 minutes (ticket staleness cap).</summary>
    public static readonly TimeSpan PollInterval = TimeSpan.FromMinutes(5);

    private readonly IAdminInviteTokenStore _inner;
    private readonly IPendingAdminInviteListClient _client;
    private readonly ILogger<ProductionAdminInviteTokenStoreAdapter> _logger;
    private Timer? _timer;

    public ProductionAdminInviteTokenStoreAdapter(
        IAdminInviteTokenStore inner,
        IPendingAdminInviteListClient client,
        ILogger<ProductionAdminInviteTokenStoreAdapter> logger)
    {
        _inner = inner;
        _client = client;
        _logger = logger;
    }

    // IAdminInviteTokenStore delegation (synchronous, over the populated store).
    public void Add(AdminInviteRecord record) => _inner.Add(record);

    public bool TryPeek(string tokenHash, DateTimeOffset now, out AdminInviteRecord record) =>
        _inner.TryPeek(tokenHash, now, out record);

    public bool TryConsumeIf(string tokenHash, Func<AdminInviteRecord, bool> accept, DateTimeOffset now, out AdminInviteRecord record) =>
        _inner.TryConsumeIf(tokenHash, accept, now, out record);

    /// <summary>
    /// One refresh: poll the enumeration RPC and register each item.
    /// Fail-closed — on any failure nothing is registered for that poll
    /// and the error is logged without tokens or emails.
    /// </summary>
    public async Task RefreshAsync(CancellationToken cancellationToken = default)
    {
        IReadOnlyList<PendingAdminInviteItem> items;
        try
        {
            items = await _client.ListPendingAsync(cancellationToken);
        }
        catch (Exception ex)
        {
            // Never log tokens/emails; the exception detail carries no
            // record payload on the RPC error path.
            _logger.LogWarning(ex, "Pending admin invite poll failed; store unchanged");
            return;
        }
        var registered = 0;
        foreach (var item in items)
        {
            if (string.IsNullOrWhiteSpace(item.Token) || string.IsNullOrWhiteSpace(item.TenantId))
            {
                continue;
            }
            _inner.Add(new AdminInviteRecord(
                AdminAcceptDenial.HashToken(item.Token),
                item.TenantId,
                item.Role,
                (item.Email ?? string.Empty).Trim().ToLowerInvariant(),
                item.ExpiresAt,
                Consumed: false));
            registered++;
        }
        _logger.LogInformation("Pending admin invite poll registered {Count} invites", registered);
    }

    public async Task StartAsync(CancellationToken cancellationToken)
    {
        await RefreshAsync(cancellationToken);
        _timer = new Timer(
            static async state =>
            {
                var adapter = (ProductionAdminInviteTokenStoreAdapter)state!;
                await adapter.RefreshAsync();
            },
            this,
            PollInterval,
            PollInterval);
    }

    public Task StopAsync(CancellationToken cancellationToken)
    {
        _timer?.Change(Timeout.Infinite, Timeout.Infinite);
        return Task.CompletedTask;
    }

    public void Dispose()
    {
        _timer?.Dispose();
    }
}
