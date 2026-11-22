// TenantJourneyDtos.cs — frozen journey DTOs + boundary validators (TKT-277d)
//
// Field-by-field port of apps/gateway/src/tenant-journey/dto.ts (the frozen
// NestJS reference, TKT-049, read at implement time). The C# reimplementation
// pins the SAME contract fields the NestJS tests assert (controller spec +
// dto validators). Placement only (ADR-027 D7): no contract field changes —
// slug rule, idempotency keys, token-free views, state machine, error codes,
// status-code translation, ErrorEnvelope shapes all stand.

using System;
using System.Collections.Generic;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Text.RegularExpressions;

namespace CsPrng.Ops.TenantJourney;

/// <summary>
/// Booking-fee closed option sets (TKT-316f, ADR-012f D4). Typed enums with
/// an explicit string mapping at the DTO edge: the wire stays the landed
/// TEXT, but an off-set option is unrepresentable at a call site and ops
/// duplicates no validation — the core journey service is sole authority.
/// </summary>
public enum FeeApplicationOption { Commission, Surcharge }
public enum FeeKindOption { Fixed, Percent }

public static class FeeOptions
{
    // const so record defaults remain compile-time constants; the wire
    // strings are single-sourced here, never repeated at a call site.
    public const string Commission = "commission";
    public const string Surcharge = "surcharge";
    public const string Fixed = "fixed";
    public const string Percent = "percent";

    public static string ToWire(FeeApplicationOption option) => option switch
    {
        FeeApplicationOption.Commission => Commission,
        FeeApplicationOption.Surcharge => Surcharge,
        _ => throw new ArgumentOutOfRangeException(nameof(option)),
    };

    public static string ToWire(FeeKindOption option) => option switch
    {
        FeeKindOption.Fixed => Fixed,
        FeeKindOption.Percent => Percent,
        _ => throw new ArgumentOutOfRangeException(nameof(option)),
    };
}

/// <summary>Frozen slug rule (contracts_draft.go): 1–63 chars, DNS label safe.</summary>
public static class TenantJourneyContract
{
    public const int MaxSlugLength = 63;

    /// <summary>
    /// Frozen slug shape: start with a lowercase letter (ADR-011). The JS
    /// source (dto.ts) is /^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$/ — the same
    /// alternation is used here verbatim ($ in both languages matches at end
    /// or before a final newline; a URL path segment cannot carry one).
    /// </summary>
    public static readonly Regex SlugPattern = new(
        "^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$",
        RegexOptions.CultureInvariant);

    /// <summary>
    /// Step-2 issuable roles (contracts_draft.go): the wire type reuses the
    /// RBAC matrix entries c.provider, b2.org_admin, b2.org_member.
    /// b1.platform_admin is NEVER issuable here → 400 invalid_role.
    /// </summary>
    public static readonly IReadOnlyList<string> IssuableInviteRoles = new[]
    {
        "c.provider",
        "b2.org_admin",
        "b2.org_member",
    };

    /// <summary>Step-3 plan labels (TKT-044 mockup: Free/Pro/Enterprise selector).</summary>
    public static readonly IReadOnlyList<string> KnownPlans = new[]
    {
        "Free",
        "Pro",
        "Enterprise",
    };
}

/// <summary>Boundary validation failure: becomes an ErrorEnvelope at the endpoint.</summary>
public sealed record ValidationFailure(string Code, string Message);

/// <summary>Frozen error body (all endpoints, all 4xx/5xx).</summary>
public sealed record ErrorEnvelope(
    [property: JsonPropertyName("code")] string Code,
    [property: JsonPropertyName("message")] string Message,
    [property: JsonPropertyName("request_id")] string RequestId);

