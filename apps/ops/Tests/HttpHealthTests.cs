// HttpHealthTests.cs - HTTP health contract tests (TKT-061)
using System.Net;
using System.Net.Http;
using System.Threading.Tasks;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>
/// HTTP health contract tests (platform parity with gateway/ai/signal).
/// </summary>
public sealed class HttpHealthTests : IClassFixture<WebApplicationFactory<Program>>
    {
        private readonly WebApplicationFactory<Program> _factory;
        private readonly HttpClient _client;

        public HttpHealthTests(WebApplicationFactory<Program> factory)
        {
            _factory = factory.WithWebHostBuilder(builder =>
            {
                builder.ConfigureServices(services =>
                {
                    // Override config for testing with random ports
                    services.AddSingleton(Config.FromEnvironment());
                });
                builder.UseEnvironment("Testing");
            });

            _client = _factory.CreateClient();
        }

        [Fact]
        public async Task Healthz_ReturnsOk()
        {
            // Act
            var response = await _client.GetAsync("/healthz");

            // Assert
            Assert.Equal(HttpStatusCode.OK, response.StatusCode);
            var content = await response.Content.ReadAsStringAsync();
            Assert.Equal("{\"status\":\"ok\"}", content);
            Assert.Equal("application/json", response.Content.Headers.ContentType?.MediaType);
        }

        [Fact]
        public async Task Readyz_ReturnsOk()
        {
            // Act
            var response = await _client.GetAsync("/readyz");

            // Assert
            Assert.Equal(HttpStatusCode.OK, response.StatusCode);
            var content = await response.Content.ReadAsStringAsync();
            Assert.Equal("{\"status\":\"ok\"}", content);
            Assert.Equal("application/json", response.Content.Headers.ContentType?.MediaType);
        }

        [Fact]
        public async Task Metrics_ReturnsPrometheusStub()
        {
            // Act
            var response = await _client.GetAsync("/metrics");

            // Assert
            Assert.Equal(HttpStatusCode.OK, response.StatusCode);
            var content = await response.Content.ReadAsStringAsync();
            Assert.Contains("csprng_ops_requests_total", content);
            Assert.Contains("# HELP", content);
            Assert.Contains("# TYPE", content);
            Assert.Equal("text/plain; version=0.0.4", response.Content.Headers.ContentType?.ToString());
        }
}