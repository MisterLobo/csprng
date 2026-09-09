// HealthServicer.cs - gRPC Health Check service implementation (TKT-061)
using System;
using System.Collections.Generic;
using System.Threading.Tasks;
using Grpc.Core;
using Grpc.Health.V1;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops;

/// <summary>
/// gRPC Health Check service implementation (TKT-061).
///
/// Pattern parity with gateway/ai: static SERVING since ops has no serving-state
/// transitions to stream. Backend health is per-RPC via the proxy, not a
/// watchable feed. Watch emits one SERVING snapshot then closes.
/// </summary>
public sealed class HealthServicer : Health.HealthBase
{
  private readonly ILogger<HealthServicer> _logger;

  public HealthServicer(ILogger<HealthServicer> logger)
  {
    _logger = logger;
  }

  public override Task<HealthCheckResponse> Check(HealthCheckRequest request, ServerCallContext context)
  {
    _logger.LogDebug("Health Check requested for service: {Service}", request.Service);
    return Task.FromResult(new HealthCheckResponse
    {
      Status = HealthCheckResponse.Types.ServingStatus.Serving
    });
  }

  public override async Task Watch(HealthCheckRequest request, IServerStreamWriter<HealthCheckResponse> responseStream, ServerCallContext context)
  {
    _logger.LogDebug("Health Watch requested for service: {Service}", request.Service);

    // Trivial Watch: emit one SERVING snapshot and close.
    // Reasoning: ops has no serving-state transitions to stream (health is
    // static; backend health is per-RPC via the proxy, not a watchable feed),
    // so a single-shot snapshot satisfies the contract without pretending to
    // push updates.
    await responseStream.WriteAsync(new HealthCheckResponse
    {
      Status = HealthCheckResponse.Types.ServingStatus.Serving
    });
    // Stream closes after single response (matches gateway/ai pattern)
  }
}
