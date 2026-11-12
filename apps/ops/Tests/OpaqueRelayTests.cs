// OpaqueRelayTests.cs — enroll relay (POST /v1/invitations/{token}/enroll/start) ruling tests (TKT-352a / ADR-041 D13)
//
// The OPAQUE start-registration leg rides ops→Signal as a thin frame
// passthrough. Capability posture mirrors the accept route: tenant origin
// only, token-authorized (TryView), never consumes; shape check only
// (empty/oversize body → 400 invalid_request; the PAKE bytes are never
// parsed); sub = the invite's bound normalized email; response passthrough;
// backend failure → 503 upstream_unavailable (JourneyHttpException literal);
// every denial path writes exactly one anonymous_invitee denial-audit row.
//
// The relay is exercised through the real pipeline (Program.cs registers
// the accept gate + endpoints) with a FAKE IOpaqueRegistrationRelay — the
// Signal call itself is verified only on the dev venue (D13 posture), never
// in unit tests. Hosts are the recommendation-note values (admin.csprng.io /
// tenant.csprng.io), exercised via the Host header. Unique tokens and
// client keys keep the in-memory limiter partitions isolated per test.

using System;
using System.Collections.Generic;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using CsPrng.Ops.AdminEdge;
using CsPrng.Ops.TenantJourney;
using CsPrng.Ops.Tests.Fixtures;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>Fake Signal relay: records calls, serves canned response bytes (or throws).</summary>
public sealed class FakeOpaqueRegistrationRelay : IOpaqueRegistrationRelay
{
    public List<(string Sub, byte[] Request)> Calls { get; } = new();
    public byte[] ResponseBytes { get; set; } = { 9, 8, 7, 6 };
    public Exception? Throw { get; set; }

    public Task<byte[]> StartRegistrationAsync(string sub, byte[] registrationRequest, CancellationToken cancellationToken)
    {
        Calls.Add((sub, registrationRequest));
        if (Throw is not null)
        {
            throw Throw;
        }
        return Task.FromResult(ResponseBytes);
    }
}

