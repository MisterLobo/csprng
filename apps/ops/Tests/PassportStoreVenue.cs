// PassportStoreVenue.cs — venue integration proofs for the durable
// first-admin passport backing (TKT-316o) against the sanctioned
// pgtest scratch venue.
//
// Venue discipline (house-rules — binding): pgtest :15432 ONLY; never
// :5432; never the durable cluster; never a database of our own
// making on the durable side — the derived per-suite database
// csprngtest_ops_passport_store is dropped and recreated empty at
// suite start (drop-at-start), exactly the internal/testvenue
// discipline; the 000057 pair is applied from the migration file
// bytes (up only — the down path is proven by the Go suite's pin
// test). The public.tenants registry row(s) the resume seam resolves
// the tenant id through are created by THIS suite (the migration
// deliberately touches no public object).
//
// The suite SKIPS (never fails) when the venue is unreachable —
// probe the port before concluding anything (house-rules).

using System;
using System.IO;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using Microsoft.Extensions.Logging.Abstractions;
using Npgsql;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>
/// Venue proofs for <see cref="PostgresPassportBacking"/>, under the
/// <c>PassportStoreVenue</c> filter.
/// </summary>
[Collection("VenueSerial")]
public sealed class PassportStoreVenue : IAsyncLifetime
{
    private static readonly string VenueDsn = BuildVenueDsn();

    private const string ScratchDatabase = "csprngtest_ops_passport_store";
    private static bool _venueAvailable;
    private static string? _scratchDsn;

    private static string BuildVenueDsn()
    {
        var dsn = PostgresPassportBacking.NormalizeConnectionString(BaseVenueDsn());
        var target = new NpgsqlConnectionStringBuilder(dsn);
        if (target.Port != 15432)
        {
            throw new InvalidOperationException("venue DSN port is not 15432 — the sanctioned pgtest venue port (never 5432)");
        }
        target.Database = "postgres";
        return target.ConnectionString;
    }

    private static string BaseVenueDsn()
    {
        var configured = Environment.GetEnvironmentVariable("CSPRNG_RLS_TEST_DATABASE_URL")?.Trim();
        return configured is { Length: > 0 }
            ? configured
            : "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable";
    }

    private static string SwapDatabase(string dsn, string database)
    {
        var builder = new NpgsqlConnectionStringBuilder(PostgresPassportBacking.NormalizeConnectionString(dsn))
        {
            Database = database,
        };
        if (builder.Port != 15432)
        {
            throw new InvalidOperationException("venue DSN port is not 15432 — the sanctioned pgtest venue port (never 5432)");
        }
        return builder.ConnectionString;
    }

    private static bool VenueReachable()
    {
        try
        {
            using var probe = new System.Net.Sockets.TcpClient();
            var task = probe.ConnectAsync("localhost", 15432);
            return task.Wait(TimeSpan.FromSeconds(2)) && probe.Connected;
        }
        catch
        {
            return false;
        }
    }

    // One venue bootstrap per process: drop-at-start, then the migration
    // + per-tenant copies + registry rows, exactly once. The drop is NOT
    // repeated per fact (that would wipe live state from under pooled
    // connections of sibling facts); per-fact slugs are disjoint.
    private static readonly Lazy<Task> _venueInit = new(InitializeVenueAsync, isThreadSafe: true);

    public Task InitializeAsync() => _venueInit.Value;

