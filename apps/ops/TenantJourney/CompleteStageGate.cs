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
/// Returns <see langword="null"/> when the caller may proceed to the core
/// forward; otherwise the ONE generic 404-style denial (no oracle).
/// </summary>
internal static class CompleteStageGate
{
    /// <summary>
    /// The tenant-origin admission scope for <c>/complete</c>. The operator
    /// origin passes straight through (null). The tenant origin requires a
    /// session-bound <c>b2.org_admin</c> role AND stage ∈
    /// {"wizard_in_progress", "provisioning"}; anything else — unresolved
    /// session, non-org_admin role, unreadable record, unknown/out-of-window
    /// stage, unknown host — is the ONE generic 404-style denial.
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
