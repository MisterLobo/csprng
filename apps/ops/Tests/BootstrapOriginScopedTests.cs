// BootstrapOriginScopedTests.cs — origin-scoped bootstrap predicate tests
// (TKT-352a / ADR-041 D4; re-pinned for the tenant-origin admit by
// TKT-316z / ADR-027a D1)
//
// The bootstrap-journey bearer admit is operator-origin AND tenant-origin
// for exactly the nine method+path combos (D1 — one OR widened). An unknown
// or unclassified origin admits nothing. Core ValidateBootstrapCredential
// is the sole verifier; the edge never parses the bearer. The session-bound
// path is unchanged at every byte.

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
/// TKT-316z C1 — the re-pinned <c>BootstrapOriginScopedTests</c>. Three
/// admit round-trips (GetJourneyRoute, CreateTenant/orphan, CSRF
/// passthrough) and four denies (unbound own-row, wrong-slug, origin
/// outside the D1 set, B2-pattern credential). The operator-origin
/// pass-through and the unknown-origin fail-closed pins are unchanged.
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

    private static (string Method, object Payload, ForwardContext Ctx)[] CallsSince(
        StubJourneyBackend stub, int before) =>
        stub.Calls.Skip(before).ToArray();

    private void ResetBoundOwnRow()
    {
        _stub.BootstrapBoundTenantId = "11111111-1111-1111-1111-111111111111";
    }

    // ---------- admit round-trips (AC1a / AC1b: tenant origin) ----------

    [Fact]
    public async Task TenantOrigin_BootstrapAdmitted_GetJourneyRoute()
    {
        // D1 admits the bearer on the tenant origin for the own-row set;
        // the D3 seam bound-admits (BoundTenantId == the slug-resolved
        // stub row) and the request forwards. Two backend hops: the D3
        // GetTenant probe + the handler's forward.
        ResetBoundOwnRow();
        var before = _stub.Calls.Count;
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var calls = CallsSince(_stub, before);
        Assert.Contains(calls, c => c.Method == "ValidateBootstrap");
        Assert.Equal(2, calls.Count(c => c.Method == "GetTenant"));
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapAdmitted_GetJourneyRoute)}");
    }

    [Fact]
    public async Task TenantOrigin_BootstrapAdmitted_CreateTenant()
    {
        // The orphan-authorized route: an UNBOUND credential passes only
        // at POST /v1/tenants. Here the caller also discharges the CSRF
        // double-submit (cookie+header); the sibling
        // TenantOrigin_BootstrapAdmitted_CsrfPassthrough pins that the
        // call proceeds WITHOUT it (the D1-admitted bearer skips the
        // session-bound CSRF leg).
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // orphan
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var request = WithCsrf(
                CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost),
                AdminSurfaceOrigin.Tenant);
            request.Content = JsonContent.Create(new
            {
                name = "Acme",
                slug = "acme-admit-orphan",
                admin_email = "admin@acme.example",
                @class = 1,
            });
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.Created, response.StatusCode);
            var calls = CallsSince(_stub, before);
            Assert.Contains(calls, c => c.Method == "ValidateBootstrap");
            Assert.Contains(calls, c => c.Method == "CreateTenant");
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapAdmitted_CreateTenant)}");
    }

    [Fact]
    public async Task TenantOrigin_BootstrapAdmitted_CsrfPassthrough()
    {
        // AC1b — the CSRF leg shares the D1 predicate: a state-changing
        // bootstrap-journey request on the tenant origin skips the
        // session-bound CSRF check exactly like the operator origin.
        // No X-CSRF-Token header, no CSRF cookie: admitted, never 400.
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // orphan
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var request = CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost);
            request.Content = JsonContent.Create(new
            {
                name = "Acme",
                slug = "acme-admit-csrf",
                admin_email = "admin@acme.example",
                @class = 1,
            });
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.Created, response.StatusCode);
            var calls = CallsSince(_stub, before);
            Assert.Contains(calls, c => c.Method == "CreateTenant");
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapAdmitted_CsrfPassthrough)}");
    }

    // ---------- deny pins (AC2 / AC3 / AC23) ----------

    [Fact]
    public async Task TenantOrigin_BootstrapDeny_UnboundOwnRowRead()
    {
        // Unbound at a non-create own-row path: the D3 seam denies —
        // byte-identical 404, zero backend forward beyond the
        // ValidateBootstrap verify the seam itself performs.
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = "";
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost));
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            var body = await response.Content.ReadAsStringAsync();
            Assert.Equal(TenantJourneyService.Generic404Body, body);
            Assert.DoesNotContain(CallsSince(_stub, before), c => c.Method == "GetTenant");
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapDeny_UnboundOwnRowRead)}");
    }

    [Fact]
    public async Task TenantOrigin_BootstrapDeny_BoundWrongSlug()
    {
        // Bound to a DIFFERENT row than the slug-resolved one: refuse —
        // byte-identical 404, never forwarded to the handler's forward.
        // The D3 seam performed exactly one GetTenant probe to compare
        // ordinally; the denial happens at the seam.
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = "33333333-3333-3333-3333-333333333333";
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost));
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            var body = await response.Content.ReadAsStringAsync();
            Assert.Equal(TenantJourneyService.Generic404Body, body);
            Assert.Single(CallsSince(_stub, before), c => c.Method == "GetTenant");
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapDeny_BoundWrongSlug)}");
    }

    [Fact]
    public async Task UnknownOrigin_PassthroughAbsent()
    {
        // Origin outside the D1 set: the predicate returns false on every
        // origin other than Operator/Tenant; the bearer never bypasses.
        ResetBoundOwnRow();
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", UnknownHost));
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(UnknownOrigin_PassthroughAbsent)}");
    }

    [Fact]
    public async Task TenantOrigin_BootstrapDeny_B2PatternCredential()
    {
        // AC23 — a B2-pattern credential (any assertion-shaped / non-
        // bootstrap shape) never validates on this path: core denies at
        // the ValidateBootstrap hop; the seam fails closed; the response
        // is byte-identical 404; the row is never resolved; the handler
        // never forwards. Never carries the own-row admit.
        ResetBoundOwnRow();
        _stub.SetFailure("ValidateBootstrap",
            new JourneyBackendError(Grpc.Core.StatusCode.Unauthenticated, "unauthorized: invalid or expired credential"));
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost));
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            var body = await response.Content.ReadAsStringAsync();
            Assert.Equal(TenantJourneyService.Generic404Body, body);
            Assert.DoesNotContain(CallsSince(_stub, before), c => c.Method == "GetTenant");
        }
        finally
        {
            _stub.ClearFailure("ValidateBootstrap");
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapDeny_B2PatternCredential)}");
    }

    // ---------- CSRF leg does not exceed the D1 admit (AC1b) ----------

    [Fact]
    public async Task TenantOrigin_BootstrapDeny_CsrfStillCheckedOutsideAdmitSet()
    {
        // The CSRF passthrough never exceeds the D1 nine-route admit: a
        // state-changing request on a non-admitted path with a bearer and
        // no double-submit is 400 csrf-validation-failed, never forwarded.
        // (POST /v1/tenants/{slug}/payment/setup-intent is not one of the
        // nine combos.)
        ResetBoundOwnRow();
        using var client = CreateEdgeClient();
        var request = CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost);
        request.Content = JsonContent.Create(new { });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        Console.WriteLine($"Passed {nameof(TenantOrigin_BootstrapDeny_CsrfStillCheckedOutsideAdmitSet)}");
    }

    // ---------- SaaS-lane admit pins (F-DISPATCH-2) ----------

    [Fact]
    public async Task TenantOrigin_CreateClassless_RefusedByteIdentical404()
    {
        // A tenant-origin bootstrap-bearer create without `class`
        // refuses byte-identically 404 — zero backend calls.
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // orphan
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var request = WithCsrf(
                CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost),
                AdminSurfaceOrigin.Tenant);
            request.Content = JsonContent.Create(new
            {
                name = "Acme",
                slug = "acme-classpin-missing",
                admin_email = "admin@acme.example",
            });
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            var body = await response.Content.ReadAsStringAsync();
            Assert.Equal(TenantJourneyService.Generic404Body, body);
            Assert.Empty(CallsSince(_stub, before));
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_CreateClassless_RefusedByteIdentical404)}");
    }

    [Fact]
    public async Task TenantOrigin_CreateClassOutOfRange_RefusedByteIdentical404()
    {
        // class=3 (or anything outside {1,2}) refuses byte-identically
        // 404 — never a discriminating refusal, zero backend calls.
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // orphan
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var request = WithCsrf(
                CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost),
                AdminSurfaceOrigin.Tenant);
            request.Content = JsonContent.Create(new
            {
                name = "Acme",
                slug = "acme-classpin-range",
                admin_email = "admin@acme.example",
                @class = 3,
            });
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            var body = await response.Content.ReadAsStringAsync();
            Assert.Equal(TenantJourneyService.Generic404Body, body);
            Assert.Empty(CallsSince(_stub, before));
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_CreateClassOutOfRange_RefusedByteIdentical404)}");
    }

    [Fact]
    public async Task TenantOrigin_CreatePlanOutOfCatalogue_RefusedByteIdentical404()
    {
        // A present plan outside {pro, scale, enterprise-monthly,
        // enterprise-annual} refuses byte-identically 404.
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // orphan
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var request = WithCsrf(
                CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost),
                AdminSurfaceOrigin.Tenant);
            request.Content = JsonContent.Create(new
            {
                name = "Acme",
                slug = "acme-planpin-range",
                admin_email = "admin@acme.example",
                @class = 2,
                plan = "gold",
            });
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            var body = await response.Content.ReadAsStringAsync();
            Assert.Equal(TenantJourneyService.Generic404Body, body);
            Assert.Empty(CallsSince(_stub, before));
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_CreatePlanOutOfCatalogue_RefusedByteIdentical404)}");
    }

    [Fact]
    public async Task TenantOrigin_CreateAdmitsPinnedValues()
    {
        // The pin admits the lane's own creates: class ∈ {1,2} present,
        // plan absent (binds at billing) — 201 as before.
        ResetBoundOwnRow();
        _stub.BootstrapBoundTenantId = ""; // orphan
        try
        {
            var before = _stub.Calls.Count;
            using var client = CreateEdgeClient();
            var request = WithCsrf(
                CreateRequest(HttpMethod.Post, "/v1/tenants", TenantHost),
                AdminSurfaceOrigin.Tenant);
            request.Content = JsonContent.Create(new
            {
                name = "Acme",
                slug = "acme-pinadmitted",
                admin_email = "admin@acme.example",
                @class = 2,
            });
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.Created, response.StatusCode);
            var calls = CallsSince(_stub, before);
            Assert.Contains(calls, c => c.Method == "CreateTenant");
        }
        finally
        {
            ResetBoundOwnRow();
        }
        Console.WriteLine($"Passed {nameof(TenantOrigin_CreateAdmitsPinnedValues)}");
    }

    // ---------- operator origin — the exemption is intact ----------

    [Fact]
    public async Task OperatorOrigin_BootstrapAccepted()
    {
        ResetBoundOwnRow();
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(CreateRequest(HttpMethod.Get, "/v1/tenants/acme", OperatorHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.Contains(_stub.Calls, c => c.Method == "GetTenant");
        Console.WriteLine($"Passed {nameof(OperatorOrigin_BootstrapAccepted)}");
    }
}
