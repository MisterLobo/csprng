// AdminAcceptDenials.cs — the accept entry point's ONE denial API (TKT-277b).
//
// The ruling's enforcement of the generic-denial collapse: there is exactly
// ONE way to emit each denial class, and none of them takes a per-reason
// parameter — the specific reason (unknown vs expired vs consumed vs
// wrong-audience vs email-mismatch) is recorded NOWHERE on the wire. 277d's
// accept endpoint routes EVERY capability rejection through
// <see cref="DenyInviteAsync"/>; there is deliberately no per-reason
// variant, so a distinct per-reason response is a visible deviation from
// the landed component rather than a quiet branch.
//
// Every emitter audits (R4): the denial lands in the denial-audit sink
// naming the origin, the identity class (anonymous_invitee — no invented
// identity), the generic reason class, and the rate-limit outcome.

using System;
using System.Text;
using System.Threading.Tasks;
using Microsoft.AspNetCore.Http;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// The accept entry point's denial API (TKT-277b): three classes, each
/// internally constant, each audited. Singleton.
/// </summary>
public sealed class AdminAcceptDenials
{
    private readonly IAdminAcceptDenialSink _sink;

    public AdminAcceptDenials(IAdminAcceptDenialSink sink)
    {
        _sink = sink;
    }

    /// <summary>
    /// The ONE generic capability denial (R2): unknown / expired / consumed /
    /// wrong-audience / email-mismatch ALL collapse onto this single response
    /// — 404 <c>{"error":"invite_not_found"}</c>, byte-identical for every
    /// reason. This is the response 277d's accept endpoint emits for every
    /// capability rejection.
    /// </summary>
    public Task DenyInviteAsync(HttpContext context, AdminSurfaceOrigin origin, string token) =>
        EmitAsync(
            context,
            StatusCodes.Status404NotFound,
            AdminAcceptDenial.ReasonClassInviteNotFound,
            AdminAcceptDenial.RateLimitOutcomeAllowed,
            origin,
            token,
            retryAfterSeconds: null);

    /// <summary>
    /// The public-shape denial (R2): constant for every shape violation
    /// (empty/malformed token, malformed request fields) — 400
    /// <c>{"error":"invalid_request"}</c>. The shape is public knowledge, so
    /// rejecting it leaks nothing (TKT-050's invalid-vs-denied precedent).
    /// </summary>
    public Task DenyInvalidRequestAsync(HttpContext context, AdminSurfaceOrigin origin, string token) =>
        EmitAsync(
            context,
            StatusCodes.Status400BadRequest,
            AdminAcceptDenial.ReasonClassInvalidRequest,
            AdminAcceptDenial.RateLimitOutcomeAllowed,
            origin,
            token,
            retryAfterSeconds: null);

    /// <summary>
    /// The rate-limit denial (R3): 429 <c>{"error":"rate_limit_exceeded"}</c>
    /// with Retry-After — the abuse-control class, deliberately distinct from
    /// the capability denial so a client can tell "slow down" from "bad
    /// invite".
    /// </summary>
    public Task DenyRateLimitExceededAsync(HttpContext context, AdminSurfaceOrigin origin, string token, int retryAfterSeconds) =>
        EmitAsync(
            context,
            StatusCodes.Status429TooManyRequests,
            AdminAcceptDenial.ReasonClassRateLimitExceeded,
            AdminAcceptDenial.RateLimitOutcomeLimited,
            origin,
            token,
            retryAfterSeconds);

    /// <summary>
    /// The single emitter for every denial class (R2/R3/R4). BodyWriter is
    /// used (not Body.Write) because the hosted response stream disallows
    /// synchronous IO; the bytes are a fixed literal so the response is
    /// byte-identical for every caller of the same class.
    /// </summary>
    private async Task EmitAsync(
        HttpContext context,
        int statusCode,
        string reasonClass,
        string rateLimitOutcome,
        AdminSurfaceOrigin origin,
        string token,
        int? retryAfterSeconds)
    {
        context.Response.StatusCode = statusCode;
        context.Response.ContentType = "application/json";
        if (retryAfterSeconds is int retry)
        {
            context.Response.Headers.RetryAfter = retry.ToString();
        }

        var payload = Encoding.UTF8.GetBytes($"{{\"error\":\"{reasonClass}\"}}");
        await context.Response.BodyWriter.WriteAsync(payload);

        _sink.Record(new AdminAcceptDenialEvent(
            DateTimeOffset.UtcNow,
            origin,
            AdminAcceptDenial.IdentityClassAnonymousInvitee,
            reasonClass,
            rateLimitOutcome,
            AdminAcceptDenial.HashToken(token)));
    }
}
