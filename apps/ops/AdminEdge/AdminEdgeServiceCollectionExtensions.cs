// AdminEdgeServiceCollectionExtensions.cs - DI registration for the admin edge (TKT-277a)
//
// Registers the edge's security services: the per-origin session stores, the
// CORS policy limited to the two admin-surface origins (D6(b)), and the
// edge-wide fixed-window rate limiter (excessive requests rejected with 429 —
// TKT-050's frozen rule shape: per-caller sustained+bust tiers, generic
// denial, no enumeration).

using System;
using System.Linq;
using System.Threading.RateLimiting;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.RateLimiting;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// DI registration for the admin edge's security foundation (TKT-277a). The
/// ops→core gRPC hop posture (D6(d)) is recorded here as configuration: the
/// hop is held to the same mTLS/service-identity/network-policy standard as
/// the gateway's hop (mesh-internal, mTLS delegated to the service mesh, no
/// app-layer TLS) — it is a network-layer posture, not app-layer code.
/// </summary>
public static class AdminEdgeServiceCollectionExtensions
{
    /// <summary>Name of the CORS policy restricted to the two admin-surface origins.</summary>
    public const string CorsPolicyName = "admin-edge";

    /// <summary>Registers the admin edge's security services with secure defaults.</summary>
    public static IServiceCollection AddAdminEdge(this IServiceCollection services)
    {
        var options = AdminEdgeOptions.FromEnvironment();
        services.AddSingleton(options);
        services.AddSingleton<AdminSessionStore>();
        // TKT-316o (2026-11-18 user ruling): apps/ops has NO direct
        // database access — core holds the sole and direct DB access.
        // The durable passport backing behind the augmented
        // AdminSessionStore shape (M-Carrier ruling) is the thin
        // PassportService gRPC client, built from the SAME CORE_GRPC_URL
        // options as the other Core clients. Never an in-memory passport
        // store; there is no DSN env seam anymore.
        services.AddSingleton<IPassportBacking>(sp => new CorePassportBacking(
            sp.GetRequiredService<CsPrng.Ops.TenantJourney.TenantJourneyOptions>(),
            sp.GetRequiredService<ILogger<CorePassportBacking>>()));

        services.AddCors(cors => cors.AddPolicy(CorsPolicyName, policy =>
            policy
                .WithOrigins(options.AllowedOrigins.ToArray())
                .AllowCredentials()
                .WithMethods("GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD")
                .WithHeaders("Content-Type", "X-CSRF-Token", "Authorization", "Idempotency-Key")
                .SetPreflightMaxAge(TimeSpan.FromMinutes(10))));

        services.AddRateLimiter(rateLimiter =>
        {
            // Edge-wide limiter (TKT-050 rule shape): per-caller fixed window,
            // generic 429 denial. The partition key is the client identity as
            // the trusted ingress presents it (X-Forwarded-For), else the
            // connection's remote address, else "anonymous".
            rateLimiter.GlobalLimiter = PartitionedRateLimiter.Create<HttpContext, string>(context =>
            {
                var key = ResolveClientKey(context);
                return RateLimitPartition.GetFixedWindowLimiter(key, _ => new FixedWindowRateLimiterOptions
                {
                    PermitLimit = options.RateLimitPermits,
                    Window = options.RateLimitWindow,
                    QueueProcessingOrder = QueueProcessingOrder.OldestFirst,
                    QueueLimit = 0,
                });
            });
            rateLimiter.OnRejected = async (context, cancellationToken) =>
            {
                context.HttpContext.Response.StatusCode = StatusCodes.Status429TooManyRequests;
                context.HttpContext.Response.Headers.RetryAfter = ((int)options.RateLimitWindow.TotalSeconds).ToString();
                await context.HttpContext.Response.WriteAsJsonAsync(new { error = "rate-limit-exceeded" }, cancellationToken);
            };
        });

        return services;
    }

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