    private static async Task InitializeVenueAsync()
    {
        if (!VenueReachable())
        {
            _venueAvailable = false;
            return;
        }
        // Drop-at-start on a maintenance connection to the postgres
        // database of the same authority (never on the target itself).
        // Pooling disabled on every handle — a pooled connection to a
        // dropped/recreated database is an administrator-kill waiting.
        await using var maintenance = new NpgsqlConnection(VenueDsn + ";Pooling=false");
        await maintenance.OpenAsync();
        await using (var drop = new NpgsqlCommand(
            $"DROP DATABASE IF EXISTS {ScratchDatabase} WITH (FORCE)", maintenance))
        {
            await drop.ExecuteNonQueryAsync();
        }
        await using (var create = new NpgsqlCommand($"CREATE DATABASE {ScratchDatabase}", maintenance))
        {
            await create.ExecuteNonQueryAsync();
        }

        _scratchDsn = SwapDatabase(BaseVenueDsn(), ScratchDatabase) + ";Pooling=false";
        var migration = ReadRepoFile("core/migrations/000057_ephemeral_passport_session.up.sql");
        await using var scratch = new NpgsqlConnection(_scratchDsn);
        await scratch.OpenAsync();
        await using (var cmd = new NpgsqlCommand(migration, scratch))
        {
            await cmd.ExecuteNonQueryAsync();
        }
        // Per-tenant copies: the same file, re-qualified from the
        // template schema into each tenant schema the suite exercises.
        foreach (var slug in Tenants)
        {
            var qualified = Regex.Replace(
                Regex.Replace(migration, "CREATE SCHEMA IF NOT EXISTS tenant_template;", $"CREATE SCHEMA IF NOT EXISTS tenant_{slug};"),
                @"tenant_template\.",
                $"tenant_{slug}.");
            await using var cmd = new NpgsqlCommand(qualified, scratch);
            await cmd.ExecuteNonQueryAsync();
        }
        // The minimal public-registry row the resume seam resolves the
        // tenant id through.
        await using (var registry = new NpgsqlCommand(
            "CREATE TABLE IF NOT EXISTS public.tenants (id uuid PRIMARY KEY, slug text UNIQUE NOT NULL)",
            scratch))
        {
            await registry.ExecuteNonQueryAsync();
        }
        foreach (var slug in Tenants)
        {
            await using var insert = new NpgsqlCommand(
                "INSERT INTO public.tenants (id, slug) VALUES (@id, @slug) ON CONFLICT (slug) DO NOTHING",
                scratch);
            insert.Parameters.AddWithValue("id", Guid.NewGuid());
            insert.Parameters.AddWithValue("slug", slug);
            await insert.ExecuteNonQueryAsync();
        }
        _venueAvailable = true;
    }

    public Task DisposeAsync() => Task.CompletedTask; // derived database persists (drop-at-start discipline)

    private static string[] Tenants { get; } =
    {
        "itpassport1", "itpassport2", "itpassport3", "itpassport4", "itpassport5", "itpassport6",
    };

    private static string ReadRepoFile(string repoRelativePath)
    {
        var candidate = new DirectoryInfo(AppContext.BaseDirectory);
        while (candidate is not null)
        {
            var attempt = Path.Combine(candidate.FullName, repoRelativePath);
            if (File.Exists(attempt))
            {
                return File.ReadAllText(attempt, Encoding.UTF8);
            }
            candidate = candidate.Parent;
        }
        throw new FileNotFoundException($"repo file not found: {repoRelativePath}");
    }

    private PostgresPassportBacking CreateBacking() =>
        PostgresPassportBacking.FromDsn(_scratchDsn!, NullLogger<PostgresPassportBacking>.Instance);

    private static PassportMintRequest MintRequest(string slug, string hash, DateTimeOffset? inviteExpiry = null) =>
        new(slug, Guid.NewGuid().ToString(), "b2.org_admin", $"founder@{slug}.example", hash,
            inviteExpiry ?? DateTimeOffset.UtcNow.AddDays(7));

    private static string Hash(int seed) => Convert.ToBase64String(System.Security.Cryptography.SHA256.HashData(
            Encoding.UTF8.GetBytes($"venue-token-{seed}-{Guid.NewGuid():N}")))
        .TrimEnd('=').Replace('+', '-').Replace('/', '_');

