// Config.cs - Ops Service Configuration (TKT-061)
using System;

namespace CsPrng.Ops;

/// <summary>
/// Application configuration from environment variables.
/// </summary>
public sealed record Config
{
  /// <summary>HTTP port (default 8082, collision-free from core 8080, ai 8081).</summary>
  public required int HttpPort { get; init; }

  /// <summary>gRPC port (default 50054, collision-free from signal 50051, gateway 50052, ai 50053).</summary>
  public required int GrpcPort { get; init; }

  /// <summary>Signal gRPC backend URL (default localhost:50051).</summary>
  public required string SignalGrpcUrl { get; init; }

  /// <summary>Per-call deadline for proxied gRPC requests (default 5s).</summary>
  public required TimeSpan ProxyDeadline { get; init; }

  /// <summary>Creates configuration from environment variables with defaults.</summary>
  public static Config FromEnvironment()
  {
    return new Config
    {
      HttpPort = ParsePort("PORT", 8082),
      GrpcPort = ParsePort("GRPC_PORT", 50054),
      SignalGrpcUrl = Environment.GetEnvironmentVariable("SIGNAL_GRPC_URL") ?? "localhost:50051",
      ProxyDeadline = TimeSpan.FromSeconds(5),
    };
  }

  private static int ParsePort(string envVar, int fallback)
  {
    var raw = Environment.GetEnvironmentVariable(envVar);
    if (int.TryParse(raw, out var parsed) && parsed > 0 && parsed <= 65535)
    {
      return parsed;
    }
    return fallback;
  }
}
