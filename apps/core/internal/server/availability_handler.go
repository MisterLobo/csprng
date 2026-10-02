package server

import (
	"strconv"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/bookingconfig"
	"github.com/gofiber/fiber/v3"
)

const (
	availabilityPath         = "/api/v1/availability"
	availabilitySlotsPath    = "/api/v1/availability/slots"
	availabilityOverridePath = "/api/v1/availability/overrides/:id"
	availabilityBlockPath    = "/api/v1/availability/blocks/:id"
)

// RegisterAvailabilityRoutes wires the query and direct-row surfaces
// behind the same JWT boundary as the rest of Core. The anonymous gate
// intentionally returns 401 before JWT parsing; L5 source-IP quota
// enforcement remains blocked until the Counter port amendment recorded
// in TKT-153 lands (see the ticket Decision log).
func RegisterAvailabilityRoutes(app *fiber.App, jwtConfig JWTConfig, service *availability.QueryService) {
	if app == nil {
		return
	}
	auth := availabilityAuthMiddleware(jwtConfig)
	queryHandler := func(c fiber.Ctx) error { return handleAvailabilityQuery(c, service) }
	app.Get(availabilityPath, auth, queryHandler)
	// /slots is a compatibility spelling for clients that treat the
	// resource as a slot collection; both paths share the exact query
	// contract and never add a second input surface.
	app.Get(availabilitySlotsPath, auth, queryHandler)
	app.Get(availabilityOverridePath, auth, func(c fiber.Ctx) error {
		return handleAvailabilityOverride(c, service)
	})
	app.Get(availabilityBlockPath, auth, func(c fiber.Ctx) error {
		return handleAvailabilityBlock(c, service)
	})
}

func availabilityAuthMiddleware(cfg JWTConfig) fiber.Handler {
	jwtHandler := JWT(cfg)
	return func(c fiber.Ctx) error {
		if strings.TrimSpace(c.Get(fiber.HeaderAuthorization)) == "" {
			return writeAvailabilityError(c, &availability.APIError{
				Status:  fiber.StatusUnauthorized,
				Code:    "AUTH_REQUIRED",
				Message: "authentication is required",
			})
		}
		return jwtHandler(c)
	}
}

func handleAvailabilityQuery(c fiber.Ctx, service *availability.QueryService) error {
	if service == nil {
		return writeAvailabilityError(c, &availability.APIError{
			Status:  fiber.StatusServiceUnavailable,
			Code:    "AVAILABILITY_UNAVAILABLE",
			Message: "availability data is temporarily unavailable",
		})
	}
	caller, apiErr := availabilityCaller(c)
	if apiErr != nil {
		return writeAvailabilityError(c, apiErr)
	}
	req, parseErr := availability.ParseQueryInput(string(c.Request().URI().QueryString()), c.Body())
	if parseErr != nil && parseErr.Code != "PAGE_TOO_LARGE" && parseErr.Code != "INVALID_PAGE_SIZE" {
		if apiErr := service.RejectQuery(c.Context(), caller, req.ProviderID, parseErr); apiErr != nil {
			return writeAvailabilityError(c, apiErr)
		}
		return writeAvailabilityError(c, parseErr)
	}
	got, apiErr := service.Query(c.Context(), caller, req)
	if apiErr != nil {
		return writeAvailabilityError(c, apiErr)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusOK).JSON(got)
}

func handleAvailabilityOverride(c fiber.Ctx, service *availability.QueryService) error {
	if service == nil {
		return writeAvailabilityError(c, &availability.APIError{
			Status:  fiber.StatusServiceUnavailable,
			Code:    "AVAILABILITY_UNAVAILABLE",
			Message: "availability data is temporarily unavailable",
		})
	}
	caller, apiErr := availabilityCaller(c)
	if apiErr != nil {
		return writeAvailabilityError(c, apiErr)
	}
	if len(c.Request().URI().QueryString()) != 0 || len(c.Body()) != 0 {
		parseErr := &availability.APIError{
			Status:  fiber.StatusUnprocessableEntity,
			Code:    "UNKNOWN_PARAM",
			Message: "direct row read accepts no query or body parameters",
		}
		return writeAvailabilityError(c, service.RejectDirectRequest(c.Context(), caller, "availability.override_read", c.Params("id"), parseErr))
	}
	row, apiErr := service.ReadOverride(c.Context(), caller, c.Params("id"))
	if apiErr != nil {
		return writeAvailabilityError(c, apiErr)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusOK).JSON(row)
}

