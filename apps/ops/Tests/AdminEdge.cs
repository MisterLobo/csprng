// AdminEdgeTests.cs - Admin-edge security foundation tests (TKT-277a)
//
// One test per acceptance criterion (AC1-AC7):
//   CorsPolicyEnforced             [AC1] CORS restricted to the admin-surface origins; all others rejected
//   RateLimited                    [AC2] excessive requests rejected with 429
//   OperatorAuthEnforced           [AC3] unauthenticated requests to protected endpoints rejected (OPAQUE-first per ADR-017)
//   SessionCookieSecure            [AC4] session cookies carry HttpOnly, Secure, SameSite
//   SessionCookieInsecureDevPosture[TKT-330] dev posture: tenant cookie without Secure
//   CsrfEnforced                   [AC5] missing/invalid CSRF token on state-changing methods rejected
//   AllowlistEnforced              [AC6] non-allowlist operator rejected
//   SeparateSessionStoresPerOrigin [AC7] a session created on one origin is not valid on the other (D8)
//
// Hosts are the recommendation-note values (admin.csprng.io / tenant.csprng.io —
// NOT pinned), exercised explicitly via the Host header.

using System;
using System.Collections.Generic;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Xunit;
using CsPrng.Ops.AdminEdge;
using CsPrng.Ops.TenantJourney;

namespace CsPrng.Ops.Tests;