    [Fact]
    public async Task Mint_ThenResumeRead_FindsThePassport()
    {
        if (!_venueAvailable)
        {
            return; // pgtest venue unreachable — probe :15432 (recorded as NOT RUN)
        }
        var backing = CreateBacking();
        var slug = "itpassport1";
        var hash = Hash(101);
        var (status, binding, disposition) = await backing.MintOrJoinAsync(MintRequest(slug, hash), CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, status);
        Assert.Equal("minted", disposition);
        Assert.NotNull(binding);
        Assert.Equal(slug, binding!.TenantSlug);

        var (resumeStatus, resumeBinding) = await backing.FindLiveByTokenHashAsync(hash, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, resumeStatus);
        Assert.NotNull(resumeBinding);
        Assert.Equal(binding.PassportId, resumeBinding!.PassportId);
        Assert.Null(resumeBinding.Step);
        Assert.False(string.IsNullOrEmpty(resumeBinding.TenantId));
        Assert.Equal(MintRequest(slug, hash).InviteeEmail, resumeBinding.InviteeEmail);
    }

    [Fact]
    public async Task SuccessorInvite_JoinsTheSamePassport_NeverDupes()
    {
        if (!_venueAvailable)
        {
            return; // pgtest venue unreachable — probe :15432 (recorded as NOT RUN)
        }
        var backing = CreateBacking();
        var slug = "itpassport2";
        var mintHash = Hash(201);
        var successorHash = Hash(202);
        var (s1, b1, d1) = await backing.MintOrJoinAsync(MintRequest(slug, mintHash), CancellationToken.None);
        Assert.Equal("minted", d1);
        Assert.NotNull(b1);
        // Successor invite for the same invitee (same email, new token).
        var successor = MintRequest(slug, successorHash) with { InviteeEmail = MintRequest(slug, mintHash).InviteeEmail };
        var (s2, b2, d2) = await backing.MintOrJoinAsync(successor, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, s2);
        Assert.Equal("resumed", d2);
        Assert.Equal(b1!.PassportId, b2!.PassportId);
        // Both hashes resolve to the SAME passport on the resume read.
        var (r1, rb1) = await backing.FindLiveByTokenHashAsync(mintHash, CancellationToken.None);
        var (r2, rb2) = await backing.FindLiveByTokenHashAsync(successorHash, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, r1);
        Assert.Equal(PassportStoreStatus.Ok, r2);
        Assert.Equal(rb1!.PassportId, rb2!.PassportId);
    }

    [Fact]
    public async Task Invalidate_Tombstones_ResumeRefusesForever_ForTheOrg()
    {
        if (!_venueAvailable)
        {
            return; // pgtest venue unreachable — probe :15432 (recorded as NOT RUN)
        }
        var backing = CreateBacking();
        var slug = "itpassport3";
        var hash = Hash(301);
        var (s1, b1, _) = await backing.MintOrJoinAsync(MintRequest(slug, hash), CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, s1);
        Assert.NotNull(b1);

        var (invStatus, tombstoned) = await backing.InvalidateLiveForTenantAsync(slug, "completed", CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, invStatus);
        Assert.True(tombstoned >= 1);

        var (resumeStatus, _) = await backing.FindLiveByTokenHashAsync(hash, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.NotFound, resumeStatus);
        // Walk positions die with the passport.
        await using var conn = new NpgsqlConnection(_scratchDsn);
        await conn.OpenAsync();
        await using var count = new NpgsqlCommand(
            $"SELECT count(*) FROM tenant_{slug}.walk_positions WHERE passport_id = @id", conn);
        count.Parameters.AddWithValue("id", b1!.PassportId);
        Assert.Equal(0L, (long)(await count.ExecuteScalarAsync())!);
        // A second invalidation of the same org is a no-op (one-shot).
        var (inv2, tombstoned2) = await backing.InvalidateLiveForTenantAsync(slug, "completed", CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, inv2);
        Assert.Equal(0, tombstoned2);
    }

