// AdminJourneyAudit.cs — per-identity audit attribution for admin-edge acts (TKT-277d, D6(f))
//
// Every admin-edge audit record names BOTH the origin AND the identity class
// (ADR-027 amendment D6(f), superseding ADR-027:62's by-surface attribution):
// operator-origin acts carry the operator-allowlist identity; tenant-origin
// acts carry the founder tenant-scope identity (tenant_id-scoped per
// ADR-025). A cross-tenant operator act and a tenant-scoped founder act are
// never confusable — the record itself says which population acted.
//
// The sink is a seam like the denial-audit sink (TKT-277b): the in-process
// observable implementation is the edge's landed port; production wiring
// forwards to the platform's signed audit lane behind the same interface.
// Writes are fire-and-forget: a sink failure never alters the act's outcome.

using System;
using System.Collections.Generic;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// The identity classes of D6(f) per-identity audit attribution (TKT-277d).
/// The class names the POPULATION; the record's Identity names the identity
/// within it. The two classes are disjoint by construction — an operator
/// record can never carry the founder class and vice versa.
/// </summary>
public static class AdminJourneyAuditIdentity
{
    /// <summary>Operator-origin acts: the operator-allowlist identity (ADR-025 §1).</summary>
    public const string Operator = "operator";

    /// <summary>Tenant-origin acts: the founder tenant-scope identity (tenant_id-scoped, ADR-025).</summary>
    public const string Founder = "founder";
}

/// <summary>
/// One admin-edge act (TKT-277d ruling pins the record shape): when it
/// happened, which admin-surface origin it arrived on, the identity class,
/// the identity value, the act, and a non-sensitive detail (slug, method).
/// </summary>
/// <param name="Timestamp">When the act completed.</param>
/// <param name="Origin">The admin-surface origin the act arrived on.</param>
/// <param name="IdentityClass">Operator or founder (D6(f)) — never anonymous here (that class belongs to the denial-audit sink).</param>
/// <param name="Identity">The session identity: allowlist email (operator) or tenant-scoped founder identity (tenant).</param>
/// <param name="Action">The act (journey method, e.g. CreateTenant, InviteAccept).</param>
/// <param name="Detail">Non-sensitive context (slug, outcome). Never a token or credential.</param>
public sealed record AdminJourneyAuditRecord(
    DateTimeOffset Timestamp,
    AdminSurfaceOrigin Origin,
    string IdentityClass,
    string Identity,
    string Action,
    string Detail);

/// <summary>
/// The per-identity audit sink seam (D6(f)). Implementations MUST be
/// fire-and-forget: Record never throws, never blocks the caller's act, and
/// never retries into the request path.
/// </summary>
public interface IAdminJourneyAuditSink
{
    void Record(AdminJourneyAuditRecord record);
}

/// <summary>
/// The edge's in-process, observable journey-audit sink — the landed port
/// the production signed adapter plugs into (the same seam-first layering
/// as the denial-audit sink). Records survive in-process so the edge's
/// attribution behavior is testable; production wiring forwards to the
/// platform's signed audit lane behind the same interface.
/// </summary>
public sealed class InMemoryAdminJourneyAuditSink : IAdminJourneyAuditSink
{
    private readonly object _gate = new();
    private readonly List<AdminJourneyAuditRecord> _records = new();

    public void Record(AdminJourneyAuditRecord record)
    {
        lock (_gate)
        {
            _records.Add(record);
        }
    }

    /// <summary>A snapshot of every recorded act (test observability).</summary>
    public IReadOnlyList<AdminJourneyAuditRecord> Records
    {
        get
        {
            lock (_gate)
            {
                return _records.ToList();
            }
        }
    }
}
