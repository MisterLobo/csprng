// AdminAcceptGateMiddleware.cs — the unauthenticated accept entry point's
// edge gate (TKT-277b, D6(e) ruling R1/R2/R3/R4).
//
// Pipeline position: after the TKT-277a chain (edge-wide per-IP limiter →
// CORS → CSRF → auth) and before the endpoint mapping, so every request to
// the invite-entry surface is gated before 277d's accept endpoint runs.
// ADDITIVE: TKT-277a's closed components are unchanged; this gate governs
// only the invite-entry surface (AdminAcceptPaths.InviteEntryPrefix) on the
// TENANT origin — the accept entry point exists only there (D8: the
// tenant-scoped session is created on the tenant origin).
//
// Enforcement order: origin → token shape → rate-limit dimensions →
// pass-through. Every denial is emitted through AdminAcceptDenials (one
// class, one response) and lands in the denial-audit sink (R4).

using System;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// The accept entry point's edge gate (TKT-277b). Registered via
/// <see cref="AdminAcceptGateExtensions.UseAdminAcceptGate"/>.
/// </summary>
public sealed class AdminAcceptGateMiddleware
{
    private readonly RequestDelegate _next;
    private readonly AdminEdgeOptions _edgeOptions;
    private readonly AdminAcceptGateOptions _gateOptions;
    private readonly AdminAcceptGateLimiter _limiter;
    private readonly AdminAcceptDenials _denials;
    private readonly ILogger<AdminAcceptGateMiddleware> _logger;

    public AdminAcceptGateMiddleware(
        RequestDelegate next,
        AdminEdgeOptions edgeOptions,
        AdminAcceptGateOptions gateOptions,
        AdminAcceptGateLimiter limiter,
        AdminAcceptDenials denials,
        ILogger<AdminAcceptGateMiddleware> logger)
    {
        _next = next;
        _edgeOptions = edgeOptions;
        _gateOptions = gateOptions;
        _limiter = limiter;
        _denials = denials;
        _logger = logger;
    }

    public async Task InvokeAsync(HttpContext context)
    {
        var path = context.Request.Path.Value ?? string.Empty;
        if (!path.StartsWith(AdminAcceptPaths.InviteEntryPrefix, StringComparison.Ordinal))
        {
            await _next(context);
            return;
        }

        // Dev-only allow-any-origin (ADMIN_EDGE_ALLOW_ANY_ORIGIN): accept any
        // Host as the tenant entry point so the gate below (token shape +
        // rate limits) still runs for dev hosts; production keeps the
        // tenant-origin-only check. Token/rate-limit checks are never skipped.
        var origin = _edgeOptions.AllowAnyOrigin
            ? AdminSurfaceOrigin.Tenant
            : AdminSurfaceOrigins.ForHost(context.Request.Host.Host, _edgeOptions);
        if (origin is null || origin.Value != AdminSurfaceOrigin.Tenant)
        {
            // The accept entry point lives on the tenant origin only (D8).
            // An unknown host, or the operator origin: no accept entry point
            // here — routing governs (the operator origin answers the generic
            // routing 404, never an accept denial).
            await _next(context);
            return;
        }

        var token = ExtractInviteToken(path, _gateOptions.MaxTokenLength);
        if (!AdminAcceptTokens.IsValidShape(token, _gateOptions.MaxTokenLength))
        {
            await _denials.DenyInvalidRequestAsync(context, origin.Value, token);
            return;
        }

        // Rate-limit dimensions (R3): per-IP then per-token, each
        // origin-scoped with sustained + burst tiers. The raw token is never
        // keyed or logged — the partition key is its SHA-256 hash.
        var tokenHash = AdminAcceptDenial.HashToken(token);
        var now = DateTimeOffset.UtcNow;
        var retryAfter = _limiter.Check(PerIpKey(origin.Value, ResolveClientKey(context)), now)
            ?? _limiter.Check(PerTokenKey(origin.Value, tokenHash), now);
        if (retryAfter is int retry)
        {
            _logger.LogWarning(
                "Accept entry point rate-limited: origin={Origin} tokenHash={TokenHash} retryAfter={RetryAfter}s",
                origin.Value, tokenHash, retry);
            await _denials.DenyRateLimitExceededAsync(context, origin.Value, token, retry);
            return;
        }

        await _next(context);
    }

    /// <summary>Extracts the invite-token path segment (the capability).</summary>
    private static string ExtractInviteToken(string path, int maxLength)
    {
        var remainder = path[AdminAcceptPaths.InviteEntryPrefix.Length..];
        var slash = remainder.IndexOf('/');
        var token = slash < 0 ? remainder : remainder[..slash];
        return token.Length > maxLength ? string.Empty : token;
    }

    private static string PerIpKey(AdminSurfaceOrigin origin, string clientKey) =>
        $"ip|{origin}|{clientKey}";

    private static string PerTokenKey(AdminSurfaceOrigin origin, string tokenHash) =>
        $"token|{origin}|{tokenHash}";

    // The trusted ingress's view of the source — the same resolution as the
    // edge-wide limiter (X-Forwarded-For, else the connection's remote
    // address, else "anonymous"). Duplicated here so the closed TKT-277a file
    // stays untouched.
    private static string ResolveClientKey(HttpContext context)
    {
        var forwarded = context.Request.Headers["X-Forwarded-For"].ToString();
        if (!string.IsNullOrEmpty(forwarded))
        {
            var client = forwarded.Split(',')[0].Trim();
            if (!string.IsNullOrEmpty(client))
            {
                return client;
            }
        }
        return context.Connection.RemoteIpAddress?.ToString() ?? "anonymous";
    }
}

/// <summary>
/// The invite-token shape check (R2's public-shape class): non-empty,
/// base64url charset (the frozen format is 32-byte base64url), bounded length.
/// Violations are the constant invalid_request denial — the shape is public
/// knowledge, so rejecting it leaks nothing.
/// </summary>
internal static class AdminAcceptTokens
{
    public static bool IsValidShape(string token, int maxLength)
    {
        if (string.IsNullOrEmpty(token) || token.Length > maxLength)
        {
            return false;
        }
        foreach (var c in token)
        {
            var isBase64Url = c is >= 'A' and <= 'Z' or >= 'a' and <= 'z' or >= '0' and <= '9' or '-' or '_';
            if (!isBase64Url)
            {
                return false;
            }
        }
        return true;
    }
}
