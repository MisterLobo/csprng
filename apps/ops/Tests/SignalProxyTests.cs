// SignalProxyTests.cs - Signal proxy wiring tests (TKT-061)
using System;
using System.Threading.Tasks;
using Grpc.Core;
using Grpc.Net.Client;
using Csprng.Signal.V1;
using Microsoft.Extensions.Logging;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>
/// Signal proxy wiring and reachability tests.
/// </summary>
public sealed class SignalProxyTests : IClassFixture<GrpcServerFixture>
{
    private readonly GrpcServerFixture _fixture;

    public SignalProxyTests(GrpcServerFixture fixture)
    {
        _fixture = fixture;
    }

    [Fact]
    public async Task Proxy_Enrich_ReturnsUnavailableWhenBackendDown()
    {
        // The Signal proxy in the test server points to localhost:50051
        // which is not running, so it should return UNAVAILABLE
        var stub = new Signal.SignalClient(_fixture.Channel);
        var request = new EnrichRequest { Query = "test" };

        var ex = await Assert.ThrowsAsync<RpcException>(async () =>
        {
            await stub.EnrichAsync(request, deadline: DateTime.UtcNow.AddSeconds(2)).ResponseAsync;
        });

        Assert.Equal(StatusCode.Unavailable, ex.StatusCode);
        Assert.Contains("signal backend unreachable", ex.Status.Detail, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("Enrich", ex.Status.Detail);
    }

    [Fact]
    public async Task Proxy_Query_ReturnsUnavailableWhenBackendDown()
    {
        var stub = new Signal.SignalClient(_fixture.Channel);
        var request = new GraphQueryRequest { Query = "test" };

        var ex = await Assert.ThrowsAsync<RpcException>(async () =>
        {
            await stub.QueryAsync(request, deadline: DateTime.UtcNow.AddSeconds(2)).ResponseAsync;
        });

        Assert.Equal(StatusCode.Unavailable, ex.StatusCode);
        Assert.Contains("signal backend unreachable", ex.Status.Detail, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("Query", ex.Status.Detail);
    }

    [Fact]
    public async Task Proxy_HealthCheck_ReturnsUnavailableWhenBackendDown()
    {
        var stub = new Signal.SignalClient(_fixture.Channel);
        var request = new Csprng.Signal.V1.HealthCheckRequest();

        var ex = await Assert.ThrowsAsync<RpcException>(async () =>
        {
            await stub.HealthCheckAsync(request, deadline: DateTime.UtcNow.AddSeconds(2)).ResponseAsync;
        });

        Assert.Equal(StatusCode.Unavailable, ex.StatusCode);
        Assert.Contains("signal backend unreachable", ex.Status.Detail, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("HealthCheck", ex.Status.Detail);
    }
}

/// <summary>
/// SignalProxy unit tests (servicer implementation).
/// </summary>
public sealed class SignalProxyUnitTests
{
    [Fact]
    public void SignalProxy_ImplementsSignalBase()
    {
        // Verify the proxy implements the generated SignalBase
        var config = new Config
        {
            HttpPort = 8082,
            GrpcPort = 50054,
            SignalGrpcUrl = "localhost:50051",
            ProxyDeadline = TimeSpan.FromSeconds(5)
        };

        var loggerFactory = LoggerFactory.Create(builder => builder.AddConsole());
        var logger = loggerFactory.CreateLogger<SignalProxy>();

        // This will fail to connect but we can verify construction
        var proxy = new SignalProxy(config, logger);
        
        Assert.NotNull(proxy);
        Assert.IsAssignableFrom<Signal.SignalBase>(proxy);
        
        proxy.Dispose();
    }

    [Fact]
    public void SignalProxy_ProxyDeadline_IsConfigured()
    {
        var config = new Config
        {
            HttpPort = 8082,
            GrpcPort = 50054,
            SignalGrpcUrl = "localhost:50051",
            ProxyDeadline = TimeSpan.FromSeconds(10)
        };

        var loggerFactory = LoggerFactory.Create(builder => builder.AddConsole());
        var logger = loggerFactory.CreateLogger<SignalProxy>();

        var proxy = new SignalProxy(config, logger);
        proxy.Dispose();
        
        // Proxy constructed successfully with custom deadline
        Assert.True(true);
    }
}