func handleAvailabilityBlock(c fiber.Ctx, service *availability.QueryService) error {
	if service == nil {
		return writeAvailabilityError(c, &availability.APIError{
			Status:  fiber.StatusServiceUnavailable,
			Code:    "AVAILABILITY_UNAVAILABLE",
			Message: "availability data is temporarily unavailable",
		})
	}
	caller, apiErr := availabilityCaller(c)
	if apiErr != nil {
		return writeAvailabilityError(c, apiErr)
	}
	if len(c.Request().URI().QueryString()) != 0 || len(c.Body()) != 0 {
		parseErr := &availability.APIError{
			Status:  fiber.StatusUnprocessableEntity,
			Code:    "UNKNOWN_PARAM",
			Message: "direct row read accepts no query or body parameters",
		}
		return writeAvailabilityError(c, service.RejectDirectRequest(c.Context(), caller, "availability.block_read", c.Params("id"), parseErr))
	}
	row, apiErr := service.ReadBlock(c.Context(), caller, c.Params("id"))
	if apiErr != nil {
		return writeAvailabilityError(c, apiErr)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusOK).JSON(row)
}

func availabilityCaller(c fiber.Ctx) (availability.Caller, *availability.APIError) {
	tc, ok := authz.TenantContextFrom(c.Context())
	if !ok || tc == nil {
		return availability.Caller{}, &availability.APIError{
			Status:  fiber.StatusUnauthorized,
			Code:    "AUTH_REQUIRED",
			Message: "authentication is required",
		}
	}
	role, ok := availabilityRole(tc.Roles)
	if !ok {
		return availability.Caller{}, &availability.APIError{
			Status:  fiber.StatusForbidden,
			Code:    "FORBIDDEN",
			Message: "availability access is forbidden",
		}
	}
	// Deliberately map TenantContext.TenantID, not authz.Claims.Kid:
	// TenantID is the tenant scope; the JWT kid is a signing-key id.
	return availability.Caller{
		Authenticated: true,
		Role:          role,
		UserID:        tc.UserID,
		Kid:           tc.TenantID,
	}, nil
}

func availabilityRole(roles []authz.Role) (availability.Role, bool) {
	var selected availability.Role
	priority := -1
	for _, raw := range roles {
		role, ok := bookingconfig.RoleFromAuthz(raw)
		if !ok {
			continue
		}
		candidate := 0
		switch role {
		case bookingconfig.RolePlatformAdmin:
			candidate = 4
		case bookingconfig.RoleOrgAdmin:
			candidate = 3
		case bookingconfig.RoleProvider:
			candidate = 2
		case bookingconfig.RoleConsumer:
			candidate = 1
		}
		if candidate > priority {
			selected, priority = role, candidate
		}
	}
	return selected, priority >= 0
}

func writeAvailabilityError(c fiber.Ctx, apiErr *availability.APIError) error {
	if apiErr == nil {
		apiErr = &availability.APIError{Status: fiber.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: "internal server error"}
	}
	if apiErr.Status == fiber.StatusUnprocessableEntity || apiErr.Status == fiber.StatusTooManyRequests {
		c.Set(fiber.HeaderCacheControl, "no-store")
	}
	if apiErr.RetryAfter > 0 {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(apiErr.RetryAfter))
	}
	return c.Status(apiErr.Status).JSON(fiber.Map{
		"error": fiber.Map{
			"code":    apiErr.Code,
			"message": apiErr.Message,
		},
	})
}
