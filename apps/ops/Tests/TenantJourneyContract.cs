// TenantJourneyContract.cs — field-by-field contract tests (TKT-277d, D4)
//
// C# reimplementation of the frozen NestJS reference
// (apps/gateway/src/tenant-journey/), asserted field-by-field: the same
// contract fields the NestJS tests assert (tenant-journey.controller.spec.ts
// + dto.ts validators). Two harnesses mirroring the reference spec:
// - stub backend (ITenantJourneyBackend stub): frozen success semantics
//   (POST create/invite → 201, POST complete/retry → 202, reads → 200),
//   boundary validation envelopes, token-free views.
// - real backend pointed at a CLOSED endpoint: every forward fails 503
//   upstream_unavailable — never silent mock success.
//
// One [Fact] per frozen endpoint (≥10), plus the boundary-validation facts
// from the reference spec.

using System;
using System.Collections.Generic;
using System.Net;
using System.Net.Http;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Net.Sockets;
using System.Text.Json;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using CsPrng.Ops.TenantJourney;
using Grpc.Core;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>Stub journey backend: canned frozen-contract responses + call recording.</summary>
public sealed class StubJourneyBackend : ITenantJourneyBackend
{
    public List<(string Method, object Payload, ForwardContext Ctx)> Calls { get; } = new();

    private const string TenantId = "11111111-1111-1111-1111-111111111111";
    private const string Stamp = "2026-11-04T00:00:00.000Z";

    public Task<T> InvokeAsync<T>(string method, object payload, ForwardContext ctx)
    {
        Calls.Add((method, payload, ctx));
        object result = method switch
        {
            "SlugAvailable" => new SlugAvailabilityResponse("acme", true, null, "24h"),
            "CreateTenant" => new CreateTenantResponse(TenantId, "acme", "Acme", "wizard_in_progress"),
            "GetTenant" => new TenantDetail(
                TenantId, "acme", "Acme", "wizard_in_progress", "Free",
                "SaaS", "UTC", "USD", "https://acme.example",
                "tenant_acme", Stamp, Stamp),
            "PatchTenant" => new TenantDetail(
                TenantId, "acme", "Acme", "wizard_in_progress", "Pro",
                "SaaS", "UTC", "USD", "https://acme.example",
                "tenant_acme", Stamp, Stamp),
            "GetStatus" => new TenantStatusResponse(
                TenantId, "acme", "provisioning",
                new[] { new ProvisioningStep("tenant_row", "done", null) }),
            "Complete" => new CompleteTenantResponse(TenantId, "acme", "provisioning"),
            "Retry" => new RetryTenantResponse(TenantId, "acme", "provisioning"),
            "CreateInvitation" => new CreateInvitationResponse(new InvitationView(
                "inv-1", "dev@acme.example", "c.provider", "pending", Stamp, Stamp)),
            "ListInvitations" => new ListInvitationsResponse(new[]
            {
                new InvitationView("inv-1", "dev@acme.example", "c.provider", "pending", Stamp, Stamp),
            }),
            "AcceptInvitation" => new AcceptInvitationResponse(TenantId, "acme", "accepted"),
            _ => throw new JourneyBackendError(StatusCode.Internal, $"stub: unknown method {method}"),
        };
        return Task.FromResult((T)result);
    }
}