/// <summary>
/// Admin-edge security foundation tests (TKT-277a) — the seven edge components
/// named by the ticket's ACs, under the <c>AdminEdge</c> filter.
/// </summary>
public sealed class AdminEdge : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly AdminEdgeOptions _options;

    // Each test announces "Passed <TestName>" on success: the ticket's AC bars
    // grep the console output for that literal (the runner itself prints the
    // fully-qualified name). The line appears only when the test exists and
    // passes — the bar stays load-bearing (absent on failure / no match).
    private const string OperatorHost = "admin.csprng.io";
    private const string TenantHost = "tenant.csprng.io";
    private const string AllowlistedOperator = "ops-admin@csprng.io";

    public AdminEdge(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.ConfigureServices(services =>
            {
                // The operator allowlist (ADR-025 §1 trust function): one
                // allowlisted operator for the suite. The fail-closed default
                // is empty — this override is the deployment's decision.
                var options = AdminEdgeOptions.FromEnvironment();
                services.AddSingleton(options with { OperatorAllowlist = new HashSet<string> { AllowlistedOperator } });
                // TKT-316o: a first-admin accept fails closed without a mint
                // seam; this class exercises the edge, not the passport.
                services.RemoveAll<IPassportBacking>();
                services.AddSingleton<IPassportBacking, OkPassportBacking>();
            });
            builder.UseEnvironment("Testing");
        });

        using var scope = _factory.Services.CreateScope();
        _options = scope.ServiceProvider.GetRequiredService<AdminEdgeOptions>();
    }

    // ---------- helpers ----------

    // Container-free client over the factory's handler: cookie handling is
    // fully explicit in the tests (the edge sets Secure cookies; the in-memory
    // handler needs no real network stack, and explicit handling keeps each
    // request's cookie set deterministic).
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

    // Carries the explicit session cookie (the client is container-free, so
    // session cookies are always carried explicitly).
    private static HttpRequestMessage WithSessionCookie(HttpRequestMessage request, string sessionId, string host) =>
        WithCookies(request, (AdminSurfaceOrigins.SessionCookieName(HostOrigin(host)), sessionId));

    // Sets ONE Cookie header (duplicate Cookie headers do not parse reliably).
    private static HttpRequestMessage WithCookies(HttpRequestMessage request, params (string Name, string Value)[] cookies)
    {
        request.Headers.Remove("Cookie");
        request.Headers.Add("Cookie", string.Join("; ", cookies.Select(cookie => $"{cookie.Name}={cookie.Value}")));
        return request;
    }

    private static AdminSurfaceOrigin HostOrigin(string host) =>
        string.Equals(host, OperatorHost, StringComparison.Ordinal) ? AdminSurfaceOrigin.Operator : AdminSurfaceOrigin.Tenant;

    private static HttpRequestMessage WithOrigin(HttpRequestMessage request, string origin)
    {
        request.Headers.Add("Origin", origin);
        return request;
    }

    private static IEnumerable<string> SetCookieHeaders(HttpResponseMessage response) =>
        response.Headers.TryGetValues("Set-Cookie", out var values) ? values : Enumerable.Empty<string>();

    private static string? ExtractCookieValue(HttpResponseMessage response, string cookieName)
    {
        foreach (var header in SetCookieHeaders(response))
        {
            var segment = header.Split(';')[0].Trim();
            var separator = segment.IndexOf('=');
            if (separator > 0 && string.Equals(segment[..separator], cookieName, StringComparison.Ordinal))
            {
                return segment[(separator + 1)..];
            }
        }
        return null;
    }

    /// <summary>
    /// Operator login ceremony: a safe GET to obtain the per-origin CSRF cookie,
    /// then the login POST carrying the CSRF token. The GET targets an app path
    /// (the SPA shell), not a health endpoint — health responses stay clean.
    /// </summary>
    private async Task<(HttpResponseMessage Response, string SessionId)> LoginAsync(HttpClient client, string identity, string host)
    {
        var get = await client.SendAsync(CreateRequest(HttpMethod.Get, "/auth/session", host));
        var csrfCookieName = AdminSurfaceOrigins.CsrfCookieName(HostOrigin(host));
        var csrfToken = ExtractCookieValue(get, csrfCookieName);
        Assert.False(string.IsNullOrEmpty(csrfToken));

        var request = new HttpRequestMessage(HttpMethod.Post, "/auth/login")
        {
            Content = JsonContent.Create(new { identity, assertion = "test-opaque-assertion" }),
        };
        request.Headers.Host = host;
        request.Headers.Add("X-CSRF-Token", csrfToken);
        WithCookies(request, (csrfCookieName, csrfToken));

        var response = await client.SendAsync(request);
        return (response, ExtractCookieValue(response, AdminSurfaceOrigins.SessionCookieName(HostOrigin(host))) ?? string.Empty);
    }

    // ---------- AC1 — CORS policy ----------

    [Fact]
    public async Task CorsPolicyEnforced()
    {
        using var client = CreateEdgeClient();

        // The two admin-surface origins are echoed by the policy...
        var operatorResponse = await client.SendAsync(
            WithOrigin(CreateRequest(HttpMethod.Get, "/healthz", OperatorHost), "https://" + OperatorHost));
        Assert.Equal(HttpStatusCode.OK, operatorResponse.StatusCode);
        Assert.True(operatorResponse.Headers.TryGetValues("Access-Control-Allow-Origin", out var operatorOrigins));
        Assert.Equal("https://" + OperatorHost, Assert.Single(operatorOrigins));

        var tenantResponse = await client.SendAsync(
            WithOrigin(CreateRequest(HttpMethod.Get, "/healthz", TenantHost), "https://" + TenantHost));
        Assert.Equal(HttpStatusCode.OK, tenantResponse.StatusCode);
        Assert.True(tenantResponse.Headers.TryGetValues("Access-Control-Allow-Origin", out var tenantOrigins));
        Assert.Equal("https://" + TenantHost, Assert.Single(tenantOrigins));

        // ...and every other origin is rejected outright: 403, no ACAO header.
        var evilResponse = await client.SendAsync(
            WithOrigin(CreateRequest(HttpMethod.Get, "/healthz", OperatorHost), "https://evil.example.com"));
        Assert.Equal(HttpStatusCode.Forbidden, evilResponse.StatusCode);
        Assert.False(evilResponse.Headers.TryGetValues("Access-Control-Allow-Origin", out _));

        // Preflight against an allowed origin is answered with the policy headers.
        var preflight = WithOrigin(CreateRequest(HttpMethod.Options, "/auth/login", OperatorHost), "https://" + OperatorHost);
        preflight.Headers.Add("Access-Control-Request-Method", "POST");
        var preflightResponse = await client.SendAsync(preflight);
        Assert.True(preflightResponse.StatusCode is HttpStatusCode.OK or HttpStatusCode.NoContent);
        Assert.True(preflightResponse.Headers.TryGetValues("Access-Control-Allow-Origin", out var preflightOrigins));
        Assert.Equal("https://" + OperatorHost, Assert.Single(preflightOrigins));
        Assert.Contains(
            preflightResponse.Headers.GetValues("Access-Control-Allow-Methods"),
            methods => methods.Contains("POST", StringComparison.Ordinal));

        // Preflight requesting Idempotency-Key (admin accept POST): allowed.
        var idemPreflight = WithOrigin(CreateRequest(HttpMethod.Options, "/auth/login", OperatorHost), "https://" + OperatorHost);
        idemPreflight.Headers.Add("Access-Control-Request-Method", "POST");
        idemPreflight.Headers.Add("Access-Control-Request-Headers", "Idempotency-Key");
        var idemPreflightResponse = await client.SendAsync(idemPreflight);
        Assert.True(idemPreflightResponse.StatusCode is HttpStatusCode.OK or HttpStatusCode.NoContent);
        Assert.True(idemPreflightResponse.Headers.TryGetValues("Access-Control-Allow-Headers", out var idemHeaders));
        Assert.Contains(
            idemHeaders,
            headers => headers.Split(',').Select(h => h.Trim()).Contains("Idempotency-Key", StringComparer.OrdinalIgnoreCase));

        // Preflight against any other origin is rejected without CORS headers.
        var evilPreflight = WithOrigin(CreateRequest(HttpMethod.Options, "/auth/login", OperatorHost), "https://evil.example.com");
        evilPreflight.Headers.Add("Access-Control-Request-Method", "POST");
        var evilPreflightResponse = await client.SendAsync(evilPreflight);
        Assert.Equal(HttpStatusCode.Forbidden, evilPreflightResponse.StatusCode);
        Assert.False(evilPreflightResponse.Headers.TryGetValues("Access-Control-Allow-Origin", out _));

        Console.WriteLine($"Passed {nameof(CorsPolicyEnforced)}");
    }

    // ---------- AC2 — Rate-limiting ----------

    [Fact]
    public async Task RateLimited()
    {
        using var client = CreateEdgeClient();

        // Unique partition key (X-Forwarded-For as the trusted ingress presents
        // it — TEST-NET-3 documentation range) isolates this test's budget from
        // every other test in the suite.
        const string clientKey = "203.0.113.77";
        var statuses = new List<HttpStatusCode>();

        for (var i = 0; i < _options.RateLimitPermits + 1; i++)
        {
            var request = CreateRequest(HttpMethod.Get, "/healthz", OperatorHost);
            request.Headers.Add("X-Forwarded-For", clientKey);
            statuses.Add((await client.SendAsync(request)).StatusCode);
        }

        // The first RateLimitPermits requests succeed; every request past the
        // budget is rejected with 429.
        Assert.All(statuses.Take(_options.RateLimitPermits), status => Assert.Equal(HttpStatusCode.OK, status));
        Assert.All(statuses.Skip(_options.RateLimitPermits), status => Assert.Equal(HttpStatusCode.TooManyRequests, status));

        // The 429 carries Retry-After.
        var limitedRequest = CreateRequest(HttpMethod.Get, "/healthz", OperatorHost);
        limitedRequest.Headers.Add("X-Forwarded-For", clientKey);
        var limitedResponse = await client.SendAsync(limitedRequest);
        Assert.Equal(HttpStatusCode.TooManyRequests, limitedResponse.StatusCode);
        Assert.True(limitedResponse.Headers.Contains("Retry-After"));

        Console.WriteLine($"Passed {nameof(RateLimited)}");
    }

    // ---------- AC3 — OPAQUE-first auth ----------

    [Fact]
    public async Task OperatorAuthEnforced()
    {
        using var client = CreateEdgeClient();

        // No session cookie → 401.
        var anonymous = await client.SendAsync(CreateRequest(HttpMethod.Get, "/auth/session", OperatorHost));
        Assert.Equal(HttpStatusCode.Unauthorized, anonymous.StatusCode);

        // A forged session id (no such session in the operator store) → 401.
        var forged = await client.SendAsync(
            WithSessionCookie(CreateRequest(HttpMethod.Get, "/auth/session", OperatorHost), "forged-session-id", OperatorHost));
        Assert.Equal(HttpStatusCode.Unauthorized, forged.StatusCode);

        // An expired session → 401 (mint, force expiry, present).
        using (var scope = _factory.Services.CreateScope())
        {
            var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
            var session = sessions.Create(AdminSurfaceOrigin.Operator, AllowlistedOperator);
            session.ExpiresAt = DateTimeOffset.UtcNow.AddMinutes(-1);
            var expired = await client.SendAsync(
                WithSessionCookie(CreateRequest(HttpMethod.Get, "/auth/session", OperatorHost), session.SessionId, OperatorHost));
            Assert.Equal(HttpStatusCode.Unauthorized, expired.StatusCode);
        }

        // A valid session minted by the login ceremony → 200.
        var (login, sessionId) = await LoginAsync(client, AllowlistedOperator, OperatorHost);
        Assert.Equal(HttpStatusCode.OK, login.StatusCode);
        Assert.False(string.IsNullOrEmpty(sessionId));

        var authenticated = await client.SendAsync(
            WithSessionCookie(CreateRequest(HttpMethod.Get, "/auth/session", OperatorHost), sessionId, OperatorHost));
        Assert.Equal(HttpStatusCode.OK, authenticated.StatusCode);
        var body = await authenticated.Content.ReadFromJsonAsync<Dictionary<string, object?>>();
        Assert.NotNull(body);
        Assert.Equal(AllowlistedOperator, body["identity"]?.ToString());

        Console.WriteLine($"Passed {nameof(OperatorAuthEnforced)}");
    }

    // ---------- AC4 — Session cookie attributes ----------

    [Fact]
    public async Task SessionCookieSecure()
    {
        // The cookie configuration carries all three attributes (the AC's literal bar).
        Assert.True(_options.SessionCookieHttpOnly, "session cookies must be HttpOnly (D6(c))");
        Assert.True(_options.SessionCookieSecure, "session cookies must be Secure (D6(c))");
        Assert.Equal(SameSiteMode.Strict, _options.SessionCookieSameSite);

        // The emitted Set-Cookie header carries all three attributes on the wire.
        using var client = CreateEdgeClient();
        var (login, _) = await LoginAsync(client, AllowlistedOperator, OperatorHost);
        Assert.Equal(HttpStatusCode.OK, login.StatusCode);

        var setCookie = Assert.Single(
            SetCookieHeaders(login),
            header => header.StartsWith(AdminSurfaceOrigins.OperatorSessionCookieName + "=", StringComparison.Ordinal));
        Assert.Contains("HttpOnly", setCookie, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("Secure", setCookie, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("SameSite=Strict", setCookie, StringComparison.OrdinalIgnoreCase);

        Console.WriteLine($"Passed {nameof(SessionCookieSecure)}");
    }

    // ---------- TKT-330 AC5(b) — Dev (insecure) cookie posture ----------

    [Fact]
    public async Task SessionCookieInsecureDevPosture()
    {
        // Plain-HTTP dev posture (ADMIN_SESSION_COOKIE_SECURE=false): the
        // tenant session cookie is emitted WITHOUT Secure so the browser
        // stores it over HTTP, while HttpOnly + SameSite=Strict stay. A
        // dedicated factory carries the insecure option; the shared fixture
        // keeps the secure default (SessionCookieSecure above).
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://admin.csprng.io");
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);

        var stub = new StubJourneyBackend();
        using var insecureFactory = new WebApplicationFactory<Program>().WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(stub);
                services.RemoveAll<IPassportBacking>();
                services.AddSingleton<IPassportBacking, OkPassportBacking>();
                services.RemoveAll<AdminEdgeOptions>();
                services.AddSingleton(
                    AdminEdgeOptions.FromEnvironment() with { SessionCookieSecure = false });
            });
        });

        using var scope = insecureFactory.Services.CreateScope();
        var options = scope.ServiceProvider.GetRequiredService<AdminEdgeOptions>();
        Assert.False(options.SessionCookieSecure, "dev posture must not be Secure");

        const string token = "insecure-dev-posture-token-330";
        const string tenantId = "33333333-3333-3333-3333-333333333333";
        const string email = "founder@acme.example";
        var store = scope.ServiceProvider.GetRequiredService<InMemoryAdminInviteTokenStore>();
        store.Add(new AdminInviteRecord(
            AdminAcceptDenial.HashToken(token),
            tenantId,
            "b2.org_admin",
            email,
            DateTimeOffset.UtcNow.AddHours(1),
            Consumed: false));

        using var client = new HttpClient(insecureFactory.Server.CreateHandler())
        {
            BaseAddress = new Uri("https://localhost"),
        };
        const string csrf = "insecure-dev-csrf";
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/invitations/{token}/accept");
        request.Headers.Host = TenantHost;
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrf}");
        request.Headers.Add("X-CSRF-Token", csrf);
        request.Content = JsonContent.Create(new { email, record = "AQID" });

        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);

        var setCookie = Assert.Single(
            SetCookieHeaders(response),
            header => header.StartsWith(
                AdminSurfaceOrigins.TenantSessionCookieName + "=", StringComparison.Ordinal));
        Assert.Contains("HttpOnly", setCookie, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("SameSite=Strict", setCookie, StringComparison.OrdinalIgnoreCase);
        var attributes = setCookie.Split(';').Skip(1).Select(attribute => attribute.Trim());
        Assert.DoesNotContain(
            attributes,
            attribute => string.Equals(attribute, "Secure", StringComparison.OrdinalIgnoreCase));

        // The same accept emits the tenant_slug the frontend consumes (AC1).
        var body = await response.Content.ReadFromJsonAsync<Dictionary<string, object?>>();
        Assert.NotNull(body);
        Assert.Equal("acme", body["tenant_slug"]?.ToString());

        Console.WriteLine($"Passed {nameof(SessionCookieInsecureDevPosture)}");
    }

    // ---------- AC5 — CSRF ----------

    [Fact]
    public async Task CsrfEnforced()
    {
        using var client = CreateEdgeClient();

        // The login ceremony itself is a state-changing method and CSRF-protected:
        // a login POST with no CSRF token is rejected before the ceremony runs.
        var bareLogin = new HttpRequestMessage(HttpMethod.Post, "/auth/login")
        {
            Content = JsonContent.Create(new { identity = AllowlistedOperator, assertion = "test-opaque-assertion" }),
        };
        bareLogin.Headers.Host = OperatorHost;
        var bareLoginResponse = await client.SendAsync(bareLogin);
        Assert.Equal(HttpStatusCode.BadRequest, bareLoginResponse.StatusCode);

        // Authenticated state-changing methods: missing token → 400.
        var (login, sessionId) = await LoginAsync(client, AllowlistedOperator, OperatorHost);
        Assert.Equal(HttpStatusCode.OK, login.StatusCode);

        var noToken = WithSessionCookie(CreateRequest(HttpMethod.Post, "/auth/logout", OperatorHost), sessionId, OperatorHost);
        Assert.Equal(HttpStatusCode.BadRequest, (await client.SendAsync(noToken)).StatusCode);

        // Invalid token (not the session-bound token) → 400.
        var badToken = WithCookies(
            CreateRequest(HttpMethod.Post, "/auth/logout", OperatorHost),
            (AdminSurfaceOrigins.OperatorCsrfCookieName, "attacker-token"),
            (AdminSurfaceOrigins.OperatorSessionCookieName, sessionId));
        badToken.Headers.Add("X-CSRF-Token", "attacker-token");
        Assert.Equal(HttpStatusCode.BadRequest, (await client.SendAsync(badToken)).StatusCode);

        // Valid session-bound CSRF token → logout succeeds (204). The GET is
        // authenticated, so the edge issues the SESSION-BOUND token (not a
        // pre-auth double-submit token).
        var get = await client.SendAsync(
            WithSessionCookie(CreateRequest(HttpMethod.Get, "/auth/session", OperatorHost), sessionId, OperatorHost));
        var csrfToken = ExtractCookieValue(get, AdminSurfaceOrigins.OperatorCsrfCookieName);
        Assert.NotNull(csrfToken);
        var goodToken = WithCookies(
            CreateRequest(HttpMethod.Post, "/auth/logout", OperatorHost),
            (AdminSurfaceOrigins.OperatorCsrfCookieName, csrfToken),
            (AdminSurfaceOrigins.OperatorSessionCookieName, sessionId));
        goodToken.Headers.Add("X-CSRF-Token", csrfToken);
        Assert.Equal(HttpStatusCode.NoContent, (await client.SendAsync(goodToken)).StatusCode);

        Console.WriteLine($"Passed {nameof(CsrfEnforced)}");
    }

    // ---------- AC6 — Operator allowlist ----------

    [Fact]
    public async Task AllowlistEnforced()
    {
        using var client = CreateEdgeClient();

        // The allowlisted operator may log in on the operator origin.
        var (login, _) = await LoginAsync(client, AllowlistedOperator, OperatorHost);
        Assert.Equal(HttpStatusCode.OK, login.StatusCode);

        // A non-allowlisted identity is rejected (403) before any session is minted.
        const string intruder = "intruder@example.com";
        var rejected = await LoginAsync(client, intruder, OperatorHost);
        Assert.Equal(HttpStatusCode.Forbidden, rejected.Response.StatusCode);

        // The edge's operator allowlist (configuration) admits exactly the allowed operator.
        Assert.Contains(AllowlistedOperator, _options.OperatorAllowlist);
        Assert.DoesNotContain(intruder, _options.OperatorAllowlist);

        Console.WriteLine($"Passed {nameof(AllowlistEnforced)}");
    }

    // ---------- AC7 — Separate session stores per origin (D8) ----------

    [Fact]
    public async Task SeparateSessionStoresPerOrigin()
    {
        // Separate cookie namespaces per origin (D8).
        Assert.NotEqual(AdminSurfaceOrigins.OperatorSessionCookieName, AdminSurfaceOrigins.TenantSessionCookieName);
        Assert.NotEqual(AdminSurfaceOrigins.OperatorCsrfCookieName, AdminSurfaceOrigins.TenantCsrfCookieName);

        // Separate server-side session stores: a session id minted for one
        // origin does not exist in the other origin's store — both directions.
        using (var scope = _factory.Services.CreateScope())
        {
            var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();

            var operatorSession = sessions.Create(AdminSurfaceOrigin.Operator, AllowlistedOperator);
            Assert.True(sessions.TryGet(AdminSurfaceOrigin.Operator, operatorSession.SessionId, out _));
            Assert.False(sessions.TryGet(AdminSurfaceOrigin.Tenant, operatorSession.SessionId, out _));

            var tenantSession = sessions.Create(AdminSurfaceOrigin.Tenant, "founder@example.com");
            Assert.True(sessions.TryGet(AdminSurfaceOrigin.Tenant, tenantSession.SessionId, out _));
            Assert.False(sessions.TryGet(AdminSurfaceOrigin.Operator, tenantSession.SessionId, out _));
        }

        // On the wire: the operator session id, presented on the tenant origin
        // under the tenant cookie name, is not a session there.
        using var client = CreateEdgeClient();
        using (var scope = _factory.Services.CreateScope())
        {
            var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
            var operatorSession = sessions.Create(AdminSurfaceOrigin.Operator, AllowlistedOperator);

            var request = CreateRequest(HttpMethod.Get, "/auth/session", TenantHost);
            request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantSessionCookieName}={operatorSession.SessionId}");
            Assert.Equal(HttpStatusCode.Unauthorized, (await client.SendAsync(request)).StatusCode);
        }

        Console.WriteLine($"Passed {nameof(SeparateSessionStoresPerOrigin)}");
    }
}
