// MarketWrapEndpointsTests.cs — the market-wrap absorber edge (TKT-316r)
//
// Stubbed IPubkeyBackend / IMarketWrapBackend (RemoveAll + AddSingleton),
// the same venue the journey/catalog contract tests reuse: in-memory, no
// network. Covers the five pinned cases:
//
//   1. PubkeyEndpoint_ReturnsBytesVerbatim — the DER bytes core serves
//      ride the HTTP response byte-equal; nothing re-serializes them.
//   2. PubkeyEndpoint_RefusesWhenAssertionGateFails — the edge assertion
//      gate refuses (session bound to another tenant) ⇒ 404 Generic404,
//      the backend is never called.
//   3. WrapEndpoint_InvalidNonceLength_RefusesWith400 —
//      `nonce: [0,0]` (not a 12-byte base64 string) ⇒ 400 with the
//      sibling's frozen `validation_failed` envelope verbatim; the body
//      never reaches core (backend.calls == 0).
//   4. WrapEndpoint_ReplayOverwritesByCompositeKey — re-posting the same
//      (tid, wrap_kid) overwrites the in-memory row byte-for-byte
//      ("replaceable on re-paste" pin).
//
//   5. PubkeyEndpoint_UnavailableWhenPubkeyBackendFails — the pubkey
//      backend reports `Unavailable` (Transit/vault unreachable) ⇒ the
//      edge collapses to HTTP 503 with the `upstream_unavailable`
//      envelope verbatim (the file's own public mapping for any
//      non-Unauthenticated gRPC failure / backend exception).
//
// Negative pin (dispatch item vii): no branch on this wire emits 422 or
// 409; asserted at each refusal branch below.

using System;
using System.Collections.Generic;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using System.Text.Json;
using System.Threading;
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

/// <summary>One stored wrap row (the stub's composite-key cell semantics).</summary>
public sealed record StoredWrapRow(string Tid, string WrapKid, byte[] Nonce, byte[] Ct, string Scope);

/// <summary>
/// Stub market-wrap backend: canned bytes + call recording + in-memory
/// composite-key store with replace-on-rewrite semantics. tid is a stub
/// constant (the edge never sees a tid — core resolves it from the row).
/// </summary>
public sealed class StubMarketWrapBackend : IPubkeyBackend, IMarketWrapBackend
{
    public const string StubTid = "11111111-1111-4111-8111-111111111111";

    /// <summary>96 constant bytes — the pubkey payload for the verbatim test.</summary>
    public byte[] PubkeyBytes { get; set; } = Enumerable.Repeat((byte)0xAB, 96).ToArray();

    /// <summary>Failure injection for the pubkey call.</summary>
    public Exception? PubkeyFailure { get; set; }

    /// <summary>Failure injection for the store call.</summary>
    public Exception? StoreFailure { get; set; }

    public List<(string Slug, ForwardContext? Ctx)> PubkeyCalls { get; } = new();
    public List<(string Slug, string WrapKid, byte[] Nonce, byte[] Ct, ForwardContext? Ctx)> StoreCalls { get; } = new();

    /// <summary>The in-memory cells, keyed by (tid, wrap_kid) — the composite PRIMARY KEY backstop.</summary>
    public Dictionary<(string Tid, string WrapKid), StoredWrapRow> Rows { get; } = new();

    public void Reset()
    {
        PubkeyBytes = Enumerable.Repeat((byte)0xAB, 96).ToArray();
        PubkeyFailure = null;
        StoreFailure = null;
        PubkeyCalls.Clear();
        StoreCalls.Clear();
        Rows.Clear();
    }

    public Task<byte[]> ExportMarketPubkey(
        CancellationToken cancellationToken,
        string slug,
        ForwardContext? ctx = null)
    {
        PubkeyCalls.Add((slug, ctx));
        if (PubkeyFailure is not null)
        {
            throw PubkeyFailure;
        }
        return Task.FromResult(PubkeyBytes);
    }

    public Task<MarketWrapStoreResult> StoreMarketWrap(
        CancellationToken cancellationToken,
        string slug,
        string wrapKid,
        byte[] nonce,
        byte[] ct,
        ForwardContext? ctx = null)
    {
        StoreCalls.Add((slug, wrapKid, nonce, ct, ctx));
        if (StoreFailure is not null)
        {
            throw StoreFailure;
        }
        // Composite-key replace: same (tid, wrap_kid) overwrites byte-for-byte.
        Rows[(StubTid, wrapKid)] = new StoredWrapRow(StubTid, wrapKid, nonce, ct, "tenant_market");
        return Task.FromResult(new MarketWrapStoreResult(true, wrapKid));
    }
}

