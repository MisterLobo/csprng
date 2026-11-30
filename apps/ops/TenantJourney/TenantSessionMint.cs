// TenantSessionMint.cs — the ops-minted, session-bound tenant assertion (TKT-352a / ADR-041 D3)
//
// The tenant-forwarding seam mints ONE short-lived HS256 JWT per journey
// RPC forward — and only when the request is authenticated as a bound
// tenant (session present AND session.TenantID non-empty AND origin ==
// Tenant). The assertion travels as the `x-tenant-assertion` gRPC metadata
// key on the ops→core hop only: never on HTTP-facing responses, never
// logged, never persisted, never returned in any body. The browser never
// sees it.
//
// Claims (pinned by TKT-352a / ADR-041 D3 item 3):
//   purpose = "csprng.tenant-admin"   aud = "tenant-admin-journey"
//   iss     = env CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER (default "csprng-ops"; single pin — allowlist of one)
//   tid     = session.TenantID        sub = NormalizeEmail(session.Email)  tenant_slug = session.TenantSlug
//   role    = session.Role            iat/exp/jti
//   exp - iat = 180 s (pinned; the TTL IS the replay window — no seen-jti set at HEAD)
// Header: { "alg":"HS256","typ":"JWT","kid":"csprng-ops-v1" }. Signing: one
// HMACSHA256 over the compact "{b64u(header)}.{b64u(payload)}" under
// UTF-8(env CSPRNG_TENANT_ADMIN_ASSERTION_SECRET) — never the bootstrap
// secret; distinct purpose/audience make the two token classes
// non-interchangeable.
//
// Fail-closed: if the secret env var is absent/empty (or origin is not
// tenant, or no session, or tid empty) NO assertion is minted and the
// forward proceeds without the header — Core then denies (401
// invalid_or_expired) exactly as at HEAD. Nothing fabricates a credential;
// a missing secret is a configuration defect visible as missing success,
// never as a bypass.
//
// Mint-at-forward (not at accept) is the pinned design: the mint is
// single-shot per RPC, custody never extends beyond the forward, and a
// restart that wipes the in-memory session store strands no stale
// assertion anywhere.

using System;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using CsPrng.Ops.AdminEdge;

namespace CsPrng.Ops.TenantJourney;

/// <summary>
/// The D3 tenant-bound assertion mint. Static by design: pure function of
/// (session, origin, secret, issuer) — no clock injection theatre; the
/// pinned claims are asserted with a decoded payload in tests.
/// </summary>
public static class TenantSessionMint
{
    /// <summary>Metadata key the assertion rides on the ops→core hop (never on HTTP responses).</summary>
    public const string MetadataKey = "x-tenant-assertion";

    /// <summary>Pinned purpose claim.</summary>
    public const string AssertionPurpose = "csprng.tenant-admin";

    /// <summary>Pinned audience claim (single allowlist entry).</summary>
    public const string AssertionAudience = "tenant-admin-journey";

    /// <summary>Pinned key id (rotation: core's issuer allowlist pins this).</summary>
    public const string AssertionKeyId = "csprng-ops-v1";

    /// <summary>Default issuer (env CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER overrides).</summary>
    public const string DefaultIssuer = "csprng-ops";

    /// <summary>Assertion TTL in seconds (exp − iat; pinned 180 s).</summary>
    public const int TtlSeconds = 180;

    /// <summary>Secret env var (never the bootstrap secret).</summary>
    public const string SecretEnvironmentVariable = "CSPRNG_TENANT_ADMIN_ASSERTION_SECRET";

    /// <summary>Issuer env var (single pin — allowlist of one).</summary>
    public const string IssuerEnvironmentVariable = "CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER";

    /// <summary>
    /// Normalize a bound email for the sub claim: folded + lowercased, the
    /// same transform the invitation pipeline applies at accept time
    /// (Trim().ToLowerInvariant()).
    /// </summary>
    public static string NormalizeEmail(string? email) =>
        (email ?? string.Empty).Trim().ToLowerInvariant();

    /// <summary>
    /// Mint only when the request is a session-bound tenant-origin call.
    /// Returns null (no assertion) on any other shape — operator origin,
    /// anonymous, or a session with no bound tenant.
    /// </summary>
    public static string? MaybeMintAssertion(AdminSessionEntry? session, AdminSurfaceOrigin? origin)
    {
        var secret = Environment.GetEnvironmentVariable(SecretEnvironmentVariable);
        var issuer = Environment.GetEnvironmentVariable(IssuerEnvironmentVariable);
        if (string.IsNullOrWhiteSpace(issuer))
        {
            issuer = DefaultIssuer;
        }
        return MaybeMintAssertion(session, origin, secret, issuer);
    }

    /// <summary>Pure mint seam for tests: explicit secret/issuer instead of the environment.</summary>
    public static string? MaybeMintAssertion(AdminSessionEntry? session, AdminSurfaceOrigin? origin, string? secret, string issuer)
    {
        if (origin != AdminSurfaceOrigin.Tenant)
        {
            return null;
        }
        if (session is null || session.TenantID.Length == 0)
        {
            return null;
        }
        if (string.IsNullOrEmpty(secret))
        {
            // Fail-closed: no fabricated credential. Core denies the
            // assertless forward exactly as at HEAD.
            return null;
        }

        var iat = DateTimeOffset.UtcNow.ToUnixTimeSeconds();
        var payload = new
        {
            purpose = AssertionPurpose,
            aud = AssertionAudience,
            iss = issuer,
            tid = session.TenantID,
            sub = NormalizeEmail(session.Email),
            tenant_slug = session.TenantSlug,
            role = session.Role,
            iat,
            exp = iat + TtlSeconds,
            jti = AdminSessionStore.NewToken(),
        };
        var headerJson = "{\"alg\":\"HS256\",\"typ\":\"JWT\",\"kid\":\"" + AssertionKeyId + "\"}";
        var signingInput = Base64Url(System.Text.Encoding.UTF8.GetBytes(headerJson))
            + "."
            + Base64Url(JsonSerializer.SerializeToUtf8Bytes(payload, JsonOptions));
        using var hmac = new HMACSHA256(System.Text.Encoding.UTF8.GetBytes(secret));
        var signature = hmac.ComputeHash(System.Text.Encoding.UTF8.GetBytes(signingInput));
        return signingInput + "." + Base64Url(signature);
    }

    private static readonly JsonSerializerOptions JsonOptions = new()
    {
        // Byte-stable field order as written (STJ preserves declaration order).
        WriteIndented = false,
    };

    private static string Base64Url(byte[] bytes) =>
        Convert.ToBase64String(bytes).TrimEnd('=').Replace('+', '-').Replace('/', '_');
}
