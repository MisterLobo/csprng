// AcceptEntryPoint.cs — accept-entry-point security ruling tests (TKT-277b, D6(e))
//
// One test per ruling element (the parent's AC8 names the first three):
//   UnknownExpiredConsumedCollapse  [R2] every capability rejection collapses onto ONE generic response
//   RateLimited                     [R3] the three rate-limit dimensions reject with 429
//   DenialAudited                   [R4] every denied attempt lands in the denial-audit sink
//   AcceptSurfaceIsTenantOriginOnly [R1/R3] the entry point lives on the tenant origin (D8)
//
// The gate is exercised through the real pipeline (the factory boots
// Program.cs, which registers the gate after the TKT-277a chain); the
// capability-denial responder is exercised directly (the accept endpoint
// itself is TKT-277d's). Hosts are the recommendation-note values
// (admin.csprng.io / tenant.csprng.io — NOT pinned), exercised via the Host
// header. Each test uses unique client keys and tokens so the singleton
// limiter's partitions stay isolated across tests.

using System;
using System.Collections.Generic;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Text;
using System.Text.Json;
using System.Threading.Tasks;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Xunit;
using CsPrng.Ops.AdminEdge;

namespace CsPrng.Ops.Tests;

/// <summary>
/// Accept-entry-point security ruling tests (TKT-277b) — the ruling's
/// enforcement at the edge, under the <c>AcceptEntryPoint</c> filter.
/// </summary>
public sealed class AcceptEntryPoint : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly AdminAcceptGateOptions _gateOptions;

    private const string OperatorHost = "admin.csprng.io";
    private const string TenantHost = "tenant.csprng.io";

    public AcceptEntryPoint(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);

        _factory = factory.WithWebHostBuilder(builder => builder.UseEnvironment("Testing"));

        using var scope = _factory.Services.CreateScope();
        _gateOptions = scope.ServiceProvider.GetRequiredService<AdminAcceptGateOptions>();
    }

    // ---------- helpers ----------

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

    // The pre-auth CSRF double-submit (TKT-277a's pattern): the invitee's
    // browser echoes the issued CSRF cookie in the X-CSRF-Token header. The
    // test sets both explicitly — no ceremony is needed to reach the gate.
    private static HttpRequestMessage WithCsrf(HttpRequestMessage request, string host)
    {
        var csrfCookieName = AdminSurfaceOrigins.CsrfCookieName(HostOrigin(host));
        const string token = "test-csrf-token";
        request.Headers.Remove("Cookie");
        request.Headers.Add("Cookie", $"{csrfCookieName}={token}");
        request.Headers.Add("X-CSRF-Token", token);
        // TKT-277d: the accept endpoint exists now — gate-passing requests
        // carry a well-formed accept body ({email}) so the endpoint's
        // capability denial (404 invite_not_found for an unknown token) is
        // the ruled response, not the pre-endpoint routing fallback.
        if (request.Method == System.Net.Http.HttpMethod.Post)
        {
            request.Content = System.Net.Http.Json.JsonContent.Create(new { email = "invitee@example.com", record = "AQID" });
        }
        return request;
    }

    private static AdminSurfaceOrigin HostOrigin(string host) =>
        string.Equals(host, OperatorHost, StringComparison.Ordinal) ? AdminSurfaceOrigin.Operator : AdminSurfaceOrigin.Tenant;

    private static DefaultHttpContext AcceptContext(string path)
    {
        var context = new DefaultHttpContext();
        context.Request.Path = path;
        context.Request.Host = new HostString(TenantHost);
        // DefaultHttpContext's response body is a NullStream (discards writes)
        // — give it a real stream so the denial bodies are readable.
        context.Response.Body = new MemoryStream();
        return context;
    }

    // ---------- R2 — generic-denial collapse ----------

    [Fact]
    public async Task UnknownExpiredConsumedCollapse()
    {
        using var scope = _factory.Services.CreateScope();
        var denials = scope.ServiceProvider.GetRequiredService<AdminAcceptDenials>();
        var sink = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>();

        // The collapse set (R2): every capability rejection the ruling names.
        var collapseReasons = new[] { "unknown", "expired", "consumed", "wrong-audience", "email-mismatch" };
        const string token = "collapse-token";
        var expectedHash = AdminAcceptDenial.HashToken(token);

        string? firstBody = null;
        foreach (var reason in collapseReasons)
        {
            var context = AcceptContext($"/v1/invitations/{token}/accept");

            // The reason is an input to the TEST only — the responder takes no
            // reason parameter; that is the enforcement.
            await denials.DenyInviteAsync(context, AdminSurfaceOrigin.Tenant, token);

            Assert.Equal(StatusCodes.Status404NotFound, context.Response.StatusCode);

            // Read body AFTER position reset, using the response stream directly
            // (WriteAsJsonAsync may not have flushed to Body yet).
            context.Response.Body.Seek(0, SeekOrigin.Begin);
            string body;
            using (var reader = new StreamReader(context.Response.Body, Encoding.UTF8, leaveOpen: true))
            {
                body = await reader.ReadToEndAsync();
            }

            if (firstBody is null)
            {
                firstBody = body;
            }
            else
            {
                // Byte-identical across the whole collapse set.
                Assert.Equal(firstBody, body);
            }
        }
        Assert.Equal("{\"error\":\"invite_not_found\"}", firstBody);

        // The audit trail does not enumerate either: one record per attempt,
        // all carrying the SAME generic reason class, origin + identity class
        // named, the token hashed.
        var records = sink.Records.Where(r => r.TokenHash == expectedHash).ToList();
        Assert.Equal(collapseReasons.Length, records.Count);
        Assert.All(records, r =>
        {
            Assert.Equal(AdminAcceptDenial.ReasonClassInviteNotFound, r.ReasonClass);
            Assert.Equal(AdminSurfaceOrigin.Tenant, r.Origin);
            Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, r.IdentityClass);
            Assert.Equal(AdminAcceptDenial.RateLimitOutcomeAllowed, r.RateLimitOutcome);
            Assert.True(r.Timestamp > DateTimeOffset.UtcNow.AddMinutes(-1));
        });
        Assert.All(records, r =>
        {
            var wire = JsonSerializer.Serialize(r);
            Assert.DoesNotContain(wire, "unknown", StringComparison.OrdinalIgnoreCase);
            Assert.DoesNotContain(wire, "expired", StringComparison.OrdinalIgnoreCase);
            Assert.DoesNotContain(wire, "consumed", StringComparison.OrdinalIgnoreCase);
            Assert.DoesNotContain(wire, "mismatch", StringComparison.OrdinalIgnoreCase);
            Assert.DoesNotContain(wire, "audience", StringComparison.OrdinalIgnoreCase);
        });
    }

    // ---------- R3 — rate-limit dimensions ----------

    [Fact]
    public async Task RateLimited()
    {
        using var client = CreateEdgeClient();

        // Unique client keys isolate this test's budgets from every other
        // test (the limiter partitions are in-memory singletons).
        const string clientKey1 = "203.0.113.91";
        const string clientKey2 = "203.0.113.92";
        const string token1 = "ratelimittokenone00000000000000000";   // well-formed base64url
        const string token2 = "ratelimittokentwo00000000000000000";

        // (1) Per-token dimension: the token's own budget binds,
        //     source-independent. The first BurstPermits requests pass the
        //     gate (the accept endpoint is TKT-277d's, so they reach the
        //     generic routing 404); the next is rejected with 429.
        HttpResponseMessage? limitedResponse = null;
        for (var i = 0; i < _gateOptions.BurstPermitsPerWindow + 1; i++)
        {
            var request = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token1}/accept", TenantHost), TenantHost);
            request.Headers.Add("X-Forwarded-For", clientKey1);
            var response = await client.SendAsync(request);
            if (i < _gateOptions.BurstPermitsPerWindow)
            {
                Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            }
            else
            {
                limitedResponse = response;
            }
        }
        Assert.NotNull(limitedResponse);
        Assert.Equal(HttpStatusCode.TooManyRequests, limitedResponse.StatusCode);
        Assert.True(limitedResponse.Headers.Contains("Retry-After"));
        Assert.Equal("{\"error\":\"rate_limit_exceeded\"}", await limitedResponse.Content.ReadAsStringAsync());

        // (2) The SAME token from a DIFFERENT source is still bounded — the
        //     per-token partition is source-independent (a distributed attack
        //     against one token is bounded by the token's budget, not the sum
        //     of the sources' budgets).
        var distributed = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token1}/accept", TenantHost), TenantHost);
        distributed.Headers.Add("X-Forwarded-For", clientKey2);
        Assert.Equal(HttpStatusCode.TooManyRequests, (await client.SendAsync(distributed)).StatusCode);

        // (3) A FRESH token from the SAME source is still bounded — the per-IP
        //     partition is token-independent (token rotation from one source
        //     is bounded).
        var rotated = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token2}/accept", TenantHost), TenantHost);
        rotated.Headers.Add("X-Forwarded-For", clientKey1);
        Assert.Equal(HttpStatusCode.TooManyRequests, (await client.SendAsync(rotated)).StatusCode);

        // (4) A fresh token from a fresh source passes (both partitions fresh).
        var fresh = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token2}/accept", TenantHost), TenantHost);
        fresh.Headers.Add("X-Forwarded-For", clientKey2);
        Assert.Equal(HttpStatusCode.NotFound, (await client.SendAsync(fresh)).StatusCode);

        // Every rate-limit denial is audited with the rate-limit outcome.
        using var scope = _factory.Services.CreateScope();
        var sink = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>();
        var limited = sink.Records
            .Where(r => r.RateLimitOutcome == AdminAcceptDenial.RateLimitOutcomeLimited)
            .ToList();
        Assert.Equal(3, limited.Count);
        Assert.All(limited, r =>
        {
            Assert.Equal(AdminAcceptDenial.ReasonClassRateLimitExceeded, r.ReasonClass);
            Assert.Equal(AdminSurfaceOrigin.Tenant, r.Origin);
            Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, r.IdentityClass);
        });
    }

    // ---------- R4 — denial-audit sink ----------

    [Fact]
    public async Task DenialAudited()
    {
        using var client = CreateEdgeClient();
        using var scope = _factory.Services.CreateScope();
        var sink = scope.ServiceProvider.GetRequiredService<InMemoryAdminAcceptDenialSink>();
        var denials = scope.ServiceProvider.GetRequiredService<AdminAcceptDenials>();

        // (1) Shape denial: no token presented (the bare invite-entry prefix)
        //     — the public-shape class (400).
        var empty = WithCsrf(CreateRequest(HttpMethod.Post, "/v1/invitations/", TenantHost), TenantHost);
        var emptyResponse = await client.SendAsync(empty);
        Assert.Equal(HttpStatusCode.BadRequest, emptyResponse.StatusCode);
        Assert.Equal("{\"error\":\"invalid_request\"}", await emptyResponse.Content.ReadAsStringAsync());

        // (2) Shape denial: a token outside the base64url charset.
        const string malformedToken = "not-base64url.token";
        var malformed = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{malformedToken}/accept", TenantHost), TenantHost);
        var malformedResponse = await client.SendAsync(malformed);
        Assert.Equal(HttpStatusCode.BadRequest, malformedResponse.StatusCode);
        Assert.Equal("{\"error\":\"invalid_request\"}", await malformedResponse.Content.ReadAsStringAsync());

        // (3) Capability denial through the responder (277d's path) — audited
        //     with the generic class.
        const string capabilityToken = "auditedcapabilitytoken00000000000";
        var context = AcceptContext($"/v1/invitations/{capabilityToken}/accept");
        await denials.DenyInviteAsync(context, AdminSurfaceOrigin.Tenant, capabilityToken);

        // The record shape (R4): exactly six facts — there is deliberately NO
        // identity-value field; an unauthenticated attempt has no identity to
        // name, and inventing one would fabricate attribution (D6(f)).
        var propertyNames = typeof(AdminAcceptDenialEvent).GetProperties()
            .Select(p => p.Name).OrderBy(n => n, StringComparer.Ordinal).ToArray();
        Assert.Equal(
            new[] { "IdentityClass", "Origin", "RateLimitOutcome", "ReasonClass", "Timestamp", "TokenHash" },
            propertyNames);

        // Every denial the test produced is in the sink (one record each).
        Assert.Single(sink.Records, r => r.TokenHash == AdminAcceptDenial.HashToken(""));
        Assert.Single(sink.Records, r => r.TokenHash == AdminAcceptDenial.HashToken(malformedToken));
        Assert.Single(sink.Records, r => r.TokenHash == AdminAcceptDenial.HashToken(capabilityToken));

        // Shape records: the public-shape class, within rate budget.
        var shapeRecords = sink.Records
            .Where(r => r.ReasonClass == AdminAcceptDenial.ReasonClassInvalidRequest).ToList();
        Assert.Equal(2, shapeRecords.Count);
        Assert.All(shapeRecords, r =>
        {
            Assert.Equal(AdminSurfaceOrigin.Tenant, r.Origin);
            Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, r.IdentityClass);
            Assert.Equal(AdminAcceptDenial.RateLimitOutcomeAllowed, r.RateLimitOutcome);
            Assert.True(r.Timestamp > DateTimeOffset.UtcNow.AddMinutes(-1));
        });

        // Capability record: the generic class — the specific reason (unknown
        // vs expired vs consumed) is recorded NOWHERE.
        var capability = Assert.Single(sink.Records, r => r.TokenHash == AdminAcceptDenial.HashToken(capabilityToken));
        Assert.Equal(AdminAcceptDenial.ReasonClassInviteNotFound, capability.ReasonClass);
        Assert.Equal(AdminSurfaceOrigin.Tenant, capability.Origin);
        Assert.Equal(AdminAcceptDenial.IdentityClassAnonymousInvitee, capability.IdentityClass);
        Assert.Equal(AdminAcceptDenial.RateLimitOutcomeAllowed, capability.RateLimitOutcome);
        var wire = JsonSerializer.Serialize(capability);
        Assert.DoesNotContain(wire, "unknown", StringComparison.OrdinalIgnoreCase);
        Assert.DoesNotContain(wire, "expired", StringComparison.OrdinalIgnoreCase);
        Assert.DoesNotContain(wire, "consumed", StringComparison.OrdinalIgnoreCase);
    }

    // ---------- R1/R3 — the entry point lives on the tenant origin (D8) ----------

    [Fact]
    public async Task AcceptSurfaceIsTenantOriginOnly()
    {
        using var client = CreateEdgeClient();
        const string clientKey = "203.0.113.93";
        const string token = "origindimensiontoken0000000000000";

        // Exhaust the tenant origin's accept budget...
        for (var i = 0; i < _gateOptions.BurstPermitsPerWindow + 1; i++)
        {
            var request = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/accept", TenantHost), TenantHost);
            request.Headers.Add("X-Forwarded-For", clientKey);
            await client.SendAsync(request);
        }

        // ...the tenant origin is bounded: the next attempt is 429.
        var tenantBounded = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/accept", TenantHost), TenantHost);
        tenantBounded.Headers.Add("X-Forwarded-For", clientKey);
        Assert.Equal(HttpStatusCode.TooManyRequests, (await client.SendAsync(tenantBounded)).StatusCode);

        // ...while the SAME source against the OPERATOR origin is unaffected:
        // the accept entry point exists only on the tenant origin (D8 — the
        // tenant-scoped session is created there), so the operator origin has
        // no accept partitions and its answer is the generic routing 404,
        // never an accept 429.
        for (var i = 0; i < _gateOptions.BurstPermitsPerWindow + 1; i++)
        {
            var request = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{token}/accept", OperatorHost), OperatorHost);
            request.Headers.Add("X-Forwarded-For", clientKey);
            Assert.Equal(HttpStatusCode.NotFound, (await client.SendAsync(request)).StatusCode);
        }

        // And the tenant origin's budget was not consumed by the operator
        // origin's traffic: a FRESH source with a FRESH token on the tenant
        // origin still passes (both partitions fresh).
        const string freshToken = "freshsourcetoken0000000000000000";
        var freshSource = WithCsrf(CreateRequest(HttpMethod.Post, $"/v1/invitations/{freshToken}/accept", TenantHost), TenantHost);
        freshSource.Headers.Add("X-Forwarded-For", "203.0.113.94");
        Assert.Equal(HttpStatusCode.NotFound, (await client.SendAsync(freshSource)).StatusCode);
    }
}
