// AdminAcceptGateOptions.cs — Accept-entry-point gate options (TKT-277b, D6(e))
//
// The rate-limit dimension values are RECOMMENDATION NOTES (deployment
// decisions, NOT pinned): the ruling names the dimensions (per-IP, per-token,
// per-origin) and the tier shape (sustained + burst, TKT-050's consumer/owner
// precedent); the values are provisioned per deployment via the environment.
// The path prefix is the FROZEN contract's invite-entry path (TKT-049/TKT-050:
// POST /v1/invitations/{token}/accept) — a contract value, not a deployment
// dial; the auth layer's public-path set references the same constant.

using System;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// The invite-entry surface prefix (TKT-277b). The unauthenticated,
/// token-authorized invite-entry surface on the tenant origin: the view
/// (GET), accept (POST), and decline (POST) — all addressed by the invite
/// token in the path (D6(e): the token IS the capability). ONE constant
/// shared with the auth layer's public-path set so the two never drift.
/// </summary>
public static class AdminAcceptPaths
{
    /// <summary>The frozen contract's invite-entry path prefix (no gateway api prefix per D4).</summary>
    public const string InviteEntryPrefix = "/v1/invitations/";
}

/// <summary>
/// Gate options for the unauthenticated accept entry point (TKT-277b).
/// Built from environment variables with secure defaults via
/// <see cref="FromEnvironment"/>.
/// </summary>
public sealed record AdminAcceptGateOptions
{
    /// <summary>Sustained-tier permits per partition per sustained window (default 10/minute — recommendation note).</summary>
    public required int SustainedPermitsPerWindow { get; init; }

    /// <summary>Burst-tier permits per partition per burst window (default 5/10s — recommendation note).</summary>
    public required int BurstPermitsPerWindow { get; init; }

    /// <summary>Sustained window (default 1 minute — TKT-050's landed SustainedWindow precedent).</summary>
    public required TimeSpan SustainedWindow { get; init; }

    /// <summary>Burst window (default 10 seconds — TKT-050's landed BurstWindow precedent).</summary>
    public required TimeSpan BurstWindow { get; init; }

    /// <summary>Maximum token-segment length accepted at the gate (default 64 — covers the frozen 32-byte base64url format with headroom).</summary>
    public required int MaxTokenLength { get; init; }

    /// <summary>Builds the gate options from environment variables with secure defaults.</summary>
    public static AdminAcceptGateOptions FromEnvironment()
    {
        return new AdminAcceptGateOptions
        {
            SustainedPermitsPerWindow = ParseInt("ADMIN_ACCEPT_SUSTAINED_PERMITS", 10),
            BurstPermitsPerWindow = ParseInt("ADMIN_ACCEPT_BURST_PERMITS", 5),
            SustainedWindow = TimeSpan.FromSeconds(ParseInt("ADMIN_ACCEPT_SUSTAINED_WINDOW_SECONDS", 60)),
            BurstWindow = TimeSpan.FromSeconds(ParseInt("ADMIN_ACCEPT_BURST_WINDOW_SECONDS", 10)),
            MaxTokenLength = ParseInt("ADMIN_ACCEPT_MAX_TOKEN_LENGTH", 64),
        };
    }

    private static int ParseInt(string name, int fallback)
    {
        var raw = Environment.GetEnvironmentVariable(name);
        return int.TryParse(raw, out var parsed) && parsed > 0 ? parsed : fallback;
    }
}
