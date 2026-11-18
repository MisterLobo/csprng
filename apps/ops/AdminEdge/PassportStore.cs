// PassportStore.cs — the durable first-admin passport backing (TKT-316o)
//
// The M-Carrier ruling (2026-11-18, user, verbatim at HEAD): "augmented
// AdminSessionStore with a durable implementation plugged behind the
// existing shape (TKT-277a D8; per-origin stores; tenant-origin minted
// at accept; the durable backing behind the same AdminSessionEntry
// shape; never a second bespoke store)."
//
// What that ruling binds, and what this file does:
//   - AdminSessionEntry (AdminSessionStore.cs) gains the passport
//     binding fields (PassportID + the mint-time PassportExpiresAt
//     mirror) and a passport-bound Create overload — the existing
//     shape is AUGMENTED, not replaced; the per-origin operator/tenant
//     stores stay separate (D8); the tenant-origin mint at accept
//     stamps the binding (TenantJourneyEndpoints.AcceptInvitation).
//   - The durable backing lives behind ONE internal seam
//     (IPassportBacking), consumed by (i) the accept ceremony (mint or
//     join), (ii) the token-addressed resume read
//     (GetInvitationView), (iii) the wizard-render refresh seam
//     (RefreshPassport), and (iv) the /complete invalidation seam
//     (InvalidateLiveForTenantAsync). There is no second bespoke
//     session store: passport STATE lives ONLY in Postgres (M-Record-Side
//     ruling 2026-11-18: "the ops store reads its passport rows from
//     Postgres, never an in-memory-only store for passport state").
//   - The in-memory AdminSessionStore remains the 30-minute session
//     record's home, unchanged except the two binding fields. The
//     passport is never mirrored in memory beyond the mint-time expiry
//     hint on the entry (never an admission input).
//
// The M-Record-Side ruling pins the substrate: Postgres, the 000057
// Go-first migration chain (tenant_template.first_admin_passports +
// first_admin_passport_invites + walk_positions; per-tenant copies via
// EnsureTenantSchema). Tenancy is the schema: no tenant_id column, no
// RLS, no REVOKE (the 000025 posture).
//
// Custody rules (no ticket may widen these):
//   - No plaintext invite token is ever accepted here: every lookup is
//     by the token's base64url-no-pad SHA-256 hash (AdminAcceptDenial
//     .HashToken shape), and only hashes are stored.
//   - No passport payload, no invitee email, no token material is ever
//     logged. Log lines carry the (validated) slug and row counts only.
//   - Expiry is authoritative AT READ, everywhere: liveness is
//     (invalidated_at IS NULL AND expires_at > now()) computed inside
//     every statement against the database clock — never a cached,
//     mirrored, or app-clock value.
//   - Validation of any slug-derived schema name happens BEFORE it is
//     interpolated (identifier whitelist; an invalid slug fails closed —
//     never a query).
//   - The resume read resolves a presented token hash WITHOUT knowing
//     the tenant (the accept page carries no slug): the probe enumerates
//     the tenant_* schemas via information_schema and unions the
//     per-schema probes. No public routing table exists or may exist
//     (PublicModels() stays 17; the pin forbids widening it). The probe
//     answers hash equality only; it leaks nothing about any other
//     invite, org, or row.

using System;
using System.Collections.Generic;
using System.Linq;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Extensions.Logging;
using Npgsql;

namespace CsPrng.Ops.AdminEdge;

// ---------------------------------------------------------------------
// Seam types
// ---------------------------------------------------------------------

/// <summary>Outcome taxonomy for the backing. Endpoints collapse every failure to their own denial class.</summary>
public enum PassportStoreStatus
{
    /// <summary>The operation succeeded.</summary>
    Ok,

    /// <summary>
    /// The addressed passport does not exist, is expired, or is invalidated
    /// (expiry computed at read; no cached validity). Callers emit their
    /// one generic denial — never a distinct reason.
    /// </summary>
    NotFound,

    /// <summary>The step token is outside the closed walk vocabulary.</summary>
    InvalidStep,

    /// <summary>The durable store is unavailable (misconfigured or failing). Never an in-memory fallback — fail closed.</summary>
    Unavailable,
}

/// <summary>One bound invite presented to the mint seam. All fields are server-established (never caller-claimed).</summary>
/// <param name="TenantSlug">The tenant the accept materialized/addressed (validated before schema use).</param>
/// <param name="TenantId">The tenant id the invite addresses (uuid string).</param>
/// <param name="Role">The invite's bound role.</param>
/// <param name="InviteeEmail">The invite's bound, normalized email (trimmed, lowercased).</param>
/// <param name="InviteTokenHash">base64url-no-pad SHA-256 of the presented token (never the token).</param>
/// <param name="InviteExpiresAt">The invite's own expiry — the passport's inherited TTL source.</param>
public sealed record PassportMintRequest(
    string TenantSlug,
    string TenantId,
    string Role,
    string InviteeEmail,
    string InviteTokenHash,
    DateTimeOffset InviteExpiresAt);