/// <summary>
/// Market-wrap absorber contract tests (TKT-316r). Filter: `MarketWrap`.
/// </summary>
public sealed class MarketWrapEndpointsTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly StubMarketWrapBackend _stub = new();

    private const string TenantHost = "tenant.csprng.io";
    private const string TenantIdValue = "11111111-1111-1111-1111-111111111111";
    private const string TenantInviteeEmail = "founder@acme.example";
    private const string WrapKid = $"tenant/{StubMarketWrapBackend.StubTid}/kek/market/v1";

    public MarketWrapEndpointsTests(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://admin.csprng.io");
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://tenant.csprng.io");
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ALLOWLIST", "op@example.com");
        Environment.SetEnvironmentVariable("CSPRNG_TENANT_ADMIN_ASSERTION_SECRET", "test-assertion-secret-insecure");
        Environment.SetEnvironmentVariable("CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER", "csprng-ops");

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<IPubkeyBackend>();
                services.RemoveAll<IMarketWrapBackend>();
                services.AddSingleton<IPubkeyBackend>(_stub);
                services.AddSingleton<IMarketWrapBackend>(_stub);
            });
        });
    }

    // ---------- helpers (journey-contract venue) ----------

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private static HttpRequestMessage PubkeyRequest(string slug, string host = TenantHost)
    {
        var request = new HttpRequestMessage(HttpMethod.Get, $"/v1/tenants/{slug}/stripe/market-wrap-pubkey");
        request.Headers.Host = host;
        return request;
    }

    private static HttpRequestMessage WrapRequest(string slug, string host = TenantHost)
    {
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/tenants/{slug}/stripe/market-wrap");
        request.Headers.Host = host;
        return request;
    }

    private AdminSessionEntry TenantSession(string slug)
    {
        using var scope = _factory.Services.CreateScope();
        var sessions = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        return sessions.Create(AdminSurfaceOrigin.Tenant, "tenant:" + TenantIdValue + ":" + TenantInviteeEmail,
            TenantIdValue, slug, "b2.org_admin", TenantInviteeEmail);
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
        request.Headers.Add("X-CSRF-Token", session.CsrfToken);
        return request;
    }

    private static object ValidWrapBody() => new
    {
        ct = Convert.ToBase64String(Enumerable.Repeat((byte)0xCD, 48).ToArray()),
        nonce = Convert.ToBase64String(new byte[12]),
        wrap_kid = WrapKid,
    };

    // ---------- (1) pubkey returns bytes verbatim --------------------------

    [Fact]
    public async Task PubkeyEndpoint_ReturnsBytesVerbatim()
    {
        _stub.Reset();
        var expected = _stub.PubkeyBytes;
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(PubkeyRequest("acme"), session, TenantHost);

        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.Conflict, response.StatusCode);
        Assert.Equal("application/octet-stream", response.Content.Headers.ContentType?.MediaType);
        var bytes = await response.Content.ReadAsByteArrayAsync();
        Assert.Equal(expected, bytes); // byte-equal, never re-serialized
        Assert.Single(_stub.PubkeyCalls);
        Console.WriteLine($"Passed {nameof(PubkeyEndpoint_ReturnsBytesVerbatim)}");
    }

    // ---------- (2) assertion gate refuses ⇒ 404, backend never called -----

    [Fact]
    public async Task PubkeyEndpoint_RefusesWhenAssertionGateFails()
    {
        _stub.Reset();
        // Session bound to "acme"; path names "other" — the edge gate refuses.
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(PubkeyRequest("other"), session, TenantHost);

        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.Conflict, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        Assert.Equal(CsPrng.Ops.TenantJourney.TenantJourneyService.Generic404Body, text);
        Assert.Empty(_stub.PubkeyCalls);
        Console.WriteLine($"Passed {nameof(PubkeyEndpoint_RefusesWhenAssertionGateFails)}");
    }

    // ---------- (3) invalid nonce ⇒ 400 validation_failed ------------------

    [Fact]
    public async Task WrapEndpoint_InvalidNonceLength_RefusesWith400()
    {
        _stub.Reset();
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(WrapRequest("acme"), session, TenantHost);
        // nonce as a JSON number array ([0,0]) — not a 12-byte base64 string.
        request.Content = JsonContent.Create(new
        {
            ct = Convert.ToBase64String(Enumerable.Repeat((byte)0xCD, 48).ToArray()),
            nonce = new[] { 0, 0 },
            wrap_kid = WrapKid,
        });

        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.Conflict, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        using var body = JsonDocument.Parse(text);
        Assert.Equal("validation_failed", body.RootElement.GetProperty("code").GetString());
        Assert.Equal("validation failed", body.RootElement.GetProperty("message").GetString());
        Assert.True(body.RootElement.GetProperty("request_id").GetString() is { Length: > 0 });
        Assert.Empty(_stub.StoreCalls);
        Console.WriteLine($"Passed {nameof(WrapEndpoint_InvalidNonceLength_RefusesWith400)}");
    }

    // ---------- (4) re-paste overwrites by composite key -------------------

    [Fact]
    public async Task WrapEndpoint_ReplayOverwritesByCompositeKey()
    {
        _stub.Reset();
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();

        var nonce1 = new byte[12];
        var nonce2 = Enumerable.Repeat((byte)0xFF, 12).ToArray();
        var ct1 = Enumerable.Repeat((byte)0x0A, 32).ToArray();
        var ct2 = Enumerable.Repeat((byte)0x0B, 32).ToArray();

        // First paste.
        var first = WithTenantSession(WrapRequest("acme"), session, TenantHost);
        first.Content = JsonContent.Create(new
        {
            ct = Convert.ToBase64String(ct1),
            nonce = Convert.ToBase64String(nonce1),
            wrap_kid = WrapKid,
        });
        var firstResponse = await client.SendAsync(first);
        Assert.Equal(HttpStatusCode.OK, firstResponse.StatusCode);
        using (var firstBody = JsonDocument.Parse(await firstResponse.Content.ReadAsStringAsync()))
        {
            Assert.True(firstBody.RootElement.GetProperty("wrapped").GetBoolean());
            Assert.Equal(WrapKid, firstBody.RootElement.GetProperty("wrap_kid").GetString());
            // Verbatim shape: exactly two root keys (wrapped, wrap_kid).
            Assert.Equal(2, firstBody.RootElement.EnumerateObject().Count());
        }

        // Re-paste under the same wrap_kid (same intent) with fresh bytes.
        var second = WithTenantSession(WrapRequest("acme"), session, TenantHost);
        second.Content = JsonContent.Create(new
        {
            ct = Convert.ToBase64String(ct2),
            nonce = Convert.ToBase64String(nonce2),
            wrap_kid = WrapKid,
        });
        var secondResponse = await client.SendAsync(second);
        Assert.Equal(HttpStatusCode.OK, secondResponse.StatusCode);
        using (var secondBody = JsonDocument.Parse(await secondResponse.Content.ReadAsStringAsync()))
        {
            Assert.True(secondBody.RootElement.GetProperty("wrapped").GetBoolean());
            Assert.Equal(WrapKid, secondBody.RootElement.GetProperty("wrap_kid").GetString());
            // Verbatim shape: exactly two root keys (wrapped, wrap_kid).
            Assert.Equal(2, secondBody.RootElement.EnumerateObject().Count());
        }

        Assert.Equal(2, _stub.StoreCalls.Count);
        Assert.Single(_stub.Rows); // composite key dedups
        var row = _stub.Rows[(StubMarketWrapBackend.StubTid, WrapKid)];
        Assert.Equal(nonce2, row.Nonce);
        Assert.Equal(ct2, row.Ct);
        Assert.NotEqual(ct1, row.Ct);
        Assert.Equal("tenant_market", row.Scope);
        Console.WriteLine($"Passed {nameof(WrapEndpoint_ReplayOverwritesByCompositeKey)}");
    }

    // ---------- (5) pubkey backend Unavailable ⇒ 503 upstream_unavailable --

    [Fact]
    public async Task PubkeyEndpoint_UnavailableWhenPubkeyBackendFails()
    {
        _stub.Reset();
        // Transit/vault unreachable: the backend reports gRPC Unavailable.
        // The landed seam signals failure by throwing (never an in-band
        // class); the edge collapses any non-Unauthenticated gRPC failure
        // to HTTP 503 with the `upstream_unavailable` envelope verbatim.
        _stub.PubkeyFailure = new RpcException(new Status(StatusCode.Unavailable, "vault closed"));
        var session = TenantSession("acme");
        using var client = CreateEdgeClient();
        var request = WithTenantSession(PubkeyRequest("acme"), session, TenantHost);

        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        Assert.NotEqual(HttpStatusCode.Conflict, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        using var body = JsonDocument.Parse(text);
        Assert.Equal("upstream_unavailable", body.RootElement.GetProperty("code").GetString());
        Assert.Equal("upstream unavailable", body.RootElement.GetProperty("message").GetString());
        Assert.True(body.RootElement.GetProperty("request_id").GetString() is { Length: > 0 });
        Assert.Single(_stub.PubkeyCalls); // the backend WAS called; the vault was closed
        Console.WriteLine($"Passed {nameof(PubkeyEndpoint_UnavailableWhenPubkeyBackendFails)}");
    }
}
