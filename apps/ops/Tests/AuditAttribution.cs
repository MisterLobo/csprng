// AuditAttribution.cs — per-identity audit attribution (TKT-277d, D6(f))
//
// Every admin-edge audit record names BOTH the origin AND the identity class:
// operator-origin acts carry the operator-allowlist identity; tenant-origin
// acts carry the founder tenant-scope identity (tenant_id-scoped, ADR-025).
// The two classes are disjoint — a cross-tenant operator act and a
// tenant-scoped founder act are never confusable.

using System;
using System.Linq;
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
/// Per-identity audit attribution tests (TKT-277d) — D6(f), under the
/// <c>AuditAttribution</c> filter.
/// </summary>
public sealed class AuditAttribution : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly StubJourneyBackend _stub = new();

    private const string OperatorHost = "admin.csprng.io";
    private const string TenantHost = "tenant.csprng.io";
    private const string AllowlistedOperator = "op@example.com";
    private const string FounderIdentity = "tenant:33333333-3333-3333-3333-333333333333:founder@acme.example";

    private static int _counter;

    public AuditAttribution(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ALLOWLIST", AllowlistedOperator);

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(_stub);
                // TKT-316o: the audit subject is attribution, not the
                // passport; give the first-admin accept a working mint seam.
                services.RemoveAll<IPassportBacking>();
                services.AddSingleton<IPassportBacking, OkPassportBacking>();
            });
        });
    }

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private InMemoryAdminJourneyAuditSink AuditSink()
    {
        using var scope = _factory.Services.CreateScope();
        return scope.ServiceProvider.GetRequiredService<InMemoryAdminJourneyAuditSink>();
    }

    private AdminSessionEntry Session(AdminSurfaceOrigin origin, string identity)
    {
        using var scope = _factory.Services.CreateScope();
        var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        if (origin == AdminSurfaceOrigin.Tenant)
        {
            // TKT-352a: tenant-origin sessions carry the structured tenant
            // binding the slug compare requires (accept-stamped in prod;
            // stamped here at the same seam).
            return sessions.Create(origin, identity, "33333333-3333-3333-3333-333333333333", "acme", "b2.org_admin", "founder@acme.example");
        }
        return sessions.Create(origin, identity);
    }

    private static HttpRequestMessage JourneyRequest(
        HttpMethod method,
        string path,
        string host,
        AdminSurfaceOrigin origin,
        AdminSessionEntry session,
        object? payload = null)
    {
        var request = new HttpRequestMessage(method, path);
        request.Headers.Host = host;
        var cookies = $"{origin.SessionCookieName()}={session.SessionId}";
        if (method == HttpMethod.Post || method == HttpMethod.Patch || method == HttpMethod.Put || method == HttpMethod.Delete)
        {
            request.Headers.Add("X-CSRF-Token", session.CsrfToken);
        }
        request.Headers.Add("Cookie", cookies);
        request.Content = payload is null ? null : JsonContent.Create(payload);
        return request;
    }

    [Fact]
    public async Task OperatorOriginNamesOperatorIdentity()
    {
        var before = AuditSink().Records.Count;
        using var client = CreateEdgeClient();
        var session = Session(AdminSurfaceOrigin.Operator, AllowlistedOperator);

        var response = await client.SendAsync(JourneyRequest(
            HttpMethod.Post,
            "/v1/tenants",
            OperatorHost,
            AdminSurfaceOrigin.Operator,
            session,
            new { name = "Acme", slug = "acme", admin_email = "admin@acme.example" }));
        Assert.Equal(HttpStatusCode.Created, response.StatusCode);

        var record = Assert.Single(AuditSink().Records.Skip(before));
        Assert.Equal(AdminSurfaceOrigin.Operator, record.Origin);
        Assert.Equal(AdminJourneyAuditIdentity.Operator, record.IdentityClass);
        Assert.Equal(AllowlistedOperator, record.Identity);
        Assert.Equal("CreateTenant", record.Action);
        Console.WriteLine($"Passed {nameof(OperatorOriginNamesOperatorIdentity)}");
    }

    [Fact]
    public async Task PlanConfirmPatchAuditsLiteralTenantPlanConfirmed()
    {
        // TKT-316h (ADR-012a D8/D-9): a plan-carrying PATCH records the
        // literal TenantPlanConfirmed action on the success path —
        // never a Go constant, fire-and-forget as before — with
        // mask-only detail (slug + opaque plan_key; never a
        // subscription id). Non-plan patches keep "PatchTenant".
        var before = AuditSink().Records.Count;
        using var client = CreateEdgeClient();
        var session = Session(AdminSurfaceOrigin.Tenant, FounderIdentity);

        var planResponse = await client.SendAsync(JourneyRequest(
            HttpMethod.Patch,
            "/v1/tenants/acme",
            TenantHost,
            AdminSurfaceOrigin.Tenant,
            session,
            new { plan = "Pro" }));
        Assert.Equal(HttpStatusCode.OK, planResponse.StatusCode);

        var planRecord = Assert.Single(AuditSink().Records.Skip(before));
        Assert.Equal("TenantPlanConfirmed", planRecord.Action);
        Assert.Contains("slug=acme", planRecord.Detail);
        Assert.Contains("plan_key=Pro", planRecord.Detail);
        Assert.DoesNotContain("subscription_id", planRecord.Detail, StringComparison.OrdinalIgnoreCase);

        before = AuditSink().Records.Count;
        var nameResponse = await client.SendAsync(JourneyRequest(
            HttpMethod.Patch,
            "/v1/tenants/acme",
            TenantHost,
            AdminSurfaceOrigin.Tenant,
            session,
            new { name = "Acme Renamed" }));
        Assert.Equal(HttpStatusCode.OK, nameResponse.StatusCode);

        var nameRecord = Assert.Single(AuditSink().Records.Skip(before));
        Assert.Equal("PatchTenant", nameRecord.Action);
        Console.WriteLine($"Passed {nameof(PlanConfirmPatchAuditsLiteralTenantPlanConfirmed)}");
    }

    [Fact]
    public async Task TenantOriginNamesFounderIdentity()
    {
        var before = AuditSink().Records.Count;
        using var client = CreateEdgeClient();
        var session = Session(AdminSurfaceOrigin.Tenant, FounderIdentity);

        var response = await client.SendAsync(JourneyRequest(
            HttpMethod.Get,
            "/v1/tenants/acme",
            TenantHost,
            AdminSurfaceOrigin.Tenant,
            session));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);

        var record = Assert.Single(AuditSink().Records.Skip(before));
        Assert.Equal(AdminSurfaceOrigin.Tenant, record.Origin);
        Assert.Equal(AdminJourneyAuditIdentity.Founder, record.IdentityClass);
        Assert.Equal(FounderIdentity, record.Identity);
        Assert.Equal("GetTenant", record.Action);

        // Never confusable: operator records never carry the founder class
        // and tenant records never carry the operator class.
        var records = AuditSink().Records;
        Assert.DoesNotContain(records, r => r.Origin == AdminSurfaceOrigin.Operator
            && r.IdentityClass == AdminJourneyAuditIdentity.Founder);
        Assert.DoesNotContain(records, r => r.Origin == AdminSurfaceOrigin.Tenant
            && r.IdentityClass == AdminJourneyAuditIdentity.Operator);
        Console.WriteLine($"Passed {nameof(TenantOriginNamesFounderIdentity)}");
    }

    [Fact]
    public async Task AcceptAuditsAsFounderOnTenantOrigin()
    {
        // The accept transition's audit record: tenant origin + founder
        // class + tenant-scoped founder identity (D6(f) on the mint act).
        var token = $"audit-token-{System.Threading.Interlocked.Increment(ref _counter)}";
        using (var scope = _factory.Services.CreateScope())
        {
            var store = scope.ServiceProvider.GetRequiredService<InMemoryAdminInviteTokenStore>();
            store.Add(new AdminInviteRecord(
                AdminAcceptDenial.HashToken(token),
                "33333333-3333-3333-3333-333333333333",
                "b2.org_admin",
                "founder@acme.example",
                DateTimeOffset.UtcNow.AddHours(1),
                Consumed: false));
        }

        var before = AuditSink().Records.Count;
        using var client = CreateEdgeClient();
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/invitations/{token}/accept");
        request.Headers.Host = TenantHost;
        const string csrf = "audit-csrf";
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrf}");
        request.Headers.Add("X-CSRF-Token", csrf);
        request.Content = JsonContent.Create(new { email = "founder@acme.example", record = "AQID" });

        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);

        var record = Assert.Single(AuditSink().Records.Skip(before));
        Assert.Equal(AdminSurfaceOrigin.Tenant, record.Origin);
        Assert.Equal(AdminJourneyAuditIdentity.Founder, record.IdentityClass);
        Assert.Equal(FounderIdentity, record.Identity);
        Assert.Equal("InviteAccept", record.Action);
        Console.WriteLine($"Passed {nameof(AcceptAuditsAsFounderOnTenantOrigin)}");
    }
}
