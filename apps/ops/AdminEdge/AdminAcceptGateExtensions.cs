// AdminAcceptGateExtensions.cs — DI + pipeline registration for the accept
// entry point's edge gate (TKT-277b, D6(e)).
//
// ADDITIVE: the TKT-061 runtime and TKT-277a's edge foundation are unchanged;
// the gate registers alongside them. Pipeline order:
//   edge-wide per-IP limiter (TKT-277a) → CORS → CSRF → auth → ACCEPT GATE →
//   endpoint (277d).
//
// The invite-entry surface is added to the auth layer's public-path set (in
// AdminEdgeEndpoints.IsPublicPath — the entry point is unauthenticated by
// ruling, D6(e)); every existing path's behavior is unchanged.

using Microsoft.AspNetCore.Builder;
using Microsoft.Extensions.DependencyInjection;

namespace CsPrng.Ops.AdminEdge;

/// <summary>DI + pipeline registration for the accept entry point's gate (TKT-277b).</summary>
public static class AdminAcceptGateExtensions
{
    /// <summary>Registers the accept gate's services with secure defaults.</summary>
    public static IServiceCollection AddAdminAcceptGate(this IServiceCollection services)
    {
        var gateOptions = AdminAcceptGateOptions.FromEnvironment();
        services.AddSingleton(gateOptions);
        services.AddSingleton<AdminAcceptGateLimiter>();
        services.AddSingleton<InMemoryAdminAcceptDenialSink>();
        services.AddSingleton<IAdminAcceptDenialSink>(services => services.GetRequiredService<InMemoryAdminAcceptDenialSink>());
        services.AddSingleton<AdminAcceptDenials>();
        return services;
    }

    /// <summary>
    /// Registers the accept gate in the pipeline — AFTER the TKT-277a edge
    /// chain (so the edge-wide per-IP limiter, CORS, CSRF, and auth layers
    /// govern first) and BEFORE any endpoint mapping (so the gate's denials
    /// short-circuit before 277d's accept endpoint runs).
    /// </summary>
    public static WebApplication UseAdminAcceptGate(this WebApplication app)
    {
        app.UseMiddleware<AdminAcceptGateMiddleware>();
        return app;
    }
}
