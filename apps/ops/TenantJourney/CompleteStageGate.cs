// CompleteStageGate.cs — the scoped tenant-origin admission gate for
// POST /v1/tenants/{slug}/complete (TKT-316o).
//
// User ruling (2026-11-18, in-session, verbatim): "Add tenant-origin, scoped"
// — POST /v1/tenants/{slug}/complete MAY be admitted on the tenant origin,
// scoped to (i) org_admin tenant sessions and (ii) stage ∈
// {wizard_in_progress, provisioning} (the ADR-011 pre-`active` stages).
// The operator/bootstrap leg is untouched: the operator origin passes
// straight through to the forward (cross-tenant by job function, same
// posture as RequireMatchingTenant and the sibling journey endpoints).
//
// TKT-316z (ADR-027a D3 seam 3, ruling A): the gate gains ONE admission
// class, exactly enumerated and byte-pinned — the SESSIONLESS own-row
// bound founder. It passes iff (1) the Items[BootstrapSessionItemKey]
// carrier is non-null (the handler seam bound-admitted this request),
// (2) the slug-resolved row's ID ordinal-equals the carrier's
// BoundTenantId — re-checked via the same GetTenantAsync call the gate
// already makes; the forward carries the bootstrap bearer to core,
// where authorizeRow enforces the own-row bound-row match server-side
// (any refusal collapses to byte-identical 404 at the MapError layer) —
// and (3) the gRPC tenant stage is {wizard_in_progress, provisioning}.
// Any exception at steps 1–3 is caught and mapped to the byte-identical
// 404; the sessionless branch never reads a session row that does not
// exist and never consults AdminSessionItemKey. The session-bound path
// is unchanged at every byte.
//
// Enforcement semantics mirror the existing payment-window guard
// (RequirePaymentStageWindowAsync in TenantJourneyEndpoints.cs): the role
// half reads the session-bound tenant session's Role claim
// (AdminSessionEntry.Role == "b2.org_admin"); the stage half reads the tenant
// record's status through core (the same GetTenant hop every journey GET
// uses); fail-closed on any error — a read failure, an unknown/out-of-window
// stage, an unresolved session, or a non-org_admin role yields the ONE
// generic 404-style denial (byte-identical to unknown-slug, no oracle),
// zero writes, zero core forward. Slug shape validation stays at the
// call site.

using System;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;

namespace CsPrng.Ops.TenantJourney;

/// <summary>
/// TKT-316o — the scoped gate for the tenant-origin <c>/complete</c> leg.
/// TKT-316z (ADR-027a D3 seam 3, ruling A) adds one admission class: the
/// sessionless own-row bound founder, admitted iff the bootstrap-founder
/// carrier is non-null AND the slug-resolved row's ID ordinal-equals the
/// carrier's BoundTenantId AND stage ∈ {"wizard_in_progress",
/// "provisioning"} — all failures, and every caught exception, map to the
/// one byte-identical 404. The session-bound path is unchanged at every
/// byte. Returns <see langword="null"/> when the caller may proceed to the
/// core forward; otherwise the ONE generic 404-style denial (no oracle).
/// </summary>
internal static class CompleteStageGate
{
    /// <summary>
    /// The tenant-origin admission scope for <c>/complete</c>. The operator
    /// origin passes straight through (null). A sessionless request admitted
    /// at the handler seam as the own-row bound founder passes iff the
    /// carrier's BoundTenantId ordinal-equals the slug-resolved row ID and
    /// stage ∈ {"wizard_in_progress", "provisioning"} (TKT-316z / ADR-027a
    /// D3 seam 3, ruling A). The session-bound path is unchanged at every
    /// byte: a session-bound <c>b2.org_admin</c> role AND stage ∈
    /// {"wizard_in_progress", "provisioning"} are required; anything else —
    /// unresolved session, non-org_admin role, unreadable record,
    /// unknown/out-of-window stage, unknown host — is the ONE generic
    /// 404-style denial.
    /// </summary>
    internal static async Task<IResult?> RequireCompleteStageWindowAsync(
        HttpContext context,
        string slug,
        ForwardContext ctx,
        TenantJourneyService journey)
    {
        var options = context.RequestServices?.GetService<AdminEdgeOptions>();
        var origin = options is null
            ? null
            : AdminSurfaceOrigins.ForHost(context.Request.Host.Host, options);
        if (origin is null)
        {
            // Unknown host — indistinguishable denial, fail closed.
            return Generic404();
        }
        if (origin.Value == AdminSurfaceOrigin.Operator)
        {
            return null;
        }

        // F-A (TKT-316z / ADR-027a D3 seam 3) — the sessionless own-row
        // bound founder. Carrier non-null ⇒ the handler seam bound-admitted
        // this request; the own-row proof is core's authorizeRow
        // pass-through consulted by the forward below (any refusal →
        // Generic404 at MapError); the edge never re-implements the
        // registry compare. Any exception → Generic404; never consults
        // AdminSessionItemKey.
        var founder = AdminTenantScope.FounderOf(context);
        if (founder is not null)
        {
            TenantDetail founderTenant;
            try
            {
                founderTenant = await journey.GetTenantAsync(slug, ctx);
            }
            catch (Exception)
            {
                return Generic404();
            }
            if (!Guid.TryParse(founder.BoundTenantId, out var boundId)
                || !Guid.TryParse(founderTenant.Id, out var rowId)
                || boundId != rowId)
            {
                // Bound row mismatch — byte-identical denial.
                return Generic404();
            }
            if (founderTenant.Status is not ("wizard_in_progress" or "provisioning"))
            {
                return Generic404();
            }
            return null;
        }

        // Session-bound path — unchanged at every byte.
        AdminSessionEntry? session = null;
        if (context.Items.TryGetValue(AdminEdgeEndpoints.AdminSessionItemKey, out var raw)
            && raw is AdminSessionEntry found)
        {
            session = found;
        }
        if (session is null)
        {
            return Generic404();
        }
        if (!string.Equals(session.Role, "b2.org_admin", StringComparison.Ordinal))
        {
            // Out-of-scope role class (e.g. b2.org_member) — never admitted.
            return Generic404();
        }

        TenantDetail tenant;
        try
        {
            tenant = await journey.GetTenantAsync(slug, ctx);
        }
        catch (Exception)
        {
            // Unreadable record — fail closed to the one generic denial.
            return Generic404();
        }
        if (tenant.Status is not ("wizard_in_progress" or "provisioning"))
        {
            return Generic404();
        }
        return null;
    }

    private static IResult Generic404() =>
        new RawBodyResult(StatusCodes.Status404NotFound, TenantJourneyService.Generic404Body, TenantJourneyService.Generic404ContentType);
}
