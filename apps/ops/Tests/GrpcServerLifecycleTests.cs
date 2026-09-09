// GrpcServerLifecycleTests.cs - gRPC server lifecycle tests (TKT-061)
using System.Threading.Tasks;
using Grpc.AspNetCore.Server;
using Grpc.Core;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>
/// gRPC server lifecycle tests (start/stop, graceful shutdown).
/// </summary>
public sealed class GrpcServerLifecycleTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;

    public GrpcServerLifecycleTests(WebApplicationFactory<Program> factory)
    {
        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.ConfigureServices(services =>
            {
                services.AddSingleton(Config.FromEnvironment());
            });
            builder.UseEnvironment("Testing");
        });
    }

    [Fact]
    public async Task Application_StartsAndStopsGracefully()
    {
        // Act: Create client (triggers startup)
        var client = _factory.CreateClient();
        
        // Assert: HTTP health works
        var response = await client.GetAsync("/healthz");
        Assert.Equal(System.Net.HttpStatusCode.OK, response.StatusCode);
        
        // Dispose factory (triggers shutdown)
        await _factory.DisposeAsync();
        
        // If we reach here without exception, shutdown was graceful
        Assert.True(true);
    }

    [Fact]
    public async Task GrpcServices_AreRegisteredInDI()
    {
        // Arrange
        using var scope = _factory.Services.CreateScope();
        
        // Act & Assert: Verify servicers are registered
        var healthServicer = scope.ServiceProvider.GetService<HealthServicer>();
        var signalProxy = scope.ServiceProvider.GetService<SignalProxy>();
        
        Assert.NotNull(healthServicer);
        Assert.NotNull(signalProxy);
    }

    [Fact]
    public void AddOpsGrpcServices_RegistersRequiredServices()
    {
        // Arrange
        var services = new Microsoft.Extensions.DependencyInjection.ServiceCollection();
        services.AddLogging();
        services.AddSingleton(Config.FromEnvironment());
        
        // Act
        services.AddOpsGrpcServices();
        var provider = services.BuildServiceProvider();
        
        // Assert
        var healthServicer = provider.GetService<HealthServicer>();
        var signalProxy = provider.GetService<SignalProxy>();
        
        Assert.NotNull(healthServicer);
        Assert.NotNull(signalProxy);
    }
}