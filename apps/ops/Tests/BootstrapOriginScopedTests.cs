// BootstrapOriginScopedTests.cs — origin-scoped bootstrap predicate tests (TKT-352a / ADR-041 D4)
//
// The bootstrap-journey bearer bypass is operator-origin only. On the
// tenant origin — and for any unknown/unclassified origin — the predicate
// returns false: a matching method+path WITH an Authorization: Bearer ***
// header does NOT bypass the session check (fail closed). The operator
// origin keeps the 9-route exemption verbatim. CSRF on the tenant origin
// loses the passthrough identically.

using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using CsPrng.Ops.TenantJourney;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>
/// TKT-352a AC2/AC7 — the <c>BootstrapOriginScopedTests</c> filter. The
/// pre-existing <c>BootstrapExemptTests</c> (operator-origin baseline,
/// unchanged semantics) stays green alongside these.
/// </summary>
public sealed class BootstrapOriginScopedTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly StubJourneyBackend _stub = new();

    private const string OperatorHost = "admin.csprng.io";
    private const string TenantHost = "tenant.csprng.io";
    private const string UnknownHost = "unrelated.example.com";

    public BootstrapOriginScopedTests(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ALLOWLIST", "op@example.com");

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(_stub);
            });
        });
    }

    // ---------- helpers ----------

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new System.Uri("https://localhost") };

    private static HttpRequestMessage CreateRequest(HttpMethod method, string path, string host)
    {
        var request = new HttpRequestMessage(method, path);
        request.Headers.Host = host;
        request.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", "bootstrap-test-credential");
        return request;
    }

    private static HttpRequestMessage WithCsrf(HttpRequestMessage request, AdminSurfaceOrigin origin)
    {
        var csrfCookieName = AdminSurfaceOrigins.CsrfCookieName(origin);
        const string token = "test-csrf-token";
        request.Headers.Remove("Cookie");
        request.Headers.Add("Cookie", $"{csrfCookieName}={token}");
        request.Headers.Add("X-CSRF-Token", token);
        return request;
    }

    // ---------- AC2: tenant origin — the bypass is dead ----------

    [Fact]
    public async Task TenantOrigin_BootstrapBypassAbsent_GetJourneyRoute()
    {
        // GET is a safe method, so CSRF does not mask the auth check: the
        // bearer must NOT buy a 200 — the session check runs and denies 401.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost));
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        Assert.Contains("\"error\":\"unauthenticated\"", text.Replace(" ", string.Empty).Replace("\n", string.Empty));
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapBypassAbsent_GetJourneyRoute)}");
    }

    [Fact]
    public async Task TenantOrigin_BootstrapBypassAbsent_StateChanging()
    {
        // Even with the CSRF double-submit discharged, the tenant-origin
        // bootstrap bearer does not bypass the session check → 401 (and
        // nothing reaches the backend).
        using var client = CreateEdgeClient();
        var request = WithCsrf(
            CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost),
            AdminSurfaceOrigin.Tenant);
        request.Content = JsonContent.Create(new
        {
            name = "Acme",
            slug = "acme-bypasstest",
            admin_email = "admin@acme.example",
        });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapBypassAbsent_StateChanging)}");
    }

    [Fact]
    public async Task TenantOrigin_BootstrapBypassAbsent_CsrfStillChecked()
    {
        // On the tenant origin the CSRF passthrough for the bootstrap bearer
        // is dead too: a state-changing call without the double-submit is
        // 400 csrf-validation-failed, never forwarded.
        using var client = CreateEdgeClient();
        var request = CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost);
        request.Content = JsonContent.Create(new
        {
            name = "Acme",
            slug = "acme-bypasstest2",
            admin_email = "admin@acme.example",
        });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "CreateTenant");
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapBypassAbsent_CsrfStillChecked)}");
    }

    // ---------- operator origin — the exemption is intact ----------

    [Fact]
    public async Task OperatorOrigin_BootstrapAccepted()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", OperatorHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.Contains(_stub.Calls, c => c.Method == "GetTenant");
        Console.WriteLine($"Passed {nameof(OperatorOrigin_BootstrapAccepted)}");
    }

    // ---------- unknown origin — no passthrough ----------

    [Fact]
    public async Task UnknownOrigin_PassthroughAbsent()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", UnknownHost));
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(UnknownOrigin_PassthroughAbsent)}");
    }
}