/// <summary>
/// The passport binding the resume/refresh/mint seams exchange. Internal
/// only — never serialized onto any wire shape verbatim (the resume JSON
/// carries only role/status/slug/route/step/expiry). Carries the invitee
/// email and tenant id so a resume re-attaches a session byte-compatible
/// with the accept-minted one (the D3 tenant assertion's tid/sub ride
/// them).
/// </summary>
public sealed record PassportBinding(
    Guid PassportId,
    string Role,
    string TenantSlug,
    string TenantId,
    string InviteeEmail,
    DateTimeOffset ExpiresAt,
    int FurthestStepIndex,
    string? Step);

/// <summary>The durable passport backing seam. Implemented by PostgresPassportBacking; the unconfigured variant fails closed.</summary>
public interface IPassportBacking
{
    /// <summary>
    /// Mint-or-join at accept: dedups by (tenant schema, invitee binding).
    /// A still-valid passport for the same invitee joins (refresh + bind
    /// the presented hash); otherwise a new passport is minted, inheriting
    /// the invite's own TTL. Never both; never a duplicate live passport.
    /// </summary>
    Task<(PassportStoreStatus Status, PassportBinding? Binding, string Disposition)> MintOrJoinAsync(
        PassportMintRequest request,
        CancellationToken cancellationToken);

    /// <summary>
    /// The resume read: resolve a presented token hash to a LIVE passport
    /// (invalidated_at IS NULL AND expires_at &gt; now()), through ANY
    /// tenant schema. Returns NotFound when no live passport is bound to
    /// the hash — unknown, expired, revoked, and completed all collapse
    /// onto NotFound (one generic denial class; no oracle).
    /// </summary>
    Task<(PassportStoreStatus Status, PassportBinding? Binding)> FindLiveByTokenHashAsync(
        string inviteTokenHash,
        CancellationToken cancellationToken);

    /// <summary>
    /// The wizard-render refresh (M-Refresh-Binding ruling 2026-11-18,
    /// verbatim: EVERY authentic wizard page render refreshes the passport
    /// TTL — sliding). Single statement; expiry extended by the mint-time
    /// lifetime. When <paramref name="step"/> is non-null it must be in
    /// the closed walk vocabulary; the furthest-step marker is monotone
    /// (never regresses).
    /// </summary>
    Task<(PassportStoreStatus Status, DateTimeOffset ExpiresAt)> RefreshAsync(
        Guid passportId,
        string tenantSlug,
        string? step,
        CancellationToken cancellationToken);

    /// <summary>
    /// The D3 invalidation seam at /complete (M-Invalidation-Carrier ruling
    /// 2026-11-18): tombstone every live passport in the addressed tenant's
    /// schema (invalidated_at/invalidated_reason), destroy its walk
    /// positions and invite bindings. By record-id scoped; the one schema
    /// only; no cross-tenant writes; no extra writes outside the passport
    /// substrate. Returns the tombstoned count.
    /// </summary>
    Task<(PassportStoreStatus Status, int Tombstoned)> InvalidateLiveForTenantAsync(
        string tenantSlug,
        string reason,
        CancellationToken cancellationToken);
}

// ---------------------------------------------------------------------
// The closed walk vocabulary (TKT-371 pinned walk, user ruling
// 2026-11-16; welcome before payment). Three carriers of the same
// closed set exist and must agree: the DDL CHECK (000057), the Go
// constant FirstAdminPassportWalkSteps, and this list. index 1..17;
// index 0 is invalid. dashboard is outside the family — never a
// passport position.
// ---------------------------------------------------------------------
public static class FirstAdminPassportWalk
{
    public static readonly IReadOnlyList<string> Steps = new[]
    {
        "welcome",          // 1
        "payment",          // 2
        "organization",     // 3
        "team",             // 4
        "billing",          // 5
        "fees",             // 6
        "market-catalog",   // 7
        "add-ons",          // 8
        "cart-preview",     // 9
        "identity",         // 10
        "branding",         // 11
        "certifications",   // 12
        "public-directory", // 13
        "integrations",     // 14
        "consent",          // 15
        "settings",         // 16
        "complete",         // 17
    };

    public static int IndexOf(string step)
    {
        for (var i = 0; i < Steps.Count; i++)
        {
            if (string.Equals(Steps[i], step, StringComparison.Ordinal))
            {
                return i + 1;
            }
        }
        return 0;
    }
}

