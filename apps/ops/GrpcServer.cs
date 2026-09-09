// GrpcServer.cs - In-process gRPC server bootstrap (TKT-061)
using System;
using System.Threading.Tasks;
using Grpc.AspNetCore.Server;
using Grpc.Core;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops;

/// <summary>
/// In-process gRPC server hosted alongside HTTP via Grpc.AspNetCore (TKT-061).
///
/// Bootstrap choice: Microsoft.NET.Sdk.Web + Grpc.AspNetCore (standard path for
/// in-process HTTP+gRPC on ASP.NET Core). Current Microsoft.NET.Sdk + Grpc.Tools
/// generates stubs but does NOT host a gRPC server. Grpc.AspNetCore provides
/// AddGrpc()/MapGrpcService() integration with Kestrel for dual-protocol serving.
/// </summary>
public static class GrpcServer
{
  /// <summary>Configures gRPC services in the DI container.</summary>
  public static IServiceCollection AddOpsGrpcServices(this IServiceCollection services)
  {
    services.AddGrpc(options =>
    {
      options.EnableDetailedErrors = true;
      options.MaxReceiveMessageSize = 4 * 1024 * 1024; // 4 MB
      options.MaxSendMessageSize = 4 * 1024 * 1024;
    });

    // Register servicers
    services.AddSingleton<HealthServicer>();
    services.AddSingleton<SignalProxy>();

    return services;
  }

  /// <summary>Maps gRPC service endpoints on the endpoint route builder.</summary>
  public static IEndpointRouteBuilder MapOpsGrpcServices(this IEndpointRouteBuilder endpoints)
  {
    endpoints.MapGrpcService<HealthServicer>();
    endpoints.MapGrpcService<SignalProxy>();

    return endpoints;
  }
}