/// <summary>GET /v1/slugs/{slug}/available → 200.</summary>
public sealed record SlugAvailabilityResponse(
    [property: JsonPropertyName("slug")] string Slug,
    [property: JsonPropertyName("available")] bool Available,
    [property: JsonPropertyName("reserved_until"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? ReservedUntil,
    [property: JsonPropertyName("reservation_ttl")] string ReservationTtl);

/// <summary>POST /v1/tenants request (201; 200 on Idempotency-Key replay).</summary>
public sealed record CreateTenantRequest(
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("slug")] string Slug,
    [property: JsonPropertyName("admin_email")] string AdminEmail,
    [property: JsonPropertyName("industry"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Industry,
    [property: JsonPropertyName("timezone"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Timezone,
    [property: JsonPropertyName("currency"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Currency,
    [property: JsonPropertyName("website"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Website,
    // TKT-316z — the ruling-A class pin and the plan pin, carried by the
    // SaaS-lane wizard body (discarded at the boundary at this cut:
    // there is no wire carrier into core yet; the edge admit enforces
    // presence/shape only — F-DISPATCH-2).
    [property: JsonPropertyName("class"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] int? Class = null,
    [property: JsonPropertyName("plan"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Plan = null);

/// <summary>POST /v1/tenants → 201.</summary>
public sealed record CreateTenantResponse(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("slug")] string Slug,
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("status")] string Status);

/// <summary>GET /v1/tenants/{slug} → 200.</summary>
public sealed record TenantDetail(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("slug")] string Slug,
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("plan")] string Plan,
    [property: JsonPropertyName("industry"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Industry,
    [property: JsonPropertyName("timezone"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Timezone,
    [property: JsonPropertyName("currency"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Currency,
    [property: JsonPropertyName("website"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Website,
    [property: JsonPropertyName("schema_name")] string SchemaName,
    [property: JsonPropertyName("created_at")] string CreatedAt,
    [property: JsonPropertyName("updated_at")] string UpdatedAt,
    // Additive mask-only projection (TKT-316h, 000048): presence of the
    // tenant's platform SaaS Subscription. bool? with WhenWritingNull —
    // absent ⇐ older core; false ⇐ no Subscription attached. The raw
    // subscription_id and the status cell never cross this payload.
    [property: JsonPropertyName("subscription_present"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] bool? SubscriptionPresent = null,
    // Additive mask-only projection (TKT-316g, 000049): presence of the
    // tenant's platform SaaS payment method. Same mask-only discipline —
    // the raw pm id never crosses this payload or any log line.
    [property: JsonPropertyName("payment_method_present"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] bool? PaymentMethodPresent = null,
    // Booking-fee policy (TKT-316f, revised under ADR-012f): fee_value is
    // an int64 INTEGER-MINOR-UNIT value for BOTH modes (fixed = currency
    // minor units, percent = hundredths), never a decimal string or float.
    // Core emits the persisted values (defaults commission / percent / 0);
    // ops decodes verbatim with no validation of its own. The string defaults
    // come from the closed typed option sets above, never bare literals.
    [property: JsonPropertyName("fee_application")] string FeeApplication = FeeOptions.Commission,
    [property: JsonPropertyName("fee_kind")] string FeeKind = FeeOptions.Percent,
    [property: JsonPropertyName("fee_value")] long FeeValue = 0);

/// <summary>
/// POST /v1/tenants/{slug}/payment/setup-intent → 200. Carries the
/// SetupIntent client_secret — the one secret-class value on this
/// surface. It is never logged, never audited, never echoed anywhere
/// upstream (the endpoint's audit detail carries slug only).
/// </summary>
public sealed record PaymentSetupIntentResponse(
    [property: JsonPropertyName("client_secret")] string ClientSecret);

/// <summary>
/// POST /v1/tenants/{slug}/payment/save-method → 200 (ack only). The
/// pm id travels INBOUND only — it never leaves the client→ops→core
/// path in a response, log line or audit row.
/// </summary>
public sealed record SavePaymentMethodResponse(
    [property: JsonPropertyName("saved")] bool Saved);

/// <summary>
/// POST /v1/tenants/{slug}/payment/customer-details → 200 (ack only).
/// The retrieved billing name/email are PII and never leave the
/// client→ops→core path in a response, log line or audit row.
/// </summary>
public sealed record UpdateCustomerDetailsResponse(
    [property: JsonPropertyName("updated")] bool Updated);

/// <summary>PATCH /v1/tenants/{slug} request. Plan persists the step-3 selection only.</summary>
public sealed record PatchTenantRequest(
    [property: JsonPropertyName("name"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Name,
    [property: JsonPropertyName("industry"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Industry,
    [property: JsonPropertyName("timezone"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Timezone,
    [property: JsonPropertyName("currency"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Currency,
    [property: JsonPropertyName("website"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Website,
    [property: JsonPropertyName("plan"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Plan,
    // Booking-fee policy (TKT-316f, revised under ADR-012f): optional,
    // forwarded verbatim to the core PATCH. fee_value is a nullable int64:
    // null = absent (leave unchanged), a present 0 = set to zero. Ops admits
    // only the field SHAPE (integral JSON number); enums and bounds stay at
    // core (single authority).
    [property: JsonPropertyName("fee_application"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? FeeApplication = null,
    [property: JsonPropertyName("fee_kind"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? FeeKind = null,
    [property: JsonPropertyName("fee_value"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] long? FeeValue = null);

/// <summary>One infra artifact's progress line on the T4 page.</summary>
public sealed record ProvisioningStep(
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("error"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Error);

/// <summary>GET /v1/tenants/{slug}/status → 200 (polled by the T4 page).</summary>
public sealed record TenantStatusResponse(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("slug")] string Slug,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("steps"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] IReadOnlyList<ProvisioningStep>? Steps);

/// <summary>POST /v1/tenants/{slug}/complete → 202 (200 no-op when active).</summary>
public sealed record CompleteTenantResponse(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("slug")] string Slug,
    [property: JsonPropertyName("status")] string Status);

/// <summary>POST /v1/tenants/{slug}/retry → 202.</summary>
public sealed record RetryTenantResponse(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("slug")] string Slug,
    [property: JsonPropertyName("status")] string Status);

/// <summary>POST /v1/tenants/{slug}/invitations request.</summary>
public sealed record CreateInvitationRequest(
    [property: JsonPropertyName("email")] string Email,
    [property: JsonPropertyName("role")] string Role);

/// <summary>Token-free listing shape (the invite token travels via email/SMS only).</summary>
public sealed record InvitationView(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("email")] string Email,
    [property: JsonPropertyName("role")] string Role,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("expires_at")] string ExpiresAt,
    [property: JsonPropertyName("created_at")] string CreatedAt);

/// <summary>POST /v1/tenants/{slug}/invitations → 201.</summary>
public sealed record CreateInvitationResponse(
    [property: JsonPropertyName("invitation")] InvitationView Invitation);

/// <summary>GET /v1/tenants/{slug}/invitations → 200.</summary>
public sealed record ListInvitationsResponse(
    [property: JsonPropertyName("invitations")] IReadOnlyList<InvitationView> Invitations);

/// <summary>
/// Boundary validation (hand-rolled, as in the frozen reference — no new
/// validation dependency). Verbatim port of dto.ts's validators: same codes,
/// same status mapping at the endpoint (slug_locked → 409, invalid_role →
/// 400, everything else → 422 for patch/invite; create → 400).
/// </summary>
public static class TenantJourneyValidators
{
    private const int MaxNameLength = 200;
    private const int MaxFieldLength = 120;

    private static readonly Regex EmailPattern = new(
        "^[^\\s@]+@[^\\s@]+\\.[^\\s@]+$",
        RegexOptions.CultureInvariant);

    /// <summary>Validate a {slug} path segment. Failure → 400 invalid_slug.</summary>
    public static ValidationFailure? ValidateSlugParam(string? slug)
    {
        if (string.IsNullOrEmpty(slug) || slug.Length > TenantJourneyContract.MaxSlugLength)
        {
            return new ValidationFailure(
                "invalid_slug",
                $"slug must be 1-{TenantJourneyContract.MaxSlugLength} chars matching {TenantJourneyContract.SlugPattern}");
        }
        if (!TenantJourneyContract.SlugPattern.IsMatch(slug))
        {
            return new ValidationFailure(
                "invalid_slug",
                $"slug must start with a lowercase letter and match {TenantJourneyContract.SlugPattern}");
        }
        return null;
    }

    /// <summary>Validate POST /v1/tenants. Failure → 400 invalid_slug/validation_failed.</summary>
    public static ValidationFailure? ValidateCreateTenant(
        JsonElement body,
        out CreateTenantRequest? request)
    {
        request = null;
        if (body.ValueKind != JsonValueKind.Object)
        {
            return new ValidationFailure("validation_failed", "request body must be an object");
        }

        var name = GetStringNull(body, "name");
        if (!IsNonEmptyString(name, MaxNameLength))
        {
            return new ValidationFailure("validation_failed", $"name is required (1-{MaxNameLength} chars)");
        }

        var slug = GetStringNull(body, "slug");
        var slugFailure = ValidateSlugParam(slug);
        if (slugFailure is not null)
        {
            return slugFailure;
        }

        var adminEmail = GetStringNull(body, "admin_email");
        if (!IsValidEmail(adminEmail))
        {
            return new ValidationFailure("validation_failed", "admin_email must be a valid email");
        }

        foreach (var field in new[] { "industry", "timezone", "currency" })
        {
            if (HasNonNull(body, field) && !IsNonEmptyString(GetStringNull(body, field), MaxFieldLength))
            {
                return new ValidationFailure(
                    "validation_failed",
                    $"{field} must be a non-empty string (max {MaxFieldLength} chars)");
            }
        }

        if (HasNonNull(body, "website") && !IsValidWebsite(GetStringNull(body, "website")))
        {
            return new ValidationFailure("validation_failed", "website must be a valid http(s) URL");
        }

        request = new CreateTenantRequest(
            Name: name!,
            Slug: slug!,
            AdminEmail: adminEmail!,
            Industry: GetStringNull(body, "industry"),
            Timezone: GetStringNull(body, "timezone"),
            Currency: GetStringNull(body, "currency"),
            Website: GetStringNull(body, "website"),
            Class: GetNumberNull(body, "class"),
            Plan: GetStringNull(body, "plan"));
        return null;
    }

    /// <summary>
    /// TKT-316z — the SaaS-lane (tenant-bootstrap) create admission pins
    /// (user ruling 2026-11-19, F-DISPATCH-2, "admit-time bound"): the
    /// admission refuses byte-identically 404 on a missing or invalid
    /// <c>class</c> (<c>1 = tenant-as-org</c>, <c>2 =
    /// tenant-market-operator</c> — never NULL, never a third value,
    /// never a default); a present <c>plan</c> must be one of
    /// <c>{pro, scale, enterprise-monthly, enterprise-annual}</c>
    /// (byte-404 otherwise). A missing <c>plan</c> is tolerated — D14:
    /// the plan binds at the billing step's PATCH, not at create. This
    /// check is additive to the frozen contract: the caller passes only
    /// when the request is the tenant-origin bootstrap-bearer leg; every
    /// other caller (operator origin, cross-lane, absent markers) is
    /// outside the pin.
    /// </summary>
    public static ValidationFailure? ValidateSaaSLaneCreatePins(JsonElement body)
    {
        if (body.ValueKind != JsonValueKind.Object)
        {
            return new ValidationFailure("validation_failed", "request body must be an object");
        }
        if (!body.TryGetProperty("class", out var classElement)
            || classElement.ValueKind != JsonValueKind.Number
            || !classElement.TryGetInt32(out var tenantClass)
            || (tenantClass != 1 && tenantClass != 2))
        {
            return new ValidationFailure("class_not_pinned", "class must be 1 (tenant-as-org) or 2 (tenant-market-operator)");
        }
        if (body.TryGetProperty("plan", out var planElement)
            && planElement.ValueKind != JsonValueKind.Null)
        {
            if (planElement.ValueKind != JsonValueKind.String)
            {
                return new ValidationFailure("plan_not_pinned", "plan must be a string");
            }
            if (planElement.GetString() is not ("pro" or "scale" or "enterprise-monthly" or "enterprise-annual"))
            {
                return new ValidationFailure("plan_not_pinned", "plan must be one of {pro, scale, enterprise-monthly, enterprise-annual}");
            }
        }
        return null;
    }

    /// <summary>
    /// Validate PATCH /v1/tenants/{slug}.
    /// - A slug key in the body → 409 slug_locked (frozen subdomain-lock rule:
    ///   slug is immutable once status ≠ wizard_in_progress).
    /// - Unknown keys / bad values → 422 validation_failed.
    /// </summary>
    public static ValidationFailure? ValidatePatchTenant(
        JsonElement body,
        out PatchTenantRequest? request)
    {
        request = null;
        if (body.ValueKind != JsonValueKind.Object)
        {
            return new ValidationFailure("validation_failed", "request body must be an object");
        }

        // dto.ts: 'slug' in req → slug_locked. Key PRESENCE is the signal
        // (even a null/undefined value counts — the field must not be there).
        if (body.TryGetProperty("slug", out _))
        {
            return new ValidationFailure(
                "slug_locked",
                "slug is immutable after the wizard reservation (subdomain lock)");
        }

        var patchFields = new HashSet<string>(StringComparer.Ordinal)
        {
            "name", "industry", "timezone", "currency", "website", "plan",
            // TKT-316f: fee fields are known public-shape keys. Only their
            // shape is admitted here; enum/value validation stays at core.
            "fee_application", "fee_kind", "fee_value",
        };

        // dto.ts counts keys whose value !== undefined. In JSON there is no
        // undefined — null is the explicit absence; a null-valued key is
        // treated as absent for the emptiness check but still names a known
        // field if it is one (dto.ts would reject a null name via the
        // isNonEmptyString check below). Non-null keys must all be known.
        var presentKeys = new List<string>();
        foreach (var property in body.EnumerateObject())
        {
            if (property.Value.ValueKind == JsonValueKind.Null)
            {
                continue;
            }
            presentKeys.Add(property.Name);
        }
        if (presentKeys.Count == 0)
        {
            return new ValidationFailure("validation_failed", "at least one field must be provided");
        }
        foreach (var key in presentKeys)
        {
            if (!patchFields.Contains(key))
            {
                return new ValidationFailure("validation_failed", $"unknown field: {key}");
            }
        }

        if (HasNonNull(body, "name") && !IsNonEmptyString(GetStringNull(body, "name"), MaxNameLength))
        {
            return new ValidationFailure("validation_failed", $"name must be 1-{MaxNameLength} chars");
        }
        foreach (var field in new[] { "industry", "timezone", "currency" })
        {
            if (HasNonNull(body, field) && !IsNonEmptyString(GetStringNull(body, field), MaxFieldLength))
            {
                return new ValidationFailure(
                    "validation_failed",
                    $"{field} must be a non-empty string (max {MaxFieldLength} chars)");
            }
        }
        if (HasNonNull(body, "website") && !IsValidWebsite(GetStringNull(body, "website")))
        {
            return new ValidationFailure("validation_failed", "website must be a valid http(s) URL");
        }
        if (HasNonNull(body, "plan"))
        {
            var plan = GetStringNull(body, "plan");
            if (plan is null || !Contains(TenantJourneyContract.KnownPlans, plan))
            {
                return new ValidationFailure(
                    "validation_failed",
                    $"plan must be one of: {string.Join(", ", TenantJourneyContract.KnownPlans)}");
            }
        }
        // ADR-012f: fee_value is an int64 minor-unit INTEGER on the wire.
        // Ops admits only this shape (integral number); the closed enums and
        // the money bounds are still validated solely at core.
        if (HasNonNull(body, "fee_value") && GetInt64Null(body, "fee_value") is null)
        {
            return new ValidationFailure("validation_failed", "fee_value must be an integer minor-unit value");
        }

        request = new PatchTenantRequest(
            Name: GetStringNull(body, "name"),
            Industry: GetStringNull(body, "industry"),
            Timezone: GetStringNull(body, "timezone"),
            Currency: GetStringNull(body, "currency"),
            Website: GetStringNull(body, "website"),
            Plan: GetStringNull(body, "plan"),
            FeeApplication: GetStringNull(body, "fee_application"),
            FeeKind: GetStringNull(body, "fee_kind"),
            FeeValue: GetInt64Null(body, "fee_value"));
        return null;
    }

    private const int MaxPaymentMethodIdLength = 255;

    /// <summary>
    /// Validate POST /v1/tenants/{slug}/payment/save-method body:
    /// exactly the <c>payment_method_id</c> key (pm_…-class, bounded,
    /// opaque, no whitespace/control). Unknown keys → 422; missing/bad
    /// value → 422. The value is never echoed on any response.
    /// </summary>
    public static ValidationFailure? ValidateSavePaymentMethod(
        JsonElement body,
        out string? paymentMethodId)
    {
        paymentMethodId = null;
        if (body.ValueKind != JsonValueKind.Object)
        {
            return new ValidationFailure("validation_failed", "request body must be an object");
        }

        // dto.ts-class discipline: non-null keys must all be known.
        var presentKeys = new List<string>();
        foreach (var property in body.EnumerateObject())
        {
            if (property.Value.ValueKind == JsonValueKind.Null)
            {
                continue;
            }
            presentKeys.Add(property.Name);
        }
        foreach (var key in presentKeys)
        {
            if (!string.Equals(key, "payment_method_id", StringComparison.Ordinal))
            {
                return new ValidationFailure("validation_failed", $"unknown field: {key}");
            }
        }

        var id = GetStringNull(body, "payment_method_id");
        var trimmed = id?.Trim();
        if (trimmed is null
            || trimmed.Length == 0
            || trimmed.Length > MaxPaymentMethodIdLength
            || !trimmed.StartsWith("pm_", StringComparison.Ordinal)
            || !IsPrintableAscii(trimmed))
        {
            return new ValidationFailure(
                "validation_failed",
                $"payment_method_id must be a pm_…-class reference (1-{MaxPaymentMethodIdLength} chars)");
        }
        paymentMethodId = trimmed;
        return null;
    }

    private const int MaxConfirmationTokenIdLength = 255;

    /// <summary>
    /// Validate POST /v1/tenants/{slug}/payment/customer-details body:
    /// exactly the OPAQUE <c>confirmation_token_id</c> key (ctoken_…-class,
    /// bounded, printable ASCII, no whitespace/control). It is a Stripe
    /// ref, NOT PII; the retrieved billing name/email never enter our
    /// body, log or audit row (detail stays slug= only). Unknown keys →
    /// 422; missing/bad value → 422. Never echoed on any response.
    /// </summary>
    public static ValidationFailure? ValidateUpdateCustomerDetails(
        JsonElement body,
        out string? confirmationTokenId)
    {
        confirmationTokenId = null;
        if (body.ValueKind != JsonValueKind.Object)
        {
            return new ValidationFailure("validation_failed", "request body must be an object");
        }
        var presentKeys = new List<string>();
        foreach (var property in body.EnumerateObject())
        {
            if (property.Value.ValueKind == JsonValueKind.Null)
            {
                continue;
            }
            presentKeys.Add(property.Name);
        }
        if (presentKeys.Count == 0)
        {
            return new ValidationFailure("validation_failed", "at least one field must be provided");
        }
        foreach (var key in presentKeys)
        {
            if (!string.Equals(key, "confirmation_token_id", StringComparison.Ordinal))
            {
                return new ValidationFailure("validation_failed", $"unknown field: {key}");
            }
        }
        var id = GetStringNull(body, "confirmation_token_id");
        var trimmed = id?.Trim();
        if (trimmed is null
            || trimmed.Length == 0
            || trimmed.Length > MaxConfirmationTokenIdLength
            || !trimmed.StartsWith("ctoken_", StringComparison.Ordinal)
            || !IsPrintableAscii(trimmed))
        {
            return new ValidationFailure(
                "validation_failed",
                $"confirmation_token_id must be a ctoken_…-class reference (1-{MaxConfirmationTokenIdLength} chars)");
        }
        confirmationTokenId = trimmed;
        return null;
    }

    private static bool IsPrintableAscii(string value)
    {
        foreach (var c in value)
        {
            if (c < 0x21 || c > 0x7e)
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>
    /// Validate POST /v1/tenants/{slug}/invitations.
    /// - Non-issuable role (incl. b1.platform_admin) → 400 invalid_role.
    /// - Bad email → 422 validation_failed.
    /// </summary>
    public static ValidationFailure? ValidateCreateInvitation(
        JsonElement body,
        out CreateInvitationRequest? request)
    {
        request = null;
        if (body.ValueKind != JsonValueKind.Object)
        {
            return new ValidationFailure("validation_failed", "request body must be an object");
        }

        var role = GetStringNull(body, "role");
        if (role is null || !Contains(TenantJourneyContract.IssuableInviteRoles, role))
        {
            return new ValidationFailure(
                "invalid_role",
                $"role must be one of: {string.Join(", ", TenantJourneyContract.IssuableInviteRoles)}");
        }

        var email = GetStringNull(body, "email");
        if (!IsValidEmail(email))
        {
            return new ValidationFailure("validation_failed", "email must be a valid email");
        }

        request = new CreateInvitationRequest(Email: email!, Role: role);
        return null;
    }

    private static bool IsNonEmptyString(string? value, int max) =>
        value is { Length: > 0 } && value.Length <= max;

    private static bool IsValidEmail(string? value) =>
        value is not null && EmailPattern.IsMatch(value);

    private static bool IsValidWebsite(string? value)
    {
        if (string.IsNullOrEmpty(value))
        {
            return false;
        }
        return Uri.TryCreate(value, UriKind.Absolute, out var url)
            && (url.Scheme == Uri.UriSchemeHttp || url.Scheme == Uri.UriSchemeHttps);
    }

    private static bool Contains(IReadOnlyList<string> values, string candidate)
    {
        foreach (var value in values)
        {
            if (string.Equals(value, candidate, StringComparison.Ordinal))
            {
                return true;
            }
        }
        return false;
    }

    private static bool HasNonNull(JsonElement body, string name) =>
        body.TryGetProperty(name, out var value) && value.ValueKind != JsonValueKind.Null;

    /// <summary>String-typed property value, or null when absent/null/non-string.</summary>
    private static string? GetStringNull(JsonElement body, string name) =>
        body.TryGetProperty(name, out var value) && value.ValueKind == JsonValueKind.String
            ? value.GetString()
            : null;

    /// <summary>Optional integer member; null when absent, wrong-kinded, or out of int32 range (malformed pins refuse at the seam).</summary>
    private static int? GetNumberNull(JsonElement body, string name) =>
        body.TryGetProperty(name, out var value)
            && value.ValueKind == JsonValueKind.Number
            && value.TryGetInt32(out var number)
            ? number
            : null;

    /// <summary>Optional int64 member for fee_value (ADR-012f); null when absent or non-integral, so the boundary refuses the shape before the core sees it.</summary>
    private static long? GetInt64Null(JsonElement body, string name) =>
        body.TryGetProperty(name, out var value)
            && value.ValueKind == JsonValueKind.Number
            && value.TryGetInt64(out var number)
            ? number
            : null;
}
