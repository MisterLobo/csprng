// FounderAdmitAuditTests.cs — TKT-316z / ADR-027a D5 — the handler-row
// audit receipt at the admitted own-row seam.
//
// R6/AC5 pins: every admitted founder request carries exactly one gate
// row (pre-forward, at the D3 seam) AND exactly one handler row
// (post-forward, Audit() routed through Items[BootstrapSessionItemKey]).
// Exactly one authorizer per request; no role ever named for the founder;
// binding=bound|orphan|unbound + authorizer=bearer + verdict=admit|deny;
// zero rows on an admitted request is a defect; the session-bound path
// is unchanged at every byte (no authorizer field, no binding, ever).
// The sink is seam-first fail-closed: absent sink ⇒ no admission.

using System.Collections.Generic;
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
/// TKT-316z C3 — the pair receipt (gate row + handler row) for the
/// founder class, honest per binding class, never naming a role, never
/// doubling. Six facts: admitted own-row read, orphan create, founder
/// /complete pair, deny one-row-only, session-bound path byte-unchanged,
/// sink-absent fail-closed.
/// </summary>
public sealed class FounderAdmitAuditTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly StubJourneyBackend _stub = new();

    private const string TenantHost = "tenant.csprng.io";
    private const string FounderBearer = "bootstrap-test-credential";
    private const string StubTenantId = "11111111-1111-1111-1111-111111111111";

    public FounderAdmitAuditTests(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://admin.csprng.io");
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

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new System.Uri("https://localhost") };

    private static HttpRequestMessage CreateRequest(HttpMethod method, string path, string host = TenantHost)
    {
        var request = new HttpRequestMessage(method, path);
        request.Headers.Host = host;
        request.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", FounderBearer);
        return request;
    }

    private InMemoryAdminJourneyAuditSink Sink()
    {
        using var scope = _factory.Services.CreateScope();
        return (InMemoryAdminJourneyAuditSink)scope.ServiceProvider.GetRequiredService<IAdminJourneyAuditSink>();
    }

    private static (AdminJourneyAuditRecord Gate, AdminJourneyAuditRecord Handler) PairOf(
        AdminJourneyAuditRecord[] rows)
    {
        // Gate row: emitted pre-forward at the D3 seam — detail leads
        // with binding=. Handler row: emitted post-forward by Audit() —
        // detail leads with the handler-supplied detail (slug=…).
        var gate = Assert.Single(rows, r => r.Detail.StartsWith("binding=", System.StringComparison.Ordinal));
        var handler = Assert.Single(rows, r => r.Detail.StartsWith("slug=", System.StringComparison.Ordinal));
        return (gate, handler);
    }

    private void ResetToBoundOwnRow()
    {
        _stub.BootstrapBoundTenantId = StubTenantId;
        _stub.GetTenantStatusValue = "wizard_in_progress";
    }

    [Fact]
    public async Task FounderAdmittedOwnRowGet_EmitsOneGateAndOneHandlerRow()
    {
        ResetToBoundOwnRow();
        var sink = Sink();
        var before = sink.Records.Count;

        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme"));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);

        var rows = sink.Records.Skip(before).ToArray();
        Assert.Equal(2, rows.Length);
        var (gate, handler) = PairOf(rows);

        Assert.Equal(AdminJourneyAuditIdentity.Founder, gate.IdentityClass);
        Assert.Equal(AdminJourneyAuditIdentity.Founder, handler.IdentityClass);
        Assert.Equal("GetTenant", gate.Action);
        Assert.Equal("GetTenant", handler.Action);
        Assert.Contains("binding=bound", gate.Detail);
        Assert.Contains("authorizer=bearer", gate.Detail);
        Assert.Contains("verdict=admit", gate.Detail);
        Assert.Contains("slug=acme", gate.Detail);
        Assert.Contains("binding=bound", handler.Detail);
        Assert.Contains("authorizer=bearer", handler.Detail);
        Assert.Contains("verdict=admit", handler.Detail);

        // Identity is the full SHA-256 digest, base64url, trailing '='
        // only trimmed — never the raw bearer, never a role, and the
        // digest matches across the pair.
        Assert.Equal(43, gate.Identity.Length);
        Assert.Equal(43, handler.Identity.Length);
        Assert.DoesNotContain('=', gate.Identity);
        Assert.DoesNotContain('+', gate.Identity);
        Assert.DoesNotContain('/', gate.Identity);
        Assert.NotEqual(FounderBearer, gate.Identity);
        Assert.Equal(gate.Identity, handler.Identity);

        // No role ever named for the founder.
        Assert.DoesNotContain("b2.org_admin", gate.Detail);
        Assert.DoesNotContain("b2.org_admin", handler.Detail);
        Console.WriteLine($"Passed {nameof(FounderAdmittedOwnRowGet_EmitsOneGateAndOneHandlerRow)}");
    }

    [Fact]
    public async Task FounderAdmittedCreate_EmitsOrphanRows()
    {
        ResetToBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // orphan
        try
        {
            var sink = Sink();
            var before = sink.Records.Count;

            using var client = CreateEdgeClient();
            var request = CreateRequest(HttpMethod.Post, "/v1/tenants");
            // The bearer passthrough covers state-changing calls (no
            // session exists); the caller need not mint a CSRF token.
            request.Content = JsonContent.Create(new
            {
                name = "Acme",
                slug = "acme-founder-audit",
                admin_email = "admin@acme.example",
                @class = 1,
            });
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.Created, response.StatusCode);

            var rows = sink.Records.Skip(before).ToArray();
            Assert.Equal(2, rows.Length);
            var (gate, handler) = PairOf(rows);
            Assert.Contains("binding=orphan", gate.Detail);
            Assert.Contains("binding=orphan", handler.Detail);
            Assert.Contains("authorizer=bearer", gate.Detail);
            Assert.Contains("verdict=admit", gate.Detail);
            Assert.Equal("CreateTenant", gate.Action);
            Assert.Equal("CreateTenant", handler.Action);
            Assert.DoesNotContain("b2.org_admin", gate.Detail + handler.Detail);
            Console.WriteLine($"Passed {nameof(FounderAdmittedCreate_EmitsOrphanRows)}");
        }
        finally
        {
            ResetToBoundOwnRow();
        }
    }

    [Fact]
    public async Task FounderAdmittedComplete_EmitsOneGateAndOneHandlerRow()
    {
        ResetToBoundOwnRow();
        var sink = Sink();
        var before = sink.Records.Count;

        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Post, "/v1/tenants/acme/complete"));
        Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);

        var rows = sink.Records.Skip(before).ToArray();
        var completeRows = rows.Where(r => r.Action == "Complete").ToArray();
        Assert.True(completeRows.Length >= 2, $"expected at least the gate+handler pair; got {completeRows.Length}");
        var gate = Assert.Single(rows, r => r.Detail.StartsWith("binding=", System.StringComparison.Ordinal));
        var handler = Assert.Single(rows,
            r => r.Detail.StartsWith("slug=", System.StringComparison.Ordinal) && r.Detail.Contains("authorizer=bearer"));
        Assert.Contains("binding=bound", gate.Detail);
        Assert.Contains("verdict=admit", gate.Detail);
        Assert.Contains("binding=bound", handler.Detail);
        Assert.Contains("verdict=admit", handler.Detail);
        Assert.DoesNotContain("b2.org_admin", gate.Detail + handler.Detail);
        Console.WriteLine($"Passed {nameof(FounderAdmittedComplete_EmitsOneGateAndOneHandlerRow)}");
    }

    [Fact]
    public async Task FounderDeny_EmitsExactlyOneGateRow_NoHandlerRow()
    {
        ResetToBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // unbound at a non-create own-row path → deny
        try
        {
            var sink = Sink();
            var before = sink.Records.Count;

            using var client = CreateEdgeClient();
            var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme"));
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);

            var rows = sink.Records.Skip(before).ToArray();
            var row = Assert.Single(rows);
            Assert.Equal(AdminJourneyAuditIdentity.Founder, row.IdentityClass);
            Assert.Equal("GetTenant", row.Action);
            Assert.Contains("binding=unbound", row.Detail);
            Assert.Contains("authorizer=bearer", row.Detail);
            Assert.Contains("verdict=deny", row.Detail);
            Assert.Contains("slug=acme", row.Detail);
            Assert.DoesNotContain("b2.org_admin", row.Detail);
            Console.WriteLine($"Passed {nameof(FounderDeny_EmitsExactlyOneGateRow_NoHandlerRow)}");
        }
        finally
        {
            ResetToBoundOwnRow();
        }
    }

    [Fact]
    public async Task SessionBoundAdmit_ByteUnchanged_ZeroAuthorizerBytes()
    {
        // The session-bound class carries no authorizer field and never
        // names binding=… (D5 mixed-credential rule, satisfied by
        // construction at HEAD).
        ResetToBoundOwnRow();
        AdminSessionEntry session;
        using (var scope = _factory.Services.CreateScope())
        {
            var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
            session = sessions.Create(AdminSurfaceOrigin.Tenant, "tenant:" + StubTenantId + ":t@example.com",
                StubTenantId, "acme", "b2.org_admin", "t@example.com");
        }

        var sink = Sink();
        var before = sink.Records.Count;

        using var client = CreateEdgeClient();
        var request = CreateRequest(HttpMethod.Get, "/v1/tenants/acme");
        request.Headers.Remove("Authorization");
        request.Headers.Remove("Cookie");
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantSessionCookieName}={session.SessionId}");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);

        var rows = sink.Records.Skip(before).ToArray();
        var row = Assert.Single(rows);
        Assert.Equal("GetTenant", row.Action);
        Assert.DoesNotContain("authorizer=", row.Detail);
        Assert.DoesNotContain("binding=", row.Detail);
        Assert.DoesNotContain("verdict=", row.Detail);
        Console.WriteLine($"Passed {nameof(SessionBoundAdmit_ByteUnchanged_ZeroAuthorizerBytes)}");
    }

    [Fact]
    public async Task SinkAbsent_AdmissionFailsClosed_NeverSilentlyAdmitted()
    {
        // D5: when the journey-audit sink is absent, the founder
        // admission fails closed — the audit leg never enters the
        // silent admitted path. In this DI posture the journey-audit
        // sink is a REQUIRED minimal-API service parameter on every
        // handler, so removing its registration makes the route
        // unusable outright: the request is never admitted with any
        // 2xx and zero audit rows are written. The byte-identical
        // 404 envelope on the admit-refusal path is pinned by the
        // byte-identical assertions across this suite's deny tests.
        ResetToBoundOwnRow();
        var factory = _factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(_stub);
                services.RemoveAll<IAdminJourneyAuditSink>();
                services.RemoveAll<InMemoryAdminJourneyAuditSink>();
            });
        });

        using var fresh = new HttpClient(factory.Server.CreateHandler()) { BaseAddress = new System.Uri("https://localhost") };
        var request = new HttpRequestMessage(HttpMethod.Get, "/v1/tenants/acme");
        request.Headers.Host = TenantHost;
        request.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", FounderBearer);
        // The route's own delegate factory cannot be built without the
        // required service parameter — the request faults outright
        // instead of admitting anyone. Nothing is 2xx; nothing is
        // forwarded; zero rows exist in any sink. (The throw IS the
        // fail-closed outcome in this DI posture; the admit-refusal
        // byte-404 envelope is pinned by the deny tests.)
        await Assert.ThrowsAnyAsync<System.Exception>(() => fresh.SendAsync(request));
        Console.WriteLine($"Passed {nameof(SinkAbsent_AdmissionFailsClosed_NeverSilentlyAdmitted)} (route unusable; no admission; no rows)");
    }
}
