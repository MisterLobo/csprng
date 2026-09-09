// SignalProxy.cs - Thin translating proxy to Signal runtime (TKT-061)
using System;
using System.Threading.Tasks;
using Grpc.Core;
using Grpc.Net.Client;
using Csprng.Signal.V1;
using Grpc.Health.V1;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops;

/// <summary>
/// Thin translating proxy to the Signal runtime (TKT-061, hexagon-lite).
///
/// The ops service owns NO domain: every csprng.signal.v1.Signal RPC is
/// forwarded verbatim to SIGNAL_GRPC_URL via the generated Grpc.Net.Client stub.
/// No silent mocks — when the backend is unreachable the call fails with
/// UNAVAILABLE, never with fabricated entities.
/// </summary>
public sealed class SignalProxy : Signal.SignalBase, IDisposable
{
  private readonly ILogger<SignalProxy> _logger;
  private readonly GrpcChannel _channel;
  private readonly Signal.SignalClient _stub;
  private readonly TimeSpan _deadline;

  public SignalProxy(Config config, ILogger<SignalProxy> logger)
  {
    _logger = logger;
    _deadline = config.ProxyDeadline;

    _logger.LogInformation("Signal backend target: {Target}", config.SignalGrpcUrl);
    _channel = GrpcChannel.ForAddress($"http://{config.SignalGrpcUrl}");
    _stub = new Signal.SignalClient(_channel);
  }

  public override async Task<EnrichResponse> Enrich(EnrichRequest request, ServerCallContext context)
  {
    var deadline = DateTime.UtcNow.Add(_deadline);
    var callOptions = new CallOptions(deadline: deadline);

    try
    {
      return await _stub.EnrichAsync(request, callOptions).ResponseAsync;
    }
    catch (Exception ex)
    {
      _logger.LogWarning(ex, "Signal/Enrich proxy failed: {ExceptionType}", ex.GetType().Name);
      throw MapProxyError("Enrich", ex);
    }
  }

  public override async Task<GraphQueryResponse> Query(GraphQueryRequest request, ServerCallContext context)
  {
    var deadline = DateTime.UtcNow.Add(_deadline);
    var callOptions = new CallOptions(deadline: deadline);

    try
    {
      return await _stub.QueryAsync(request, callOptions).ResponseAsync;
    }
    catch (Exception ex)
    {
      _logger.LogWarning(ex, "Signal/Query proxy failed: {ExceptionType}", ex.GetType().Name);
      throw MapProxyError("Query", ex);
    }
  }

  public override async Task<Csprng.Signal.V1.HealthCheckResponse> HealthCheck(Csprng.Signal.V1.HealthCheckRequest request, ServerCallContext context)
  {
    var deadline = DateTime.UtcNow.Add(_deadline);
    var callOptions = new CallOptions(deadline: deadline);

    try
    {
      return await _stub.HealthCheckAsync(request, callOptions).ResponseAsync;
    }
    catch (Exception ex)
    {
      _logger.LogWarning(ex, "Signal/HealthCheck proxy failed: {ExceptionType}", ex.GetType().Name);
      throw MapProxyError("HealthCheck", ex);
    }
  }

  public void Dispose()
  {
    _channel?.Dispose();
  }

  /// <summary>
  /// Proxy error mapping: ANY backend failure surfaces as UNAVAILABLE with
  /// original code and message preserved in details. Uniform UNAVAILABLE keeps
  /// the contract retry-safe (callers may retry; no non-idempotent side effects
  /// hidden behind an ok response).
  /// </summary>
  private static RpcException MapProxyError(string method, Exception ex)
  {
    var statusCode = ex is RpcException rpcEx ? rpcEx.StatusCode : StatusCode.Unavailable;
    var detail = ex is RpcException rpcEx2 ? rpcEx2.Status.Detail : ex.Message;
    var message = $"signal backend unreachable (Signal/{method}): {statusCode} - {detail}";
    var status = new Status(StatusCode.Unavailable, message);
    return new RpcException(status);
  }
}