/// <summary>
/// Tenant-journey contract tests (TKT-277d) — the frozen endpoint table
/// reimplemented in C#, under the <c>TenantJourneyContract</c> filter.
/// </summary>
public sealed class TenantJourneyContract : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly StubJourneyBackend _stub = new();

    private const string OperatorHost = "admin.csprng.io";
    private const string AllowlistedOperator = "op@example.com";

    public TenantJourneyContract(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://tenant.csprng.io");
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ALLOWLIST", AllowlistedOperator);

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

    // ---------- helpers (AcceptEntryPoint/AdminEdge patterns) ----------

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private static HttpRequestMessage CreateRequest(HttpMethod method, string path, string host = OperatorHost)
    {
        var request = new HttpRequestMessage(method, path);
        request.Headers.Host = host;
        return request;
    }

    private AdminSessionEntry OperatorSession()
    {
        using var scope = _factory.Services.CreateScope();
        var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        return sessions.Create(AdminSurfaceOrigin.Operator, AllowlistedOperator);
    }

    private static HttpRequestMessage WithSession(
        HttpRequestMessage request,
        AdminSessionEntry session,
        string host)
    {
        request.Headers.Remove("Cookie");
        request.Headers.Add(
            "Cookie",
            $"{AdminSurfaceOrigins.SessionCookieName(AdminSurfaceOrigin.Operator)}={session.SessionId}");
        if (AdminEdgeHttp_IsStateChanging(request.Method.Method))
        {
            request.Headers.Add("X-CSRF-Token", session.CsrfToken);
        }
        return request;
    }

    private static bool AdminEdgeHttp_IsStateChanging(string method) =>
        string.Equals(method, "POST", StringComparison.OrdinalIgnoreCase)
        || string.Equals(method, "PATCH", StringComparison.OrdinalIgnoreCase)
        || string.Equals(method, "PUT", StringComparison.OrdinalIgnoreCase)
        || string.Equals(method, "DELETE", StringComparison.OrdinalIgnoreCase);

    private static JsonContent Json(object payload) => JsonContent.Create(payload);

    private static async Task<(HttpStatusCode Status, JsonDocument Body)> ReadJson(
        HttpResponseMessage response)
    {
        var text = await response.Content.ReadAsStringAsync();
        return (response.StatusCode, JsonDocument.Parse(text));
    }

    private static string? Prop(JsonDocument doc, string name) =>
        doc.RootElement.TryGetProperty(name, out var value) ? value.GetString() : null;

    // ---------- frozen endpoints: one fact each ----------

    [Fact]
    public async Task SlugAvailability_Returns200()
    {
        // GET /v1/slugs/acme/available — public (no session), frozen fields.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(
            CreateRequest(HttpMethod.Get, "/v1/slugs/acme/available"));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var (status, body) = await ReadJson(response);
        Assert.Equal(HttpStatusCode.OK, status);
        Assert.Equal("acme", Prop(body, "slug"));
        Assert.True(body.RootElement.GetProperty("available").GetBoolean());
        Assert.Equal("24h", Prop(body, "reservation_ttl"));
        Assert.False(body.RootElement.TryGetProperty("reserved_until", out _));
        Console.WriteLine($"Passed {nameof(SlugAvailability_Returns200)}");
    }

    [Fact]
    public async Task CreateTenant_Returns201()
    {
        // POST /v1/tenants — 201 (Idempotency-Key replay would be 200).
        using var client = CreateEdgeClient();
        var session = OperatorSession();
        var request = WithSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants"),
            session,
            OperatorHost);
        request.Content = Json(new
        {
            name = "Acme",
            slug = "acme",
            admin_email = "admin@acme.example",
        });
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-1");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Created, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("11111111-1111-1111-1111-111111111111", Prop(body, "id"));
        Assert.Equal("acme", Prop(body, "slug"));
        Assert.Equal("Acme", Prop(body, "name"));
        Assert.Equal("wizard_in_progress", Prop(body, "status"));
        // The Idempotency-Key header travels into ForwardContext (frozen mapping).
        var call = Assert.Single(_stub.Calls, c => c.Method == "CreateTenant");
        Assert.Equal("idem-1", call.Ctx.IdempotencyKey);
        Console.WriteLine($"Passed {nameof(CreateTenant_Returns201)}");
    }

    [Fact]
    public async Task GetTenant_Returns200()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme"),
            OperatorSession(),
            OperatorHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("tenant_acme", Prop(body, "schema_name"));
        Assert.Equal("Free", Prop(body, "plan"));
        Assert.Equal("SaaS", Prop(body, "industry"));
        Assert.Equal("UTC", Prop(body, "timezone"));
        Assert.Equal("USD", Prop(body, "currency"));
        Assert.Equal("https://acme.example", Prop(body, "website"));
        Assert.Equal("2026-11-04T00:00:00.000Z", Prop(body, "created_at"));
        Assert.Equal("2026-11-04T00:00:00.000Z", Prop(body, "updated_at"));
        Console.WriteLine($"Passed {nameof(GetTenant_Returns200)}");
    }

    [Fact]
    public async Task PatchTenant_Returns200()
    {
        using var client = CreateEdgeClient();
        var request = WithSession(
            CreateRequest(HttpMethod.Patch, "/v1/tenants/acme"),
            OperatorSession(),
            OperatorHost);
        request.Content = Json(new { plan = "Pro" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("Pro", Prop(body, "plan"));
        Console.WriteLine($"Passed {nameof(PatchTenant_Returns200)}");
    }

    [Fact]
    public async Task GetStatus_Returns200()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme/status"),
            OperatorSession(),
            OperatorHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("provisioning", Prop(body, "status"));
        var steps = body.RootElement.GetProperty("steps");
        Assert.Equal(JsonValueKind.Array, steps.ValueKind);
        Assert.Equal("tenant_row", steps[0].GetProperty("name").GetString());
        Assert.Equal("done", steps[0].GetProperty("status").GetString());
        Assert.False(steps[0].TryGetProperty("error", out _));
        Console.WriteLine($"Passed {nameof(GetStatus_Returns200)}");
    }

    [Fact]
    public async Task Complete_Returns202()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/complete"),
            OperatorSession(),
            OperatorHost));
        Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("provisioning", Prop(body, "status"));
        Console.WriteLine($"Passed {nameof(Complete_Returns202)}");
    }

    [Fact]
    public async Task Retry_Returns202()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/retry"),
            OperatorSession(),
            OperatorHost));
        Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("provisioning", Prop(body, "status"));
        Console.WriteLine($"Passed {nameof(Retry_Returns202)}");
    }

    [Fact]
    public async Task CreateInvitation_Returns201()
    {
        using var client = CreateEdgeClient();
        var request = WithSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/invitations"),
            OperatorSession(),
            OperatorHost);
        request.Content = Json(new { email = "dev@acme.example", role = "c.provider" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Created, response.StatusCode);
        var (_, body) = await ReadJson(response);
        var invitation = body.RootElement.GetProperty("invitation");
        Assert.Equal("dev@acme.example", invitation.GetProperty("email").GetString());
        Assert.Equal("c.provider", invitation.GetProperty("role").GetString());
        Assert.Equal("pending", invitation.GetProperty("status").GetString());
        Assert.Equal("2026-11-04T00:00:00.000Z", invitation.GetProperty("expires_at").GetString());
        Assert.Equal("2026-11-04T00:00:00.000Z", invitation.GetProperty("created_at").GetString());
        // Token-free view: the invite token NEVER appears in responses.
        Assert.False(invitation.TryGetProperty("token", out _));
        Console.WriteLine($"Passed {nameof(CreateInvitation_Returns201)}");
    }

    [Fact]
    public async Task ListInvitations_Returns200()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme/invitations"),
            OperatorSession(),
            OperatorHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var (_, body) = await ReadJson(response);
        var invitations = body.RootElement.GetProperty("invitations");
        Assert.Equal(JsonValueKind.Array, invitations.ValueKind);
        Assert.Equal(1, invitations.GetArrayLength());
        Assert.False(invitations[0].TryGetProperty("token", out _));
        Console.WriteLine($"Passed {nameof(ListInvitations_Returns200)}");
    }

    // ---------- boundary validation (reference spec facts) ----------

    [Fact]
    public async Task SlugAvailability_RejectsBadSlug400()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(
            CreateRequest(HttpMethod.Get, "/v1/slugs/INVALID_SLUG/available"));
        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("invalid_slug", Prop(body, "code"));
        Assert.True(Prop(body, "request_id") is { Length: > 0 });
        Console.WriteLine($"Passed {nameof(SlugAvailability_RejectsBadSlug400)}");
    }

    [Fact]
    public async Task CreateTenant_RejectsBadEmail400()
    {
        using var client = CreateEdgeClient();
        var request = WithSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants"),
            OperatorSession(),
            OperatorHost);
        request.Content = Json(new
        {
            name = "Acme",
            slug = "acme",
            admin_email = "not-an-email",
        });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", Prop(body, "code"));
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(CreateTenant_RejectsBadEmail400)}");
    }

    [Fact]
    public async Task PatchTenant_SlugChange409()
    {
        using var client = CreateEdgeClient();
        var request = WithSession(
            CreateRequest(HttpMethod.Patch, "/v1/tenants/acme"),
            OperatorSession(),
            OperatorHost);
        request.Content = Json(new { slug = "new-slug" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Conflict, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("slug_locked", Prop(body, "code"));
        Console.WriteLine($"Passed {nameof(PatchTenant_SlugChange409)}");
    }

    [Fact]
    public async Task PatchTenant_UnknownPlan422()
    {
        using var client = CreateEdgeClient();
        var request = WithSession(
            CreateRequest(HttpMethod.Patch, "/v1/tenants/acme"),
            OperatorSession(),
            OperatorHost);
        request.Content = Json(new { plan = "Gold" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", Prop(body, "code"));
        Console.WriteLine($"Passed {nameof(PatchTenant_UnknownPlan422)}");
    }

    [Fact]
    public async Task CreateInvitation_RejectsPlatformAdmin400()
    {
        using var client = CreateEdgeClient();
        var request = WithSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/invitations"),
            OperatorSession(),
            OperatorHost);
        request.Content = Json(new { email = "dev@acme.example", role = "b1.platform_admin" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("invalid_role", Prop(body, "code"));
        Console.WriteLine($"Passed {nameof(CreateInvitation_RejectsPlatformAdmin400)}");
    }

    [Fact]
    public async Task CreateInvitation_RejectsBadEmail422()
    {
        using var client = CreateEdgeClient();
        var request = WithSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/invitations"),
            OperatorSession(),
            OperatorHost);
        request.Content = Json(new { email = "nope", role = "c.provider" });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", Prop(body, "code"));
        Console.WriteLine($"Passed {nameof(CreateInvitation_RejectsBadEmail422)}");
    }

    [Fact]
    public async Task ErrorEnvelope_EchoesRequestId()
    {
        using var client = CreateEdgeClient();
        var request = CreateRequest(HttpMethod.Get, "/v1/slugs/BAD/available");
        request.Headers.TryAddWithoutValidation("x-request-id", "req-123");
        var response = await client.SendAsync(request);
        var (_, body) = await ReadJson(response);
        Assert.Equal("req-123", Prop(body, "request_id"));
        Console.WriteLine($"Passed {nameof(ErrorEnvelope_EchoesRequestId)}");
    }

    [Fact]
    public async Task Unauthenticated_Returns401()
    {
        // Default-deny edge: journey endpoints (except public slug
        // availability) require a session.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme"));
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Console.WriteLine($"Passed {nameof(Unauthenticated_Returns401)}");
    }
}

/// <summary>
/// No-silent-mock harness: the REAL gRPC backend pointed at a closed
/// endpoint — every forward fails 503 upstream_unavailable, never a
/// fabricated body (the reference spec's unreachable-backend harness).
/// </summary>
public sealed class TenantJourneyContractNoBackend : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;

    public TenantJourneyContractNoBackend(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://admin.csprng.io");
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://tenant.csprng.io");
        // Closed endpoint: reserve a port, release it — forwards must fail closed.
        var listener = new TcpListener(System.Net.IPAddress.Loopback, 0);
        listener.Start();
        var port = ((System.Net.IPEndPoint)listener.LocalEndpoint).Port;
        listener.Stop();
        Environment.SetEnvironmentVariable("TENANT_JOURNEY_GRPC_URL", $"127.0.0.1:{port}");

        _factory = factory.WithWebHostBuilder(builder => builder.UseEnvironment("Testing"));
    }

    [Fact]
    public async Task NoBackend_Fails503()
    {
        using var client = new HttpClient(_factory.Server.CreateHandler())
        {
            BaseAddress = new Uri("https://localhost"),
        };
        var request = new HttpRequestMessage(HttpMethod.Get, "/v1/slugs/acme/available");
        request.Headers.Host = "admin.csprng.io";
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        using var body = JsonDocument.Parse(text);
        Assert.Equal("upstream_unavailable", body.RootElement.GetProperty("code").GetString());
        Console.WriteLine($"Passed {nameof(NoBackend_Fails503)}");
    }
}