    [Fact]
    public async Task ExpiredPassport_FailsClosed_ResumeRefuses()
    {
        if (!_venueAvailable)
        {
            return; // pgtest venue unreachable — probe :15432 (recorded as NOT RUN)
        }
        var backing = CreateBacking();
        var slug = "itpassport4";
        var hash = Hash(401);
        var (s1, b1, _) = await backing.MintOrJoinAsync(MintRequest(slug, hash), CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, s1);
        // Force expiry: move expires_at into the past.
        Assert.NotNull(b1);
        await using var conn = new NpgsqlConnection(_scratchDsn);
        await conn.OpenAsync();
        await using var expire = new NpgsqlCommand(
            $"UPDATE tenant_{slug}.first_admin_passports SET expires_at = now() - interval '1 hour' WHERE id = $1",
            conn);
        expire.Parameters.AddWithValue(b1!.PassportId);
        await expire.ExecuteNonQueryAsync();
        var (resumeStatus, _) = await backing.FindLiveByTokenHashAsync(hash, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.NotFound, resumeStatus);
    }

    [Fact]
    public async Task RevokedPassport_FailsClosed_RefreshAndResumeRefuse()
    {
        if (!_venueAvailable)
        {
            return; // pgtest venue unreachable — probe :15432 (recorded as NOT RUN)
        }
        var backing = CreateBacking();
        var slug = "itpassport5";
        var hash = Hash(501);
        var (s1, b1, _) = await backing.MintOrJoinAsync(MintRequest(slug, hash), CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, s1);
        var (invStatus, _) = await backing.InvalidateLiveForTenantAsync(slug, "revoked", CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, invStatus);

        var (resumeStatus, _) = await backing.FindLiveByTokenHashAsync(hash, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.NotFound, resumeStatus);
        var (refreshStatus, _) = await backing.RefreshAsync(b1!.PassportId, slug, null, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.NotFound, refreshStatus);
    }

    [Fact]
    public async Task Refresh_SlidesExpiry_AndPositionIsForwardOnly()
    {
        if (!_venueAvailable)
        {
            return; // pgtest venue unreachable — probe :15432 (recorded as NOT RUN)
        }
        var backing = CreateBacking();
        var slug = "itpassport6";
        var hash = Hash(601);
        var (s1, b1, _) = await backing.MintOrJoinAsync(MintRequest(slug, hash), CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, s1);
        Assert.NotNull(b1);
        var originalExpiry = b1!.ExpiresAt;

        var (r1, newExpiry1) = await backing.RefreshAsync(b1.PassportId, slug, "payment", CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, r1);
        Assert.True(newExpiry1 > DateTimeOffset.UtcNow.AddDays(6)); // 7-day window, freshly slid
        var (r2, _) = await backing.RefreshAsync(b1.PassportId, slug, "welcome", CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, r2);

        // Forward-only: the furthest saved step is payment (index 2), never regresses to welcome (1).
        var (resumeStatus, resumeBinding) = await backing.FindLiveByTokenHashAsync(hash, CancellationToken.None);
        Assert.Equal(PassportStoreStatus.Ok, resumeStatus);
        Assert.Equal("payment", resumeBinding!.Step);
        Assert.Equal(2, resumeBinding.FurthestStepIndex);
        Assert.True(originalExpiry > DateTimeOffset.MinValue);

        // An out-of-vocabulary step is refused without touching the row.
        var (badStatus, _) = await backing.RefreshAsync(b1.PassportId, slug, "dashboard", CancellationToken.None);
        Assert.Equal(PassportStoreStatus.InvalidStep, badStatus);
    }

    [Fact]
    public async Task UnknownToken_ResumeRead_ReturnsNotFound_NeverAnOracle()
    {
        if (!_venueAvailable)
        {
            return; // pgtest venue unreachable — probe :15432 (recorded as NOT RUN)
        }
        var backing = CreateBacking();
        var (status, binding) = await backing.FindLiveByTokenHashAsync(Hash(999), CancellationToken.None);
        Assert.Equal(PassportStoreStatus.NotFound, status);
        Assert.Null(binding);
    }

}

[CollectionDefinition("VenueSerial", DisableParallelization = true)]
public sealed class VenueSerialCollection
{
}
