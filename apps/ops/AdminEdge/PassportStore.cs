// PassportStore.cs — the passport seam types for the admin edge
// (TKT-316o).
//
// The 2026-11-18 user ruling (verbatim): "apps/ops has NO direct
// database access; sole and direct database access is core's."
// apps/ops therefore holds NO Postgres client and NO DSN env seam
// for the passport substrate. The production backing is
// CorePassportBacking (CorePassportBacking.cs) — a thin gRPC client
// for the core PassportService (proto/csprng/tenant/v1/passport.proto),
// which owns the 000057 tenant-schema substrate end to end
// (tenant_{slug}.first_admin_passports / first_admin_passport_invites /
// walk_positions — tenancy is the schema; no tenant_id column, no RLS,
// no REVOKE — the 000025 posture).
//
// What lives HERE (byte-shape kept from the 2026-11-18 landing):
//   - PassportStoreStatus — the outcome taxonomy; endpoints collapse
//     every failure to their own denial class.
//   - PassportMintRequest / PassportBinding — the seam records
//     exchanged with the endpoints. Internal only; never serialized
//     onto any wire shape verbatim (the resume JSON carries only
//     role/status/slug/route/step/expiry).
//   - IPassportBacking — the one internal seam consumed by (i) the
//     accept ceremony (mint or join), (ii) the token-addressed resume
//     read, (iii) the wizard-render refresh seam, and (iv) the
//     /complete invalidation seam. The observable HTTP behavior of the
//     endpoints is unchanged — the same call sites, the same denial
//     shapes.
//   - FirstAdminPassportWalk — the closed walk vocabulary (welcome 1 …
//     complete 17; dashboard is outside the family). Index used by the
//     refresh seam's early InvalidStep reply.
//
// Custody rules (unchanged, binding):
//   - No plaintext invite token ever crosses this seam: every lookup
//     is by the token's base64url-no-pad SHA-256 hash
//     (AdminAcceptDenial.HashToken shape), and only hashes travel on
//     the ops→core hop.
//   - No passport payload, no invitee email, no token hash is ever
//     logged. Log lines carry the (validated) slug and row counts only.
//   - Expiry is authoritative AT READ inside core, on every statement,
//     against the database clock.

using System;
using System.Collections.Generic;
using System.Threading;
using System.Threading.Tasks;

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
/// <param name="TenantSlug">The tenant the accept materialized/addressed (validated before use).</param>
/// <param name="TenantId">The tenant id the invite addresses (uuid string) — echoed by core into the binding, never re-derived.</param>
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

/// <summary>The durable passport backing seam. Implemented by CorePassportBacking (the mesh-internal PassportService client); fail-closed on any transport or RPC error.</summary>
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
