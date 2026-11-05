// AdminEdgeAnyOriginTests.cs - Dev-only allow-any-origin switch tests (TKT-277)
// Unit-level coverage of the ADMIN_EDGE_ALLOW_ANY_ORIGIN gate: with the switch
// on, AdminCorsPolicyMiddleware reflects any Origin and
// AdminAcceptGateMiddleware treats any Host as the tenant entry point (token
// shape still enforced); with it off (default) both behave as before.

using System;
using System.Threading.Tasks;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Logging.Abstractions;
using Xunit;
using CsPrng.Ops.AdminEdge;

namespace CsPrng.Ops.Tests;

public sealed class AdminEdgeAnyOrigin
{
    private static AdminEdgeOptions Options(bool allowAny) =>
        AdminEdgeOptions.FromEnvironment() with { AllowAnyOrigin = allowAny };

    private static DefaultHttpContext Context(string method, string path, string host)
    {
        var context = new DefaultHttpContext();
        context.Request.Method = method;
        context.Request.Path = path;
        context.Request.Host = new HostString(host);
        context.Response.Body = new System.IO.MemoryStream();
        return context;
    }

    [Fact]
    public async Task CorsReflectsAnyOriginWhenSwitchOn()
    {
        var called = false;
        var middleware = new AdminCorsPolicyMiddleware(
            _ => { called = true; return Task.CompletedTask; },
            Options(allowAny: true));
        var context = Context("GET", "/healthz", "admin.csprng.io");
        context.Request.Headers.Origin = "https://evil.example.com";

        await middleware.InvokeAsync(context);

        Assert.True(called);
        Assert.Equal("https://evil.example.com", context.Response.Headers["Access-Control-Allow-Origin"].ToString());
        Assert.Equal("true", context.Response.Headers["Access-Control-Allow-Credentials"].ToString());
        Console.WriteLine($"Passed {nameof(CorsReflectsAnyOriginWhenSwitchOn)}");
    }

    [Fact]
    public async Task CorsPreflightReflectsAnyOriginWhenSwitchOn()
    {
        var middleware = new AdminCorsPolicyMiddleware(
            _ => Task.CompletedTask,
            Options(allowAny: true));
        var context = Context("OPTIONS", "/auth/login", "admin.csprng.io");
        context.Request.Headers.Origin = "http://localhost:5173";
        context.Request.Headers["Access-Control-Request-Method"] = "POST";
        context.Request.Headers["Access-Control-Request-Headers"] = "Idempotency-Key";

        await middleware.InvokeAsync(context);

        Assert.Equal("http://localhost:5173", context.Response.Headers["Access-Control-Allow-Origin"].ToString());
        Assert.Equal("POST", context.Response.Headers["Access-Control-Allow-Methods"].ToString());
        Assert.Equal("Idempotency-Key", context.Response.Headers["Access-Control-Allow-Headers"].ToString());
        Console.WriteLine($"Passed {nameof(CorsPreflightReflectsAnyOriginWhenSwitchOn)}");
    }

    [Fact]
    public async Task CorsStillRejectsUnknownOriginWhenSwitchOff()
    {
        var called = false;
        var middleware = new AdminCorsPolicyMiddleware(
            _ => { called = true; return Task.CompletedTask; },
            Options(allowAny: false));
        var context = Context("GET", "/healthz", "admin.csprng.io");
        context.Request.Headers.Origin = "https://evil.example.com";

        await middleware.InvokeAsync(context);

        Assert.False(called);
        Assert.Equal(StatusCodes.Status403Forbidden, context.Response.StatusCode);
        Assert.False(context.Response.Headers.ContainsKey("Access-Control-Allow-Origin"));
        Console.WriteLine($"Passed {nameof(CorsStillRejectsUnknownOriginWhenSwitchOff)}");
    }

    [Fact]
    public async Task AcceptGateAppliesTokenCheckOnUnknownHostWhenSwitchOn()
    {
        var called = false;
        var gateOptions = AdminAcceptGateOptions.FromEnvironment();
        var middleware = new AdminAcceptGateMiddleware(
            _ => { called = true; return Task.CompletedTask; },
            Options(allowAny: true),
            gateOptions,
            new AdminAcceptGateLimiter(gateOptions),
            new AdminAcceptDenials(new InMemoryAdminAcceptDenialSink()),
            NullLogger<AdminAcceptGateMiddleware>.Instance);
        // Unknown dev host + malformed token ("!" is not base64url): the gate
        // must deny 400, proving any-Host was admitted as the tenant surface
        // while the token check itself is NOT weakened.
        var context = Context("GET", "/v1/invitations/not!valid/accept", "localhost");

        await middleware.InvokeAsync(context);

        Assert.False(called);
        Assert.Equal(StatusCodes.Status400BadRequest, context.Response.StatusCode);
        Console.WriteLine($"Passed {nameof(AcceptGateAppliesTokenCheckOnUnknownHostWhenSwitchOn)}");
    }

    [Fact]
    public async Task AcceptGatePassesThroughUnknownHostWhenSwitchOff()
    {
        var called = false;
        var gateOptions = AdminAcceptGateOptions.FromEnvironment();
        var middleware = new AdminAcceptGateMiddleware(
            _ => { called = true; return Task.CompletedTask; },
            Options(allowAny: false),
            gateOptions,
            new AdminAcceptGateLimiter(gateOptions),
            new AdminAcceptDenials(new InMemoryAdminAcceptDenialSink()),
            NullLogger<AdminAcceptGateMiddleware>.Instance);
        var context = Context("GET", "/v1/invitations/not!valid/accept", "localhost");

        await middleware.InvokeAsync(context);

        Assert.True(called);
        Console.WriteLine($"Passed {nameof(AcceptGatePassesThroughUnknownHostWhenSwitchOff)}");
    }

    [Fact]
    public void AllowAnyOriginDefaultsFalse()
    {
        Environment.SetEnvironmentVariable("ADMIN_EDGE_ALLOW_ANY_ORIGIN", null);
        Assert.False(AdminEdgeOptions.FromEnvironment().AllowAnyOrigin);
        Console.WriteLine($"Passed {nameof(AllowAnyOriginDefaultsFalse)}");
    }
}
