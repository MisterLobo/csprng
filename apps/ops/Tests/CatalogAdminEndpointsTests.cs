// CatalogAdminEndpointsTests.cs — the market-catalog Save edge (TKT-316q)
//
// Stubbed ICatalogAdminBackend (RemoveAll + AddSingleton), the same venue
// the journey contract tests reuse: in-memory, no network. Covers the
// pinned boundary validation (fail-closed 400), the status mapping table
// (200/409/422/404/503), the binary-metadata idempotency-key discipline,
// and the pinned 200 wire shape.

using System;
using System.Collections.Generic;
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

/// <summary>Stub catalog-admin backend: canned verdicts + call recording + failure injection.</summary>
public sealed class StubCatalogAdminBackend : ICatalogAdminBackend
{
    public List<(string Slug, string SnapshotID, IReadOnlyList<OverrideItem> Items, string? IdempotencyKey, ForwardContext? Ctx)> Calls { get; } = new();

    /// <summary>Canned verdict; defaults to accepted with the pinned policy literal.</summary>
    public SaveOverridesResult Verdict { get; set; } = new(true, string.Empty, null, "auction_shape_v1");

    /// <summary>Failure injection: when non-null, SaveOverrides throws this instead of returning the canned verdict.</summary>
    public Exception? Failure { get; set; }

    /// <summary>
    /// Replay mode: when true, any snapshot_id this stub has already accepted
    /// in-session refuses with `snapshot_mismatch` (mirrors core's
    /// UNIQUE(snapshot_uuid)). TKT-316q AC6c / AC5 bar A.
    /// </summary>
    public bool ReplayMismatchOnSeen { get; set; }

    private readonly System.Collections.Generic.HashSet<string> _seenSnapshots = new(StringComparer.Ordinal);

    public void ForgetSeenSnapshots() => _seenSnapshots.Clear();

    public Task<SaveOverridesResult> SaveOverrides(
        CancellationToken cancellationToken,
        string slug,
        string snapshotID,
        IReadOnlyList<OverrideItem> items,
        string? idempotencyKey,
        ForwardContext? ctx = null)
    {
        Calls.Add((slug, snapshotID, items, idempotencyKey, ctx));
        if (Failure is not null)
        {
            throw Failure;
        }
        if (ReplayMismatchOnSeen && !_seenSnapshots.Add(snapshotID))
        {
            return Task.FromResult(new SaveOverridesResult(false, "snapshot_mismatch", null, "auction_shape_v1"));
        }
        return Task.FromResult(Verdict);
    }
}

