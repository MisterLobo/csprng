// BootstrapExemptTests.cs — ops-edge bootstrap-journey exempt tests (TKT-320 Item 1)
//
// A caller holding a valid bootstrap credential (no admin session cookie)
// must pass AdminAuthMiddleware/AdminCsrfMiddleware on the 9 bootstrap-
// journey routes and reach the backend; a matching route WITHOUT a bearer
// still falls through to the session check (401). The edge never verifies
// the bearer — Core ValidateBootstrapCredential is the sole verifier — so
// these tests use an opaque placeholder credential and assert the edge
// does not return 401 (success codes come from the stub journey backend,
// exactly as in TenantJourneyContract).
//
// Harness mirrors TenantJourneyContract.CreateEdgeClient/CreateRequest
// (:108-111): same WebApplicationFactory<Program> fixture, same env,
// stub ITenantJourneyBackend, operator host, no session cookie.

using System.Net;
using System.Net.Http;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Threading.Tasks;
using CsPrng.Ops.TenantJourney;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>
/// Bootstrap-journey exempt tests (TKT-320) — the <c>Bootstrap</c>
/// substring in every case name is what the ticket's fail-closed
/// <c>--list-tests | grep -c Bootstrap</c> count bar measures.
/// </summary>
public sealed class BootstrapExemptTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly StubJourneyBackend _stub = new();

    private const string OperatorHost = "admin.csprng.io";

    public BootstrapExemptTests(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://tenant.csprng.io");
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

    // ---------- helpers (TenantJourneyContract :108-116) ----------

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private static HttpRequestMessage CreateRequest(HttpMethod method, string path, string host = OperatorHost)
    {
        var request = new HttpRequestMessage(method, path);
        request.Headers.Host = host;
        return request;
    }

    private static HttpRequestMessage WithBootstrapBearer(HttpRequestMessage request)
    {
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", "bootstrap-test-credential");
        return request;
    }
    // ---------------------------------------------------------------

    [Fact]
    public async Task Bootstrap_PostTenants_Not401()
    {
        // AC2: POST /v1/tenants + bearer, no session -> reaches backend (201).
        using var client = CreateEdgeClient();
        var request = WithBootstrapBearer(CreateRequest(HttpMethod.Post, "/v1/tenants"));
        request.Content = JsonContent.Create(new
        {
            name = "Acme",
            slug = "acme",
            admin_email = "admin@acme.example",
        });
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-bootstrap-1");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Created, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_PostTenants_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_PatchTenant_Not401()
    {
        // AC3: PATCH /v1/tenants/:slug + bearer, no session -> 200.
        using var client = CreateEdgeClient();
        var request = WithBootstrapBearer(CreateRequest(HttpMethod.Patch, "/v1/tenants/acme"));
        request.Content = JsonContent.Create(new { plan = "Pro" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_PatchTenant_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_PostComplete_Not401()
    {
        // AC4: POST /v1/tenants/:slug/complete + bearer, no session -> 202.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithBootstrapBearer(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/complete")));
        Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_PostComplete_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_PostRetry_Not401()
    {
        // AC5: POST /v1/tenants/:slug/retry + bearer, no session -> 202.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithBootstrapBearer(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/retry")));
        Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_PostRetry_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_PostInvitations_Not401()
    {
        // AC6: POST /v1/tenants/:slug/invitations + bearer, no session -> 201.
        using var client = CreateEdgeClient();
        var request = WithBootstrapBearer(CreateRequest(HttpMethod.Post, "/v1/tenants/acme/invitations"));
        request.Content = JsonContent.Create(new { email = "dev@acme.example", role = "c.provider" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Created, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_PostInvitations_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_GetTenant_Not401()
    {
        // AC7: GET /v1/tenants/:slug + bearer, no session -> 200.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithBootstrapBearer(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme")));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_GetTenant_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_GetStatus_Not401()
    {
        // AC8: GET /v1/tenants/:slug/status + bearer, no session -> 200.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithBootstrapBearer(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme/status")));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_GetStatus_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_GetInvitations_Not401()
    {
        // AC9: GET /v1/tenants/:slug/invitations + bearer, no session -> 200.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithBootstrapBearer(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme/invitations")));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_GetInvitations_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_GetPolicyCatalogue_Not401()
    {
        // AC10: GET /v1/policy/catalogue + bearer, no session -> NOT 401.
        // No catalogue endpoint is mapped on this edge, so a request that
        // passes auth reaches the default-deny fallback (404) — the proof
        // is the absence of the edge 401, not a 200 body.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithBootstrapBearer(
            CreateRequest(HttpMethod.Get, "/v1/policy/catalogue")));
        Assert.NotEqual(HttpStatusCode.Unauthorized, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_GetPolicyCatalogue_Not401)}");
    }

    [Fact]
    public async Task Bootstrap_PostTenants_NoCsrf400()
    {
        // AC13: state-changing bootstrap-journey request with a bearer and
        // no session/CSRF token is NOT stopped by AdminCsrfMiddleware —
        // the response is not the 400 csrf-validation-failed body.
        using var client = CreateEdgeClient();
        var request = WithBootstrapBearer(CreateRequest(HttpMethod.Post, "/v1/tenants"));
        request.Content = JsonContent.Create(new
        {
            name = "Acme",
            slug = "acme",
            admin_email = "admin@acme.example",
        });
        var response = await client.SendAsync(request);
        var text = await response.Content.ReadAsStringAsync();
        Assert.NotEqual(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.DoesNotContain("csrf-validation-failed", text);
        Assert.Equal(HttpStatusCode.Created, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_PostTenants_NoCsrf400)}");
    }

    [Fact]
    public async Task Bootstrap_GetTenantWithoutBearer_Returns401()
    {
        // AC11 companion: a journey route with NO bearer and no session
        // still falls through to the session check -> 401 (default-deny
        // preserved; GET is a safe method so CSRF does not mask it).
        // The pre-existing Unauthenticated_Returns401 pins the same
        // behaviour for the session-less caller.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme"));
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Bootstrap_GetTenantWithoutBearer_Returns401)}");
    }
}