// ---------------------------------------------------------------------
// The fail-closed unconfigured backing (registered when the DSN is
// absent). Never an in-memory passport store — that is exactly what the
// M-Record-Side ruling forbids. Every seam fails closed and says so.
// ---------------------------------------------------------------------
public sealed class UnconfiguredPassportBacking : IPassportBacking
{
    private static readonly Action<ILogger, string, Exception?> _log =
        LoggerMessage.Define<string>(
            LogLevel.Error,
            new EventId(1, "PassportBackingUnconfigured"),
            "Passport backing is unconfigured ({Operation}); passport state is unavailable — refusing fail-closed");

    private readonly ILogger<UnconfiguredPassportBacking> _logger;

    public UnconfiguredPassportBacking(ILogger<UnconfiguredPassportBacking> logger)
    {
        _logger = logger;
    }

    public Task<(PassportStoreStatus, PassportBinding?, string)> MintOrJoinAsync(
        PassportMintRequest request,
        CancellationToken cancellationToken)
    {
        _log(_logger, "mint_or_join", null);
        return Task.FromResult((PassportStoreStatus.Unavailable, (PassportBinding?)null, "unavailable"));
    }

    public Task<(PassportStoreStatus, PassportBinding?)> FindLiveByTokenHashAsync(
        string inviteTokenHash,
        CancellationToken cancellationToken)
    {
        _log(_logger, "resume_read", null);
        return Task.FromResult((PassportStoreStatus.Unavailable, (PassportBinding?)null));
    }

    public Task<(PassportStoreStatus, DateTimeOffset)> RefreshAsync(
        Guid passportId,
        string tenantSlug,
        string? step,
        CancellationToken cancellationToken)
    {
        _log(_logger, "refresh", null);
        return Task.FromResult((PassportStoreStatus.Unavailable, DateTimeOffset.MinValue));
    }

    public Task<(PassportStoreStatus, int)> InvalidateLiveForTenantAsync(
        string tenantSlug,
        string reason,
        CancellationToken cancellationToken)
    {
        _log(_logger, "invalidate", null);
        return Task.FromResult((PassportStoreStatus.Unavailable, 0));
    }
}

// ---------------------------------------------------------------------
// The Postgres backing
// ---------------------------------------------------------------------
public sealed class PostgresPassportBacking : IPassportBacking
{
    /// <summary>Environment variable naming the ops-side Postgres DSN (mesh-internal, same posture as CORE_GRPC_URL).</summary>
    public const string DsnEnvironmentVariable = "CSPRNG_OPS_DATABASE_URL";

    /// <summary>Cap on the tenant-schema enumeration for the resume probe. Beyond it the probe fails closed (and says so in the log).</summary>
    private const int MaxSchemasProbed = 500;

    /// <summary>Closed set for the invalidation reason. Expiry is never materialized; only real causes land here.</summary>
    private static readonly HashSet<string> AllowedReasons = new(StringComparer.Ordinal) { "completed", "revoked" };

    private static readonly Regex SchemaNamePattern = new(
        "^tenant_[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$",
        RegexOptions.Compiled | RegexOptions.CultureInvariant);

    private static readonly Regex SlugPattern = new(
        "^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$",
        RegexOptions.Compiled | RegexOptions.CultureInvariant);

    private readonly NpgsqlDataSource _source;
    private readonly ILogger<PostgresPassportBacking> _logger;

    private PostgresPassportBacking(NpgsqlDataSource source, ILogger<PostgresPassportBacking> logger)
    {
        _source = source;
        _logger = logger;
    }

    public static PostgresPassportBacking FromDsn(string dsn, ILogger<PostgresPassportBacking> logger) =>
        new(NpgsqlDataSource.Create(NormalizeConnectionString(dsn)), logger);

    /// <summary>
    /// Npgsql accepts only the keyword/value form (measured: the URI form
    /// throws, with or without a query). The house DSN idiom is the URI
    /// (core's DATABASE_URL is one), so the seam normalizes: a URI input
    /// is converted (userinfo percent-decoded; sslmode mapped to SSL
    /// Mode; everything else is passed through untouched). Anything this
    /// cannot parse throws — fail closed, never a silent fallback.
    /// </summary>
    public static string NormalizeConnectionString(string dsn)
    {
        if (!dsn.StartsWith("postgres://", StringComparison.OrdinalIgnoreCase)
            && !dsn.StartsWith("postgresql://", StringComparison.OrdinalIgnoreCase))
        {
            return dsn; // already keyword/value — the Npgsql-native form
        }
        var uri = new Uri(dsn);
        var userInfo = uri.UserInfo?.Split(':', 2) ?? [string.Empty, string.Empty];
        var user = Uri.UnescapeDataString(userInfo.Length > 0 ? userInfo[0] : string.Empty);
        var password = Uri.UnescapeDataString(userInfo.Length > 1 ? userInfo[1] : string.Empty);
        var database = uri.AbsolutePath.Trim('/');
        var query = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
        foreach (var pair in uri.Query.TrimStart('?').Split('&', StringSplitOptions.RemoveEmptyEntries))
        {
            var kv = pair.Split('=', 2);
            if (kv.Length == 2)
            {
                query[kv[0]] = Uri.UnescapeDataString(kv[1]);
            }
        }
        string MapSslMode(string? mode) => mode?.ToLowerInvariant() switch
        {
            "disable" => "Disable",
            "allow" => "Allow",
            "prefer" => "Prefer",
            "require" => "Require",
            "verify-ca" => "VerifyCA",
            "verify-full" => "VerifyFull",
            _ => "Prefer",
        };
        return string.Join(";",
            $"Host={uri.Host}",
            $"Port={uri.Port}",
            $"Database={database}",
            $"Username={user}",
            $"Password={password}",
            $"SSL Mode={MapSslMode(query.TryGetValue("sslmode", out var ssl) ? ssl : null)}",
            "Include Error Detail=false");
    }