/// <summary>
/// Market-catalog Save contract tests (TKT-316q). Filter: `CatalogAdmin`.
/// </summary>
public sealed class CatalogAdminEndpointsTests : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly StubCatalogAdminBackend _stub = new();

    private const string TenantHost = "tenant.csprng.io";
    private const string TenantIdValue = "11111111-1111-1111-1111-111111111111";
    private const string TenantInviteeEmail = "founder@acme.example";
    private const string SnapshotId = "123e4567-e89b-42d3-a456-426655440000"; // v4
    private const string NonV4SnapshotId = "123e4567-e89b-12d3-a456-426655440000"; // v1

    public CatalogAdminEndpointsTests(WebApplicationFactory<Program> factory)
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
                services.RemoveAll<ICatalogAdminBackend>();
                services.AddSingleton<ICatalogAdminBackend>(_stub);
            });
        });
    }

    // ---------- helpers (journey-contract venue) ----------

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private static HttpRequestMessage SaveRequest(string slug, string host = TenantHost)
    {
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/tenants/{slug}/market-catalog/save");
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

    private static JsonContent Json(object payload) => JsonContent.Create(payload);

    private static object ValidBody(string snapshotId = SnapshotId) => new
    {
        snapshot_id = snapshotId,
        items = new[]
        {
            new { rung_key = "consumer-basic", interval = "month", unit_amount_minor = 500, currency = "USD" },
        },
    };

    private static async Task<(HttpStatusCode Status, JsonDocument Body)> ReadJson(HttpResponseMessage response)
    {
        var text = await response.Content.ReadAsStringAsync();
        return (response.StatusCode, JsonDocument.Parse(text));
    }

    private AdminSessionEntry FreshSession() => TenantSession("acme");

    private void ResetStub()
    {
        _stub.Calls.Clear();
        _stub.Failure = null;
        _stub.ReplayMismatchOnSeen = false;
        _stub.Verdict = new SaveOverridesResult(true, string.Empty, null, "auction_shape_v1");
        _stub.ForgetSeenSnapshots();
    }

    // ---------- (a) happy path -------------------------------------------

    [Fact]
    public async Task Happy_Accepted200_EchoesSnapshotId()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-happy-1");
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.True(body.RootElement.GetProperty("accepted").GetBoolean());
        Assert.Equal(SnapshotId, body.RootElement.GetProperty("snapshot_id").GetString());
        Assert.Equal(string.Empty, body.RootElement.GetProperty("refusal_class").GetString());
        Assert.Equal(string.Empty, body.RootElement.GetProperty("failed_rung").GetString());
        Assert.Equal("auction_shape_v1", body.RootElement.GetProperty("policy_version").GetString());
        // Pinned in-band body: exactly the five SaveOverridesResponse keys.
        Assert.Equal(5, body.RootElement.EnumerateObject().Count());
        var call = Assert.Single(_stub.Calls);
        Assert.Equal("acme", call.Slug);
        Assert.Equal(SnapshotId, call.SnapshotID);
        Assert.Equal("idem-happy-1", call.IdempotencyKey);
        // Pin A: the edge mints the session-bound tenant assertion for the forward.
        Assert.False(string.IsNullOrEmpty(call.Ctx?.TenantAssertion));
        Console.WriteLine($"Passed {nameof(Happy_Accepted200_EchoesSnapshotId)}");
    }

    // ---------- (b/c) floor_escalation / shape_check → 422 ----------------

    [Theory]
    [InlineData("floor_escalation", "FailFloor")]
    [InlineData("shape_check", "FailShape")]
    public async Task FloorEscalationAndShapeCheck_MapTo422(string refusalClass, string label)
    {
        ResetStub();
        _stub.Verdict = new SaveOverridesResult(false, refusalClass, "consumer-basic", "auction_shape_v1");
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal(refusalClass, body.RootElement.GetProperty("code").GetString());
        Assert.Equal("validation failed", body.RootElement.GetProperty("message").GetString());
        Assert.True(body.RootElement.GetProperty("request_id").GetString() is { Length: > 0 });
        Assert.False(body.RootElement.GetProperty("accepted").GetBoolean());
        Assert.Equal(refusalClass, body.RootElement.GetProperty("refusal_class").GetString());
        Assert.Equal("consumer-basic", body.RootElement.GetProperty("failed_rung").GetString());
        Assert.Equal("auction_shape_v1", body.RootElement.GetProperty("policy_version").GetString());
        Assert.Equal(SnapshotId, body.RootElement.GetProperty("snapshot_id").GetString());
        Console.WriteLine($"Passed {nameof(FloorEscalationAndShapeCheck_MapTo422)} [{label}]");
    }

    // ---------- (d) snapshot_mismatch → 409 --------------------------------

    [Fact]
    public async Task SnapshotMismatch_MapsTo409()
    {
        ResetStub();
        _stub.Verdict = new SaveOverridesResult(false, "snapshot_mismatch", null, "auction_shape_v1");
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.Conflict, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("snapshot_mismatch", body.RootElement.GetProperty("code").GetString());
        Console.WriteLine($"Passed {nameof(SnapshotMismatch_MapsTo409)}");
    }

    // ---------- (e) empty items → 400 --------------------------------------

    [Fact]
    public async Task EmptyItems_FailClosed400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new { snapshot_id = SnapshotId, items = Array.Empty<object>() });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", body.RootElement.GetProperty("code").GetString());
        Assert.Equal("validation failed", body.RootElement.GetProperty("message").GetString());
        Assert.True(body.RootElement.GetProperty("request_id").GetString() is { Length: > 0 });
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(EmptyItems_FailClosed400)}");
    }

    // ---------- (f) missing unit_amount_minor → 400 -------------------------

    [Fact]
    public async Task MissingUnitAmount_FailClosed400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[] { new { rung_key = "consumer-basic", interval = "month", currency = "USD" } },
        });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", body.RootElement.GetProperty("code").GetString());
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(MissingUnitAmount_FailClosed400)}");
    }

    // ---------- (g) non-USD currency (lowercase) → 400 ----------------------

    [Fact]
    public async Task NonUSD_FailClosed400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[] { new { rung_key = "consumer-basic", interval = "month", unit_amount_minor = 500, currency = "usd" } },
        });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", body.RootElement.GetProperty("code").GetString());
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(NonUSD_FailClosed400)}");
    }

    // ---------- (h) unknown refusal class → 503 ------------------------------

    [Fact]
    public async Task UnknownRefusal_Collapses503()
    {
        ResetStub();
        _stub.Verdict = new SaveOverridesResult(false, "mystery_class", null, "auction_shape_v1");
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("upstream_unavailable", body.RootElement.GetProperty("code").GetString());
        Console.WriteLine($"Passed {nameof(UnknownRefusal_Collapses503)}");
    }

    // ---------- (i) idempotency-key bytes ride verbatim as -bin metadata -----

    [Fact]
    public void IdempotencyKey_BytesVerbatim_InOutboundMetadata()
    {
        var raw = "idem-\x7F\x80-bin-safe-bytes-\u00E9"; // non-ASCII + DEL — never parsed, never normalized
        var metadata = CatalogAdminGrpcBackend.BuildOutboundMetadata(
            requestId: "req-i-1",
            tenantAssertion: "assertion-token",
            idempotencyKey: raw);

        var bin = Assert.Single(metadata, m => m.Key == "idempotency-key-bin");
        Assert.Equal(System.Text.Encoding.UTF8.GetBytes(raw), bin.ValueBytes);
        // The assertion rides exactly under the pinned metadata key.
        Assert.Single(metadata, m => m.Key == TenantSessionMint.MetadataKey && m.Value == "assertion-token");
        Console.WriteLine($"Passed {nameof(IdempotencyKey_BytesVerbatim_InOutboundMetadata)}");
    }

    // ---------- (j) non-v4 snapshot_id → 400 ---------------------------------

    [Fact]
    public async Task NonV4Snapshot_Rejected400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody(NonV4SnapshotId));
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", body.RootElement.GetProperty("code").GetString());
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(NonV4Snapshot_Rejected400)}");
    }

    // ---------- (k) multi-rung batch round-trips, pinned wire shape ----------

    [Fact]
    public async Task MultiRungBatch_200_PinnedWireShape()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[]
            {
                new { rung_key = "consumer-basic", interval = "month", unit_amount_minor = 500, currency = "USD" },
                new { rung_key = "consumer-pro", interval = "month", unit_amount_minor = 1500, currency = "USD" },
                new { rung_key = "org-starter", interval = "year", unit_amount_minor = 49000, currency = "USD" },
                new { rung_key = "org-scale", interval = "year", unit_amount_minor = 199000, currency = "USD" },
            },
        });
        request.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-batch-1");
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        using var body = JsonDocument.Parse(text);
        Assert.True(body.RootElement.GetProperty("accepted").GetBoolean());
        Assert.Equal(SnapshotId, body.RootElement.GetProperty("snapshot_id").GetString());
        Assert.Equal(5, body.RootElement.EnumerateObject().Count());

        var call = Assert.Single(_stub.Calls);
        Assert.Equal(4, call.Items.Count);
        Assert.Equal(new long[] { 500, 1500, 49000, 199000 }, call.Items.Select(i => i.UnitAmountMinor).ToArray());
        Assert.All(call.Items, i => Assert.Equal("USD", i.Currency));
        Console.WriteLine($"Passed {nameof(MultiRungBatch_200_PinnedWireShape)}");
    }

    // ---------- (l) replay: same snapshot_id twice -> snapshot_mismatch -> 409 ----------
    // TKT-316q AC6c explicit bar / AC5 bar A: in-memory stub replay ⇒ the edge
    // forwards the class and returns 409.

    [Fact]
    public async Task Replay_SameSnapshotIdTwice_SecondCallYields409()
    {
        ResetStub();
        _stub.ReplayMismatchOnSeen = true;
        var session = FreshSession();
        using var client = CreateEdgeClient();

        var first = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        first.Content = Json(ValidBody());
        first.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-replay-1");
        var firstResponse = await client.SendAsync(first);
        Assert.Equal(HttpStatusCode.OK, firstResponse.StatusCode);

        var second = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        second.Content = Json(ValidBody());
        second.Headers.TryAddWithoutValidation("Idempotency-Key", "idem-replay-1");
        var secondResponse = await client.SendAsync(second);

        Assert.Equal(HttpStatusCode.Conflict, secondResponse.StatusCode);
        var (_, body) = await ReadJson(secondResponse);
        Assert.Equal("snapshot_mismatch", body.RootElement.GetProperty("code").GetString());
        Assert.Equal("snapshot mismatch", body.RootElement.GetProperty("message").GetString());
        // Bare body: code+message+request_id only — never the verdict payload.
        Assert.Equal(3, body.RootElement.EnumerateObject().Count());
        Assert.Equal(2, _stub.Calls.Count);
        Assert.Equal(_stub.Calls[0].SnapshotID, _stub.Calls[1].SnapshotID);
        Console.WriteLine($"Passed {nameof(Replay_SameSnapshotIdTwice_SecondCallYields409)}");
    }

    // ---------- (m) in-band subject_rejected -> 404 generic denial ----------

    [Fact]
    public async Task SubjectRejected_InBand_YieldsGeneric404()
    {
        ResetStub();
        _stub.Verdict = new SaveOverridesResult(false, "subject_rejected", null, "auction_shape_v1");
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        // The ONE generic denial, byte-identical — never the class, never an identifier.
        Assert.Equal(CsPrng.Ops.TenantJourney.TenantJourneyService.Generic404Body, text);
        Assert.DoesNotContain("subject_rejected", text, StringComparison.Ordinal);
        Console.WriteLine($"Passed {nameof(SubjectRejected_InBand_YieldsGeneric404)}");
    }

    [Fact]
    public async Task SubjectRejected_GrpcUnauthenticated_YieldsGeneric404()
    {
        ResetStub();
        _stub.Failure = new RpcException(new Status(StatusCode.Unauthenticated, "sensitive-detail-never-echoed"));
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var text = await response.Content.ReadAsStringAsync();
        Assert.Equal(CsPrng.Ops.TenantJourney.TenantJourneyService.Generic404Body, text);
        Assert.DoesNotContain("sensitive-detail-never-echoed", text, StringComparison.Ordinal);
        Console.WriteLine($"Passed {nameof(SubjectRejected_GrpcUnauthenticated_YieldsGeneric404)}");
    }

    // ---------- (n) insert_failed classes -> 503 ----------

    [Theory]
    [InlineData("override_insert_failed")]
    [InlineData("outbox_insert_failed")]
    [InlineData("totally_unknown_class")]
    public async Task InsertFailedAndUnknownClasses_MapTo503(string refusalClass)
    {
        ResetStub();
        _stub.Verdict = new SaveOverridesResult(false, refusalClass, null, "auction_shape_v1");
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("upstream_unavailable", body.RootElement.GetProperty("code").GetString());
        // The refusal class is never echoed in a 503 — transport-generic envelope.
        Assert.Equal("upstream unavailable", body.RootElement.GetProperty("message").GetString());
        Console.WriteLine($"Passed {nameof(InsertFailedAndUnknownClasses_MapTo503)} [{refusalClass}]");
    }

    [Fact]
    public async Task GrpcTransportFailure_CollapsesTo503()
    {
        ResetStub();
        _stub.Failure = new RpcException(new Status(StatusCode.Unavailable, "core unreachable"));
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("upstream_unavailable", body.RootElement.GetProperty("code").GetString());
        Console.WriteLine($"Passed {nameof(GrpcTransportFailure_CollapsesTo503)}");
    }

    [Fact]
    public async Task GrpcInvalidArgument_CollapsesTo503()
    {
        // The pinned mapping admits only 400/404/409/422/503; anything not
        // named — InvalidArgument included — collapses to 503.
        ResetStub();
        _stub.Failure = new RpcException(new Status(StatusCode.InvalidArgument, "bad frame"));
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("upstream_unavailable", body.RootElement.GetProperty("code").GetString());
        Console.WriteLine($"Passed {nameof(GrpcInvalidArgument_CollapsesTo503)}");
    }

    [Fact]
    public async Task BackendThrowsNonRpcException_CollapsesTo503()
    {
        ResetStub();
        _stub.Failure = new InvalidOperationException("boom");
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.ServiceUnavailable, response.StatusCode);
        Console.WriteLine($"Passed {nameof(BackendThrowsNonRpcException_CollapsesTo503)}");
    }

    // ---------- (o) 422 with no failing rung carries failed_rung:"" ----------

    [Fact]
    public async Task ShapeCheckWithoutRung_422CarriesEmptyFailedRung()
    {
        ResetStub();
        _stub.Verdict = new SaveOverridesResult(false, "shape_check", null, "auction_shape_v1");
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.UnprocessableEntity, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.True(body.RootElement.TryGetProperty("failed_rung", out var failedRung));
        Assert.Equal(string.Empty, failedRung.GetString());
        Console.WriteLine($"Passed {nameof(ShapeCheckWithoutRung_422CarriesEmptyFailedRung)}");
    }

    // ---------- (p) pinned amount bounds ----------

    [Fact]
    public async Task UnitAmountOverflow_FailClosed400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[] { new { rung_key = "consumer-basic", interval = "month", unit_amount_minor = 2147483648L, currency = "USD" } },
        });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(UnitAmountOverflow_FailClosed400)}");
    }

    [Fact]
    public async Task UnitAmountNegative_FailClosed400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[] { new { rung_key = "consumer-basic", interval = "month", unit_amount_minor = -1, currency = "USD" } },
        });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(UnitAmountNegative_FailClosed400)}");
    }

    [Theory]
    [InlineData(0L)]
    [InlineData(2147483647L)]
    public async Task UnitAmountAtBoundaries_Accepted200(long value)
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[] { new { rung_key = "consumer-basic", interval = "month", unit_amount_minor = value, currency = "USD" } },
        });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var call = Assert.Single(_stub.Calls);
        Assert.Equal(value, call.Items[0].UnitAmountMinor);
        Console.WriteLine($"Passed {nameof(UnitAmountAtBoundaries_Accepted200)} [{value}]");
    }

    // ---------- (q) interval / slug / extra keys ----------

    [Fact]
    public async Task IntervalNotInSet_FailClosed400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[] { new { rung_key = "consumer-basic", interval = "week", unit_amount_minor = 500, currency = "USD" } },
        });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(IntervalNotInSet_FailClosed400)}");
    }

    [Fact]
    public async Task UnknownTopLevelKey_FailClosed400()
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest("acme"), session, TenantHost);
        request.Content = Json(new
        {
            snapshot_id = SnapshotId,
            items = new[] { new { rung_key = "consumer-basic", interval = "month", unit_amount_minor = 500, currency = "USD" } },
            note = "extra",
        });
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(UnknownTopLevelKey_FailClosed400)}");
    }

    [Theory]
    [InlineData("Upper_Case")]
    [InlineData("-acme")]
    [InlineData("acme-")]
    [InlineData("platform")]
    [InlineData("a_b")]
    public async Task SlugOutsideGrammar_FailClosed400(string slug)
    {
        ResetStub();
        var session = FreshSession();
        using var client = CreateEdgeClient();
        var request = WithTenantSession(SaveRequest(slug), session, TenantHost);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        var (_, body) = await ReadJson(response);
        Assert.Equal("validation_failed", body.RootElement.GetProperty("code").GetString());
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(SlugOutsideGrammar_FailClosed400)} [{slug}]");
    }

    // ---------- (r) anonymous: default-deny 401 ----------

    [Fact]
    public async Task Anonymous_NoSession_Returns401()
    {
        ResetStub();
        using var client = CreateEdgeClient();
        var request = SaveRequest("acme");
        // Pre-auth double-submit CSRF pair (header must equal cookie, non-empty)
        // so the request reaches the auth middleware — which is what 401s an
        // anonymous caller. A state-changing POST with no CSRF pair fails at
        // the CSRF gate (400) before auth, never proving the 401 default-deny.
        const string csrf = "anon-double-submit";
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrf}");
        request.Headers.Add("X-CSRF-Token", csrf);
        request.Content = Json(ValidBody());
        var response = await client.SendAsync(request);

        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Assert.Empty(_stub.Calls);
        Console.WriteLine($"Passed {nameof(Anonymous_NoSession_Returns401)}");
    }

    // ---------- (s) BuildSaveRequest carries the C-2a bytes idempotency_key ----------

    [Fact]
    public void BuildSaveRequest_CarriesRawIdempotencyKeyBytes()
    {
        var raw = "idem-\u007F\u0080-proto-safe-\u00E9"; // raw bytes, verbatim — never parsed, never logged
        var items = new List<OverrideItem>
        {
            new("consumer-basic", "month", 500, "USD"),
            new("org-scale", "year", 199000, "USD"),
        };
        var request = CatalogAdminGrpcBackend.BuildSaveRequest("acme", SnapshotId, items, raw);

        Assert.Equal("acme", request.TenantSlug);
        Assert.Equal(SnapshotId, request.SnapshotId);
        Assert.Equal(2, request.Items.Count);
        Assert.Equal("consumer-basic", request.Items[0].RungKey);
        Assert.Equal(System.Text.Encoding.UTF8.GetBytes(raw), request.IdempotencyKey.ToByteArray());
        Console.WriteLine($"Passed {nameof(BuildSaveRequest_CarriesRawIdempotencyKeyBytes)}");
    }

    [Fact]
    public void BuildSaveRequest_NoKey_FieldUnset()
    {
        var items = new List<OverrideItem> { new("consumer-basic", "month", 500, "USD") };
        var request = CatalogAdminGrpcBackend.BuildSaveRequest("acme", SnapshotId, items, null);

        Assert.True(request.IdempotencyKey.IsEmpty);
        Console.WriteLine($"Passed {nameof(BuildSaveRequest_NoKey_FieldUnset)}");
    }
}
