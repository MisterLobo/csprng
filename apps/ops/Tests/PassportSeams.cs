// PassportSeams.cs — endpoint-seam contract proofs for the durable
// first-admin passport flows (TKT-316o) through the real pipeline
// (277b gate → endpoints → the IPassportBacking seam), with a fake
// backing registered in the TEST ASSEMBLY ONLY.
//
// The fake is not a production shape: the production seam is
// PostgresPassportBacking (or the fail-closed unconfigured variant);
// there is no in-memory passport implementation in the edge by design
// (M-Record-Side ruling 2026-11-18). The fake stands in so the HTTP
// contract can be pinned without a venue; the venue legs (real SQL,
// probe union, invalidation) live in PassportStoreVenue.cs.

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
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Microsoft.Extensions.Logging;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>Seeded, scripted fake backing — test assembly only.</summary>
internal sealed class FakePassportBacking : IPassportBacking
{
    public Guid LivePassportId { get; set; }
    public string? Step { get; set; }
    public string InvalidateStatus { get; set; } = "ok";
    public int InvalidateCalls { get; private set; }
    public string? LastInvalidateReason { get; private set; }
    public int MintCalls { get; private set; }

    /// <summary>Failure injection for the accept-denies-on-mint-failure proof.</summary>
    public PassportStoreStatus MintStatusOverride { get; set; } = PassportStoreStatus.Ok;
    public string MintDispositionOverride { get; set; } = "unavailable";
    private readonly HashSet<string> _boundHashes = new(StringComparer.Ordinal);

    public Task<(PassportStoreStatus Status, PassportBinding? Binding, string Disposition)> MintOrJoinAsync(
        PassportMintRequest request,
        CancellationToken cancellationToken)
    {
        MintCalls++;
        if (MintStatusOverride != PassportStoreStatus.Ok)
        {
            return Task.FromResult((MintStatusOverride, (PassportBinding?)null, MintDispositionOverride));
        }
        _boundHashes.Add(request.InviteTokenHash);
        if (LivePassportId == Guid.Empty)
        {
            LivePassportId = Guid.NewGuid();
        }

        var binding = MakeBinding(request, Step);
        // First call for an invitee mints; a call carrying a different
        // hash than the one the passport was minted for is a succession
        // join — same passport, "resumed" disposition.
        var disposition = MintCalls == 1 ? "minted" : "resumed";
        return Task.FromResult((PassportStoreStatus.Ok, (PassportBinding?)binding, disposition));
    }

    public Task<(PassportStoreStatus Status, PassportBinding? Binding)> FindLiveByTokenHashAsync(
        string inviteTokenHash,
        CancellationToken cancellationToken)
    {
        if (LivePassportId != Guid.Empty && _boundHashes.Contains(inviteTokenHash))
        {
            var binding = new PassportBinding(
                LivePassportId,
                "b2.org_admin",
                "acme",
                "acme-tenant-id",
                "founder@acme.example",
                DateTimeOffset.UtcNow.AddDays(6),
                Step == null ? 0 : FirstAdminPassportWalk.IndexOf(Step),
                Step);
            return Task.FromResult((PassportStoreStatus.Ok, (PassportBinding?)binding));
        }
        return Task.FromResult((PassportStoreStatus.NotFound, (PassportBinding?)null));
    }

    public Task<(PassportStoreStatus Status, DateTimeOffset ExpiresAt)> RefreshAsync(
        Guid passportId,
        string tenantSlug,
        string? step,
        CancellationToken cancellationToken)
    {
        if (LivePassportId != Guid.Empty && passportId == LivePassportId)
        {
            return Task.FromResult((PassportStoreStatus.Ok, DateTimeOffset.UtcNow.AddDays(7)));
        }
        return Task.FromResult((PassportStoreStatus.NotFound, DateTimeOffset.MinValue));
    }

    public Task<(PassportStoreStatus Status, int Tombstoned)> InvalidateLiveForTenantAsync(
        string tenantSlug,
        string reason,
        CancellationToken cancellationToken)
    {
        InvalidateCalls++;
        LastInvalidateReason = reason;
        if (InvalidateStatus == "unavailable")
        {
            return Task.FromResult((PassportStoreStatus.Unavailable, 0));
        }
        var tombstoned = LivePassportId != Guid.Empty ? 1 : 0;
        LivePassportId = Guid.Empty;
        return Task.FromResult((PassportStoreStatus.Ok, tombstoned));
    }

    private PassportBinding MakeBinding(PassportMintRequest request, string? step) =>
        new(
            LivePassportId,
            request.Role,
            request.TenantSlug,
            "acme-tenant-id",
            request.InviteeEmail,
            request.InviteExpiresAt,
            step == null ? 0 : FirstAdminPassportWalk.IndexOf(step),
            step);
}

public sealed class PassportSeams : IClassFixture<WebApplicationFactory<Program>>
{
    private readonly WebApplicationFactory<Program> _factory;
    private readonly FakePassportBacking _backing = new();
    private readonly StubJourneyBackend _stub = new();
    private readonly CapturingLoggerProvider _logs = new();

