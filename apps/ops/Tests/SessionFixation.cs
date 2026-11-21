// SessionFixation.cs — D8 session-fixation invariants at accept (TKT-277d)
//
// The four invariants (ADR-027 D8), each a named test through the real
// pipeline (277b gate → endpoint → session store):
//   TokenSingleUseConsumed        [1] single-use token consumed at accept
//   SessionCreatedServerSide      [2] session minted server-side, no client id
//   SessionBoundToAcceptedTenant  [3] session bound to the accepted tenant
//   TokenAndSessionNeverConcurrent[4] no window where both authorize

using System;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using System.Text.Json;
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
/// Session-fixation invariant tests (TKT-277d) — the D8 accept-to-session
/// transition, under the <c>SessionFixation</c> filter.
/// </summary>
public sealed class SessionFixation : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;

    private const string TenantHost = "tenant.csprng.io";
    private const string TenantId = "22222222-2222-2222-2222-222222222222";
    private const string InviteeEmail = "founder@acme.example";

    private static int _counter;

    // TKT-277k: accept forwards to Core AcceptInvitation first — the stub
    // backend proves the forward without a live Core.
    private readonly StubJourneyBackend _stub = new();

    public SessionFixation(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://admin.csprng.io");
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(_stub);
                // TKT-316o: the accept subject is session fixation, not the
                // passport; give the first-admin accept a working mint seam.
                services.RemoveAll<IPassportBacking>();
                services.AddSingleton<IPassportBacking, OkPassportBacking>();
            });
        });
    }

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private string UniqueToken() => $"fixation-token-{System.Threading.Interlocked.Increment(ref _counter)}";

    private void SeedInvite(string token, string role = "b2.org_admin", string email = InviteeEmail, DateTimeOffset? expires = null)
    {
        using var scope = _factory.Services.CreateScope();
        var store = scope.ServiceProvider.GetRequiredService<InMemoryAdminInviteTokenStore>();
        store.Add(new AdminInviteRecord(
            AdminAcceptDenial.HashToken(token),
            TenantId,
            role,
            email,
            expires ?? DateTimeOffset.UtcNow.AddHours(1),
            Consumed: false));
    }

    private static HttpRequestMessage AcceptRequest(string token, string? forgedSessionId = null, string record = "AQID")
    {
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/invitations/{token}/accept");
        request.Headers.Host = TenantHost;
        // Pre-auth CSRF double-submit (the invitee's browser pattern).
        const string csrf = "fixation-csrf";
        var cookies = $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrf}";
        if (forgedSessionId is not null)
        {
            cookies += $"; {AdminSurfaceOrigins.TenantSessionCookieName}={forgedSessionId}";
        }
        request.Headers.Add("Cookie", cookies);
        request.Headers.Add("X-CSRF-Token", csrf);
        request.Content = JsonContent.Create(new { email = InviteeEmail, record });
        return request;
    }

    private static string? ExtractSessionCookie(HttpResponseMessage response)
    {
        if (!response.Headers.TryGetValues("Set-Cookie", out var values))
        {
            return null;
        }
        var prefix = AdminSurfaceOrigins.TenantSessionCookieName + "=";
        foreach (var header in values)
        {
            if (header.StartsWith(prefix, StringComparison.Ordinal))
            {
                var value = header[prefix.Length..];
                var semicolon = value.IndexOf(';');
                return semicolon < 0 ? value : value[..semicolon];
            }
        }
        return null;
    }

    // ---------- D8 invariant 1 ----------

    [Fact]
    public async Task TokenSingleUseConsumed()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();

        var first = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, first.StatusCode);
        Assert.NotNull(ExtractSessionCookie(first));

        // The same token again → the ONE generic denial (no enumeration:
        // consumed is indistinguishable from unknown/expired).
        var second = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.NotFound, second.StatusCode);
        var body = await second.Content.ReadAsStringAsync();
        Assert.Equal("{\"error\":\"invite_not_found\"}", body);

        Console.WriteLine($"Passed {nameof(TokenSingleUseConsumed)}");
    }

    // ---------- D8 invariant 2 ----------

    [Fact]
    public async Task SessionCreatedServerSide()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();

        // A client-supplied session identifier is IGNORED: the server mints.
        const string forged = "forged-session-id";
        var response = await client.SendAsync(AcceptRequest(token, forgedSessionId: forged));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var sessionId = ExtractSessionCookie(response);
        Assert.NotNull(sessionId);
        Assert.NotEqual(forged, sessionId);

        using var scope = _factory.Services.CreateScope();
        var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        Assert.True(sessions.TryGet(AdminSurfaceOrigin.Tenant, sessionId!, out _));
        Console.WriteLine($"Passed {nameof(SessionCreatedServerSide)}");
    }

    // ---------- D8 invariant 3 ----------

    [Fact]
    public async Task SessionBoundToAcceptedTenant()
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();

        var response = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var sessionId = ExtractSessionCookie(response);
        Assert.NotNull(sessionId);

        using var scope = _factory.Services.CreateScope();
        var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        Assert.True(sessions.TryGet(AdminSurfaceOrigin.Tenant, sessionId!, out var session));
        // The session is bound to the tenant the accept materialized —
        // from the invite record, never caller-claimed.
        Assert.Equal(
            AdminInviteAcceptService.FounderIdentityFor(
                new AdminInviteRecord("", TenantId, "b2.org_admin", InviteeEmail, default, false)),
            session.Identity);
        Assert.Equal($"tenant:{TenantId}:{InviteeEmail}", session.Identity);

        // The session is tenant-origin only: meaningless on the operator origin.
        Assert.False(sessions.TryGet(AdminSurfaceOrigin.Operator, sessionId!, out _));
        Console.WriteLine($"Passed {nameof(SessionBoundToAcceptedTenant)}");
    }

    // ---------- D8 invariant 4 ----------

    [Fact]
    public async Task TokenAndSessionNeverConcurrent()
    {
        var token = UniqueToken();
        SeedInvite(token);
        var tokenHash = AdminAcceptDenial.HashToken(token);
        using var scope = _factory.Services.CreateScope();
        var store = scope.ServiceProvider.GetRequiredService<InMemoryAdminInviteTokenStore>();

        // Pre-accept: token valid, no session yet.
        Assert.True(store.TryPeek(tokenHash, DateTimeOffset.UtcNow, out _));

        using var client = CreateEdgeClient();
        var response = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var sessionId = ExtractSessionCookie(response);
        Assert.NotNull(sessionId);

        // Post-accept: the token is dead AND the session is live — never
        // both valid at once; the consume preceded the session creation.
        Assert.False(store.TryPeek(tokenHash, DateTimeOffset.UtcNow, out _));
        using var sessionsScope = _factory.Services.CreateScope();
        var sessions = sessionsScope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        Assert.True(sessions.TryGet(AdminSurfaceOrigin.Tenant, sessionId!, out _));

        // And the dead token stays dead even while the session lives.
        var retry = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.NotFound, retry.StatusCode);
        Console.WriteLine($"Passed {nameof(TokenAndSessionNeverConcurrent)}");
    }

    // ---------- base64url opaque records (opaque WASM client) ----------

    [Theory]
    [InlineData("AQID", "010203")]               // standard, padded-equivalent
    [InlineData("-__-", "FBFFFE")]                // URL-safe alphabet
    [InlineData("AQ", "01")]                     // unpadded (was "AQ==")
    [InlineData("AQI", "0102")]                  // unpadded (was "AQI=")
    [InlineData("-w", "FB")]                     // URL-safe + unpadded
    public void DecodeOpaqueRecordAcceptsBase64Url(string record, string expectedHex)
    {
        Assert.Equal(
            Convert.FromHexString(expectedHex),
            TenantJourneyEndpoints.DecodeOpaqueRecord(record));
    }

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData("   ")]
    [InlineData("!!!")]
    [InlineData("A")]                                          // length % 4 == 1: never valid
    public void DecodeOpaqueRecordRejectsInvalid(string? record)
    {
        Assert.Null(TenantJourneyEndpoints.DecodeOpaqueRecord(record));
    }

    [Theory]
    [InlineData("-__-")]
    [InlineData("AQI")]
    public async Task AcceptSucceedsWithBase64UrlOrUnpaddedRecord(string record)
    {
        var token = UniqueToken();
        SeedInvite(token);
        using var client = CreateEdgeClient();

        var response = await client.SendAsync(AcceptRequest(token, record: record));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.NotNull(ExtractSessionCookie(response));
    }
}
