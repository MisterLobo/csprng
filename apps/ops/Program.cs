// Program.cs - CsPrng.Ops entrypoint (TKT-061)
//
// HTTP + gRPC side by side in one process via Grpc.AspNetCore on Kestrel.
// - HTTP: Minimal API on PORT (default 8082) with /healthz, /readyz, /metrics
// - gRPC: Health Check/Watch (SERVING) + Signal proxy to SIGNAL_GRPC_URL
// - Graceful shutdown on SIGINT/SIGTERM via IHostApplicationLifetime

using System;
using System.Threading;
using CsPrng.Ops;
using CsPrng.Ops.AdminEdge;
using CsPrng.Ops.TenantJourney;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;

var builder = WebApplication.CreateBuilder(args);

// Configuration
var config = Config.FromEnvironment();

// Logging
builder.Logging.ClearProviders();
builder.Logging.AddConsole(options =>
{
  options.LogToStandardErrorThreshold = LogLevel.Information;
  options.FormatterName = "simple";
});

// Kestrel: dual endpoints (HTTP on config.HttpPort, gRPC on config.GrpcPort)
builder.WebHost.ConfigureKestrel(options =>
{
  options.ListenAnyIP(config.HttpPort, listenOptions =>
  {
    listenOptions.Protocols = Microsoft.AspNetCore.Server.Kestrel.Core.HttpProtocols.Http1AndHttp2;
    // No HTTPS in dev; TLS terminated at ingress in prod
  });

  options.ListenAnyIP(config.GrpcPort, listenOptions =>
  {
    listenOptions.Protocols = Microsoft.AspNetCore.Server.Kestrel.Core.HttpProtocols.Http2;
    // No HTTPS in dev; TLS terminated at ingress in prod
  });
});

// DI: gRPC services (Health + Signal proxy)
builder.Services.AddOpsGrpcServices();

// TKT-277a — admin-edge security foundation (D3/D6(a)-(d)/D8): auth, CORS,
// rate-limiting, session lifecycle, CSRF, operator allowlist, per-origin session
// stores. Adds to the TKT-061 runtime; changes nothing existing.
builder.Services.AddAdminEdge();

// TKT-277b — accept entry point's security gate (D6(e)): the ruling's generic
// -denial envelope, the three rate-limit dimensions, and the denial-audit
// sink for the unauthenticated, token-authorized invite-entry surface.
builder.Services.AddAdminAcceptGate();

// TKT-277d — admin-side journey REST APIs (D4): the frozen-contract endpoints
// + the D5 admin-surface accept endpoints, forwarding to core's
// TenantJourneyService over the ops→core gRPC hop (D6(d)).
builder.Services.AddTenantJourney();

// TKT-316q — the market-catalog authoring Save (ADR-041f D4): the thin
// ops→core CatalogAdminService hop. TryAddSingleton seam — test venues
// replace via RemoveAll + AddSingleton.
builder.Services.AddCatalogAdmin();

// TKT-316r — the market-wrap absorber (ADR-041f D5-class paste leg):
// two thin routes (pubkey read + opaque absorber) on the same hop
// pattern. TryAddSingleton seams — test venues replace wholesale.
builder.Services.AddMarketWrap();

// HTTP minimal API services
builder.Services.AddEndpointsApiExplorer();

var app = builder.Build();

// TKT-277a — admin-edge security pipeline (rate-limit → CORS → CSRF → auth),
// registered before any endpoint so every request is gated (default-deny).
app.UseAdminEdge();

// TKT-277b — accept entry point's gate (D6(e)), registered after the edge
// chain (the edge-wide per-IP limiter, CORS, CSRF, and auth layers govern
// first) and before the endpoint mapping (the gate's denials short-circuit
// before the accept endpoint — TKT-277d — runs).
app.UseAdminAcceptGate();

// HTTP health endpoints (platform contract: root paths, no /api prefix)
app.MapGet("/healthz", () => Results.Json(new { status = "ok" }))
   .ExcludeFromDescription();

app.MapGet("/readyz", () => Results.Json(new { status = "ok" }))
   .ExcludeFromDescription();

app.MapGet("/metrics", () => Results.Text(
    "# HELP csprng_ops_requests_total Total requests.\n" +
    "# TYPE csprng_ops_requests_total counter\n",
    contentType: "text/plain; version=0.0.4"))
   .ExcludeFromDescription();

// TKT-277a — admin auth surface + default-deny fallback. The journey REST APIs
// (TKT-277d) extend this surface on the hardened edge.
app.MapAdminEdgeEndpoints();

// TKT-277d — admin-side journey REST endpoints + admin-surface accept
// endpoints (frozen /v1/* paths; the accept endpoints sit behind the 277b
// gate registered above).
app.MapTenantJourneyEndpoints();

// TKT-316q — POST /v1/tenants/{slug}/market-catalog/save (thin; forwards to
// core's CatalogAdminService.SaveOverrides; ADR-041f D4).
app.MapCatalogAdminEndpoints();

// TKT-316r — GET /v1/tenants/{slug}/stripe/market-wrap-pubkey + POST
// /v1/tenants/{slug}/stripe/market-wrap (thin; core's
// CatalogAdminService.ExportMarketPubkey / StoreMarketWrap; ADR-041f).
app.MapMarketWrapEndpoints();

// gRPC service endpoints
app.MapOpsGrpcServices();

// Graceful shutdown on SIGINT/SIGTERM
var lifetime = app.Services.GetRequiredService<IHostApplicationLifetime>();
var logger = app.Services.GetRequiredService<ILoggerFactory>().CreateLogger("Bootstrap");

var shutdownSignal = new ManualResetEventSlim(false);

void ShutdownHandler()
{
  if (shutdownSignal.IsSet) return; // Avoid double-close on rapid signals
  shutdownSignal.Set();
  logger.LogInformation("Shutdown signal received: draining HTTP + gRPC");
}

AppDomain.CurrentDomain.ProcessExit += (_, _) => ShutdownHandler();
Console.CancelKeyPress += (_, e) =>
{
  e.Cancel = true; // Don't terminate immediately; let host shutdown run
  ShutdownHandler();
};

// Run the application
logger.LogInformation("🚀 HTTP server listening on 0.0.0.0:{HttpPort}", config.HttpPort);
logger.LogInformation("🔌 gRPC server listening on 0.0.0.0:{GrpcPort}", config.GrpcPort);

await app.RunAsync();

// Wait for shutdown to complete (drain in-flight requests)
app.WaitForShutdown();

logger.LogInformation("Shutdown complete");