/// <summary>
/// TKT-352a AC3/AC10 — the <c>EnrollRelay</c>/<c>DenialAudit_OpaqueRelay</c>
/// filters.
/// </summary>
public sealed class OpaqueRelayTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly FakeOpaqueRegistrationRelay _relay = new();
    private readonly StubJourneyBackend _stub = new();
    private readonly AdminAcceptGateOptions _gateOptions;

    private const string OperatorHost = "admin.csprng.io";
    private const string TenantHost = "tenant.csprng.io";
    private static int _counter;

    public OpaqueRelayTests(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<IOpaqueRegistrationRelay>();
                services.AddSingleton<IOpaqueRegistrationRelay>(_relay);
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(_stub);
            });
        });

        using var scope = _factory.Services.CreateScope();
        _gateOptions = scope.ServiceProvider.GetRequiredService<AdminAcceptGateOptions>();
    }

    // ---------- helpers ----------

    private const string InviteEmail = "founder@acme.example";
    private const string TenantIdValue = "11111111-1111-1111-1111-111111111111";

    private HttpClient CreateEdgeClient() =>
        new HttpClient(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private static HttpRequestMessage CreateRequest(HttpMethod method, string path, string? host = null)
    {
        var request = new HttpRequestMessage(method, path);
        if (host is not null)
        {
            request.Headers.Host = host;
        }
        return request;
    }

    private static HttpRequestMessage WithDoubleSubmitCsrf(HttpRequestMessage request)
    {
        const string token = "relay-csrf-token";
        request.Headers.Remove("Cookie");
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantCsrfCookieName}={token}");
        request.Headers.Add("X-CSRF-Token", token);
        return request;
    }

    private static string UniqueToken()
    {
        var n = System.Threading.Interlocked.Increment(ref _counter);
        return $"enrollrelaytoken{n:D24}"; // well-formed base64url, ≤ 64 chars
    }

    private void SeedInvite(string token, string role = "b2.org_admin", bool consumed = false)
    {
        using var scope = _factory.Services.CreateScope();
        var store = scope.ServiceProvider.GetRequiredService<InMemoryAdminInviteTokenStore>();
        store.Add(new AdminInviteRecord(
            AdminAcceptDenial.HashToken(token),
            TenantIdValue,
            role,
            InviteEmail,
            DateTimeOffset.UtcNow.AddHours(1),
            Consumed: consumed));
    }

    private int DenialCount()
    {
        using var scope = _factory.Services.CreateScope();
        return scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>().Records.Count;
    }

    // ---------- AC3: the relay itself ----------

    [Fact]
    public async Task EnrollRelay_HappyPath_BytesInOut()
    {
        var token = UniqueToken();
        SeedInvite(token);
        var frame = new byte[] { 1, 2, 3, 4, 250, 251, 252 };
        using var client = CreateEdgeClient();
        var request = WithDoubleSubmitCsrf(
            CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
        request.Content = new ByteArrayContent(frame);
        request.Headers.Add("X-Forwarded-For", "203.0.113.201");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.Equal("application/octet-stream", response.Content.Headers.ContentType?.MediaType);
        var body = await response.Content.ReadAsByteArrayAsync();
        Assert.Equal(_relay.ResponseBytes, body);
        // The relay received the exact bytes and the sub bound to the invite — never a caller-supplied one.
        var call = Assert.Single(_relay.Calls);
        Assert.Equal(frame, call.Request);
        Assert.Equal(InviteEmail, call.Sub);
        Console.WriteLine($"Passed {nameof(EnrollRelay_HappyPath_BytesInOut)}");
    }

    [Fact]
    public async Task EnrollRelay_RelayDoesNotConsumeToken()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();
        var request = WithDoubleSubmitCsrf(
            CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
        request.Content = new ByteArrayContent(new byte[] { 42 });
        request.Headers.Add("X-Forwarded-For", "203.0.113.202");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);

        // The token is NOT consumed by the relay: ACCEPT still succeeds (stub backend).
        var accept = WithDoubleSubmitCsrf(
            CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/accept", TenantHost));
        accept.Content = JsonContent.Create(new { email = InviteEmail, record = "AQID" });
        accept.Headers.Add("X-Forwarded-For", "203.0.113.202");
        var acceptResponse = await client.SendAsync(accept);
        Assert.Equal(HttpStatusCode.OK, acceptResponse.StatusCode);
        Console.WriteLine($"Passed {nameof(EnrollRelay_RelayDoesNotConsumeToken)}");
    }

    [Fact]
    public async Task EnrollRelay_Origin_Absent_401()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();
        var request = WithDoubleSubmitCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", "unknown.example.com"));
        request.Content = new ByteArrayContent(new byte[] { 1 });
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Assert.Equal(
            "{\"error\":\"unauthenticated\"}",
            (await response.Content.ReadAsStringAsync()).Replace(" ", string.Empty));
        Assert.Empty(_relay.Calls);
        Console.WriteLine($"Passed {nameof(EnrollRelay_Origin_Absent_401)}");
    }

    [Fact]
    public async Task EnrollRelay_OperatorOrigin_Routing404()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();
        var request = CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", OperatorHost);
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.OperatorCsrfCookieName}=relay-csrf-token");
        request.Headers.Add("X-CSRF-Token", "relay-csrf-token");
        request.Content = new ByteArrayContent(new byte[] { 1 });
        request.Headers.Add("X-Forwarded-For", "203.0.113.203");
        var response = await client.SendAsync(request);
        // The accept gate is tenant-origin only: operator origin falls through to the endpoint, which 404s.
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        Assert.Empty(_relay.Calls);
        Console.WriteLine($"Passed {nameof(EnrollRelay_OperatorOrigin_Routing404)}");
    }

    [Fact]
    public async Task EnrollRelay_EmptyBody_400_InvalidRequest()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();
        var request = WithDoubleSubmitCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
        request.Content = new ByteArrayContent(Array.Empty<byte>());
        request.Headers.Add("X-Forwarded-For", "203.0.113.204");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.Empty(_relay.Calls);
        Console.WriteLine($"Passed {nameof(EnrollRelay_EmptyBody_400_InvalidRequest)}");
    }

    [Fact]
    public async Task EnrollRelay_OversizeBody_400_InvalidRequest()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();
        var request = WithDoubleSubmitCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
        request.Content = new ByteArrayContent(new byte[OpaqueRelayContract.MaxOpaqueFrameBytes + 1]);
        request.Headers.Add("X-Forwarded-For", "203.0.113.205");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.Empty(_relay.Calls);
        Console.WriteLine($"Passed {nameof(EnrollRelay_OversizeBody_400_InvalidRequest)}");
    }

    // ---------- AC10: denial-path audit ----------

    [Fact]
    public async Task DenialAudit_OpaqueRelay_UnknownToken_WritesAnonymousInviteeRow()
    {
        var token = UniqueToken(); // never seeded
        using var client = CreateEdgeClient();
        var before = DenialCount();
        var request = WithDoubleSubmitCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
        request.Content = new ByteArrayContent(new byte[] { 1 });
        request.Headers.Add("X-Forwarded-For", "203.0.113.206");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var bytes = await response.Content.ReadAsByteArrayAsync();
        Assert.Equal(Generic404Fixture.BodyBytes, bytes);

        using var scope = _factory.Services.CreateScope();
        var rows = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>().Records.Skip(before).ToList();
        var row = Assert.Single(rows);
        Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, row.IdentityClass);
        Assert.Equal(AdminAcceptDenial.ReasonClassInviteNotFound, row.ReasonClass);
        Assert.Equal(AdminSurfaceOrigin.Tenant, row.Origin);
        Assert.Empty(_relay.Calls);
        Console.WriteLine($"Passed {nameof(DenialAudit_OpaqueRelay_UnknownToken_WritesAnonymousInviteeRow)}");
    }

    [Fact]
    public async Task DenialAudit_OpaqueRelay_ConsumedToken_WritesAnonymousInviteeRow()
    {
        var token = UniqueToken();
        SeedInvite(token, consumed: true);
        using var client = CreateEdgeClient();
        var before = DenialCount();
        var request = WithDoubleSubmitCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
        request.Content = new ByteArrayContent(new byte[] { 1 });
        request.Headers.Add("X-Forwarded-For", "203.0.113.207");
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var bytes = await response.Content.ReadAsByteArrayAsync();
        Assert.Equal(Generic404Fixture.BodyBytes, bytes);

        using var scope = _factory.Services.CreateScope();
        var rows = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>().Records.Skip(before).ToList();
        var row = Assert.Single(rows);
        Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, row.IdentityClass);
        Assert.Equal(AdminAcceptDenial.ReasonClassInviteNotFound, row.ReasonClass);
        Assert.Empty(_relay.Calls);
        Console.WriteLine($"Passed {nameof(DenialAudit_OpaqueRelay_ConsumedToken_WritesAnonymousInviteeRow)}");
    }

    [Fact]
    public async Task DenialAudit_OpaqueRelay_BackendFailure_503_WritesAnonymousInviteeRow()
    {
        var token = UniqueToken();
        SeedInvite(token);
        _relay.Throw = new Grpc.Core.RpcException(new Grpc.Core.Status(Grpc.Core.StatusCode.Unavailable, "signal down"));
        try
        {
            using var client = CreateEdgeClient();
            var before = DenialCount();
            var request = WithDoubleSubmitCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
            request.Content = new ByteArrayContent(new byte[] { 1, 2, 3 });
            request.Headers.Add("X-Forwarded-For", "203.0.113.208");
            var response = await client.SendAsync(request);
            Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
            var text = await response.Content.ReadAsStringAsync();
            using var body = System.Text.Json.JsonDocument.Parse(text);
            Assert.Equal("upstream_unavailable", body.RootElement.GetProperty("code").GetString());
            Assert.Equal("TenantJourney backend unreachable", body.RootElement.GetProperty("message").GetString());

            using var scope = _factory.Services.CreateScope();
            var rows = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>().Records.Skip(before).ToList();
            var row = Assert.Single(rows);
            Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, row.IdentityClass);
            Assert.Equal("upstream_unavailable", row.ReasonClass);

            // The token was NOT consumed by the failed relay.
            Assert.True(scope.ServiceProvider.GetRequiredService<AdminInviteAcceptService>().TryView(token, out _));
        }
        finally
        {
            _relay.Throw = null;
        }
        Console.WriteLine($"Passed {nameof(DenialAudit_OpaqueRelay_BackendFailure_503_WritesAnonymousInviteeRow)}");
    }

    [Fact]
    public async Task DenialAudit_OpaqueRelay_RateLimited_429_WritesAnonymousInviteeRow()
    {
        var token = UniqueToken();
        SeedInvite(token);
        const string clientKey = "203.0.113.209";
        using var client = CreateEdgeClient();
        var before = DenialCount();

        HttpResponseMessage? limited = null;
        for (var i = 0; i < _gateOptions.BurstPermitsPerWindow + 1; i++)
        {
            var request = WithDoubleSubmitCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/enroll/start", TenantHost));
            request.Content = new ByteArrayContent(new byte[] { 1 });
            request.Headers.Add("X-Forwarded-For", clientKey);
            var response = await client.SendAsync(request);
            if (i < _gateOptions.BurstPermitsPerWindow)
            {
                Assert.Equal(HttpStatusCode.OK, response.StatusCode);
            }
            else
            {
                limited = response;
            }
        }
        Assert.NotNull(limited);
        Assert.Equal(HttpStatusCode.TooManyRequests, limited!.StatusCode);
        Assert.True(limited.Headers.Contains("Retry-After"));
        Assert.Equal("{\"error\":\"rate_limit_exceeded\"}", await limited.Content.ReadAsStringAsync());

        using var scope = _factory.Services.CreateScope();
        var limitedRows = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>().Records
            .Skip(before)
            .Where(r => r.RateLimitOutcome == AdminAcceptDenial.RateLimitOutcomeLimited)
            .ToList();
        Assert.NotEmpty(limitedRows);
        Assert.All(limitedRows, r =>
        {
            Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, r.IdentityClass);
            Assert.Equal(AdminAcceptDenial.ReasonClassRateLimitExceeded, r.ReasonClass);
            Assert.Equal(AdminSurfaceOrigin.Tenant, r.Origin);
        });
        Console.WriteLine($"Passed {nameof(DenialAudit_OpaqueRelay_RateLimited_429_WritesAnonymousInviteeRow)}");
    }
}