    /// <summary>Builds the registered backing from the environment, or the fail-closed unconfigured one.</summary>
    public static IPassportBacking FromEnvironment(ILoggerFactory loggerFactory)
    {
        var dsn = Environment.GetEnvironmentVariable(DsnEnvironmentVariable);
        if (string.IsNullOrWhiteSpace(dsn))
        {
            var unconfigured = new UnconfiguredPassportBacking(
                loggerFactory.CreateLogger<UnconfiguredPassportBacking>());
            loggerFactory.CreateLogger("CsPrng.Ops.AdminEdge.PassportStore")
                .LogError("Passport backing unconfigured ({Env} is unset) — passport operations fail closed; no in-memory fallback exists (M-Record-Side ruling)", DsnEnvironmentVariable);
            return unconfigured;
        }
        return FromDsn(dsn, loggerFactory.CreateLogger<PostgresPassportBacking>());
    }

    // -----------------------------------------------------------------
    // Mint-or-join (accept ceremony)
    // -----------------------------------------------------------------
    public async Task<(PassportStoreStatus Status, PassportBinding? Binding, string Disposition)> MintOrJoinAsync(
        PassportMintRequest request,
        CancellationToken cancellationToken)
    {
        if (!IsValidSlug(request.TenantSlug))
        {
            _logger.LogError("Passport mint refused: tenant slug failed the identifier whitelist");
            return (PassportStoreStatus.Unavailable, null, "unavailable");
        }
        var schema = QIdent("tenant_" + request.TenantSlug);
        try
        {
            await using var conn = await _source.OpenConnectionAsync(cancellationToken);
            await using var tx = await conn.BeginTransactionAsync(cancellationToken);

            // Dedup serialization: one live passport per (schema,
            // invitee_email), enforced by an xact-scoped advisory lock
            // hashed on the schema + email pair — never on the email
            // alone across tenants. The re-read inside the lock closes
            // the mint/mint race.
            await using (var lockCmd = new NpgsqlCommand(
                "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", conn, tx))
            {
                lockCmd.Parameters.AddWithValue(schema + ":" + request.InviteeEmail);
                lockCmd.CommandTimeout = 5;
                await lockCmd.ExecuteNonQueryAsync(cancellationToken);
            }

            Guid? liveId = null;
            DateTimeOffset liveExpiry = default;
            await using (var readCmd = new NpgsqlCommand($@"
                SELECT id, expires_at
                  FROM {schema}.first_admin_passports
                 WHERE invitee_email = $1
                   AND invalidated_at IS NULL
                   AND expires_at > now()
                 ORDER BY created_at ASC
                 LIMIT 1", conn, tx))
            {
                readCmd.Parameters.AddWithValue(request.InviteeEmail);
                readCmd.CommandTimeout = 5;
                await using var reader = await readCmd.ExecuteReaderAsync(cancellationToken);
                if (await reader.ReadAsync(cancellationToken))
                {
                    liveId = reader.GetGuid(0);
                    liveExpiry = ToDto(reader.GetDateTime(1));
                }
            }

            if (liveId is { } existing)
            {
                // Successor invite for the same invitee joins the SAME
                // passport (ADR-004b resume amendment): the TTL is
                // refreshed (an authentic accept is a walk act), the new
                // hash is bound, the position is untouched. Never a
                // parallel session, never a position reset.
                DateTimeOffset newExpiry;
                await using (var refreshCmd = new NpgsqlCommand($@"
                    UPDATE {schema}.first_admin_passports
                       SET last_accessed_at = now(),
                           refreshed_at     = now(),
                           expires_at       = now() + make_interval(secs => lifetime_seconds)
                     WHERE id = $1
                     RETURNING expires_at", conn, tx))
                {
                    refreshCmd.Parameters.AddWithValue(existing);
                    refreshCmd.CommandTimeout = 5;
                    newExpiry = ToDto((DateTime)(await refreshCmd.ExecuteScalarAsync(cancellationToken)
                        ?? throw new InvalidOperationException("passport update returned no row")));
                }
                await using (var bindCmd = new NpgsqlCommand($@"
                    INSERT INTO {schema}.first_admin_passport_invites (passport_id, invite_token_hash, created_at)
                    VALUES ($1, $2, now())
                    ON CONFLICT (passport_id, invite_token_hash) DO NOTHING", conn, tx))
                {
                    bindCmd.Parameters.AddWithValue(existing);
                    bindCmd.Parameters.AddWithValue(request.InviteTokenHash);
                    bindCmd.CommandTimeout = 5;
                    await bindCmd.ExecuteNonQueryAsync(cancellationToken);
                }
                var (index, step) = await ReadPositionAsync(conn, tx, schema, existing, cancellationToken);
                await tx.CommitAsync(cancellationToken);
                return (PassportStoreStatus.Ok,
                    new PassportBinding(existing, request.Role, request.TenantSlug, request.TenantId, request.InviteeEmail, newExpiry, index, step),
                    "resumed");
            }

            // Fresh mint: TTL inherited from the invite's own lifetime,
            // snapshotted as lifetime_seconds. An invite already at/past
            // its own expiry mints nothing (revoked means revoked;
            // expired means expired).
            var lifetimeSeconds = (long)(request.InviteExpiresAt - DateTimeOffset.UtcNow).TotalSeconds;
            if (lifetimeSeconds < 1)
            {
                await tx.RollbackAsync(cancellationToken);
                _logger.LogError("Passport mint refused for tenant {TenantSlug}: the invite's own TTL is already spent", request.TenantSlug);
                return (PassportStoreStatus.NotFound, null, "expired");
            }

            Guid newId;
            DateTimeOffset expires;
            await using (var insertCmd = new NpgsqlCommand($@"
                INSERT INTO {schema}.first_admin_passports
                    (invite_token_hash, invitee_email, role, tenant_slug, created_via,
                     lifetime_seconds, expires_at, refreshed_at, last_accessed_at, created_at)
                VALUES ($1, $2, $3, $4, 'first_admin_accept',
                        $5, now() + make_interval(secs => $5), now(), now(), now())
                RETURNING id, expires_at", conn, tx))
            {
                insertCmd.Parameters.AddWithValue(request.InviteTokenHash);
                insertCmd.Parameters.AddWithValue(request.InviteeEmail);
                insertCmd.Parameters.AddWithValue(request.Role);
                insertCmd.Parameters.AddWithValue(request.TenantSlug);
                insertCmd.Parameters.AddWithValue(lifetimeSeconds);
                insertCmd.CommandTimeout = 5;
                await using var reader = await insertCmd.ExecuteReaderAsync(cancellationToken);
                if (!await reader.ReadAsync(cancellationToken))
                {
                    throw new InvalidOperationException("passport insert returned no row");
                }
                newId = reader.GetGuid(0);
                expires = ToDto(reader.GetDateTime(1));
            }
            await using (var bindCmd = new NpgsqlCommand($@"
                INSERT INTO {schema}.first_admin_passport_invites (passport_id, invite_token_hash, created_at)
                VALUES ($1, $2, now())", conn, tx))
            {
                bindCmd.Parameters.AddWithValue(newId);
                bindCmd.Parameters.AddWithValue(request.InviteTokenHash);
                bindCmd.CommandTimeout = 5;
                await bindCmd.ExecuteNonQueryAsync(cancellationToken);
            }
            await tx.CommitAsync(cancellationToken);
            return (PassportStoreStatus.Ok,
                new PassportBinding(newId, request.Role, request.TenantSlug, request.TenantId, request.InviteeEmail, expires, 0, null),
                "minted");
        }
        catch (Exception ex) when (ex is NpgsqlException or TimeoutException or InvalidOperationException)
        {
            _logger.LogError(
                "Passport mint/join failed for tenant {TenantSlug} ({Failure}) — the accept proceeds without a passport (fail-closed: no resume)",
                request.TenantSlug,
                ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, null, "unavailable");
        }
    }

    // -----------------------------------------------------------------
    // The resume read (consumed-invite re-open)
    // -----------------------------------------------------------------
    public async Task<(PassportStoreStatus Status, PassportBinding? Binding)> FindLiveByTokenHashAsync(
        string inviteTokenHash,
        CancellationToken cancellationToken)
    {
        if (string.IsNullOrWhiteSpace(inviteTokenHash))
        {
            return (PassportStoreStatus.NotFound, null);
        }
        try
        {
            await using var conn = await _source.OpenConnectionAsync(cancellationToken);
            var schemas = await ListPassportSchemasAsync(conn, cancellationToken);
            if (schemas.Count == 0)
            {
                return (PassportStoreStatus.NotFound, null);
            }
            if (schemas.Count > MaxSchemasProbed)
            {
                _logger.LogError("Passport resume probe refused: {Count} tenant schemas exceed the pinned cap", schemas.Count);
                return (PassportStoreStatus.Unavailable, null);
            }

            // One round trip: UNION ALL over the enumerated schemas,
            // identifiers interpolated from the already-validated
            // information_schema result (never caller-supplied). LIMIT 2
            // detects an impossible double-binding (a hash bound to two
            // passports anywhere) and fails closed rather than guess.
            var probes = new List<string>(schemas.Count);
            foreach (var schema in schemas)
            {
                var q = QIdent(schema);
                probes.Add($@"
                    SELECT '{schema}' AS schema_name, p.id, p.role, p.tenant_slug, p.expires_at,
                           p.invitee_email,
                           COALESCE(w.furthest_step_index, 0), w.step
                      FROM {q}.first_admin_passport_invites i
                      JOIN {q}.first_admin_passports p ON p.id = i.passport_id
                      LEFT JOIN {q}.walk_positions w ON w.passport_id = p.id
                     WHERE i.invite_token_hash = @hash
                       AND p.invalidated_at IS NULL
                       AND p.expires_at > now()");
            }
            await using var cmd = new NpgsqlCommand(
                $"SELECT * FROM ({string.Join(" UNION ALL ", probes)}) AS bound ORDER BY 1 LIMIT 2",
                conn);
            cmd.Parameters.AddWithValue("hash", inviteTokenHash);
            cmd.CommandTimeout = 5;
            var hits = new List<(string Schema, Guid Id, string Role, string Slug, DateTimeOffset Expiry, string Email, int Index, string? Step)>();
            await using (var reader = await cmd.ExecuteReaderAsync(cancellationToken))
            {
                while (await reader.ReadAsync(cancellationToken))
                {
                    hits.Add((
                        reader.GetString(0),
                        reader.GetGuid(1),
                        reader.GetString(2),
                        reader.GetString(3),
                        ToDto(reader.GetDateTime(4)),
                        reader.GetString(5),
                        reader.GetInt32(6),
                        reader.IsDBNull(7) ? null : reader.GetString(7)));
                }
            }
            if (hits.Count != 1)
            {
                // Zero hits: unknown/expired/revoked/completed — one
                // generic denial class. More than one: a binding that can
                // never exist; fail closed, never guess.
                if (hits.Count > 1)
                {
                    _logger.LogError("Passport resume probe found a multi-schema binding for one token hash — failing closed");
                    return (PassportStoreStatus.Unavailable, null);
                }
                return (PassportStoreStatus.NotFound, null);
            }
            var only = hits[0];
            // Tenant id resolution: the passport row deliberately carries
            // no tenant_id (the schema is the boundary), but a resumed
            // session must bind the same tid the accept minted (the D3
            // assertion rides it). public.tenants is the shared registry —
            // reading it by slug reveals nothing about any other tenant.
            string? tenantId = null;
            await using (var tenantCmd = new NpgsqlCommand(
                "SELECT id::text FROM public.tenants WHERE slug = $1 LIMIT 1", conn))
            {
                tenantCmd.Parameters.AddWithValue(only.Slug);
                tenantCmd.CommandTimeout = 5;
                tenantId = await tenantCmd.ExecuteScalarAsync(cancellationToken) as string;
            }
            if (string.IsNullOrEmpty(tenantId))
            {
                _logger.LogError("Passport resume read failed closed: the bound tenant does not resolve for the binding's slug");
                return (PassportStoreStatus.NotFound, null);
            }
            return (PassportStoreStatus.Ok,
                new PassportBinding(only.Id, only.Role, only.Slug, tenantId, only.Email, only.Expiry, only.Index, only.Step));
        }
        catch (Exception ex) when (ex is NpgsqlException or TimeoutException)
        {
            _logger.LogError("Passport resume read failed ({Failure}) — failing closed to the generic denial", ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, null);
        }
    }

    // -----------------------------------------------------------------
    // The wizard-render refresh (M-Refresh-Binding ruling: EVERY
    // authentic render refreshes the TTL, sliding)
    // -----------------------------------------------------------------
    public async Task<(PassportStoreStatus Status, DateTimeOffset ExpiresAt)> RefreshAsync(
        Guid passportId,
        string tenantSlug,
        string? step,
        CancellationToken cancellationToken)
    {
        if (step is not null && FirstAdminPassportWalk.IndexOf(step) == 0)
        {
            return (PassportStoreStatus.InvalidStep, DateTimeOffset.MinValue);
        }
        if (!IsValidSlug(tenantSlug))
        {
            _logger.LogError("Passport refresh refused: tenant slug failed the identifier whitelist");
            return (PassportStoreStatus.Unavailable, DateTimeOffset.MinValue);
        }
        try
        {
            var schema = QIdent("tenant_" + tenantSlug);
            await using var conn = await _source.OpenConnectionAsync(cancellationToken);
            await using var tx = await conn.BeginTransactionAsync(cancellationToken);
            await using var refreshCmd = new NpgsqlCommand($@"
                UPDATE {schema}.first_admin_passports
                   SET last_accessed_at = now(),
                       refreshed_at     = now(),
                       expires_at       = now() + make_interval(secs => lifetime_seconds)
                 WHERE id = $1
                   AND invalidated_at IS NULL
                   AND expires_at > now()
                RETURNING expires_at", conn, tx);
            refreshCmd.Parameters.AddWithValue(passportId);
            refreshCmd.CommandTimeout = 5;
            var scalar = await refreshCmd.ExecuteScalarAsync(cancellationToken);
            if (scalar is null)
            {
                await tx.RollbackAsync(cancellationToken);
                return (PassportStoreStatus.NotFound, DateTimeOffset.MinValue);
            }
            var newExpiry = ToDto((DateTime)scalar);
            if (step is not null)
            {
                var index = FirstAdminPassportWalk.IndexOf(step);
                await using var posCmd = new NpgsqlCommand($@"
                    INSERT INTO {schema}.walk_positions
                        (passport_id, furthest_step_index, step, updated_at)
                    VALUES ($1, $2, $3, now())
                    ON CONFLICT (passport_id) DO UPDATE SET
                        furthest_step_index = GREATEST(walk_positions.furthest_step_index, EXCLUDED.furthest_step_index),
                        step = CASE WHEN EXCLUDED.furthest_step_index >= walk_positions.furthest_step_index
                                    THEN EXCLUDED.step ELSE walk_positions.step END,
                        updated_at = CASE WHEN EXCLUDED.furthest_step_index >= walk_positions.furthest_step_index
                                          THEN now() ELSE walk_positions.updated_at END", conn, tx);
                posCmd.Parameters.AddWithValue(passportId);
                posCmd.Parameters.AddWithValue(index);
                posCmd.Parameters.AddWithValue(step);
                posCmd.CommandTimeout = 5;
                await posCmd.ExecuteNonQueryAsync(cancellationToken);
            }
            await tx.CommitAsync(cancellationToken);
            return (PassportStoreStatus.Ok, newExpiry);
        }
        catch (Exception ex) when (ex is NpgsqlException or TimeoutException)
        {
            _logger.LogError("Passport refresh failed ({Failure}) — the wizard render fails closed", ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, DateTimeOffset.MinValue);
        }
    }

    // -----------------------------------------------------------------
    // The /complete invalidation (D3 carrier; M-Invalidation-Carrier
    // ruling 2026-11-18: destroy the passport record; the permanent
    // b2.org_admin minting rides the existing D3 lane untouched)
    // -----------------------------------------------------------------
    public async Task<(PassportStoreStatus Status, int Tombstoned)> InvalidateLiveForTenantAsync(
        string tenantSlug,
        string reason,
        CancellationToken cancellationToken)
    {
        if (!IsValidSlug(tenantSlug))
        {
            _logger.LogError("Passport invalidation refused: tenant slug failed the identifier whitelist");
            return (PassportStoreStatus.Unavailable, 0);
        }
        if (!AllowedReasons.Contains(reason))
        {
            _logger.LogError("Passport invalidation refused: reason {Reason} is outside the closed set", reason is { Length: <= 16 } ? reason : "<invalid>");
            return (PassportStoreStatus.Unavailable, 0);
        }
        var schema = QIdent("tenant_" + tenantSlug);
        try
        {
            await using var conn = await _source.OpenConnectionAsync(cancellationToken);
            await using var tx = await conn.BeginTransactionAsync(cancellationToken);

            var ids = new List<Guid>();
            await using (var selectCmd = new NpgsqlCommand($@"
                SELECT id FROM {schema}.first_admin_passports WHERE invalidated_at IS NULL", conn, tx))
            {
                selectCmd.CommandTimeout = 5;
                await using var reader = await selectCmd.ExecuteReaderAsync(cancellationToken);
                while (await reader.ReadAsync(cancellationToken))
                {
                    ids.Add(reader.GetGuid(0));
                }
            }
            if (ids.Count == 0)
            {
                await tx.CommitAsync(cancellationToken);
                return (PassportStoreStatus.Ok, 0);
            }

            await using (var tombstoneCmd = new NpgsqlCommand($@"
                UPDATE {schema}.first_admin_passports
                   SET invalidated_at = now(), invalidated_reason = $1
                 WHERE id = ANY($2)
                 RETURNING id", conn, tx))
            {
                tombstoneCmd.Parameters.AddWithValue(reason);
                tombstoneCmd.Parameters.AddWithValue(ids.ToArray());
                tombstoneCmd.CommandTimeout = 5;
                var tombstoned = 0;
                await using var reader = await tombstoneCmd.ExecuteReaderAsync(cancellationToken);
                while (await reader.ReadAsync(cancellationToken))
                {
                    tombstoned++;
                }
                if (tombstoned != ids.Count)
                {
                    throw new InvalidOperationException("tombstoned row count does not match the selected live set");
                }
            }
            await using (var destroyPositions = new NpgsqlCommand($@"
                DELETE FROM {schema}.walk_positions WHERE passport_id = ANY($1)", conn, tx))
            {
                destroyPositions.Parameters.AddWithValue(ids.ToArray());
                destroyPositions.CommandTimeout = 5;
                await destroyPositions.ExecuteNonQueryAsync(cancellationToken);
            }
            await using (var destroyBindings = new NpgsqlCommand($@"
                DELETE FROM {schema}.first_admin_passport_invites WHERE passport_id = ANY($1)", conn, tx))
            {
                destroyBindings.Parameters.AddWithValue(ids.ToArray());
                destroyBindings.CommandTimeout = 5;
                await destroyBindings.ExecuteNonQueryAsync(cancellationToken);
            }
            await tx.CommitAsync(cancellationToken);
            _logger.LogInformation(
                "Passport invalidated at /complete for tenant {TenantSlug}: {Count} record(s) tombstoned (reason {Reason})",
                tenantSlug,
                ids.Count,
                reason);
            return (PassportStoreStatus.Ok, ids.Count);
        }
        catch (Exception ex) when (ex is NpgsqlException or TimeoutException or InvalidOperationException)
        {
            _logger.LogError("Passport invalidation at /complete failed for tenant {TenantSlug} ({Failure})", tenantSlug, ex.GetType().Name);
            return (PassportStoreStatus.Unavailable, 0);
        }
    }

    // -----------------------------------------------------------------
    // Internals
    // -----------------------------------------------------------------

    /// <summary>Reads (index, step) of a passport's walk position inside the mint transaction.</summary>
    private static async Task<(int Index, string? Step)> ReadPositionAsync(
        NpgsqlConnection conn,
        NpgsqlTransaction tx,
        string schema,
        Guid passportId,
        CancellationToken cancellationToken)
    {
        await using var cmd = new NpgsqlCommand($@"
            SELECT furthest_step_index, step FROM {schema}.walk_positions WHERE passport_id = $1", conn, tx);
        cmd.Parameters.AddWithValue(passportId);
        cmd.CommandTimeout = 5;
        await using var reader = await cmd.ExecuteReaderAsync(cancellationToken);
        if (await reader.ReadAsync(cancellationToken))
        {
            return (reader.GetInt32(0), reader.GetString(1));
        }
        return (0, null);
    }

    /// <summary>Enumerates tenant schemas carrying the passport substrate. Internal information_schema read; every name re-validated against the identifier whitelist.</summary>
    private static async Task<List<string>> ListPassportSchemasAsync(
        NpgsqlConnection conn,
        CancellationToken cancellationToken)
    {
        await using var cmd = new NpgsqlCommand(@"
            SELECT table_schema
              FROM information_schema.tables
             WHERE table_name = 'first_admin_passport_invites'
               AND table_schema LIKE 'tenant\_%'
             ORDER BY table_schema", conn);
        cmd.CommandTimeout = 5;
        var schemas = new List<string>();
        await using var reader = await cmd.ExecuteReaderAsync(cancellationToken);
        while (await reader.ReadAsync(cancellationToken))
        {
            var candidate = reader.GetString(0);
            if (SchemaNamePattern.IsMatch(candidate))
            {
                schemas.Add(candidate);
            }
        }
        return schemas;
    }

    private static bool IsValidSlug(string? slug) =>
        !string.IsNullOrEmpty(slug) && slug.Length <= 64 && SlugPattern.IsMatch(slug);

    /// <summary>Quotes a server-validated schema identifier (double quotes, embedded quotes doubled). Callers pass only whitelist-matched names.</summary>
    private static string QIdent(string name) =>
        "\"" + name.Replace("\"", "\"\"") + "\"";

    // Npgsql delivers timestamptz as DateTime (Kind=Utc); the seam
    // standardizes on DateTimeOffset at its boundaries.
    private static DateTimeOffset ToDto(DateTime value) =>
        new(value.Kind == DateTimeKind.Unspecified ? DateTime.SpecifyKind(value, DateTimeKind.Utc) : value.ToUniversalTime());
}