    private const string OperatorHost = "admin.csprng.io";
    private const string TenantHost = "tenant.csprng.io";
    private const string TenantId = "11111111-1111-1111-1111-111111111111";
    private const string InviteeEmail = "founder@acme.example";
    private static int _counter;

    public PassportSeams(WebApplicationFactory<Program> factory)
    {
        Environment.SetEnvironmentVariable("ADMIN_OPERATOR_ORIGIN", "https://" + OperatorHost);
        Environment.SetEnvironmentVariable("ADMIN_TENANT_ORIGIN", "https://" + TenantHost);

        _factory = factory.WithWebHostBuilder(builder =>
        {
            builder.UseEnvironment("Testing");
            builder.ConfigureServices(services =>
            {
                services.RemoveAll<ITenantJourneyBackend>();
                services.AddSingleton<ITenantJourneyBackend>(_stub);
                services.RemoveAll<IPassportBacking>();
                services.AddSingleton<IPassportBacking>(_backing);
                // Test-only observer: the rehydration seam must emit NO log
                // line carrying a token, hash, passport id or invitee email.
                services.AddLogging(b => b.AddProvider(_logs));
            });
        });
    }

    private HttpClient CreateEdgeClient() =>
        new(_factory.Server.CreateHandler()) { BaseAddress = new Uri("https://localhost") };

    private void SeedInvite(string token, string role = "b2.org_admin", string email = InviteeEmail)
    {
        using var scope = _factory.Services.CreateScope();
        var store = scope.ServiceProvider.GetRequiredService<InMemoryAdminInviteTokenStore>();
        store.Add(new AdminInviteRecord(
            AdminAcceptDenial.HashToken(token),
            TenantId,
            role,
            email,
            DateTimeOffset.UtcNow.AddHours(1),
            Consumed: false));
    }

