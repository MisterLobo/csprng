// ConfigTests.cs - Configuration tests (TKT-061)
using Xunit;

namespace CsPrng.Ops.Tests;

public sealed class ConfigTests
{
    [Fact]
    public void DefaultPorts_AreCollisionFree()
    {
        // Arrange: clear env vars to test defaults
        var originalPort = Environment.GetEnvironmentVariable("PORT");
        var originalGrpcPort = Environment.GetEnvironmentVariable("GRPC_PORT");
        var originalSignalUrl = Environment.GetEnvironmentVariable("SIGNAL_GRPC_URL");

        try
        {
            Environment.SetEnvironmentVariable("PORT", null);
            Environment.SetEnvironmentVariable("GRPC_PORT", null);
            Environment.SetEnvironmentVariable("SIGNAL_GRPC_URL", null);

            // Act
            var config = Config.FromEnvironment();

            // Assert: collision-free defaults per ports.md
            Assert.Equal(8082, config.HttpPort);   // Free from core 8080, ai 8081
            Assert.Equal(50054, config.GrpcPort);  // Free from signal 50051, gateway 50052, ai 50053
            Assert.Equal("localhost:50051", config.SignalGrpcUrl);
            Assert.Equal(TimeSpan.FromSeconds(5), config.ProxyDeadline);
        }
        finally
        {
            // Restore
            if (originalPort != null) Environment.SetEnvironmentVariable("PORT", originalPort);
            if (originalGrpcPort != null) Environment.SetEnvironmentVariable("GRPC_PORT", originalGrpcPort);
            if (originalSignalUrl != null) Environment.SetEnvironmentVariable("SIGNAL_GRPC_URL", originalSignalUrl);
        }
    }

    [Theory]
    [InlineData("8082", 8082)]
    [InlineData("50054", 50054)]
    [InlineData("3000", 3000)]
    public void ParsePort_ValidInput_ReturnsParsedValue(string input, int expected)
    {
        var original = Environment.GetEnvironmentVariable("PORT");
        try
        {
            Environment.SetEnvironmentVariable("PORT", input);
            var config = Config.FromEnvironment();
            Assert.Equal(expected, config.HttpPort);
        }
        finally
        {
            if (original != null) Environment.SetEnvironmentVariable("PORT", original);
            else Environment.SetEnvironmentVariable("PORT", null);
        }
    }

    [Theory]
    [InlineData("invalid")]
    [InlineData("")]
    [InlineData("99999")]
    [InlineData("-1")]
    public void ParsePort_InvalidInput_ReturnsFallback(string input)
    {
        var original = Environment.GetEnvironmentVariable("PORT");
        try
        {
            Environment.SetEnvironmentVariable("PORT", input);
            var config = Config.FromEnvironment();
            Assert.Equal(8082, config.HttpPort); // fallback
        }
        finally
        {
            if (original != null) Environment.SetEnvironmentVariable("PORT", original);
            else Environment.SetEnvironmentVariable("PORT", null);
        }
    }
}