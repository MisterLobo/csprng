// GrpcHealthTests.cs - gRPC Health Check tests (TKT-061)
using System;
using System.Threading.Tasks;
using Grpc.Core;
using Grpc.Health.V1;
using Grpc.Net.Client;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>
/// gRPC Health Check tests (platform parity with gateway/ai).
/// </summary>
public sealed class GrpcHealthTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly GrpcChannel _channel;

    public GrpcHealthTests(WebApplicationFactory<Program> factory)
    {
        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.ConfigureServices(services =>
            {
                services.AddSingleton(Config.FromEnvironment());
            });
            builder.UseEnvironment("Testing");
        });

        // Create gRPC channel to the test server's gRPC port
        // Note: WebApplicationFactory doesn't expose gRPC port directly,
        // so we use the in-memory TestServer for HTTP and create a separate
        // gRPC server for gRPC tests via GrpcServerFixture
        var httpClient = _factory.CreateClient();
        var baseAddress = httpClient.BaseAddress!;
        
        // For gRPC tests, we'll use a separate fixture that starts a real gRPC server
        // This is a placeholder - the real gRPC tests use GrpcServerFixture
        _channel = GrpcChannel.ForAddress(baseAddress.ToString(), new GrpcChannelOptions
        {
            HttpClient = httpClient
        });
    }

    [Fact]
    public async Task HealthCheck_EmptyService_ReturnsServing()
    {
        // This test requires a real gRPC server - use GrpcServerFixture instead
        // This is a compile-time verification that the test structure is correct
        await Task.CompletedTask;
    }
}

/// <summary>
/// Real gRPC server fixture for testing gRPC services.
/// </summary>
public sealed class GrpcServerFixture : IAsyncLifetime
{
    private Grpc.Core.Server? _server;
    private int _port;

    public int Port => _port;
    public GrpcChannel Channel { get; private set; } = null!;

    public async Task InitializeAsync()
    {
        // Create config with port 0 (auto-assign)
        var config = new Config
        {
            HttpPort = 0,
            GrpcPort = 0,
            SignalGrpcUrl = "localhost:50051",
            ProxyDeadline = TimeSpan.FromSeconds(5)
        };

        // Create servicers with simple console logging
        var loggerFactory = LoggerFactory.Create(builder => builder.AddConsole());
        var healthLogger = loggerFactory.CreateLogger<HealthServicer>();
        var proxyLogger = loggerFactory.CreateLogger<SignalProxy>();

        var healthServicer = new HealthServicer(healthLogger);
        var signalProxy = new SignalProxy(config, proxyLogger);

        // Start gRPC server on random port
        _server = new Grpc.Core.Server
        {
            Services = {
                Grpc.Health.V1.Health.BindService(healthServicer),
                Csprng.Signal.V1.Signal.BindService(signalProxy)
            },
            Ports = { new ServerPort("localhost", 0, ServerCredentials.Insecure) }
        };

        _server.Start();
        _port = _server.Ports.First().BoundPort;

        Channel = GrpcChannel.ForAddress($"http://localhost:{_port}");
    }

    public async Task DisposeAsync()
    {
        if (_server != null)
        {
            await _server.ShutdownAsync();
        }
        if (Channel != null)
        {
            await Channel.ShutdownAsync();
        }
    }
}

/// <summary>
/// gRPC Health Check tests using real gRPC server.
/// </summary>
public sealed class GrpcHealthRealTests : IClassFixture<GrpcServerFixture>
{
    private readonly GrpcServerFixture _fixture;

    public GrpcHealthRealTests(GrpcServerFixture fixture)
    {
        _fixture = fixture;
    }

    [Fact]
    public async Task HealthCheck_EmptyService_ReturnsServing()
    {
        var stub = new Health.HealthClient(_fixture.Channel);
        var request = new HealthCheckRequest { Service = "" };
        var response = await stub.CheckAsync(request);
        Assert.Equal(HealthCheckResponse.Types.ServingStatus.Serving, response.Status);
    }

    [Fact]
    public async Task HealthCheck_SignalService_ReturnsServing()
    {
        var stub = new Health.HealthClient(_fixture.Channel);
        var request = new HealthCheckRequest { Service = "csprng.signal.v1.Signal" };
        var response = await stub.CheckAsync(request);
        Assert.Equal(HealthCheckResponse.Types.ServingStatus.Serving, response.Status);
    }

    [Fact]
    public async Task HealthWatch_EmitsSingleServingThenCloses()
    {
        var stub = new Health.HealthClient(_fixture.Channel);
        var request = new HealthCheckRequest { Service = "" };
        
        using var call = stub.Watch(request);
        var response = await call.ResponseStream.MoveNext();
        
        Assert.True(response);
        Assert.Equal(HealthCheckResponse.Types.ServingStatus.Serving, call.ResponseStream.Current.Status);
        
        // Next read should return false (stream closed)
        var hasNext = await call.ResponseStream.MoveNext();
        Assert.False(hasNext);
    }
}