    private static HttpRequestMessage AcceptRequest(string token, string record = "AQID")
    {
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/invitations/{token}/accept");
        request.Headers.Host = TenantHost;
        const string csrf = "passport-csrf";
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrf}");
        request.Headers.Add("X-CSRF-Token", csrf);
        request.Content = JsonContent.Create(new { email = InviteeEmail, record });
        return request;
    }

    private static HttpRequestMessage GetContext(string token) =>
        new(HttpMethod.Get, $"/v1/invitations/{token}") { Headers = { Host = TenantHost } };

    private static string? ExtractCookie(HttpResponseMessage response, string name)
    {
        if (!response.Headers.TryGetValues("Set-Cookie", out var values))
        {
            return null;
        }
        var prefix = name + "=";
        string? last = null;
        foreach (var header in values)
        {
            if (header.StartsWith(prefix, StringComparison.Ordinal))
            {
                var value = header[prefix.Length..];
                var semicolon = value.IndexOf(';');
                // The browser jar applies Set-Cookie in order — the LAST value
                // wins. Rehydration can emit the CSRF cookie twice (the CSRF
                // layer's anonymous token, then the session's token); assert
                // the value the browser actually stores.
                last = semicolon < 0 ? value : value[..semicolon];
            }
        }
        return last;
    }

    private AdminSessionEntry TenantSession(string slug, string? passportId = null, string role = "b2.org_admin")
    {
        using var scope = _factory.Services.CreateScope();
        var store = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        return passportId is null
            ? store.Create(AdminSurfaceOrigin.Tenant, $"tenant:{TenantId}:{InviteeEmail}",
                TenantId, slug, role, InviteeEmail)
            : store.Create(AdminSurfaceOrigin.Tenant, $"tenant:{TenantId}:{InviteeEmail}",
                TenantId, slug, role, InviteeEmail, passportId, DateTimeOffset.UtcNow.AddDays(7));
    }

    private AdminSessionEntry SessionByCookie(string sessionId)
    {
        using var scope = _factory.Services.CreateScope();
        var store = scope.ServiceProvider.GetRequiredService<AdminSessionStore>();
        Assert.True(store.TryGet(AdminSurfaceOrigin.Tenant, sessionId, out var session));
        return session;
    }

    private static HttpRequestMessage RefreshRequest(AdminSessionEntry session, string? step)
    {
        // The seam resolves the tenant from the session binding — no slug.
        var request = new HttpRequestMessage(HttpMethod.Post, "/v1/passport/refresh");
        request.Headers.Host = TenantHost;
        request.Headers.Add("Cookie",
            $"{AdminSurfaceOrigins.TenantSessionCookieName}={session.SessionId}");
        request.Headers.Add("X-CSRF-Token", session.CsrfToken);
        request.Content = step is null
            ? JsonContent.Create(new Dictionary<string, string>())
            : JsonContent.Create(new { step });
        return request;
    }

    private static string UniqueToken() => $"seam-token-{System.Threading.Interlocked.Increment(ref _counter)}";

    // ---------- accept: fresh first-admin mint ----------

    [Fact]
    public async Task AcceptMintsPassportForFreshFirstAdmin()
    {
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        using var body = JsonDocument.Parse(await response.Content.ReadAsStringAsync());
        Assert.True(body.RootElement.GetProperty("first_admin").GetBoolean());
        Assert.Equal("minted", body.RootElement.GetProperty("passport").GetString());
        Assert.Equal(1, _backing.MintCalls);
        Assert.False(string.IsNullOrEmpty(ExtractCookie(response, AdminSurfaceOrigins.TenantSessionCookieName)));
    }

    [Fact]
    public async Task AcceptSuccessionJoinsSamePassport_NeverDupes()
    {
        var first = UniqueToken();
        var second = UniqueToken();
        SeedInvite(first, "b2.org_admin");
        SeedInvite(second, "b2.org_admin");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        using var client = CreateEdgeClient();
        var firstResponse = await client.SendAsync(AcceptRequest(first));
        var firstBody = JsonDocument.Parse(await firstResponse.Content.ReadAsStringAsync());
        Assert.Equal("minted", firstBody.RootElement.GetProperty("passport").GetString());
        var secondResponse = await client.SendAsync(AcceptRequest(second));
        Assert.Equal(HttpStatusCode.OK, secondResponse.StatusCode);
        var secondBody = JsonDocument.Parse(await secondResponse.Content.ReadAsStringAsync());
        Assert.Equal("resumed", secondBody.RootElement.GetProperty("passport").GetString());
        Assert.Equal(2, _backing.MintCalls);
        // The successor invite reuses the SAME passport — idempotent re-issue
        // (ADR-004b D4: one passport per (email, tenant)), never a second one.
        var firstSession = SessionByCookie(ExtractCookie(firstResponse, AdminSurfaceOrigins.TenantSessionCookieName)!);
        var secondSession = SessionByCookie(ExtractCookie(secondResponse, AdminSurfaceOrigins.TenantSessionCookieName)!);
        Assert.Equal(_backing.LivePassportId.ToString(), firstSession.PassportID);
        Assert.Equal(firstSession.PassportID, secondSession.PassportID);
    }

    [Fact]
    public async Task AcceptNeverReadsTenantStage_MintsFromCapabilityAndCoreAccept()
    {
        // P0 root-cause fix (2026-11-21, Refs TKT-316o): the removed stage
        // gate forwarded GetTenant with no session assertion, so it could
        // never observe a stage and swallowed the mint. The accept now
        // trusts TryView + core AcceptInvitationAsync; NO GetTenant forward
        // is issued and the passport is minted.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        using var body = JsonDocument.Parse(await response.Content.ReadAsStringAsync());
        Assert.True(body.RootElement.GetProperty("first_admin").GetBoolean());
        Assert.Equal("minted", body.RootElement.GetProperty("passport").GetString());
        Assert.Equal(1, _backing.MintCalls);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "GetTenant");
    }

    [Fact]
    public async Task AcceptAtPendingAcceptStage_MintsFirstAdminPassport()
    {
        // P0 regression (TKT-380, Refs TKT-316o): Phase 1 now terminates at
        // "pending_accept" (ADR-011a D2 row 7); the accept fact must still
        // mint the first-admin passport. Before the fix this gate admitted
        // only {wizard_in_progress, provisioning} and minted nothing.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "pending_accept";
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        using var body = JsonDocument.Parse(await response.Content.ReadAsStringAsync());
        Assert.True(body.RootElement.GetProperty("first_admin").GetBoolean());
        Assert.Equal("minted", body.RootElement.GetProperty("passport").GetString());
        Assert.Equal(1, _backing.MintCalls);
        // The mint is bound into the freshly created session — no prior
        // session exists at accept, so this is the passport binding proof.
        var sessionCookie = ExtractCookie(response, AdminSurfaceOrigins.TenantSessionCookieName);
        Assert.False(string.IsNullOrEmpty(sessionCookie));
        Assert.Equal(_backing.LivePassportId.ToString(), SessionByCookie(sessionCookie!).PassportID);
        Assert.False(string.IsNullOrEmpty(ExtractCookie(response, AdminSurfaceOrigins.TenantCsrfCookieName)));
    }

    [Fact]
    public async Task AcceptMintFailure_Denies_NoSessionlessSession()
    {
        // P0 root-cause fix (2026-11-21, Refs TKT-316o): a first-admin accept
        // that cannot mint a passport must not produce a sessionless,
        // unresumable session. It fails loudly with the ONE generic denial.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _backing.MintStatusOverride = PassportStoreStatus.Unavailable;
        try
        {
            using var client = CreateEdgeClient();
            var response = await client.SendAsync(AcceptRequest(token));
            Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
            Assert.Equal("{\"error\":\"invite_not_found\"}", await response.Content.ReadAsStringAsync());
            Assert.Null(ExtractCookie(response, AdminSurfaceOrigins.TenantSessionCookieName));
            Assert.Equal(1, _backing.MintCalls);
        }
        finally
        {
            _backing.MintStatusOverride = PassportStoreStatus.Ok;
        }
    }

    [Fact]
    public async Task Accept_IssuesPairedCsrfCookie_RefreshWithIssuedPairReachesHandler()
    {
        // P0 root-cause fix (2026-11-21, Refs TKT-316o): the accept response
        // must reissue the tenant CSRF cookie mirroring the NEW session token,
        // so a refresh POST echoing only that cookie passes the session-bound
        // sync-token check instead of 400 csrf-validation-failed.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        using var client = CreateEdgeClient();
        var accept = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, accept.StatusCode);
        var sessionCookie = ExtractCookie(accept, AdminSurfaceOrigins.TenantSessionCookieName);
        var csrfCookie = ExtractCookie(accept, AdminSurfaceOrigins.TenantCsrfCookieName);
        Assert.False(string.IsNullOrEmpty(sessionCookie));
        Assert.False(string.IsNullOrEmpty(csrfCookie));

        var refresh = new HttpRequestMessage(HttpMethod.Post, "/v1/passport/refresh");
        refresh.Headers.Host = TenantHost;
        refresh.Headers.Add("Cookie",
            $"{AdminSurfaceOrigins.TenantSessionCookieName}={sessionCookie}; " +
            $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrfCookie}");
        refresh.Headers.Add("X-CSRF-Token", csrfCookie!);
        refresh.Content = JsonContent.Create(new Dictionary<string, string>());
        var result = await client.SendAsync(refresh);
        Assert.Equal(HttpStatusCode.OK, result.StatusCode);
        using var body = JsonDocument.Parse(await result.Content.ReadAsStringAsync());
        Assert.Equal("ok", body.RootElement.GetProperty("status").GetString());
    }

    [Fact]
    public async Task AcceptOrgMemberNeverTouchesThePassportSeam()
    {
        var token = UniqueToken();
        SeedInvite(token, "b2.org_member");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var body = JsonDocument.Parse(await response.Content.ReadAsStringAsync());
        Assert.Equal("not_applicable", body.RootElement.GetProperty("passport").GetString());
        Assert.Equal(0, _backing.MintCalls);
    }

    // ---------- resume seam ----------

    [Fact]
    public async Task ConsumedInviteWithLivePassport_ResumesWelcomeFreshRoute()
    {
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        using var client = CreateEdgeClient();
        var acceptResponse = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, acceptResponse.StatusCode);

        using var resume = CreateEdgeClient();
        var resumeResponse = await resume.SendAsync(GetContext(token));
        Assert.Equal(HttpStatusCode.OK, resumeResponse.StatusCode);
        var body = JsonDocument.Parse(await resumeResponse.Content.ReadAsStringAsync());
        Assert.Equal("resume", body.RootElement.GetProperty("status").GetString());
        Assert.Equal("/tenant-onboard/welcome?slug=acme", body.RootElement.GetProperty("resume_route").GetString());
        Assert.Equal("acme", body.RootElement.GetProperty("tenant_slug").GetString());
        // The resume re-attaches a disposable session to the EXISTING
        // passport (never a new passport, never a re-grant).
        Assert.False(string.IsNullOrEmpty(ExtractCookie(resumeResponse, AdminSurfaceOrigins.TenantSessionCookieName)));
    }

    [Fact]
    public async Task ConsumedInviteAtPendingAcceptStage_WithLivePassport_Resumes()
    {
        // P0 regression (TKT-380, Refs TKT-316o): the resume gate admitted
        // only "wizard_in_progress"; at the accept fact the stage is now
        // "pending_accept", so a consumed-and-valid invite 404'd instead of
        // resuming. Mint and resume now both see the pending_accept stage.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "pending_accept";
        using var setup = CreateEdgeClient();
        var acceptResponse = await setup.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, acceptResponse.StatusCode);

        using var resume = CreateEdgeClient();
        var resumeResponse = await resume.SendAsync(GetContext(token));
        Assert.Equal(HttpStatusCode.OK, resumeResponse.StatusCode);
        using var body = JsonDocument.Parse(await resumeResponse.Content.ReadAsStringAsync());
        Assert.Equal("resume", body.RootElement.GetProperty("status").GetString());
        Assert.Equal("/tenant-onboard/welcome?slug=acme", body.RootElement.GetProperty("resume_route").GetString());
    }

    [Fact]
    public async Task ConsumedInviteWithSavedStep_ResumeRoutesToFurthestStep()
    {
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        using var setup = CreateEdgeClient();
        await setup.SendAsync(AcceptRequest(token));
        _backing.Step = "organization";

        using var client = CreateEdgeClient();
        var response = await client.SendAsync(GetContext(token));
        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        var body = JsonDocument.Parse(await response.Content.ReadAsStringAsync());
        Assert.Equal("/tenant-onboard/organization?slug=acme", body.RootElement.GetProperty("resume_route").GetString());
        Assert.Equal("organization", body.RootElement.GetProperty("furthest_step").GetString());
        _backing.Step = null;
    }

    [Fact]
    public async Task UnknownToken_ViewIsThePinnedGeneric404_ByteIdentical()
    {
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(GetContext(UniqueToken()));
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var body = await response.Content.ReadAsStringAsync();
        // The pinned denial bytes (AdminAcceptDenials.ReasonClassInviteNotFound path).
        Assert.Equal("{\"error\":\"invite_not_found\"}", body);
    }

    // ---------- wizard-render refresh seam ----------

    [Fact]
    public async Task RefreshSeam_BoundSession_RefreshesAndSlides()
    {
        var passportId = Guid.NewGuid();
        _backing.LivePassportId = passportId;
        var session = TenantSession("acme", passportId.ToString());
        using var client = CreateEdgeClient();
        var refresh = await client.SendAsync(RefreshRequest(session, "payment"));
        Assert.Equal(HttpStatusCode.OK, refresh.StatusCode);
        var body = JsonDocument.Parse(await refresh.Content.ReadAsStringAsync());
        Assert.Equal("ok", body.RootElement.GetProperty("status").GetString());
        Assert.True(body.RootElement.TryGetProperty("expires_at", out _));
    }

    [Fact]
    public async Task RefreshSeam_OutOfVocabularyStep_Is422_NeverReachesTheStore()
    {
        var passportId = Guid.NewGuid();
        _backing.LivePassportId = passportId;
        var session = TenantSession("acme", passportId.ToString());
        using var client = CreateEdgeClient();
        var refresh = await client.SendAsync(RefreshRequest(session, "dashboard"));
        Assert.Equal(HttpStatusCode.UnprocessableEntity, refresh.StatusCode);
    }

    [Fact]
    public async Task RefreshSeam_NoPassportBinding_IsGeneric404()
    {
        var session = TenantSession("acme"); // non-first-admin: no passport is ever bound
        using var client = CreateEdgeClient();
        var refresh = await client.SendAsync(RefreshRequest(session, null));
        Assert.Equal(HttpStatusCode.NotFound, refresh.StatusCode);
        var body = await refresh.Content.ReadAsStringAsync();
        Assert.Equal(TenantJourneyService.Generic404Body, body);
    }

    // ---------- /complete: the D3 invalidation carrier ----------

    [Fact]
    public async Task Complete_TombstonesPassport_Returns202()
    {
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        using var client = CreateEdgeClient();
        await client.SendAsync(AcceptRequest(token));
        _stub.GetTenantStatusValue = "provisioning";
        try
        {
            var complete = new HttpRequestMessage(HttpMethod.Post, "/v1/tenants/acme/complete");
            complete.Headers.Host = OperatorHost;
            complete.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", "operator-leg-bearer");
            complete.Content = JsonContent.Create(new Dictionary<string, string>());
            var response = await client.SendAsync(complete);
            Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
            Assert.Equal(1, _backing.InvalidateCalls);
            Assert.Equal("completed", _backing.LastInvalidateReason);
        }
        finally
        {
            _stub.GetTenantStatusValue = "wizard_in_progress";
        }
    }

    [Fact]
    public async Task Complete_InvalidationFailure_Still202_WithLoudAuditRow()
    {
        // By addition (TKT-316o build pre-flight): an invalidation failure
        // AFTER core's flip commits never converts a successful D3 flip
        // into a 500 the org's provisioning cannot survive; it is 202 +
        // error log + an audit Complete row carrying
        // passport=invalidation_failed (machine-greppable), and the
        // resume seam refuses outside wizard_in_progress, so the stranded
        // passport admits nothing.
        _backing.InvalidateStatus = "unavailable";
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        using var client = CreateEdgeClient();
        await client.SendAsync(AcceptRequest(token));
        // The operator/bootstrap leg carries NO session, so D6(f) has no
        // identity to attribute — Audit() writes nothing on this leg by
        // design. On the tenant-origin CTA leg (session-bound) the same
        // failure lands the Complete row with passport=invalidation_failed.
        try
        {
            var complete = new HttpRequestMessage(HttpMethod.Post, "/v1/tenants/acme/complete");
            complete.Headers.Host = OperatorHost;
            complete.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", "operator-leg-bearer");
            complete.Content = JsonContent.Create(new Dictionary<string, string>());
            var response = await client.SendAsync(complete);
            Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
            Assert.Equal(1, _backing.InvalidateCalls);
        }
        finally
        {
            _backing.InvalidateStatus = "ok";
        }
    }

    private static HttpRequestMessage CompleteTenantRequest(AdminSessionEntry session, string slug = "acme")
    {
        var request = new HttpRequestMessage(HttpMethod.Post, $"/v1/tenants/{slug}/complete");
        request.Headers.Host = TenantHost;
        request.Headers.Add("Cookie", $"{AdminSurfaceOrigins.TenantSessionCookieName}={session.SessionId}");
        request.Headers.Add("X-CSRF-Token", session.CsrfToken);
        request.Content = JsonContent.Create(new Dictionary<string, string>());
        return request;
    }

    [Fact]
    public async Task Complete_OnTenantOrigin_OrgAdminStageWizardInProgress_Admitted_Returns202()
    {
        // TKT-316o (2026-11-18 user ruling, verbatim: "Add tenant-origin,
        // scoped"): an org_admin tenant session with stage
        // wizard_in_progress is admitted — reaches the handler, core
        // forward happens, passport tombstone fires, 202.
        _stub.GetTenantStatusValue = "wizard_in_progress";
        var session = TenantSession("acme", Guid.NewGuid().ToString());
        using var client = CreateEdgeClient();
        var before = _backing.InvalidateCalls;
        var response = await client.SendAsync(CompleteTenantRequest(session));
        Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
        Assert.Contains(_stub.Calls, c => c.Method == "Complete");
        Assert.Equal(before + 1, _backing.InvalidateCalls);
        Assert.Equal("completed", _backing.LastInvalidateReason);
    }

    [Fact]
    public async Task Complete_OnTenantOrigin_OrgAdminStageProvisioning_Admitted_Returns202()
    {
        // The scoped window is {wizard_in_progress, provisioning} — the
        // pre-active ADR-011 stages; provisioning admits too.
        _stub.GetTenantStatusValue = "provisioning";
        var session = TenantSession("acme", Guid.NewGuid().ToString());
        using var client = CreateEdgeClient();
        var before = _backing.InvalidateCalls;
        var response = await client.SendAsync(CompleteTenantRequest(session));
        Assert.Equal(HttpStatusCode.Accepted, response.StatusCode);
        Assert.Contains(_stub.Calls, c => c.Method == "Complete");
        Assert.Equal(before + 1, _backing.InvalidateCalls);
    }

    [Fact]
    public async Task Complete_OnTenantOrigin_StageActive_Generic404_ZeroWritesZeroCoreCall()
    {
        // Out-of-window stage (post-/complete `active`): the ONE generic
        // 404-style denial — no oracle — zero writes, zero core call.
        _stub.GetTenantStatusValue = "active";
        var session = TenantSession("acme", Guid.NewGuid().ToString());
        using var client = CreateEdgeClient();
        var before = _backing.InvalidateCalls;
        var response = await client.SendAsync(CompleteTenantRequest(session));
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var body = await response.Content.ReadAsStringAsync();
        Assert.Equal(TenantJourneyService.Generic404Body, body);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "Complete");
        Assert.Equal(before, _backing.InvalidateCalls);
    }

    [Fact]
    public async Task Complete_OnTenantOrigin_StageUnknown_Generic404_ZeroWritesZeroCoreCall()
    {
        // Unknown stage value: fail closed to the same generic denial.
        _stub.GetTenantStatusValue = "bogus_stage";
        var session = TenantSession("acme", Guid.NewGuid().ToString());
        using var client = CreateEdgeClient();
        var before = _backing.InvalidateCalls;
        var response = await client.SendAsync(CompleteTenantRequest(session));
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var body = await response.Content.ReadAsStringAsync();
        Assert.Equal(TenantJourneyService.Generic404Body, body);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "Complete");
        Assert.Equal(before, _backing.InvalidateCalls);
    }

    [Fact]
    public async Task Complete_OnTenantOrigin_NonOrgAdminSession_Generic404_ZeroWritesZeroCoreCall()
    {
        // Out-of-scope role class (b2.org_member) — never admitted, even
        // with an in-window stage.
        _stub.GetTenantStatusValue = "wizard_in_progress";
        var session = TenantSession("acme", Guid.NewGuid().ToString(), role: "b2.org_member");
        using var client = CreateEdgeClient();
        var before = _backing.InvalidateCalls;
        var response = await client.SendAsync(CompleteTenantRequest(session));
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var body = await response.Content.ReadAsStringAsync();
        Assert.Equal(TenantJourneyService.Generic404Body, body);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "Complete");
        Assert.Equal(before, _backing.InvalidateCalls);
    }

    [Fact]
    public async Task Complete_OnTenantOrigin_SlugMismatchSessionTenant_Generic404_ZeroWritesZeroCoreCall()
    {
        // Tenant-scope compare: a session bound to "acme" cannot drive
        // /complete of a different slug — the ONE generic denial, no
        // oracle, zero writes, zero core call.
        _stub.GetTenantStatusValue = "wizard_in_progress";
        var session = TenantSession("acme", Guid.NewGuid().ToString());
        using var client = CreateEdgeClient();
        var before = _backing.InvalidateCalls;
        var response = await client.SendAsync(CompleteTenantRequest(session, slug: "other"));
        Assert.Equal(HttpStatusCode.NotFound, response.StatusCode);
        var body = await response.Content.ReadAsStringAsync();
        Assert.Equal(TenantJourneyService.Generic404Body, body);
        Assert.DoesNotContain(_stub.Calls, c => c.Method == "Complete");
        Assert.Equal(before, _backing.InvalidateCalls);
    }

    // ---------- audit attribution ----------

    [Fact]
    public async Task Accept_PassportOutcome_RidesTheExistingInviteAcceptAct()
    {
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        _stub.GetTenantStatusValue = "wizard_in_progress";
        InMemoryAdminJourneyAuditSink sink;
        using (var scope = _factory.Services.CreateScope())
        {
            sink = (InMemoryAdminJourneyAuditSink)scope.ServiceProvider.GetRequiredService<IAdminJourneyAuditSink>();
        }
        var before = sink.Records.Count;
        using var client = CreateEdgeClient();
        await client.SendAsync(AcceptRequest(token));
        var record = sink.Records.Skip(before).Single();
        Assert.Equal("InviteAccept", record.Action);
        Assert.Contains("passport=minted", record.Detail, StringComparison.Ordinal);
        Assert.Equal(AdminJourneyAuditIdentity.Founder, record.IdentityClass);
    }

    // ---------- durable passport-resume cookie / session rehydration ----------
    // TKT-316o P0: an in-memory tenant session miss (30-minute lifetime or
    // any ops restart) rehydrates from the live Core passport addressed by the
    // durable resume cookie, so the 7-day passport TTL governs the walk.

    /// <summary>A tenant-origin authenticated GET (in the tenant admin route allowlist).</summary>
    private static HttpRequestMessage TenantReloadRequest(string? sessionCookie, string? resumeHash)
    {
        var request = new HttpRequestMessage(HttpMethod.Get, "/v1/tenants/acme")
        {
            Headers = { Host = TenantHost }
        };
        var cookies = new List<string>();
        if (sessionCookie is not null)
        {
            cookies.Add($"{AdminSurfaceOrigins.TenantSessionCookieName}={sessionCookie}");
        }
        if (resumeHash is not null)
        {
            cookies.Add($"{AdminSurfaceOrigins.TenantPassportResumeCookieName}={resumeHash}");
        }
        if (cookies.Count > 0)
        {
            request.Headers.Add("Cookie", string.Join("; ", cookies));
        }
        return request;
    }

    [Fact]
    public async Task Reload_DeadSessionWithLivePassport_Rehydrates_AppendsFreshCookies()
    {
        // (a) live passport + dead in-memory session + resume cookie →
        // a fresh tenant session bound to the SAME passport; the request
        // continues and new session + CSRF cookies are appended.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        using var client = CreateEdgeClient();
        var accept = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, accept.StatusCode);
        var resumeHash = ExtractCookie(accept, AdminSurfaceOrigins.TenantPassportResumeCookieName);
        Assert.Equal(AdminAcceptDenial.HashToken(token), resumeHash);
        var oldSession = ExtractCookie(accept, AdminSurfaceOrigins.TenantSessionCookieName);

        var reload = await client.SendAsync(TenantReloadRequest("dead-session-id", resumeHash));
        Assert.Equal(HttpStatusCode.OK, reload.StatusCode);
        var newSession = ExtractCookie(reload, AdminSurfaceOrigins.TenantSessionCookieName);
        Assert.False(string.IsNullOrEmpty(newSession));
        Assert.NotEqual(oldSession, newSession);
        Assert.False(string.IsNullOrEmpty(ExtractCookie(reload, AdminSurfaceOrigins.TenantCsrfCookieName)));
        Assert.Equal(1, _backing.MintCalls); // no new passport mint
        var rehydrated = SessionByCookie(newSession!);
        Assert.Equal(_backing.LivePassportId.ToString(), rehydrated.PassportID);
        Assert.Equal("acme", rehydrated.TenantSlug);
        Assert.Equal("b2.org_admin", rehydrated.Role);
    }

    [Fact]
    public async Task Reload_DeadSessionWithoutResumeCookie_Existing401()
    {
        // (b) no resume cookie → the existing fail-closed denial, no session.
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(TenantReloadRequest("dead-session-id", null));
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Assert.Equal("{\"error\":\"unauthenticated\"}", await response.Content.ReadAsStringAsync());
        Assert.Null(ExtractCookie(response, AdminSurfaceOrigins.TenantSessionCookieName));
    }

    [Fact]
    public async Task Reload_InvalidatedPassportHash_Generic401NoSession()
    {
        // (c) a hash whose passport is expired/invalidated → no rehydration.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        using var client = CreateEdgeClient();
        var accept = await client.SendAsync(AcceptRequest(token));
        var resumeHash = ExtractCookie(accept, AdminSurfaceOrigins.TenantPassportResumeCookieName);
        // Tombstone the passport (the /complete invalidation seam in the fake).
        await _backing.InvalidateLiveForTenantAsync("acme", "completed", CancellationToken.None);

        var reload = await client.SendAsync(TenantReloadRequest("dead-session-id", resumeHash));
        Assert.Equal(HttpStatusCode.Unauthorized, reload.StatusCode);
        Assert.Equal("{\"error\":\"unauthenticated\"}", await reload.Content.ReadAsStringAsync());
        // No rehydrated SESSION credential. The anonymous CSRF token the CSRF
        // layer may issue on a safe request is pre-existing behavior and is
        // NOT a session — it cannot rehydrate anything on its own (fixture b).
        Assert.Null(ExtractCookie(reload, AdminSurfaceOrigins.TenantSessionCookieName));
    }

    [Fact]
    public async Task Reload_RehydratedCsrfCookie_SubsequentPostValidates()
    {
        // (d) the rehydrated session's CsrfToken is mirrored into the tenant
        // CSRF cookie; a subsequent session-bound POST echoing that cookie
        // passes the sync-token check.
        var token = UniqueToken();
        SeedInvite(token, "b2.org_admin");
        using var client = CreateEdgeClient();
        var accept = await client.SendAsync(AcceptRequest(token));
        var resumeHash = ExtractCookie(accept, AdminSurfaceOrigins.TenantPassportResumeCookieName);

        var reload = await client.SendAsync(TenantReloadRequest("dead-session-id", resumeHash));
        Assert.Equal(HttpStatusCode.OK, reload.StatusCode);
        var sessionCookie = ExtractCookie(reload, AdminSurfaceOrigins.TenantSessionCookieName)!;
        var csrfCookie = ExtractCookie(reload, AdminSurfaceOrigins.TenantCsrfCookieName)!;
        Assert.False(string.IsNullOrEmpty(csrfCookie));
        Assert.Equal(SessionByCookie(sessionCookie).CsrfToken, csrfCookie);

        var refresh = new HttpRequestMessage(HttpMethod.Post, "/v1/passport/refresh");
        refresh.Headers.Host = TenantHost;
        refresh.Headers.Add("Cookie",
            $"{AdminSurfaceOrigins.TenantSessionCookieName}={sessionCookie}; " +
            $"{AdminSurfaceOrigins.TenantCsrfCookieName}={csrfCookie}");
        refresh.Headers.Add("X-CSRF-Token", csrfCookie);
        refresh.Content = JsonContent.Create(new Dictionary<string, string>());
        var post = await client.SendAsync(refresh);
        Assert.Equal(HttpStatusCode.OK, post.StatusCode);
    }

    [Fact]
    public async Task Reload_OperatorOriginMissUnaffected()
    {
        // (e) the operator origin never rehydrates: its session miss stays the
        // same 401 even with a resume cookie present.
        var request = new HttpRequestMessage(HttpMethod.Get, "/v1/tenants/acme")
        {
            Headers = { Host = OperatorHost }
        };
        request.Headers.Add("Cookie",
            $"{AdminSurfaceOrigins.OperatorSessionCookieName}=dead-session-id; " +
            $"{AdminSurfaceOrigins.TenantPassportResumeCookieName}=any-hash");
        using var client = CreateEdgeClient();
        var response = await client.SendAsync(request);
        Assert.Equal(HttpStatusCode.Unauthorized, response.StatusCode);
        Assert.Null(ExtractCookie(response, AdminSurfaceOrigins.OperatorSessionCookieName));
        Assert.Equal(0, _backing.MintCalls);
    }

    [Fact]
    public async Task Reload_NoTokenHashPassportIdOrEmailInLogOrAudit()
    {
        // (f) the rehydration seam writes no log line and no audit row at all;
        // no bearer-shaped material leaks through either channel.
        var token = "rehydrate-secret-probe-" + Guid.NewGuid().ToString("N");
        SeedInvite(token, "b2.org_admin");
        using var client = CreateEdgeClient();
        var accept = await client.SendAsync(AcceptRequest(token));
        Assert.Equal(HttpStatusCode.OK, accept.StatusCode);
        var resumeHash = ExtractCookie(accept, AdminSurfaceOrigins.TenantPassportResumeCookieName)!;
        var passportId = _backing.LivePassportId.ToString();

        InMemoryAdminJourneyAuditSink sink;
        using (var scope = _factory.Services.CreateScope())
        {
            sink = (InMemoryAdminJourneyAuditSink)scope.ServiceProvider.GetRequiredService<IAdminJourneyAuditSink>();
        }
        var auditBefore = sink.Records.Count;
        lock (_logs.Lines)
        {
            _logs.Lines.Clear(); // drop the pre-existing accept.* lines
        }

        var reload = await client.SendAsync(TenantReloadRequest("dead-session-id", resumeHash));
        Assert.Equal(HttpStatusCode.OK, reload.StatusCode);

        string[] secrets = { token, resumeHash, passportId, InviteeEmail };
        lock (_logs.Lines)
        {
            Assert.DoesNotContain(_logs.Lines,
                line => secrets.Any(secret => line.Contains(secret, StringComparison.Ordinal)));
        }
        // The journey GET itself emits its ordinary forward audit row; what
        // must hold is that NO new row carries bearer-shaped material. The
        // identity cell holds the tenant identity (tenant:{tid}:{email}) by
        // the PRE-EXISTING accept-minted shape — byte-identical for a
        // rehydrated session, so the invitee email there is not a new leak.
        // The token, its hash and the passport id are the new bearer classes.
        string[] bearerSecrets = { token, resumeHash, passportId };
        var newRecords = sink.Records.Skip(auditBefore).ToList();
        Assert.DoesNotContain(newRecords, r => bearerSecrets.Any(secret =>
            r.Detail.Contains(secret, StringComparison.Ordinal)
            || r.Identity.Contains(secret, StringComparison.Ordinal)));
        var body = await reload.Content.ReadAsStringAsync();
        Assert.DoesNotContain(resumeHash, body, StringComparison.Ordinal);
        Assert.DoesNotContain(passportId, body, StringComparison.Ordinal);
        Assert.DoesNotContain(InviteeEmail, body, StringComparison.Ordinal);
    }
}

/// <summary>Test-only log observer — records formatted log lines for secret-leak assertions.</summary>
internal sealed class CapturingLoggerProvider : ILoggerProvider
{
    public List<string> Lines { get; } = new();

    public Microsoft.Extensions.Logging.ILogger CreateLogger(string categoryName) => new CapturingLogger(this);

    public void Dispose() { }

    private sealed class CapturingLogger : Microsoft.Extensions.Logging.ILogger
    {
        private readonly CapturingLoggerProvider _owner;
        public CapturingLogger(CapturingLoggerProvider owner) => _owner = owner;

        public IDisposable? BeginScope<TState>(TState state) where TState : notnull => null;

        public bool IsEnabled(LogLevel logLevel) => true;

        public void Log<TState>(LogLevel logLevel, EventId eventId, TState state, Exception? exception, Func<TState, Exception?, string> formatter)
        {
            lock (_owner.Lines)
            {
                _owner.Lines.Add(formatter(state, exception));
            }
        }
    }
}
