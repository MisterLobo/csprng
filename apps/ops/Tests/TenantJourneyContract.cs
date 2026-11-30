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
using CsPrng.Ops.Tests.Fixtures;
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

    /// <summary>Slug the stub reports from AcceptInvitation (the accept-flow response DTO).</summary>
    public string AcceptSlug { get; set; } = "acme";

    /// <summary>
    /// TKT-316g: the stage the stub reports for GetTenant — the ops
    /// payment guard's window read rides exactly this call. Tests flip
    /// it to drive the out-of-window denial case.
    /// </summary>
    public string GetTenantStatusValue { get; set; } = "wizard_in_progress";

    /// <summary>
    /// TKT-316z — the ValidateBootstrap canned seam (ADR-027a D3 seam 2).
    /// Tests flip <see cref="BootstrapBoundTenantId"/> to drive the
    /// bound-row compare cases (default: bound to the stub's own TenantId
    /// — the slug-resolved row's ID on this stub), and to exercise the
    /// orphan (unbound) and wrong-slug (bound-elsewhere) deny classes.
    /// </summary>
    public string BootstrapSubject { get; set; } = "33333333-3333-3333-3333-333333333333";
    public string BootstrapJti { get; set; } = "bootstrap-jti-test";
    public string BootstrapBoundTenantId { get; set; } = TenantId;

    /// <summary>
    /// Failure injection: when non-null for a method name, that method throws
    /// the seeded JourneyBackendError instead of a canned response. Callers
    /// reset to null in a finally. Not concurrency-safe by design — xunit
    /// runs facts of a class sequentially.
    /// </summary>
    public void SetFailure(string method, JourneyBackendError error) => ThrowForMethods[method] = error;

    public void ClearFailure(string method) => ThrowForMethods.Remove(method);

    private readonly System.Collections.Generic.Dictionary<string, JourneyBackendError> ThrowForMethods = new(StringComparer.Ordinal);

    private const string TenantId = "11111111-1111-1111-1111-111111111111";
    private const string Stamp = "2026-11-04T00:00:00.000Z";

    public Task<T> InvokeAsync<T>(string method, object payload, ForwardContext ctx)
    {
        Calls.Add((method, payload, ctx));
        if (ThrowForMethods.TryGetValue(method, out var seededError))
        {
            throw seededError;
        }
        object result = method switch
        {
            "SlugAvailable" => new SlugAvailabilityResponse("acme", true, null, "24h"),
            "CreateTenant" => new CreateTenantResponse(TenantId, "acme", "Acme", "wizard_in_progress"),
            "GetTenant" => new TenantDetail(
                TenantId, "acme", "Acme", GetTenantStatusValue, "Free",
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
            "ValidateBootstrap" => new BootstrapVerification(
                BootstrapSubject, BootstrapJti, BootstrapBoundTenantId,
                4_000_000_000L, 1_700_000_000L),
            "AcceptInvitation" => new AcceptInvitationResponse(TenantId, AcceptSlug, "accepted"),
            "CreatePaymentSetupIntent" => new PaymentSetupIntentResponse("seti_test_integ_0001_secret_test"),
            "SavePaymentMethod" => new SavePaymentMethodResponse(Saved: true),
            "UpdateCustomerDetails" => new UpdateCustomerDetailsResponse(Updated: true),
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
        Environment.SetEnvironmentVariable("CSPRNG_TENANT_ADMIN_ASSERTION_SECRET", "test-assertion-secret-insecure");
        Environment.SetEnvironmentVariable("CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER", "csprng-ops");

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(_stub);
                // TKT-316o: the accept-path contract subject is the session
                // binding, not the passport; give mint a working seam.
                services.RemoveAll<IPassportBacking>();
                services.AddSingleton<IPassportBacking, OkPassportBacking>();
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

    private const string TenantHost = "tenant.csprng.io";
    private const string TenantIdValue = "11111111-1111-1111-1111-111111111111";
    private const string TenantInviteeEmail = "founder@acme.example";

    private AdminSessionEntry TenantSession(string slug) =>
        TenantSession(slug, "b2.org_admin");

    private AdminSessionEntry TenantSession(string slug, string role)
    {
        using var scope = _factory.Services.CreateScope();
        var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        return sessions.Create(AdminSurfaceOrigin.Tenant, "tenant:" + TenantIdValue + ":" + TenantInviteeEmail,
            TenantIdValue, slug, role, TenantInviteeEmail);
    }

    private static HttpRequestMessage WithTenantSession(
        HttpRequestMessage request,
        AdminSessionEntry session,
        string host)
    {
        request.Headers.Remove("Cookie");
        request.Headers.Add(
            "Cookie",
            $"{AdminSurfaceOrigins.TenantSessionCookieName}={session.SessionId}");
        if (AdminEdgeHttp_IsStateChanging(request.Method.Method))
        {
            request.Headers.Add("X-CSRF-Token", session.CsrfToken);
        }
        return request;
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

    // ---------- TKT-352a: byte-pinned generic 404 + slug compare + assertion mint ----------

    private static byte[] DecodeJwtSegment(string segment)
    {
        var normalized = segment.Replace('-', '+').Replace('_', '/');
        switch (normalized.Length % 4)
        {
            case 2: normalized += "=="; break;
            case 3: normalized += "="; break;
        }
        return Convert.FromBase64String(normalized);
    }

    private static JsonDocument DecodeJwtPayload(string jwt)
    {
        var parts = jwt.Split('.');
        Assert.Equal(3, parts.Length);
        return JsonDocument.Parse(DecodeJwtSegment(parts[1]));
    }

    private async Task AssertGeneric404FixtureAsync(HttpResponseMessage response)
    {
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        Assert.Equal(Generic404Fixture.ContentType, response.Content.Headers.ContentType?.MediaType);
        var bytes = await response.Content.ReadAsByteArrayAsync();
        Assert.Equal(Generic404Fixture.BodyBytes, bytes);
    }

    [Fact]
    public async Task Mismatch_404_BoundTenant200_OtherSlugByteIdenticalGeneric404()
    {
        // AC1/AC9: for the bound tenant → 200; for any other slug → the ONE
        // generic 404-style denial, byte-identical to the unknown-slug body
        // from the MapError remap (and to the fixture).
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();

        var bound = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost),
            session,
            TenantHost));
        Assert.Equal(HttpStatusCode.OK, bound.StatusCode);

        var mismatch = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/other-slug", TenantHost),
            session,
            TenantHost));
        await AssertGeneric404FixtureAsync(mismatch);
        Console.WriteLine($"Passed {nameof(Mismatch_404_BoundTenant200_OtherSlugByteIdenticalGeneric404)}");
    }

    [Fact]
    public async Task Mismatch_404_UnknownSlugEnvelopeByteIdenticalToMismatch()
    {
        // AC9: the unknown-slug body (core NotFound → MapError remap) is
        // byte-identical to the slug-mismatch body (handler compare).
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();

        var mismatch = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/other-slug", TenantHost),
            session,
            TenantHost));
        var mismatchBytes = await mismatch.Content.ReadAsByteArrayAsync();

        _stub.SetFailure("GetTenant", new JourneyBackendError(StatusCode.NotFound, "GetTenant: tenant not found"));
        HttpResponseMessage unknown;
        try
        {
            unknown = await client.SendAsync(WithTenantSession(
                CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost),
                session,
                TenantHost));
        }
        finally
        {
            _stub.ClearFailure("GetTenant");
        }

        var unknownBytes = await unknown.Content.ReadAsByteArrayAsync();
        Assert.Equal(HttpStatusCode.NotFound, unknown.StatusCode);
        Assert.Equal(mismatchBytes, unknownBytes);
        Assert.Equal(Generic404Fixture.BodyBytes, unknownBytes);
        Console.WriteLine($"Passed {nameof(Mismatch_404_UnknownSlugEnvelopeByteIdenticalToMismatch)}");
    }

    [Fact]
    public async Task Mismatch_404_PostPatchAndInvitationsCarryCompare()
    {
        // AC1: the compare fires on every {slug}-taking tenant-admin handler.
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();

        var patch = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Patch, "/v1/tenants/other-slug", TenantHost),
            session,
            TenantHost));
        patch.Content = JsonContent.Create(new { plan = "Pro" });
        Assert.Equal(HttpStatusCode.NotFound, patch.StatusCode);

        var status = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/other-slug/status", TenantHost),
            session,
            TenantHost));
        Assert.Equal(HttpStatusCode.NotFound, status.StatusCode);

        var list = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/other-slug/invitations", TenantHost),
            session,
            TenantHost));
        Assert.Equal(HttpStatusCode.NotFound, list.StatusCode);

        var create = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/other-slug/invitations", TenantHost),
            session,
            TenantHost);
        create.Content = JsonContent.Create(new { email = "dev@acme.example", role = "c.provider" });
        var createResponse = await client.SendAsync(create);
        Assert.Equal(HttpStatusCode.NotFound, createResponse.StatusCode);

        // The mismatch denial never reached the backend.
        Assert.DoesNotContain(_stub.Calls, c => SlugOfPayload(c.Payload) == "other-slug");
        Console.WriteLine($"Passed {nameof(Mismatch_404_PostPatchAndInvitationsCarryCompare)}");
    }

    private static string? SlugOfPayload(object payload) =>
        payload switch
        {
            JourneySlugPayload slug => slug.Slug,
            JourneyPatchPayload patch => patch.Slug,
            JourneyInvitationPayload invitation => invitation.Slug,
            _ => null,
        };

    [Fact]
    public async Task DenialAudit_SlugMismatch_WritesAuthenticatedTenantAdminRow()
    {
        // AC6: exactly one denial-audit row, class TenantJourneySlugMismatch,
        // IdentityClass authenticated_tenant_admin, TokenHash = SHA-256 of the session id.
        var session = TenantSession("acme");
        using var scope = _factory.Services.CreateScope();
        var sink = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>();
        var before = sink.Records.Count;

        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/other-slug", TenantHost),
            session,
            TenantHost));
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);

        var rows = sink.Records.Skip(before).ToList();
        var row = Assert.Single(rows);
        Assert.Equal("authenticated_tenant_admin", row.IdentityClass);
        Assert.Equal("TenantJourneySlugMismatch", row.ReasonClass);
        Assert.Equal(AdminSurfaceOrigin.Tenant, row.Origin);
        Assert.Equal(AdminAcceptDenial.RateLimitOutcomeAllowed, row.RateLimitOutcome);
        Assert.Equal(AdminAcceptDenial.HashToken(session.SessionId), row.TokenHash);
        Console.WriteLine($"Passed {nameof(DenialAudit_SlugMismatch_WritesAuthenticatedTenantAdminRow)}");
    }

    [Theory]
    [InlineData(StatusCode.PermissionDenied, HttpStatusCode.NotFound, true)]
    [InlineData(StatusCode.NotFound, HttpStatusCode.NotFound, true)]
    [InlineData(StatusCode.FailedPrecondition, HttpStatusCode.NotFound, true)]
    [InlineData(StatusCode.Unauthenticated, HttpStatusCode.Unauthorized, false)]
    [InlineData(StatusCode.Unavailable, HttpStatusCode.ServiceUnavailable, false)]
    [InlineData(StatusCode.Internal, HttpStatusCode.BadGateway, false)]
    public async Task MapError_GrpcCodesTranslateToGeneric404_401_503_502(StatusCode code, HttpStatusCode expectedStatus, bool expectFixtureBody)
    {
        // AC5: PermissionDenied|NotFound|FailedPrecondition → generic 404
        // body IDENTICAL text to the fixture; Unauthenticated → 401;
        // Unavailable → 503; catch-all → 502.
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        _stub.SetFailure("GetTenant", new JourneyBackendError(code, "GetTenant: seeded failure"));
        HttpResponseMessage response;
        try
        {
            response = await client.SendAsync(WithTenantSession(
                CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost),
                session,
                TenantHost));
        }
        finally
        {
            _stub.ClearFailure("GetTenant");
        }
        Assert.Equal(expectedStatus, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        if (expectFixtureBody)
        {
            var bytes = System.Text.Encoding.UTF8.GetBytes(text);
            Assert.Equal(Generic404Fixture.BodyBytes, bytes);
            Assert.Equal(Generic404Fixture.ContentType, response.Content.Headers.ContentType?.MediaType);
        }
        else if (code == StatusCode.Unauthenticated)
        {
            using var body = JsonDocument.Parse(text);
            Assert.Equal("invalid_or_expired", Prop(body, "code"));
        }
        Console.WriteLine($"Passed {nameof(MapError_GrpcCodesTranslateToGeneric404_401_503_502)} [{code}]");
    }

    [Fact]
    public async Task SessionEntry_CarriesTenantBinding_OnAccept()
    {
        // AC4: the accept-time session carries TenantID == accept record
        // tenant_id and TenantSlug == accept response tenant_slug.
        _stub.AcceptSlug = "ggwp";
        const string token = "sessionbindingtoken0000000000000000";
        using (var scope = _factory.Services.CreateScope())
        {
            var store = scope.ServiceProvider.GetRequiredService<InMemoryAdminInviteTokenStore>();
            store.Add(new AdminInviteRecord(
                AdminAcceptDenial.HashToken(token),
                TenantIdValue,
                "b2.org_admin",
                TenantInviteeEmail,
                DateTimeOffset.UtcNow.AddHours(1),
                Consumed: false));
        }

        using var client = CreateEdgeClient();
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/invitations/{token}/accept");
        request.Headers.Host = TenantHost;
        const string csrf = "binding-csrf";
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrf}");
        request.Headers.Add("X-CSRF-Token", csrf);
        request.Content = JsonContent.Create(new { email = TenantInviteeEmail, record = "AQID" });

        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var setCookie = response.Headers.TryGetValues("Set-Cookie", out var cookies)
            ? cookies.FirstOrDefault(c => c.StartsWith($"{AdminSurfaceOrigins.TenantSessionCookieName}=", StringComparison.Ordinal))
            : null;
        Assert.NotNull(setCookie);
        var prefix = $"{AdminSurfaceOrigins.TenantSessionCookieName}=";
        var sessionId = setCookie![prefix.Length..setCookie.IndexOf(';', prefix.Length)];

        using (var scope = _factory.Services.CreateScope())
        {
            var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
            Assert.True(sessions.TryGet(AdminSurfaceOrigin.Tenant, sessionId, out var session));
            Assert.Equal(TenantIdValue, session.TenantID);
            Assert.Equal("ggwp", session.TenantSlug);
            Assert.Equal("b2.org_admin", session.Role);
            Assert.Equal(TenantInviteeEmail, session.Email);
        }
        _stub.AcceptSlug = "acme";
        Console.WriteLine($"Passed {nameof(SessionEntry_CarriesTenantBinding_OnAccept)}");
    }

    [Fact]
    public async Task OperatorLeg_NoTenantAssertion()
    {
        // AC8: an operator-origin forward carries no x-tenant-assertion and
        // Caller.HasCredentials == false (cookie session, no bearer).
        var session = OperatorSession();
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme"),
            session,
            OperatorHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var call = _stub.Calls.Last(c => c.Method == "GetTenant");
        Assert.Null(call.Ctx.TenantAssertion);
        Assert.False(call.Ctx.Caller.HasCredentials);
        Console.WriteLine($"Passed {nameof(OperatorLeg_NoTenantAssertion)}");
    }

    [Fact]
    public async Task TenantAssertion_MintedForBoundTenantForward_WithPinnedClaims()
    {
        // The tenant-origin leg mints the D3 assertion at the forwarding
        // seam; claims are pinned (purpose/aud/iss/tid/sub/tenant_slug/
        // role/iat/exp/jti; exp - iat == 180).
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(WithTenantSession(
            CreateRequest(HttpMethod.Get, "/v1/tenants/acme", TenantHost),
            session,
            TenantHost));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var call = _stub.Calls.Last(c => c.Method == "GetTenant");
        Assert.NotNull(call.Ctx.TenantAssertion);
        var assertion = call.Ctx.TenantAssertion!;
        using var payload = DecodeJwtPayload(assertion);
        Assert.Equal("csprng.tenant-admin", payload.RootElement.GetProperty("purpose").GetString());
        Assert.Equal("tenant-admin-journey", payload.RootElement.GetProperty("aud").GetString());
        Assert.Equal("csprng-ops", payload.RootElement.GetProperty("iss").GetString());
        Assert.Equal(TenantIdValue, payload.RootElement.GetProperty("tid").GetString());
        Assert.Equal(TenantInviteeEmail, payload.RootElement.GetProperty("sub").GetString());
        Assert.Equal("acme", payload.RootElement.GetProperty("tenant_slug").GetString());
        Assert.Equal("b2.org_admin", payload.RootElement.GetProperty("role").GetString());
        Assert.False(string.IsNullOrEmpty(payload.RootElement.GetProperty("jti").GetString()));
        var iat = payload.RootElement.GetProperty("iat").GetInt64();
        var exp = payload.RootElement.GetProperty("exp").GetInt64();
        Assert.Equal(180, exp - iat);
        // Header alg pinned.
        var headerBytes = DecodeJwtSegment(assertion.Split('.')[0]);
        using var header = JsonDocument.Parse(headerBytes);
        Assert.Equal("HS256", header.RootElement.GetProperty("alg").GetString());
        Assert.Equal("JWT", header.RootElement.GetProperty("typ").GetString());
        Assert.Equal("csprng-ops-v1", header.RootElement.GetProperty("kid").GetString());
        Console.WriteLine($"Passed {nameof(TenantAssertion_MintedForBoundTenantForward_WithPinnedClaims)}");
    }

    [Fact]
    public async Task PaymentSetupIntent_TenantAdminInWindow_200_WithClientSecret_AndKeyForwardedVerbatim()
    {
        // TKT-316g: tenant-origin b2.org_admin, stage in-window ⇒ 200;
        // the caller-minted idempotency key rides the Idempotency-Key
        // header and lands verbatim on the forwarded ctx; the response
        // carries the client secret; neither the pm id nor any card
        // material appears on the wire.
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost),
            session,
            TenantHost);
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-setup-1");
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("seti_test_integ_0001_secret_test", Prop(body, "client_secret"));
        Assert.False(body.RootElement.TryGetProperty("payment_method_id", out _));

        var call = Assert.Single(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        Assert.Equal("idem-setup-1", call.Ctx.IdempotencyKey);
        Console.WriteLine($"Passed {nameof(PaymentSetupIntent_TenantAdminInWindow_200_WithClientSecret_AndKeyForwardedVerbatim)}");
    }

    [Fact]
    public async Task SavePaymentMethod_TenantAdminInWindow_200_Ack_AndPmidNeverEchoed()
    {
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost),
            session,
            TenantHost);
        request.Content = Json(new { payment_method_id = "pm_test_001_opaque" });
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-1");
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        using var body = JsonDocument.Parse(text);
        Assert.True(body.RootElement.GetProperty("saved").GetBoolean());
        // The pm id is never echoed on any response body.
        Assert.DoesNotContain("pm_test_001_opaque", text);

        var call = Assert.Single(_stub.Calls, c => c.Method == "SavePaymentMethod");
        Assert.Equal("idem-save-1", call.Ctx.IdempotencyKey);
        var payload = Assert.IsType<JourneyPaymentSavePayload>(call.Payload);
        Assert.Equal("acme", payload.Slug);
        Assert.Equal("pm_test_001_opaque", payload.PaymentMethodId);
        Console.WriteLine($"Passed {nameof(SavePaymentMethod_TenantAdminInWindow_200_Ack_AndPmidNeverEchoed)}");
    }

    // TKT-316g / ADR-027b D15/D16 Deferred row 7: the PRE-confirm customer
    // details seam forwards ONLY the opaque ctoken_ ref; no billing PII is
    // ever on our body/response/audit. Same extended deadline as save-method.
    [Fact]
    public async Task UpdateCustomerDetails_ForwardsOpaqueTokenRef_AndUsesExtendedDeadline()
    {
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/customer-details", TenantHost),
            session,
            TenantHost);
        request.Content = Json(new { confirmation_token_id = "ctoken_test_opaque" });
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-details-1");
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        Assert.True(JsonDocument.Parse(text).RootElement.GetProperty("updated").GetBoolean());
        Assert.DoesNotContain("ctoken_test_opaque", text);

        var call = Assert.Single(_stub.Calls, c => c.Method == "UpdateCustomerDetails");
        var payload = Assert.IsType<JourneyCustomerDetailsPayload>(call.Payload);
        Assert.Equal("acme", payload.Slug);
        Assert.Equal("ctoken_test_opaque", payload.ConfirmationTokenId);
        Assert.Equal("idem-details-1", call.Ctx.IdempotencyKey);
        Assert.Equal(TenantJourneyService.SavePaymentMethodDeadlineMs, call.Ctx.DeadlineMs);
        Console.WriteLine($"Passed {nameof(UpdateCustomerDetails_ForwardsOpaqueTokenRef_AndUsesExtendedDeadline)}");
    }

    [Theory]
    [InlineData("pm_not_a_token")]
    [InlineData("ctoken_bad ref")]
    [InlineData("unknown")]
    public async Task UpdateCustomerDetails_BadTokenShape_422_AndNoForward(string token)
    {
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/customer-details", TenantHost),
            session,
            TenantHost);
        request.Content = Json(new { confirmation_token_id = token });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "UpdateCustomerDetails");
    }

    // TKT-316g P0 (2026-11-21): SavePaymentMethod is the single endpoint whose
    // core path makes four sequential Stripe legs (get-or-create customer,
    // attach PM, subscription attach/swap, invoice pay); it alone gets the
    // longer forward deadline. Every other forward — including setup-intent —
    // keeps the generic 5s deadline. Assert on the forwarded ForwardContext so
    // the end-to-end contract is graded, not a private helper.
    [Fact]
    public async Task PaymentForward_Deadline_SaveMethodOnlyExtended()
    {
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();

        var setup = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost),
            session,
            TenantHost);
        setup.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-deadline-setup");
        Assert.Equal(HttpStatusCode.OK, (await client.SendAsync(setup)).StatusCode);

        var save = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost),
            session,
            TenantHost);
        save.Content = Json(new { payment_method_id = "pm_test_deadline_opaque" });
        save.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-deadline-save");
        Assert.Equal(HttpStatusCode.OK, (await client.SendAsync(save)).StatusCode);

        var setupCall = Assert.Single(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        var saveCall = Assert.Single(_stub.Calls, c => c.Method == "SavePaymentMethod");
        Assert.Equal(TenantJourneyService.ForwardDeadlineMs, setupCall.Ctx.DeadlineMs);
        Assert.Equal(TenantJourneyService.SavePaymentMethodDeadlineMs, saveCall.Ctx.DeadlineMs);
        Assert.True(TenantJourneyService.SavePaymentMethodDeadlineMs > TenantJourneyService.ForwardDeadlineMs);
        Console.WriteLine($"Passed {nameof(PaymentForward_Deadline_SaveMethodOnlyExtended)}");
    }

    // TKT-316g: the accepted two-phase lifecycle (ADR-011a D11 / ADR-049 /
    // ADR-027b) puts the first-admin card step at waiting_for_payment,
    // reached from pending_accept on invite accept. Both payment-owing
    // stages must forward on the setup-intent path instead of 404.
    [Theory]
    [InlineData("waiting_for_payment")]
    [InlineData("pending_accept")]
    public async Task PaymentSetupIntent_PaymentOwingStage_200_Forwarded(string status)
    {
        var previous = _stub.GetTenantStatusValue;
        _stub.GetTenantStatusValue = status;
        try
        {
            var session = TenantSession("acme");
            using var client = CreateEdgeClient();
            var request = WithTenantSession(
                CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost),
                session,
                TenantHost);
            request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-setup-owing");
            var response = await client.SendAsync(request);

            Assert.Equal(HttpStatusCode.OK, response.StatusCode);
            var (_, body) = await ReadJson(response);
            Assert.Equal("seti_test_integ_0001_secret_test", Prop(body, "client_secret"));
            Assert.Single(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        }
        finally
        {
            _stub.GetTenantStatusValue = previous;
        }
        Console.WriteLine($"Passed {nameof(PaymentSetupIntent_PaymentOwingStage_200_Forwarded)} ({status})");
    }

    [Theory]
    [InlineData("waiting_for_payment")]
    [InlineData("pending_accept")]
    public async Task SavePaymentMethod_PaymentOwingStage_200_Forwarded(string status)
    {
        var previous = _stub.GetTenantStatusValue;
        _stub.GetTenantStatusValue = status;
        try
        {
            var session = TenantSession("acme");
            using var client = CreateEdgeClient();
            var request = WithTenantSession(
                CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost),
                session,
                TenantHost);
            request.Content = Json(new { payment_method_id = "pm_test_owing_opaque" });
            request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-owing");
            var response = await client.SendAsync(request);

            Assert.Equal(HttpStatusCode.OK, response.StatusCode);
            var text = await response.Content.ReadAsStringAsync();
            using var body = JsonDocument.Parse(text);
            Assert.True(body.RootElement.GetProperty("saved").GetBoolean());
            // The pm id is never echoed on any response body.
            Assert.DoesNotContain("pm_test_owing_opaque", text);
            Assert.Single(_stub.Calls, c => c.Method == "SavePaymentMethod");
        }
        finally
        {
            _stub.GetTenantStatusValue = previous;
        }
        Console.WriteLine($"Passed {nameof(SavePaymentMethod_PaymentOwingStage_200_Forwarded)} ({status})");
    }

    [Fact]
    public async Task PaymentSetupIntent_OutOfWindowStage_Generic404_AndNoForward()
    {
        var previous = _stub.GetTenantStatusValue;
        _stub.GetTenantStatusValue = "active";
        try
        {
            var session = TenantSession("acme");
            using var client = CreateEdgeClient();
            var request = WithTenantSession(
                CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost),
                session,
                TenantHost);
            request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-setup-2");
            var response = await client.SendAsync(request);
            await AssertGeneric404FixtureAsync(response);
            Assert.DoesNotContain(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        }
        finally
        {
            _stub.GetTenantStatusValue = previous;
        }
        Console.WriteLine($"Passed {nameof(PaymentSetupIntent_OutOfWindowStage_Generic404_AndNoForward)}");
    }

    [Fact]
    public async Task SavePaymentMethod_OutOfWindowStage_Generic404_AndNoForward()
    {
        var previous = _stub.GetTenantStatusValue;
        _stub.GetTenantStatusValue = "provisioning_failed";
        try
        {
            var session = TenantSession("acme");
            using var client = CreateEdgeClient();
            var request = WithTenantSession(
                CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost),
                session,
                TenantHost);
            request.Content = Json(new { payment_method_id = "pm_test_002_opaque" });
            request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-2");
            var response = await client.SendAsync(request);
            await AssertGeneric404FixtureAsync(response);
            Assert.DoesNotContain(_stub.Calls, c => c.Method == "SavePaymentMethod");
        }
        finally
        {
            _stub.GetTenantStatusValue = previous;
        }
        Console.WriteLine($"Passed {nameof(SavePaymentMethod_OutOfWindowStage_Generic404_AndNoForward)}");
    }

    [Fact]
    public async Task PaymentSetupIntent_MemberRole_NeverAdmitted_Generic404()
    {
        var session = TenantSession("acme", "b2.org_member");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost),
            session,
            TenantHost);
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-setup-3");
        var response = await client.SendAsync(request);
        await AssertGeneric404FixtureAsync(response);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        Console.WriteLine($"Passed {nameof(PaymentSetupIntent_MemberRole_NeverAdmitted_Generic404)}");
    }

    [Fact]
    public async Task SavePaymentMethod_MemberRole_NeverAdmitted_Generic404()
    {
        var session = TenantSession("acme", "b2.org_member");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost),
            session,
            TenantHost);
        request.Content = Json(new { payment_method_id = "pm_test_003_opaque" });
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-3");
        var response = await client.SendAsync(request);
        await AssertGeneric404FixtureAsync(response);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "SavePaymentMethod");
        Console.WriteLine($"Passed {nameof(SavePaymentMethod_MemberRole_NeverAdmitted_Generic404)}");
    }

    [Fact]
    public async Task Payment_SlugMismatch_Generic404_ForBothOperations()
    {
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();

        var setup = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/other-slug/payment/setup-intent", TenantHost),
            session,
            TenantHost);
        setup.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-setup-4");
        await AssertGeneric404FixtureAsync(await client.SendAsync(setup));

        var save = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/other-slug/payment/save-method", TenantHost),
            session,
            TenantHost);
        save.Content = Json(new { payment_method_id = "pm_test_004_opaque" });
        save.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-4");
        await AssertGeneric404FixtureAsync(await client.SendAsync(save));

        Assert.DoesNotContain(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "SavePaymentMethod");
        Console.WriteLine($"Passed {nameof(Payment_SlugMismatch_Generic404_ForBothOperations)}");
    }

    [Fact]
    public async Task SavePaymentMethod_UnknownFieldInBody_422_AndNoForward()
    {
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost),
            session,
            TenantHost);
        request.Content = Json(new { payment_method_id = "pm_test_005_opaque", plan = "Pro" });
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-5");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "SavePaymentMethod");
        Console.WriteLine($"Passed {nameof(SavePaymentMethod_UnknownFieldInBody_422_AndNoForward)}");
    }

    [Fact]
    public async Task SavePaymentMethod_InvalidPmidShape_422_AndNoForward()
    {
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        foreach (var bad in new[] { "not-a-pm", "pm bad space" })
        {
            var request = WithTenantSession(
                CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost),
                session,
                TenantHost);
            request.Content = Json(new { payment_method_id = bad });
            request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-6");
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        }
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "SavePaymentMethod");
        Console.WriteLine($"Passed {nameof(SavePaymentMethod_InvalidPmidShape_422_AndNoForward)}");
    }

    [Fact]
    public async Task Payment_CsrfMismatch_400_ForBothOperations()
    {
        // The CSRF double-submit is identical to the sibling journey
        // endpoints' (session-bound perimeter): a mismatched token denies
        // with 400 before any forward.
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var cookie = $"{AdminSurfaceOrigins.TenantSessionCookieName}={session.SessionId}";

        var setup = CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost);
        setup.Headers.Remove("Cookie");
        setup.Headers.Add("Cookie", cookie);
        setup.Headers.Add("X-CSRF-Token", "definitely-not-the-session-token");
        setup.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-setup-7");
        var setupResponse = await client.SendAsync(setup);
        Assert.Equal(HttpStatusCode.BadRequest, setupResponse.StatusCode);

        var save = CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/save-method", TenantHost);
        save.Headers.Remove("Cookie");
        save.Headers.Add("Cookie", cookie);
        save.Headers.Add("X-CSRF-Token", "definitely-not-the-session-token");
        save.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-save-7");
        save.Content = Json(new { payment_method_id = "pm_test_007_opaque" });
        var saveResponse = await client.SendAsync(save);
        Assert.Equal(HttpStatusCode.BadRequest, saveResponse.StatusCode);

        Assert.DoesNotContain(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "SavePaymentMethod");
        Console.WriteLine($"Passed {nameof(Payment_CsrfMismatch_400_ForBothOperations)}");
    }

    [Fact]
    public async Task Payment_IdempotencyKeyAbsent_ForwardCarriesNone_ButEndpointDoesNotMint()
    {
        // The edge forwards absence verbatim; core refuses a key-less
        // money-path call (422 at the boundary, covered by the core
        // suite). Here we pin the edge half: no key ⇒ Ctx carries none,
        // never a synthesized one.
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(
            CreateRequest(HttpMethod.Post, "/v1/tenants/acme/payment/setup-intent", TenantHost),
            session,
            TenantHost);
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var call = Assert.Single(_stub.Calls, c => c.Method == "CreatePaymentSetupIntent");
        Assert.Null(call.Ctx.IdempotencyKey);
        Console.WriteLine($"Passed {nameof(Payment_IdempotencyKeyAbsent_ForwardCarriesNone_ButEndpointDoesNotMint)}");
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
