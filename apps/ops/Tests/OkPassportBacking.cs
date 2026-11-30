// OkPassportBacking.cs — success-only IPassportBacking seam for accept-path
// contract tests whose SUBJECT is not the passport (TKT-316o P0 root-cause
// fix, 2026-11-21).
//
// A first-admin accept now fails closed when the passport backing cannot
// mint. Tests of session fixation, CSRF, audit attribution, the enroll relay
// and session binding must therefore register a working seam so the accept
// reaches the assertion they actually exercise. Passport behaviour itself is
// proven by PassportSeams.cs (which uses its own scripted fake).

using System;
using System.Threading;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using CsPrng.Ops.TenantJourney;

namespace CsPrng.Ops.Tests;

internal sealed class OkPassportBacking : IPassportBacking
{
    public Task<(PassportStoreStatus Status, PassportBinding? Binding, string Disposition)> MintOrJoinAsync(
        PassportMintRequest request,
        CancellationToken cancellationToken)
    {
        var binding = new PassportBinding(
            Guid.NewGuid(),
            request.Role,
            request.TenantSlug,
            request.TenantId,
            request.InviteeEmail,
            request.InviteExpiresAt,
            0,
            null);
        return Task.FromResult((PassportStoreStatus.Ok, (PassportBinding?)binding, "minted"));
    }

    public Task<(PassportStoreStatus Status, PassportBinding? Binding)> FindLiveByTokenHashAsync(
        string inviteTokenHash,
        CancellationToken cancellationToken) =>
        Task.FromResult((PassportStoreStatus.NotFound, (PassportBinding?)null));

    public Task<(PassportStoreStatus Status, DateTimeOffset ExpiresAt)> RefreshAsync(
        Guid passportId,
        string tenantSlug,
        string? step,
        CancellationToken cancellationToken) =>
        Task.FromResult((PassportStoreStatus.Ok, DateTimeOffset.UtcNow.AddDays(7)));

    public Task<(PassportStoreStatus Status, int Tombstoned)> InvalidateLiveForTenantAsync(
        string tenantSlug,
        string reason,
        CancellationToken cancellationToken) =>
        Task.FromResult((PassportStoreStatus.Ok, 0));
}
